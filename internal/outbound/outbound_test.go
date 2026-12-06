// SPDX-License-Identifier: AGPL-3.0-or-later

package outbound

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/filesystem"

	"github.com/SebasXeon/pocketdesk/internal/crypto"
	"github.com/SebasXeon/pocketdesk/internal/events"
	"github.com/SebasXeon/pocketdesk/internal/jobs"
	"github.com/SebasXeon/pocketdesk/internal/secrets"
	"github.com/SebasXeon/pocketdesk/internal/testutil"
	"github.com/SebasXeon/pocketdesk/internal/whatsapp"
)

// meta is a fake Graph API that records message sends.
type meta struct {
	mu     sync.Mutex
	sends  []map[string]any
	status int // answer to /messages; 0 means 200
	srv    *httptest.Server
}

func newMeta(t *testing.T) *meta {
	m := &meta{}
	m.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/messages"):
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			m.mu.Lock()
			m.sends = append(m.sends, body)
			status := m.status
			m.mu.Unlock()
			if status != 0 {
				w.WriteHeader(status)
				io.WriteString(w, `{"error":{"message":"Recipient not allowed","error_user_msg":"recipient not in allowed list","code":131030}}`)
				return
			}
			io.WriteString(w, `{"messages":[{"id":"wamid.sent.1"}]}`)
		case strings.HasSuffix(r.URL.Path, "/media"):
			io.WriteString(w, `{"id":"MEDIA1"}`)
		case strings.HasSuffix(r.URL.Path, "/message_templates"):
			io.WriteString(w, `{"data":[{"id":"T1","name":"order_update","language":"en_US","category":"UTILITY","status":"APPROVED",
				"components":[{"type":"BODY","text":"Hi {{1}}, your order {{2}} shipped."}]}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"error":{"message":"not found"}}`)
		}
	}))
	t.Cleanup(m.srv.Close)
	return m
}

func (m *meta) last(t *testing.T) map[string]any {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.sends) == 0 {
		t.Fatal("nothing was sent")
	}
	return m.sends[len(m.sends)-1]
}

type fixture struct {
	app    core.App
	s      *Sender
	q      *jobs.Queue
	meta   *meta
	inbox  *core.Record
	events []events.Event
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	app := testutil.NewApp(t)
	c, _ := crypto.New(testutil.EncryptionKey)
	inbox := testutil.MustSave(t, app, "inboxes", map[string]any{"name": "T", "enabled": true, "phone_number_id": "PN1", "waba_id": "WABA1"})
	secrets.Set(c, inbox, "access_token", "tok")
	if err := app.Save(inbox); err != nil {
		t.Fatal(err)
	}
	f := &fixture{app: app, inbox: inbox, meta: newMeta(t)}
	client := whatsapp.New(nil)
	client.SetBaseURL(f.meta.srv.URL)
	f.q = jobs.New(app, 1)
	f.q.SetBackoff(func(int) time.Duration { return 0 })
	f.s = New(app, c, client, f.q, func(_ core.App, e events.Event) error {
		f.events = append(f.events, e)
		return nil
	})
	f.s.Register(f.q)
	return f
}

// conversation creates a contact with identities and a conversation whose
// customer last wrote at lastInbound (zero: never).
func (f *fixture) conversation(t *testing.T, lastInbound time.Time, identities ...string) *core.Record {
	t.Helper()
	contact := testutil.MustSave(t, f.app, "contacts", map[string]any{"name": "Jane"})
	for _, id := range identities {
		testutil.MustSave(t, f.app, "contact_identities", map[string]any{"contact": contact.Id, "channel": "whatsapp", "identifier": id})
	}
	fields := map[string]any{"contact": contact.Id, "inbox": f.inbox.Id, "status": "open"}
	if !lastInbound.IsZero() {
		fields["last_inbound_at"] = lastInbound
	}
	return testutil.MustSave(t, f.app, "conversations", fields)
}

func (f *fixture) drain(t *testing.T) {
	t.Helper()
	if err := f.q.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) reload(t *testing.T, r *core.Record) *core.Record {
	t.Helper()
	got, err := f.app.FindRecordById(r.Collection().Name, r.Id)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

var user = Author{Type: "user", User: ""}

func TestSendPrefersPhone(t *testing.T) {
	f := newFixture(t)
	conv := f.conversation(t, time.Now(), "CO.111", "15550001111")
	msg, err := f.s.Send(conv, Reply{Body: "Hello there", Author: Author{Type: "ai"}})
	if err != nil {
		t.Fatal(err)
	}
	f.drain(t)
	body := f.meta.last(t)
	if body["to"] != "15550001111" || body["recipient"] != nil {
		t.Fatalf("send body %v: want the phone in to", body)
	}
	got := f.reload(t, msg)
	if got.GetString("status") != "sent" || got.GetString("wa_message_id") != "wamid.sent.1" {
		t.Fatalf("message %v", got.PublicExport())
	}
	if len(f.events) != 1 || f.events[0].Name != events.MessageOutgoing || f.events[0].Actor != events.ActorAI {
		t.Fatalf("events %+v", f.events)
	}
}

func TestSendToBSUIDUsesRecipient(t *testing.T) {
	f := newFixture(t)
	conv := f.conversation(t, time.Now(), "CO.222")
	if _, err := f.s.Send(conv, Reply{Body: "hi", Author: user}); err != nil {
		t.Fatal(err)
	}
	f.drain(t)
	body := f.meta.last(t)
	if body["recipient"] != "CO.222" || body["to"] != nil {
		t.Fatalf("send body %v: want the BSUID in recipient", body)
	}
}

func TestWindowClosedBlocksFreeForm(t *testing.T) {
	f := newFixture(t)
	conv := f.conversation(t, time.Now().Add(-25*time.Hour), "15550001111")
	if _, err := f.s.Send(conv, Reply{Body: "late", Author: user}); !errors.Is(err, ErrWindowClosed) {
		t.Fatalf("want ErrWindowClosed, got %v", err)
	}
	never := f.conversation(t, time.Time{}, "15550002222")
	if _, err := f.s.Send(never, Reply{Body: "x", Author: user}); !errors.Is(err, ErrWindowClosed) {
		t.Fatalf("never-opened window: want ErrWindowClosed, got %v", err)
	}
	// Notes are internal and always allowed.
	if _, err := f.s.Send(conv, Reply{Body: "note", Note: true, Author: user}); err != nil {
		t.Fatal(err)
	}
	f.drain(t)
	if len(f.meta.sends) != 0 {
		t.Fatal("nothing may be sent")
	}
}

func TestHumanReplyPausesAI(t *testing.T) {
	f := newFixture(t)
	conv := f.conversation(t, time.Now(), "15550001111")
	if _, err := f.s.Send(conv, Reply{Body: "from the AI", Author: Author{Type: "ai"}}); err != nil {
		t.Fatal(err)
	}
	if f.reload(t, conv).GetBool("ai_paused") {
		t.Fatal("an AI reply must not pause the AI")
	}
	if _, err := f.s.Send(conv, Reply{Body: "a human", Author: user}); err != nil {
		t.Fatal(err)
	}
	if !f.reload(t, conv).GetBool("ai_paused") {
		t.Fatal("a human reply must pause the AI")
	}
}

func TestMetaErrors(t *testing.T) {
	f := newFixture(t)
	conv := f.conversation(t, time.Now(), "15550001111")

	f.meta.status = http.StatusBadRequest
	msg, _ := f.s.Send(conv, Reply{Body: "x", Author: user})
	f.drain(t)
	got := f.reload(t, msg)
	if got.GetString("status") != "failed" || !strings.Contains(got.GetString("error"), "allowed list") {
		t.Fatalf("4xx: %v", got.PublicExport())
	}

	f.meta.status = http.StatusInternalServerError
	msg, _ = f.s.Send(conv, Reply{Body: "y", Author: user})
	ran, err := f.q.RunOne(context.Background())
	if !ran || err != nil {
		t.Fatal(ran, err)
	}
	if s := f.reload(t, msg).GetString("status"); s != "pending" {
		t.Fatalf("5xx must retry, status %s", s)
	}
	f.meta.status = 0
	f.drain(t)
	if s := f.reload(t, msg).GetString("status"); s != "sent" {
		t.Fatalf("after retry status %s", s)
	}
}

// Once Meta accepts a message, a failure to store its id must not make the job
// retry and send it again.
func TestSentButUnsavedIsNotResent(t *testing.T) {
	f := newFixture(t)
	conv := f.conversation(t, time.Now(), "15550001111")
	first, _ := f.s.Send(conv, Reply{Body: "one", Author: user})
	f.drain(t)
	// The fake answers wamid.sent.1 again, which collides with the first message.
	second, _ := f.s.Send(conv, Reply{Body: "two", Author: user})
	f.drain(t)
	if len(f.meta.sends) != 2 {
		t.Fatalf("%d sends, want 2", len(f.meta.sends))
	}
	if got := f.reload(t, first); got.GetString("wa_message_id") != "wamid.sent.1" {
		t.Fatalf("first message %v", got.PublicExport())
	}
	if got := f.reload(t, second); got.GetString("status") != "sent" || got.GetString("wa_message_id") != "" {
		t.Fatalf("second message %v", got.PublicExport())
	}
}

func TestValidation(t *testing.T) {
	f := newFixture(t)
	conv := f.conversation(t, time.Now(), "15550001111")
	if _, err := f.s.Send(conv, Reply{Body: "  ", Author: user}); !errors.Is(err, ErrEmpty) {
		t.Fatal(err)
	}
	if _, err := f.s.Send(conv, Reply{Body: strings.Repeat("a", MaxBodyLen+1), Author: user}); !errors.Is(err, ErrTooLong) {
		t.Fatal(err)
	}
	c, _ := f.app.FindRecordById("contacts", conv.GetString("contact"))
	c.Set("blocked", true)
	f.app.Save(c)
	if _, err := f.s.Send(conv, Reply{Body: "x", Author: user}); !errors.Is(err, ErrBlocked) {
		t.Fatal(err)
	}
}

func TestAttachmentSend(t *testing.T) {
	f := newFixture(t)
	conv := f.conversation(t, time.Now(), "15550001111")
	file, _ := filesystem.NewFileFromBytes([]byte("%PDF-1.4"), "invoice.pdf")
	msg, err := f.s.Send(conv, Reply{Body: "your invoice", Attachments: []*filesystem.File{file}, Author: user})
	if err != nil {
		t.Fatal(err)
	}
	f.drain(t)
	body := f.meta.last(t)
	doc, _ := body["document"].(map[string]any)
	if body["type"] != "document" || doc["id"] != "MEDIA1" || doc["caption"] != "your invoice" {
		t.Fatalf("send body %v", body)
	}
	if f.reload(t, msg).GetString("status") != "sent" {
		t.Fatal("not sent")
	}
}

func TestTemplateSyncAndSendOutsideWindow(t *testing.T) {
	f := newFixture(t)
	n, err := f.s.SyncTemplates(context.Background(), f.inbox.Id)
	if err != nil || n != 1 {
		t.Fatalf("sync: %d, %v", n, err)
	}
	tpl, err := f.app.FindFirstRecordByFilter("wa_templates", "name = 'order_update'")
	if err != nil {
		t.Fatal(err)
	}
	conv := f.conversation(t, time.Now().Add(-48*time.Hour), "15550001111")
	if _, err := f.s.Template(conv, tpl.Id, map[string]string{"body:1": "Ana"}, user); err == nil {
		t.Fatal("a missing variable must be rejected")
	}
	msg, err := f.s.Template(conv, tpl.Id, map[string]string{"body:1": "Ana", "body:2": "#42"}, user)
	if err != nil {
		t.Fatal(err)
	}
	if msg.GetString("body") != "Hi Ana, your order #42 shipped." {
		t.Fatalf("body %q", msg.GetString("body"))
	}
	f.drain(t)
	body := f.meta.last(t)
	tb, _ := body["template"].(map[string]any)
	if body["type"] != "template" || tb["name"] != "order_update" {
		t.Fatalf("send body %v", body)
	}
	if f.reload(t, msg).GetString("status") != "sent" {
		t.Fatal("template not sent")
	}
}

func TestMediaTypes(t *testing.T) {
	for name, want := range map[string]string{"a.jpg": "image", "a.webp": "sticker", "a.mp4": "video", "a.ogg": "audio", "a.pdf": "document", "a.zip": "document"} {
		if got := mediaType(mimeOf(name)); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
}
