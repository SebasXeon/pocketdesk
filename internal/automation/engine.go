// SPDX-License-Identifier: AGPL-3.0-or-later

package automation

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"

	"github.com/SebasXeon/pocketdesk/internal/agents"
	"github.com/SebasXeon/pocketdesk/internal/events"
	"github.com/SebasXeon/pocketdesk/internal/jobs"
	"github.com/SebasXeon/pocketdesk/internal/outbound"
)

// MaxDepth bounds chains of automation and AI steps. An event caused by a
// customer or a human has depth 0; each rule or AI step adds one. Events at
// MaxDepth are not evaluated, so rules cannot loop. Three levels let a
// rule start the AI (1), the AI hand off (2), and a rule react to the
// handoff.
const MaxDepth = 3

// Time triggers, checked every minute.
const (
	TriggerNoReply = "time.no_reply" // the customer wrote last and has waited N minutes
	TriggerIdle    = "time.idle"     // nobody has written for N minutes
)

// Starter starts AI agent runs.
type Starter interface {
	Start(app core.App, agentID, convID, trigger string, depth int) (string, error)
}

// Engine evaluates rules.
type Engine struct {
	App    core.App
	Sender *outbound.Sender
	Agents Starter
	Queue  *jobs.Queue
	Emit   events.Emitter
	Log    *slog.Logger
	Now    func() time.Time
}

// New returns an engine.
func New(app core.App, sender *outbound.Sender, starter Starter, q *jobs.Queue, emit events.Emitter) *Engine {
	return &Engine{App: app, Sender: sender, Agents: starter, Queue: q, Emit: emit,
		Log: app.Logger().With("component", "automation"), Now: time.Now}
}

// Register consumes events from the queue and checks rules when they are saved.
func (e *Engine) Register(q *jobs.Queue) {
	q.Register(events.JobKind, e.handleJob)
	e.App.OnRecordValidate("automation_rules").BindFunc(func(re *core.RecordEvent) error {
		if _, _, err := Parse([]byte(re.Record.GetString("conditions")), []byte(re.Record.GetString("actions"))); err != nil {
			return err
		}
		if strings.HasPrefix(re.Record.GetString("trigger"), "time.") && re.Record.GetInt("trigger_minutes") < 1 {
			return errors.New("time triggers need a number of minutes")
		}
		return re.Next()
	})
}

func (e *Engine) handleJob(_ context.Context, job *jobs.Job) error {
	var ev events.Event
	if err := json.Unmarshal(job.Payload, &ev); err != nil {
		return jobs.Drop(err)
	}
	return e.Handle(ev)
}

// ActionResult is what one action did, kept in automation_runs.
type ActionResult struct {
	Type   string `json:"type"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// Handle evaluates the rules for one event.
func (e *Engine) Handle(ev events.Event) error {
	if ev.Depth >= MaxDepth {
		e.Log.Debug("event too deep for automations", "event", ev.Name, "conversation", ev.ConversationID, "depth", ev.Depth)
		return nil
	}
	conv, err := e.App.FindRecordById("conversations", ev.ConversationID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // deleted since
	} else if err != nil {
		return err
	}

	var rules []*core.Record
	anchor, _ := ev.Data["anchor"].(string)
	if strings.HasPrefix(ev.Name, "time.") {
		id, _ := ev.Data["rule_id"].(string)
		rule, err := e.App.FindRecordById("automation_rules", id)
		if err != nil || !rule.GetBool("enabled") || rule.GetString("trigger") != ev.Name {
			return nil
		}
		rules = []*core.Record{rule}
	} else {
		rules, err = e.App.FindRecordsByFilter("automation_rules", "enabled = true && trigger = {:t}", "position,created", 0, 0, dbx.Params{"t": ev.Name})
		if err != nil {
			return err
		}
	}

	var facts Facts
	for _, rule := range rules {
		// A rule never reacts to what it did itself.
		if ev.Actor == events.ActorAutomation && ev.ActorID == rule.Id {
			continue
		}
		if anchor != "" && e.fired(rule.Id, conv.Id, anchor) {
			continue
		}
		conds, actions, err := Parse([]byte(rule.GetString("conditions")), []byte(rule.GetString("actions")))
		if err != nil {
			e.logRun(rule, conv, ev, anchor, nil, err.Error())
			continue
		}
		if facts == nil {
			if facts, err = e.Facts(conv, ev); err != nil {
				return err
			}
		}
		if !conds.Match(facts) {
			continue
		}
		results := e.run(rule, conv, ev, facts, actions)
		var errs []string
		for _, r := range results {
			if !r.OK {
				errs = append(errs, r.Type+": "+r.Detail)
			}
		}
		e.logRun(rule, conv, ev, anchor, results, strings.Join(errs, "; "))
		if rule.GetString("mode") == "first_match" {
			break
		}
		// Later rules see what this one changed.
		if conv, err = e.App.FindRecordById("conversations", conv.Id); err != nil {
			return nil
		}
		facts = nil
	}
	return nil
}

func (e *Engine) fired(ruleID, convID, anchor string) bool {
	n, _ := e.App.CountRecords("automation_runs", dbx.HashExp{"rule": ruleID, "conversation": convID, "anchor": anchor})
	return n > 0
}

func (e *Engine) logRun(rule, conv *core.Record, ev events.Event, anchor string, results []ActionResult, errMsg string) {
	col, err := e.App.FindCachedCollectionByNameOrId("automation_runs")
	if err != nil {
		return
	}
	r := core.NewRecord(col)
	r.Set("rule", rule.Id)
	r.Set("conversation", conv.Id)
	r.Set("event", ev.Name)
	r.Set("matched", results != nil)
	if results == nil {
		results = []ActionResult{}
	}
	r.Set("actions_result", results)
	r.Set("anchor", anchor)
	if len(errMsg) > 4000 {
		errMsg = errMsg[:4000]
	}
	r.Set("error", errMsg)
	if err := e.App.Save(r); err != nil {
		e.Log.Error("logging automation run", "rule", rule.Id, "error", err)
	}
}

// Facts loads the values rules test for an event on conv.
func (e *Engine) Facts(conv *core.Record, ev events.Event) (Facts, error) {
	f := Facts{
		FieldInbox:      conv.GetString("inbox"),
		FieldStatus:     conv.GetString("status"),
		FieldAssignee:   conv.GetString("assignee"),
		FieldTags:       conv.GetStringSlice("tags"),
		FieldAIPaused:   conv.GetBool("ai_paused"),
		FieldNeedsHuman: conv.GetBool("needs_human"),
	}
	if contact, err := e.App.FindRecordById("contacts", conv.GetString("contact")); err == nil {
		f[FieldContactName] = contact.GetString("name")
		f[FieldContactPhone] = contact.GetString("phone")
		f[FieldContactHasPhone] = contact.GetString("phone") != ""
	}
	if ev.MessageID != "" {
		if msg, err := e.App.FindRecordById("messages", ev.MessageID); err == nil {
			f[FieldMessageText] = msg.GetString("body")
			f[FieldMessageKind] = msg.GetString("kind")
		}
	}
	n, err := e.App.CountRecords("messages", dbx.HashExp{"conversation": conv.Id, "direction": "in"})
	if err != nil {
		return nil, err
	}
	f[FieldFirstMessage] = n == 1
	if last := conv.GetDateTime("last_inbound_at"); !last.IsZero() {
		f[FieldMinutesSinceLast] = int(e.Now().Sub(last.Time()).Minutes())
	}
	return f, nil
}

// run performs a matched rule's actions. A failed action does not stop the
// others.
func (e *Engine) run(rule, conv *core.Record, ev events.Event, f Facts, actions []Action) []ActionResult {
	out := make([]ActionResult, 0, len(actions))
	for _, a := range actions {
		detail, err := e.do(rule, conv, ev, f, a)
		res := ActionResult{Type: a.Type, OK: err == nil, Detail: detail}
		if err != nil {
			res.Detail = err.Error()
		}
		out = append(out, res)
	}
	return out
}

// skipped marks an action that had nothing to do; it is not an error.
func skipped(reason string) (string, error) { return "skipped: " + reason, nil }

func (e *Engine) do(rule, conv *core.Record, ev events.Event, f Facts, a Action) (string, error) {
	depth := ev.Depth + 1
	author := outbound.Author{Type: "system", Rule: rule.Id, Depth: depth}
	switch a.Type {
	case ActRunAgent:
		agentID := a.Value
		if agentID == "" {
			settings, err := e.App.FindRecordById("pd_settings", agents.SettingsID)
			if err != nil {
				return "", err
			}
			if agentID = settings.GetString("default_ai_agent"); agentID == "" {
				return "", errors.New("no default AI agent is set in the general settings")
			}
		}
		runID, err := e.Agents.Start(e.App, agentID, conv.Id, "rule:"+rule.Id, depth)
		switch {
		case errors.Is(err, agents.ErrAIDisabled), errors.Is(err, agents.ErrPaused), errors.Is(err, agents.ErrAwaiting), errors.Is(err, agents.ErrAgentOff):
			return skipped(err.Error())
		case err != nil:
			return "", err
		}
		return "run " + runID, nil

	case ActAssign:
		if a.Value != "" {
			if _, err := e.App.FindRecordById("users", a.Value); err != nil {
				return "", errors.New("the user no longer exists")
			}
		}
		return "", e.update(rule, conv, depth, func(c *core.Record) []events.Event {
			if c.GetString("assignee") == a.Value {
				return nil
			}
			c.Set("assignee", a.Value)
			return []events.Event{{Name: events.ConversationAssigned, Data: map[string]any{"user_id": a.Value}}}
		})

	case ActSetStatus:
		return "", e.update(rule, conv, depth, func(c *core.Record) []events.Event { return setStatus(c, a.Value, e.Now()) })

	case ActAddTags, ActRemoveTags:
		tags := cleanTags(SplitList(a.Value))
		return "", e.update(rule, conv, depth, func(c *core.Record) []events.Event {
			cur := c.GetStringSlice("tags")
			if a.Type == ActAddTags {
				for _, t := range tags {
					if !slices.Contains(cur, t) {
						cur = append(cur, t)
					}
				}
			} else {
				cur = slices.DeleteFunc(cur, func(t string) bool { return slices.Contains(tags, t) })
			}
			c.Set("tags", cur)
			return nil
		})

	case ActSendReply, ActAddNote:
		msg, err := e.Sender.Send(conv, outbound.Reply{Body: Render(a.Value, f), Note: a.Type == ActAddNote, Author: author})
		if err != nil {
			return "", err
		}
		return "message " + msg.Id, nil

	case ActHandoff:
		return "", e.update(rule, conv, depth, func(c *core.Record) []events.Event {
			c.Set("ai_paused", true)
			c.Set("needs_human", true)
			return setStatus(c, "open", e.Now())
		})

	case ActPauseAI, ActResumeAI:
		pause := a.Type == ActPauseAI
		return "", e.update(rule, conv, depth, func(c *core.Record) []events.Event {
			c.Set("ai_paused", pause)
			if !pause {
				c.Set("needs_human", false)
			}
			return nil
		})
	}
	return "", fmt.Errorf("unknown action %q", a.Type)
}

func setStatus(c *core.Record, status string, now time.Time) []events.Event {
	old := c.GetString("status")
	if old == status {
		return nil
	}
	c.Set("status", status)
	if status == "resolved" {
		c.Set("resolved_at", now.UTC())
		c.Set("needs_human", false)
	}
	return []events.Event{{Name: events.ConversationStatusChanged, Data: map[string]any{"from": old, "to": status}}}
}

// cleanTags trims, lowercases and dedupes tags, like the API does.
func cleanTags(in []string) []string {
	out := []string{}
	for _, t := range in {
		t = strings.ToLower(strings.TrimSpace(t))
		if t != "" && len(t) <= 50 && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

// update changes the conversation and emits the resulting events as the
// rule, one level deeper.
func (e *Engine) update(rule, conv *core.Record, depth int, change func(*core.Record) []events.Event) error {
	return e.App.RunInTransaction(func(tx core.App) error {
		c, err := tx.FindRecordById("conversations", conv.Id)
		if err != nil {
			return err
		}
		evs := change(c)
		if err := tx.Save(c); err != nil {
			return err
		}
		for _, ev := range evs {
			ev.ConversationID = c.Id
			ev.Actor = events.ActorAutomation
			ev.ActorID = rule.Id
			ev.Depth = depth
			if err := e.Emit(tx, ev); err != nil {
				return err
			}
		}
		return nil
	})
}

// Tick queues time-trigger events for conversations that have waited long
// enough. It runs every minute. Each rule fires once per conversation and
// quiet spell: the anchor is the last message a customer, agent or AI
// wrote, so the rule's own replies and notes do not re-arm it.
func (e *Engine) Tick() error {
	rules, err := e.App.FindRecordsByFilter("automation_rules",
		"enabled = true && trigger_minutes > 0 && (trigger = {:a} || trigger = {:b})", "position", 0, 0,
		dbx.Params{"a": TriggerNoReply, "b": TriggerIdle})
	if err != nil {
		return err
	}
	for _, rule := range rules {
		cutoff, _ := types.ParseDateTime(e.Now().Add(-time.Duration(rule.GetInt("trigger_minutes")) * time.Minute))
		since := rule.GetDateTime("created")
		inbound := ""
		if rule.GetString("trigger") == TriggerNoReply {
			inbound = "AND m.direction = 'in'"
		}
		var rows []struct {
			Conv   string `db:"conv"`
			Anchor string `db:"anchor"`
		}
		err := e.App.DB().NewQuery(`
			SELECT c.id AS conv, m.id AS anchor
			FROM conversations c
			JOIN messages m ON m.id = (
				SELECT id FROM messages
				WHERE conversation = c.id AND direction IN ('in', 'out') AND sender_type != 'system'
				ORDER BY created DESC LIMIT 1)
			WHERE c.status != 'resolved' AND m.created <= {:cutoff} AND m.created >= {:since} ` + inbound + `
			AND NOT EXISTS (SELECT 1 FROM automation_runs r WHERE r.rule = {:rule} AND r.conversation = c.id AND r.anchor = m.id)
			LIMIT 500`).
			Bind(dbx.Params{"cutoff": cutoff.String(), "since": since.String(), "rule": rule.Id}).All(&rows)
		if err != nil {
			return err
		}
		for _, row := range rows {
			ev := events.Event{Name: rule.GetString("trigger"), ConversationID: row.Conv, Actor: events.ActorSystem,
				Data: map[string]any{"rule_id": rule.Id, "anchor": row.Anchor}}
			if _, err := e.Queue.Enqueue(e.App, events.JobKind, ev, jobs.Options{
				Lane: "events:" + row.Conv, DedupeKey: "time:" + rule.Id + ":" + row.Conv + ":" + row.Anchor,
			}); err != nil {
				return err
			}
		}
	}
	return nil
}
