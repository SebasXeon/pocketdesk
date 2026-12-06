// Adapted from LibreDesk (https://github.com/abhinavxd/libredesk), AGPL-3.0.
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package webhook serves the WhatsApp Cloud API webhook: the verify-token
// handshake and signed event deliveries, which are queued as jobs.
package webhook

import (
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"

	"github.com/SebasXeon/pocketdesk/internal/crypto"
	"github.com/SebasXeon/pocketdesk/internal/ingest"
	"github.com/SebasXeon/pocketdesk/internal/jobs"
	"github.com/SebasXeon/pocketdesk/internal/secrets"
	"github.com/SebasXeon/pocketdesk/internal/whatsapp"
)

// maxBody caps a webhook delivery. Meta batches at most a few hundred KB.
const maxBody = 8 << 20

// Handler serves /webhooks/whatsapp/{inbox}.
type Handler struct {
	Cipher *crypto.Cipher
	Queue  *jobs.Queue
}

// Path is the callback path of an inbox.
func Path(inboxID string) string { return "/webhooks/whatsapp/" + inboxID }

// Register adds the webhook routes. They need no PocketBase auth: GET is
// checked against the inbox's verify token and POST against its app secret.
func (h *Handler) Register(r *router.Router[*core.RequestEvent]) {
	r.GET("/webhooks/whatsapp/{inbox}", h.verify)
	r.POST("/webhooks/whatsapp/{inbox}", h.receive)
}

func (h *Handler) verify(re *core.RequestEvent) error {
	q := re.Request.URL.Query()
	inbox, err := re.App.FindRecordById("inboxes", re.Request.PathValue("inbox"))
	if err != nil {
		return re.NotFoundError("", nil)
	}
	want, err := secrets.Get(h.Cipher, inbox, "verify_token")
	if err != nil || want == "" || q.Get("hub.mode") != "subscribe" ||
		subtle.ConstantTimeCompare([]byte(q.Get("hub.verify_token")), []byte(want)) != 1 {
		return re.ForbiddenError("verification failed", nil)
	}
	return re.String(http.StatusOK, q.Get("hub.challenge"))
}

func (h *Handler) receive(re *core.RequestEvent) error {
	body, err := io.ReadAll(io.LimitReader(re.Request.Body, maxBody+1))
	if err != nil {
		return re.BadRequestError("reading body", nil)
	}
	if len(body) > maxBody {
		return re.Error(http.StatusRequestEntityTooLarge, "payload too large", nil)
	}
	inbox, err := re.App.FindRecordById("inboxes", re.Request.PathValue("inbox"))
	if err != nil {
		return re.NotFoundError("", nil)
	}
	appSecret, err := secrets.Get(h.Cipher, inbox, "app_secret")
	if err != nil || appSecret == "" {
		re.App.Logger().Warn("whatsapp webhook rejected: inbox has no app secret", "inbox", inbox.Id)
		return re.ForbiddenError("signature check failed", nil)
	}
	if !whatsapp.VerifySignature(body, re.Request.Header.Get("X-Hub-Signature-256"), appSecret) {
		return re.ForbiddenError("signature check failed", nil)
	}
	if !json.Valid(body) {
		// Signed but not JSON: retrying cannot help, so accept and drop it.
		re.App.Logger().Warn("whatsapp webhook: signed body is not JSON, dropping", "inbox", inbox.Id)
		return re.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}
	if _, err := h.Queue.Enqueue(re.App, ingest.JobKind, ingest.Payload{InboxID: inbox.Id, Body: body}, jobs.Options{}); err != nil {
		re.App.Logger().Error("queueing whatsapp webhook", "inbox", inbox.Id, "error", err)
		// 503 makes Meta redeliver.
		return re.Error(http.StatusServiceUnavailable, "try again", nil)
	}
	return re.JSON(http.StatusOK, map[string]string{"status": "ok"})
}
