// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"slices"

	"github.com/pocketbase/pocketbase/core"

	"github.com/SebasXeon/pocketdesk/internal/config"
)

// applyServerSettings copies the deployment settings from the environment
// into PocketBase's stored settings, so a redeploy with new values takes
// effect without the dashboard. Only set values are applied.
func applyServerSettings(app core.App, cfg config.Config) error {
	s := app.Settings()
	changed := false
	if cfg.PublicURL != "" && s.Meta.AppURL != cfg.PublicURL {
		s.Meta.AppURL = cfg.PublicURL
		changed = true
	}
	if cfg.TrustedProxyHeaders != nil && !slices.Equal(s.TrustedProxy.Headers, cfg.TrustedProxyHeaders) {
		s.TrustedProxy.Headers = cfg.TrustedProxyHeaders
		// The right-most address is the one the proxy itself saw; anything to
		// its left was sent by the client and can be forged.
		s.TrustedProxy.UseLeftmostIP = false
		changed = true
	}
	if !changed {
		return nil
	}
	return app.Save(s)
}
