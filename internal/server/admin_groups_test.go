package server

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

func (e *env) ok(t *testing.T, user, method, path string) {
	t.Helper()
	resp := e.do(t, user, method, path, nil)
	require.Equal(t, http.StatusNoContent, resp.StatusCode, "%s %s as %s", method, path, user)
}

// groupEnv creates group backend with manager ivan and group ops without managers.
func groupEnv(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	for _, g := range []string{"backend", "ops"} {
		require.Equal(t, http.StatusNoContent, e.postJSON(t, "me", "/api/v1/admin/groups", api.CreateGroupRequest{Name: g}).StatusCode)
	}
	e.ok(t, "me", http.MethodPost, "/api/v1/admin/groups/backend/managers/ivan")
	return e
}

func TestManagerManagesOwnGroupOnly(t *testing.T) {
	e := groupEnv(t)
	e.ok(t, "ivan", http.MethodPost, "/api/v1/groups/backend/members/petr")
	requireError(t, e.do(t, "ivan", http.MethodPost, "/api/v1/groups/ops/members/petr", nil), http.StatusForbidden, "forbidden")
	requireError(t, e.do(t, "petr", http.MethodPost, "/api/v1/groups/backend/members/petr", nil), http.StatusForbidden, "forbidden")
	requireError(t, e.do(t, "petr", http.MethodDelete, "/api/v1/groups/backend/members/petr", nil), http.StatusForbidden, "forbidden")
	e.ok(t, "me", http.MethodPost, "/api/v1/groups/ops/members/petr") // admin may manage any group
	requireError(t, e.do(t, "ivan", http.MethodPost, "/api/v1/groups/ghost/members/petr", nil), http.StatusNotFound, "not_found")

	// managers cannot use the admin routes
	requireError(t, e.do(t, "ivan", http.MethodPost, "/api/v1/admin/groups/backend/members/petr", nil), http.StatusForbidden, "forbidden")
	requireError(t, e.do(t, "ivan", http.MethodPost, "/api/v1/admin/groups/backend/managers/petr", nil), http.StatusForbidden, "forbidden")
	requireError(t, e.postJSON(t, "ivan", "/api/v1/admin/groups/backend/open", api.GroupOpenRequest{Open: true}), http.StatusForbidden, "forbidden")

	e.ok(t, "ivan", http.MethodDelete, "/api/v1/groups/backend/members/petr")
	gs := decode[[]api.Group](t, e.do(t, "petr", http.MethodGet, "/api/v1/groups", nil))
	require.Equal(t, []api.Group{
		{Name: "backend", Managers: []string{"ivan"}, Members: []string{}},
		{Name: "ops", Managers: []string{}, Members: []string{"petr"}, MeMember: true},
	}, gs)
}

func TestOpenGroupJoinLeave(t *testing.T) {
	e := groupEnv(t)
	requireError(t, e.do(t, "petr", http.MethodPost, "/api/v1/groups/backend/join", nil), http.StatusForbidden, "forbidden")
	require.Equal(t, http.StatusNoContent, e.postJSON(t, "me", "/api/v1/admin/groups/backend/open", api.GroupOpenRequest{Open: true}).StatusCode)
	e.ok(t, "petr", http.MethodPost, "/api/v1/groups/backend/join")
	gs := decode[[]api.Group](t, e.do(t, "petr", http.MethodGet, "/api/v1/groups", nil))
	require.True(t, gs[0].Open)
	require.True(t, gs[0].MeMember)

	// leaving works for closed groups too
	require.Equal(t, http.StatusNoContent, e.postJSON(t, "me", "/api/v1/admin/groups/backend/open", api.GroupOpenRequest{Open: false}).StatusCode)
	e.ok(t, "petr", http.MethodPost, "/api/v1/groups/backend/leave")
	requireError(t, e.do(t, "petr", http.MethodPost, "/api/v1/groups/backend/leave", nil), http.StatusNotFound, "not_found")
	requireError(t, e.do(t, "petr", http.MethodPost, "/api/v1/groups/ghost/join", nil), http.StatusNotFound, "not_found")

	dir := decode[api.Directory](t, e.do(t, "petr", http.MethodGet, "/api/v1/directory", nil))
	require.Equal(t, api.GroupMeta{Open: false, Managers: []string{"ivan"}}, dir.GroupInfo["backend"])
}

func TestDisableUser(t *testing.T) {
	e := groupEnv(t)
	e.ok(t, "me", http.MethodPost, "/api/v1/groups/ops/members/ivan")
	e.ok(t, "me", http.MethodPost, "/api/v1/groups/ops/members/petr")
	requireError(t, e.do(t, "ivan", http.MethodPost, "/api/v1/admin/users/petr/disable", nil), http.StatusForbidden, "forbidden")
	e.ok(t, "me", http.MethodPost, "/api/v1/admin/users/petr/disable")

	requireError(t, e.do(t, "petr", http.MethodGet, "/api/v1/me", nil), http.StatusUnauthorized, "unauthorized")
	d := requireError(t, e.postJSON(t, "me", "/api/v1/messages", api.SendRequest{To: []string{"petr"}, Subject: "s", Body: "b", Kind: "info"}),
		http.StatusUnprocessableEntity, "unknown_recipients")
	require.Contains(t, d.Message, "petr")
	require.Equal(t, http.StatusOK, e.postJSON(t, "me", "/api/v1/messages", api.SendRequest{To: []string{"ops"}, Subject: "s", Body: "b", Kind: "info"}).StatusCode)
	require.Len(t, decode[api.MessageList](t, e.do(t, "ivan", http.MethodGet, "/api/v1/messages", nil)).Messages, 1)

	users := decode[[]api.UserInfo](t, e.do(t, "me", http.MethodGet, "/api/v1/admin/users", nil))
	require.Len(t, users, 3)
	require.Equal(t, "petr", users[2].Name)
	require.True(t, users[2].Disabled)
	require.True(t, users[1].Admin)

	e.ok(t, "me", http.MethodPost, "/api/v1/admin/users/petr/enable")
	require.Equal(t, http.StatusOK, e.do(t, "petr", http.MethodGet, "/api/v1/me", nil).StatusCode)
	require.Len(t, decode[api.MessageList](t, e.do(t, "petr", http.MethodGet, "/api/v1/messages", nil)).Messages, 0)
}

func TestAdminRightsAndLastAdmin(t *testing.T) {
	e := newEnv(t)
	requireError(t, e.do(t, "me", http.MethodPost, "/api/v1/admin/users/me/unadmin", nil), http.StatusConflict, "conflict")
	requireError(t, e.do(t, "me", http.MethodPost, "/api/v1/admin/users/me/disable", nil), http.StatusConflict, "conflict")
	e.ok(t, "me", http.MethodPost, "/api/v1/admin/users/ivan/admin")
	e.ok(t, "ivan", http.MethodPost, "/api/v1/admin/users/me/unadmin")
	requireError(t, e.do(t, "me", http.MethodGet, "/api/v1/admin/users", nil), http.StatusForbidden, "forbidden")
	requireError(t, e.do(t, "ivan", http.MethodPost, "/api/v1/admin/users/ghost/admin", nil), http.StatusNotFound, "not_found")
}

func TestDeleteGroupAndAudit(t *testing.T) {
	e := groupEnv(t)
	e.ok(t, "ivan", http.MethodPost, "/api/v1/groups/backend/members/petr")
	require.Equal(t, http.StatusOK, e.postJSON(t, "me", "/api/v1/messages", api.SendRequest{To: []string{"backend"}, Subject: "s", Body: "b", Kind: "info"}).StatusCode)
	e.ok(t, "me", http.MethodDelete, "/api/v1/admin/groups/backend")
	requireError(t, e.do(t, "me", http.MethodDelete, "/api/v1/admin/groups/backend", nil), http.StatusNotFound, "not_found")

	msgs := decode[api.MessageList](t, e.do(t, "petr", http.MethodGet, "/api/v1/messages", nil)).Messages
	require.Len(t, msgs, 1)
	msg := decode[api.Message](t, e.do(t, "petr", http.MethodGet, "/api/v1/messages/"+itoa(msgs[0].ID), nil))
	require.Equal(t, []string{"backend"}, msg.To)

	requireError(t, e.do(t, "ivan", http.MethodGet, "/api/v1/admin/audit", nil), http.StatusForbidden, "forbidden")
	entries := decode[[]api.AuditEntry](t, e.do(t, "me", http.MethodGet, "/api/v1/admin/audit?limit=2", nil))
	require.Len(t, entries, 2)
	require.Equal(t, "me", entries[0].Actor)
	require.Equal(t, "group.delete", entries[0].Action)
	require.Equal(t, "backend", entries[0].Target)
	require.Equal(t, "ivan", entries[1].Actor)
	require.Equal(t, "group.member.add", entries[1].Action)
	require.Equal(t, "backend/petr", entries[1].Target)

	requireError(t, e.do(t, "me", http.MethodGet, "/api/v1/admin/audit?limit=x", nil), http.StatusBadRequest, "bad_request")
	all := decode[[]api.AuditEntry](t, e.do(t, "me", http.MethodGet, "/api/v1/admin/audit?limit=100000", nil))
	require.NotEmpty(t, all)
}
