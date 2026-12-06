// SPDX-License-Identifier: AGPL-3.0-or-later

package webhook_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"testing"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"

	"github.com/SebasXeon/pocketdesk/internal/crypto"
	"github.com/SebasXeon/pocketdesk/internal/jobs"
	"github.com/SebasXeon/pocketdesk/internal/secrets"
	"github.com/SebasXeon/pocketdesk/internal/testutil"
	"github.com/SebasXeon/pocketdesk/internal/webhook"
)

const inboxID = "inboxtest000001"

func factory(t testing.TB) *tests.TestApp {
	app := testutil.NewApp(t)
	c, _ := crypto.New(testutil.EncryptionKey)
	col, _ := app.FindCollectionByNameOrId("inboxes")
	inbox := core.NewRecord(col)
	inbox.Id = inboxID
	inbox.Set("name", "Test")
	inbox.Set("enabled", true)
	inbox.Set("phone_number_id", "PN1")
	secrets.Set(c, inbox, "app_secret", "shh")
	secrets.Set(c, inbox, "verify_token", "vt-123")
	if err := app.Save(inbox); err != nil {
		t.Fatal(err)
	}
	h := &webhook.Handler{Cipher: c, Queue: jobs.New(app, 1)}
	app.OnServe().BindFunc(func(e *core.ServeEvent) error {
		h.Register(e.Router)
		return e.Next()
	})
	return app
}

func sign(body string) string {
	m := hmac.New(sha256.New, []byte("shh"))
	m.Write([]byte(body))
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

func countJobs(t testing.TB, app *tests.TestApp) int {
	n, err := app.CountRecords("jobs", dbx.HashExp{"kind": "whatsapp_payload"})
	if err != nil {
		t.Fatal(err)
	}
	return int(n)
}

func TestWebhook(t *testing.T) {
	body := `{"object":"whatsapp_business_account","entry":[]}`
	scenarios := []tests.ApiScenario{
		{
			Name: "verify ok", Method: http.MethodGet,
			URL:            "/webhooks/whatsapp/" + inboxID + "?hub.mode=subscribe&hub.verify_token=vt-123&hub.challenge=4242",
			ExpectedStatus: 200, ExpectedContent: []string{"4242"}, TestAppFactory: factory,
		},
		{
			Name: "verify wrong token", Method: http.MethodGet,
			URL:            "/webhooks/whatsapp/" + inboxID + "?hub.mode=subscribe&hub.verify_token=nope&hub.challenge=4242",
			ExpectedStatus: 403, NotExpectedContent: []string{"4242"}, ExpectedContent: []string{"Verification failed"}, TestAppFactory: factory,
		},
		{
			Name: "unknown inbox", Method: http.MethodPost, URL: "/webhooks/whatsapp/missing",
			Body: strings.NewReader(body), Headers: map[string]string{"X-Hub-Signature-256": sign(body)},
			ExpectedStatus: 404, ExpectedContent: []string{`"status":404`}, TestAppFactory: factory,
		},
		{
			Name: "bad signature", Method: http.MethodPost, URL: "/webhooks/whatsapp/" + inboxID,
			Body: strings.NewReader(body), Headers: map[string]string{"X-Hub-Signature-256": "sha256=00"},
			ExpectedStatus: 403, ExpectedContent: []string{"Signature check failed"}, TestAppFactory: factory,
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				if countJobs(t, app) != 0 {
					t.Fatal("an unsigned delivery must not be queued")
				}
			},
		},
		{
			Name: "signed delivery is queued", Method: http.MethodPost, URL: "/webhooks/whatsapp/" + inboxID,
			Body: strings.NewReader(body), Headers: map[string]string{"X-Hub-Signature-256": sign(body)},
			ExpectedStatus: 200, ExpectedContent: []string{`"status":"ok"`}, TestAppFactory: factory,
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				if countJobs(t, app) != 1 {
					t.Fatal("the delivery must be queued")
				}
			},
		},
		{
			Name: "signed non-JSON is accepted and dropped", Method: http.MethodPost, URL: "/webhooks/whatsapp/" + inboxID,
			Body: strings.NewReader("garbage"), Headers: map[string]string{"X-Hub-Signature-256": sign("garbage")},
			ExpectedStatus: 200, ExpectedContent: []string{`"status":"ok"`}, TestAppFactory: factory,
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				if countJobs(t, app) != 0 {
					t.Fatal("non-JSON must not be queued")
				}
			},
		},
	}
	for _, s := range scenarios {
		s.Test(t)
	}
}
