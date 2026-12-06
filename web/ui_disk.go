//go:build !embedui

// Package web exposes the built SvelteKit app. Without the embedui build tag
// it serves web/build from disk, so Go builds and tests work without a
// frontend build.
package web

import (
	"io/fs"
	"os"
	"path/filepath"
)

// FS returns web/build from disk when it exists, looked up from the working
// directory or the PD_WEB_DIR environment variable.
func FS() (fs.FS, bool) {
	dir := os.Getenv("PD_WEB_DIR")
	if dir == "" {
		dir = filepath.Join("web", "build")
	}
	if st, err := os.Stat(filepath.Join(dir, "index.html")); err != nil || st.IsDir() {
		return nil, false
	}
	return os.DirFS(dir), true
}
