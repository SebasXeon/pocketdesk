// Adapted from LibreDesk (https://github.com/abhinavxd/libredesk), AGPL-3.0.
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package automation runs admin-defined rules on conversation events: when
// an event matches a rule's trigger and conditions, its actions run. The
// rule shape (groups of field/operator/value rules joined by all/any) and
// the operator set follow LibreDesk's automation rules.
package automation

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Conditions are groups of rules. Rules in a group are joined by the
// group's logic; groups are joined by Logic. No groups always match.
type Conditions struct {
	Logic  string  `json:"logic"` // all (default) or any
	Groups []Group `json:"groups"`
}

// Group is a set of rules joined by Logic.
type Group struct {
	Logic string `json:"logic"` // all (default) or any
	Rules []Rule `json:"rules"`
}

// Rule compares one field with a value.
type Rule struct {
	Field string `json:"field"`
	Op    string `json:"op"`
	Value string `json:"value"`
}

// Action is one thing a matched rule does.
type Action struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

// Fields a rule can test. Values are strings, numbers, booleans or tag
// lists; a field missing from Facts counts as not set.
const (
	FieldMessageText      = "message.text"
	FieldMessageKind      = "message.kind"
	FieldContactName      = "contact.name"
	FieldContactPhone     = "contact.phone"
	FieldContactHasPhone  = "contact.has_phone"
	FieldInbox            = "conversation.inbox"
	FieldStatus           = "conversation.status"
	FieldAssignee         = "conversation.assignee"
	FieldTags             = "conversation.tags"
	FieldAIPaused         = "conversation.ai_paused"
	FieldNeedsHuman       = "conversation.needs_human"
	FieldFirstMessage     = "conversation.is_first_message"
	FieldMinutesSinceLast = "conversation.minutes_since_last_inbound"
)

// Fields lists every field.
var Fields = []string{
	FieldMessageText, FieldMessageKind, FieldContactName, FieldContactPhone, FieldContactHasPhone,
	FieldInbox, FieldStatus, FieldAssignee, FieldTags, FieldAIPaused, FieldNeedsHuman,
	FieldFirstMessage, FieldMinutesSinceLast,
}

// Operators.
const (
	OpEquals      = "equals"
	OpNotEquals   = "not_equals"
	OpContains    = "contains"
	OpNotContains = "not_contains"
	OpStartsWith  = "starts_with"
	OpSet         = "set"
	OpNotSet      = "not_set"
	OpGT          = "gt"
	OpLT          = "lt"
	OpIn          = "in"
)

// Ops lists every operator.
var Ops = []string{OpEquals, OpNotEquals, OpContains, OpNotContains, OpStartsWith, OpSet, OpNotSet, OpGT, OpLT, OpIn}

// Action types.
const (
	ActRunAgent   = "run_ai_agent"
	ActAssign     = "assign"
	ActSetStatus  = "set_status"
	ActAddTags    = "add_tags"
	ActRemoveTags = "remove_tags"
	ActSendReply  = "send_reply"
	ActAddNote    = "add_note"
	ActHandoff    = "handoff"
	ActPauseAI    = "pause_ai"
	ActResumeAI   = "resume_ai"
)

// ActionTypes lists every action type.
var ActionTypes = []string{ActRunAgent, ActAssign, ActSetStatus, ActAddTags, ActRemoveTags, ActSendReply, ActAddNote, ActHandoff, ActPauseAI, ActResumeAI}

// Facts are the field values of one event.
type Facts map[string]any

// Parse decodes and checks a rule's conditions and actions.
func Parse(conditions, actions []byte) (Conditions, []Action, error) {
	var c Conditions
	if len(conditions) > 0 && string(conditions) != "null" {
		if err := json.Unmarshal(conditions, &c); err != nil {
			return c, nil, fmt.Errorf("conditions: %w", err)
		}
	}
	var a []Action
	if len(actions) > 0 && string(actions) != "null" {
		if err := json.Unmarshal(actions, &a); err != nil {
			return c, nil, fmt.Errorf("actions: %w", err)
		}
	}
	return c, a, Validate(c, a)
}

// Validate checks fields, operators and action types.
func Validate(c Conditions, actions []Action) error {
	if !validLogic(c.Logic) {
		return fmt.Errorf("conditions: logic must be all or any")
	}
	for i, g := range c.Groups {
		if !validLogic(g.Logic) {
			return fmt.Errorf("condition group %d: logic must be all or any", i+1)
		}
		for _, r := range g.Rules {
			if !slices.Contains(Fields, r.Field) {
				return fmt.Errorf("unknown condition field %q", r.Field)
			}
			if !slices.Contains(Ops, r.Op) {
				return fmt.Errorf("unknown operator %q", r.Op)
			}
		}
	}
	if len(actions) == 0 {
		return fmt.Errorf("a rule needs at least one action")
	}
	for _, a := range actions {
		if !slices.Contains(ActionTypes, a.Type) {
			return fmt.Errorf("unknown action %q", a.Type)
		}
		switch a.Type {
		case ActSetStatus:
			if !slices.Contains([]string{"open", "pending", "resolved"}, a.Value) {
				return fmt.Errorf("set_status needs open, pending or resolved")
			}
		case ActAddTags, ActRemoveTags:
			if len(SplitList(a.Value)) == 0 {
				return fmt.Errorf("%s needs at least one tag", a.Type)
			}
		case ActSendReply, ActAddNote:
			if strings.TrimSpace(a.Value) == "" {
				return fmt.Errorf("%s needs text", a.Type)
			}
		}
	}
	return nil
}

func validLogic(l string) bool { return l == "" || l == "all" || l == "any" }

// Match reports whether facts satisfy the conditions.
func (c Conditions) Match(f Facts) bool {
	if len(c.Groups) == 0 {
		return true
	}
	return join(c.Logic, len(c.Groups), func(i int) bool {
		g := c.Groups[i]
		return join(g.Logic, len(g.Rules), func(j int) bool { return g.Rules[j].Match(f) })
	})
}

// join combines n results with all (the default) or any. An empty group
// matches.
func join(logic string, n int, ok func(int) bool) bool {
	if n == 0 {
		return true
	}
	for i := 0; i < n; i++ {
		v := ok(i)
		if logic == "any" && v {
			return true
		}
		if logic != "any" && !v {
			return false
		}
	}
	return logic != "any"
}

// Match tests one rule. Text comparisons ignore case.
func (r Rule) Match(f Facts) bool {
	v := f[r.Field]
	want := strings.TrimSpace(r.Value)
	switch val := v.(type) {
	case []string:
		return matchList(r.Op, val, want)
	case bool:
		switch r.Op {
		case OpSet:
			return val
		case OpNotSet:
			return !val
		case OpEquals:
			return val == truthy(want)
		case OpNotEquals:
			return val != truthy(want)
		}
		return false
	case int:
		return matchNumber(r.Op, float64(val), want)
	case float64:
		return matchNumber(r.Op, val, want)
	case string:
		return matchText(r.Op, val, want)
	}
	// Not present.
	switch r.Op {
	case OpNotSet, OpNotEquals, OpNotContains:
		return true
	}
	return false
}

func truthy(s string) bool {
	switch strings.ToLower(s) {
	case "true", "yes", "1", "on":
		return true
	}
	return false
}

func matchText(op, have, want string) bool {
	h, w := strings.ToLower(strings.TrimSpace(have)), strings.ToLower(want)
	switch op {
	case OpEquals:
		return h == w
	case OpNotEquals:
		return h != w
	case OpContains:
		return w != "" && strings.Contains(h, w)
	case OpNotContains:
		return w == "" || !strings.Contains(h, w)
	case OpStartsWith:
		return strings.HasPrefix(h, w)
	case OpSet:
		return h != ""
	case OpNotSet:
		return h == ""
	case OpIn:
		return slices.Contains(lower(SplitList(want)), h)
	case OpGT, OpLT:
		n, err := strconv.ParseFloat(h, 64)
		return err == nil && matchNumber(op, n, want)
	}
	return false
}

func matchNumber(op string, have float64, want string) bool {
	switch op {
	case OpSet:
		return true
	case OpNotSet:
		return false
	case OpIn:
		for _, s := range SplitList(want) {
			if n, err := strconv.ParseFloat(s, 64); err == nil && n == have {
				return true
			}
		}
		return false
	}
	w, err := strconv.ParseFloat(want, 64)
	if err != nil {
		return false
	}
	switch op {
	case OpEquals:
		return have == w
	case OpNotEquals:
		return have != w
	case OpGT:
		return have > w
	case OpLT:
		return have < w
	}
	return false
}

// matchList tests a tag list: contains/equals mean "has the tag", in means
// "has any of the tags".
func matchList(op string, have []string, want string) bool {
	have = lower(have)
	w := strings.ToLower(want)
	switch op {
	case OpContains, OpEquals:
		return slices.Contains(have, w)
	case OpNotContains, OpNotEquals:
		return !slices.Contains(have, w)
	case OpIn:
		for _, t := range lower(SplitList(want)) {
			if slices.Contains(have, t) {
				return true
			}
		}
		return false
	case OpSet:
		return len(have) > 0
	case OpNotSet:
		return len(have) == 0
	}
	return false
}

// SplitList splits a comma-separated value, dropping empty items.
func SplitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func lower(in []string) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = strings.ToLower(s)
	}
	return out
}

// Render replaces {{field}} placeholders in text with string facts, such
// as {{contact.name}}.
func Render(text string, f Facts) string {
	if !strings.Contains(text, "{{") {
		return text
	}
	for _, k := range []string{FieldContactName, FieldContactPhone, FieldMessageText} {
		if v, ok := f[k].(string); ok {
			text = strings.ReplaceAll(text, "{{"+k+"}}", v)
		}
	}
	return text
}
