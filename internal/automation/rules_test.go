// SPDX-License-Identifier: AGPL-3.0-or-later

package automation

import "testing"

func TestRuleMatch(t *testing.T) {
	f := Facts{
		FieldMessageText:      "Where is my ORDER?",
		FieldContactPhone:     "",
		FieldStatus:           "open",
		FieldTags:             []string{"vip", "billing"},
		FieldAIPaused:         false,
		FieldMinutesSinceLast: 42,
	}
	cases := []struct {
		r    Rule
		want bool
	}{
		{Rule{FieldMessageText, OpContains, "order"}, true},
		{Rule{FieldMessageText, OpNotContains, "refund"}, true},
		{Rule{FieldMessageText, OpStartsWith, "where"}, true},
		{Rule{FieldMessageText, OpEquals, "where is my order?"}, true},
		{Rule{FieldStatus, OpIn, "pending, open"}, true},
		{Rule{FieldStatus, OpNotEquals, "open"}, false},
		{Rule{FieldContactPhone, OpSet, ""}, false},
		{Rule{FieldContactPhone, OpNotSet, ""}, true},
		{Rule{FieldTags, OpContains, "VIP"}, true},
		{Rule{FieldTags, OpNotContains, "vip"}, false},
		{Rule{FieldTags, OpIn, "x, billing"}, true},
		{Rule{FieldAIPaused, OpEquals, "false"}, true},
		{Rule{FieldAIPaused, OpSet, ""}, false},
		{Rule{FieldMinutesSinceLast, OpGT, "30"}, true},
		{Rule{FieldMinutesSinceLast, OpLT, "30"}, false},
		{Rule{FieldMinutesSinceLast, OpGT, "abc"}, false},
		// Missing fields count as not set.
		{Rule{FieldAssignee, OpNotSet, ""}, true},
		{Rule{FieldAssignee, OpEquals, "u1"}, false},
		{Rule{FieldMessageKind, OpNotEquals, "image"}, true},
	}
	for _, c := range cases {
		if got := c.r.Match(f); got != c.want {
			t.Errorf("%+v: got %v, want %v", c.r, got, c.want)
		}
	}
}

func TestConditionsLogic(t *testing.T) {
	f := Facts{FieldStatus: "open", FieldAIPaused: true}
	yes := Rule{FieldStatus, OpEquals, "open"}
	no := Rule{FieldAIPaused, OpEquals, "false"}
	cases := []struct {
		c    Conditions
		want bool
	}{
		{Conditions{}, true},
		{Conditions{Groups: []Group{{Rules: []Rule{yes, no}}}}, false},
		{Conditions{Groups: []Group{{Logic: "any", Rules: []Rule{yes, no}}}}, true},
		{Conditions{Groups: []Group{{Rules: []Rule{yes}}, {Rules: []Rule{no}}}}, false},
		{Conditions{Logic: "any", Groups: []Group{{Rules: []Rule{no}}, {Rules: []Rule{yes}}}}, true},
		{Conditions{Groups: []Group{{}}}, true},
	}
	for i, c := range cases {
		if got := c.c.Match(f); got != c.want {
			t.Errorf("case %d: got %v, want %v", i, got, c.want)
		}
	}
}

func TestParseValidates(t *testing.T) {
	ok := `[{"type":"add_tags","value":"a, b"}]`
	for name, c := range map[string][2]string{
		"bad field":    {`{"groups":[{"rules":[{"field":"x","op":"equals"}]}]}`, ok},
		"bad op":       {`{"groups":[{"rules":[{"field":"message.text","op":"like"}]}]}`, ok},
		"bad logic":    {`{"logic":"some"}`, ok},
		"no actions":   {`{}`, `[]`},
		"bad action":   {`{}`, `[{"type":"explode"}]`},
		"bad status":   {`{}`, `[{"type":"set_status","value":"closed"}]`},
		"empty reply":  {`{}`, `[{"type":"send_reply","value":"  "}]`},
		"empty tags":   {`{}`, `[{"type":"add_tags","value":" , "}]`},
		"invalid json": {`{`, ok},
	} {
		if _, _, err := Parse([]byte(c[0]), []byte(c[1])); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	if _, a, err := Parse([]byte(`{"groups":[{"rules":[{"field":"message.text","op":"contains","value":"hi"}]}]}`), []byte(ok)); err != nil || len(a) != 1 {
		t.Fatal(a, err)
	}
}

func TestRender(t *testing.T) {
	got := Render("Hi {{contact.name}}, {{unknown}}", Facts{FieldContactName: "Jane"})
	if got != "Hi Jane, {{unknown}}" {
		t.Fatal(got)
	}
}
