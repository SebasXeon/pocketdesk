// SPDX-License-Identifier: AGPL-3.0-or-later

// Package app wires PocketDesk into a PocketBase instance: routes, hooks,
// workers and CLI commands.
package app

import (
	"net/http"

	"github.com/pocketbase/pocketbase"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/hook"

	"github.com/SebasXeon/pocketdesk/web"
)

// Register adds PocketDesk's commands, routes and hooks to pb.
func Register(pb *pocketbase.PocketBase) error {
	pb.OnServe().Bind(&hook.Handler[*core.ServeEvent]{
		Func: func(e *core.ServeEvent) error {
			if ui, ok := web.FS(); ok && !e.Router.HasRoute(http.MethodGet, "/{path...}") {
				e.Router.GET("/{path...}", apis.Static(ui, true))
			}
			return e.Next()
		},
		Priority: 999, // last, so API and webhook routes win
	})
	return nil
}
