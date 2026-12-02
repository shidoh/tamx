package server

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestWebAdminEndToEnd walks the admin through creating a user and a group with a manager, then
// the manager through adding a member, all over HTTP against the real sqlite store.
func TestWebAdminEndToEnd(t *testing.T) {
	w := newWebEnv(t)
	// A second group the manager has nothing to do with.
	w.makeManager(t, "ops", "pete")

	// The administrator signs in and creates alex: the token page is the one place with his token.
	admin := w.login(t, "me")
	resp := w.adminPost(t, admin, "/admin/users", url.Values{"name": {"alex"}})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	m := tokenRE.FindStringSubmatch(readBody(t, resp))
	require.Len(t, m, 2)
	token := m[1]
	var pages []string // every page shown after the token page

	// Creates the group backend and makes jack its manager.
	resp = w.adminPost(t, admin, "/admin/groups", url.Values{"name": {"backend"}})
	require.Equal(t, http.StatusSeeOther, resp.StatusCode)
	require.Equal(t, "/admin/groups/backend?done=created", resp.Header.Get("Location"))
	resp = w.adminPost(t, admin, "/admin/groups/backend/managers", url.Values{"user": {"jack"}})
	requireGroupDone(t, resp, "backend", "manager")
	for _, p := range []string{"/admin/users", "/admin/groups", "/admin/groups/backend"} {
		pages = append(pages, readBody(t, w.send(t, http.MethodGet, p, nil, admin)))
	}

	// Signing out ends the session.
	resp = w.send(t, http.MethodPost, "/admin/logout", url.Values{"csrf": {w.csrfOf(t, admin)}}, admin, "Origin", w.srv.URL)
	require.Equal(t, http.StatusSeeOther, resp.StatusCode)
	resp = w.send(t, http.MethodGet, "/admin/groups", nil, admin)
	require.Equal(t, "/admin/login", resp.Header.Get("Location"))

	// jack signs in: his only group is backend, and he has no users or audit pages.
	jack := w.login(t, "jack")
	list := readBody(t, w.send(t, http.MethodGet, "/admin/groups", nil, jack))
	require.Contains(t, list, `<a href="/admin/groups/backend">backend</a>`)
	require.NotContains(t, list, "ops")
	require.NotContains(t, list, "New group")
	pages = append(pages, list)
	requireForbiddenPage(t, w.send(t, http.MethodGet, "/admin/users", nil, jack), "/admin/users")
	requireForbiddenPage(t, w.send(t, http.MethodGet, "/admin/audit", nil, jack), "/admin/audit")
	requireForbiddenPage(t, w.send(t, http.MethodGet, "/admin/groups/ops", nil, jack), "/admin/groups/ops")

	// jack adds pete to backend.
	requireGroupDone(t, w.adminPost(t, jack, "/admin/groups/backend/members", url.Values{"user": {"pete"}}), "backend", "member")
	page := readBody(t, w.send(t, http.MethodGet, "/admin/groups/backend?done=member", nil, jack))
	require.Contains(t, page, `<p class="notice">Member added</p>`)
	require.Contains(t, page, `<td class="n">pete</td>`)
	pages = append(pages, page)

	// The administrator's audit page shows all of it, newest first.
	admin = w.login(t, "me")
	audit := readBody(t, w.send(t, http.MethodGet, "/admin/audit", nil, admin))
	pages = append(pages, audit)
	// Newest first: pete's addition by jack, then jack's appointment, then the group and the user.
	order := []string{"group.member.add", "group.manager.add", "group.create", "user.create"}
	last := -1
	for _, action := range order {
		at := strings.Index(audit, `<td class="n">`+action+`</td>`)
		require.Greater(t, at, last, "%s listed after the newer entries", action)
		last = at
	}
	require.Contains(t, audit, `<td class="n">jack</td>
<td class="n">group.member.add</td>
<td class="n">backend/pete</td>`)
	require.Contains(t, audit, `<td class="n">me</td>
<td class="n">user.create</td>
<td class="n">alex</td>`)

	for i, p := range pages {
		require.NotContains(t, p, token, "page %d shows the token", i)
	}
	require.NotContains(t, w.logs.String(), token)
}
