// SPDX-License-Identifier: AGPL-3.0-or-later

package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
	"github.com/pocketbase/pocketbase/tools/types"
)

// API rules. Superusers bypass every rule; custom /api/pd routes do the
// writes that have side effects (sends, events, secrets).
const (
	ruleAuth  = `@request.auth.id != "" && @request.auth.collectionName = "users"`
	ruleAdmin = `@request.auth.collectionName = "users" && @request.auth.role = "admin"`
)

func init() {
	m.Register(up, down)
}

func up(app core.App) error {
	users, err := setupUsers(app)
	if err != nil {
		return err
	}

	inboxes := core.NewBaseCollection("inboxes")
	inboxes.ListRule = types.Pointer(ruleAuth)
	inboxes.ViewRule = types.Pointer(ruleAuth)
	inboxes.CreateRule = types.Pointer(ruleAdmin)
	inboxes.UpdateRule = types.Pointer(ruleAdmin)
	inboxes.DeleteRule = types.Pointer(ruleAdmin)
	inboxes.Fields.Add(
		&core.TextField{Name: "name", Required: true, Max: 100},
		&core.BoolField{Name: "enabled"},
		&core.TextField{Name: "phone_number_id", Required: true, Max: 64},
		&core.TextField{Name: "waba_id", Max: 64},
		&core.TextField{Name: "api_version", Max: 16},
		&core.TextField{Name: "display_phone", Max: 32},
		// Secrets are hidden from the API and encrypted; they are written
		// through /api/pd/secrets only.
		&core.TextField{Name: "access_token", Hidden: true},
		&core.TextField{Name: "app_secret", Hidden: true},
		&core.TextField{Name: "verify_token", Hidden: true},
		&core.BoolField{Name: "auth_error"},
	)
	addTimestamps(inboxes)
	inboxes.AddIndex("idx_inboxes_phone_number_id", false, "phone_number_id", "")
	if err := app.Save(inboxes); err != nil {
		return err
	}

	contacts := core.NewBaseCollection("contacts")
	contacts.ListRule = types.Pointer(ruleAuth)
	contacts.ViewRule = types.Pointer(ruleAuth)
	contacts.UpdateRule = types.Pointer(ruleAuth + ` && @request.body.phone:isset = false`)
	contacts.DeleteRule = types.Pointer(ruleAdmin)
	contacts.Fields.Add(
		&core.TextField{Name: "name", Max: 200},
		// phone is the WhatsApp number (wa_id). A BSUID is never stored here.
		&core.TextField{Name: "phone", Max: 32},
		&core.EmailField{Name: "email"},
		&core.TextField{Name: "notes", Max: 10000},
		&core.BoolField{Name: "blocked"},
	)
	addTimestamps(contacts)
	contacts.AddIndex("idx_contacts_phone", false, "phone", "")
	if err := app.Save(contacts); err != nil {
		return err
	}

	identities := core.NewBaseCollection("contact_identities")
	identities.ListRule = types.Pointer(ruleAuth)
	identities.ViewRule = types.Pointer(ruleAuth)
	identities.Fields.Add(
		&core.RelationField{Name: "contact", CollectionId: contacts.Id, Required: true, MaxSelect: 1, CascadeDelete: true},
		&core.SelectField{Name: "channel", Required: true, MaxSelect: 1, Values: []string{"whatsapp"}},
		&core.TextField{Name: "identifier", Required: true, Max: 1000},
	)
	addTimestamps(identities)
	identities.AddIndex("idx_identities_channel_identifier", true, "channel, identifier", "")
	identities.AddIndex("idx_identities_contact", false, "contact", "")
	if err := app.Save(identities); err != nil {
		return err
	}

	providers := core.NewBaseCollection("ai_providers")
	providers.ListRule = types.Pointer(ruleAdmin)
	providers.ViewRule = types.Pointer(ruleAdmin)
	providers.CreateRule = types.Pointer(ruleAdmin)
	providers.UpdateRule = types.Pointer(ruleAdmin)
	providers.DeleteRule = types.Pointer(ruleAdmin)
	providers.Fields.Add(
		&core.TextField{Name: "name", Required: true, Max: 100},
		&core.SelectField{Name: "kind", Required: true, MaxSelect: 1, Values: []string{"anthropic", "openai_compat"}},
		&core.TextField{Name: "base_url", Max: 500},
		&core.TextField{Name: "api_key", Hidden: true},
		// refusal_fallbacks turns on Claude's server-side fallback on refusals.
		&core.BoolField{Name: "refusal_fallbacks"},
	)
	addTimestamps(providers)
	if err := app.Save(providers); err != nil {
		return err
	}

	tools := core.NewBaseCollection("ai_tools")
	tools.ListRule = types.Pointer(ruleAdmin)
	tools.ViewRule = types.Pointer(ruleAdmin)
	tools.CreateRule = types.Pointer(ruleAdmin)
	tools.UpdateRule = types.Pointer(ruleAdmin)
	tools.DeleteRule = types.Pointer(ruleAdmin)
	tools.Fields.Add(
		&core.TextField{Name: "name", Required: true, Max: 64, Pattern: `^[a-z][a-z0-9_]{0,63}$`},
		&core.TextField{Name: "description", Required: true, Max: 2000},
		&core.SelectField{Name: "method", Required: true, MaxSelect: 1, Values: []string{"GET", "POST", "PUT", "PATCH", "DELETE"}},
		&core.URLField{Name: "url", Required: true},
		// headers is an encrypted JSON object, written through /api/pd/secrets.
		&core.TextField{Name: "headers", Hidden: true},
		&core.JSONField{Name: "params_schema", MaxSize: 64 << 10},
		&core.BoolField{Name: "requires_approval"},
		&core.NumberField{Name: "timeout_ms", OnlyInt: true, Min: types.Pointer(0.0), Max: types.Pointer(60000.0)},
		&core.BoolField{Name: "enabled"},
	)
	addTimestamps(tools)
	tools.AddIndex("idx_ai_tools_name", true, "name", "")
	if err := app.Save(tools); err != nil {
		return err
	}

	agents := core.NewBaseCollection("ai_agents")
	agents.ListRule = types.Pointer(ruleAuth)
	agents.ViewRule = types.Pointer(ruleAuth)
	agents.CreateRule = types.Pointer(ruleAdmin)
	agents.UpdateRule = types.Pointer(ruleAdmin)
	agents.DeleteRule = types.Pointer(ruleAdmin)
	agents.Fields.Add(
		&core.TextField{Name: "name", Required: true, Max: 100},
		&core.BoolField{Name: "enabled"},
		&core.RelationField{Name: "provider", CollectionId: providers.Id, MaxSelect: 1},
		&core.TextField{Name: "model", Max: 100},
		&core.SelectField{Name: "effort", MaxSelect: 1, Values: []string{"low", "medium", "high", "xhigh", "max"}},
		&core.TextField{Name: "instructions", Max: 20000},
		&core.TextField{Name: "guardrails", Max: 10000},
		&core.JSONField{Name: "builtin_tools", MaxSize: 8 << 10},
		&core.RelationField{Name: "tools", CollectionId: tools.Id, MaxSelect: 50},
		&core.SelectField{Name: "mode", MaxSelect: 1, Values: []string{"auto_reply", "draft"}},
		&core.NumberField{Name: "max_steps", OnlyInt: true, Min: types.Pointer(0.0), Max: types.Pointer(50.0)},
		&core.NumberField{Name: "max_replies_per_run", OnlyInt: true, Min: types.Pointer(0.0), Max: types.Pointer(10.0)},
		&core.NumberField{Name: "max_ai_turns", OnlyInt: true, Min: types.Pointer(0.0), Max: types.Pointer(100.0)},
		&core.RelationField{Name: "handoff_assignee", CollectionId: users.Id, MaxSelect: 1},
	)
	addTimestamps(agents)
	if err := app.Save(agents); err != nil {
		return err
	}

	conversations := core.NewBaseCollection("conversations")
	conversations.ListRule = types.Pointer(ruleAuth)
	conversations.ViewRule = types.Pointer(ruleAuth)
	conversations.Fields.Add(
		&core.RelationField{Name: "contact", CollectionId: contacts.Id, Required: true, MaxSelect: 1, CascadeDelete: true},
		&core.RelationField{Name: "inbox", CollectionId: inboxes.Id, Required: true, MaxSelect: 1, CascadeDelete: true},
		&core.SelectField{Name: "status", Required: true, MaxSelect: 1, Values: []string{"open", "pending", "resolved"}},
		&core.RelationField{Name: "assignee", CollectionId: users.Id, MaxSelect: 1},
		&core.RelationField{Name: "ai_agent", CollectionId: agents.Id, MaxSelect: 1},
		&core.BoolField{Name: "ai_paused"},
		&core.BoolField{Name: "needs_human"},
		&core.JSONField{Name: "tags", MaxSize: 4 << 10},
		&core.DateField{Name: "last_inbound_at"},
		&core.DateField{Name: "last_message_at"},
		&core.TextField{Name: "last_message_preview", Max: 300},
		&core.NumberField{Name: "unread_count", OnlyInt: true},
		&core.DateField{Name: "resolved_at"},
	)
	addTimestamps(conversations)
	conversations.AddIndex("idx_conversations_contact_inbox", false, "contact, inbox, status", "")
	conversations.AddIndex("idx_conversations_last_message", false, "last_message_at", "")
	if err := app.Save(conversations); err != nil {
		return err
	}

	messages := core.NewBaseCollection("messages")
	messages.ListRule = types.Pointer(ruleAuth)
	messages.ViewRule = types.Pointer(ruleAuth)
	messages.Fields.Add(
		&core.RelationField{Name: "conversation", CollectionId: conversations.Id, Required: true, MaxSelect: 1, CascadeDelete: true},
		&core.RelationField{Name: "inbox", CollectionId: inboxes.Id, Required: true, MaxSelect: 1, CascadeDelete: true},
		&core.SelectField{Name: "direction", Required: true, MaxSelect: 1, Values: []string{"in", "out", "note", "activity"}},
		&core.SelectField{Name: "sender_type", Required: true, MaxSelect: 1, Values: []string{"contact", "user", "ai", "system"}},
		&core.RelationField{Name: "sender_user", CollectionId: users.Id, MaxSelect: 1},
		&core.RelationField{Name: "sender_ai", CollectionId: agents.Id, MaxSelect: 1},
		&core.SelectField{Name: "kind", Required: true, MaxSelect: 1, Values: []string{
			"text", "image", "audio", "video", "document", "sticker", "location",
			"contacts", "interactive", "button", "template", "unsupported",
		}},
		&core.TextField{Name: "body", Max: 65536},
		&core.FileField{Name: "attachments", MaxSelect: 10, MaxSize: 100 << 20, Protected: true},
		&core.TextField{Name: "wa_message_id", Max: 256},
		&core.TextField{Name: "reply_to_wa_id", Max: 256},
		&core.SelectField{Name: "status", MaxSelect: 1, Values: []string{"received", "pending", "sent", "delivered", "read", "failed"}},
		&core.TextField{Name: "error", Max: 2000},
		&core.JSONField{Name: "meta", MaxSize: 64 << 10},
	)
	addTimestamps(messages)
	messages.AddIndex("idx_messages_inbox_wamid", true, "inbox, wa_message_id", "wa_message_id != ''")
	messages.AddIndex("idx_messages_conversation", false, "conversation, created", "")
	messages.AddIndex("idx_messages_status", false, "status", "")
	if err := app.Save(messages); err != nil {
		return err
	}

	templates := core.NewBaseCollection("wa_templates")
	templates.ListRule = types.Pointer(ruleAuth)
	templates.ViewRule = types.Pointer(ruleAuth)
	templates.Fields.Add(
		&core.RelationField{Name: "inbox", CollectionId: inboxes.Id, Required: true, MaxSelect: 1, CascadeDelete: true},
		&core.TextField{Name: "meta_id", Max: 64},
		&core.TextField{Name: "name", Required: true, Max: 512},
		&core.TextField{Name: "language", Required: true, Max: 16},
		&core.TextField{Name: "category", Max: 32},
		&core.TextField{Name: "status", Max: 32},
		&core.JSONField{Name: "components", MaxSize: 64 << 10},
	)
	addTimestamps(templates)
	templates.AddIndex("idx_wa_templates_unique", true, "inbox, name, language", "")
	if err := app.Save(templates); err != nil {
		return err
	}

	jobs := core.NewBaseCollection("jobs")
	jobs.Fields.Add(
		&core.TextField{Name: "kind", Required: true, Max: 64},
		&core.JSONField{Name: "payload", MaxSize: 16 << 20},
		&core.SelectField{Name: "status", Required: true, MaxSelect: 1, Values: []string{"pending", "running", "done", "dead", "dropped"}},
		&core.NumberField{Name: "attempts", OnlyInt: true},
		&core.NumberField{Name: "max_attempts", OnlyInt: true},
		&core.DateField{Name: "run_after"},
		&core.DateField{Name: "locked_until"},
		&core.TextField{Name: "last_error", Max: 4000},
		&core.TextField{Name: "dedupe_key", Max: 200},
		// lane serializes jobs: at most one job of a lane runs at a time (e.g. one
		// conversation's outbound sends stay in order).
		&core.TextField{Name: "lane", Max: 200},
	)
	addTimestamps(jobs)
	jobs.AddIndex("idx_jobs_claim", false, "status, run_after", "")
	jobs.AddIndex("idx_jobs_dedupe", true, "dedupe_key", "dedupe_key != '' AND status = 'pending'")
	if err := app.Save(jobs); err != nil {
		return err
	}

	runs := core.NewBaseCollection("ai_runs")
	runs.ListRule = types.Pointer(ruleAuth)
	runs.ViewRule = types.Pointer(ruleAuth)
	runs.Fields.Add(
		&core.RelationField{Name: "agent", CollectionId: agents.Id, MaxSelect: 1},
		&core.RelationField{Name: "conversation", CollectionId: conversations.Id, MaxSelect: 1, CascadeDelete: true},
		&core.TextField{Name: "trigger", Max: 200},
		&core.SelectField{Name: "status", Required: true, MaxSelect: 1, Values: []string{
			"queued", "running", "awaiting_approval", "completed", "handed_off", "failed", "refused", "skipped",
		}},
		&core.TextField{Name: "model", Max: 100},
		&core.TextField{Name: "stop_reason", Max: 64},
		&core.NumberField{Name: "input_tokens", OnlyInt: true},
		&core.NumberField{Name: "output_tokens", OnlyInt: true},
		&core.NumberField{Name: "cache_read_tokens", OnlyInt: true},
		&core.NumberField{Name: "cache_write_tokens", OnlyInt: true},
		&core.NumberField{Name: "steps", OnlyInt: true},
		&core.NumberField{Name: "replies", OnlyInt: true},
		&core.TextField{Name: "error", Max: 4000},
		// state holds the transcript needed to resume a run paused for approval.
		&core.JSONField{Name: "state", MaxSize: 4 << 20, Hidden: true},
		&core.DateField{Name: "started_at"},
		&core.DateField{Name: "finished_at"},
	)
	addTimestamps(runs)
	runs.AddIndex("idx_ai_runs_conversation", false, "conversation, created", "")
	if err := app.Save(runs); err != nil {
		return err
	}

	steps := core.NewBaseCollection("ai_run_steps")
	steps.ListRule = types.Pointer(ruleAuth)
	steps.ViewRule = types.Pointer(ruleAuth)
	steps.Fields.Add(
		&core.RelationField{Name: "run", CollectionId: runs.Id, Required: true, MaxSelect: 1, CascadeDelete: true},
		&core.NumberField{Name: "seq", OnlyInt: true},
		&core.SelectField{Name: "kind", Required: true, MaxSelect: 1, Values: []string{
			"llm_call", "tool_call", "tool_result", "approval", "handoff", "note", "error",
		}},
		&core.TextField{Name: "name", Max: 200},
		&core.TextField{Name: "tool_use_id", Max: 200},
		&core.JSONField{Name: "input", MaxSize: 1 << 20},
		&core.JSONField{Name: "output", MaxSize: 1 << 20},
		&core.BoolField{Name: "is_error"},
		&core.SelectField{Name: "approval", MaxSelect: 1, Values: []string{"pending", "approved", "declined"}},
		&core.NumberField{Name: "duration_ms", OnlyInt: true},
		&core.NumberField{Name: "input_tokens", OnlyInt: true},
		&core.NumberField{Name: "output_tokens", OnlyInt: true},
	)
	addTimestamps(steps)
	steps.AddIndex("idx_ai_run_steps_run", false, "run, seq", "")
	if err := app.Save(steps); err != nil {
		return err
	}

	rules := core.NewBaseCollection("automation_rules")
	rules.ListRule = types.Pointer(ruleAuth)
	rules.ViewRule = types.Pointer(ruleAuth)
	rules.CreateRule = types.Pointer(ruleAdmin)
	rules.UpdateRule = types.Pointer(ruleAdmin)
	rules.DeleteRule = types.Pointer(ruleAdmin)
	rules.Fields.Add(
		&core.TextField{Name: "name", Required: true, Max: 200},
		&core.TextField{Name: "description", Max: 2000},
		&core.BoolField{Name: "enabled"},
		&core.SelectField{Name: "trigger", Required: true, MaxSelect: 1, Values: []string{
			"conversation.created", "message.incoming", "message.outgoing",
			"conversation.status_changed", "conversation.assigned", "ai.handoff",
			"time.no_reply", "time.idle",
		}},
		&core.NumberField{Name: "trigger_minutes", OnlyInt: true, Min: types.Pointer(0.0)},
		&core.JSONField{Name: "conditions", MaxSize: 64 << 10},
		&core.JSONField{Name: "actions", MaxSize: 64 << 10},
		&core.SelectField{Name: "mode", MaxSelect: 1, Values: []string{"all", "first_match"}},
		&core.NumberField{Name: "position", OnlyInt: true},
	)
	addTimestamps(rules)
	if err := app.Save(rules); err != nil {
		return err
	}

	ruleRuns := core.NewBaseCollection("automation_runs")
	ruleRuns.ListRule = types.Pointer(ruleAdmin)
	ruleRuns.ViewRule = types.Pointer(ruleAdmin)
	ruleRuns.Fields.Add(
		&core.RelationField{Name: "rule", CollectionId: rules.Id, MaxSelect: 1, CascadeDelete: true},
		&core.RelationField{Name: "conversation", CollectionId: conversations.Id, MaxSelect: 1, CascadeDelete: true},
		&core.TextField{Name: "event", Max: 64},
		&core.BoolField{Name: "matched"},
		&core.JSONField{Name: "actions_result", MaxSize: 64 << 10},
		&core.TextField{Name: "error", Max: 4000},
	)
	addTimestamps(ruleRuns)
	ruleRuns.AddIndex("idx_automation_runs_rule", false, "rule, created", "")
	if err := app.Save(ruleRuns); err != nil {
		return err
	}

	settings := core.NewBaseCollection("pd_settings")
	settings.ListRule = types.Pointer(ruleAuth)
	settings.ViewRule = types.Pointer(ruleAuth)
	settings.UpdateRule = types.Pointer(ruleAdmin)
	settings.Fields.Add(
		&core.BoolField{Name: "ai_enabled"},
		&core.RelationField{Name: "default_ai_agent", CollectionId: agents.Id, MaxSelect: 1},
		&core.TextField{Name: "workspace_instructions", Max: 20000},
	)
	addTimestamps(settings)
	if err := app.Save(settings); err != nil {
		return err
	}
	// One settings row, created here so the app can always load it.
	row := core.NewRecord(settings)
	row.Id = "pdsettings00001"
	row.Set("ai_enabled", false)
	return app.Save(row)
}

// setupUsers turns PocketBase's default users collection into the agent
// accounts: a role field, no public sign-up and admin-managed accounts.
func setupUsers(app core.App) (*core.Collection, error) {
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		return nil, err
	}
	users.Fields.Add(
		&core.SelectField{Name: "role", Required: true, MaxSelect: 1, Values: []string{"admin", "agent"}},
		&core.BoolField{Name: "available"},
	)
	users.ListRule = types.Pointer(ruleAuth)
	users.ViewRule = types.Pointer(ruleAuth)
	users.CreateRule = types.Pointer(ruleAdmin)
	// Users edit their own profile but not their role; admins edit anyone.
	users.UpdateRule = types.Pointer(ruleAdmin + ` || (id = @request.auth.id && @request.body.role:isset = false)`)
	users.DeleteRule = types.Pointer(ruleAdmin + ` && id != @request.auth.id`)
	users.OAuth2.Enabled = false
	return users, app.Save(users)
}

func addTimestamps(c *core.Collection) {
	c.Fields.Add(
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
}

func down(app core.App) error {
	for _, name := range []string{
		"pd_settings", "automation_runs", "automation_rules", "ai_run_steps", "ai_runs", "jobs",
		"wa_templates", "messages", "conversations", "ai_agents", "ai_tools", "ai_providers",
		"contact_identities", "contacts", "inboxes",
	} {
		c, err := app.FindCollectionByNameOrId(name)
		if err != nil {
			continue
		}
		if err := app.Delete(c); err != nil {
			return err
		}
	}
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		return err
	}
	users.Fields.RemoveByName("role")
	users.Fields.RemoveByName("available")
	return app.Save(users)
}
