// SPDX-License-Identifier: AGPL-3.0-or-later

package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
	"github.com/pocketbase/pocketbase/tools/types"
)

func init() {
	m.Register(upKnowledge, downKnowledge)
}

// upKnowledge adds the AI knowledge base: snippets the AI can search, the
// embedding settings, and the chunk tables behind the search.
//
// The knowledge base design follows LibreDesk's AI snippets
// (https://github.com/abhinavxd/libredesk, AGPL-3.0).
func upKnowledge(app core.App) error {
	agents, err := app.FindCollectionByNameOrId("ai_agents")
	if err != nil {
		return err
	}
	providers, err := app.FindCollectionByNameOrId("ai_providers")
	if err != nil {
		return err
	}

	items := core.NewBaseCollection("knowledge_items")
	items.ListRule = types.Pointer(ruleAdmin)
	items.ViewRule = types.Pointer(ruleAdmin)
	items.CreateRule = types.Pointer(ruleAdmin)
	items.UpdateRule = types.Pointer(ruleAdmin)
	items.DeleteRule = types.Pointer(ruleAdmin)
	items.Fields.Add(
		&core.SelectField{Name: "kind", Required: true, MaxSelect: 1, Values: []string{"snippet"}},
		&core.TextField{Name: "title", Required: true, Max: 300},
		&core.TextField{Name: "content", Max: 200000},
		&core.BoolField{Name: "enabled"},
		// agents limits the item to some agents; empty means every agent.
		&core.RelationField{Name: "agents", CollectionId: agents.Id, MaxSelect: 100},
		// Indexing state, written by the server.
		&core.SelectField{Name: "index_status", MaxSelect: 1, Values: []string{"pending", "indexing", "ready", "failed", "disabled"}},
		&core.TextField{Name: "index_error", Max: 2000},
		&core.NumberField{Name: "chunk_count", OnlyInt: true},
		&core.DateField{Name: "indexed_at"},
		&core.TextField{Name: "fingerprint", Max: 100},
	)
	addTimestamps(items)
	items.AddIndex("idx_knowledge_items_enabled", false, "enabled", "")
	if err := app.Save(items); err != nil {
		return err
	}

	// knowledge selects how an agent uses the knowledge base: off, the search
	// tool, or the tool plus automatic retrieval. Empty means the tool.
	agents.Fields.Add(&core.SelectField{Name: "knowledge", MaxSelect: 1, Values: []string{"off", "tool", "auto"}})
	if err := app.Save(agents); err != nil {
		return err
	}

	settings, err := app.FindCollectionByNameOrId("pd_settings")
	if err != nil {
		return err
	}
	settings.Fields.Add(
		&core.RelationField{Name: "embedding_provider", CollectionId: providers.Id, MaxSelect: 1},
		&core.TextField{Name: "embedding_model", Max: 200},
		&core.NumberField{Name: "embedding_dimensions", OnlyInt: true, Min: types.Pointer(0.0), Max: types.Pointer(8192.0)},
	)
	if err := app.Save(settings); err != nil {
		return err
	}

	steps, err := app.FindCollectionByNameOrId("ai_run_steps")
	if err != nil {
		return err
	}
	kind := steps.Fields.GetByName("kind").(*core.SelectField)
	kind.Values = append(kind.Values, "retrieval")
	if err := app.Save(steps); err != nil {
		return err
	}

	// Chunks are kept out of the REST API: they hold embedding vectors (BLOB
	// of little-endian float32) and are only read by the server.
	for _, q := range []string{
		`CREATE TABLE IF NOT EXISTS pd_knowledge_chunks (
			id        INTEGER PRIMARY KEY AUTOINCREMENT,
			item      TEXT NOT NULL,
			seq       INTEGER NOT NULL,
			heading   TEXT NOT NULL DEFAULT '',
			text      TEXT NOT NULL,
			model     TEXT NOT NULL DEFAULT '',
			dims      INTEGER NOT NULL DEFAULT 0,
			embedding BLOB
		)`,
		`CREATE INDEX IF NOT EXISTS idx_pd_knowledge_chunks_item ON pd_knowledge_chunks (item)`,
		`CREATE VIRTUAL TABLE IF NOT EXISTS pd_knowledge_fts USING fts5(
			title, heading, text, tokenize = 'unicode61 remove_diacritics 2'
		)`,
	} {
		if _, err := app.DB().NewQuery(q).Execute(); err != nil {
			return err
		}
	}
	return nil
}

func downKnowledge(app core.App) error {
	for _, t := range []string{"pd_knowledge_fts", "pd_knowledge_chunks"} {
		if _, err := app.DB().NewQuery("DROP TABLE IF EXISTS " + t).Execute(); err != nil {
			return err
		}
	}
	if c, err := app.FindCollectionByNameOrId("knowledge_items"); err == nil {
		if err := app.Delete(c); err != nil {
			return err
		}
	}
	if agents, err := app.FindCollectionByNameOrId("ai_agents"); err == nil {
		agents.Fields.RemoveByName("knowledge")
		if err := app.Save(agents); err != nil {
			return err
		}
	}
	if settings, err := app.FindCollectionByNameOrId("pd_settings"); err == nil {
		settings.Fields.RemoveByName("embedding_provider")
		settings.Fields.RemoveByName("embedding_model")
		settings.Fields.RemoveByName("embedding_dimensions")
		if err := app.Save(settings); err != nil {
			return err
		}
	}
	return nil
}
