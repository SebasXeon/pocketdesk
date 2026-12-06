// SPDX-License-Identifier: AGPL-3.0-or-later

// Package testutil builds PocketBase test apps with the PocketDesk schema.
package testutil

import (
	"testing"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"

	_ "github.com/SebasXeon/pocketdesk/migrations"
)

// EncryptionKey is a fixed 32-byte key for tests only.
const EncryptionKey = "test-key-0123456789abcdef-012345"

// NewApp returns a fresh app in a temporary data dir with all migrations
// applied. It is cleaned up when the test ends.
func NewApp(t testing.TB) *tests.TestApp {
	t.Helper()
	app, err := tests.NewTestApp(t.TempDir())
	if err != nil {
		t.Fatalf("test app: %v", err)
	}
	t.Cleanup(app.Cleanup)
	return app
}

// MustSave saves a new record of collection with the given fields.
func MustSave(t testing.TB, app core.App, collection string, fields map[string]any) *core.Record {
	t.Helper()
	c, err := app.FindCollectionByNameOrId(collection)
	if err != nil {
		t.Fatal(err)
	}
	r := core.NewRecord(c)
	for k, v := range fields {
		r.Set(k, v)
	}
	if err := app.Save(r); err != nil {
		t.Fatalf("save %s: %v", collection, err)
	}
	return r
}
