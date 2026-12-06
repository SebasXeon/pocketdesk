// Adapted from LibreDesk (https://github.com/abhinavxd/libredesk), AGPL-3.0.
// SPDX-License-Identifier: AGPL-3.0-or-later

package ingest

import (
	"fmt"

	"github.com/SebasXeon/pocketdesk/internal/store"
	"github.com/SebasXeon/pocketdesk/internal/whatsapp"
)

// SystemEvent repoints a contact's phone number or BSUID when the customer
// moves to a new number or user ID, so their replies keep threading to the
// same contact.
//
// Meta regenerates the BSUID on a number change too, so user_changed_number
// can carry both changes. Each old identifier is renamed in place on the
// contact that holds it. A new identifier whose old one is not stored (a
// contact known only by phone or only by BSUID) is linked to the contact the
// event resolves to. If a message from the new identifier arrived first and
// already linked it to the same contact, the retired identifier is deleted
// so replies stop going to it. Every step is a no-op once done, so a
// redelivery finishes what is left.
//
// It runs under the exclusive identity lock: successive changes for one
// customer come from different sender identifiers, so a per-sender lock
// cannot order them, and no message may be ingested mid-change.
func (in *Ingester) SystemEvent(m whatsapp.ParsedMessage) error {
	var changes [][2]string
	switch m.SystemType {
	case "user_changed_number":
		changes = [][2]string{{m.From, m.SystemNewWAID}, {m.SystemPreviousUserID, m.SystemNewUserID}}
	case "user_changed_user_id":
		changes = [][2]string{{m.SystemPreviousUserID, m.SystemNewUserID}}
	default:
		return nil
	}

	in.identity.Lock()
	defer in.identity.Unlock()

	const ch = store.ChannelWhatsApp
	// The contact is whoever holds an old identifier. Only when none is left
	// (a redelivery) do the new ones decide: while an old one exists, a new
	// one may belong to someone else.
	contactID, err := in.contactByIdentities(changes, 0)
	if err != nil {
		return err
	}
	if contactID == "" {
		if contactID, err = in.contactByIdentities(changes, 1); err != nil {
			return err
		}
	}
	if contactID == "" {
		in.Log.Warn("whatsapp identity change for an unknown contact", "type", m.SystemType)
		return nil
	}

	for _, c := range changes {
		oldID, newID := c[0], c[1]
		if newID == "" || oldID == newID {
			continue
		}
		oldOwner, err := store.IdentityOwner(in.App, ch, oldID)
		if err != nil {
			return err
		}
		if oldOwner == "" {
			holder, err := store.LinkIdentity(in.App, contactID, ch, newID)
			if err != nil {
				return err
			}
			if holder != contactID {
				in.Log.Warn("identity change not applied: new identity belongs to another contact", "contact", contactID, "other_contact", holder)
				continue
			}
			if err := in.syncPhone(contactID, oldID, newID); err != nil {
				return err
			}
			continue
		}
		renamed, err := store.RenameIdentity(in.App, ch, oldID, newID)
		if err != nil {
			return fmt.Errorf("repointing whatsapp identity: %w", err)
		}
		if renamed != "" {
			in.Log.Info("whatsapp contact identity changed", "contact", renamed)
			if err := in.syncPhone(renamed, oldID, newID); err != nil {
				return err
			}
			continue
		}
		newOwner, err := store.IdentityOwner(in.App, ch, newID)
		if err != nil {
			return err
		}
		if newOwner != oldOwner {
			in.Log.Warn("identity change not applied: new identity belongs to another contact", "contact", oldOwner, "other_contact", newOwner)
			continue
		}
		// A message from the new identifier arrived before this event and
		// linked it already. Drop the retired one so replies stop going to it.
		if err := store.DeleteIdentity(in.App, oldOwner, ch, oldID); err != nil {
			return err
		}
		if err := in.syncPhone(oldOwner, oldID, newID); err != nil {
			return err
		}
		in.Log.Info("whatsapp contact identity changed", "contact", oldOwner)
	}
	return nil
}

// syncPhone keeps contacts.phone on the current phone number when a phone
// identity changes. BSUIDs are never stored as a phone.
func (in *Ingester) syncPhone(contactID, oldID, newID string) error {
	if whatsapp.IsBSUID(newID) {
		return nil
	}
	c, err := in.App.FindRecordById("contacts", contactID)
	if err != nil {
		return err
	}
	if cur := c.GetString("phone"); cur == newID || (cur != "" && cur != oldID) {
		return nil
	}
	c.Set("phone", newID)
	return in.App.Save(c)
}

// contactByIdentities returns the contact of the first identifier at index
// i of changes that resolves, phone number first, or "".
func (in *Ingester) contactByIdentities(changes [][2]string, i int) (string, error) {
	for _, c := range changes {
		id, err := store.IdentityOwner(in.App, store.ChannelWhatsApp, c[i])
		if err != nil || id != "" {
			return id, err
		}
	}
	return "", nil
}
