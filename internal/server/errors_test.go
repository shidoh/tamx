package server

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

func TestErrorMessageDoesNotRepeatCode(t *testing.T) {
	e := newEnv(t)
	d := requireError(t, e.do(t, "me", http.MethodDelete, "/api/v1/admin/groups/nogroup", nil), http.StatusNotFound, "not_found")
	require.NotContains(t, d.Message, "not_found")
	require.Contains(t, d.Message, "nogroup")

	d = requireError(t, e.postJSON(t, "me", "/api/v1/messages", api.SendRequest{To: []string{"jack@other"}, Subject: "s", Body: "b", Kind: "info"}),
		http.StatusBadRequest, "unknown_team")
	require.NotContains(t, d.Message, "unknown_team")
	require.Contains(t, d.Message, "other")
}

func TestRotatedTokenInvalidatesOldOne(t *testing.T) {
	e := newEnv(t)
	old := e.tokens["jack"]
	resp := e.do(t, "me", http.MethodPost, "/api/v1/admin/users/jack/token", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	requireError(t, e.do(t, "", http.MethodGet, "/api/v1/me", nil, "Authorization", "Bearer "+old), http.StatusUnauthorized, "unauthorized")
}
