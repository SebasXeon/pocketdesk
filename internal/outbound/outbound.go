// Adapted from LibreDesk (https://github.com/abhinavxd/libredesk), AGPL-3.0.
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package outbound sends replies to WhatsApp.
//
// A reply from an agent, an automation or the AI is stored as a pending
// message and queued as an "outbound_send" job in the conversation's lane,
// so one conversation's messages go out in order. The job sends to the
// contact's phone number when known, else to its BSUID (which the client
// puts in the "recipient" field). Free-form messages need the 24-hour
// customer service window to be open; templates do not.
package outbound

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/filesystem"

	"github.com/SebasXeon/pocketdesk/internal/crypto"
	"github.com/SebasXeon/pocketdesk/internal/events"
	"github.com/SebasXeon/pocketdesk/internal/inboxes"
	"github.com/SebasXeon/pocketdesk/internal/jobs"
	"github.com/SebasXeon/pocketdesk/internal/store"
	"github.com/SebasXeon/pocketdesk/internal/whatsapp"
)

// Job kinds handled by this package.
const (
	SendJob     = "outbound_send"
	MarkReadJob = "whatsapp_mark_read"
	SyncJob     = "whatsapp_template_sync"
)

// MaxBodyLen is WhatsApp's limit for a text message body.
const MaxBodyLen = 4096

var (
	// ErrWindowClosed means the 24-hour window is closed: only templates can be sent.
	ErrWindowClosed = errors.New("the 24-hour WhatsApp window is closed: send a template instead")
	// ErrEmpty means a reply has no text and no attachments.
	ErrEmpty = errors.New("the message is empty")
	// ErrTooLong means the text exceeds WhatsApp's limit.
	ErrTooLong = fmt.Errorf("the message is longer than %d characters", MaxBodyLen)
	// ErrBlocked means the contact is blocked.
	ErrBlocked = errors.New("the contact is blocked")
)

// Sender stores replies and sends queued messages.
type Sender struct {
	App    core.App
	Cipher *crypto.Cipher
	Client *whatsapp.Client
	Queue  *jobs.Queue
	Emit   events.Emitter
	Log    *slog.Logger
	Now    func() time.Time
}

// New returns a Sender.
func New(app core.App, c *crypto.Cipher, client *whatsapp.Client, q *jobs.Queue, emit events.Emitter) *Sender {
	if emit == nil {
		emit = events.Discard
	}
	return &Sender{App: app, Cipher: c, Client: client, Queue: q, Emit: emit,
		Log: app.Logger().With("component", "whatsapp_outbound"), Now: time.Now}
}

// Register adds the job handlers to q.
func (s *Sender) Register(q *jobs.Queue) {
	q.Register(SendJob, s.handleSend)
	q.Register(MarkReadJob, s.handleMarkRead)
	q.Register(SyncJob, s.handleSync)
}

// Author says who writes a message.
type Author struct {
	Type  string // user, ai or system
	User  string // users id when Type is user
	AI    string // ai_agents id when Type is ai
	Rule  string // automation_rules id when an automation wrote it
	Depth int    // automation/AI depth of the triggering event
}

// Reply is a message to store and, unless it is a private note, send.
type Reply struct {
	Body        string
	Note        bool
	Attachments []*filesystem.File
	Author      Author
}

// actor maps an author to the event actor.
func (a Author) actor() (string, string) {
	switch a.Type {
	case "user":
		return events.ActorUser, a.User
	case "ai":
		return events.ActorAI, a.AI
	}
	return events.ActorAutomation, a.Rule
}

// Send stores a reply in the conversation. An outgoing reply is queued for
// sending; a note is only stored. A human reply pauses the AI on the
// conversation, so the AI never talks over an agent.
func (s *Sender) Send(conv *core.Record, r Reply) (*core.Record, error) {
	r.Body = strings.TrimSpace(r.Body)
	if r.Body == "" && len(r.Attachments) == 0 {
		return nil, ErrEmpty
	}
	if len([]rune(r.Body)) > MaxBodyLen {
		return nil, ErrTooLong
	}
	if !r.Note {
		if err := s.checkCanSend(conv); err != nil {
			return nil, err
		}
	}
	var msg *core.Record
	err := s.App.RunInTransaction(func(tx core.App) error {
		conv, err := tx.FindRecordById("conversations", conv.Id)
		if err != nil {
			return err
		}
		msg, err = store.NewMessage(tx, conv)
		if err != nil {
			return err
		}
		setAuthor(msg, r.Author)
		msg.Set("body", r.Body)
		msg.Set("kind", kindFor(r))
		if len(r.Attachments) > 0 {
			msg.Set("attachments", r.Attachments)
		}
		if r.Note {
			msg.Set("direction", "note")
		} else {
			msg.Set("direction", "out")
			msg.Set("status", "pending")
		}
		if err := tx.Save(msg); err != nil {
			return err
		}
		if r.Author.Type == "user" && !r.Note {
			conv.Set("ai_paused", true)
		}
		if err := store.TouchForMessage(tx, conv, msg, s.Now()); err != nil {
			return err
		}
		if r.Note {
			return nil
		}
		return s.queueAndEmit(tx, conv, msg, r.Author)
	})
	return msg, err
}

// Activity stores a system note visible in the thread (e.g. "AI handed off").
func (s *Sender) Activity(app core.App, convID, body string) error {
	conv, err := app.FindRecordById("conversations", convID)
	if err != nil {
		return err
	}
	msg, err := store.NewMessage(app, conv)
	if err != nil {
		return err
	}
	msg.Set("direction", "activity")
	msg.Set("sender_type", "system")
	msg.Set("kind", "text")
	msg.Set("body", body)
	return app.Save(msg)
}

// Template sends an approved template; it works outside the 24-hour window.
func (s *Sender) Template(conv *core.Record, templateID string, params map[string]string, a Author) (*core.Record, error) {
	if err := s.checkContact(conv); err != nil {
		return nil, err
	}
	tpl, err := s.App.FindRecordById("wa_templates", templateID)
	if err != nil || tpl.GetString("inbox") != conv.GetString("inbox") {
		return nil, errors.New("template not found for this inbox")
	}
	if !strings.EqualFold(tpl.GetString("status"), "APPROVED") {
		return nil, errors.New("only approved templates can be sent")
	}
	var comps []whatsapp.TemplateComponent
	if err := tpl.UnmarshalJSONField("components", &comps); err != nil {
		return nil, err
	}
	parts := whatsapp.TemplateSendParts{Params: params}
	var body string
	for _, c := range comps {
		switch strings.ToUpper(c.Type) {
		case "HEADER":
			if c.Format != "" && !strings.EqualFold(c.Format, "TEXT") {
				return nil, errors.New("templates with a media header are not supported yet")
			}
			parts.HeaderType = "TEXT"
			parts.HeaderContent = c.Text
		case "BODY":
			parts.BodyContent = c.Text
			body = c.Text
		case "BUTTONS":
			parts.Buttons = c.Buttons
		}
	}
	for _, p := range whatsapp.OrderedPlaceholders(body) {
		v := params["body:"+p]
		if v == "" {
			return nil, fmt.Errorf("missing value for template variable {{%s}}", p)
		}
		body = strings.ReplaceAll(body, "{{"+p+"}}", v)
	}
	sendComps := whatsapp.BuildSendComponents(parts)

	var msg *core.Record
	err = s.App.RunInTransaction(func(tx core.App) error {
		conv, err := tx.FindRecordById("conversations", conv.Id)
		if err != nil {
			return err
		}
		msg, err = store.NewMessage(tx, conv)
		if err != nil {
			return err
		}
		setAuthor(msg, a)
		msg.Set("direction", "out")
		msg.Set("status", "pending")
		msg.Set("kind", "template")
		msg.Set("body", body)
		msg.Set("meta", map[string]any{"template": map[string]any{
			"name": tpl.GetString("name"), "language": tpl.GetString("language"), "components": sendComps,
		}})
		if err := tx.Save(msg); err != nil {
			return err
		}
		if a.Type == "user" {
			conv.Set("ai_paused", true)
		}
		if err := store.TouchForMessage(tx, conv, msg, s.Now()); err != nil {
			return err
		}
		return s.queueAndEmit(tx, conv, msg, a)
	})
	return msg, err
}

func (s *Sender) queueAndEmit(tx core.App, conv, msg *core.Record, a Author) error {
	if _, err := s.Queue.Enqueue(tx, SendJob, map[string]string{"message_id": msg.Id},
		jobs.Options{Lane: "conv:" + conv.Id, MaxAttempts: 8}); err != nil {
		return err
	}
	actor, actorID := a.actor()
	return s.Emit(tx, events.Event{Name: events.MessageOutgoing, ConversationID: conv.Id, MessageID: msg.Id,
		Actor: actor, ActorID: actorID, Depth: a.Depth})
}

func setAuthor(msg *core.Record, a Author) {
	switch a.Type {
	case "user":
		msg.Set("sender_type", "user")
		msg.Set("sender_user", a.User)
	case "ai":
		msg.Set("sender_type", "ai")
		msg.Set("sender_ai", a.AI)
	default:
		msg.Set("sender_type", "system")
	}
}

func kindFor(r Reply) string {
	if len(r.Attachments) == 0 {
		return "text"
	}
	return mediaType(mimeOf(r.Attachments[0].OriginalName))
}

func (s *Sender) checkContact(conv *core.Record) error {
	contact, err := s.App.FindRecordById("contacts", conv.GetString("contact"))
	if err != nil {
		return err
	}
	if contact.GetBool("blocked") {
		return ErrBlocked
	}
	return nil
}

func (s *Sender) checkCanSend(conv *core.Record) error {
	if err := s.checkContact(conv); err != nil {
		return err
	}
	open, err := store.WindowOpen(s.App, conv.GetString("contact"), conv.GetString("inbox"), s.Now())
	if err != nil {
		return err
	}
	if !open {
		return ErrWindowClosed
	}
	return nil
}

// WindowExpiry returns when the conversation's 24-hour window closes (zero
// if it was never opened).
func (s *Sender) WindowExpiry(conv *core.Record) (time.Time, error) {
	at, err := store.LastInboundAt(s.App, conv.GetString("contact"), conv.GetString("inbox"))
	if err != nil || at.IsZero() {
		return time.Time{}, err
	}
	return at.Add(store.WindowDuration), nil
}

// handleSend sends one queued message. Meta's 429 and 5xx answers retry the
// job; any other failure marks the message failed with Meta's reason.
func (s *Sender) handleSend(ctx context.Context, job *jobs.Job) error {
	var p struct {
		MessageID string `json:"message_id"`
	}
	if err := json.Unmarshal(job.Payload, &p); err != nil {
		return jobs.Drop(err)
	}
	msg, err := s.App.FindRecordById("messages", p.MessageID)
	if err != nil {
		return jobs.Drop(fmt.Errorf("message %s: %w", p.MessageID, err))
	}
	if msg.GetString("status") != "pending" {
		return nil // already sent by an earlier attempt
	}
	conv, err := s.App.FindRecordById("conversations", msg.GetString("conversation"))
	if err != nil {
		return jobs.Drop(err)
	}
	inbox, err := s.App.FindRecordById("inboxes", conv.GetString("inbox"))
	if err != nil {
		return jobs.Drop(err)
	}
	if !inbox.GetBool("enabled") {
		return s.fail(msg, "the inbox is disabled")
	}
	acc, err := inboxes.Account(s.Cipher, inbox)
	if err != nil {
		return s.fail(msg, "the inbox credentials cannot be read: "+err.Error())
	}
	to, err := store.OutboundIdentity(s.App, conv.GetString("contact"), store.ChannelWhatsApp)
	if err != nil {
		return err
	}
	if to == "" {
		return s.fail(msg, "the contact has no WhatsApp number or user ID")
	}
	isTemplate := msg.GetString("kind") == "template"
	if !isTemplate {
		if open, err := store.WindowOpen(s.App, conv.GetString("contact"), conv.GetString("inbox"), s.Now()); err != nil {
			return err
		} else if !open {
			return s.fail(msg, ErrWindowClosed.Error())
		}
	}

	wamid, err := s.deliver(ctx, acc, to, msg, isTemplate)
	if err != nil {
		var me *whatsapp.MetaAPIError
		if errors.As(err, &me) {
			if me.StatusCode == http.StatusUnauthorized || me.Code == 190 {
				inbox.Set("auth_error", true)
				_ = s.App.Save(inbox)
			}
			if me.StatusCode == http.StatusTooManyRequests || me.StatusCode >= 500 {
				return err
			}
			reason := me.UserMsg
			if reason == "" {
				reason = me.Message
			}
			return s.fail(msg, reason)
		}
		if job.Attempts >= job.MaxAttempts {
			return s.fail(msg, err.Error())
		}
		return err
	}
	msg.Set("wa_message_id", wamid)
	msg.Set("status", "sent")
	msg.Set("error", "")
	if err := s.App.Save(msg); err != nil {
		// Meta has accepted the message, so a retry would send it twice. Keep it
		// marked sent without the id (status updates then cannot match it), and
		// never retry the job.
		s.Log.Error("whatsapp message sent but its id could not be saved", "message", msg.Id, "wamid", wamid, "error", err)
		msg.Set("wa_message_id", "")
		if err := s.App.Save(msg); err != nil {
			return jobs.Drop(fmt.Errorf("message %s was sent as %s but could not be saved: %w", msg.Id, wamid, err))
		}
	}
	return nil
}

func (s *Sender) deliver(ctx context.Context, acc whatsapp.Account, to string, msg *core.Record, isTemplate bool) (string, error) {
	if isTemplate {
		var meta struct {
			Template struct {
				Name       string           `json:"name"`
				Language   string           `json:"language"`
				Components []map[string]any `json:"components"`
			} `json:"template"`
		}
		if err := msg.UnmarshalJSONField("meta", &meta); err != nil {
			return "", err
		}
		return s.Client.SendTemplate(ctx, acc, to, meta.Template.Name, meta.Template.Language, meta.Template.Components)
	}
	body := msg.GetString("body")
	files := msg.GetStringSlice("attachments")
	if len(files) == 0 {
		return s.Client.SendText(ctx, acc, to, body, "")
	}
	fsys, err := s.App.NewFilesystem()
	if err != nil {
		return "", err
	}
	defer fsys.Close()
	var first string
	for i, name := range files {
		content, err := readFile(fsys, msg.BaseFilesPath()+"/"+name)
		if err != nil {
			return "", err
		}
		mime := mimeOf(name)
		mediaID, err := s.Client.UploadMedia(ctx, acc, content, mime, name)
		if err != nil {
			return "", err
		}
		caption := ""
		if i == 0 {
			caption = body
		}
		typ := mediaType(mime)
		if caption != "" && typ == "audio" {
			// Audio cannot carry a caption: send the text first.
			if _, err := s.Client.SendText(ctx, acc, to, caption, ""); err != nil {
				return "", err
			}
			caption = ""
		}
		id, err := s.Client.SendMedia(ctx, acc, to, typ, mediaID, caption, name, "")
		if err != nil {
			return "", err
		}
		if first == "" {
			first = id
		}
	}
	return first, nil
}

func readFile(fsys *filesystem.System, key string) ([]byte, error) {
	r, err := fsys.GetReader(key)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}

func (s *Sender) fail(msg *core.Record, reason string) error {
	s.Log.Warn("whatsapp send failed", "message", msg.Id, "reason", reason)
	msg.Set("status", "failed")
	msg.Set("error", reason)
	return s.App.Save(msg)
}

// MarkRead queues read receipts for the conversation's latest inbound
// message and clears its unread count.
func (s *Sender) MarkRead(conv *core.Record) error {
	if conv.GetInt("unread_count") == 0 {
		return nil
	}
	conv.Set("unread_count", 0)
	if err := s.App.Save(conv); err != nil {
		return err
	}
	_, err := s.Queue.Enqueue(s.App, MarkReadJob, map[string]string{"conversation_id": conv.Id},
		jobs.Options{DedupeKey: "read:" + conv.Id, MaxAttempts: 3})
	return err
}

func (s *Sender) handleMarkRead(ctx context.Context, job *jobs.Job) error {
	var p struct {
		ConversationID string `json:"conversation_id"`
	}
	if err := json.Unmarshal(job.Payload, &p); err != nil {
		return jobs.Drop(err)
	}
	recs, err := s.App.FindRecordsByFilter("messages", "conversation = {:c} && direction = 'in' && wa_message_id != ''",
		"-created", 1, 0, dbx.Params{"c": p.ConversationID})
	if err != nil || len(recs) == 0 {
		return err
	}
	inbox, err := s.App.FindRecordById("inboxes", recs[0].GetString("inbox"))
	if err != nil {
		return jobs.Drop(err)
	}
	acc, err := inboxes.Account(s.Cipher, inbox)
	if err != nil {
		return jobs.Drop(err)
	}
	if err := s.Client.MarkRead(ctx, acc, recs[0].GetString("wa_message_id")); err != nil {
		var me *whatsapp.MetaAPIError
		if errors.As(err, &me) && me.StatusCode < 500 && me.StatusCode != http.StatusTooManyRequests {
			return jobs.Drop(err)
		}
		return err
	}
	return nil
}

// QueueTemplateSync schedules a template sync for an inbox.
func (s *Sender) QueueTemplateSync(app core.App, inboxID string) error {
	_, err := s.Queue.Enqueue(app, SyncJob, map[string]string{"inbox_id": inboxID},
		jobs.Options{DedupeKey: "tplsync:" + inboxID, MaxAttempts: 3})
	return err
}

func (s *Sender) handleSync(ctx context.Context, job *jobs.Job) error {
	var p struct {
		InboxID string `json:"inbox_id"`
	}
	if err := json.Unmarshal(job.Payload, &p); err != nil {
		return jobs.Drop(err)
	}
	_, err := s.SyncTemplates(ctx, p.InboxID)
	return err
}

// SyncTemplates replaces the inbox's stored templates with Meta's list.
func (s *Sender) SyncTemplates(ctx context.Context, inboxID string) (int, error) {
	inbox, err := s.App.FindRecordById("inboxes", inboxID)
	if err != nil {
		return 0, err
	}
	if inbox.GetString("waba_id") == "" {
		return 0, errors.New("the inbox has no WhatsApp Business Account ID")
	}
	acc, err := inboxes.Account(s.Cipher, inbox)
	if err != nil {
		return 0, err
	}
	list, err := s.Client.FetchTemplates(ctx, acc)
	if err != nil {
		return 0, err
	}
	col, err := s.App.FindCollectionByNameOrId("wa_templates")
	if err != nil {
		return 0, err
	}
	err = s.App.RunInTransaction(func(tx core.App) error {
		existing, err := tx.FindRecordsByFilter("wa_templates", "inbox = {:i}", "", 0, 0, dbx.Params{"i": inboxID})
		if err != nil {
			return err
		}
		byKey := map[string]*core.Record{}
		for _, r := range existing {
			byKey[r.GetString("name")+"|"+r.GetString("language")] = r
		}
		for _, t := range list {
			key := t.Name + "|" + t.Language
			r := byKey[key]
			if r == nil {
				r = core.NewRecord(col)
				r.Set("inbox", inboxID)
				r.Set("name", t.Name)
				r.Set("language", t.Language)
			}
			delete(byKey, key)
			r.Set("meta_id", fmt.Sprint(t.ID))
			r.Set("category", t.Category)
			r.Set("status", t.Status)
			r.Set("components", t.Components)
			if err := tx.Save(r); err != nil {
				return err
			}
		}
		for _, gone := range byKey {
			if err := tx.Delete(gone); err != nil {
				return err
			}
		}
		return nil
	})
	return len(list), err
}

// mimeOf guesses a file's content type from its name.
func mimeOf(name string) string {
	ext := strings.ToLower(name[strings.LastIndex(name, ".")+1:])
	switch ext {
	case "jpg", "jpeg":
		return "image/jpeg"
	case "png":
		return "image/png"
	case "webp":
		return "image/webp"
	case "mp4":
		return "video/mp4"
	case "3gp":
		return "video/3gpp"
	case "mp3":
		return "audio/mpeg"
	case "ogg", "opus":
		return "audio/ogg"
	case "aac":
		return "audio/aac"
	case "amr":
		return "audio/amr"
	case "m4a":
		return "audio/mp4"
	case "pdf":
		return "application/pdf"
	case "txt":
		return "text/plain"
	case "doc":
		return "application/msword"
	case "docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case "xls":
		return "application/vnd.ms-excel"
	case "xlsx":
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	}
	return "application/octet-stream"
}

// mediaType maps a content type to the WhatsApp media type. Formats
// WhatsApp cannot show inline are sent as documents.
func mediaType(mime string) string {
	switch mime {
	case "image/jpeg", "image/png":
		return "image"
	case "image/webp":
		return "sticker"
	case "video/mp4", "video/3gpp":
		return "video"
	case "audio/mpeg", "audio/ogg", "audio/aac", "audio/amr", "audio/mp4":
		return "audio"
	}
	return "document"
}
