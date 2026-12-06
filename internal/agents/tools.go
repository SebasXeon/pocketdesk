// SPDX-License-Identifier: AGPL-3.0-or-later

package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/SebasXeon/pocketdesk/internal/events"
	"github.com/SebasXeon/pocketdesk/internal/llm"
	"github.com/SebasXeon/pocketdesk/internal/outbound"
)

// Tool is something the model can call. Tools act on one conversation and
// its contact only: RunCtx gives no way to reach other records.
type Tool interface {
	Def() llm.ToolDef
	// NeedsApproval reports whether a human must approve each call.
	NeedsApproval() bool
	Execute(ctx context.Context, rc *RunCtx, input json.RawMessage) (Result, error)
}

// Result is a tool's answer to the model.
type Result struct {
	Output string
	// End stops the run after this call, with the given run status.
	End    bool
	Status string
}

// errResult is an error the model should see and can recover from.
type errResult struct{ msg string }

func (e errResult) Error() string { return e.msg }

func toolErr(format string, a ...any) error { return errResult{fmt.Sprintf(format, a...)} }

// RunCtx is what a tool may touch.
type RunCtx struct {
	R     *Runner
	App   core.App
	Run   *core.Record
	Agent *core.Record
	Conv  *core.Record
	Depth int
	st    *state
}

func (rc *RunCtx) author() outbound.Author {
	return outbound.Author{Type: "ai", AI: rc.Agent.Id, Depth: rc.Depth + 1}
}

// reloadConv refreshes the conversation, which a human may change mid-run.
func (rc *RunCtx) reloadConv() error {
	c, err := rc.App.FindRecordById("conversations", rc.Conv.Id)
	if err != nil {
		return err
	}
	rc.Conv = c
	return nil
}

type builtin struct {
	name, desc string
	schema     string
	approval   bool
	run        func(ctx context.Context, rc *RunCtx, in json.RawMessage) (Result, error)
}

func (b *builtin) Def() llm.ToolDef {
	return llm.ToolDef{Name: b.name, Description: b.desc, Schema: json.RawMessage(b.schema)}
}
func (b *builtin) NeedsApproval() bool { return b.approval }
func (b *builtin) Execute(ctx context.Context, rc *RunCtx, in json.RawMessage) (Result, error) {
	return b.run(ctx, rc, in)
}

// Builtins lists the built-in tool names, in prompt order.
var Builtins = []string{
	"send_reply", "add_private_note", "handoff_to_human", "resolve_conversation", "set_status",
	"add_tags", "remove_tags", "get_contact", "update_contact", "get_conversation_history",
	"list_previous_conversations",
}

// DefaultBuiltins are enabled when an agent lists none.
var DefaultBuiltins = []string{
	"send_reply", "add_private_note", "handoff_to_human", "resolve_conversation", "add_tags",
	"get_contact", "get_conversation_history", "list_previous_conversations",
}

func builtinTool(name string) *builtin {
	switch name {
	case "send_reply":
		return &builtin{name: name,
			desc:   "Send a WhatsApp message to the customer in this conversation. Write plain text, as you would in a chat. Only works while WhatsApp's 24-hour customer service window is open.",
			schema: `{"type":"object","properties":{"text":{"type":"string","description":"The message to send, at most 4096 characters."}},"required":["text"],"additionalProperties":false}`,
			run:    sendReply}
	case "add_private_note":
		return &builtin{name: name,
			desc:   "Add a private note to the conversation. Only the support team sees it, never the customer.",
			schema: `{"type":"object","properties":{"text":{"type":"string"}},"required":["text"],"additionalProperties":false}`,
			run:    addNote}
	case "handoff_to_human":
		return &builtin{name: name,
			desc:   "Hand the conversation to a human agent and stop. Use it when you cannot help, the customer asks for a person, or the request needs a human decision. The summary is shown to the agent who takes over.",
			schema: `{"type":"object","properties":{"reason":{"type":"string","description":"Why a human is needed, in one sentence."},"summary":{"type":"string","description":"What the customer wants and what was done so far."}},"required":["reason","summary"],"additionalProperties":false}`,
			run:    handoffTool}
	case "resolve_conversation":
		return &builtin{name: name,
			desc:   "Mark the conversation resolved and stop, once the customer's request is fully handled.",
			schema: `{"type":"object","properties":{},"additionalProperties":false}`,
			run:    resolveTool}
	case "set_status":
		return &builtin{name: name,
			desc:   "Set the conversation status: open, or pending when waiting on the customer.",
			schema: `{"type":"object","properties":{"status":{"type":"string","enum":["open","pending"]}},"required":["status"],"additionalProperties":false}`,
			run:    setStatusTool}
	case "add_tags", "remove_tags":
		verb := "Add"
		if name == "remove_tags" {
			verb = "Remove"
		}
		return &builtin{name: name,
			desc:   verb + " tags on the conversation, such as billing or vip.",
			schema: `{"type":"object","properties":{"tags":{"type":"array","items":{"type":"string"}}},"required":["tags"],"additionalProperties":false}`,
			run: func(ctx context.Context, rc *RunCtx, in json.RawMessage) (Result, error) {
				return tagsTool(rc, in, name == "add_tags")
			}}
	case "get_contact":
		return &builtin{name: name,
			desc:   "Get the customer's contact details: name, phone, email and notes.",
			schema: `{"type":"object","properties":{},"additionalProperties":false}`,
			run:    getContact}
	case "update_contact":
		return &builtin{name: name,
			desc:   "Update the customer's name, email or notes. Leave out what does not change.",
			schema: `{"type":"object","properties":{"name":{"type":"string"},"email":{"type":"string"},"notes":{"type":"string"}},"additionalProperties":false}`,
			run:    updateContact}
	case "get_conversation_history":
		return &builtin{name: name,
			desc:   "Read older messages of this conversation, newest first, before the given message time.",
			schema: `{"type":"object","properties":{"before":{"type":"string","description":"An RFC 3339 time; messages before it are returned."},"limit":{"type":"integer","description":"At most 50."}},"required":["before"],"additionalProperties":false}`,
			run:    historyTool}
	case "list_previous_conversations":
		return &builtin{name: name,
			desc:   "List the customer's earlier conversations with their last message.",
			schema: `{"type":"object","properties":{},"additionalProperties":false}`,
			run:    previousTool}
	}
	return nil
}

func decode(in json.RawMessage, v any) error {
	if err := json.Unmarshal(in, v); err != nil {
		return toolErr("invalid arguments: %v", err)
	}
	return nil
}

func sendReply(ctx context.Context, rc *RunCtx, in json.RawMessage) (Result, error) {
	var a struct {
		Text string `json:"text"`
	}
	if err := decode(in, &a); err != nil {
		return Result{}, err
	}
	if err := rc.reloadConv(); err != nil {
		return Result{}, err
	}
	// A human took over while the model was thinking: stop quietly.
	if rc.Conv.GetBool("ai_paused") && rc.Run.GetString("trigger") != TriggerManual {
		return Result{Output: "A human agent took over the conversation; nothing was sent.", End: true, Status: StatusCompleted}, nil
	}
	max := rc.Agent.GetInt("max_replies_per_run")
	if max <= 0 {
		max = 3
	}
	if rc.st.Replies >= max {
		return Result{}, toolErr("reply limit reached (%d per run); wait for the customer or hand off", max)
	}
	if rc.Agent.GetString("mode") == "draft" {
		_, err := rc.R.Sender.Send(rc.Conv, outbound.Reply{Body: "Suggested reply (AI draft):\n\n" + a.Text, Note: true, Author: rc.author()})
		if err != nil {
			return Result{}, toolErr("%v", err)
		}
		rc.st.Replies++
		return Result{Output: "Draft saved for a human to review and send. Do not send anything else."}, nil
	}
	_, err := rc.R.Sender.Send(rc.Conv, outbound.Reply{Body: a.Text, Author: rc.author()})
	switch {
	case errors.Is(err, outbound.ErrWindowClosed):
		return Result{}, toolErr("WhatsApp's 24-hour window is closed: free-form messages cannot be sent. Hand off to a human, who can send a template.")
	case err != nil:
		return Result{}, toolErr("%v", err)
	}
	rc.st.Replies++
	return Result{Output: "Sent."}, nil
}

func addNote(ctx context.Context, rc *RunCtx, in json.RawMessage) (Result, error) {
	var a struct {
		Text string `json:"text"`
	}
	if err := decode(in, &a); err != nil {
		return Result{}, err
	}
	if _, err := rc.R.Sender.Send(rc.Conv, outbound.Reply{Body: a.Text, Note: true, Author: rc.author()}); err != nil {
		return Result{}, toolErr("%v", err)
	}
	return Result{Output: "Note added."}, nil
}

func handoffTool(ctx context.Context, rc *RunCtx, in json.RawMessage) (Result, error) {
	var a struct {
		Reason  string `json:"reason"`
		Summary string `json:"summary"`
	}
	if err := decode(in, &a); err != nil {
		return Result{}, err
	}
	if err := rc.R.handoff(rc, a.Reason, a.Summary); err != nil {
		return Result{}, err
	}
	return Result{Output: "Handed off.", End: true, Status: StatusHandedOff}, nil
}

func resolveTool(ctx context.Context, rc *RunCtx, in json.RawMessage) (Result, error) {
	if err := rc.updateConv(func(c *core.Record) []events.Event {
		old := c.GetString("status")
		c.Set("status", "resolved")
		c.Set("resolved_at", rc.R.Now().UTC())
		c.Set("needs_human", false)
		if old == "resolved" {
			return nil
		}
		return []events.Event{{Name: events.ConversationStatusChanged, Data: map[string]any{"from": old, "to": "resolved"}}}
	}); err != nil {
		return Result{}, err
	}
	return Result{Output: "Resolved.", End: true, Status: StatusCompleted}, nil
}

func setStatusTool(ctx context.Context, rc *RunCtx, in json.RawMessage) (Result, error) {
	var a struct {
		Status string `json:"status"`
	}
	if err := decode(in, &a); err != nil {
		return Result{}, err
	}
	if a.Status != "open" && a.Status != "pending" {
		return Result{}, toolErr("status must be open or pending")
	}
	err := rc.updateConv(func(c *core.Record) []events.Event {
		old := c.GetString("status")
		if old == a.Status {
			return nil
		}
		c.Set("status", a.Status)
		return []events.Event{{Name: events.ConversationStatusChanged, Data: map[string]any{"from": old, "to": a.Status}}}
	})
	if err != nil {
		return Result{}, err
	}
	return Result{Output: "Status set to " + a.Status + "."}, nil
}

func tagsTool(rc *RunCtx, in json.RawMessage, add bool) (Result, error) {
	var a struct {
		Tags []string `json:"tags"`
	}
	if err := decode(in, &a); err != nil {
		return Result{}, err
	}
	var tags []string
	err := rc.updateConv(func(c *core.Record) []events.Event {
		var cur []string
		_ = c.UnmarshalJSONField("tags", &cur)
		for _, t := range a.Tags {
			t = strings.ToLower(strings.TrimSpace(t))
			if t == "" || len(t) > 50 {
				continue
			}
			if add && !slices.Contains(cur, t) {
				cur = append(cur, t)
			}
			if !add {
				cur = slices.DeleteFunc(cur, func(x string) bool { return x == t })
			}
		}
		if cur == nil {
			cur = []string{}
		}
		tags = cur
		c.Set("tags", cur)
		return nil
	})
	if err != nil {
		return Result{}, err
	}
	return Result{Output: "Tags: " + strings.Join(tags, ", ")}, nil
}

func getContact(ctx context.Context, rc *RunCtx, in json.RawMessage) (Result, error) {
	c, err := rc.App.FindRecordById("contacts", rc.Conv.GetString("contact"))
	if err != nil {
		return Result{}, err
	}
	out, _ := json.Marshal(map[string]any{
		"name": c.GetString("name"), "phone": c.GetString("phone"), "email": c.GetString("email"), "notes": c.GetString("notes"),
	})
	return Result{Output: string(out)}, nil
}

func updateContact(ctx context.Context, rc *RunCtx, in json.RawMessage) (Result, error) {
	var a struct {
		Name  *string `json:"name"`
		Email *string `json:"email"`
		Notes *string `json:"notes"`
	}
	if err := decode(in, &a); err != nil {
		return Result{}, err
	}
	c, err := rc.App.FindRecordById("contacts", rc.Conv.GetString("contact"))
	if err != nil {
		return Result{}, err
	}
	if a.Name != nil {
		c.Set("name", strings.TrimSpace(*a.Name))
	}
	if a.Email != nil {
		c.Set("email", strings.TrimSpace(*a.Email))
	}
	if a.Notes != nil {
		c.Set("notes", *a.Notes)
	}
	if err := rc.App.Save(c); err != nil {
		return Result{}, toolErr("%v", err)
	}
	return Result{Output: "Contact updated."}, nil
}

func historyTool(ctx context.Context, rc *RunCtx, in json.RawMessage) (Result, error) {
	var a struct {
		Before string `json:"before"`
		Limit  int    `json:"limit"`
	}
	if err := decode(in, &a); err != nil {
		return Result{}, err
	}
	before, err := time.Parse(time.RFC3339, a.Before)
	if err != nil {
		return Result{}, toolErr("before must be an RFC 3339 time")
	}
	if a.Limit <= 0 || a.Limit > 50 {
		a.Limit = 20
	}
	msgs, err := rc.App.FindRecordsByFilter("messages", "conversation = {:c} && created < {:t} && direction != 'activity'",
		"-created", a.Limit, 0, dbx.Params{"c": rc.Conv.Id, "t": before.UTC().Format("2006-01-02 15:04:05.000Z")})
	if err != nil {
		return Result{}, err
	}
	slices.Reverse(msgs)
	if len(msgs) == 0 {
		return Result{Output: "No older messages."}, nil
	}
	return Result{Output: rc.R.transcript(msgs)}, nil
}

func previousTool(ctx context.Context, rc *RunCtx, in json.RawMessage) (Result, error) {
	convs, err := rc.App.FindRecordsByFilter("conversations", "contact = {:c} && id != {:id}", "-last_message_at", 10, 0,
		dbx.Params{"c": rc.Conv.GetString("contact"), "id": rc.Conv.Id})
	if err != nil {
		return Result{}, err
	}
	if len(convs) == 0 {
		return Result{Output: "No earlier conversations."}, nil
	}
	var b strings.Builder
	for _, c := range convs {
		fmt.Fprintf(&b, "- %s, %s: %s\n", c.GetDateTime("last_message_at").Time().Format("2006-01-02"), c.GetString("status"), c.GetString("last_message_preview"))
	}
	return Result{Output: b.String()}, nil
}

// updateConv changes the conversation and emits the resulting events as the AI.
func (rc *RunCtx) updateConv(change func(*core.Record) []events.Event) error {
	return rc.App.RunInTransaction(func(tx core.App) error {
		c, err := tx.FindRecordById("conversations", rc.Conv.Id)
		if err != nil {
			return err
		}
		evs := change(c)
		if err := tx.Save(c); err != nil {
			return err
		}
		rc.Conv = c
		for _, e := range evs {
			e.ConversationID = c.Id
			e.Actor = events.ActorAI
			e.ActorID = rc.Agent.Id
			e.Depth = rc.Depth + 1
			if err := rc.R.Emit(tx, e); err != nil {
				return err
			}
		}
		return nil
	})
}

// validate checks input against the top level of a JSON schema: required
// keys, known keys when additionalProperties is false, and primitive types.
func validate(schema json.RawMessage, input json.RawMessage) error {
	var s struct {
		Properties           map[string]struct{ Type any } `json:"properties"`
		Required             []string                      `json:"required"`
		AdditionalProperties *bool                         `json:"additionalProperties"`
	}
	if len(schema) == 0 {
		return nil
	}
	if err := json.Unmarshal(schema, &s); err != nil {
		return nil // an unreadable schema was already accepted by the admin
	}
	var in map[string]json.RawMessage
	if err := json.Unmarshal(input, &in); err != nil {
		return fmt.Errorf("arguments must be a JSON object")
	}
	for _, r := range s.Required {
		if _, ok := in[r]; !ok {
			return fmt.Errorf("missing required argument %q", r)
		}
	}
	for k, v := range in {
		p, ok := s.Properties[k]
		if !ok {
			if s.AdditionalProperties != nil && !*s.AdditionalProperties {
				return fmt.Errorf("unknown argument %q", k)
			}
			continue
		}
		t, _ := p.Type.(string)
		if t != "" && !typeMatches(t, v) {
			return fmt.Errorf("argument %q must be of type %s", k, t)
		}
	}
	return nil
}

func typeMatches(t string, v json.RawMessage) bool {
	var x any
	if json.Unmarshal(v, &x) != nil {
		return false
	}
	switch t {
	case "string":
		_, ok := x.(string)
		return ok
	case "number":
		_, ok := x.(float64)
		return ok
	case "integer":
		f, ok := x.(float64)
		return ok && f == float64(int64(f))
	case "boolean":
		_, ok := x.(bool)
		return ok
	case "array":
		_, ok := x.([]any)
		return ok
	case "object":
		_, ok := x.(map[string]any)
		return ok
	}
	return true
}
