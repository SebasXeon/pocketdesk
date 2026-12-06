// Adapted from LibreDesk (https://github.com/abhinavxd/libredesk), AGPL-3.0.
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"log/slog"

	"github.com/pocketbase/pocketbase/core"
)

// UpsertContactByIdentities resolves the contact holding any of identities
// (phone number first) and links the identities it lacks, so a phone number
// that arrives after a BSUID-only message (or the reverse) lands on the same
// contact. With no match it creates a contact named name.
//
// If the identities already belong to different contacts, the first one
// (the phone's contact) wins and the conflict is logged: merging contacts is
// left to an agent. phone, when not empty, is stored as the contact's phone
// if it has none. A BSUID is never stored as a phone.
//
// It runs in a transaction so the lookup, create and links are atomic.
func UpsertContactByIdentities(app core.App, log *slog.Logger, channel string, identities []string, name, phone string) (string, error) {
	var id string
	err := app.RunInTransaction(func(tx core.App) error {
		id = ""
		var missing []string
		for _, ident := range identities {
			owner, err := IdentityOwner(tx, channel, ident)
			if err != nil {
				return err
			}
			switch {
			case owner == "":
				missing = append(missing, ident)
			case id == "":
				id = owner
			case owner != id:
				log.Warn("contact identities belong to different contacts", "contact", id, "other_contact", owner)
			}
		}
		if id == "" {
			col, err := tx.FindCachedCollectionByNameOrId("contacts")
			if err != nil {
				return err
			}
			c := core.NewRecord(col)
			if name == "" {
				name = DefaultContactName
			}
			c.Set("name", name)
			if err := tx.Save(c); err != nil {
				return err
			}
			id = c.Id
		}
		for _, ident := range missing {
			holder, err := LinkIdentity(tx, id, channel, ident)
			if err != nil {
				return err
			}
			if holder != id {
				log.Warn("contact identity already belongs to another contact", "contact", id, "other_contact", holder)
			}
		}

		c, err := tx.FindRecordById("contacts", id)
		if err != nil {
			return err
		}
		changed := false
		if phone != "" && c.GetString("phone") == "" {
			c.Set("phone", phone)
			changed = true
		}
		// A contact created without a profile name picks the real name up later.
		if name != "" && name != DefaultContactName && c.GetString("name") == DefaultContactName {
			c.Set("name", name)
			changed = true
		}
		if changed {
			return tx.Save(c)
		}
		return nil
	})
	return id, err
}
