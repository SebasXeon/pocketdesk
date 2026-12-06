// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/pocketbase/pocketbase"
	"github.com/pocketbase/pocketbase/core"
	"github.com/spf13/cobra"
)

// userCommand adds "pocketdesk user add", which creates an inbox account.
func userCommand(pb *pocketbase.PocketBase) *cobra.Command {
	cmd := &cobra.Command{Use: "user", Short: "Manage PocketDesk inbox users"}
	var email, name, role, password string
	add := &cobra.Command{
		Use:   "add",
		Short: "Create an inbox user (admin or agent)",
		RunE: func(c *cobra.Command, args []string) error {
			if password == "" {
				password = os.Getenv("PD_USER_PASSWORD")
			}
			if password == "" {
				fmt.Fprint(c.OutOrStdout(), "Password: ")
				line, err := bufio.NewReader(c.InOrStdin()).ReadString('\n')
				if err != nil && line == "" {
					return err
				}
				password = strings.TrimSpace(line)
			}
			// Only "serve" applies migrations on its own; a fresh data dir
			// would otherwise lack the role field.
			if err := pb.RunAllMigrations(); err != nil {
				return fmt.Errorf("applying migrations: %w", err)
			}
			r, err := CreateUser(pb, email, name, role, password)
			if err != nil {
				return err
			}
			fmt.Fprintf(c.OutOrStdout(), "Created %s user %s (%s)\n", role, email, r.Id)
			return nil
		},
	}
	add.Flags().StringVar(&email, "email", "", "email address (required)")
	add.Flags().StringVar(&name, "name", "", "display name")
	add.Flags().StringVar(&role, "role", "agent", "admin or agent")
	add.Flags().StringVar(&password, "password", "", "password (default: PD_USER_PASSWORD or a prompt)")
	_ = add.MarkFlagRequired("email")
	cmd.AddCommand(add)
	return cmd
}

// CreateUser creates a verified inbox user.
func CreateUser(app core.App, email, name, role, password string) (*core.Record, error) {
	if role != "admin" && role != "agent" {
		return nil, errors.New("role must be admin or agent")
	}
	if len(password) < 8 {
		return nil, errors.New("password must be at least 8 characters")
	}
	col, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		return nil, err
	}
	if col.Fields.GetByName("role") == nil {
		return nil, errors.New("the users collection has no role field: apply the migrations first")
	}
	r := core.NewRecord(col)
	r.SetEmail(email)
	r.SetPassword(password)
	r.SetVerified(true)
	r.Set("name", name)
	r.Set("role", role)
	return r, app.Save(r)
}
