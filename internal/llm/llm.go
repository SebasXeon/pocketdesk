// SPDX-License-Identifier: AGPL-3.0-or-later

// Package llm is the provider-neutral model interface the agent runtime
// talks to. Adapters live in subpackages.
package llm

import (
	"context"
	"encoding/json"
)

// Role of a message.
type Role string

const (
	User      Role = "user"
	Assistant Role = "assistant"
)

// BlockType of a content block.
type BlockType string

const (
	Text       BlockType = "text"
	ToolUse    BlockType = "tool_use"
	ToolResult BlockType = "tool_result"
	// Image is a picture in a user turn.
	Image BlockType = "image"
)

// Block is one piece of a message.
type Block struct {
	Type BlockType `json:"type"`
	// Text holds a text block, or a tool result's content.
	Text string `json:"text,omitempty"`
	// ID and Name identify a tool call; Input holds its JSON arguments.
	ID    string          `json:"id,omitempty"`
	Name  string          `json:"name,omitempty"`
	Input json.RawMessage `json:"input,omitempty"`
	// ToolUseID ties a tool result to its call.
	ToolUseID string `json:"tool_use_id,omitempty"`
	IsError   bool   `json:"is_error,omitempty"`
	// MediaType is an image's type: image/jpeg, image/png, image/gif or
	// image/webp. Ref says where the runtime finds its bytes, and Data
	// holds them for the request only, so stored run state stays small.
	MediaType string `json:"media_type,omitempty"`
	Ref       string `json:"ref,omitempty"`
	Data      []byte `json:"-"`
}

// Message is one turn of the conversation with the model.
type Message struct {
	Role   Role    `json:"role"`
	Blocks []Block `json:"blocks"`
	// Native is the provider's own form of an assistant turn (for Claude,
	// thinking blocks included). An adapter that set it gets it back
	// unchanged on the next request and must prefer it to Blocks.
	Native json.RawMessage `json:"native,omitempty"`
	// Provider names the adapter that wrote Native.
	Provider string `json:"provider,omitempty"`
}

// ToolDef describes a tool the model may call.
type ToolDef struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Schema      json.RawMessage `json:"schema"`
}

// Request is one model call.
type Request struct {
	Model     string
	System    string
	Messages  []Message
	Tools     []ToolDef
	MaxTokens int
	// Effort is low, medium, high, xhigh or max; empty uses the model's default.
	Effort string
}

// StopReason says why the model stopped.
type StopReason string

const (
	StopEndTurn   StopReason = "end_turn"
	StopToolUse   StopReason = "tool_use"
	StopMaxTokens StopReason = "max_tokens"
	StopRefusal   StopReason = "refusal"
	StopOther     StopReason = "other"
)

// Usage counts tokens.
type Usage struct {
	Input      int `json:"input"`
	Output     int `json:"output"`
	CacheRead  int `json:"cache_read"`
	CacheWrite int `json:"cache_write"`
}

// Response is the model's answer.
type Response struct {
	// Message is the assistant turn, to append to the history as is.
	Message Message
	Stop    StopReason
	// StopDetail explains a refusal or an unusual stop, when known.
	StopDetail string
	Usage      Usage
	Model      string
}

// ToolCalls returns the tool_use blocks of the response.
func (r *Response) ToolCalls() []Block {
	var out []Block
	for _, b := range r.Message.Blocks {
		if b.Type == ToolUse {
			out = append(out, b)
		}
	}
	return out
}

// Text joins the text blocks of the response.
func (r *Response) Text() string {
	s := ""
	for _, b := range r.Message.Blocks {
		if b.Type == Text {
			if s != "" {
				s += "\n"
			}
			s += b.Text
		}
	}
	return s
}

// Provider is a model API.
type Provider interface {
	Complete(ctx context.Context, req Request) (*Response, error)
}

// ProviderFunc adapts a function to Provider, for tests.
type ProviderFunc func(ctx context.Context, req Request) (*Response, error)

// Complete calls f.
func (f ProviderFunc) Complete(ctx context.Context, req Request) (*Response, error) {
	return f(ctx, req)
}
