// SPDX-License-Identifier: AGPL-3.0-or-later

package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
	"github.com/pocketbase/pocketbase/tools/types"
)

func init() {
	m.Register(upAgentEssentials, downAgentEssentials)
}

// upAgentEssentials adds saved replies, the AI copilot and voice note
// transcription settings, message transcripts and image input for agents.
// Saved replies follow LibreDesk's macros (https://github.com/abhinavxd/libredesk, AGPL-3.0).
func upAgentEssentials(app core.App) error {
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		return err
	}
	providers, err := app.FindCollectionByNameOrId("ai_providers")
	if err != nil {
		return err
	}

	// A saved reply with no owner is shared and managed by admins; one with
	// an owner is that agent's own.
	mine := `(owner = "" || owner = @request.auth.id)`
	canned := core.NewBaseCollection("canned_responses")
	canned.ListRule = types.Pointer(ruleAuth + " && " + mine)
	canned.ViewRule = types.Pointer(ruleAuth + " && " + mine)
	canned.CreateRule = types.Pointer(ruleAuth + ` && (@request.auth.role = "admin" || @request.body.owner = @request.auth.id)`)
	canned.UpdateRule = types.Pointer(ruleAuth + ` && (@request.auth.role = "admin" || (owner = @request.auth.id && (@request.body.owner:isset = false || @request.body.owner = @request.auth.id)))`)
	canned.DeleteRule = types.Pointer(ruleAuth + ` && (@request.auth.role = "admin" || owner = @request.auth.id)`)
	canned.Fields.Add(
		&core.TextField{Name: "title", Required: true, Max: 200},
		// shortcut is typed after "/" in the composer.
		&core.TextField{Name: "shortcut", Required: true, Max: 40, Pattern: `^[a-z0-9][a-z0-9_-]{0,39}$`},
		&core.TextField{Name: "body", Required: true, Max: 4096},
		&core.RelationField{Name: "owner", CollectionId: users.Id, MaxSelect: 1, CascadeDelete: true},
		// Optional follow-up when sent: tags to add and a status to set.
		&core.JSONField{Name: "add_tags", MaxSize: 2 << 10},
		&core.SelectField{Name: "set_status", MaxSelect: 1, Values: []string{"open", "pending", "resolved"}},
	)
	addTimestamps(canned)
	canned.AddIndex("idx_canned_shortcut_owner", true, "shortcut, owner", "")
	if err := app.Save(canned); err != nil {
		return err
	}

	settings, err := app.FindCollectionByNameOrId("pd_settings")
	if err != nil {
		return err
	}
	settings.Fields.Add(
		// The copilot model; empty uses the default agent's provider and model.
		&core.RelationField{Name: "copilot_provider", CollectionId: providers.Id, MaxSelect: 1},
		&core.TextField{Name: "copilot_model", Max: 200},
		// Voice notes are transcribed with an OpenAI-compatible
		// /audio/transcriptions API when set.
		&core.RelationField{Name: "transcription_provider", CollectionId: providers.Id, MaxSelect: 1},
		&core.TextField{Name: "transcription_model", Max: 200},
	)
	if err := app.Save(settings); err != nil {
		return err
	}

	messages, err := app.FindCollectionByNameOrId("messages")
	if err != nil {
		return err
	}
	messages.Fields.Add(&core.TextField{Name: "transcript", Max: 20000})
	if err := app.Save(messages); err != nil {
		return err
	}

	agents, err := app.FindCollectionByNameOrId("ai_agents")
	if err != nil {
		return err
	}
	// see_images sends the customer's recent photos to the model.
	agents.Fields.Add(&core.BoolField{Name: "see_images"})
	return app.Save(agents)
}

func downAgentEssentials(app core.App) error {
	if c, err := app.FindCollectionByNameOrId("canned_responses"); err == nil {
		if err := app.Delete(c); err != nil {
			return err
		}
	}
	for col, fields := range map[string][]string{
		"pd_settings": {"copilot_provider", "copilot_model", "transcription_provider", "transcription_model"},
		"messages":    {"transcript"},
		"ai_agents":   {"see_images"},
	} {
		c, err := app.FindCollectionByNameOrId(col)
		if err != nil {
			continue
		}
		for _, f := range fields {
			c.Fields.RemoveByName(f)
		}
		if err := app.Save(c); err != nil {
			return err
		}
	}
	return nil
}
