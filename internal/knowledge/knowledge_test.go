// SPDX-License-Identifier: AGPL-3.0-or-later

package knowledge

import (
	"context"
	"errors"
	"hash/fnv"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/pocketbase/core"

	"github.com/SebasXeon/pocketdesk/internal/crypto"
	"github.com/SebasXeon/pocketdesk/internal/jobs"
	"github.com/SebasXeon/pocketdesk/internal/testutil"
)

func TestSplitMarkdown(t *testing.T) {
	md := "Intro line.\n\n# Shipping\n\nWe ship in 2 days.\n\n## Costs\n\nFree over $50.\n\n```\n# not a heading\n\ncode\n```\n\n# Returns\n\n30 days."
	got := SplitMarkdown(md)
	want := []Chunk{
		{"", "Intro line."},
		{"Shipping", "We ship in 2 days."},
		{"Shipping › Costs", "Free over $50.\n\n```\n# not a heading\n\ncode\n```"},
		{"Returns", "30 days."},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d chunks: %#v", len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("chunk %d = %#v, want %#v", i, got[i], want[i])
		}
	}
}

func TestSplitLongText(t *testing.T) {
	sentence := "Our support team answers every message within one business day. "
	long := strings.Repeat(sentence, 80) // about 5,200 characters
	chunks := SplitMarkdown("# FAQ\n\n" + long + "\n\nShort tail.")
	if len(chunks) < 4 {
		t.Fatalf("want several chunks, got %d", len(chunks))
	}
	for i, c := range chunks {
		if len(c.Text) > maxChunkChars {
			t.Errorf("chunk %d has %d chars", i, len(c.Text))
		}
		if c.Heading != "FAQ" {
			t.Errorf("chunk %d heading %q", i, c.Heading)
		}
	}
	if !strings.HasSuffix(chunks[len(chunks)-1].Text, "Short tail.") {
		t.Errorf("last chunk %q", chunks[len(chunks)-1].Text)
	}
	// Multi-byte text is never cut inside a rune.
	for _, c := range SplitMarkdown(strings.Repeat("ñ", 3000)) {
		if !strings.HasPrefix(c.Text, "ñ") || !strings.HasSuffix(c.Text, "ñ") {
			t.Fatalf("cut inside a rune: %q…", c.Text[:10])
		}
	}
}

func TestFTSQuery(t *testing.T) {
	if got := ftsQuery(`Where's my "order" #A-1234? NEAR(x) OR`); got != `"where" OR "my" OR "order" OR "1234" OR "near" OR "or"` {
		t.Errorf("ftsQuery = %s", got)
	}
	if ftsQuery("?! a") != "" {
		t.Error("no terms should give an empty query")
	}
}

func TestVectorRoundTrip(t *testing.T) {
	v := []float32{1.5, -2, 0, 3.25}
	got := decodeVector(encodeVector(v))
	for i := range v {
		if got[i] != v[i] {
			t.Fatalf("got %v", got)
		}
	}
}

// fakeEmbedder maps words to dimensions, so texts sharing words are similar.
type fakeEmbedder struct {
	calls int
	err   error
}

func (f *fakeEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	out := make([][]float32, len(texts))
	for i, t := range texts {
		v := make([]float32, 64)
		for _, w := range strings.Fields(strings.ToLower(t)) {
			h := fnv.New32a()
			h.Write([]byte(strings.Trim(w, ".,?!")))
			v[h.Sum32()%64]++
		}
		out[i] = v
	}
	return out, nil
}

type fixture struct {
	app core.App
	s   *Service
	q   *jobs.Queue
	emb *fakeEmbedder
	cfg error // returned by Configure when set
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	app := testutil.NewApp(t)
	c, _ := crypto.New(testutil.EncryptionKey)
	f := &fixture{app: app, emb: &fakeEmbedder{}}
	f.q = jobs.New(app, 1)
	f.q.SetBackoff(func(int) time.Duration { return 0 })
	f.s = New(app, c, f.q)
	f.s.Configure = func(core.App) (Config, error) {
		if f.cfg != nil {
			return Config{}, f.cfg
		}
		return Config{Embedder: f.emb, Model: "fake|64", Label: "fake"}, nil
	}
	if err := f.s.Bind(); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fixture) drain(t *testing.T) {
	t.Helper()
	if err := f.q.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) item(t *testing.T, title, content string, agents ...string) *core.Record {
	t.Helper()
	fields := map[string]any{"kind": "snippet", "title": title, "content": content, "enabled": true}
	if len(agents) > 0 {
		fields["agents"] = agents
	}
	r := testutil.MustSave(t, f.app, "knowledge_items", fields)
	f.drain(t)
	r, _ = f.app.FindRecordById("knowledge_items", r.Id)
	return r
}

func TestIndexAndSearch(t *testing.T) {
	f := newFixture(t)
	ship := f.item(t, "Shipping", "We ship every order within two days. Express shipping costs 9 euros.")
	ret := f.item(t, "Returns", "You can return any product within thirty days for a full refund.")
	sku := f.item(t, "Product codes", "The blue kettle has code KT-7781 and the red one KT-7790.")

	if ship.GetString("index_status") != StatusReady || ship.GetInt("chunk_count") != 1 || ship.GetString("fingerprint") == "" {
		t.Fatalf("item not indexed: %v", ship.FieldsData())
	}

	res, err := f.s.Search(context.Background(), f.app, "how many days does shipping take", "", 3)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Semantic || len(res.Hits) == 0 || res.Hits[0].Item != ship.Id || !res.Hits[0].Semantic {
		t.Fatalf("shipping question: %+v", res)
	}
	if res.Hits[0].Text == "" || res.Hits[0].Title != "Shipping" {
		t.Errorf("hit text not filled: %+v", res.Hits[0])
	}

	// Keywords find exact codes.
	res, _ = f.s.Search(context.Background(), f.app, "kt-7790", "", 3)
	if len(res.Hits) == 0 || res.Hits[0].Item != sku.Id || !res.Hits[0].Keyword {
		t.Fatalf("code search: %+v", res)
	}

	// Editing re-indexes; unchanged saves do not.
	calls := f.emb.calls
	ret.Set("title", "Returns policy")
	if err := f.app.Save(ret); err != nil {
		t.Fatal(err)
	}
	f.drain(t)
	if f.emb.calls != calls+1 {
		t.Errorf("edit should embed once, got %d calls", f.emb.calls-calls)
	}
	calls = f.emb.calls
	ret, _ = f.app.FindRecordById("knowledge_items", ret.Id)
	ret.Set("agents", []string{})
	_ = f.app.Save(ret)
	f.drain(t)
	if f.emb.calls != calls {
		t.Error("a save without content changes re-embedded")
	}

	// Disabling removes it from search; deleting removes its chunks.
	ship.Set("enabled", false)
	_ = f.app.Save(ship)
	f.drain(t)
	res, _ = f.s.Search(context.Background(), f.app, "shipping days", "", 5)
	for _, h := range res.Hits {
		if h.Item == ship.Id {
			t.Fatal("disabled item still found")
		}
	}
	ship, _ = f.app.FindRecordById("knowledge_items", ship.Id)
	if ship.GetString("index_status") != StatusDisabled {
		t.Errorf("status %q", ship.GetString("index_status"))
	}
	if err := f.app.Delete(sku); err != nil {
		t.Fatal(err)
	}
	st, _ := f.s.Status(f.app)
	if st.Chunks != 1 || st.Vectors != 1 || !st.Configured {
		t.Errorf("status after delete: %+v", st)
	}
}

func TestAgentScope(t *testing.T) {
	f := newFixture(t)
	a1 := testutil.MustSave(t, f.app, "ai_agents", map[string]any{"name": "Sales", "enabled": true})
	a2 := testutil.MustSave(t, f.app, "ai_agents", map[string]any{"name": "Support", "enabled": true})
	f.item(t, "Discounts", "Sales staff may offer ten percent discounts.", a1.Id)
	if f.s.Available(f.app, a2.Id) {
		t.Error("agent 2 should see no knowledge")
	}
	if !f.s.Available(f.app, a1.Id) || !f.s.Available(f.app, "") {
		t.Error("agent 1 and admins should see the item")
	}
	res, _ := f.s.Search(context.Background(), f.app, "discounts", a2.Id, 5)
	if len(res.Hits) != 0 {
		t.Errorf("agent 2 found %+v", res.Hits)
	}
}

func TestKeywordOnlyAndModelChange(t *testing.T) {
	f := newFixture(t)
	f.cfg = ErrNotConfigured
	it := f.item(t, "Opening hours", "We are open Monday to Friday, 9 to 18.")
	if it.GetString("index_status") != StatusReady || f.emb.calls != 0 {
		t.Fatalf("keyword-only indexing: %v, %d calls", it.GetString("index_status"), f.emb.calls)
	}
	res, err := f.s.Search(context.Background(), f.app, "when are you open on monday?", "", 5)
	if err != nil || len(res.Hits) != 1 || res.Semantic || res.Warning == "" {
		t.Fatalf("keyword search: %+v %v", res, err)
	}

	// Setting up embeddings re-indexes everything with vectors.
	f.cfg = nil
	if err := f.s.Reconcile(f.app, false); err != nil {
		t.Fatal(err)
	}
	f.drain(t)
	if f.emb.calls != 1 {
		t.Fatalf("reconcile should embed the item once, got %d", f.emb.calls)
	}
	// Nothing to do on a second reconcile.
	_ = f.s.Reconcile(f.app, false)
	f.drain(t)
	if f.emb.calls != 1 {
		t.Errorf("second reconcile embedded again")
	}
	res, _ = f.s.Search(context.Background(), f.app, "open monday", "", 5)
	if !res.Semantic || len(res.Hits) != 1 || !res.Hits[0].Semantic {
		t.Errorf("after setup: %+v", res)
	}
}

func TestEmbeddingFailure(t *testing.T) {
	f := newFixture(t)
	f.drain(t) // the start-up reconcile
	f.emb.err = errors.New("boom")
	r := testutil.MustSave(t, f.app, "knowledge_items", map[string]any{"kind": "snippet", "title": "T", "content": "x", "enabled": true})
	_, _ = f.q.RunOne(context.Background())
	r, _ = f.app.FindRecordById("knowledge_items", r.Id)
	if r.GetString("index_status") != StatusFailed || !strings.Contains(r.GetString("index_error"), "boom") {
		t.Fatalf("failure not recorded: %v %q", r.GetString("index_status"), r.GetString("index_error"))
	}
	// The retry succeeds once the provider recovers.
	f.emb.err = nil
	f.drain(t)
	r, _ = f.app.FindRecordById("knowledge_items", r.Id)
	if r.GetString("index_status") != StatusReady || r.GetString("index_error") != "" {
		t.Errorf("after retry: %v %q", r.GetString("index_status"), r.GetString("index_error"))
	}
}

func TestWeakMatchesDropped(t *testing.T) {
	f := newFixture(t)
	ship := f.item(t, "Shipping", "Shipping to Spain takes three days.")
	f.item(t, "Coffee", "Arabica beans roasted weekly.")
	res, _ := f.s.Search(context.Background(), f.app, "shipping spain days", "", 5)
	if len(res.Hits) != 1 || res.Hits[0].Item != ship.Id {
		t.Errorf("unrelated chunks should be dropped: %+v", res.Hits)
	}
}
