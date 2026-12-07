package cli

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/model"
)

func newGroupCmd(deps Deps) *cobra.Command {
	cmd := &cobra.Command{Use: "group", Short: "List, join and leave groups; managers change members"}
	cmd.AddCommand(
		simpleCmd(deps, "list", "List groups and your role in each", 0, func(ctx context.Context, c *client.Client, _ []string) (string, error) {
			me, err := c.Me(ctx)
			if err != nil {
				return "", err
			}
			gs, err := c.Groups(ctx)
			if err != nil {
				return "", err
			}
			return formatGroups(gs, me.Name), nil
		}),
		simpleCmd(deps, "join GROUP", "Join an open group", 1, func(ctx context.Context, c *client.Client, a []string) (string, error) {
			return fmt.Sprintf("Joined %s.", a[0]), c.JoinGroup(ctx, a[0])
		}),
		simpleCmd(deps, "leave GROUP", "Leave a group", 1, func(ctx context.Context, c *client.Client, a []string) (string, error) {
			return fmt.Sprintf("Left %s.", a[0]), c.LeaveGroup(ctx, a[0])
		}),
		simpleCmd(deps, "add GROUP USER", "Add a user to a group you manage", 2, func(ctx context.Context, c *client.Client, a []string) (string, error) {
			return fmt.Sprintf("Added %s to %s.", a[1], a[0]), c.GroupAddMember(ctx, a[0], a[1])
		}),
		simpleCmd(deps, "remove GROUP USER", "Remove a user from a group you manage", 2, func(ctx context.Context, c *client.Client, a []string) (string, error) {
			return fmt.Sprintf("Removed %s from %s.", a[1], a[0]), c.GroupRemoveMember(ctx, a[0], a[1])
		}),
	)
	return cmd
}

// formatGroups renders "<name> [open|closed[; only … write][; members hidden]] managers: a, b; members: N; you: member|manager|-" per group.
func formatGroups(gs []api.Group, me string) string {
	if len(gs) == 0 {
		return "No groups."
	}
	lines := make([]string, len(gs))
	for i, g := range gs {
		state := "closed"
		if g.Open {
			state = "open"
		}
		if note := model.PostMode(g.Post).Note(); note != "" {
			state += "; " + note
		}
		if g.MembersHidden {
			state += "; members hidden"
		}
		name := fmt.Sprintf("%s [%s]", field(g.Name), state)
		you := "-"
		switch {
		case slices.Contains(g.Managers, me):
			you = "manager"
		case g.MeMember:
			you = "member"
		}
		lines[i] = fmt.Sprintf("%s managers: %s; members: %d; you: %s",
			name, orDash(fields(g.Managers)), len(g.Members)+g.HiddenCount, you)
	}
	return strings.Join(lines, "\n")
}
