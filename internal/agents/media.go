// SPDX-License-Identifier: AGPL-3.0-or-later

package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/filesystem"

	"github.com/SebasXeon/pocketdesk/internal/jobs"
	"github.com/SebasXeon/pocketdesk/internal/llm"
	"github.com/SebasXeon/pocketdesk/internal/llm/openaicompat"
	"github.com/SebasXeon/pocketdesk/internal/secrets"
)

// JobTranscribe transcribes an inbound voice note.
const JobTranscribe = "transcribe_audio"

const (
	// maxAudioBytes is the transcription APIs' usual upload limit.
	maxAudioBytes = 25 << 20
	// syncTranscribeTimeout bounds the wait when a run needs a transcript
	// the background job has not written yet.
	syncTranscribeTimeout = 45 * time.Second
	// maxImages and maxImageBytes bound what an agent sees: Claude takes
	// images up to 5 MB base64, about 3.75 MB raw.
	maxImages     = 3
	maxImageBytes = 3750 << 10
)

var imageTypes = map[string]string{".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".webp": "image/webp", ".gif": "image/gif"}

// bindMedia queues a transcription for each inbound voice note.
func (r *Runner) bindMedia() {
	r.App.OnRecordAfterCreateSuccess("messages").BindFunc(func(e *core.RecordEvent) error {
		m := e.Record
		if needsTranscript(m) {
			// r.App, not e.App: this runs after the transaction, if any, committed.
			if _, _, ok := r.transcriber(r.App); ok {
				if _, err := r.Queue.Enqueue(r.App, JobTranscribe, map[string]string{"message_id": m.Id},
					jobs.Options{DedupeKey: "transcribe:" + m.Id, MaxAttempts: 4}); err != nil {
					r.Log.Warn("queueing a transcription failed", "message", m.Id, "error", err)
				}
			}
		}
		return e.Next()
	})
}

// needsTranscript reports whether m is a voice note with no transcript and
// no failed attempt.
func needsTranscript(m *core.Record) bool {
	if m.GetString("direction") != "in" || m.GetString("kind") != "audio" || len(m.GetStringSlice("attachments")) == 0 || m.GetString("transcript") != "" {
		return false
	}
	var meta map[string]any
	_ = m.UnmarshalJSONField("meta", &meta)
	_, failed := meta["transcript_error"]
	return !failed
}

// transcriber is the configured transcription provider and model.
func (r *Runner) transcriber(app core.App) (*openaicompat.Provider, string, bool) {
	settings, err := app.FindRecordById("pd_settings", SettingsID)
	if err != nil {
		return nil, "", false
	}
	model := strings.TrimSpace(settings.GetString("transcription_model"))
	prov, err := app.FindRecordById("ai_providers", settings.GetString("transcription_provider"))
	if err != nil || model == "" || prov.GetString("kind") != "openai_compat" {
		return nil, "", false
	}
	key, err := secrets.Get(r.Cipher, prov, "api_key")
	if err != nil {
		return nil, "", false
	}
	return openaicompat.New(prov.GetString("base_url"), key), model, true
}

func (r *Runner) handleTranscribe(ctx context.Context, job *jobs.Job) error {
	var p struct {
		MessageID string `json:"message_id"`
	}
	if err := json.Unmarshal(job.Payload, &p); err != nil {
		return jobs.Drop(err)
	}
	msg, err := r.App.FindRecordById("messages", p.MessageID)
	if err != nil {
		return jobs.Drop(err)
	}
	err = r.transcribe(ctx, msg)
	var apiErr *openaicompat.APIError
	if errors.As(err, &apiErr) && apiErr.Retryable() && job.Attempts < job.MaxAttempts {
		return err
	}
	if err != nil {
		r.saveTranscriptError(msg, err)
		return jobs.Drop(err)
	}
	return nil
}

// transcribe writes msg's transcript. It does nothing when msg already has
// one or transcription is off.
func (r *Runner) transcribe(ctx context.Context, msg *core.Record) error {
	if !needsTranscript(msg) {
		return nil
	}
	p, model, ok := r.transcriber(r.App)
	if !ok {
		return nil
	}
	name := msg.GetStringSlice("attachments")[0]
	audio, err := r.readFile(msg.BaseFilesPath()+"/"+name, maxAudioBytes)
	if err != nil {
		return err
	}
	text, err := p.Transcribe(ctx, model, name, audio)
	if err != nil {
		return err
	}
	if text == "" {
		text = "(no speech)"
	}
	// Reload: the message may have changed (status, read receipts) meanwhile.
	fresh, err := r.App.FindRecordById("messages", msg.Id)
	if err != nil {
		return err
	}
	fresh.Set("transcript", truncate(text, 19000))
	if err := r.App.Save(fresh); err != nil {
		return err
	}
	msg.Set("transcript", fresh.GetString("transcript"))
	return nil
}

func (r *Runner) saveTranscriptError(msg *core.Record, cause error) {
	r.Log.Warn("voice note transcription failed", "message", msg.Id, "error", cause)
	fresh, err := r.App.FindRecordById("messages", msg.Id)
	if err != nil {
		return
	}
	meta := map[string]any{}
	_ = fresh.UnmarshalJSONField("meta", &meta)
	if meta == nil {
		meta = map[string]any{}
	}
	meta["transcript_error"] = truncate(cause.Error(), 300)
	fresh.Set("meta", meta)
	_ = r.App.Save(fresh)
}

// ensureTranscripts transcribes, before a run reads them, the voice notes
// the background job has not reached yet.
func (r *Runner) ensureTranscripts(ctx context.Context, msgs []*core.Record) {
	if _, _, ok := r.transcriber(r.App); !ok {
		return
	}
	for _, m := range msgs {
		if !needsTranscript(m) {
			continue
		}
		tctx, cancel := context.WithTimeout(ctx, syncTranscribeTimeout)
		err := r.transcribe(tctx, m)
		cancel()
		if err != nil {
			// The queued job retries; the run goes on without it.
			r.Log.Warn("voice note transcription for a run failed", "message", m.Id, "error", err)
		}
	}
}

// recentImages are the customer's latest photos for an agent with
// see_images, as image blocks to load at request time.
func recentImages(agent *core.Record, msgs []*core.Record) []llm.Block {
	if !agent.GetBool("see_images") {
		return nil
	}
	var out []llm.Block
	for _, m := range slices.Backward(msgs) {
		if m.GetString("direction") != "in" || m.GetString("kind") != "image" {
			continue
		}
		for _, name := range m.GetStringSlice("attachments") {
			if mt, ok := imageTypes[strings.ToLower(path.Ext(name))]; ok {
				out = append(out, llm.Block{Type: llm.Image, MediaType: mt, Ref: m.BaseFilesPath() + "/" + name})
			}
		}
		if len(out) >= maxImages {
			break
		}
	}
	if len(out) > maxImages {
		out = out[:maxImages]
	}
	slices.Reverse(out)
	return out
}

// loadImages fills in the bytes of image blocks for one request. An image
// that cannot be read, or is too large, becomes a note instead.
func (r *Runner) loadImages(msgs []llm.Message) []llm.Message {
	out := make([]llm.Message, len(msgs))
	for i, m := range msgs {
		out[i] = m
		if !slices.ContainsFunc(m.Blocks, func(b llm.Block) bool { return b.Type == llm.Image }) {
			continue
		}
		blocks := slices.Clone(m.Blocks)
		for j, b := range blocks {
			if b.Type != llm.Image || b.Ref == "" || len(b.Data) > 0 {
				continue
			}
			data, err := r.readFile(b.Ref, maxImageBytes)
			if err != nil {
				blocks[j] = llm.Block{Type: llm.Text, Text: fmt.Sprintf("[an image the customer sent could not be shown: %v]", err)}
				continue
			}
			blocks[j].Data = data
		}
		out[i].Blocks = blocks
	}
	return out
}

var errTooLarge = errors.New("the file is too large")

func (r *Runner) readFile(key string, max int64) ([]byte, error) {
	fsys, err := r.App.NewFilesystem()
	if err != nil {
		return nil, err
	}
	defer fsys.Close()
	return readCapped(fsys, key, max)
}

func readCapped(fsys *filesystem.System, key string, max int64) ([]byte, error) {
	rd, err := fsys.GetReader(key)
	if err != nil {
		return nil, err
	}
	defer rd.Close()
	data, err := io.ReadAll(io.LimitReader(rd, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, errTooLarge
	}
	return data, nil
}
