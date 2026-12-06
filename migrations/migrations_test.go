// SPDX-License-Identifier: AGPL-3.0-or-later

package migrations_test

import (
	"testing"

	"github.com/SebasXeon/pocketdesk/internal/testutil"
)

func TestSchema(t *testing.T) {
	app := testutil.NewApp(t)
	for _, name := range []string{
		"users", "inboxes", "contacts", "contact_identities", "conversations", "messages",
		"wa_templates", "jobs", "ai_providers", "ai_tools", "ai_agents", "ai_runs",
		"ai_run_steps", "automation_rules", "automation_runs", "pd_settings",
	} {
		if _, err := app.FindCollectionByNameOrId(name); err != nil {
			t.Errorf("collection %s: %v", name, err)
		}
	}
	if _, err := app.FindRecordById("pd_settings", "pdsettings00001"); err != nil {
		t.Errorf("settings row: %v", err)
	}
}

func TestIdentityUnique(t *testing.T) {
	app := testutil.NewApp(t)
	c := testutil.MustSave(t, app, "contacts", map[string]any{"name": "A"})
	testutil.MustSave(t, app, "contact_identities", map[string]any{"contact": c.Id, "channel": "whatsapp", "identifier": "15550001111"})
	col, _ := app.FindCollectionByNameOrId("contact_identities")
	dup := newRecord(col, map[string]any{"contact": c.Id, "channel": "whatsapp", "identifier": "15550001111"})
	if err := app.Save(dup); err == nil {
		t.Fatal("duplicate identity must be rejected")
	}
}
