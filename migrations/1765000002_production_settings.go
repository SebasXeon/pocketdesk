// SPDX-License-Identifier: AGPL-3.0-or-later

package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(upProductionSettings, downProductionSettings)
}

// upProductionSettings names the app and turns on PocketBase's built-in rate
// limits (sign-in attempts, record creation, batch and general API calls).
// The WhatsApp webhook is outside /api/ and checked by signature instead.
func upProductionSettings(app core.App) error {
	s := app.Settings()
	s.Meta.AppName = "PocketDesk"
	s.RateLimits.Enabled = true
	return app.Save(s)
}

func downProductionSettings(app core.App) error {
	s := app.Settings()
	s.RateLimits.Enabled = false
	return app.Save(s)
}
