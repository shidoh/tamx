package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

func TestRuleAddressesNormalisedAndChecked(t *testing.T) {
	e := newEnv(t)
	require.Equal(t, http.StatusNoContent, e.postJSON(t, "me", "/api/v1/admin/groups", api.CreateGroupRequest{Name: "backend"}).StatusCode)

	r := decode[api.Rule](t, e.postJSON(t, "jack", "/api/v1/rules", api.Rule{From: "me@acme", Folder: "from-me"}))
	require.Equal(t, "me", r.From)
	r = decode[api.Rule](t, e.postJSON(t, "jack", "/api/v1/rules", api.Rule{From: "pete+claude.mac", Folder: "from-pete"}))
	require.Equal(t, "pete", r.From)
	r = decode[api.Rule](t, e.postJSON(t, "jack", "/api/v1/rules", api.Rule{To: "backend@acme", Folder: "team"}))
	require.Equal(t, "backend", r.To)
	r = decode[api.Rule](t, e.postJSON(t, "jack", "/api/v1/rules", api.Rule{To: "me", Folder: "personal"}))
	require.Equal(t, "me", r.To)

	d := requireError(t, e.postJSON(t, "jack", "/api/v1/rules", api.Rule{From: "ghost", Folder: "x"}),
		http.StatusUnprocessableEntity, "unknown_recipients")
	require.Contains(t, d.Message, "ghost")
	requireError(t, e.postJSON(t, "jack", "/api/v1/rules", api.Rule{To: "nogroup", Folder: "x"}),
		http.StatusUnprocessableEntity, "unknown_recipients")
	requireError(t, e.postJSON(t, "jack", "/api/v1/rules", api.Rule{From: "me@other", Folder: "x"}),
		http.StatusBadRequest, "unknown_team")
	requireError(t, e.postJSON(t, "jack", "/api/v1/rules", api.Rule{From: "Bad Name", Folder: "x"}),
		http.StatusBadRequest, "bad_request")

	// the rule given with @team actually files the letter
	require.Equal(t, http.StatusOK, e.postJSON(t, "me", "/api/v1/messages",
		api.SendRequest{To: []string{"jack"}, Subject: "s", Body: "b", Kind: "info"}).StatusCode)
	filed := decode[api.MessageList](t, e.do(t, "jack", http.MethodGet, "/api/v1/messages?folder=from-me", nil))
	require.Len(t, filed.Messages, 1)
}

func TestSubjectAndClientLimits(t *testing.T) {
	e := newEnv(t)
	send := func(subject, client string) *http.Response {
		return e.postJSON(t, "me", "/api/v1/messages", api.SendRequest{
			To: []string{"jack"}, Subject: subject, Body: "b", Kind: "info", Client: client,
		})
	}
	require.Equal(t, http.StatusOK, send(strings.Repeat("я", 300), strings.Repeat("c", 64)).StatusCode)
	for name, c := range map[string][2]string{
		"long subject":     {strings.Repeat("я", 301), ""},
		"newline":          {"a\nb", ""},
		"format char":      {"a\u202eb", ""},
		"line separator":   {"a\u2028b", ""},
		"long client":      {"s", strings.Repeat("c", 65)},
		"control client":   {"s", "cli\x1b[31m"},
		"format in client": {"s", "cli\u200b"},
	} {
		t.Run(name, func(t *testing.T) {
			requireError(t, send(c[0], c[1]), http.StatusBadRequest, "bad_request")
		})
	}
}

func TestReadyzReasonHasNoErrorText(t *testing.T) {
	e := newEnv(t)
	require.NoError(t, e.db.Close())
	resp := e.do(t, "", http.MethodGet, "/readyz", nil)
	require.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
	require.Equal(t, statusBody{Status: "not_ready", Reason: "database"}, decode[statusBody](t, resp))
}

func TestDirectoryHidesDisabledUsersEndpoints(t *testing.T) {
	e := newEnv(t)
	require.Equal(t, http.StatusOK, e.do(t, "pete", http.MethodGet, "/api/v1/me", nil, endpointHeader, "cli.laptop").StatusCode)
	require.Equal(t, http.StatusOK, e.do(t, "jack", http.MethodGet, "/api/v1/me", nil, endpointHeader, "cli.box").StatusCode)
	e.ok(t, "me", http.MethodPost, "/api/v1/admin/users/pete/disable")
	dir := decode[api.Directory](t, e.do(t, "jack", http.MethodGet, "/api/v1/directory", nil))
	require.Equal(t, map[string][]string{"jack": {"cli.box"}}, dir.Endpoints)
}
