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

// groupEnv creates group backend with manager jack and group ops without managers.
func groupEnv(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	for _, g := range []string{"backend", "ops"} {
		require.Equal(t, http.StatusNoContent, e.postJSON(t, "me", "/api/v1/admin/groups", api.CreateGroupRequest{Name: g}).StatusCode)
	}
	e.ok(t, "me", http.MethodPost, "/api/v1/admin/groups/backend/managers/jack")
	return e
}

func TestManagerManagesOwnGroupOnly(t *testing.T) {
	e := groupEnv(t)
	e.ok(t, "jack", http.MethodPost, "/api/v1/groups/backend/members/pete")
	requireError(t, e.do(t, "jack", http.MethodPost, "/api/v1/groups/ops/members/pete", nil), http.StatusForbidden, "forbidden")
	requireError(t, e.do(t, "pete", http.MethodPost, "/api/v1/groups/backend/members/pete", nil), http.StatusForbidden, "forbidden")
	requireError(t, e.do(t, "pete", http.MethodDelete, "/api/v1/groups/backend/members/pete", nil), http.StatusForbidden, "forbidden")
	e.ok(t, "me", http.MethodPost, "/api/v1/groups/ops/members/pete") // admin may manage any group
	requireError(t, e.do(t, "jack", http.MethodPost, "/api/v1/groups/ghost/members/pete", nil), http.StatusNotFound, "not_found")

	// managers cannot use the admin routes
	requireError(t, e.do(t, "jack", http.MethodPost, "/api/v1/admin/groups/backend/members/pete", nil), http.StatusForbidden, "forbidden")
	requireError(t, e.do(t, "jack", http.MethodPost, "/api/v1/admin/groups/backend/managers/pete", nil), http.StatusForbidden, "forbidden")
	requireError(t, e.postJSON(t, "jack", "/api/v1/admin/groups/backend/open", api.GroupOpenRequest{Open: true}), http.StatusForbidden, "forbidden")

	e.ok(t, "jack", http.MethodDelete, "/api/v1/groups/backend/members/pete")
	gs := decode[[]api.Group](t, e.do(t, "pete", http.MethodGet, "/api/v1/groups", nil))
	require.Equal(t, []api.Group{
		{Name: "backend", Post: "anyone", Managers: []string{"jack"}, Members: []string{}},
		{Name: "ops", Post: "anyone", Managers: []string{}, Members: []string{"pete"}, MeMember: true},
	}, gs)
}

func TestOpenGroupJoinLeave(t *testing.T) {
	e := groupEnv(t)
	requireError(t, e.do(t, "pete", http.MethodPost, "/api/v1/groups/backend/join", nil), http.StatusForbidden, "forbidden")
	require.Equal(t, http.StatusNoContent, e.postJSON(t, "me", "/api/v1/admin/groups/backend/open", api.GroupOpenRequest{Open: true}).StatusCode)
	e.ok(t, "pete", http.MethodPost, "/api/v1/groups/backend/join")
	gs := decode[[]api.Group](t, e.do(t, "pete", http.MethodGet, "/api/v1/groups", nil))
	require.True(t, gs[0].Open)
	require.True(t, gs[0].MeMember)

	// leaving works for closed groups too
	require.Equal(t, http.StatusNoContent, e.postJSON(t, "me", "/api/v1/admin/groups/backend/open", api.GroupOpenRequest{Open: false}).StatusCode)
	e.ok(t, "pete", http.MethodPost, "/api/v1/groups/backend/leave")
	requireError(t, e.do(t, "pete", http.MethodPost, "/api/v1/groups/backend/leave", nil), http.StatusNotFound, "not_found")
	requireError(t, e.do(t, "pete", http.MethodPost, "/api/v1/groups/ghost/join", nil), http.StatusNotFound, "not_found")

	dir := decode[api.Directory](t, e.do(t, "pete", http.MethodGet, "/api/v1/directory", nil))
	require.Equal(t, api.GroupMeta{Open: false, Post: "anyone", Managers: []string{"jack"}}, dir.GroupInfo["backend"])
}

func TestDisableUser(t *testing.T) {
	e := groupEnv(t)
	e.ok(t, "me", http.MethodPost, "/api/v1/groups/ops/members/jack")
	e.ok(t, "me", http.MethodPost, "/api/v1/groups/ops/members/pete")
	requireError(t, e.do(t, "jack", http.MethodPost, "/api/v1/admin/users/pete/disable", nil), http.StatusForbidden, "forbidden")
	e.ok(t, "me", http.MethodPost, "/api/v1/admin/users/pete/disable")

	requireError(t, e.do(t, "pete", http.MethodGet, "/api/v1/me", nil), http.StatusUnauthorized, "unauthorized")
	d := requireError(t, e.postJSON(t, "me", "/api/v1/messages", api.SendRequest{To: []string{"pete"}, Subject: "s", Body: "b", Kind: "info"}),
		http.StatusUnprocessableEntity, "unknown_recipients")
	require.Contains(t, d.Message, "pete")
	require.Equal(t, http.StatusOK, e.postJSON(t, "me", "/api/v1/messages", api.SendRequest{To: []string{"ops"}, Subject: "s", Body: "b", Kind: "info"}).StatusCode)
	require.Len(t, decode[api.MessageList](t, e.do(t, "jack", http.MethodGet, "/api/v1/messages", nil)).Messages, 1)

	users := decode[[]api.UserInfo](t, e.do(t, "me", http.MethodGet, "/api/v1/admin/users", nil))
	require.Len(t, users, 3)
	require.Equal(t, "pete", users[2].Name)
	require.True(t, users[2].Disabled)
	require.True(t, users[1].Admin)

	e.ok(t, "me", http.MethodPost, "/api/v1/admin/users/pete/enable")
	require.Equal(t, http.StatusOK, e.do(t, "pete", http.MethodGet, "/api/v1/me", nil).StatusCode)
	require.Len(t, decode[api.MessageList](t, e.do(t, "pete", http.MethodGet, "/api/v1/messages", nil)).Messages, 0)
}

func TestAdminRightsAndLastAdmin(t *testing.T) {
	e := newEnv(t)
	requireError(t, e.do(t, "me", http.MethodPost, "/api/v1/admin/users/me/unadmin", nil), http.StatusConflict, "conflict")
	requireError(t, e.do(t, "me", http.MethodPost, "/api/v1/admin/users/me/disable", nil), http.StatusConflict, "conflict")
	e.ok(t, "me", http.MethodPost, "/api/v1/admin/users/jack/admin")
	e.ok(t, "jack", http.MethodPost, "/api/v1/admin/users/me/unadmin")
	requireError(t, e.do(t, "me", http.MethodGet, "/api/v1/admin/users", nil), http.StatusForbidden, "forbidden")
	requireError(t, e.do(t, "jack", http.MethodPost, "/api/v1/admin/users/ghost/admin", nil), http.StatusNotFound, "not_found")
}

func TestDeleteGroupAndAudit(t *testing.T) {
	e := groupEnv(t)
	e.ok(t, "jack", http.MethodPost, "/api/v1/groups/backend/members/pete")
	require.Equal(t, http.StatusOK, e.postJSON(t, "me", "/api/v1/messages", api.SendRequest{To: []string{"backend"}, Subject: "s", Body: "b", Kind: "info"}).StatusCode)
	e.ok(t, "me", http.MethodDelete, "/api/v1/admin/groups/backend")
	requireError(t, e.do(t, "me", http.MethodDelete, "/api/v1/admin/groups/backend", nil), http.StatusNotFound, "not_found")

	msgs := decode[api.MessageList](t, e.do(t, "pete", http.MethodGet, "/api/v1/messages", nil)).Messages
	require.Len(t, msgs, 1)
	msg := decode[api.Message](t, e.do(t, "pete", http.MethodGet, "/api/v1/messages/"+itoa(msgs[0].ID), nil))
	require.Equal(t, []string{"backend"}, msg.To)

	requireError(t, e.do(t, "jack", http.MethodGet, "/api/v1/admin/audit", nil), http.StatusForbidden, "forbidden")
	entries := decode[[]api.AuditEntry](t, e.do(t, "me", http.MethodGet, "/api/v1/admin/audit?limit=2", nil))
	require.Len(t, entries, 2)
	require.Equal(t, "me", entries[0].Actor)
	require.Equal(t, "group.delete", entries[0].Action)
	require.Equal(t, "backend", entries[0].Target)
	require.Equal(t, "jack", entries[1].Actor)
	require.Equal(t, "group.member.add", entries[1].Action)
	require.Equal(t, "backend/pete", entries[1].Target)

	requireError(t, e.do(t, "me", http.MethodGet, "/api/v1/admin/audit?limit=x", nil), http.StatusBadRequest, "bad_request")
	all := decode[[]api.AuditEntry](t, e.do(t, "me", http.MethodGet, "/api/v1/admin/audit?limit=100000", nil))
	require.NotEmpty(t, all)
}

func TestGroupPostMode(t *testing.T) {
	e := groupEnv(t)
	e.ok(t, "me", http.MethodPost, "/api/v1/groups/backend/members/pete")
	requireError(t, e.postJSON(t, "jack", "/api/v1/admin/groups/backend/post", api.GroupPostRequest{Mode: "members"}), http.StatusForbidden, "forbidden")
	requireError(t, e.postJSON(t, "me", "/api/v1/admin/groups/backend/post", api.GroupPostRequest{Mode: "everyone"}), http.StatusBadRequest, "bad_request")
	requireError(t, e.postJSON(t, "me", "/api/v1/admin/groups/ghost/post", api.GroupPostRequest{Mode: "members"}), http.StatusNotFound, "not_found")
	require.Equal(t, http.StatusNoContent, e.postJSON(t, "me", "/api/v1/admin/groups/backend/post", api.GroupPostRequest{Mode: "announce"}).StatusCode)

	dir := decode[api.Directory](t, e.do(t, "pete", http.MethodGet, "/api/v1/directory", nil))
	require.Equal(t, "announce", dir.GroupInfo["backend"].Post)
	require.Equal(t, "anyone", dir.GroupInfo["ops"].Post)
	gs := decode[[]api.Group](t, e.do(t, "pete", http.MethodGet, "/api/v1/groups", nil))
	require.Equal(t, "announce", gs[0].Post)

	d := requireError(t, e.postJSON(t, "pete", "/api/v1/messages", api.SendRequest{To: []string{"backend"}, Subject: "s", Body: "b", Kind: "info"}),
		http.StatusForbidden, "forbidden")
	require.Contains(t, d.Message, "only managers write to group backend")
	require.Equal(t, http.StatusOK, e.postJSON(t, "jack", "/api/v1/messages", api.SendRequest{To: []string{"backend"}, Subject: "s", Body: "b", Kind: "info"}).StatusCode)
}

func TestHiddenMembersSeenOnlyByTheGroupsPeople(t *testing.T) {
	e := groupEnv(t) // backend: manager jack; ops: no managers
	e.ok(t, "me", http.MethodPost, "/api/v1/groups/backend/members/pete")
	requireError(t, e.postJSON(t, "jack", "/api/v1/admin/groups/backend/members-hidden", api.GroupMembersHiddenRequest{Hidden: true}), http.StatusForbidden, "forbidden")
	requireError(t, e.postJSON(t, "me", "/api/v1/admin/groups/ghost/members-hidden", api.GroupMembersHiddenRequest{Hidden: true}), http.StatusNotFound, "not_found")
	require.Equal(t, http.StatusNoContent, e.postJSON(t, "me", "/api/v1/admin/groups/backend/members-hidden", api.GroupMembersHiddenRequest{Hidden: true}).StatusCode)
	e.ok(t, "me", http.MethodPost, "/api/v1/groups/ops/members/jack")
	require.Equal(t, http.StatusNoContent, e.postJSON(t, "me", "/api/v1/admin/groups/ops/members-hidden", api.GroupMembersHiddenRequest{Hidden: true}).StatusCode)

	// pete is in backend and outside ops; jack manages backend (not a member) and is in ops; me is an administrator.
	for _, c := range []struct {
		user         string
		backend, ops []string
		opsCount     int
	}{
		{"pete", []string{"pete"}, []string{}, 1},
		{"jack", []string{"pete"}, []string{"jack"}, 0},
		{"me", []string{"pete"}, []string{"jack"}, 0},
	} {
		dir := decode[api.Directory](t, e.do(t, c.user, http.MethodGet, "/api/v1/directory", nil))
		require.Equal(t, c.backend, dir.Groups["backend"], c.user)
		require.Equal(t, c.ops, dir.Groups["ops"], c.user)
		require.Equal(t, api.GroupMeta{Open: false, Post: "anyone", Managers: []string{}, MembersHidden: true, HiddenCount: c.opsCount},
			dir.GroupInfo["ops"], c.user)
		require.True(t, dir.GroupInfo["backend"].MembersHidden, c.user)
		require.Equal(t, []string{"jack"}, dir.GroupInfo["backend"].Managers, "managers stay visible")

		gs := decode[[]api.Group](t, e.do(t, c.user, http.MethodGet, "/api/v1/groups", nil))
		require.Equal(t, c.ops, gs[1].Members, c.user)
		require.Equal(t, c.opsCount, gs[1].HiddenCount, c.user)
	}

	require.Equal(t, http.StatusNoContent, e.postJSON(t, "me", "/api/v1/admin/groups/ops/members-hidden", api.GroupMembersHiddenRequest{Hidden: false}).StatusCode)
	dir := decode[api.Directory](t, e.do(t, "pete", http.MethodGet, "/api/v1/directory", nil))
	require.Equal(t, []string{"jack"}, dir.Groups["ops"])
	require.False(t, dir.GroupInfo["ops"].MembersHidden)
}
