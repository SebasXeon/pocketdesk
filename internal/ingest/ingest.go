// Adapted from LibreDesk (https://github.com/abhinavxd/libredesk), AGPL-3.0.
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package ingest turns WhatsApp webhook deliveries into contacts,
// conversations and messages.
//
// The webhook handler only verifies the signature and queues the raw body
// as a "whatsapp_payload" job. The job handler here parses it. Entries that
// can never succeed (malformed JSON, no message id, no sender, an unknown
// inbox, a blocked contact, ignored types) are dropped for good; only
// transient failures (database, media download) return an error so the job
// retries.
//
// Contacts are keyed by any of their channel identities: the phone number
// (wa_id) or the business-scoped user ID (BSUID). Messages from one sender
// are serialized by a per-sender lock. Identity-change events
// (user_changed_number, user_changed_user_id) take the exclusive side of an
// RWMutex that message ingestion holds shared, so they never interleave with
// a message for the customer being renamed.
package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/filesystem"

	"github.com/SebasXeon/pocketdesk/internal/crypto"
	"github.com/SebasXeon/pocketdesk/internal/events"
	"github.com/SebasXeon/pocketdesk/internal/inboxes"
	"github.com/SebasXeon/pocketdesk/internal/jobs"
	"github.com/SebasXeon/pocketdesk/internal/keyedlock"
	"github.com/SebasXeon/pocketdesk/internal/store"
	"github.com/SebasXeon/pocketdesk/internal/whatsapp"
)

// JobKind is the job kind of a queued webhook delivery.
const JobKind = "whatsapp_payload"

const (
	// statusNotFoundGrace bounds retries of a status for a message not stored
	// yet; older events reference a message that will never exist here.
	statusNotFoundGrace = 30 * time.Minute

	mediaAttemptTimeout = 3 * time.Minute
	mediaMaxAttempts    = 3
	defaultMaxMedia     = 100 << 20
)

// Payload is the queued job: the inbox from the callback URL and Meta's raw body.
type Payload struct {
	InboxID string          `json:"inbox_id"`
	Body    json.RawMessage `json:"body"`
}

// Ingester processes queued webhook deliveries.
type Ingester struct {
	App    core.App
	Cipher *crypto.Cipher
	Client *whatsapp.Client
	Emit   events.Emitter
	Log    *slog.Logger

	// MaxMediaBytes caps inbound media; larger files become a placeholder.
	MaxMediaBytes int64
	// MediaRetryDelay is the pause between in-process download attempts.
	MediaRetryDelay time.Duration
	// Now returns the current time (tests override it).
	Now func() time.Time

	senders keyedlock.Locks
	convs   keyedlock.Locks
	// identity is held shared by message ingestion and exclusively by
	// identity-change events.
	identity sync.RWMutex
}

// New returns an Ingester with defaults.
func New(app core.App, c *crypto.Cipher, client *whatsapp.Client, emit events.Emitter) *Ingester {
	if emit == nil {
		emit = events.Discard
	}
	return &Ingester{
		App: app, Cipher: c, Client: client, Emit: emit,
		Log:             app.Logger().With("component", "whatsapp_ingest"),
		MaxMediaBytes:   defaultMaxMedia,
		MediaRetryDelay: 2 * time.Second,
		Now:             time.Now,
	}
}

// HandleJob is the jobs.Handler for JobKind.
func (in *Ingester) HandleJob(ctx context.Context, job *jobs.Job) error {
	var p Payload
	if err := json.Unmarshal(job.Payload, &p); err != nil {
		return jobs.Drop(fmt.Errorf("undecodable job: %w", err))
	}
	parsed, err := whatsapp.ParsePayload(p.Body)
	if err != nil {
		return jobs.Drop(fmt.Errorf("unparseable webhook payload: %w", err))
	}
	return in.Process(ctx, p.InboxID, parsed)
}

// Process ingests every message and status in a payload. Errors are joined;
// any error retries the whole delivery, and every step is idempotent.
func (in *Ingester) Process(ctx context.Context, urlInboxID string, payload *whatsapp.WebhookPayload) error {
	var errs []error
	for _, part := range splitByChange(payload) {
		phoneNumberID := part.Entry[0].Changes[0].Value.Metadata.PhoneNumberID
		for _, m := range part.ExtractMessages() {
			if err := in.Message(ctx, urlInboxID, m); err != nil {
				in.Log.Error("ingesting whatsapp message", "wa_message_id", m.ID, "error", err)
				errs = append(errs, err)
			}
		}
		statuses := part.ExtractStatuses()
		if len(statuses) == 0 {
			continue
		}
		inbox, err := inboxes.Resolve(in.App, urlInboxID, phoneNumberID)
		if errors.Is(err, inboxes.ErrNoInbox) {
			in.Log.Warn("dropping whatsapp statuses: no enabled inbox", "phone_number_id", phoneNumberID)
			continue
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, st := range statuses {
			if err := in.Status(inbox.Id, st); err != nil {
				in.Log.Error("applying whatsapp status", "wa_message_id", st.MessageID, "status", st.Status, "error", err)
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// splitByChange returns one payload per change, so each change's metadata
// (its phone_number_id) stays attached to its messages and statuses.
func splitByChange(p *whatsapp.WebhookPayload) []*whatsapp.WebhookPayload {
	var out []*whatsapp.WebhookPayload
	for _, e := range p.Entry {
		for _, c := range e.Changes {
			out = append(out, &whatsapp.WebhookPayload{
				Object: p.Object,
				Entry:  []whatsapp.WebhookEntry{{ID: e.ID, Changes: []whatsapp.WebhookChange{c}}},
			})
		}
	}
	return out
}

// SenderIdentities returns the sender's identifiers: phone number (wa_id)
// first, then the BSUID.
func SenderIdentities(m whatsapp.ParsedMessage) []string {
	var out []string
	if m.From != "" {
		out = append(out, m.From)
	}
	if m.FromUserID != "" && m.FromUserID != m.From {
		out = append(out, m.FromUserID)
	}
	return out
}

// senderLockKey prefers the BSUID, which Meta sends on every message, so a
// sender's messages with and without a phone number share one lock.
func senderLockKey(m whatsapp.ParsedMessage) string {
	if m.FromUserID != "" {
		return m.FromUserID
	}
	return m.From
}

// Message ingests one inbound message.
func (in *Ingester) Message(ctx context.Context, urlInboxID string, m whatsapp.ParsedMessage) error {
	// A redelivery carries the same payload, so a malformed message can never succeed.
	if m.ID == "" {
		in.Log.Warn("dropping whatsapp message without an id", "type", m.Type)
		return nil
	}
	switch m.Type {
	case "reaction", "ephemeral", "request_welcome":
		// These would land as placeholder rows and reset the 24h window.
		return nil
	case "system":
		return in.SystemEvent(m)
	}
	identities := SenderIdentities(m)
	if len(identities) == 0 {
		in.Log.Warn("dropping whatsapp message without a sender", "wa_message_id", m.ID)
		return nil
	}

	in.identity.RLock()
	defer in.identity.RUnlock()
	defer in.senders.Lock(senderLockKey(m))()

	inbox, err := inboxes.Resolve(in.App, urlInboxID, m.PhoneNumberID)
	if errors.Is(err, inboxes.ErrNoInbox) {
		in.Log.Warn("dropping whatsapp message: no enabled inbox", "phone_number_id", m.PhoneNumberID, "wa_message_id", m.ID)
		return nil
	}
	if err != nil {
		return fmt.Errorf("resolving inbox: %w", err)
	}

	contactID, err := store.UpsertContactByIdentities(in.App, in.Log, store.ChannelWhatsApp, identities, m.ContactName, m.From)
	if err != nil {
		return fmt.Errorf("resolving contact: %w", err)
	}
	contact, err := in.App.FindRecordById("contacts", contactID)
	if err != nil {
		return err
	}
	if contact.GetBool("blocked") {
		return nil
	}

	// Skip the media download when the message is already stored (retries,
	// Meta redeliveries), but still move the window forward.
	if existing, err := store.MessageByWAID(in.App, inbox.Id, m.ID); err != nil {
		return err
	} else if existing != nil {
		return store.AdvanceWindow(in.App, existing.GetString("conversation"), m.Timestamp)
	}

	files, err := in.fetchMedia(ctx, inbox, m)
	if err != nil {
		return fmt.Errorf("downloading whatsapp media: %w", err)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}

	defer in.convs.Lock(contactID + ":" + inbox.Id)()

	var evs []events.Event
	err = in.App.RunInTransaction(func(tx core.App) error {
		evs = nil
		conv, err := store.OpenConversation(tx, contactID, inbox.Id)
		if err != nil {
			return err
		}
		if conv == nil {
			if conv, err = store.CreateConversation(tx, contactID, inbox.Id); err != nil {
				return err
			}
			evs = append(evs, events.Event{Name: events.ConversationCreated, ConversationID: conv.Id, Actor: events.ActorContact, ActorID: contactID})
		}
		msg, err := store.NewMessage(tx, conv)
		if err != nil {
			return err
		}
		body := TextPreview(m)
		// The "[image]"-style placeholder stays only when the download failed.
		if m.Text == "" && m.Caption == "" && len(files) > 0 {
			body = ""
		}
		msg.Set("direction", "in")
		msg.Set("sender_type", "contact")
		msg.Set("kind", Kind(m.Type))
		msg.Set("body", body)
		msg.Set("wa_message_id", m.ID)
		msg.Set("reply_to_wa_id", m.ContextID)
		msg.Set("status", "received")
		msg.Set("meta", inboundMeta(m))
		if len(files) > 0 {
			msg.Set("attachments", files)
		}
		if err := tx.Save(msg); err != nil {
			return err
		}
		at := m.Timestamp
		if at.IsZero() {
			at = in.Now()
		}
		if err := store.TouchForMessage(tx, conv, msg, at); err != nil {
			return err
		}
		evs = append(evs, events.Event{Name: events.MessageIncoming, ConversationID: conv.Id, MessageID: msg.Id, Actor: events.ActorContact, ActorID: contactID})
		for _, e := range evs {
			if err := in.Emit(tx, e); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil && isUniqueViolation(err) {
		// A concurrent delivery stored the same message first.
		return nil
	}
	return err
}

// fetchMedia downloads the message's media. A permanent failure (too large,
// gone, empty) returns no files so a placeholder is stored; a transient one
// returns an error so the job retries.
func (in *Ingester) fetchMedia(ctx context.Context, inbox *core.Record, m whatsapp.ParsedMessage) ([]*filesystem.File, error) {
	if m.MediaID == "" || in.Client == nil {
		return nil, nil
	}
	acc, err := inboxes.Account(in.Cipher, inbox)
	if err != nil {
		return nil, err
	}
	var (
		info whatsapp.MediaInfo
		body []byte
	)
	for attempt := 1; ; attempt++ {
		actx, cancel := context.WithTimeout(ctx, mediaAttemptTimeout)
		info, err = in.Client.GetMediaURL(actx, acc, m.MediaID)
		if err == nil {
			if whatsapp.MediaExceedsCap(info, in.MaxMediaBytes) {
				cancel()
				in.Log.Warn("whatsapp media too large, storing placeholder", "media_id", m.MediaID, "size", info.FileSize)
				return nil, nil
			}
			body, err = in.Client.DownloadMedia(actx, acc, info.URL, in.MaxMediaBytes)
		}
		cancel()
		if err == nil {
			break
		}
		if errors.Is(err, whatsapp.ErrMediaTooLarge) {
			in.Log.Warn("whatsapp media too large, storing placeholder", "media_id", m.MediaID)
			return nil, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if attempt >= mediaMaxAttempts {
			if IsPermanentMediaError(err) {
				in.Log.Warn("whatsapp media unavailable, storing placeholder", "media_id", m.MediaID, "error", err)
				return nil, nil
			}
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(in.MediaRetryDelay):
		}
	}
	if len(body) == 0 {
		in.Log.Warn("whatsapp media empty, storing placeholder", "media_id", m.MediaID)
		return nil, nil
	}
	mime := info.MimeType
	if mime == "" {
		mime = m.MediaMimeType
	}
	name := m.Filename
	if name == "" {
		name = DefaultMediaFilename(m.Type, mime)
	}
	f, err := filesystem.NewFileFromBytes(body, name)
	if err != nil {
		return nil, err
	}
	return []*filesystem.File{f}, nil
}

// IsPermanentMediaError reports whether a media download error will not go
// away on retry. 408, 429, 401 and 403 (fixed by replacing the token) and
// 5xx are transient.
func IsPermanentMediaError(err error) bool {
	var me *whatsapp.MetaAPIError
	if errors.As(err, &me) {
		switch me.StatusCode {
		case http.StatusRequestTimeout, http.StatusTooManyRequests, http.StatusUnauthorized, http.StatusForbidden:
			return false
		}
		return me.StatusCode >= 400 && me.StatusCode < 500
	}
	var netErr net.Error
	if errors.As(err, &netErr) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	return true
}

// Kind maps a WhatsApp message type to a message kind.
func Kind(waType string) string {
	switch waType {
	case "text", "image", "video", "document", "sticker", "location", "contacts", "interactive", "button":
		return waType
	case "audio", "voice":
		return "audio"
	}
	return "unsupported"
}

// TextPreview is the stored body of an inbound message.
func TextPreview(m whatsapp.ParsedMessage) string {
	if m.Text != "" {
		return m.Text
	}
	if m.Caption != "" {
		return m.Caption
	}
	switch m.Type {
	case "image", "video", "document", "sticker":
		return "[" + m.Type + "]"
	case "audio", "voice":
		return "[audio]"
	case "unsupported":
		// Meta does not deliver some types (e.g. animated stickers) to the Cloud API.
		return "[unsupported message: not delivered by WhatsApp]"
	}
	return "[whatsapp message]"
}

// DefaultMediaFilename names a media file that arrived without a name.
func DefaultMediaFilename(waType, mime string) string {
	if i := strings.Index(mime, ";"); i >= 0 {
		mime = strings.TrimSpace(mime[:i])
	}
	ext := "bin"
	if i := strings.LastIndex(mime, "/"); i >= 0 && i+1 < len(mime) {
		ext = mime[i+1:]
	}
	switch waType {
	case "image", "video", "document", "sticker":
		return waType + "." + ext
	case "audio", "voice":
		return "audio." + ext
	}
	return "attachment." + ext
}

func inboundMeta(m whatsapp.ParsedMessage) map[string]any {
	meta := map[string]any{"wa_type": m.Type}
	if m.FromUserID != "" {
		meta["from_user_id"] = m.FromUserID
	}
	if m.ButtonReplyID != "" {
		meta["button_reply_id"] = m.ButtonReplyID
	}
	if m.ListReplyID != "" {
		meta["list_reply_id"] = m.ListReplyID
	}
	if m.Type == "unsupported" {
		meta["wa_unsupported"] = true
	}
	return meta
}

func isUniqueViolation(err error) bool {
	s := err.Error()
	return strings.Contains(s, "UNIQUE constraint failed") || strings.Contains(s, "validation_not_unique")
}
