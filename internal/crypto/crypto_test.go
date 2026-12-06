// SPDX-License-Identifier: AGPL-3.0-or-later

package crypto

import (
	"errors"
	"strings"
	"testing"
)

const testKey = "0123456789abcdef0123456789abcdef"

func TestRoundTrip(t *testing.T) {
	c, err := New(testKey)
	if err != nil {
		t.Fatal(err)
	}
	enc, err := c.Encrypt("secret-token")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(enc, EncryptedPrefix) || strings.Contains(enc, "secret-token") {
		t.Fatalf("unexpected ciphertext %q", enc)
	}
	again, _ := c.Encrypt(enc)
	if again != enc {
		t.Fatal("encrypting an encrypted value must be a no-op")
	}
	dec, err := c.Decrypt(enc)
	if err != nil || dec != "secret-token" {
		t.Fatalf("got %q, %v", dec, err)
	}
}

func TestEmptyAndPlainPassThrough(t *testing.T) {
	c, _ := New(testKey)
	if v, _ := c.Encrypt(""); v != "" {
		t.Fatal("empty must stay empty")
	}
	if v, _ := c.Decrypt("plain"); v != "plain" {
		t.Fatal("plain value must pass through")
	}
}

func TestErrors(t *testing.T) {
	if _, err := New("short"); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("want ErrInvalidKey, got %v", err)
	}
	c, _ := New(testKey)
	if _, err := c.Decrypt("enc:!!!"); !errors.Is(err, ErrInvalidCiphertext) {
		t.Fatalf("want ErrInvalidCiphertext, got %v", err)
	}
	other, _ := New("fedcba9876543210fedcba9876543210")
	enc, _ := other.Encrypt("x")
	if _, err := c.Decrypt(enc); !errors.Is(err, ErrDecryptionFailed) {
		t.Fatalf("want ErrDecryptionFailed, got %v", err)
	}
}
