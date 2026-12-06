// SPDX-License-Identifier: AGPL-3.0-or-later

// Package inboxes loads WhatsApp inboxes and their decrypted credentials.
package inboxes

import (
	"errors"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/SebasXeon/pocketdesk/internal/crypto"
	"github.com/SebasXeon/pocketdesk/internal/secrets"
	"github.com/SebasXeon/pocketdesk/internal/whatsapp"
)

// ErrNoInbox means no enabled inbox matches an event. Retrying cannot fix
// it, so such events are dropped.
var ErrNoInbox = errors.New("no enabled whatsapp inbox for event")

// Account returns the inbox's decrypted Cloud API account.
func Account(c *crypto.Cipher, inbox *core.Record) (whatsapp.Account, error) {
	token, err := secrets.Get(c, inbox, "access_token")
	if err != nil {
		return whatsapp.Account{}, err
	}
	secret, err := secrets.Get(c, inbox, "app_secret")
	if err != nil {
		return whatsapp.Account{}, err
	}
	return whatsapp.Account{
		PhoneNumberID: inbox.GetString("phone_number_id"),
		WABAID:        inbox.GetString("waba_id"),
		AccessToken:   token,
		AppSecret:     secret,
		APIVersion:    inbox.GetString("api_version"),
	}, nil
}

// Resolve picks the inbox an event belongs to. Meta posts every event of an
// app to one callback URL, so the URL's inbox is used only when its phone
// number id matches the event's (or the event has none); otherwise the
// enabled inbox with that phone number id is used.
func Resolve(app core.App, urlInboxID, phoneNumberID string) (*core.Record, error) {
	if urlInboxID != "" {
		if r, err := app.FindRecordById("inboxes", urlInboxID); err == nil && r.GetBool("enabled") &&
			(phoneNumberID == "" || r.GetString("phone_number_id") == phoneNumberID) {
			return r, nil
		}
	}
	if phoneNumberID == "" {
		return nil, ErrNoInbox
	}
	recs, err := app.FindRecordsByFilter("inboxes", "enabled = true && phone_number_id = {:p}", "created", 1, 0,
		dbx.Params{"p": phoneNumberID})
	if err != nil {
		return nil, err
	}
	if len(recs) == 0 {
		return nil, ErrNoInbox
	}
	return recs[0], nil
}
