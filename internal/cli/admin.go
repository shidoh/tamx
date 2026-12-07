package cli

import (
	"context"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/model"
)

// apiAction is the body of a simple command: one or a few API calls, returning the line to print.
type apiAction func(ctx context.Context, c *client.Client, args []string) (string, error)

// simpleCmd builds a command that opens the --account client, runs do and prints its line.
func simpleCmd(deps Deps, use, short string, nargs int, do apiAction) *cobra.Command {
	return &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.ExactArgs(nargs),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := deps.openAccount(cmd)
			if err != nil {
				return err
			}
			ctx, cancel := call(cmd)
			defer cancel()
			out, err := do(ctx, c, args)
			if err != nil {
				return err
			}
			return line(cmd, out)
		},
	}
}

func newAdminCmd(deps Deps) *cobra.Command {
	cmd := &cobra.Command{Use: "admin", Short: "Administer users and groups (administrator token required)"}
	cmd.AddCommand(newAdminUserCmd(deps), newAdminGroupCmd(deps), newAdminAuditCmd(deps), newAdminBlobsCmd())
	return cmd
}

func newAdminGroupCmd(deps Deps) *cobra.Command {
	group := &cobra.Command{Use: "group", Short: "Manage groups"}
	member := &cobra.Command{Use: "member", Short: "Manage group members"}
	member.AddCommand(
		simpleCmd(deps, "add GROUP USER", "Add a user to a group", 2, func(ctx context.Context, c *client.Client, a []string) (string, error) {
			return fmt.Sprintf("Added %s to %s.", a[1], a[0]), c.AdminAddMember(ctx, a[0], a[1])
		}),
		simpleCmd(deps, "remove GROUP USER", "Remove a user from a group", 2, func(ctx context.Context, c *client.Client, a []string) (string, error) {
			return fmt.Sprintf("Removed %s from %s.", a[1], a[0]), c.AdminRemoveMember(ctx, a[0], a[1])
		}),
	)
	manager := &cobra.Command{Use: "manager", Short: "Manage who may change a group's members"}
	manager.AddCommand(
		simpleCmd(deps, "add GROUP USER", "Make a user a manager of a group", 2, func(ctx context.Context, c *client.Client, a []string) (string, error) {
			return fmt.Sprintf("%s now manages %s.", a[1], a[0]), c.AdminAddManager(ctx, a[0], a[1])
		}),
		simpleCmd(deps, "remove GROUP USER", "Take the manager role from a user", 2, func(ctx context.Context, c *client.Client, a []string) (string, error) {
			return fmt.Sprintf("%s no longer manages %s.", a[1], a[0]), c.AdminRemoveManager(ctx, a[0], a[1])
		}),
	)
	group.AddCommand(
		simpleCmd(deps, "add NAME", "Create a group (closed)", 1, func(ctx context.Context, c *client.Client, a []string) (string, error) {
			return fmt.Sprintf("Group %s created.", a[0]), c.AdminCreateGroup(ctx, a[0])
		}),
		simpleCmd(deps, "delete NAME", "Delete a group; sent letters keep their addresses", 1, func(ctx context.Context, c *client.Client, a []string) (string, error) {
			return fmt.Sprintf("Group %s deleted.", a[0]), c.AdminDeleteGroup(ctx, a[0])
		}),
		simpleCmd(deps, "open NAME", "Let anyone join and leave the group", 1, func(ctx context.Context, c *client.Client, a []string) (string, error) {
			return fmt.Sprintf("Group %s is open.", a[0]), c.AdminSetGroupOpen(ctx, a[0], true)
		}),
		simpleCmd(deps, "close NAME", "Only managers and administrators add members", 1, func(ctx context.Context, c *client.Client, a []string) (string, error) {
			return fmt.Sprintf("Group %s is closed.", a[0]), c.AdminSetGroupOpen(ctx, a[0], false)
		}),
		simpleCmd(deps, "post NAME anyone|members|announce", "Set who may write to the group: anyone, its members, or only its managers", 2, func(ctx context.Context, c *client.Client, a []string) (string, error) {
			return fmt.Sprintf("Group %s: %s to it.", a[0], postPhrase(a[1])), c.AdminSetGroupPost(ctx, a[0], a[1])
		}),
		simpleCmd(deps, "hide-members NAME", "Show the group's members only to them, its managers and administrators", 1, func(ctx context.Context, c *client.Client, a []string) (string, error) {
			return fmt.Sprintf("Members of %s are hidden from people outside it.", a[0]), c.AdminSetGroupMembersHidden(ctx, a[0], true)
		}),
		simpleCmd(deps, "show-members NAME", "Show the group's members to everyone", 1, func(ctx context.Context, c *client.Client, a []string) (string, error) {
			return fmt.Sprintf("Members of %s are visible to everyone.", a[0]), c.AdminSetGroupMembersHidden(ctx, a[0], false)
		}),
		manager, member,
	)
	return group
}

func newAdminAuditCmd(deps Deps) *cobra.Command {
	var limit int
	cmd := simpleCmd(deps, "audit", "Show the newest administrative actions", 0, func(ctx context.Context, c *client.Client, _ []string) (string, error) {
		entries, err := c.AdminAudit(ctx, limit)
		if err != nil {
			return "", err
		}
		return formatAudit(entries), nil
	})
	cmd.Flags().IntVar(&limit, "limit", 0, "number of entries (server default 50, at most 500)")
	cmd.PreRunE = func(cmd *cobra.Command, _ []string) error {
		if cmd.Flags().Changed("limit") && limit <= 0 {
			return errors.New("limit must be positive")
		}
		return nil
	}
	return cmd
}

// postPhrase says who writes to a group in post mode mode, for the reply to "admin group post".
func postPhrase(mode string) string {
	if note := model.PostMode(mode).Note(); note != "" {
		return note
	}
	return "anyone writes"
}
