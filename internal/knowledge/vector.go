// SPDX-License-Identifier: AGPL-3.0-or-later

package knowledge

import (
	"encoding/binary"
	"math"
	"sort"
	"sync"
)

// The vector index is adapted from LibreDesk's in-memory brute-force store
// (https://github.com/abhinavxd/libredesk, internal/ai/embedding.go,
// AGPL-3.0): vectors live in SQLite and are scanned in memory, which is
// fast enough for tens of thousands of chunks.

func encodeVector(v []float32) []byte {
	b := make([]byte, 4*len(v))
	for i, f := range v {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(f))
	}
	return b
}

func decodeVector(b []byte) []float32 {
	if len(b)%4 != 0 {
		return nil
	}
	v := make([]float32, len(b)/4)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return v
}

func norm(v []float32) float32 {
	var s float64
	for _, f := range v {
		s += float64(f) * float64(f)
	}
	return float32(math.Sqrt(s))
}

func dot(a, b []float32) float32 {
	var s float32
	for i := range a {
		s += a[i] * b[i]
	}
	return s
}

type entry struct {
	id   int64
	vec  []float32
	norm float32
}

// index holds the embedded chunks of the current embedding model, by item.
type index struct {
	mu     sync.RWMutex
	model  string
	byItem map[string][]entry
}

func newIndex() *index { return &index{byItem: map[string][]entry{}} }

// reset empties the index and sets its model.
func (ix *index) reset(model string, byItem map[string][]entry) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	if byItem == nil {
		byItem = map[string][]entry{}
	}
	ix.model, ix.byItem = model, byItem
}

// set replaces an item's entries, if they belong to the index's model.
func (ix *index) set(model, item string, entries []entry) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	if model != ix.model || len(entries) == 0 {
		delete(ix.byItem, item)
		return
	}
	ix.byItem[item] = entries
}

func (ix *index) remove(item string) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	delete(ix.byItem, item)
}

func (ix *index) stats() (model string, vectors, dims int) {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	for _, es := range ix.byItem {
		vectors += len(es)
		if dims == 0 && len(es) > 0 {
			dims = len(es[0].vec)
		}
	}
	return ix.model, vectors, dims
}

type scored struct {
	id    int64
	item  string
	score float64
}

// search returns the k chunks most similar to q among allowed items.
func (ix *index) search(model string, q []float32, k int, allowed func(item string) bool) []scored {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	qn := norm(q)
	if model != ix.model || qn == 0 {
		return nil
	}
	var out []scored
	for item, es := range ix.byItem {
		if !allowed(item) {
			continue
		}
		for _, e := range es {
			if len(e.vec) != len(q) || e.norm == 0 {
				continue
			}
			out = append(out, scored{id: e.id, item: item, score: float64(dot(q, e.vec) / (qn * e.norm))})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].score > out[j].score })
	if len(out) > k {
		out = out[:k]
	}
	return out
}
