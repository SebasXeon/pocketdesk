// SPDX-License-Identifier: AGPL-3.0-or-later

package automation

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/SebasXeon/pocketdesk/internal/agents"
	"github.com/SebasXeon/pocketdesk/internal/crypto"
	"github.com/SebasXeon/pocketdesk/internal/events"
	"github.com/SebasXeon/pocketdesk/internal/jobs"
	"github.com/SebasXeon/pocketdesk/internal/outbound"
	"github.com/SebasXeon/pocketdesk/internal/testutil"
	"github.com/SebasXeon/pocketdesk/internal/whatsapp"
	"github.com/SebasXeon/pocketdesk/migrations"
)

type start struct {
	agent, conv, trigger string
	depth                int
}

type fakeStarter struct {
	calls []start
	err   error
}

func (s *fakeStarter) Start(_ core.App, agentID, convID, trigger string, depth int) (string, error) {
	s.calls = append(s.calls, start{agentID, convID, trigger, depth})
	return "run1", s.err
}

type fixture struct {
	app     core.App
	e       *Engine
	q       *jobs.Queue
	starter *fakeStarter
	events  []events.Event
	inbox   *core.Record
	now     time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	app := testutil.NewApp(t)
	c, _ := crypto.New(testutil.EncryptionKey)
	f := &fixture{app: app, starter: &fakeStarter{}, now: time.Now()}
	emit := func(_ core.App, e events.Event) error {
		f.events = append(f.events, e)
		return nil
	}
	f.q = jobs.New(app, 1)
	f.q.SetBackoff(func(int) time.Duration { return 0 })
	sender := outbound.New(app, c, whatsapp.New(nil), f.q, emit)
	f.e = New(app, sender, f.starter, f.q, emit)
	f.e.Now = func() time.Time { return f.now }
	f.e.Register(f.q)
	f.inbox = testutil.MustSave(t, app, "inboxes", map[string]any{"name": "T", "enabled": true, "phone_number_id": "PN1"})
	return f
}

func (f *fixture) conversation(t *testing.T) *core.Record {
	t.Helper()
	contact := testutil.MustSave(t, f.app, "contacts", map[string]any{"name": "Jane", "phone": "15550001111"})
	return testutil.MustSave(t, f.app, "conversations", map[string]any{"contact": contact.Id, "inbox": f.inbox.Id, "status": "open", "last_inbound_at": time.Now()})
}

func (f *fixture) message(t *testing.T, conv *core.Record, dir, sender, body string) *core.Record {
	t.Helper()
	return testutil.MustSave(t, f.app, "messages", map[string]any{"conversation": conv.Id, "inbox": f.inbox.Id,
		"direction": dir, "sender_type": sender, "kind": "text", "body": body})
}

func (f *fixture) rule(t *testing.T, fields map[string]any) *core.Record {
	t.Helper()
	base := map[string]any{"name": "R", "enabled": true, "trigger": events.MessageIncoming, "mode": "all"}
	for k, v := range fields {
		base[k] = v
	}
	return testutil.MustSave(t, f.app, "automation_rules", base)
}

func (f *fixture) reload(t *testing.T, r *core.Record) *core.Record {
	t.Helper()
	got, err := f.app.FindRecordById(r.Collection().Name, r.Id)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func (f *fixture) runs(t *testing.T, rule *core.Record) []*core.Record {
	t.Helper()
	recs, err := f.app.FindAllRecords("automation_runs", dbx.HashExp{"rule": rule.Id})
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

func cond(field, op, value string) map[string]any {
	return map[string]any{"groups": []any{map[string]any{"rules": []any{map[string]any{"field": field, "op": op, "value": value}}}}}
}

func TestMatchedRuleRunsActions(t *testing.T) {
	f := newFixture(t)
	user := testutil.MustSave(t, f.app, "users", map[string]any{"email": "a@example.test", "password": "devpass123", "role": "agent", "name": "Ann"})
	conv := f.conversation(t)
	msg := f.message(t, conv, "in", "contact", "I want a REFUND")
	rule := f.rule(t, map[string]any{
		"conditions": cond(FieldMessageText, OpContains, "refund"),
		"actions": []any{
			map[string]any{"type": ActAddTags, "value": "Refund, billing"},
			map[string]any{"type": ActAssign, "value": user.Id},
			map[string]any{"type": ActAddNote, "value": "Refund asked by {{contact.name}}"},
			map[string]any{"type": ActRunAgent, "value": "agent1"},
			map[string]any{"type": ActRunAgent, "value": ""}, // no default agent: fails, the rest still ran
		},
	})
	if err := f.e.Handle(events.Event{Name: events.MessageIncoming, ConversationID: conv.Id, MessageID: msg.Id, Actor: events.ActorContact}); err != nil {
		t.Fatal(err)
	}
	got := f.reload(t, conv)
	if tags := got.GetStringSlice("tags"); !slices.Equal(tags, []string{"refund", "billing"}) {
		t.Fatalf("tags %v", tags)
	}
	if got.GetString("assignee") != user.Id {
		t.Fatal("not assigned")
	}
	notes, _ := f.app.FindAllRecords("messages", dbx.HashExp{"conversation": conv.Id, "direction": "note"})
	if len(notes) != 1 || notes[0].GetString("body") != "Refund asked by Jane" || notes[0].GetString("sender_type") != "system" {
		t.Fatalf("notes %v", notes)
	}
	if len(f.starter.calls) != 1 || f.starter.calls[0] != (start{"agent1", conv.Id, "rule:" + rule.Id, 1}) {
		t.Fatalf("starts %+v", f.starter.calls)
	}
	var assigned bool
	for _, e := range f.events {
		if e.Name == events.ConversationAssigned {
			assigned = e.Actor == events.ActorAutomation && e.ActorID == rule.Id && e.Depth == 1
		}
	}
	if !assigned {
		t.Fatalf("events %+v", f.events)
	}
	runs := f.runs(t, rule)
	if len(runs) != 1 || !runs[0].GetBool("matched") || runs[0].GetString("error") == "" {
		t.Fatalf("runs %v", runs)
	}
}

func TestSkipsAndLimits(t *testing.T) {
	f := newFixture(t)
	conv := f.conversation(t)
	tag := []any{map[string]any{"type": ActAddTags, "value": "x"}}
	rule := f.rule(t, map[string]any{"conditions": cond(FieldMessageText, OpContains, "refund"), "actions": tag})
	msg := f.message(t, conv, "in", "contact", "hello")

	handle := func(e events.Event) {
		t.Helper()
		if err := f.e.Handle(e); err != nil {
			t.Fatal(err)
		}
	}
	handle(events.Event{Name: events.MessageIncoming, ConversationID: conv.Id, MessageID: msg.Id})
	handle(events.Event{Name: events.MessageIncoming, ConversationID: conv.Id, Depth: MaxDepth})
	handle(events.Event{Name: events.MessageIncoming, ConversationID: conv.Id, Actor: events.ActorAutomation, ActorID: rule.Id})
	handle(events.Event{Name: events.MessageIncoming, ConversationID: "missing"})
	if n := len(f.runs(t, rule)); n != 0 {
		t.Fatalf("%d runs, want none", n)
	}

	// The AI being off is a skip, not an error.
	f.starter.err = agents.ErrAIDisabled
	ai := f.rule(t, map[string]any{"actions": []any{map[string]any{"type": ActRunAgent, "value": "a1"}}})
	handle(events.Event{Name: events.MessageIncoming, ConversationID: conv.Id})
	if runs := f.runs(t, ai); len(runs) != 1 || runs[0].GetString("error") != "" {
		t.Fatalf("runs %v", runs)
	}
}

func TestFirstMatchStops(t *testing.T) {
	f := newFixture(t)
	conv := f.conversation(t)
	first := f.rule(t, map[string]any{"position": 1, "mode": "first_match", "actions": []any{map[string]any{"type": ActAddTags, "value": "a"}}})
	second := f.rule(t, map[string]any{"position": 2, "actions": []any{map[string]any{"type": ActAddTags, "value": "b"}}})
	if err := f.e.Handle(events.Event{Name: events.MessageIncoming, ConversationID: conv.Id}); err != nil {
		t.Fatal(err)
	}
	if len(f.runs(t, first)) != 1 || len(f.runs(t, second)) != 0 {
		t.Fatal("first_match must stop later rules")
	}
}

func TestRuleValidationOnSave(t *testing.T) {
	f := newFixture(t)
	col, _ := f.app.FindCollectionByNameOrId("automation_rules")
	for _, fields := range []map[string]any{
		{"actions": []any{map[string]any{"type": "explode"}}},
		{"trigger": TriggerIdle, "actions": []any{map[string]any{"type": ActPauseAI}}},
	} {
		r := core.NewRecord(col)
		r.Load(map[string]any{"name": "bad", "trigger": events.MessageIncoming})
		r.Load(fields)
		if err := f.app.Save(r); err == nil {
			t.Fatalf("%v saved", fields)
		}
	}
	// The seeded default rule is valid and disabled.
	def, err := f.app.FindRecordById("automation_rules", migrations.DefaultRuleID)
	if err != nil || def.GetBool("enabled") {
		t.Fatal(def, err)
	}
	if _, _, err := Parse([]byte(def.GetString("conditions")), []byte(def.GetString("actions"))); err != nil {
		t.Fatal(err)
	}
}

func TestTimeTriggers(t *testing.T) {
	f := newFixture(t)
	noReply := f.rule(t, map[string]any{"trigger": TriggerNoReply, "trigger_minutes": 30, "actions": []any{map[string]any{"type": ActAddTags, "value": "waiting"}}})
	waiting := f.conversation(t)
	f.message(t, waiting, "in", "contact", "hello?")
	answered := f.conversation(t)
	f.message(t, answered, "in", "contact", "hi")
	f.message(t, answered, "out", "user", "hello!")

	tick := func() {
		t.Helper()
		if err := f.e.Tick(); err != nil {
			t.Fatal(err)
		}
		if err := f.q.Drain(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	tick() // too early
	if len(f.runs(t, noReply)) != 0 {
		t.Fatal("fired before 30 minutes")
	}
	f.now = time.Now().Add(40 * time.Minute)
	tick()
	tick() // fires once per quiet spell
	runs := f.runs(t, noReply)
	if len(runs) != 1 || runs[0].GetString("conversation") != waiting.Id {
		t.Fatalf("runs %v", runs)
	}
	if !slices.Contains(f.reload(t, waiting).GetStringSlice("tags"), "waiting") {
		t.Fatal("action did not run")
	}
	// A new customer message re-arms it.
	f.message(t, waiting, "in", "contact", "anyone?")
	f.now = time.Now().Add(80 * time.Minute)
	tick()
	if n := len(f.runs(t, noReply)); n != 2 {
		t.Fatalf("%d runs, want 2", n)
	}
}
