// SPDX-License-Identifier: AGPL-3.0-or-later

package migrations_test

import "github.com/pocketbase/pocketbase/core"

func newRecord(c *core.Collection, fields map[string]any) *core.Record {
	r := core.NewRecord(c)
	for k, v := range fields {
		r.Set(k, v)
	}
	return r
}
