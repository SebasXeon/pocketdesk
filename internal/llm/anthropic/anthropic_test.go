// SPDX-License-Identifier: AGPL-3.0-or-later

package anthropic

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SebasXeon/pocketdesk/internal/llm"
)

type captured struct {
	body   map[string]any
	header http.Header
}

func server(t *testing.T, replies ...string) (*httptest.Server, *[]captured) {
	t.Helper()
	var got []captured
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			t.Errorf("path = %s", r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("request is not JSON: %s", raw)
		}
		got = append(got, captured{body: body, header: r.Header.Clone()})
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, replies[min(len(got), len(replies))-1])
	}))
	t.Cleanup(srv.Close)
	return srv, &got
}

const toolReply = `{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-5-5",
 "content":[{"type":"thinking","thinking":"","signature":"sig-abc"},
            {"type":"text","text":"Let me reply."},
            {"type":"tool_use","id":"toolu_1","name":"send_reply","input":{"text":"Hi!"}}],
 "stop_reason":"tool_use","usage":{"input_tokens":120,"output_tokens":30,"cache_read_input_tokens":100,"cache_creation_input_tokens":20}}`

const doneReply = `{"id":"msg_2","type":"message","role":"assistant","model":"claude-opus-5-5",
 "content":[{"type":"text","text":"Done."}],"stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":2}}`

func TestRequestShapeAndRoundTrip(t *testing.T) {
	srv, got := server(t, toolReply, doneReply)
	p := New(Options{APIKey: "test-key", BaseURL: srv.URL, Fallbacks: true})
	req := llm.Request{
		Model:  "claude-opus-5-5",
		System: "You are a support agent.",
		Effort: "medium",
		Tools: []llm.ToolDef{{Name: "send_reply", Description: "Send a reply", Schema: json.RawMessage(
			`{"type":"object","properties":{"text":{"type":"string"}},"required":["text"],"additionalProperties":false}`)}},
		Messages: []llm.Message{{Role: llm.User, Blocks: []llm.Block{{Type: llm.Text, Text: "Customer: hello"}}}},
	}
	resp, err := p.Complete(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Stop != llm.StopToolUse || resp.Text() != "Let me reply." {
		t.Fatalf("stop %s text %q", resp.Stop, resp.Text())
	}
	calls := resp.ToolCalls()
	if len(calls) != 1 || calls[0].Name != "send_reply" || string(calls[0].Input) != `{"text":"Hi!"}` {
		t.Fatalf("calls = %+v", calls)
	}
	if resp.Usage != (llm.Usage{Input: 120, Output: 30, CacheRead: 100, CacheWrite: 20}) {
		t.Fatalf("usage = %+v", resp.Usage)
	}

	first := (*got)[0]
	if first.header.Get("Authorization") != "Bearer test-key" {
		t.Fatalf("API key header missing: %v", first.header)
	}
	if !strings.Contains(first.header.Get("Anthropic-Beta"), "server-side-fallback-2026-07-01") {
		t.Fatalf("beta header = %q", first.header.Get("Anthropic-Beta"))
	}
	b := first.body
	if b["fallbacks"] != "default" {
		t.Fatalf("fallbacks = %v", b["fallbacks"])
	}
	if _, ok := b["tool_choice"]; ok {
		t.Fatal("tool_choice must be left to the default (auto)")
	}
	if oc, _ := b["output_config"].(map[string]any); oc["effort"] != "medium" {
		t.Fatalf("output_config = %v", b["output_config"])
	}
	sys := b["system"].([]any)[0].(map[string]any)
	if sys["text"] != "You are a support agent." || sys["cache_control"] == nil {
		t.Fatalf("system = %v", sys)
	}
	tool := b["tools"].([]any)[0].(map[string]any)
	schema := tool["input_schema"].(map[string]any)
	if tool["name"] != "send_reply" || schema["additionalProperties"] != false || schema["type"] != "object" {
		t.Fatalf("tool = %v", tool)
	}

	// Second turn: the assistant turn goes back unchanged, thinking included.
	req.Messages = append(req.Messages, resp.Message, llm.Message{Role: llm.User, Blocks: []llm.Block{
		{Type: llm.ToolResult, ToolUseID: "toolu_1", Text: "sent"},
	}})
	// Round-trip through JSON, as a run paused for approval would.
	raw, _ := json.Marshal(req.Messages)
	var restored []llm.Message
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	req.Messages = restored
	resp2, err := p.Complete(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if resp2.Stop != llm.StopEndTurn || resp2.Text() != "Done." {
		t.Fatalf("second response %+v", resp2)
	}
	msgs := (*got)[1].body["messages"].([]any)
	if len(msgs) != 3 {
		t.Fatalf("messages = %d", len(msgs))
	}
	asst := msgs[1].(map[string]any)
	content := asst["content"].([]any)
	thinking := content[0].(map[string]any)
	if asst["role"] != "assistant" || thinking["type"] != "thinking" || thinking["signature"] != "sig-abc" {
		t.Fatalf("assistant turn changed: %v", asst)
	}
	result := msgs[2].(map[string]any)["content"].([]any)[0].(map[string]any)
	if result["type"] != "tool_result" || result["tool_use_id"] != "toolu_1" {
		t.Fatalf("tool result = %v", result)
	}
}

func TestRefusalAndNoFallbacks(t *testing.T) {
	srv, got := server(t, `{"id":"m","type":"message","role":"assistant","model":"claude-opus-5-5","content":[],
		"stop_reason":"refusal","stop_details":{"type":"refusal","category":"cyber","explanation":"no"},"usage":{"input_tokens":1,"output_tokens":0}}`)
	// The server's environment must not leak into a configured provider.
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "env-token")
	t.Setenv("ANTHROPIC_BASE_URL", "http://127.0.0.1:1")
	p := New(Options{APIKey: "k", BaseURL: srv.URL})
	resp, err := p.Complete(context.Background(), llm.Request{Messages: []llm.Message{{Role: llm.User, Blocks: []llm.Block{{Type: llm.Text, Text: "x"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if h := (*got)[0].header.Get("Authorization"); h != "Bearer k" {
		t.Fatalf("Authorization = %q", h)
	}
	if resp.Stop != llm.StopRefusal || !strings.Contains(resp.StopDetail, "cyber") {
		t.Fatalf("stop %s detail %q", resp.Stop, resp.StopDetail)
	}
	b := (*got)[0].body
	if _, ok := b["fallbacks"]; ok {
		t.Fatal("fallbacks must be off unless asked for")
	}
	if b["model"] != DefaultModel {
		t.Fatalf("model = %v", b["model"])
	}
}

func TestAPIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"bad model"}}`)
	}))
	defer srv.Close()
	p := New(Options{APIKey: "k", BaseURL: srv.URL})
	_, err := p.Complete(context.Background(), llm.Request{Messages: []llm.Message{{Role: llm.User, Blocks: []llm.Block{{Type: llm.Text, Text: "x"}}}}})
	if err == nil || !strings.Contains(err.Error(), "bad model") {
		t.Fatalf("err = %v", err)
	}
}

func TestImageBlock(t *testing.T) {
	srv, got := server(t, doneReply)
	p := New(Options{APIKey: "test-key", BaseURL: srv.URL})
	_, err := p.Complete(context.Background(), llm.Request{Model: "claude-opus-5-5", System: "s", Messages: []llm.Message{{Role: llm.User, Blocks: []llm.Block{
		{Type: llm.Text, Text: "Look"}, {Type: llm.Image, MediaType: "image/png", Ref: "x", Data: []byte("png")},
		{Type: llm.Image, MediaType: "image/png", Ref: "not loaded"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal((*got)[0].body["messages"])
	want := `[{"content":[{"text":"Look","type":"text"},{"source":{"data":"cG5n","media_type":"image/png","type":"base64"},"type":"image"}],"role":"user"}]`
	if string(raw) != want {
		t.Errorf("messages\n got %s\nwant %s", raw, want)
	}
}
