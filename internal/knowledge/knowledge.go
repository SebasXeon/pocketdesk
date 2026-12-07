// SPDX-License-Identifier: AGPL-3.0-or-later

// Package knowledge is the AI knowledge base: snippets admins write, split
// into chunks, embedded and searched by AI agents. Search is hybrid: cosine
// similarity over embeddings in memory plus SQLite FTS5 keyword search,
// merged by reciprocal rank fusion. Without an embedding provider it falls
// back to keyword search alone.
//
// The design follows LibreDesk's AI snippets
// (https://github.com/abhinavxd/libredesk, AGPL-3.0).
package knowledge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/SebasXeon/pocketdesk/internal/crypto"
	"github.com/SebasXeon/pocketdesk/internal/jobs"
	"github.com/SebasXeon/pocketdesk/internal/llm/openaicompat"
	"github.com/SebasXeon/pocketdesk/internal/secrets"
)

// Job kinds.
const (
	JobIndex     = "knowledge_index"
	JobReconcile = "knowledge_reconcile"
)

const (
	settingsID   = "pdsettings00001"
	collection   = "knowledge_items"
	jobLane      = "knowledge"
	reconcileKey = "knowledge:reconcile"
)

// Index statuses of a knowledge item.
const (
	StatusPending  = "pending"
	StatusIndexing = "indexing"
	StatusReady    = "ready"
	StatusFailed   = "failed"
	StatusDisabled = "disabled"
)

// ErrNotConfigured means no embedding provider is set: search uses
// keywords only.
var ErrNotConfigured = errors.New("no embedding provider is set up; search uses keywords only")

// Embedder turns texts into vectors.
type Embedder interface {
	Embed(ctx context.Context, texts []string) ([][]float32, error)
}

// Config is the embedding setup in use.
type Config struct {
	Embedder Embedder
	// Model identifies the vectors: provider, model and dimensions. Vectors
	// of another model are never compared.
	Model string
	// Label names the model for people, such as "text-embedding-3-small".
	Label string
}

// Service indexes and searches the knowledge base.
type Service struct {
	App    core.App
	Cipher *crypto.Cipher
	Queue  *jobs.Queue
	Log    *slog.Logger
	Now    func() time.Time
	// Configure returns the embedding setup; tests replace it.
	Configure func(app core.App) (Config, error)

	ix *index
}

// New returns a Service.
func New(app core.App, c *crypto.Cipher, q *jobs.Queue) *Service {
	s := &Service{App: app, Cipher: c, Queue: q, Log: app.Logger().With("component", "knowledge"), Now: time.Now, ix: newIndex()}
	s.Configure = s.configFromSettings
	return s
}

type embedder struct {
	p     *openaicompat.Provider
	model string
	dims  int
}

func (e embedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	return e.p.Embed(ctx, e.model, e.dims, texts)
}

// configFromSettings reads the embedding provider from the general settings.
func (s *Service) configFromSettings(app core.App) (Config, error) {
	st, err := app.FindRecordById("pd_settings", settingsID)
	if err != nil {
		return Config{}, err
	}
	provID, model := st.GetString("embedding_provider"), strings.TrimSpace(st.GetString("embedding_model"))
	if provID == "" || model == "" {
		return Config{}, ErrNotConfigured
	}
	prov, err := app.FindRecordById("ai_providers", provID)
	if err != nil {
		return Config{}, fmt.Errorf("the embedding provider no longer exists")
	}
	if prov.GetString("kind") != "openai_compat" {
		return Config{}, fmt.Errorf("the embedding provider must be OpenAI-compatible; Anthropic has no embeddings API")
	}
	key, err := secrets.Get(s.Cipher, prov, "api_key")
	if err != nil {
		return Config{}, fmt.Errorf("the embedding provider's API key cannot be read: %w", err)
	}
	dims := st.GetInt("embedding_dimensions")
	p := openaicompat.New(prov.GetString("base_url"), key)
	p.HTTP.Timeout = 2 * time.Minute
	return Config{
		Embedder: embedder{p: p, model: model, dims: dims},
		Model:    prov.Id + "|" + model + "|" + strconv.Itoa(dims),
		Label:    model,
	}, nil
}

// config returns the embedding setup, or an empty Config (keyword search
// only) and the reason embeddings are off.
func (s *Service) config(app core.App) (Config, error) {
	cfg, err := s.Configure(app)
	if err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Register binds the service and adds its admin routes and cron job.
func (s *Service) Register(e *core.ServeEvent) error {
	if err := s.Bind(); err != nil {
		return err
	}
	s.registerRoutes(e)
	s.App.Cron().MustAdd("pd_knowledge_reconcile", "*/10 * * * *", func() { s.enqueueReconcile(s.App) })
	return nil
}

// Bind adds the job handlers and record hooks, loads the index and queues
// a reconcile.
func (s *Service) Bind() error {
	s.Queue.Register(JobIndex, s.handleIndex)
	s.Queue.Register(JobReconcile, func(ctx context.Context, _ *jobs.Job) error { return s.Reconcile(s.App, false) })
	s.bindHooks(s.App)
	cfg, _ := s.config(s.App)
	if err := s.loadIndex(s.App, cfg.Model); err != nil {
		return fmt.Errorf("loading the knowledge index: %w", err)
	}
	s.enqueueReconcile(s.App)
	return nil
}

func (s *Service) bindHooks(app core.App) {
	app.OnRecordCreate(collection).BindFunc(func(e *core.RecordEvent) error {
		e.Record.Set("index_status", statusFor(e.Record))
		if err := e.Next(); err != nil {
			return err
		}
		return s.enqueueIndex(e.App, e.Record.Id)
	})
	app.OnRecordUpdate(collection).BindFunc(func(e *core.RecordEvent) error {
		old := e.Record.Original()
		changed := old.GetString("title") != e.Record.GetString("title") ||
			old.GetString("content") != e.Record.GetString("content") ||
			old.GetBool("enabled") != e.Record.GetBool("enabled")
		if changed {
			e.Record.Set("index_status", statusFor(e.Record))
		}
		if err := e.Next(); err != nil {
			return err
		}
		if !changed {
			return nil
		}
		return s.enqueueIndex(e.App, e.Record.Id)
	})
	app.OnRecordAfterDeleteSuccess(collection).BindFunc(func(e *core.RecordEvent) error {
		if err := deleteChunks(e.App, e.Record.Id); err != nil {
			s.Log.Error("deleting knowledge chunks", "item", e.Record.Id, "error", err)
		}
		s.ix.remove(e.Record.Id)
		return e.Next()
	})
	app.OnRecordUpdate("pd_settings").BindFunc(func(e *core.RecordEvent) error {
		old := e.Record.Original()
		changed := false
		for _, f := range []string{"embedding_provider", "embedding_model", "embedding_dimensions"} {
			if old.GetString(f) != e.Record.GetString(f) {
				changed = true
			}
		}
		if err := e.Next(); err != nil {
			return err
		}
		if changed {
			s.enqueueReconcile(e.App)
		}
		return nil
	})
	// A changed provider key or URL may fix failed items.
	app.OnRecordAfterUpdateSuccess("ai_providers").BindFunc(func(e *core.RecordEvent) error {
		s.enqueueReconcile(e.App)
		return e.Next()
	})
}

func statusFor(r *core.Record) string {
	if r.GetBool("enabled") {
		return StatusPending
	}
	return StatusDisabled
}

func (s *Service) enqueueIndex(app core.App, item string) error {
	_, err := s.Queue.Enqueue(app, JobIndex, map[string]string{"item": item},
		jobs.Options{DedupeKey: "knowledge:" + item, Lane: jobLane, MaxAttempts: 6})
	return err
}

func (s *Service) enqueueReconcile(app core.App) {
	if _, err := s.Queue.Enqueue(app, JobReconcile, map[string]string{}, jobs.Options{DedupeKey: reconcileKey, Lane: jobLane, MaxAttempts: 3}); err != nil {
		s.Log.Error("queueing knowledge reconcile", "error", err)
	}
}

// fingerprint identifies what an item was indexed from.
func fingerprint(model, title, content string) string {
	h := sha256.Sum256([]byte(model + "\x00" + title + "\x00" + content))
	return hex.EncodeToString(h[:16])
}

// Reconcile reloads the index for the current model and queues every item
// whose chunks are missing or stale. force re-indexes everything.
func (s *Service) Reconcile(app core.App, force bool) error {
	cfg, _ := s.config(app)
	if model, _, _ := s.ix.stats(); model != cfg.Model {
		if err := s.loadIndex(app, cfg.Model); err != nil {
			return err
		}
	}
	items, err := app.FindAllRecords(collection)
	if err != nil {
		return err
	}
	for _, it := range items {
		want := fingerprint(cfg.Model, it.GetString("title"), it.GetString("content"))
		status := it.GetString("index_status")
		stale := it.GetBool("enabled") && (force || it.GetString("fingerprint") != want || status != StatusReady)
		gone := !it.GetBool("enabled") && status != StatusDisabled
		if stale || gone {
			if err := s.enqueueIndex(app, it.Id); err != nil {
				return err
			}
		}
	}
	return nil
}

// ReindexAll re-chunks and re-embeds every item.
func (s *Service) ReindexAll(app core.App) error { return s.Reconcile(app, true) }

type indexPayload struct {
	Item string `json:"item"`
}

func (s *Service) handleIndex(ctx context.Context, job *jobs.Job) error {
	var p indexPayload
	if err := json.Unmarshal(job.Payload, &p); err != nil || p.Item == "" {
		return jobs.Drop(fmt.Errorf("bad payload"))
	}
	app := s.App
	rec, err := app.FindRecordById(collection, p.Item)
	if err != nil {
		// Deleted meanwhile.
		s.ix.remove(p.Item)
		return deleteChunks(app, p.Item)
	}
	if !rec.GetBool("enabled") {
		if err := deleteChunks(app, rec.Id); err != nil {
			return err
		}
		s.ix.remove(rec.Id)
		return s.setStatus(rec, StatusDisabled, "", 0, "")
	}

	cfg, cfgErr := s.config(app)
	if cfgErr != nil && !errors.Is(cfgErr, ErrNotConfigured) {
		// A broken setup: keep keyword search working and show why.
		cfg = Config{}
	}
	title, content := rec.GetString("title"), rec.GetString("content")
	fp := fingerprint(cfg.Model, title, content)
	if fp == rec.GetString("fingerprint") && rec.GetString("index_status") == StatusReady {
		return nil
	}
	if err := s.setStatus(rec, StatusIndexing, "", rec.GetInt("chunk_count"), rec.GetString("fingerprint")); err != nil {
		return err
	}

	chunks := SplitMarkdown(content)
	if len(chunks) == 0 {
		chunks = []Chunk{{Text: title}}
	}
	var vecs [][]float32
	if cfg.Embedder != nil {
		inputs := make([]string, len(chunks))
		for i, c := range chunks {
			inputs[i] = embedText(title, c)
		}
		vecs, err = cfg.Embedder.Embed(ctx, inputs)
		if err != nil {
			msg := "Embedding failed: " + err.Error()
			_ = s.setStatus(rec, StatusFailed, msg, rec.GetInt("chunk_count"), rec.GetString("fingerprint"))
			var apiErr *openaicompat.APIError
			if errors.As(err, &apiErr) && !apiErr.Retryable() {
				return jobs.Drop(err)
			}
			return err
		}
	}
	entries, err := storeChunks(app, rec.Id, title, chunks, vecs, cfg.Model)
	if err != nil {
		return err
	}
	s.ix.set(cfg.Model, rec.Id, entries)

	note := ""
	if cfgErr != nil && !errors.Is(cfgErr, ErrNotConfigured) {
		note = "Indexed for keyword search only: " + cfgErr.Error()
	}
	return s.setStatus(rec, StatusReady, note, len(chunks), fp)
}

// embedText is what gets embedded: the chunk with its title and headings,
// so it stands on its own.
func embedText(title string, c Chunk) string {
	head := title
	if c.Heading != "" {
		head += " › " + c.Heading
	}
	return head + "\n\n" + c.Text
}

func (s *Service) setStatus(rec *core.Record, status, msg string, chunks int, fp string) error {
	rec.Set("index_status", status)
	rec.Set("index_error", msg)
	rec.Set("chunk_count", chunks)
	rec.Set("fingerprint", fp)
	if status == StatusReady {
		rec.Set("indexed_at", s.Now().UTC())
	}
	return s.App.Save(rec)
}

// storeChunks replaces an item's chunks and keyword rows in one transaction.
func storeChunks(app core.App, item, title string, chunks []Chunk, vecs [][]float32, model string) ([]entry, error) {
	var entries []entry
	err := app.RunInTransaction(func(tx core.App) error {
		entries = nil
		if err := deleteChunks(tx, item); err != nil {
			return err
		}
		for i, c := range chunks {
			var blob []byte
			dims := 0
			chunkModel := ""
			if vecs != nil {
				blob, dims, chunkModel = encodeVector(vecs[i]), len(vecs[i]), model
			}
			res, err := tx.DB().NewQuery(`INSERT INTO pd_knowledge_chunks (item, seq, heading, text, model, dims, embedding)
				VALUES ({:item}, {:seq}, {:heading}, {:text}, {:model}, {:dims}, {:emb})`).Bind(dbx.Params{
				"item": item, "seq": i, "heading": c.Heading, "text": c.Text, "model": chunkModel, "dims": dims, "emb": blob,
			}).Execute()
			if err != nil {
				return err
			}
			id, err := res.LastInsertId()
			if err != nil {
				return err
			}
			if _, err := tx.DB().NewQuery(`INSERT INTO pd_knowledge_fts (rowid, title, heading, text) VALUES ({:id}, {:title}, {:heading}, {:text})`).
				Bind(dbx.Params{"id": id, "title": title, "heading": c.Heading, "text": c.Text}).Execute(); err != nil {
				return err
			}
			if vecs != nil {
				entries = append(entries, entry{id: id, vec: vecs[i], norm: norm(vecs[i])})
			}
		}
		return nil
	})
	return entries, err
}

func deleteChunks(app core.App, item string) error {
	if _, err := app.DB().NewQuery(`DELETE FROM pd_knowledge_fts WHERE rowid IN (SELECT id FROM pd_knowledge_chunks WHERE item = {:item})`).
		Bind(dbx.Params{"item": item}).Execute(); err != nil {
		return err
	}
	_, err := app.DB().NewQuery(`DELETE FROM pd_knowledge_chunks WHERE item = {:item}`).Bind(dbx.Params{"item": item}).Execute()
	return err
}

// loadIndex reads the vectors of model into memory.
func (s *Service) loadIndex(app core.App, model string) error {
	byItem := map[string][]entry{}
	if model != "" {
		var rows []struct {
			ID        int64  `db:"id"`
			Item      string `db:"item"`
			Embedding []byte `db:"embedding"`
		}
		if err := app.DB().NewQuery(`SELECT id, item, embedding FROM pd_knowledge_chunks WHERE model = {:m} AND embedding IS NOT NULL ORDER BY item, seq`).
			Bind(dbx.Params{"m": model}).All(&rows); err != nil {
			return err
		}
		for _, r := range rows {
			v := decodeVector(r.Embedding)
			if len(v) == 0 {
				continue
			}
			byItem[r.Item] = append(byItem[r.Item], entry{id: r.ID, vec: v, norm: norm(v)})
		}
	}
	s.ix.reset(model, byItem)
	_, n, dims := s.ix.stats()
	s.Log.Debug("knowledge index loaded", "vectors", n, "dims", dims)
	return nil
}
