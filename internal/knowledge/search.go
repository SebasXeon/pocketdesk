// SPDX-License-Identifier: AGPL-3.0-or-later

package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"unicode"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

const (
	// candidates is how many chunks each method contributes to fusion.
	candidates = 20
	// rrfK damps the reciprocal rank fusion, as in the original paper.
	rrfK = 60
	// maxQueryTerms caps the keyword query.
	maxQueryTerms = 32
	// relativeCutoff drops meaning-only hits below this share of the best
	// similarity.
	relativeCutoff = 0.6
)

// Hit is one chunk found by a search.
type Hit struct {
	ChunkID int64  `json:"chunk_id"`
	Item    string `json:"item"`
	Title   string `json:"title"`
	Heading string `json:"heading"`
	Text    string `json:"text"`
	// Score is the fused rank score; higher is better.
	Score float64 `json:"score"`
	// Similarity is the cosine similarity to the query, when the chunk was
	// found by meaning; 0 otherwise.
	Similarity float64 `json:"similarity"`
	Semantic   bool    `json:"semantic"`
	Keyword    bool    `json:"keyword"`
}

// Result is a search answer.
type Result struct {
	Hits []Hit `json:"hits"`
	// Semantic reports whether embeddings took part.
	Semantic bool `json:"semantic"`
	// Warning explains why search fell back to keywords, if it did.
	Warning string `json:"warning,omitempty"`
}

type itemInfo struct {
	title string
}

// allowedItems returns the enabled items agentID may read. An empty agentID
// means every enabled item.
func allowedItems(app core.App, agentID string) (map[string]itemInfo, error) {
	var rows []struct {
		ID     string `db:"id"`
		Title  string `db:"title"`
		Agents string `db:"agents"`
	}
	if err := app.DB().NewQuery(`SELECT id, title, agents FROM knowledge_items WHERE enabled = TRUE`).All(&rows); err != nil {
		return nil, err
	}
	out := make(map[string]itemInfo, len(rows))
	for _, r := range rows {
		if agentID != "" {
			var agents []string
			_ = json.Unmarshal([]byte(r.Agents), &agents)
			if len(agents) > 0 && !contains(agents, agentID) {
				continue
			}
		}
		out[r.ID] = itemInfo{title: r.Title}
	}
	return out, nil
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// Available reports whether agentID can read any knowledge.
func (s *Service) Available(app core.App, agentID string) bool {
	items, err := allowedItems(app, agentID)
	return err == nil && len(items) > 0
}

// Search finds the k chunks that best answer query among the items agentID
// may read.
func (s *Service) Search(ctx context.Context, app core.App, query, agentID string, k int) (Result, error) {
	query = strings.TrimSpace(query)
	res := Result{Hits: []Hit{}}
	if query == "" {
		return res, nil
	}
	items, err := allowedItems(app, agentID)
	if err != nil {
		return res, err
	}
	if len(items) == 0 {
		return res, nil
	}
	allowed := func(item string) bool { _, ok := items[item]; return ok }

	fused := map[int64]*Hit{}
	add := func(id int64, item string, rank int) *Hit {
		h, ok := fused[id]
		if !ok {
			h = &Hit{ChunkID: id, Item: item, Title: items[item].title}
			fused[id] = h
		}
		h.Score += 1.0 / float64(rrfK+rank+1)
		return h
	}

	cfg, cfgErr := s.config(app)
	switch {
	case cfgErr != nil:
		res.Warning = cfgErr.Error()
	default:
		vecs, err := cfg.Embedder.Embed(ctx, []string{query})
		if err != nil {
			res.Warning = "Searching by meaning failed, keywords only: " + err.Error()
			s.Log.Warn("embedding a knowledge query", "error", err)
			break
		}
		res.Semantic = true
		for rank, sc := range s.ix.search(cfg.Model, vecs[0], candidates, allowed) {
			h := add(sc.id, sc.item, rank)
			h.Semantic, h.Similarity = true, sc.score
		}
	}

	kw, err := keywordSearch(app, query, allowed)
	if err != nil {
		return res, err
	}
	for rank, sc := range kw {
		add(sc.id, sc.item, rank).Keyword = true
	}

	// Meaning-only hits far below the best match are noise: every chunk has
	// some similarity to any question. The cut is relative because each
	// embedding model has its own scale.
	best := 0.0
	for _, h := range fused {
		best = max(best, h.Similarity)
	}
	hits := make([]*Hit, 0, len(fused))
	for _, h := range fused {
		if !h.Keyword && h.Similarity < best*relativeCutoff {
			continue
		}
		hits = append(hits, h)
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].Similarity > hits[j].Similarity
	})
	if len(hits) > k {
		hits = hits[:k]
	}
	if err := fillText(app, hits); err != nil {
		return res, err
	}
	for _, h := range hits {
		res.Hits = append(res.Hits, *h)
	}
	return res, nil
}

// keywordSearch ranks chunks by BM25 over FTS5, matching any query term.
func keywordSearch(app core.App, query string, allowed func(string) bool) ([]scored, error) {
	match := ftsQuery(query)
	if match == "" {
		return nil, nil
	}
	var rows []struct {
		ID   int64   `db:"id"`
		Item string  `db:"item"`
		Rank float64 `db:"rank"`
	}
	err := app.DB().NewQuery(`SELECT c.id AS id, c.item AS item, bm25(pd_knowledge_fts, 3.0, 2.0, 1.0) AS rank
		FROM pd_knowledge_fts JOIN pd_knowledge_chunks c ON c.id = pd_knowledge_fts.rowid
		WHERE pd_knowledge_fts MATCH {:q} ORDER BY rank LIMIT 200`).Bind(dbx.Params{"q": match}).All(&rows)
	if err != nil {
		return nil, err
	}
	var out []scored
	for _, r := range rows {
		if !allowed(r.Item) {
			continue
		}
		out = append(out, scored{id: r.ID, item: r.Item, score: -r.Rank})
		if len(out) == candidates {
			break
		}
	}
	return out, nil
}

// ftsQuery turns free text into an FTS5 query of quoted terms joined by OR,
// so customer text can never inject FTS syntax.
func ftsQuery(text string) string {
	seen := map[string]bool{}
	var terms []string
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if len([]rune(w)) < 2 || seen[w] {
			continue
		}
		seen[w] = true
		terms = append(terms, `"`+w+`"`)
		if len(terms) == maxQueryTerms {
			break
		}
	}
	return strings.Join(terms, " OR ")
}

func fillText(app core.App, hits []*Hit) error {
	if len(hits) == 0 {
		return nil
	}
	ids := make([]any, len(hits))
	byID := map[int64]*Hit{}
	for i, h := range hits {
		ids[i] = h.ChunkID
		byID[h.ChunkID] = h
	}
	var rows []struct {
		ID      int64  `db:"id"`
		Heading string `db:"heading"`
		Text    string `db:"text"`
	}
	if err := app.DB().Select("id", "heading", "text").From("pd_knowledge_chunks").Where(dbx.In("id", ids...)).All(&rows); err != nil {
		return err
	}
	for _, r := range rows {
		byID[r.ID].Heading, byID[r.ID].Text = r.Heading, r.Text
	}
	return nil
}

// Status summarises the knowledge base for admins.
type Status struct {
	Configured bool           `json:"configured"`
	Error      string         `json:"error,omitempty"`
	Model      string         `json:"model"`
	Dimensions int            `json:"dimensions"`
	Vectors    int            `json:"vectors"`
	Chunks     int            `json:"chunks"`
	Items      map[string]int `json:"items"`
}

// Status reports the embedding setup and indexing progress.
func (s *Service) Status(app core.App) (Status, error) {
	st := Status{Items: map[string]int{}}
	cfg, err := s.config(app)
	if err != nil {
		if !errors.Is(err, ErrNotConfigured) {
			st.Error = err.Error()
		}
	} else {
		st.Configured, st.Model = true, cfg.Label
	}
	_, st.Vectors, st.Dimensions = s.ix.stats()
	var rows []struct {
		Status string `db:"index_status"`
		N      int    `db:"n"`
	}
	if err := app.DB().NewQuery(`SELECT index_status, COUNT(*) AS n FROM knowledge_items GROUP BY index_status`).All(&rows); err != nil {
		return st, err
	}
	for _, r := range rows {
		st.Items[r.Status] = r.N
	}
	var n struct {
		N int `db:"n"`
	}
	if err := app.DB().NewQuery(`SELECT COUNT(*) AS n FROM pd_knowledge_chunks`).One(&n); err != nil {
		return st, err
	}
	st.Chunks = n.N
	return st, nil
}
