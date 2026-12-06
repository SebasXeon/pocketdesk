// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"testing"

	"github.com/SebasXeon/pocketdesk/internal/testutil"
)

func TestCreateUser(t *testing.T) {
	a := testutil.NewApp(t)
	r, err := CreateUser(a, "ada@example.test", "Ada", "admin", "password123")
	if err != nil {
		t.Fatal(err)
	}
	got, err := a.FindRecordById("users", r.Id)
	if err != nil {
		t.Fatal(err)
	}
	if got.GetString("role") != "admin" || !got.Verified() || !got.ValidatePassword("password123") {
		t.Fatalf("stored user = role %q verified %v", got.GetString("role"), got.Verified())
	}
	if _, err := CreateUser(a, "x@example.test", "", "owner", "password123"); err == nil {
		t.Fatal("an unknown role must be refused")
	}
	if _, err := CreateUser(a, "y@example.test", "", "agent", "short"); err == nil {
		t.Fatal("a short password must be refused")
	}
}
