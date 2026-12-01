package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

const endpointHeader = "X-Tamx-Endpoint"

func TestDirectoryShowsEndpoints(t *testing.T) {
	e := newEnv(t)
	require.Equal(t, http.StatusOK, e.do(t, "me", http.MethodGet, "/api/v1/me", nil, endpointHeader, "hermes.home").StatusCode)
	require.Equal(t, http.StatusOK, e.do(t, "me", http.MethodGet, "/api/v1/me", nil, endpointHeader, "cli.laptop").StatusCode)
	dir := decode[api.Directory](t, e.do(t, "ivan", http.MethodGet, "/api/v1/directory", nil))
	require.Equal(t, map[string][]string{"me": {"cli.laptop", "hermes.home"}}, dir.Endpoints)
}

func TestBadEndpointHeader(t *testing.T) {
	e := newEnv(t)
	requireError(t, e.do(t, "me", http.MethodGet, "/api/v1/me", nil, endpointHeader, "Bad Endpoint"), http.StatusBadRequest, "bad_request")
	requireError(t, e.do(t, "", http.MethodGet, "/api/v1/me", nil, endpointHeader, "cli.x"), http.StatusUnauthorized, "unauthorized")
}

func TestUnknownEndpointRecipient(t *testing.T) {
	e := newEnv(t)
	d := requireError(t, e.postJSON(t, "me", "/api/v1/messages", api.SendRequest{To: []string{"ivan+hermes.home@acme"}, Subject: "s", Body: "b", Kind: "info"}),
		http.StatusUnprocessableEntity, "unknown_recipients")
	require.Contains(t, d.Message, "ivan+hermes.home")
	requireError(t, e.postJSON(t, "me", "/api/v1/messages", api.SendRequest{To: []string{"ivan+bad"}, Subject: "s", Body: "b", Kind: "info"}),
		http.StatusBadRequest, "bad_request")
}

func TestListByEndpoint(t *testing.T) {
	e := newEnv(t)
	e.do(t, "me", http.MethodGet, "/api/v1/me", nil, endpointHeader, "hermes.home")
	resp := e.postJSON(t, "me", "/api/v1/messages", api.SendRequest{To: []string{"me+hermes.home@acme"}, Subject: "note", Body: "b", Kind: "info"})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	ref := decode[api.MessageRef](t, resp)

	list := func(endpoint, query string) []api.Header {
		hdr := []string{}
		if endpoint != "" {
			hdr = append(hdr, endpointHeader, endpoint)
		}
		return decode[api.MessageList](t, e.do(t, "me", http.MethodGet, "/api/v1/messages"+query, nil, hdr...)).Messages
	}
	require.Len(t, list("hermes.home", ""), 1)
	require.Empty(t, list("cli.laptop", ""))
	require.Len(t, list("cli.laptop", "?all=true"), 1)
	require.Len(t, list("", ""), 1, "a request without an endpoint sees everything")
	requireError(t, e.do(t, "me", http.MethodGet, "/api/v1/messages?all=maybe", nil), http.StatusBadRequest, "bad_request")

	m := decode[api.Message](t, e.do(t, "me", http.MethodGet, "/api/v1/messages/"+itoa(ref.ID), nil))
	require.Equal(t, []string{"me+hermes.home"}, m.To)
}

func TestBadListParamsAreBadRequest(t *testing.T) {
	e := newEnv(t)
	for _, q := range []string{"unread=x", "view=x", "limit=x", "before=x"} {
		requireError(t, e.do(t, "me", http.MethodGet, "/api/v1/messages?"+q, nil), http.StatusBadRequest, "bad_request")
	}
}

func TestSenderEndpointShownAndAnsweredTo(t *testing.T) {
	e := newEnv(t)
	resp := e.do(t, "me", http.MethodPost, "/api/v1/messages",
		strings.NewReader(`{"to":["ivan"],"subject":"q","body":"b","kind":"request"}`), endpointHeader, "cli.laptop")
	require.Equal(t, http.StatusOK, resp.StatusCode)
	ref := decode[api.MessageRef](t, resp)
	hs := decode[api.MessageList](t, e.do(t, "ivan", http.MethodGet, "/api/v1/messages?from=me", nil)).Messages
	require.Len(t, hs, 1)
	require.Equal(t, "me+cli.laptop", hs[0].From)

	rep := decode[api.MessageRef](t, e.postJSON(t, "ivan", "/api/v1/messages", api.SendRequest{Subject: "re", Body: "ok", Kind: "info", InReplyTo: &ref.ID}))
	m := decode[api.Message](t, e.do(t, "ivan", http.MethodGet, "/api/v1/messages/"+itoa(rep.ID), nil))
	require.Equal(t, []string{"me+cli.laptop"}, m.To)
}
