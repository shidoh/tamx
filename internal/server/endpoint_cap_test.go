package server

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

// The endpoint cap never fails a request: a new endpoint past the cap replaces the one
// seen least recently, and the server logs which.
func TestEndpointCapEvicts(t *testing.T) {
	e := newEnv(t)
	var logs bytes.Buffer
	srv := httptest.NewServer(newHandler(e.cfg, e.db, e.blobs, slog.New(slog.NewTextHandler(&logs, nil))))
	t.Cleanup(srv.Close)
	e.srv = srv
	for i := 0; i < 21; i++ {
		resp := e.do(t, "ivan", http.MethodGet, "/api/v1/me", nil, api.EndpointHeader, fmt.Sprintf("cli.m%d", i))
		require.Equal(t, http.StatusOK, resp.StatusCode)
	}
	eps, err := e.db.Endpoints(t.Context())
	require.NoError(t, err)
	require.Len(t, eps["ivan"], 20)
	require.NotContains(t, eps["ivan"], "cli.m0")
	require.Contains(t, eps["ivan"], "cli.m20")
	require.Contains(t, logs.String(), "user=ivan")
	require.Contains(t, logs.String(), "evicted=cli.m0")

	requireError(t, e.do(t, "ivan", http.MethodDelete, "/api/v1/admin/users/ivan/endpoints/cli.m1", nil), http.StatusForbidden, "forbidden")
	resp := e.do(t, "me", http.MethodDelete, "/api/v1/admin/users/ivan/endpoints/cli.m1", nil)
	require.Equal(t, http.StatusNoContent, resp.StatusCode)
}
