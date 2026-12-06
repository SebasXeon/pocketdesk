// SPDX-License-Identifier: AGPL-3.0-or-later

// Package secrets reads and writes the encrypted, API-hidden fields of
// inboxes, AI providers and AI tools.
package secrets

import (
	"fmt"
	"slices"

	"github.com/pocketbase/pocketbase/core"

	"github.com/SebasXeon/pocketdesk/internal/crypto"
)

// Fields lists the secret fields of each collection.
var Fields = map[string][]string{
	"inboxes":      {"access_token", "app_secret", "verify_token"},
	"ai_providers": {"api_key"},
	"ai_tools":     {"headers"},
}

// IsSecret reports whether field is a secret of collection.
func IsSecret(collection, field string) bool {
	return slices.Contains(Fields[collection], field)
}

// Get returns the decrypted value of a secret field.
func Get(c *crypto.Cipher, r *core.Record, field string) (string, error) {
	v, err := c.Decrypt(r.GetString(field))
	if err != nil {
		return "", fmt.Errorf("decrypting %s.%s: %w", r.Collection().Name, field, err)
	}
	return v, nil
}

// Set encrypts value into a secret field. An empty value clears it.
func Set(c *crypto.Cipher, r *core.Record, field, value string) error {
	if !IsSecret(r.Collection().Name, field) {
		return fmt.Errorf("%s.%s is not a secret field", r.Collection().Name, field)
	}
	enc, err := c.Encrypt(value)
	if err != nil {
		return err
	}
	r.Set(field, enc)
	return nil
}

// Status reports which secret fields of r are set, without revealing them.
func Status(r *core.Record) map[string]bool {
	out := map[string]bool{}
	for _, f := range Fields[r.Collection().Name] {
		out[f] = r.GetString(f) != ""
	}
	return out
}
