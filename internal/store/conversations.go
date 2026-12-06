// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"database/sql"
	"errors"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

// Conversation statuses.
const (
	StatusOpen     = "open"
	StatusPending  = "pending"
	StatusResolved = "resolved"
)

// WindowDuration is WhatsApp's customer service window: free-form messages
// may be sent only this long after the customer's last message.
const WindowDuration = 24 * time.Hour

// OpenConversation returns the contact's latest unresolved conversation in
// the inbox, or nil.
func OpenConversation(app core.App, contactID, inboxID string) (*core.Record, error) {
	recs, err := app.FindRecordsByFilter("conversations",
		"contact = {:c} && inbox = {:i} && status != 'resolved'", "-created", 1, 0,
		dbx.Params{"c": contactID, "i": inboxID})
	if err != nil || len(recs) == 0 {
		return nil, err
	}
	return recs[0], nil
}

// CreateConversation starts an open conversation.
func CreateConversation(app core.App, contactID, inboxID string) (*core.Record, error) {
	col, err := app.FindCachedCollectionByNameOrId("conversations")
	if err != nil {
		return nil, err
	}
	r := core.NewRecord(col)
	r.Set("contact", contactID)
	r.Set("inbox", inboxID)
	r.Set("status", StatusOpen)
	r.Set("tags", []string{})
	return r, app.Save(r)
}

// LastInboundAt returns when the contact last wrote to the inbox, across
// conversations; zero when never. It bounds the 24-hour window.
func LastInboundAt(app core.App, contactID, inboxID string) (time.Time, error) {
	var row struct {
		At string `db:"at"`
	}
	err := app.DB().NewQuery(`SELECT COALESCE(MAX(last_inbound_at), '') AS at FROM conversations
		WHERE contact = {:c} AND inbox = {:i} AND last_inbound_at != ''`).
		Bind(dbx.Params{"c": contactID, "i": inboxID}).One(&row)
	if err != nil || row.At == "" {
		return time.Time{}, err
	}
	dt, err := types.ParseDateTime(row.At)
	return dt.Time(), err
}

// WindowOpen reports whether free-form messages may be sent to the contact.
func WindowOpen(app core.App, contactID, inboxID string, now time.Time) (bool, error) {
	at, err := LastInboundAt(app, contactID, inboxID)
	if err != nil || at.IsZero() {
		return false, err
	}
	return now.Sub(at) < WindowDuration, nil
}

// MessageByWAID returns the message with a WhatsApp message id in the inbox, or nil.
func MessageByWAID(app core.App, inboxID, wamid string) (*core.Record, error) {
	r, err := app.FindFirstRecordByFilter("messages", "inbox = {:i} && wa_message_id = {:w}",
		dbx.Params{"i": inboxID, "w": wamid})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return r, err
}

// NewMessage builds an unsaved message in conv.
func NewMessage(app core.App, conv *core.Record) (*core.Record, error) {
	col, err := app.FindCachedCollectionByNameOrId("messages")
	if err != nil {
		return nil, err
	}
	r := core.NewRecord(col)
	r.Set("conversation", conv.Id)
	r.Set("inbox", conv.GetString("inbox"))
	return r, nil
}

// Preview is the short text shown in the conversation list for a message.
func Preview(body, kind string) string {
	if body != "" {
		r := []rune(body)
		if len(r) > 280 {
			return string(r[:280]) + "…"
		}
		return body
	}
	if kind == "" || kind == "text" {
		return ""
	}
	return "[" + kind + "]"
}

// TouchForMessage updates conv after msg was stored: preview, timestamps,
// unread count, and for inbound messages the 24-hour window clock (only
// moved forward) and reopening.
func TouchForMessage(app core.App, conv, msg *core.Record, at time.Time) error {
	dir := msg.GetString("direction")
	if dir == "in" || dir == "out" {
		conv.Set("last_message_at", at)
		conv.Set("last_message_preview", Preview(msg.GetString("body"), msg.GetString("kind")))
	}
	if dir == "in" {
		if at.After(conv.GetDateTime("last_inbound_at").Time()) {
			conv.Set("last_inbound_at", at)
		}
		conv.Set("unread_count", conv.GetInt("unread_count")+1)
		if conv.GetString("status") == StatusPending {
			conv.Set("status", StatusOpen)
		}
	}
	return app.Save(conv)
}

// AdvanceWindow moves the conversation's last_inbound_at forward to at.
func AdvanceWindow(app core.App, convID string, at time.Time) error {
	conv, err := app.FindRecordById("conversations", convID)
	if err != nil {
		return err
	}
	if !at.After(conv.GetDateTime("last_inbound_at").Time()) {
		return nil
	}
	conv.Set("last_inbound_at", at)
	return app.Save(conv)
}
