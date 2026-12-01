package server

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

func TestEndpointCapAnswer(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 20; i++ {
		resp := e.do(t, "ivan", http.MethodGet, "/api/v1/me", nil, api.EndpointHeader, fmt.Sprintf("cli.m%d", i))
		require.Equal(t, http.StatusOK, resp.StatusCode)
	}
	d := requireError(t, e.do(t, "ivan", http.MethodGet, "/api/v1/me", nil, api.EndpointHeader, "cli.m20"),
		http.StatusBadRequest, "too_many_endpoints")
	require.Contains(t, d.Message, "administrator")

	requireError(t, e.do(t, "ivan", http.MethodDelete, "/api/v1/admin/users/ivan/endpoints/cli.m0", nil), http.StatusForbidden, "forbidden")
	resp := e.do(t, "me", http.MethodDelete, "/api/v1/admin/users/ivan/endpoints/cli.m0", nil)
	require.Equal(t, http.StatusNoContent, resp.StatusCode)
	resp = e.do(t, "ivan", http.MethodGet, "/api/v1/me", nil, api.EndpointHeader, "cli.m20")
	require.Equal(t, http.StatusOK, resp.StatusCode)
}
