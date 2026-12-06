// SPDX-License-Identifier: AGPL-3.0-or-later

package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

// DefaultRuleID is the seeded "run the AI on new messages" rule.
const DefaultRuleID = "pdruledefault01"

func init() {
	m.Register(upAutomations, downAutomations)
}

// upAutomations records which message a time rule fired for, so it fires
// once per quiet spell, and seeds a disabled default rule.
func upAutomations(app core.App) error {
	runs, err := app.FindCollectionByNameOrId("automation_runs")
	if err != nil {
		return err
	}
	runs.Fields.Add(&core.TextField{Name: "anchor", Max: 64})
	runs.AddIndex("idx_automation_runs_anchor", true, "rule, conversation, anchor", "anchor != ''")
	runs.AddIndex("idx_automation_runs_created", false, "created", "")
	if err := app.Save(runs); err != nil {
		return err
	}

	rules, err := app.FindCollectionByNameOrId("automation_rules")
	if err != nil {
		return err
	}
	rule := core.NewRecord(rules)
	rule.Id = DefaultRuleID
	rule.Set("name", "Let the AI answer new messages")
	rule.Set("description", "Runs the default AI agent (General settings) on every incoming message, unless a human has taken over.")
	rule.Set("enabled", false)
	rule.Set("trigger", "message.incoming")
	rule.Set("conditions", map[string]any{
		"logic": "all",
		"groups": []any{map[string]any{"logic": "all", "rules": []any{
			map[string]any{"field": "conversation.ai_paused", "op": "not_set", "value": ""},
		}}},
	})
	rule.Set("actions", []any{map[string]any{"type": "run_ai_agent", "value": ""}})
	rule.Set("mode", "all")
	rule.Set("position", 100)
	return app.Save(rule)
}

func downAutomations(app core.App) error {
	if rule, err := app.FindRecordById("automation_rules", DefaultRuleID); err == nil {
		if err := app.Delete(rule); err != nil {
			return err
		}
	}
	runs, err := app.FindCollectionByNameOrId("automation_runs")
	if err != nil {
		return err
	}
	runs.RemoveIndex("idx_automation_runs_anchor")
	runs.RemoveIndex("idx_automation_runs_created")
	runs.Fields.RemoveByName("anchor")
	return app.Save(runs)
}
