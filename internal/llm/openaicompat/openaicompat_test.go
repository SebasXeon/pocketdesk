// SPDX-License-Identifier: AGPL-3.0-or-later

package openaicompat

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SebasXeon/pocketdesk/internal/llm"
)

func TestToolLoopShape(t *testing.T) {
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer sk-test" {
			t.Errorf("path %s auth %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		raw, _ := io.ReadAll(r.Body)
		var b map[string]any
		json.Unmarshal(raw, &b)
		bodies = append(bodies, b)
		if len(bodies) == 1 {
			io.WriteString(w, `{"model":"gpt-x","choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":null,
				"tool_calls":[{"id":"call_1","type":"function","function":{"name":"send_reply","arguments":"{\"text\":\"Hi\"}"}}]}}],
				"usage":{"prompt_tokens":50,"completion_tokens":5,"prompt_tokens_details":{"cached_tokens":40}}}`)
			return
		}
		io.WriteString(w, `{"model":"gpt-x","choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"Done"}}],"usage":{}}`)
	}))
	defer srv.Close()

	p := New(srv.URL+"/v1/", "sk-test")
	req := llm.Request{
		Model: "gpt-x", System: "sys", Effort: "max",
		Tools:    []llm.ToolDef{{Name: "send_reply", Description: "d", Schema: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}}}`)}},
		Messages: []llm.Message{{Role: llm.User, Blocks: []llm.Block{{Type: llm.Text, Text: "hello"}}}},
	}
	resp, err := p.Complete(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	calls := resp.ToolCalls()
	if resp.Stop != llm.StopToolUse || len(calls) != 1 || calls[0].ID != "call_1" || string(calls[0].Input) != `{"text":"Hi"}` {
		t.Fatalf("resp = %+v", resp)
	}
	if resp.Usage.CacheRead != 40 {
		t.Fatalf("usage = %+v", resp.Usage)
	}
	b := bodies[0]
	if b["reasoning_effort"] != "high" {
		t.Fatalf("effort = %v", b["reasoning_effort"])
	}
	msgs := b["messages"].([]any)
	if msgs[0].(map[string]any)["role"] != "system" || msgs[1].(map[string]any)["role"] != "user" {
		t.Fatalf("messages = %v", msgs)
	}

	req.Messages = append(req.Messages, resp.Message, llm.Message{Role: llm.User, Blocks: []llm.Block{{Type: llm.ToolResult, ToolUseID: "call_1", Text: "sent"}}})
	resp, err = p.Complete(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Stop != llm.StopEndTurn || resp.Text() != "Done" {
		t.Fatalf("resp = %+v", resp)
	}
	msgs = bodies[1]["messages"].([]any)
	asst := msgs[2].(map[string]any)
	tc := asst["tool_calls"].([]any)[0].(map[string]any)
	if asst["role"] != "assistant" || tc["id"] != "call_1" {
		t.Fatalf("assistant = %v", asst)
	}
	toolMsg := msgs[3].(map[string]any)
	if toolMsg["role"] != "tool" || toolMsg["tool_call_id"] != "call_1" || toolMsg["content"] != "sent" {
		t.Fatalf("tool message = %v", toolMsg)
	}
}

func TestErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(429)
		io.WriteString(w, `{"error":{"message":"slow down"}}`)
	}))
	defer srv.Close()
	_, err := New(srv.URL, "").Complete(context.Background(), llm.Request{Model: "m"})
	ae, ok := err.(*APIError)
	if !ok || !ae.Retryable() || ae.Message != "slow down" {
		t.Fatalf("err = %v", err)
	}
	if _, err := New(srv.URL, "").Complete(context.Background(), llm.Request{}); err == nil {
		t.Fatal("a missing model must fail")
	}
}

func TestEmbed(t *testing.T) {
	var got embedRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/embeddings" || r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("request %s auth %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		// Answer out of order, as servers may.
		fmt.Fprint(w, `{"data":[{"index":1,"embedding":[0,1]},{"index":0,"embedding":[1,0]}]}`)
	}))
	defer srv.Close()
	p := New(srv.URL+"/v1", "k")
	vecs, err := p.Embed(context.Background(), "m", 2, []string{"a", ""})
	if err != nil {
		t.Fatal(err)
	}
	if got.Model != "m" || got.Dimensions != 2 || got.Input[1] != " " {
		t.Errorf("request %+v", got)
	}
	if vecs[0][0] != 1 || vecs[1][1] != 1 {
		t.Errorf("vectors %v", vecs)
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		fmt.Fprint(w, `{"error":{"message":"bad key"}}`)
	}))
	defer bad.Close()
	if _, err := New(bad.URL, "x").Embed(context.Background(), "m", 0, []string{"a"}); err == nil || !strings.Contains(err.Error(), "bad key") {
		t.Errorf("error = %v", err)
	}
}

func TestImageParts(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&body)
		io.WriteString(w, `{"model":"gpt-x","choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"A mug"}}],"usage":{}}`)
	}))
	defer srv.Close()
	_, err := New(srv.URL, "").Complete(context.Background(), llm.Request{Model: "gpt-x", Messages: []llm.Message{{Role: llm.User, Blocks: []llm.Block{
		{Type: llm.Text, Text: "Look"}, {Type: llm.Image, MediaType: "image/jpeg", Data: []byte("jpg")}}}}})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(body["messages"])
	want := `[{"content":[{"text":"Look","type":"text"},{"image_url":{"url":"data:image/jpeg;base64,anBn"},"type":"image_url"}],"role":"user"}]`
	if string(raw) != want {
		t.Errorf("messages\n got %s\nwant %s", raw, want)
	}
}

func TestTranscribe(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/audio/transcriptions" || r.FormValue("model") != "whisper-1" || r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("%s %q", r.URL.Path, r.FormValue("model"))
		}
		io.WriteString(w, `{"text":"  hello  "}`)
	}))
	defer srv.Close()
	text, err := New(srv.URL, "k").Transcribe(context.Background(), "whisper-1", "audio.ogg", []byte("OggS"))
	if err != nil || text != "hello" {
		t.Fatalf("%q %v", text, err)
	}
}
