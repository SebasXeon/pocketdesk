// SPDX-License-Identifier: AGPL-3.0-or-later

// Package openaicompat adapts any OpenAI-compatible chat completions API
// (OpenAI, OpenRouter, Ollama, vLLM…) to llm.Provider. It speaks plain
// HTTP because compatible servers differ in what else they accept.
package openaicompat

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/SebasXeon/pocketdesk/internal/llm"
)

// Provider calls POST {BaseURL}/chat/completions.
type Provider struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
}

// New returns a Provider. baseURL defaults to https://api.openai.com/v1.
func New(baseURL, apiKey string) *Provider {
	if baseURL == "" {
		baseURL = "https://api.openai.com/v1"
	}
	return &Provider{BaseURL: strings.TrimRight(baseURL, "/"), APIKey: apiKey, HTTP: &http.Client{Timeout: 5 * time.Minute}}
}

type message struct {
	Role       string     `json:"role"`
	Content    *string    `json:"content"`
	ToolCalls  []toolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	// Parts replace Content in a user turn with images.
	Parts []part `json:"-"`
}

// part is one piece of multi-part user content.
type part struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	ImageURL *struct {
		URL string `json:"url"`
	} `json:"image_url,omitempty"`
}

func (m message) MarshalJSON() ([]byte, error) {
	type plain message
	if len(m.Parts) == 0 {
		return json.Marshal(plain(m))
	}
	return json.Marshal(struct {
		Role    string `json:"role"`
		Content []part `json:"content"`
	}{m.Role, m.Parts})
}

type toolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type tool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description,omitempty"`
		Parameters  json.RawMessage `json:"parameters"`
	} `json:"function"`
}

type request struct {
	Model           string    `json:"model"`
	Messages        []message `json:"messages"`
	Tools           []tool    `json:"tools,omitempty"`
	MaxTokens       int       `json:"max_completion_tokens,omitempty"`
	ReasoningEffort string    `json:"reasoning_effort,omitempty"`
}

type response struct {
	Model   string `json:"model"`
	Choices []struct {
		Message      message `json:"message"`
		FinishReason string  `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens        int `json:"prompt_tokens"`
		CompletionTokens    int `json:"completion_tokens"`
		PromptTokensDetails struct {
			CachedTokens int `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func str(s string) *string { return &s }

// Complete sends one chat completion.
func (p *Provider) Complete(ctx context.Context, req llm.Request) (*llm.Response, error) {
	if req.Model == "" {
		return nil, fmt.Errorf("the agent has no model set")
	}
	body := request{Model: req.Model, MaxTokens: req.MaxTokens}
	// OpenAI reasoning models accept low/medium/high only.
	switch req.Effort {
	case "low", "medium", "high":
		body.ReasoningEffort = req.Effort
	case "xhigh", "max":
		body.ReasoningEffort = "high"
	}
	if req.System != "" {
		body.Messages = append(body.Messages, message{Role: "system", Content: str(req.System)})
	}
	for _, m := range req.Messages {
		body.Messages = append(body.Messages, toMessages(m)...)
	}
	for _, t := range req.Tools {
		var tl tool
		tl.Type = "function"
		tl.Function.Name = t.Name
		tl.Function.Description = t.Description
		tl.Function.Parameters = t.Schema
		body.Tools = append(body.Tools, tl)
	}

	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.BaseURL+"/chat/completions", bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	hreq.Header.Set("Content-Type", "application/json")
	if p.APIKey != "" {
		hreq.Header.Set("Authorization", "Bearer "+p.APIKey)
	}
	hresp, err := p.HTTP.Do(hreq)
	if err != nil {
		return nil, err
	}
	defer hresp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(hresp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	var resp response
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("HTTP %d: undecodable response: %.200s", hresp.StatusCode, data)
	}
	if hresp.StatusCode >= 300 || resp.Error != nil {
		msg := fmt.Sprintf("%.200s", data)
		if resp.Error != nil {
			msg = resp.Error.Message
		}
		return nil, &APIError{Status: hresp.StatusCode, Message: msg}
	}
	if len(resp.Choices) == 0 {
		return nil, fmt.Errorf("the response has no choices")
	}
	return fromResponse(resp), nil
}

// APIError is a non-2xx answer.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string { return fmt.Sprintf("HTTP %d: %s", e.Status, e.Message) }

// Retryable reports whether a later retry may succeed.
func (e *APIError) Retryable() bool { return e.Status == 429 || e.Status >= 500 }

func toMessages(m llm.Message) []message {
	if m.Role == llm.Assistant {
		out := message{Role: "assistant"}
		var text []string
		for _, b := range m.Blocks {
			switch b.Type {
			case llm.Text:
				text = append(text, b.Text)
			case llm.ToolUse:
				var tc toolCall
				tc.ID, tc.Type = b.ID, "function"
				tc.Function.Name = b.Name
				tc.Function.Arguments = string(b.Input)
				if tc.Function.Arguments == "" {
					tc.Function.Arguments = "{}"
				}
				out.ToolCalls = append(out.ToolCalls, tc)
			}
		}
		if len(text) > 0 {
			out.Content = str(strings.Join(text, "\n"))
		}
		return []message{out}
	}
	// A user turn: tool results become "tool" messages, text a user message.
	var out []message
	var text []string
	var images []part
	for _, b := range m.Blocks {
		switch b.Type {
		case llm.Image:
			if len(b.Data) > 0 {
				p := part{Type: "image_url", ImageURL: &struct {
					URL string `json:"url"`
				}{"data:" + b.MediaType + ";base64," + base64.StdEncoding.EncodeToString(b.Data)}}
				images = append(images, p)
			}
		case llm.ToolResult:
			content := b.Text
			if b.IsError {
				content = "ERROR: " + content
			}
			out = append(out, message{Role: "tool", ToolCallID: b.ToolUseID, Content: str(content)})
		case llm.Text:
			text = append(text, b.Text)
		}
	}
	switch {
	case len(images) > 0:
		parts := []part{{Type: "text", Text: strings.Join(text, "\n")}}
		out = append(out, message{Role: "user", Parts: append(parts, images...)})
	case len(text) > 0:
		out = append(out, message{Role: "user", Content: str(strings.Join(text, "\n"))})
	}
	return out
}

func fromResponse(resp response) *llm.Response {
	ch := resp.Choices[0]
	out := &llm.Response{
		Message: llm.Message{Role: llm.Assistant},
		Model:   resp.Model,
		Usage: llm.Usage{
			Input:     resp.Usage.PromptTokens,
			Output:    resp.Usage.CompletionTokens,
			CacheRead: resp.Usage.PromptTokensDetails.CachedTokens,
		},
	}
	if ch.Message.Content != nil && *ch.Message.Content != "" {
		out.Message.Blocks = append(out.Message.Blocks, llm.Block{Type: llm.Text, Text: *ch.Message.Content})
	}
	for _, tc := range ch.Message.ToolCalls {
		args := json.RawMessage(tc.Function.Arguments)
		if !json.Valid(args) {
			args = json.RawMessage(`{}`)
		}
		out.Message.Blocks = append(out.Message.Blocks, llm.Block{Type: llm.ToolUse, ID: tc.ID, Name: tc.Function.Name, Input: args})
	}
	switch ch.FinishReason {
	case "stop":
		out.Stop = llm.StopEndTurn
	case "tool_calls", "function_call":
		out.Stop = llm.StopToolUse
	case "length":
		out.Stop = llm.StopMaxTokens
	case "content_filter":
		out.Stop = llm.StopRefusal
		out.StopDetail = "content filter"
	default:
		if len(ch.Message.ToolCalls) > 0 {
			out.Stop = llm.StopToolUse
		} else {
			out.Stop = llm.StopEndTurn
		}
	}
	return out
}
