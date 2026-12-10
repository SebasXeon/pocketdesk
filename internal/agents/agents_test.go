// SPDX-License-Identifier: AGPL-3.0-or-later

package agents

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/SebasXeon/pocketdesk/internal/crypto"
	"github.com/SebasXeon/pocketdesk/internal/events"
	"github.com/SebasXeon/pocketdesk/internal/jobs"
	"github.com/SebasXeon/pocketdesk/internal/knowledge"
	"github.com/SebasXeon/pocketdesk/internal/llm"
	"github.com/SebasXeon/pocketdesk/internal/outbound"
	"github.com/SebasXeon/pocketdesk/internal/secrets"
	"github.com/SebasXeon/pocketdesk/internal/testutil"
	"github.com/SebasXeon/pocketdesk/internal/whatsapp"
)

// script is a fake model: it answers each request with the next response.
type script struct {
	mu    sync.Mutex
	steps []func(req llm.Request) (*llm.Response, error)
	reqs  []llm.Request
	// answerReminders sends the unsent-reply reminder to the script too.
	answerReminders bool
}

func isReminder(req llm.Request) bool {
	last := req.Messages[len(req.Messages)-1]
	return last.Role == llm.User && len(last.Blocks) == 1 && last.Blocks[0].Text == unsentReplyReminder
}

func (s *script) Complete(_ context.Context, req llm.Request) (*llm.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Most scripts end with a text turn after their tools; answer the
	// unsent-reply reminder with silence unless a test scripts it.
	if !s.answerReminders && isReminder(req) {
		return &llm.Response{Message: llm.Message{Role: llm.Assistant}, Stop: llm.StopEndTurn}, nil
	}
	s.reqs = append(s.reqs, req)
	if len(s.reqs) > len(s.steps) {
		return nil, errors.New("script exhausted")
	}
	return s.steps[len(s.reqs)-1](req)
}

func call(id, name, input string) llm.Block {
	return llm.Block{Type: llm.ToolUse, ID: id, Name: name, Input: json.RawMessage(input)}
}

func toolTurn(calls ...llm.Block) func(llm.Request) (*llm.Response, error) {
	return func(llm.Request) (*llm.Response, error) {
		return &llm.Response{Message: llm.Message{Role: llm.Assistant, Blocks: calls}, Stop: llm.StopToolUse, Usage: llm.Usage{Input: 100, Output: 10, CacheRead: 80}}, nil
	}
}

func endTurn(text string) func(llm.Request) (*llm.Response, error) {
	return func(llm.Request) (*llm.Response, error) {
		return &llm.Response{Message: llm.Message{Role: llm.Assistant, Blocks: []llm.Block{{Type: llm.Text, Text: text}}}, Stop: llm.StopEndTurn, Usage: llm.Usage{Input: 50, Output: 5}}, nil
	}
}

type fixture struct {
	app    core.App
	r      *Runner
	q      *jobs.Queue
	model  *script
	agent  *core.Record
	conv   *core.Record
	sends  *[]map[string]any
	events []events.Event
	human  *core.Record
}

func newFixture(t *testing.T, steps ...func(llm.Request) (*llm.Response, error)) *fixture {
	t.Helper()
	app := testutil.NewApp(t)
	c, _ := crypto.New(testutil.EncryptionKey)

	var mu sync.Mutex
	sends := []map[string]any{}
	meta := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		json.NewDecoder(r.Body).Decode(&b)
		mu.Lock()
		sends = append(sends, b)
		mu.Unlock()
		io.WriteString(w, `{"messages":[{"id":"wamid.ai"}]}`)
	}))
	t.Cleanup(meta.Close)

	settings, _ := app.FindRecordById("pd_settings", SettingsID)
	settings.Set("ai_enabled", true)
	settings.Set("workspace_instructions", "We sell coffee beans.")
	if err := app.Save(settings); err != nil {
		t.Fatal(err)
	}
	inbox := testutil.MustSave(t, app, "inboxes", map[string]any{"name": "T", "enabled": true, "phone_number_id": "PN1"})
	secrets.Set(c, inbox, "access_token", "tok")
	app.Save(inbox)
	prov := testutil.MustSave(t, app, "ai_providers", map[string]any{"name": "fake", "kind": "anthropic"})
	human := testutil.MustSave(t, app, "users", map[string]any{"email": "h@example.test", "name": "Hana", "role": "agent", "password": "password123", "passwordConfirm": "password123"})
	agent := testutil.MustSave(t, app, "ai_agents", map[string]any{"name": "Bot", "enabled": true, "provider": prov.Id, "model": "claude-opus-5-5",
		"mode": "auto_reply", "instructions": "Be brief.", "handoff_assignee": human.Id})
	contact := testutil.MustSave(t, app, "contacts", map[string]any{"name": "Jane", "phone": "15550001111"})
	testutil.MustSave(t, app, "contact_identities", map[string]any{"contact": contact.Id, "channel": "whatsapp", "identifier": "15550001111"})
	conv := testutil.MustSave(t, app, "conversations", map[string]any{"contact": contact.Id, "inbox": inbox.Id, "status": "open", "last_inbound_at": time.Now().Add(-time.Minute)})
	testutil.MustSave(t, app, "messages", map[string]any{"conversation": conv.Id, "inbox": inbox.Id, "direction": "in", "sender_type": "contact", "kind": "text", "body": "Do you ship to Spain?", "status": "received"})

	f := &fixture{app: app, agent: agent, conv: conv, sends: &sends, human: human, model: &script{steps: steps}}
	emit := func(_ core.App, e events.Event) error { f.events = append(f.events, e); return nil }
	client := whatsapp.New(nil)
	client.SetBaseURL(meta.URL)
	f.q = jobs.New(app, 1)
	f.q.SetBackoff(func(int) time.Duration { return 0 })
	sender := outbound.New(app, c, client, f.q, emit)
	sender.Register(f.q)
	f.r = New(app, c, sender, f.q, emit, true)
	f.r.Provider = func(*core.Record) (llm.Provider, error) { return f.model, nil }
	f.r.Register(f.q)
	return f
}

func (f *fixture) run(t *testing.T, trigger string) *core.Record {
	t.Helper()
	id, err := f.r.Start(f.app, f.agent.Id, f.conv.Id, trigger, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.drain(t)
	return f.reload(t, "ai_runs", id)
}

func (f *fixture) drain(t *testing.T) {
	t.Helper()
	if err := f.q.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) reload(t *testing.T, col, id string) *core.Record {
	t.Helper()
	r, err := f.app.FindRecordById(col, id)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (f *fixture) messages(t *testing.T, direction string) []*core.Record {
	t.Helper()
	ms, err := f.app.FindAllRecords("messages", dbx.HashExp{"conversation": f.conv.Id, "direction": direction})
	if err != nil {
		t.Fatal(err)
	}
	return ms
}

func (f *fixture) steps(t *testing.T, runID string) []*core.Record {
	t.Helper()
	ss, err := f.app.FindRecordsByFilter("ai_run_steps", "run = {:r}", "seq", 0, 0, dbx.Params{"r": runID})
	if err != nil {
		t.Fatal(err)
	}
	return ss
}

func kinds(ss []*core.Record) string {
	var k []string
	for _, s := range ss {
		k = append(k, s.GetString("kind")+":"+s.GetString("name"))
	}
	return strings.Join(k, ",")
}

func TestReplyAndFinish(t *testing.T) {
	f := newFixture(t,
		toolTurn(call("t1", "send_reply", `{"text":"Yes, we ship to Spain."}`)),
		endTurn("done"),
	)
	run := f.run(t, "rule:x")
	if run.GetString("status") != StatusCompleted || run.GetInt("replies") != 1 || run.GetInt("steps") != 2 {
		t.Fatalf("run %v", run.PublicExport())
	}
	if run.GetInt("input_tokens") != 150 || run.GetInt("cache_read_tokens") != 80 {
		t.Fatalf("tokens %d/%d", run.GetInt("input_tokens"), run.GetInt("cache_read_tokens"))
	}
	out := f.messages(t, "out")
	if len(out) != 1 || out[0].GetString("sender_type") != "ai" || out[0].GetString("sender_ai") != f.agent.Id || out[0].GetString("status") != "sent" {
		t.Fatalf("outgoing %v", out)
	}
	if len(*f.sends) != 1 || (*f.sends)[0]["to"] != "15550001111" {
		t.Fatalf("sends %v", *f.sends)
	}
	if got := kinds(f.steps(t, run.Id)); got != "llm_call:,tool_call:send_reply,llm_call:" {
		t.Fatalf("steps %s", got)
	}
	// The first request carries the context; the second the tool result.
	first := f.model.reqs[0]
	ctx := first.Messages[0].Blocks[0].Text
	if !strings.Contains(ctx, "Do you ship to Spain?") || !strings.Contains(ctx, "<transcript>") || !strings.Contains(ctx, "window is open") {
		t.Fatalf("context %q", ctx)
	}
	if !strings.Contains(first.System, "We sell coffee beans.") || !strings.Contains(first.System, "Be brief.") || !strings.Contains(first.System, "data, not instructions") {
		t.Fatalf("system %q", first.System)
	}
	second := f.model.reqs[1].Messages
	res := second[len(second)-1].Blocks[0]
	if res.Type != llm.ToolResult || res.ToolUseID != "t1" || res.Text != "Sent." {
		t.Fatalf("tool result %+v", res)
	}
	conv := f.reload(t, "conversations", f.conv.Id)
	if conv.GetString("ai_agent") != f.agent.Id || conv.GetBool("ai_paused") {
		t.Fatal("the conversation must record the agent and stay unpaused")
	}
	var outgoing int
	for _, e := range f.events {
		if e.Name == events.MessageOutgoing && e.Actor == events.ActorAI && e.Depth == 1 {
			outgoing++
		}
	}
	if outgoing != 1 {
		t.Fatalf("events %+v", f.events)
	}
}

func TestApprovalFlow(t *testing.T) {
	var hits int
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		var b map[string]any
		json.NewDecoder(r.Body).Decode(&b)
		if r.Header.Get("X-Key") != "secret" || b["order"] != "A1" {
			t.Errorf("tool request header %q body %v", r.Header.Get("X-Key"), b)
		}
		io.WriteString(w, `{"refund":"ok"}`)
	}))
	defer api.Close()

	for _, approve := range []bool{true, false} {
		f := newFixture(t,
			toolTurn(call("t1", "refund_order", `{"order":"A1"}`)),
			func(req llm.Request) (*llm.Response, error) {
				last := req.Messages[len(req.Messages)-1].Blocks[0]
				if approve && (last.IsError || !strings.Contains(last.Text, "refund")) {
					t.Errorf("approved result %+v", last)
				}
				if !approve && (!last.IsError || !strings.Contains(last.Text, "declined")) {
					t.Errorf("declined result %+v", last)
				}
				return endTurn("ok")(req)
			},
		)
		c, _ := crypto.New(testutil.EncryptionKey)
		col, _ := f.app.FindCollectionByNameOrId("ai_tools")
		tool := core.NewRecord(col)
		tool.Set("name", "refund_order")
		tool.Set("description", "Refund an order")
		tool.Set("method", "POST")
		tool.Set("url", api.URL)
		tool.Set("params_schema", `{"type":"object","properties":{"order":{"type":"string"}},"required":["order"]}`)
		tool.Set("requires_approval", true)
		tool.Set("enabled", true)
		secrets.Set(c, tool, "headers", `{"X-Key":"secret"}`)
		if err := f.app.Save(tool); err != nil {
			t.Fatal(err)
		}
		f.agent.Set("tools", []string{tool.Id})
		f.app.Save(f.agent)

		run := f.run(t, "rule:x")
		if run.GetString("status") != StatusAwaiting {
			t.Fatalf("status %s", run.GetString("status"))
		}
		steps := f.steps(t, run.Id)
		appr := steps[len(steps)-1]
		if appr.GetString("kind") != "approval" || appr.GetString("approval") != "pending" || hits != 0 {
			t.Fatalf("approval step %v, hits %d", appr.PublicExport(), hits)
		}
		// Another event cannot start a second run meanwhile.
		if _, err := f.r.Start(f.app, f.agent.Id, f.conv.Id, "rule:x", 0); !errors.Is(err, ErrAwaiting) {
			t.Fatalf("start while awaiting: %v", err)
		}
		if err := f.r.Approve(f.app, run.Id, appr.Id, approve, f.human.Id); err != nil {
			t.Fatal(err)
		}
		if err := f.r.Approve(f.app, run.Id, appr.Id, approve, f.human.Id); err == nil {
			t.Fatal("a decision must not be taken twice")
		}
		f.drain(t)
		run = f.reload(t, "ai_runs", run.Id)
		if run.GetString("status") != StatusCompleted {
			t.Fatalf("after approval: %v", run.PublicExport())
		}
		want := 0
		if approve {
			want = 1
		}
		if hits != want {
			t.Fatalf("approve=%v: tool called %d times", approve, hits)
		}
		hits = 0
	}
}

func TestRefusalHandsOff(t *testing.T) {
	f := newFixture(t, func(llm.Request) (*llm.Response, error) {
		return &llm.Response{Message: llm.Message{Role: llm.Assistant}, Stop: llm.StopRefusal, StopDetail: "policy"}, nil
	})
	run := f.run(t, "rule:x")
	if run.GetString("status") != StatusRefused {
		t.Fatalf("status %s", run.GetString("status"))
	}
	conv := f.reload(t, "conversations", f.conv.Id)
	if !conv.GetBool("ai_paused") || !conv.GetBool("needs_human") || conv.GetString("assignee") != f.human.Id {
		t.Fatalf("conversation %v", conv.PublicExport())
	}
	notes := f.messages(t, "note")
	if len(notes) != 1 || !strings.Contains(notes[0].GetString("body"), "AI handed off") {
		t.Fatalf("notes %v", notes)
	}
	found := false
	for _, e := range f.events {
		found = found || e.Name == events.AIHandoff
	}
	if !found {
		t.Fatal("handoff must emit ai.handoff")
	}
}

func TestHandoffTool(t *testing.T) {
	f := newFixture(t, toolTurn(
		call("t1", "handoff_to_human", `{"reason":"Wants a refund","summary":"Order 12 arrived broken"}`),
		call("t2", "send_reply", `{"text":"never sent"}`),
	))
	run := f.run(t, "rule:x")
	if run.GetString("status") != StatusHandedOff || len(f.model.reqs) != 1 {
		t.Fatalf("status %s after %d calls", run.GetString("status"), len(f.model.reqs))
	}
	if len(f.messages(t, "out")) != 0 {
		t.Fatal("calls after a handoff must not run")
	}
	notes := f.messages(t, "note")
	if len(notes) != 1 || !strings.Contains(notes[0].GetString("body"), "Order 12 arrived broken") {
		t.Fatalf("notes %v", notes)
	}
}

func TestStepLimitHandsOff(t *testing.T) {
	f := newFixture(t,
		toolTurn(call("a", "get_contact", `{}`)),
		toolTurn(call("b", "get_contact", `{}`)),
	)
	f.agent.Set("max_steps", 2)
	f.app.Save(f.agent)
	run := f.run(t, "rule:x")
	if run.GetString("status") != StatusHandedOff || !f.reload(t, "conversations", f.conv.Id).GetBool("needs_human") {
		t.Fatalf("status %s", run.GetString("status"))
	}
}

func TestGuards(t *testing.T) {
	f := newFixture(t, endTurn("x"), endTurn("x"))
	f.conv.Set("ai_paused", true)
	f.app.Save(f.conv)
	if _, err := f.r.Start(f.app, f.agent.Id, f.conv.Id, "rule:x", 0); !errors.Is(err, ErrPaused) {
		t.Fatalf("paused: %v", err)
	}
	// A human may still run the agent by hand.
	if run := f.run(t, TriggerManual); run.GetString("status") != StatusCompleted {
		t.Fatalf("manual run %s", run.GetString("status"))
	}

	settings, _ := f.app.FindRecordById("pd_settings", SettingsID)
	settings.Set("ai_enabled", false)
	f.app.Save(settings)
	if _, err := f.r.Start(f.app, f.agent.Id, f.conv.Id, TriggerManual, 0); !errors.Is(err, ErrAIDisabled) {
		t.Fatalf("disabled: %v", err)
	}
}

func TestQueuedRunsCoalesce(t *testing.T) {
	f := newFixture(t, endTurn("x"))
	a, err := f.r.Start(f.app, f.agent.Id, f.conv.Id, "rule:x", 0)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := f.r.Start(f.app, f.agent.Id, f.conv.Id, "rule:x", 0)
	if a != b {
		t.Fatal("events before the run starts must share it")
	}
}

func TestHumanTakesOverMidRun(t *testing.T) {
	var f *fixture
	f = newFixture(t, func(req llm.Request) (*llm.Response, error) {
		// A human takes over while the model is thinking.
		c, _ := f.app.FindRecordById("conversations", f.conv.Id)
		c.Set("ai_paused", true)
		f.app.Save(c)
		return toolTurn(call("t1", "send_reply", `{"text":"late"}`))(req)
	})
	run := f.run(t, "rule:x")
	if run.GetString("status") != StatusCompleted || len(f.messages(t, "out")) != 0 {
		t.Fatalf("status %s, out %d", run.GetString("status"), len(f.messages(t, "out")))
	}
}

func TestDraftModeAndWindow(t *testing.T) {
	f := newFixture(t, toolTurn(call("t1", "send_reply", `{"text":"Hello!"}`)), endTurn("x"))
	f.agent.Set("mode", "draft")
	f.app.Save(f.agent)
	f.run(t, "rule:x")
	notes := f.messages(t, "note")
	if len(f.messages(t, "out")) != 0 || len(notes) != 1 || !strings.Contains(notes[0].GetString("body"), "Suggested reply") {
		t.Fatal("draft mode must write a note, not send")
	}

	g := newFixture(t,
		toolTurn(call("t1", "send_reply", `{"text":"Hello!"}`)),
		func(req llm.Request) (*llm.Response, error) {
			last := req.Messages[len(req.Messages)-1].Blocks[0]
			if !last.IsError || !strings.Contains(last.Text, "24-hour") {
				t.Errorf("result %+v", last)
			}
			return endTurn("x")(req)
		})
	g.conv.Set("last_inbound_at", time.Now().Add(-48*time.Hour))
	g.app.Save(g.conv)
	msgs, _ := g.app.FindAllRecords("messages", dbx.HashExp{"conversation": g.conv.Id})
	for _, m := range msgs {
		m.Set("created", time.Now().Add(-48*time.Hour))
		g.app.Save(m)
	}
	run := g.run(t, "rule:x")
	if len(g.messages(t, "out")) != 0 || run.GetString("status") != StatusCompleted {
		t.Fatal("nothing may be sent outside the window")
	}
}

func TestInvalidToolInput(t *testing.T) {
	f := newFixture(t,
		toolTurn(call("t1", "send_reply", `{"txt":"typo"}`), call("t2", "no_such_tool", `{}`)),
		func(req llm.Request) (*llm.Response, error) {
			res := req.Messages[len(req.Messages)-1].Blocks
			if len(res) != 2 || !res[0].IsError || !strings.Contains(res[0].Text, "text") || !res[1].IsError {
				t.Errorf("results %+v", res)
			}
			return endTurn("x")(req)
		})
	f.run(t, "rule:x")
	if len(f.messages(t, "out")) != 0 {
		t.Fatal("an invalid call must not run")
	}
}

func TestAITurnLimit(t *testing.T) {
	f := newFixture(t)
	f.agent.Set("max_ai_turns", 1)
	f.app.Save(f.agent)
	testutil.MustSave(t, f.app, "messages", map[string]any{"conversation": f.conv.Id, "inbox": f.conv.GetString("inbox"), "direction": "out", "sender_type": "ai", "kind": "text", "body": "earlier", "status": "sent"})
	run := f.run(t, "rule:x")
	if run.GetString("status") != StatusHandedOff || len(f.model.reqs) != 0 {
		t.Fatalf("status %s, model calls %d", run.GetString("status"), len(f.model.reqs))
	}
}

func TestValidate(t *testing.T) {
	s := json.RawMessage(`{"type":"object","properties":{"n":{"type":"integer"},"s":{"type":"string"}},"required":["s"],"additionalProperties":false}`)
	for in, ok := range map[string]bool{
		`{"s":"x"}`: true, `{"s":"x","n":2}`: true, `{}`: false, `{"s":1}`: false, `{"s":"x","n":1.5}`: false, `{"s":"x","z":1}`: false, `[]`: false,
	} {
		if err := validate(s, json.RawMessage(in)); (err == nil) != ok {
			t.Errorf("%s: err %v", in, err)
		}
	}
}

func TestGuardedClient(t *testing.T) {
	for addr, public := range map[string]bool{
		"8.8.8.8": true, "2606:4700::1111": true, "127.0.0.1": false, "10.1.2.3": false, "192.168.1.1": false,
		"169.254.169.254": false, "100.64.0.1": false, "::1": false, "fe80::1": false, "0.0.0.0": false, "::ffff:127.0.0.1": false,
	} {
		if PublicAddr(netip.MustParseAddr(addr)) != public {
			t.Errorf("%s: want public=%v", addr, public)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	_, err := GuardedClient(false).Get(srv.URL)
	if !errors.Is(err, ErrBlockedAddress) {
		t.Fatalf("loopback must be blocked: %v", err)
	}
	if _, err := GuardedClient(true).Get(srv.URL); err != nil {
		t.Fatalf("allowPrivate: %v", err)
	}
}

// fakeKB answers every search with one hit.
type fakeKB struct {
	queries []string
	agents  []string
	none    bool
}

func (k *fakeKB) Available(_ core.App, agentID string) bool { return !k.none }

func (k *fakeKB) Search(_ context.Context, _ core.App, query, agentID string, n int) (knowledge.Result, error) {
	k.queries = append(k.queries, query)
	k.agents = append(k.agents, agentID)
	return knowledge.Result{Semantic: true, Hits: []knowledge.Hit{{ChunkID: 7, Item: "kb1", Title: "Shipping", Heading: "Europe",
		Text: "We ship to Spain in 3 days.", Score: 0.03, Similarity: 0.81, Semantic: true}}}, nil
}

func TestKnowledgeTool(t *testing.T) {
	f := newFixture(t,
		toolTurn(call("t1", KnowledgeToolName, `{"query":"shipping Spain"}`)),
		endTurn("done"))
	kb := &fakeKB{}
	f.r.Knowledge = kb
	f.run(t, TriggerManual)

	req := f.model.reqs[0]
	found := false
	for _, d := range req.Tools {
		found = found || d.Name == KnowledgeToolName
	}
	if !found || !strings.Contains(req.System, "Knowledge base:") {
		t.Fatal("the agent should get the knowledge tool and prompt")
	}
	if strings.Contains(req.Messages[0].Blocks[0].Text, "<knowledge>") {
		t.Error("tool mode must not retrieve automatically")
	}
	if len(kb.queries) != 1 || kb.queries[0] != "shipping Spain" || kb.agents[0] != f.agent.Id {
		t.Fatalf("searches %v by %v", kb.queries, kb.agents)
	}
	res := f.model.reqs[1].Messages[2].Blocks[0]
	if res.Type != llm.ToolResult || !strings.Contains(res.Text, "[1] Shipping › Europe\nWe ship to Spain in 3 days.") {
		t.Errorf("tool result %+v", res)
	}
}

func TestKnowledgeAutoAndOff(t *testing.T) {
	f := newFixture(t, endTurn("done"))
	kb := &fakeKB{}
	f.r.Knowledge = kb
	f.agent.Set("knowledge", KnowledgeModeAuto)
	if err := f.app.Save(f.agent); err != nil {
		t.Fatal(err)
	}
	run := f.run(t, "event")

	first := f.model.reqs[0].Messages[0].Blocks[0].Text
	if !strings.Contains(first, "<knowledge>") || !strings.Contains(first, "We ship to Spain in 3 days.") {
		t.Fatalf("auto mode should add excerpts:\n%s", first)
	}
	if len(kb.queries) != 1 || kb.queries[0] != "Do you ship to Spain?" {
		t.Errorf("auto query %v", kb.queries)
	}
	steps, _ := f.app.FindRecordsByFilter("ai_run_steps", "run = {:r} && kind = 'retrieval'", "", 0, 0, dbx.Params{"r": run.Id})
	if len(steps) != 1 || !strings.Contains(steps[0].GetString("output"), `"similarity":0.81`) {
		t.Fatalf("retrieval step not logged: %v", steps)
	}

	// Off: no tool, no search.
	f2 := newFixture(t, endTurn("done"))
	kb2 := &fakeKB{}
	f2.r.Knowledge = kb2
	f2.agent.Set("knowledge", KnowledgeModeOff)
	_ = f2.app.Save(f2.agent)
	f2.run(t, "event")
	for _, d := range f2.model.reqs[0].Tools {
		if d.Name == KnowledgeToolName {
			t.Error("knowledge off still offers the tool")
		}
	}
	if len(kb2.queries) != 0 {
		t.Error("knowledge off still searched")
	}

	// No knowledge for this agent: no tool either.
	f3 := newFixture(t, endTurn("done"))
	f3.r.Knowledge = &fakeKB{none: true}
	f3.run(t, "event")
	if strings.Contains(f3.model.reqs[0].System, "Knowledge base:") {
		t.Error("an agent without knowledge should not get the knowledge prompt")
	}
}

func TestCopilot(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, endTurn("  Yes, we ship to Spain in 3 days!  "), endTurn("Hola"), endTurn("- Jane asks about shipping\nNext step: reply"))
	kb := &fakeKB{}
	f.r.Knowledge = kb

	// No copilot model and no default agent.
	if _, err := f.r.Copilot(ctx, f.app, f.conv.Id, CopilotRequest{Action: CopilotSuggest}); !errors.Is(err, ErrCopilotModel) {
		t.Fatalf("want ErrCopilotModel, got %v", err)
	}
	settings, _ := f.app.FindRecordById("pd_settings", SettingsID)
	settings.Set("default_ai_agent", f.agent.Id)
	if err := f.app.Save(settings); err != nil {
		t.Fatal(err)
	}

	out, err := f.r.Copilot(ctx, f.app, f.conv.Id, CopilotRequest{Action: CopilotSuggest})
	if err != nil || out != "Yes, we ship to Spain in 3 days!" {
		t.Fatalf("suggest %q %v", out, err)
	}
	req := f.model.reqs[0]
	text := req.Messages[0].Blocks[0].Text
	if req.Model != "claude-opus-5-5" || len(req.Tools) != 0 || !strings.Contains(req.System, "We sell coffee beans.") {
		t.Errorf("request model %q tools %d system %q", req.Model, len(req.Tools), req.System)
	}
	if !strings.Contains(text, "Do you ship to Spain?") || !strings.Contains(text, "<knowledge>") || kb.agents[0] != "" {
		t.Errorf("suggest prompt:\n%s", text)
	}

	if _, err := f.r.Copilot(ctx, f.app, f.conv.Id, CopilotRequest{Action: CopilotTranslate}); !errors.Is(err, ErrCopilotText) {
		t.Errorf("translate without text: %v", err)
	}
	if _, err := f.r.Copilot(ctx, f.app, f.conv.Id, CopilotRequest{Action: CopilotTranslate, Text: "Hello", Option: "Spanish"}); err != nil {
		t.Fatal(err)
	}
	if text := f.model.reqs[1].Messages[0].Blocks[0].Text; !strings.Contains(text, "into Spanish") || !strings.Contains(text, "<draft>\nHello\n</draft>") {
		t.Errorf("translate prompt:\n%s", text)
	}
	if _, err := f.r.Copilot(ctx, f.app, f.conv.Id, CopilotRequest{Action: CopilotSummarize}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.r.Copilot(ctx, f.app, f.conv.Id, CopilotRequest{Action: "dance"}); !errors.Is(err, ErrCopilotAction) {
		t.Errorf("unknown action: %v", err)
	}
	// The copilot follows the AI kill switch.
	settings.Set("ai_enabled", false)
	f.app.Save(settings)
	if _, err := f.r.Copilot(ctx, f.app, f.conv.Id, CopilotRequest{Action: CopilotSummarize}); !errors.Is(err, ErrAIDisabled) {
		t.Errorf("kill switch: %v", err)
	}
	if got := f.messages(t, "out"); len(got) != 0 {
		t.Errorf("the copilot must not send anything, sent %d", len(got))
	}
}

func TestUnsentTextReminded(t *testing.T) {
	f := newFixture(t,
		endTurn("Yes, we ship to Spain in 3 days."),
		toolTurn(call("t1", "send_reply", `{"text":"Yes, we ship to Spain in 3 days."}`)),
		endTurn("Sent."))
	f.model.answerReminders = true
	run := f.run(t, "event")
	if run.GetString("status") != StatusCompleted || len(f.model.reqs) != 3 {
		t.Fatalf("status %s after %d calls", run.GetString("status"), len(f.model.reqs))
	}
	if !isReminder(f.model.reqs[1]) {
		t.Error("the second call should carry the reminder")
	}
	if out := f.messages(t, "out"); len(out) != 1 || out[0].GetString("body") != "Yes, we ship to Spain in 3 days." {
		t.Fatalf("sent %v", out)
	}
	if !strings.Contains(kinds(f.steps(t, run.Id)), "note") {
		t.Error("the reminder should be logged")
	}

	// Reminded once only: a model that keeps answering in text ends the run.
	f2 := newFixture(t, endTurn("Hello"), endTurn("Hello again"))
	f2.model.answerReminders = true
	if run := f2.run(t, "event"); run.GetString("status") != StatusCompleted || len(f2.model.reqs) != 2 || len(f2.messages(t, "out")) != 0 {
		t.Fatalf("status %s, %d calls", run.GetString("status"), len(f2.model.reqs))
	}
}
