package cli

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
)

func newAdminUserCmd(deps Deps) *cobra.Command {
	user := &cobra.Command{Use: "user", Short: "Manage users"}
	user.AddCommand(
		newAdminUserAddCmd(deps),
		simpleCmd(deps, "list", "List users with rights, state and last visit per endpoint", 0, func(ctx context.Context, c *client.Client, _ []string) (string, error) {
			users, err := c.AdminUsers(ctx)
			if err != nil {
				return "", err
			}
			return formatUsers(users), nil
		}),
		userActionCmd(deps, "disable", "Disable a user: the token stops working, letters addressed to them are refused (unknown_recipients)", "Disabled %s."),
		userActionCmd(deps, "enable", "Enable a disabled user", "Enabled %s."),
		newAdminUserDeleteCmd(deps),
		userActionCmd(deps, "admin", "Grant administrator rights", "%s is now an administrator."),
		userActionCmd(deps, "unadmin", "Revoke administrator rights (not from the last administrator)", "%s is no longer an administrator."),
		simpleCmd(deps, "endpoints NAME", "List a user's endpoints and when each was last seen", 1, func(ctx context.Context, c *client.Client, a []string) (string, error) {
			users, err := c.AdminUsers(ctx)
			if err != nil {
				return "", err
			}
			for _, u := range users {
				if u.Name == a[0] {
					return formatEndpoints(u.Endpoints), nil
				}
			}
			return "", fmt.Errorf("no user %s", a[0])
		}),
		simpleCmd(deps, "endpoint-remove NAME ENDPOINT", "Forget an endpoint of a user (frees a place under the limit of endpoints)", 2, func(ctx context.Context, c *client.Client, a []string) (string, error) {
			return fmt.Sprintf("Removed endpoint %s of %s.", a[1], a[0]), c.AdminRemoveEndpoint(ctx, a[0], a[1])
		}),
		simpleCmd(deps, "token NAME", "Issue a new token for a user (the old one stops working); prints it once", 1, func(ctx context.Context, c *client.Client, a []string) (string, error) {
			return c.AdminRotateToken(ctx, a[0])
		}),
	)
	return user
}

func userActionCmd(deps Deps, action, short, done string) *cobra.Command {
	return simpleCmd(deps, action+" NAME", short, 1, func(ctx context.Context, c *client.Client, a []string) (string, error) {
		return fmt.Sprintf(done, a[0]), c.AdminUserAction(ctx, a[0], action)
	})
}

// newAdminUserDeleteCmd deletes a user for good. It cannot be undone, so it asks first on a
// terminal and needs --yes otherwise.
func newAdminUserDeleteCmd(deps Deps) *cobra.Command {
	var yes bool
	cmd := simpleCmd(deps, "delete NAME", "Delete a user for good: token, endpoints, rules, their copies of letters "+
		"and group roles go; letters they sent stay; the name cannot be used again", 1,
		func(ctx context.Context, c *client.Client, a []string) (string, error) {
			return fmt.Sprintf("Deleted %s.", a[0]), c.AdminDeleteUser(ctx, a[0])
		})
	deleteUser := cmd.RunE
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if !yes {
			ok, err := deps.confirmUserDelete(cmd, args[0])
			if err != nil || !ok {
				return orNothingDeleted(cmd, err)
			}
		}
		return deleteUser(cmd, args)
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "do not ask before deleting")
	return cmd
}

// confirmUserDelete asks whether to delete the user; without a terminal it refuses.
func (d Deps) confirmUserDelete(cmd *cobra.Command, name string) (bool, error) {
	if !d.stdinIsTerminal() {
		return false, fmt.Errorf("deleting a user cannot be undone and asks first, and stdin is not a terminal: "+
			"pass --yes to delete %s", name)
	}
	prompt := fmt.Sprintf("User %s loses their token, endpoints, rules, copies of letters and group roles; "+
		"letters they sent stay.\nDelete user %s for good? [y/N] ", name, name)
	if _, err := fmt.Fprint(cmd.ErrOrStderr(), prompt); err != nil {
		return false, err
	}
	return readYes(cmd.InOrStdin())
}

func orNothingDeleted(cmd *cobra.Command, err error) error {
	if err != nil {
		return err
	}
	return line(cmd, "Nothing deleted.")
}

func newAdminUserAddCmd(deps Deps) *cobra.Command {
	var isAdmin bool
	cmd := simpleCmd(deps, "add NAME", "Create a user; prints the token once", 1, func(ctx context.Context, c *client.Client, a []string) (string, error) {
		return c.AdminCreateUser(ctx, a[0], isAdmin)
	})
	cmd.Flags().BoolVar(&isAdmin, "admin", false, "make the user an administrator")
	return cmd
}

// formatUsers renders one line per user: "name [admin] [disabled] endpoints: ep (last seen), …".
func formatUsers(users []api.UserInfo) string {
	if len(users) == 0 {
		return "No users."
	}
	lines := make([]string, len(users))
	for i, u := range users {
		var b strings.Builder
		b.WriteString(field(u.Name))
		if u.Admin {
			b.WriteString(" [admin]")
		}
		if u.Disabled {
			b.WriteString(" [disabled]")
		}
		eps := make([]string, len(u.Endpoints))
		for j, e := range u.Endpoints {
			eps[j] = fmt.Sprintf("%s (%s)", field(e.Name), e.LastSeen.Local().Format(time.DateTime))
		}
		b.WriteString(" endpoints: " + orDash(strings.Join(eps, ", ")))
		lines[i] = b.String()
	}
	return strings.Join(lines, "\n")
}

// formatEndpoints renders one line per endpoint: "endpoint  last seen".
func formatEndpoints(eps []api.EndpointSeen) string {
	if len(eps) == 0 {
		return "No endpoints."
	}
	lines := make([]string, len(eps))
	for i, e := range eps {
		lines[i] = fmt.Sprintf("%s  %s", field(e.Name), e.LastSeen.Local().Format(time.DateTime))
	}
	return strings.Join(lines, "\n")
}

// formatAudit renders one line per entry: "time actor action target [detail]".
func formatAudit(entries []api.AuditEntry) string {
	if len(entries) == 0 {
		return "No entries."
	}
	lines := make([]string, len(entries))
	for i, e := range entries {
		actor := field(e.Actor)
		if actor == "" {
			actor = "(system)"
		}
		lines[i] = strings.TrimRight(fmt.Sprintf("%s %s %s %s %s",
			e.Time.Local().Format(time.DateTime), actor, field(e.Action), field(e.Target), field(e.Detail)), " ")
	}
	return strings.Join(lines, "\n")
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
