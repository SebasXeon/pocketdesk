// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"slices"
	"testing"

	"github.com/SebasXeon/pocketdesk/internal/config"
	"github.com/SebasXeon/pocketdesk/internal/testutil"
)

func TestApplyServerSettings(t *testing.T) {
	app := testutil.NewApp(t)
	if !app.Settings().RateLimits.Enabled {
		t.Error("rate limits should be on after migrations")
	}

	cfg := config.Config{PublicURL: "https://desk.example.com", TrustedProxyHeaders: []string{"X-Forwarded-For"}}
	if err := applyServerSettings(app, cfg); err != nil {
		t.Fatal(err)
	}
	if err := app.ReloadSettings(); err != nil {
		t.Fatal(err)
	}
	s := app.Settings()
	if s.Meta.AppURL != cfg.PublicURL {
		t.Errorf("app URL = %q", s.Meta.AppURL)
	}
	if !slices.Equal(s.TrustedProxy.Headers, cfg.TrustedProxyHeaders) || s.TrustedProxy.UseLeftmostIP {
		t.Errorf("trusted proxy = %+v", s.TrustedProxy)
	}

	// Unset values leave the stored settings alone.
	if err := applyServerSettings(app, config.Config{}); err != nil {
		t.Fatal(err)
	}
	if got := app.Settings().TrustedProxy.Headers; len(got) != 1 {
		t.Errorf("headers cleared: %v", got)
	}
	// An explicit empty list (PD_TRUSTED_PROXY_HEADERS=none) clears them.
	if err := applyServerSettings(app, config.Config{TrustedProxyHeaders: []string{}}); err != nil {
		t.Fatal(err)
	}
	if got := app.Settings().TrustedProxy.Headers; len(got) != 0 {
		t.Errorf("headers not cleared: %v", got)
	}
}
