//go:build embedui

// Package web exposes the built SvelteKit app. Build the frontend first
// (pnpm -C web build), then compile with -tags embedui to embed it.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:build
var build embed.FS

// FS returns the built single-page app.
func FS() (fs.FS, bool) {
	sub, err := fs.Sub(build, "build")
	if err != nil {
		return nil, false
	}
	return sub, true
}
