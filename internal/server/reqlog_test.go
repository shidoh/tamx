package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRequestLogNamesUserAndRemote(t *testing.T) {
	e := newEnv(t)
	var buf bytes.Buffer
	log, err := NewLogger("text", &buf)
	require.NoError(t, err)
	srv := httptest.NewServer(newHandler(e.cfg, e.db, e.blobs, log, nil))
	t.Cleanup(srv.Close)

	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/me", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+e.tokens["jack"])
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())

	out := buf.String()
	require.Contains(t, out, "user=jack")
	require.Contains(t, out, "remote=127.0.0.1")
	require.NotContains(t, out, e.tokens["jack"])
}

func TestHTTPServerTimeouts(t *testing.T) {
	srv := newHTTPServer(Config{Listen: "127.0.0.1:0"}, http.NotFoundHandler())
	require.Equal(t, transferTimeout, srv.ReadTimeout)
	require.Equal(t, transferTimeout, srv.WriteTimeout)
	require.Equal(t, readHeaderTimeout, srv.ReadHeaderTimeout)
}
