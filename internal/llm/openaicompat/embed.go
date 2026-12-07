// SPDX-License-Identifier: AGPL-3.0-or-later

package openaicompat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// embedBatch caps the inputs per request; OpenAI accepts 2048, others less.
const embedBatch = 64

type embedRequest struct {
	Model      string   `json:"model"`
	Input      []string `json:"input"`
	Dimensions int      `json:"dimensions,omitempty"`
}

type embedResponse struct {
	Data []struct {
		Index     int       `json:"index"`
		Embedding []float32 `json:"embedding"`
	} `json:"data"`
}

// Embed returns one vector per input from POST {BaseURL}/embeddings. It
// works with OpenAI, Voyage AI, Ollama, Gemini's and OpenRouter's
// OpenAI-compatible endpoints. dims > 0 asks for shorter vectors, which
// only some models support (OpenAI's text-embedding-3 family does).
func (p *Provider) Embed(ctx context.Context, model string, dims int, inputs []string) ([][]float32, error) {
	out := make([][]float32, 0, len(inputs))
	for start := 0; start < len(inputs); start += embedBatch {
		end := min(start+embedBatch, len(inputs))
		vecs, err := p.embed(ctx, model, dims, inputs[start:end])
		if err != nil {
			return nil, err
		}
		out = append(out, vecs...)
	}
	return out, nil
}

func (p *Provider) embed(ctx context.Context, model string, dims int, inputs []string) ([][]float32, error) {
	clean := make([]string, len(inputs))
	for i, s := range inputs {
		// Empty strings are rejected by most servers.
		if strings.TrimSpace(s) == "" {
			s = " "
		}
		clean[i] = s
	}
	body, err := json.Marshal(embedRequest{Model: model, Input: clean, Dimensions: dims})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.BaseURL+"/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if p.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.APIKey)
	}
	resp, err := p.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp.StatusCode, raw)
	}
	var r embedResponse
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("decoding embeddings: %w", err)
	}
	if len(r.Data) != len(inputs) {
		return nil, fmt.Errorf("the embeddings API returned %d vectors for %d inputs", len(r.Data), len(inputs))
	}
	vecs := make([][]float32, len(inputs))
	for _, d := range r.Data {
		if d.Index < 0 || d.Index >= len(vecs) || len(d.Embedding) == 0 {
			return nil, fmt.Errorf("the embeddings API returned an invalid vector")
		}
		vecs[d.Index] = d.Embedding
	}
	for _, v := range vecs {
		if v == nil {
			return nil, fmt.Errorf("the embeddings API skipped an input")
		}
	}
	return vecs, nil
}

// apiError reads an error answer in OpenAI's shape, or keeps the raw text.
func apiError(status int, raw []byte) *APIError {
	var e struct {
		Error any `json:"error"`
	}
	msg := strings.TrimSpace(string(raw))
	if json.Unmarshal(raw, &e) == nil && e.Error != nil {
		switch v := e.Error.(type) {
		case string:
			msg = v
		case map[string]any:
			if m, ok := v["message"].(string); ok {
				msg = m
			}
		}
	}
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return &APIError{Status: status, Message: msg}
}
