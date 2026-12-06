// SPDX-License-Identifier: AGPL-3.0-or-later

// Command pocketdesk runs the PocketDesk help desk: a PocketBase app with
// WhatsApp messaging, an agent inbox and AI automations.
package main

import (
	"log"

	"github.com/pocketbase/pocketbase"
	"github.com/pocketbase/pocketbase/plugins/migratecmd"

	"github.com/SebasXeon/pocketdesk/internal/app"
	_ "github.com/SebasXeon/pocketdesk/migrations"
)

func main() {
	pb := pocketbase.New()

	// Collections are defined by the Go migrations in ./migrations; the
	// dashboard must not write automigrations of its own.
	migratecmd.MustRegister(pb, pb.RootCmd, migratecmd.Config{
		TemplateLang: migratecmd.TemplateLangGo,
		Automigrate:  false,
		Dir:          "migrations",
	})

	if err := app.Register(pb); err != nil {
		log.Fatal(err)
	}
	if err := pb.Start(); err != nil {
		log.Fatal(err)
	}
}
