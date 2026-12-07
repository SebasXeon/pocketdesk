// SPDX-License-Identifier: AGPL-3.0-or-later

// Package anthropic adapts the Claude API to llm.Provider.
package anthropic

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	sdk "github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/anthropics/anthropic-sdk-go/v2/packages/param"
	"github.com/anthropics/anthropic-sdk-go/v2/shared/constant"

	"github.com/SebasXeon/pocketdesk/internal/llm"
)

// Name marks the messages whose Native form this adapter wrote.
const Name = "anthropic"

// DefaultModel is used when an agent names no model.
const DefaultModel = "claude-opus-5-5"

// Provider calls the Claude Messages API.
type Provider struct {
	client    sdk.Client
	fallbacks bool
}

// Options configure a Provider.
type Options struct {
	APIKey  string
	BaseURL string // empty: https://api.anthropic.com
	// Fallbacks asks the API to retry a policy refusal on the model's
	// default fallback model, server side. Models without fallbacks
	// ignore it.
	Fallbacks bool
	// Extra request options, for tests.
	Extra []option.RequestOption
}

// New returns a Provider.
func New(o Options) *Provider {
	// Only the provider's own settings count: no ANTHROPIC_* environment
	// variables, which would silently override what an admin configured.
	opts := []option.RequestOption{
		option.WithoutEnvironmentDefaults(),
		option.WithEnvironmentProduction(),
		option.WithHTTPClient(&http.Client{Timeout: 5 * time.Minute}),
		option.WithAPIKey(o.APIKey),
	}
	if o.BaseURL != "" {
		opts = append(opts, option.WithBaseURL(o.BaseURL))
	}
	opts = append(opts, o.Extra...)
	return &Provider{client: sdk.NewClient(opts...), fallbacks: o.Fallbacks}
}

// Complete sends one Messages request. It uses the beta namespace so the
// same call can ask for server-side refusal fallbacks.
func (p *Provider) Complete(ctx context.Context, req llm.Request) (*llm.Response, error) {
	model := req.Model
	if model == "" {
		model = DefaultModel
	}
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 8000
	}
	msgs, err := toParams(req.Messages)
	if err != nil {
		return nil, err
	}
	params := sdk.BetaMessageNewParams{
		Model:     sdk.Model(model),
		MaxTokens: int64(maxTokens),
		Messages:  msgs,
		// Tools and the system prompt form the stable prefix: cache it.
		// Thinking is left to the model's default (adaptive on Claude 5).
		System: []sdk.BetaTextBlockParam{{Text: req.System, CacheControl: sdk.NewBetaCacheControlEphemeralParam()}},
		// tool_choice stays auto: forcing a tool returns 400 with thinking.
	}
	for _, t := range req.Tools {
		params.Tools = append(params.Tools, sdk.BetaToolUnionParam{OfTool: toolParam(t)})
	}
	if req.Effort != "" {
		params.OutputConfig = sdk.BetaOutputConfigParam{Effort: sdk.BetaOutputConfigEffort(req.Effort)}
	}
	if p.fallbacks {
		params.Fallbacks = sdk.BetaFallbacksParamUnion{OfDefault: constant.ValueOf[constant.Default]()}
		params.Betas = append(params.Betas, sdk.AnthropicBetaServerSideFallback2026_07_01)
	}

	resp, err := p.client.Beta.Messages.New(ctx, params)
	if err != nil {
		return nil, err
	}
	return fromResponse(resp)
}

func toolParam(t llm.ToolDef) *sdk.BetaToolParam {
	var schema struct {
		Properties map[string]any `json:"properties"`
		Required   []string       `json:"required"`
	}
	_ = json.Unmarshal(t.Schema, &schema)
	extra := map[string]any{}
	var full map[string]any
	if json.Unmarshal(t.Schema, &full) == nil {
		for k, v := range full {
			if k != "type" && k != "properties" && k != "required" {
				extra[k] = v
			}
		}
	}
	tp := &sdk.BetaToolParam{
		Name:        t.Name,
		Description: param.NewOpt(t.Description),
		InputSchema: sdk.BetaToolInputSchemaParam{Properties: schema.Properties, Required: schema.Required},
	}
	if schema.Properties == nil {
		tp.InputSchema.Properties = map[string]any{}
	}
	if len(extra) > 0 {
		tp.InputSchema.ExtraFields = extra
	}
	return tp
}

func toParams(in []llm.Message) ([]sdk.BetaMessageParam, error) {
	out := make([]sdk.BetaMessageParam, 0, len(in))
	for _, m := range in {
		// Our own assistant turns go back verbatim, thinking blocks included.
		if m.Role == llm.Assistant && len(m.Native) > 0 && m.Provider == Name {
			var p sdk.BetaMessageParam
			if err := json.Unmarshal(m.Native, &p); err != nil {
				return nil, fmt.Errorf("decoding stored assistant turn: %w", err)
			}
			out = append(out, p)
			continue
		}
		var blocks []sdk.BetaContentBlockParamUnion
		for _, b := range m.Blocks {
			switch b.Type {
			case llm.Text:
				if b.Text != "" {
					blocks = append(blocks, sdk.NewBetaTextBlock(b.Text))
				}
			case llm.ToolUse:
				var input any = map[string]any{}
				if len(b.Input) > 0 {
					_ = json.Unmarshal(b.Input, &input)
				}
				blocks = append(blocks, sdk.NewBetaToolUseBlock(b.ID, input, b.Name))
			case llm.ToolResult:
				blocks = append(blocks, sdk.NewBetaToolResultBlock(b.ToolUseID, b.Text, b.IsError))
			case llm.Image:
				if len(b.Data) > 0 {
					blocks = append(blocks, sdk.NewBetaImageBlock(sdk.BetaBase64ImageSourceParam{
						Data: base64.StdEncoding.EncodeToString(b.Data), MediaType: sdk.BetaBase64ImageSourceMediaType(b.MediaType)}))
				}
			}
		}
		if len(blocks) == 0 {
			continue
		}
		if m.Role == llm.Assistant {
			out = append(out, sdk.BetaMessageParam{OfAssistant: &sdk.BetaAssistantMessageParam{Content: blocks}})
		} else {
			out = append(out, sdk.NewBetaUserMessage(blocks...))
		}
	}
	return out, nil
}

func fromResponse(resp *sdk.BetaMessage) (*llm.Response, error) {
	native, err := json.Marshal(resp.ToParam())
	if err != nil {
		return nil, err
	}
	out := &llm.Response{
		Message: llm.Message{Role: llm.Assistant, Native: native, Provider: Name},
		Model:   string(resp.Model),
		Usage: llm.Usage{
			Input:      int(resp.Usage.InputTokens),
			Output:     int(resp.Usage.OutputTokens),
			CacheRead:  int(resp.Usage.CacheReadInputTokens),
			CacheWrite: int(resp.Usage.CacheCreationInputTokens),
		},
	}
	for _, block := range resp.Content {
		switch b := block.AsAny().(type) {
		case sdk.BetaTextBlock:
			out.Message.Blocks = append(out.Message.Blocks, llm.Block{Type: llm.Text, Text: b.Text})
		case sdk.BetaToolUseBlock:
			input := json.RawMessage(b.JSON.Input.Raw())
			if len(input) == 0 {
				input = json.RawMessage(`{}`)
			}
			out.Message.Blocks = append(out.Message.Blocks, llm.Block{Type: llm.ToolUse, ID: b.ID, Name: b.Name, Input: input})
		}
	}
	switch resp.StopReason {
	case sdk.BetaStopReasonEndTurn, sdk.BetaStopReasonStopSequence:
		out.Stop = llm.StopEndTurn
	case sdk.BetaStopReasonToolUse:
		out.Stop = llm.StopToolUse
	case sdk.BetaStopReasonMaxTokens, sdk.BetaStopReasonModelContextWindowExceeded:
		out.Stop = llm.StopMaxTokens
	case sdk.BetaStopReasonRefusal:
		out.Stop = llm.StopRefusal
		out.StopDetail = refusalDetail(resp)
	default:
		out.Stop = llm.StopOther
		out.StopDetail = string(resp.StopReason)
	}
	return out, nil
}

func refusalDetail(resp *sdk.BetaMessage) string {
	raw := resp.JSON.StopDetails.Raw()
	if raw == "" || raw == "null" {
		return "the model declined"
	}
	var d struct {
		Category    string `json:"category"`
		Explanation string `json:"explanation"`
	}
	if json.Unmarshal([]byte(raw), &d) == nil && (d.Category != "" || d.Explanation != "") {
		return fmt.Sprintf("the model declined (%s) %s", d.Category, d.Explanation)
	}
	return "the model declined"
}
