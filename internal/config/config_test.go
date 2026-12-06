// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import "testing"

func TestKeyFormats(t *testing.T) {
	raw := "0123456789abcdef0123456789abcdef"
	hexKey := "3031323334353637383961626364656630313233343536373839616263646566"
	b64 := "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="
	for _, in := range []string{raw, hexKey, b64} {
		t.Setenv("PD_ENCRYPTION_KEY", in)
		c := FromEnv()
		if c.EncryptionKey != raw || c.Validate() != nil {
			t.Errorf("%q decoded to %q", in, c.EncryptionKey)
		}
	}
	t.Setenv("PD_ENCRYPTION_KEY", "short")
	if FromEnv().Validate() == nil {
		t.Error("short key must fail")
	}
}
