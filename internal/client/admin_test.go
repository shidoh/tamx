package client_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/client"
)

// recorded is one request the fake server saw.
type recorded struct{ method, path, query, body string }

func recordingClient(t *testing.T, answer string) (*client.Client, *[]recorded) {
	t.Helper()
	var got []recorded
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, recorded{r.Method, r.URL.EscapedPath(), r.URL.RawQuery, strings.TrimSpace(string(b))})
		fmt.Fprint(w, answer)
	})
	return c, &got
}

func TestAdminAndGroupMethodsPathsAndVerbs(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name   string
		answer string
		call   func(c *client.Client) error
		want   recorded
	}{
		{"create user", `{"token":"t"}`, func(c *client.Client) error { _, err := c.AdminCreateUser(ctx, "jack", true); return err },
			recorded{"POST", "/api/v1/admin/users", "", `{"name":"jack","admin":true}`}},
		{"rotate token", `{"token":"t"}`, func(c *client.Client) error { _, err := c.AdminRotateToken(ctx, "jack"); return err },
			recorded{"POST", "/api/v1/admin/users/jack/token", "", ""}},
		{"create group", ``, func(c *client.Client) error { return c.AdminCreateGroup(ctx, "devs") },
			recorded{"POST", "/api/v1/admin/groups", "", `{"name":"devs"}`}},
		{"add member", ``, func(c *client.Client) error { return c.AdminAddMember(ctx, "devs", "jack") },
			recorded{"POST", "/api/v1/admin/groups/devs/members/jack", "", ""}},
		{"remove member", ``, func(c *client.Client) error { return c.AdminRemoveMember(ctx, "devs", "jack") },
			recorded{"DELETE", "/api/v1/admin/groups/devs/members/jack", "", ""}},
		{"users", `[]`, func(c *client.Client) error { _, err := c.AdminUsers(ctx); return err },
			recorded{"GET", "/api/v1/admin/users", "", ""}},
		{"user action", ``, func(c *client.Client) error { return c.AdminUserAction(ctx, "jack", "disable") },
			recorded{"POST", "/api/v1/admin/users/jack/disable", "", ""}},
		{"delete group", ``, func(c *client.Client) error { return c.AdminDeleteGroup(ctx, "devs") },
			recorded{"DELETE", "/api/v1/admin/groups/devs", "", ""}},
		{"open group", ``, func(c *client.Client) error { return c.AdminSetGroupOpen(ctx, "devs", true) },
			recorded{"POST", "/api/v1/admin/groups/devs/open", "", `{"open":true}`}},
		{"post mode", ``, func(c *client.Client) error { return c.AdminSetGroupPost(ctx, "devs", "members") },
			recorded{"POST", "/api/v1/admin/groups/devs/post", "", `{"mode":"members"}`}},
		{"hide members", ``, func(c *client.Client) error { return c.AdminSetGroupMembersHidden(ctx, "devs", true) },
			recorded{"POST", "/api/v1/admin/groups/devs/members-hidden", "", `{"hidden":true}`}},
		{"add manager", ``, func(c *client.Client) error { return c.AdminAddManager(ctx, "devs", "pete") },
			recorded{"POST", "/api/v1/admin/groups/devs/managers/pete", "", ""}},
		{"remove manager", ``, func(c *client.Client) error { return c.AdminRemoveManager(ctx, "devs", "pete") },
			recorded{"DELETE", "/api/v1/admin/groups/devs/managers/pete", "", ""}},
		{"audit", `[]`, func(c *client.Client) error { _, err := c.AdminAudit(ctx, 7); return err },
			recorded{"GET", "/api/v1/admin/audit", "limit=7", ""}},
		{"remove endpoint", ``, func(c *client.Client) error { return c.AdminRemoveEndpoint(ctx, "jack", "cli.laptop") },
			recorded{"DELETE", "/api/v1/admin/users/jack/endpoints/cli.laptop", "", ""}},
		{"groups", `[]`, func(c *client.Client) error { _, err := c.Groups(ctx); return err },
			recorded{"GET", "/api/v1/groups", "", ""}},
		{"join", ``, func(c *client.Client) error { return c.JoinGroup(ctx, "devs") },
			recorded{"POST", "/api/v1/groups/devs/join", "", ""}},
		{"leave", ``, func(c *client.Client) error { return c.LeaveGroup(ctx, "devs") },
			recorded{"POST", "/api/v1/groups/devs/leave", "", ""}},
		{"group add member", ``, func(c *client.Client) error { return c.GroupAddMember(ctx, "devs", "jack") },
			recorded{"POST", "/api/v1/groups/devs/members/jack", "", ""}},
		{"group remove member", ``, func(c *client.Client) error { return c.GroupRemoveMember(ctx, "devs", "jack") },
			recorded{"DELETE", "/api/v1/groups/devs/members/jack", "", ""}},
		{"escaped name", ``, func(c *client.Client) error { return c.AdminAddMember(ctx, "a/b", "c d") },
			recorded{"POST", "/api/v1/admin/groups/a%2Fb/members/c%20d", "", ""}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, got := recordingClient(t, tc.answer)
			require.NoError(t, tc.call(c))
			require.Equal(t, []recorded{tc.want}, *got)
		})
	}
}
