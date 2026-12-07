// SPDX-License-Identifier: AGPL-3.0-or-later

package agents

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/filesystem"

	"github.com/SebasXeon/pocketdesk/internal/llm"
	"github.com/SebasXeon/pocketdesk/internal/testutil"
)

// whisper fakes /audio/transcriptions.
func whisper(t *testing.T, status int, body string) (*httptest.Server, *atomic.Int32) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/audio/transcriptions" || r.FormValue("model") != "whisper-1" {
			t.Errorf("request %s model %q", r.URL.Path, r.FormValue("model"))
		}
		f, h, err := r.FormFile("file")
		if err != nil || !strings.HasSuffix(h.Filename, ".ogg") {
			t.Errorf("file %v %v", h, err)
		} else {
			b, _ := io.ReadAll(f)
			if string(b) != "OggS-fake" {
				t.Errorf("audio %q", b)
			}
		}
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func (f *fixture) enableTranscription(t *testing.T, url string) {
	t.Helper()
	prov := testutil.MustSave(t, f.app, "ai_providers", map[string]any{"name": "whisper", "kind": "openai_compat", "base_url": url})
	s, _ := f.app.FindRecordById("pd_settings", SettingsID)
	s.Set("transcription_provider", prov.Id)
	s.Set("transcription_model", "whisper-1")
	if err := f.app.Save(s); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) inbound(t *testing.T, kind, name string, data []byte) *core.Record {
	t.Helper()
	file, err := filesystem.NewFileFromBytes(data, name)
	if err != nil {
		t.Fatal(err)
	}
	return testutil.MustSave(t, f.app, "messages", map[string]any{"conversation": f.conv.Id, "inbox": f.conv.GetString("inbox"),
		"direction": "in", "sender_type": "contact", "kind": kind, "status": "received", "attachments": []*filesystem.File{file}})
}

func TestVoiceNoteTranscribed(t *testing.T) {
	srv, calls := whisper(t, 200, `{"text":" I want two bags of the Colombian beans "}`)
	f := newFixture(t, endTurn("done"))
	f.enableTranscription(t, srv.URL)

	msg := f.inbound(t, "audio", "audio.ogg", []byte("OggS-fake"))
	f.drain(t)
	if got := f.reload(t, "messages", msg.Id).GetString("transcript"); got != "I want two bags of the Colombian beans" {
		t.Fatalf("transcript %q", got)
	}
	f.run(t, TriggerManual)
	if calls.Load() != 1 {
		t.Errorf("transcribed %d times, want once", calls.Load())
	}
	first := f.model.reqs[0].Messages[0].Blocks[0].Text
	if !strings.Contains(first, "[voice note, transcribed: I want two bags of the Colombian beans]") {
		t.Errorf("the agent should read the transcript:\n%s", first)
	}
}

func TestVoiceNoteTranscribedForRun(t *testing.T) {
	srv, calls := whisper(t, 200, `{"text":"hola"}`)
	f := newFixture(t, endTurn("done"))
	// The voice note arrives before transcription is set up, so no job.
	f.inbound(t, "audio", "audio.ogg", []byte("OggS-fake"))
	f.enableTranscription(t, srv.URL)
	f.run(t, TriggerManual)
	if calls.Load() != 1 || !strings.Contains(f.model.reqs[0].Messages[0].Blocks[0].Text, "transcribed: hola") {
		t.Fatalf("a run should transcribe what is missing (%d calls)", calls.Load())
	}
}

func TestVoiceNoteTranscriptionFails(t *testing.T) {
	srv, calls := whisper(t, 400, `{"error":{"message":"Invalid file format."}}`)
	f := newFixture(t, endTurn("done"))
	f.enableTranscription(t, srv.URL)
	msg := f.inbound(t, "audio", "audio.ogg", []byte("OggS-fake"))
	f.drain(t)
	got := f.reload(t, "messages", msg.Id)
	if got.GetString("transcript") != "" || !strings.Contains(got.GetString("meta"), "Invalid file format.") {
		t.Fatalf("transcript %q meta %s", got.GetString("transcript"), got.GetString("meta"))
	}
	f.run(t, TriggerManual)
	if calls.Load() != 1 {
		t.Errorf("a failed voice note must not be retried by runs: %d calls", calls.Load())
	}
	if !strings.Contains(f.model.reqs[0].Messages[0].Blocks[0].Text, "[audio attachment]") {
		t.Error("the agent should see the untranscribed note")
	}
}

func TestAgentSeesImages(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\nfake")
	f := newFixture(t, endTurn("done"), endTurn("done"))
	f.inbound(t, "image", "image.png", png)
	f.inbound(t, "document", "invoice.pdf", []byte("%PDF"))

	// Off by default.
	f.run(t, TriggerManual)
	for _, b := range f.model.reqs[0].Messages[0].Blocks {
		if b.Type == llm.Image {
			t.Fatal("images need see_images")
		}
	}

	f.agent.Set("see_images", true)
	if err := f.app.Save(f.agent); err != nil {
		t.Fatal(err)
	}
	run := f.run(t, TriggerManual)
	blocks := f.model.reqs[1].Messages[0].Blocks
	if len(blocks) != 2 || blocks[1].Type != llm.Image || blocks[1].MediaType != "image/png" || string(blocks[1].Data) != string(png) {
		t.Fatalf("blocks %+v", blocks)
	}
	if !strings.Contains(blocks[0].Text, "1 most recent photo(s)") {
		t.Error("the context should mention the photo")
	}
	if st := run.GetString("state"); strings.Contains(st, "iVBORw0KGgo") || !strings.Contains(st, `"ref":`) {
		t.Errorf("run state must keep a reference, not the bytes: %s", st)
	}
}
