// Adapted from LibreDesk (https://github.com/abhinavxd/libredesk), AGPL-3.0.
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package store holds typed helpers over PocketDesk's PocketBase records:
// contacts and their channel identities, conversations and messages. Each
// function takes a core.App, which may be a transaction.
package store

import (
	"database/sql"
	"errors"
	"strings"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

// ChannelWhatsApp is the only channel in v1.
const ChannelWhatsApp = "whatsapp"

// DefaultContactName is the placeholder name for a contact created from a
// message without a profile name. A later message with a name replaces it.
const DefaultContactName = "Contact"

// IdentityOwner returns the id of the contact holding identifier on
// channel, or "" when no contact has it.
func IdentityOwner(app core.App, channel, identifier string) (string, error) {
	if identifier == "" {
		return "", nil
	}
	var row struct {
		Contact string `db:"contact"`
	}
	err := app.DB().NewQuery(`SELECT contact FROM contact_identities WHERE channel = {:ch} AND identifier = {:id} LIMIT 1`).
		Bind(dbx.Params{"ch": channel, "id": identifier}).One(&row)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return row.Contact, err
}

// LinkIdentity gives identifier to contactID unless another contact holds it.
// It returns the holder: contactID on success, the other contact otherwise.
func LinkIdentity(app core.App, contactID, channel, identifier string) (string, error) {
	owner, err := IdentityOwner(app, channel, identifier)
	if err != nil || owner != "" {
		return owner, err
	}
	col, err := app.FindCachedCollectionByNameOrId("contact_identities")
	if err != nil {
		return "", err
	}
	r := core.NewRecord(col)
	r.Set("contact", contactID)
	r.Set("channel", channel)
	r.Set("identifier", identifier)
	if err := app.Save(r); err != nil {
		if isUniqueViolation(err) {
			return IdentityOwner(app, channel, identifier)
		}
		return "", err
	}
	return contactID, nil
}

// RenameIdentity repoints identifier oldID to newID on whichever contact
// holds oldID, unless newID is already taken. It returns the contact renamed,
// or "" when nothing changed (oldID unknown or newID taken).
func RenameIdentity(app core.App, channel, oldID, newID string) (string, error) {
	taken, err := IdentityOwner(app, channel, newID)
	if err != nil || taken != "" {
		return "", err
	}
	r, err := app.FindFirstRecordByFilter("contact_identities", "channel = {:ch} && identifier = {:id}",
		dbx.Params{"ch": channel, "id": oldID})
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	r.Set("identifier", newID)
	if err := app.Save(r); err != nil {
		if isUniqueViolation(err) {
			return "", nil
		}
		return "", err
	}
	return r.GetString("contact"), nil
}

// DeleteIdentity removes identifier from contactID.
func DeleteIdentity(app core.App, contactID, channel, identifier string) error {
	r, err := app.FindFirstRecordByFilter("contact_identities", "contact = {:c} && channel = {:ch} && identifier = {:id}",
		dbx.Params{"c": contactID, "ch": channel, "id": identifier})
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return app.Delete(r)
}

// Identities returns a contact's identifiers on channel, phone numbers first.
func Identities(app core.App, contactID, channel string) ([]string, error) {
	var rows []struct {
		Identifier string `db:"identifier"`
	}
	err := app.DB().NewQuery(`SELECT identifier FROM contact_identities
		WHERE contact = {:c} AND channel = {:ch}
		ORDER BY (identifier GLOB '[A-Z][A-Z].*'), created`).
		Bind(dbx.Params{"c": contactID, "ch": channel}).All(&rows)
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Identifier
	}
	return out, err
}

// OutboundIdentity returns the identifier to send to: the phone number when
// the contact has one, else the BSUID. "" when the contact has neither.
func OutboundIdentity(app core.App, contactID, channel string) (string, error) {
	ids, err := Identities(app, contactID, channel)
	if err != nil || len(ids) == 0 {
		return "", err
	}
	return ids[0], nil
}

func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	return strings.Contains(s, "UNIQUE constraint failed") || strings.Contains(s, "validation_not_unique") ||
		strings.Contains(s, "Value must be unique")
}
