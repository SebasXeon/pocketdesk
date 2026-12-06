// Adapted from LibreDesk (https://github.com/abhinavxd/libredesk), AGPL-3.0.
// SPDX-License-Identifier: AGPL-3.0-or-later

package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/SebasXeon/pocketdesk/internal/crypto"
	"github.com/SebasXeon/pocketdesk/internal/events"
	"github.com/SebasXeon/pocketdesk/internal/jobs"
	"github.com/SebasXeon/pocketdesk/internal/secrets"
	"github.com/SebasXeon/pocketdesk/internal/store"
	"github.com/SebasXeon/pocketdesk/internal/testutil"
	"github.com/SebasXeon/pocketdesk/internal/whatsapp"
)

type fixture struct {
	app    core.App
	in     *Ingester
	inbox  *core.Record
	events []events.Event
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	app := testutil.NewApp(t)
	c, err := crypto.New(testutil.EncryptionKey)
	if err != nil {
		t.Fatal(err)
	}
	inbox := testutil.MustSave(t, app, "inboxes", map[string]any{"name": "Test", "enabled": true, "phone_number_id": "PN1"})
	if err := secrets.Set(c, inbox, "access_token", "test-token"); err != nil {
		t.Fatal(err)
	}
	if err := app.Save(inbox); err != nil {
		t.Fatal(err)
	}
	f := &fixture{app: app, inbox: inbox}
	f.in = New(app, c, whatsapp.New(nil), func(_ core.App, e events.Event) error {
		f.events = append(f.events, e)
		return nil
	})
	f.in.MediaRetryDelay = 0
	return f
}

func (f *fixture) ingest(t *testing.T, id, from, fromUserID string) {
	t.Helper()
	m := whatsapp.ParsedMessage{ID: id, From: from, FromUserID: fromUserID, Type: "text", Text: "Hello",
		ContactName: "Jane Doe", Timestamp: time.Now(), PhoneNumberID: "PN1"}
	if err := f.in.Message(t.Context(), f.inbox.Id, m); err != nil {
		t.Fatalf("ingesting %s: %v", id, err)
	}
}

func (f *fixture) system(t *testing.T, m whatsapp.ParsedMessage) {
	t.Helper()
	m.Type = "system"
	if err := f.in.Message(t.Context(), f.inbox.Id, m); err != nil {
		t.Fatalf("system event %s: %v", m.ID, err)
	}
}

func (f *fixture) contactFor(t *testing.T, identifier string) string {
	t.Helper()
	id, err := store.IdentityOwner(f.app, store.ChannelWhatsApp, identifier)
	if err != nil || id == "" {
		t.Fatalf("no contact for %s: %v", identifier, err)
	}
	return id
}

func (f *fixture) resolves(t *testing.T, identifier string) bool {
	t.Helper()
	id, err := store.IdentityOwner(f.app, store.ChannelWhatsApp, identifier)
	if err != nil {
		t.Fatal(err)
	}
	return id != ""
}

func (f *fixture) phoneOf(t *testing.T, contactID string) string {
	t.Helper()
	c, err := f.app.FindRecordById("contacts", contactID)
	if err != nil {
		t.Fatal(err)
	}
	return c.GetString("phone")
}

func (f *fixture) count(t *testing.T, collection, filter string, params dbx.Params) int {
	t.Helper()
	n, err := f.app.CountRecords(collection, dbx.NewExp(filter, params))
	if err != nil {
		t.Fatal(err)
	}
	return int(n)
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// Ported scenario by scenario from LibreDesk's TestIngestWhatsAppMessageBSUIDContact.
func TestBSUIDContact(t *testing.T) {
	f := newFixture(t)

	f.ingest(t, "wamid.bsuid.1", "", "CO.100")
	contactID := f.contactFor(t, "CO.100")
	if phone := f.phoneOf(t, contactID); phone != "" {
		t.Fatalf("a BSUID must not be stored as a phone number, got %q", phone)
	}

	f.ingest(t, "wamid.bsuid.2", "573001112233", "CO.100")
	if got := f.contactFor(t, "573001112233"); got != contactID {
		t.Fatalf("phone linked to contact %s, want %s", got, contactID)
	}
	if phone := f.phoneOf(t, contactID); phone != "573001112233" {
		t.Fatalf("expected the shared phone number to be stored, got %q", phone)
	}

	// Older payloads carry only the phone number.
	f.ingest(t, "wamid.bsuid.3", "573001112233", "")
	f.ingest(t, "wamid.bsuid.4", "", "CO.100")
	if n := f.count(t, "contacts", "1=1", nil); n != 1 {
		t.Fatalf("expected one contact, got %d", n)
	}
	if n := f.count(t, "conversations", "1=1", nil); n != 1 {
		t.Fatalf("expected one conversation, got %d", n)
	}

	f.system(t, whatsapp.ParsedMessage{ID: "wamid.bsuid.sys", SystemType: "user_changed_user_id", SystemPreviousUserID: "CO.100", SystemNewUserID: "CO.200"})
	if got := f.contactFor(t, "CO.200"); got != contactID {
		t.Fatalf("new user id linked to contact %s, want %s", got, contactID)
	}

	// Replies go to the phone number even though the BSUID was linked first.
	if to, err := store.OutboundIdentity(f.app, contactID, store.ChannelWhatsApp); err != nil || to != "573001112233" {
		t.Fatalf("outbound identity = %q, %v; want the phone number", to, err)
	}

	// A number change regenerates the BSUID too. Applying it twice (a
	// redelivery) must leave both transitions done.
	numChange := whatsapp.ParsedMessage{ID: "wamid.bsuid.num", SystemType: "user_changed_number",
		From: "573001112233", SystemNewWAID: "573009998877", SystemPreviousUserID: "CO.200", SystemNewUserID: "CO.300"}
	for range 2 {
		f.system(t, numChange)
	}
	for _, identifier := range []string{"573009998877", "CO.300"} {
		if got := f.contactFor(t, identifier); got != contactID {
			t.Fatalf("%s linked to contact %s, want %s", identifier, got, contactID)
		}
	}
	for _, retired := range []string{"573001112233", "CO.200"} {
		if f.resolves(t, retired) {
			t.Fatalf("%s still resolves after the number change", retired)
		}
	}
	if phone := f.phoneOf(t, contactID); phone != "573009998877" {
		t.Fatalf("contact phone = %q, want the new number", phone)
	}

	// A contact stored under only one of the old identifiers still picks up both new ones.
	for _, tc := range []struct{ name, from, fromUserID, newWAID, oldUserID, newUserID string }{
		{"phone only", "573004440000", "", "573004440001", "CO.400", "CO.500"},
		{"bsuid only", "", "CO.600", "573006660001", "CO.600", "CO.700"},
	} {
		f.ingest(t, "wamid.legacy."+tc.name, tc.from, tc.fromUserID)
		legacyID := f.contactFor(t, firstNonEmpty(tc.from, tc.fromUserID))
		f.system(t, whatsapp.ParsedMessage{ID: "wamid.legacy.sys." + tc.name, SystemType: "user_changed_number",
			From: firstNonEmpty(tc.from, "573006660000"), SystemNewWAID: tc.newWAID, SystemPreviousUserID: tc.oldUserID, SystemNewUserID: tc.newUserID})
		for _, identifier := range []string{tc.newWAID, tc.newUserID} {
			if got := f.contactFor(t, identifier); got != legacyID {
				t.Fatalf("%s: %s linked to contact %s, want %s", tc.name, identifier, got, legacyID)
			}
		}
	}

	change := func(name, from, newWAID, oldUserID, newUserID string) {
		t.Helper()
		f.system(t, whatsapp.ParsedMessage{ID: "wamid.change." + name, SystemType: "user_changed_number",
			From: from, SystemNewWAID: newWAID, SystemPreviousUserID: oldUserID, SystemNewUserID: newUserID})
	}

	// The new number already belongs to another contact. The event still
	// belongs to the contact holding the old number.
	f.ingest(t, "wamid.taken.1", "573007770000", "")
	f.ingest(t, "wamid.taken.2", "573007770001", "")
	ownerID, otherID := f.contactFor(t, "573007770000"), f.contactFor(t, "573007770001")
	change("taken", "573007770000", "573007770001", "CO.800", "CO.801")
	if got := f.contactFor(t, "CO.801"); got != ownerID {
		t.Fatalf("new user id linked to contact %s, want the old number's contact %s", got, ownerID)
	}
	if f.contactFor(t, "573007770000") != ownerID || f.contactFor(t, "573007770001") != otherID {
		t.Fatal("a conflicting number change must leave both numbers where they were")
	}

	// A message from the new number (same BSUID) arrived before the event, so
	// the contact already holds both numbers. The retired one must go.
	f.ingest(t, "wamid.early.1", "573008880000", "CO.900")
	earlyID := f.contactFor(t, "CO.900")
	f.ingest(t, "wamid.early.2", "573008880001", "CO.900")
	change("early", "573008880000", "573008880001", "", "")
	if f.resolves(t, "573008880000") {
		t.Fatal("the retired number still resolves")
	}
	if to, err := store.OutboundIdentity(f.app, earlyID, store.ChannelWhatsApp); err != nil || to != "573008880001" {
		t.Fatalf("outbound identity = %q, %v; want the new number", to, err)
	}
}

func TestIdentityChangeForUnknownContactIsDropped(t *testing.T) {
	f := newFixture(t)
	f.system(t, whatsapp.ParsedMessage{ID: "x", SystemType: "user_changed_user_id", SystemPreviousUserID: "CO.1", SystemNewUserID: "CO.2"})
	if f.count(t, "contacts", "1=1", nil) != 0 {
		t.Fatal("an unknown contact must not be created")
	}
}

func TestMessageStoredOnceWithEvents(t *testing.T) {
	f := newFixture(t)
	f.ingest(t, "wamid.1", "15550001111", "")
	f.ingest(t, "wamid.1", "15550001111", "") // redelivery
	f.ingest(t, "wamid.2", "15550001111", "")

	if n := f.count(t, "messages", "1=1", nil); n != 2 {
		t.Fatalf("messages = %d, want 2", n)
	}
	convs, _ := f.app.FindAllRecords("conversations")
	if len(convs) != 1 {
		t.Fatalf("conversations = %d", len(convs))
	}
	c := convs[0]
	if c.GetString("status") != "open" || c.GetInt("unread_count") != 2 || c.GetString("last_message_preview") != "Hello" {
		t.Fatalf("conversation not updated: %v", c.PublicExport())
	}
	if c.GetDateTime("last_inbound_at").IsZero() {
		t.Fatal("last_inbound_at not set")
	}
	var names []string
	for _, e := range f.events {
		names = append(names, e.Name)
	}
	want := "conversation.created,message.incoming,message.incoming"
	if strings.Join(names, ",") != want {
		t.Fatalf("events %v, want %s", names, want)
	}
}

func TestResolvedConversationStartsNewOne(t *testing.T) {
	f := newFixture(t)
	f.ingest(t, "wamid.1", "15550001111", "")
	convs, _ := f.app.FindAllRecords("conversations")
	convs[0].Set("status", "resolved")
	if err := f.app.Save(convs[0]); err != nil {
		t.Fatal(err)
	}
	f.ingest(t, "wamid.2", "15550001111", "")
	if n := f.count(t, "conversations", "1=1", nil); n != 2 {
		t.Fatalf("conversations = %d, want 2", n)
	}
}

func TestDropsUnusableMessages(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	cases := []whatsapp.ParsedMessage{
		{From: "15550001111", Type: "text", Text: "no id"},
		{ID: "w1", Type: "text", Text: "no sender"},
		{ID: "w2", From: "15550001111", Type: "reaction"},
		{ID: "w3", From: "15550001111", Type: "text", Text: "unknown inbox", PhoneNumberID: "OTHER"},
	}
	for _, m := range cases {
		if err := f.in.Message(ctx, "", m); err != nil {
			t.Fatalf("%+v: %v", m, err)
		}
	}
	if n := f.count(t, "messages", "1=1", nil); n != 0 {
		t.Fatalf("messages = %d, want 0", n)
	}
}

func TestBlockedContactIsDropped(t *testing.T) {
	f := newFixture(t)
	f.ingest(t, "wamid.1", "15550001111", "")
	c, _ := f.app.FindRecordById("contacts", f.contactFor(t, "15550001111"))
	c.Set("blocked", true)
	if err := f.app.Save(c); err != nil {
		t.Fatal(err)
	}
	f.ingest(t, "wamid.2", "15550001111", "")
	if n := f.count(t, "messages", "1=1", nil); n != 1 {
		t.Fatalf("messages = %d, want 1", n)
	}
}

func TestPlaceholderNameUpgraded(t *testing.T) {
	f := newFixture(t)
	m := whatsapp.ParsedMessage{ID: "w1", From: "15550001111", Type: "text", Text: "hi", PhoneNumberID: "PN1"}
	if err := f.in.Message(t.Context(), "", m); err != nil {
		t.Fatal(err)
	}
	id := f.contactFor(t, "15550001111")
	c, _ := f.app.FindRecordById("contacts", id)
	if c.GetString("name") != store.DefaultContactName {
		t.Fatalf("name %q", c.GetString("name"))
	}
	f.ingest(t, "w2", "15550001111", "")
	c, _ = f.app.FindRecordById("contacts", id)
	if c.GetString("name") != "Jane Doe" {
		t.Fatalf("name not upgraded: %q", c.GetString("name"))
	}
}

func TestHandleJobDropsMalformedPayloads(t *testing.T) {
	f := newFixture(t)
	for _, raw := range []string{`not json`, `{"inbox_id":"x","body":"not an object"}`} {
		err := f.in.HandleJob(t.Context(), &jobs.Job{Payload: json.RawMessage(raw)})
		if !jobs.IsDrop(err) {
			t.Fatalf("%s: want drop, got %v", raw, err)
		}
	}
}

func TestProcessPayloadEndToEnd(t *testing.T) {
	f := newFixture(t)
	body := `{"object":"whatsapp_business_account","entry":[{"id":"WABA1","changes":[{"field":"messages","value":{
		"messaging_product":"whatsapp","metadata":{"phone_number_id":"PN1"},
		"contacts":[{"profile":{"name":"Ana"},"user_id":"CO.ABC"}],
		"messages":[{"from_user_id":"CO.ABC","id":"wamid.e2e","timestamp":"1700000000","type":"text","text":{"body":"hola"}}]}}]}]}`
	payload, _ := json.Marshal(Payload{InboxID: f.inbox.Id, Body: json.RawMessage(body)})
	if err := f.in.HandleJob(t.Context(), &jobs.Job{Payload: payload}); err != nil {
		t.Fatal(err)
	}
	id := f.contactFor(t, "CO.ABC")
	c, _ := f.app.FindRecordById("contacts", id)
	if c.GetString("name") != "Ana" || c.GetString("phone") != "" {
		t.Fatalf("contact %v", c.PublicExport())
	}
	msg, err := store.MessageByWAID(f.app, f.inbox.Id, "wamid.e2e")
	if err != nil || msg == nil || msg.GetString("body") != "hola" || msg.GetString("direction") != "in" {
		t.Fatalf("message %v, %v", msg, err)
	}
}

func TestStatusRanks(t *testing.T) {
	f := newFixture(t)
	f.ingest(t, "wamid.in", "15550001111", "")
	conv, _ := f.app.FindFirstRecordByFilter("conversations", "1=1")
	out, _ := store.NewMessage(f.app, conv)
	out.Set("direction", "out")
	out.Set("sender_type", "user")
	out.Set("kind", "text")
	out.Set("body", "reply")
	out.Set("status", "pending")
	out.Set("wa_message_id", "wamid.out")
	if err := f.app.Save(out); err != nil {
		t.Fatal(err)
	}
	apply := func(status string, code int) {
		t.Helper()
		if err := f.in.Status(f.inbox.Id, whatsapp.ParsedStatus{MessageID: "wamid.out", Status: status, Timestamp: time.Now(), ErrorCode: code, UserMsg: "boom"}); err != nil {
			t.Fatal(err)
		}
	}
	get := func() *core.Record {
		r, _ := f.app.FindRecordById("messages", out.Id)
		return r
	}
	apply("delivered", 0)
	apply("sent", 0) // late, must not go back
	if s := get().GetString("status"); s != "delivered" {
		t.Fatalf("status %s, want delivered", s)
	}
	apply("read", 0)
	apply("failed", 131047)
	apply("read", 0) // failed is final
	r := get()
	if r.GetString("status") != "failed" || !strings.Contains(r.GetString("error"), "131047") {
		t.Fatalf("status %s, error %q", r.GetString("status"), r.GetString("error"))
	}

	// Unknown message: retried while recent, dropped when old.
	if err := f.in.Status(f.inbox.Id, whatsapp.ParsedStatus{MessageID: "nope", Status: "sent", Timestamp: time.Now()}); err == nil {
		t.Fatal("a recent status for an unknown message must retry")
	}
	if err := f.in.Status(f.inbox.Id, whatsapp.ParsedStatus{MessageID: "nope", Status: "sent", Timestamp: time.Now().Add(-time.Hour)}); err != nil {
		t.Fatalf("an old status for an unknown message must be dropped: %v", err)
	}
}

func TestMediaDownload(t *testing.T) {
	f := newFixture(t)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/MEDIA_OK"):
			fmt.Fprintf(w, `{"url":%q,"mime_type":"image/png","file_size":4}`, srv.URL+"/file/ok")
		case strings.HasSuffix(r.URL.Path, "/MEDIA_GONE"):
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"error":{"message":"gone","code":100}}`)
		case strings.HasSuffix(r.URL.Path, "/MEDIA_DOWN"):
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprint(w, `{"error":{"message":"down","code":2}}`)
		case r.URL.Path == "/file/ok":
			w.Write([]byte("\x89PNG"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	f.in.Client.SetBaseURL(srv.URL)

	msg := func(id, media string) whatsapp.ParsedMessage {
		return whatsapp.ParsedMessage{ID: id, From: "15550001111", Type: "image", MediaID: media, MediaMimeType: "image/png", PhoneNumberID: "PN1"}
	}
	if err := f.in.Message(t.Context(), "", msg("w.ok", "MEDIA_OK")); err != nil {
		t.Fatal(err)
	}
	ok, _ := store.MessageByWAID(f.app, f.inbox.Id, "w.ok")
	if files := ok.GetStringSlice("attachments"); len(files) != 1 || ok.GetString("body") != "" {
		t.Fatalf("attachments %v body %q", files, ok.GetString("body"))
	}

	if err := f.in.Message(t.Context(), "", msg("w.gone", "MEDIA_GONE")); err != nil {
		t.Fatal(err)
	}
	gone, _ := store.MessageByWAID(f.app, f.inbox.Id, "w.gone")
	if gone.GetString("body") != "[image]" {
		t.Fatalf("placeholder body %q", gone.GetString("body"))
	}

	if err := f.in.Message(t.Context(), "", msg("w.down", "MEDIA_DOWN")); err == nil {
		t.Fatal("a transient media failure must retry")
	}
	if m, _ := store.MessageByWAID(f.app, f.inbox.Id, "w.down"); m != nil {
		t.Fatal("no message may be stored before the media is fetched")
	}
}

func TestIsPermanentMediaError(t *testing.T) {
	for code, want := range map[int]bool{404: true, 400: true, 401: false, 403: false, 408: false, 429: false, 500: false} {
		if got := IsPermanentMediaError(&whatsapp.MetaAPIError{StatusCode: code}); got != want {
			t.Errorf("%d: %v", code, got)
		}
	}
	if IsPermanentMediaError(context.DeadlineExceeded) {
		t.Error("timeouts are transient")
	}
	if !IsPermanentMediaError(errors.New("other")) {
		t.Error("unknown errors are permanent")
	}
}

func TestSenderIdentitiesAndHelpers(t *testing.T) {
	ids := SenderIdentities(whatsapp.ParsedMessage{From: "1555", FromUserID: "CO.1"})
	if strings.Join(ids, ",") != "1555,CO.1" {
		t.Fatalf("%v", ids)
	}
	if senderLockKey(whatsapp.ParsedMessage{From: "1555", FromUserID: "CO.1"}) != "CO.1" {
		t.Fatal("lock key must prefer the BSUID")
	}
	if Kind("voice") != "audio" || Kind("weird") != "unsupported" {
		t.Fatal("kind mapping")
	}
	if DefaultMediaFilename("image", "image/jpeg; q=1") != "image.jpeg" {
		t.Fatal("filename")
	}
}
