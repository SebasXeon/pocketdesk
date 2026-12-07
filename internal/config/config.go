// SPDX-License-Identifier: AGPL-3.0-or-later

// Package config reads PocketDesk's settings from the environment.
package config

import (
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"strconv"
	"strings"
)

// Config holds the settings PocketBase does not manage itself.
type Config struct {
	// EncryptionKey (PD_ENCRYPTION_KEY) encrypts stored secrets. It is 32
	// bytes, given raw, as 64 hex characters or as base64.
	EncryptionKey string
	// PublicURL (PD_PUBLIC_URL) is the externally reachable base URL, used
	// for the WhatsApp callback URL shown to admins.
	PublicURL string
	// Workers (PD_WORKERS) is the number of job workers. Default 4.
	Workers int
	// WhatsAppBaseURL (PD_WHATSAPP_BASE_URL) overrides https://graph.facebook.com,
	// for tests and the local simulator.
	WhatsAppBaseURL string
	// SourceURL (PD_SOURCE_URL) is where users of this instance can get its
	// source code, as the AGPL requires.
	SourceURL string
	// AIToolsAllowPrivate (PD_AI_TOOLS_ALLOW_PRIVATE=1) lets admin-defined
	// HTTP tools call private and local addresses. For development only.
	AIToolsAllowPrivate bool
	// TrustedProxyHeaders (PD_TRUSTED_PROXY_HEADERS) lists the headers a
	// reverse proxy sets with the client IP, such as X-Forwarded-For, for
	// rate limits and logs. Nil leaves PocketBase's stored setting alone;
	// "none" clears it. Set it only behind a proxy that overwrites them.
	TrustedProxyHeaders []string
}

// ErrNoKey is returned when PD_ENCRYPTION_KEY is missing or not 32 bytes.
var ErrNoKey = errors.New("PD_ENCRYPTION_KEY must be set to a 32-byte key (raw, 64 hex chars or base64); generate one with: openssl rand -hex 32")

// FromEnv reads the configuration from environment variables.
func FromEnv() Config {
	c := Config{
		EncryptionKey:   decodeKey(os.Getenv("PD_ENCRYPTION_KEY")),
		PublicURL:       strings.TrimRight(os.Getenv("PD_PUBLIC_URL"), "/"),
		Workers:         4,
		WhatsAppBaseURL: os.Getenv("PD_WHATSAPP_BASE_URL"),
		SourceURL:       os.Getenv("PD_SOURCE_URL"),

		AIToolsAllowPrivate: os.Getenv("PD_AI_TOOLS_ALLOW_PRIVATE") == "1",
	}
	if v, ok := os.LookupEnv("PD_TRUSTED_PROXY_HEADERS"); ok {
		c.TrustedProxyHeaders = []string{}
		for _, h := range strings.Split(v, ",") {
			if h = strings.TrimSpace(h); h != "" && !strings.EqualFold(h, "none") {
				c.TrustedProxyHeaders = append(c.TrustedProxyHeaders, h)
			}
		}
	}
	if n, err := strconv.Atoi(os.Getenv("PD_WORKERS")); err == nil && n > 0 {
		c.Workers = n
	}
	if c.SourceURL == "" {
		c.SourceURL = "https://github.com/SebasXeon/pocketdesk"
	}
	return c
}

// Validate checks the settings needed to serve.
func (c Config) Validate() error {
	if len(c.EncryptionKey) != 32 {
		return ErrNoKey
	}
	return nil
}

func decodeKey(s string) string {
	s = strings.TrimSpace(s)
	if len(s) == 64 {
		if b, err := hex.DecodeString(s); err == nil {
			return string(b)
		}
	}
	if len(s) != 32 {
		if b, err := base64.StdEncoding.DecodeString(s); err == nil && len(b) == 32 {
			return string(b)
		}
	}
	return s
}
