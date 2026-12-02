package server

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

func TestDeleteUser(t *testing.T) {
	e := groupEnv(t)
	e.ok(t, "me", http.MethodPost, "/api/v1/groups/ops/members/pete")
	require.Equal(t, http.StatusOK, e.postJSON(t, "pete", "/api/v1/messages", api.SendRequest{To: []string{"jack"}, Subject: "s", Body: "b", Kind: "info"}).StatusCode)

	requireError(t, e.do(t, "jack", http.MethodDelete, "/api/v1/admin/users/pete", nil), http.StatusForbidden, "forbidden")
	requireError(t, e.do(t, "me", http.MethodDelete, "/api/v1/admin/users/me", nil), http.StatusForbidden, "forbidden")
	e.ok(t, "me", http.MethodDelete, "/api/v1/admin/users/pete")
	requireError(t, e.do(t, "me", http.MethodDelete, "/api/v1/admin/users/pete", nil), http.StatusNotFound, "not_found")

	requireError(t, e.do(t, "pete", http.MethodGet, "/api/v1/me", nil), http.StatusUnauthorized, "unauthorized")
	d := requireError(t, e.postJSON(t, "me", "/api/v1/messages", api.SendRequest{To: []string{"pete"}, Subject: "s", Body: "b", Kind: "info"}),
		http.StatusUnprocessableEntity, "unknown_recipients")
	require.Contains(t, d.Message, "pete")

	users := decode[[]api.UserInfo](t, e.do(t, "me", http.MethodGet, "/api/v1/admin/users", nil))
	require.Len(t, users, 2)
	dir := decode[api.Directory](t, e.do(t, "jack", http.MethodGet, "/api/v1/directory", nil))
	require.NotContains(t, dir.Users, "pete")

	list := decode[api.MessageList](t, e.do(t, "jack", http.MethodGet, "/api/v1/messages", nil))
	require.Len(t, list.Messages, 1)
	require.Contains(t, list.Messages[0].From, "pete")

	d = requireError(t, e.postJSON(t, "me", "/api/v1/admin/users", api.CreateUserRequest{Name: "pete"}), http.StatusConflict, "conflict")
	require.Contains(t, d.Message, "belonged to a deleted user")
}
