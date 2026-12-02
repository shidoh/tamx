package server

import (
	"context"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/store"
)

var (
	tagRE   = regexp.MustCompile(`<[^>]*>`)
	tokenRE = regexp.MustCompile(`<div class="token">([^<]+)</div>`)
)

// pageText is the visible text of an HTML page: tags dropped, entities decoded.
func pageText(body string) string { return html.UnescapeString(tagRE.ReplaceAllString(body, "")) }

// adminPost posts form to path from the admin session c with its CSRF token.
func (w *webEnv) adminPost(t *testing.T, c *http.Cookie, path string, form url.Values) *http.Response {
	t.Helper()
	if form == nil {
		form = url.Values{}
	}
	form.Set("csrf", w.csrfOf(t, c))
	return w.send(t, http.MethodPost, path, form, c)
}

// userInfo returns the listed user name; ok is false when he is not listed.
func (w *webEnv) userInfo(t *testing.T, name string) (store.UserInfo, bool) {
	t.Helper()
	us, err := w.db.ListUsers(context.Background())
	require.NoError(t, err)
	for _, u := range us {
		if u.Name == name {
			return u, true
		}
	}
	return store.UserInfo{}, false
}

func (w *webEnv) userID(t *testing.T, name string) int64 {
	t.Helper()
	u, err := w.db.UserByToken(context.Background(), w.tokens[name])
	require.NoError(t, err)
	return u.ID
}

// requireDone checks a 303 back to the users page with notice key.
func requireDone(t *testing.T, resp *http.Response, key string) {
	t.Helper()
	require.Equal(t, http.StatusSeeOther, resp.StatusCode)
	require.Equal(t, "/admin/users?done="+key, resp.Header.Get("Location"))
}

func TestUsersPageListsUsers(t *testing.T) {
	w := newWebEnv(t)
	ctx := context.Background()
	_, err := w.db.TouchEndpoint(ctx, w.userID(t, "pete"), "cli.laptop")
	require.NoError(t, err)
	require.NoError(t, w.db.SetDisabled(ctx, 0, "jack", true))
	c := w.login(t, "me")

	resp := w.send(t, http.MethodGet, "/admin/users", nil, c)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	requireWebHeaders(t, resp)
	body := readBody(t, resp)
	require.Contains(t, body, `<td class="n">me</td>`)
	require.Contains(t, body, `<td class="n">jack</td>`)
	require.Contains(t, body, `<span class="tag">admin</span>`)
	require.Contains(t, body, `<span class="tag off">disabled</span>`)
	require.Contains(t, body, `cli.laptop`)
	require.Contains(t, body, `href="/admin/users/pete/confirm?action=endpoint&amp;endpoint=cli.laptop"`)
	require.Contains(t, body, `action="/admin/users/jack/enable"`)
	require.Contains(t, body, `action="/admin/users/pete/disable"`)
	require.Contains(t, body, `href="/admin/users/pete/confirm?action=delete"`)
	require.Contains(t, body, `href="/admin/users/pete/confirm?action=admin"`)
	require.Contains(t, body, `href="/admin/users/me/confirm?action=unadmin"`)
	require.Contains(t, body, `href="/admin/users/pete/confirm?action=token"`)
	require.Contains(t, body, `<form method="post" action="/admin/users" class="inline">`)
	require.Contains(t, body, `name="csrf" value="`+w.csrfOf(t, c)+`"`)
	require.Contains(t, body, `class="on" href="/admin/users"`)
	require.NotContains(t, body, "style=")
}

func TestUsersPageEscapesEndpoint(t *testing.T) {
	w := newWebEnv(t)
	_, err := w.db.TouchEndpoint(context.Background(), w.userID(t, "pete"), "<b>x</b>")
	require.NoError(t, err)
	c := w.login(t, "me")

	body := readBody(t, w.send(t, http.MethodGet, "/admin/users", nil, c))
	require.NotContains(t, body, "<b>x</b>")
	require.Contains(t, body, "&lt;b&gt;x&lt;/b&gt;")
	require.Contains(t, body, "endpoint=%3cb%3ex%3c%2fb%3e")

	// The confirm page and the removal handle the hostile name as plain text too.
	resp := w.send(t, http.MethodGet, "/admin/users/pete/confirm?action=endpoint&endpoint="+url.QueryEscape("<b>x</b>"), nil, c)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	body = readBody(t, resp)
	require.NotContains(t, body, "<b>x</b>")
	require.Contains(t, pageText(body), "Remove endpoint <b>x</b> of pete?")
	require.Contains(t, body, `action="/admin/users/pete/endpoints/%3Cb%3Ex%3C%2Fb%3E/remove"`)

	requireDone(t, w.adminPost(t, c, "/admin/users/pete/endpoints/"+url.PathEscape("<b>x</b>")+"/remove", nil), "endpoint")
	u, ok := w.userInfo(t, "pete")
	require.True(t, ok)
	require.Empty(t, u.Endpoints)
}

func TestCreateUserShowsTokenOnce(t *testing.T) {
	w := newWebEnv(t)
	c := w.login(t, "me")

	resp := w.adminPost(t, c, "/admin/users", url.Values{"name": {"sam"}, "admin": {"on"}})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, "no-store", resp.Header.Get("Cache-Control"))
	require.Empty(t, resp.Header.Get("Location"))
	body := readBody(t, resp)
	text := pageText(body)
	require.Contains(t, text, "New token for sam")
	require.Contains(t, text, "Copy it now — it is not shown again.")
	require.NotContains(t, text, "The previous token no longer works.")
	require.Contains(t, body, `href="/admin/users"`)
	m := tokenRE.FindStringSubmatch(body)
	require.Len(t, m, 2)
	token := m[1]

	got, err := w.db.UserByToken(context.Background(), token)
	require.NoError(t, err)
	require.Equal(t, "sam", got.Name)
	require.True(t, got.Admin)

	after := readBody(t, w.send(t, http.MethodGet, "/admin/users", nil, c))
	require.Contains(t, after, `<td class="n">sam</td>`)
	require.NotContains(t, after, token)
	require.NotContains(t, w.logs.String(), token)
}

func TestCreateUserErrorShowsOnUsersPage(t *testing.T) {
	w := newWebEnv(t)
	c := w.login(t, "me")

	resp := w.adminPost(t, c, "/admin/users", url.Values{"name": {"pete"}})
	require.Equal(t, http.StatusConflict, resp.StatusCode)
	body := readBody(t, resp)
	require.Contains(t, body, `<p class="alert" role="alert">name pete is already taken by a user</p>`)
	require.Contains(t, body, `<td class="n">pete</td>`)

	resp = w.adminPost(t, c, "/admin/users", url.Values{"name": {"<i>bad</i>"}})
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)
	body = readBody(t, resp)
	require.NotContains(t, body, "<i>bad</i>")
	require.NotContains(t, pageText(body), "New token for")
}

func TestTokenPageIsShownOnce(t *testing.T) {
	w := newWebEnv(t)
	c := w.login(t, "me")
	old := w.tokens["pete"]

	resp := w.adminPost(t, c, "/admin/users/pete/token", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, "no-store", resp.Header.Get("Cache-Control"))
	require.Empty(t, resp.Header.Get("Location"))
	body := readBody(t, resp)
	text := pageText(body)
	require.Contains(t, text, "New token for pete")
	require.Contains(t, text, "Copy it now — it is not shown again. The previous token no longer works.")
	m := tokenRE.FindStringSubmatch(body)
	require.Len(t, m, 2)
	token := m[1]
	require.NotEqual(t, old, token)
	for _, ck := range resp.Cookies() {
		require.NotContains(t, ck.Value, token)
	}

	_, err := w.db.UserByToken(context.Background(), old)
	require.ErrorIs(t, err, store.ErrUnauthorized)
	got, err := w.db.UserByToken(context.Background(), token)
	require.NoError(t, err)
	require.Equal(t, "pete", got.Name)

	require.NotContains(t, readBody(t, w.send(t, http.MethodGet, "/admin/users", nil, c)), token)
	require.NotContains(t, w.logs.String(), token)
}

func TestDeleteNeedsConfirmPage(t *testing.T) {
	w := newWebEnv(t)
	c := w.login(t, "me")

	cases := map[string]string{
		"token":   "Issue a new token for pete? The current token stops working.",
		"delete":  "Delete user pete? Sent letters stay, the name stays taken.",
		"admin":   "Make pete an administrator?",
		"unadmin": "Remove administrator rights from pete?",
	}
	for action, want := range cases {
		t.Run(action, func(t *testing.T) {
			resp := w.send(t, http.MethodGet, "/admin/users/pete/confirm?action="+action, nil, c)
			require.Equal(t, http.StatusOK, resp.StatusCode)
			body := readBody(t, resp)
			require.Contains(t, pageText(body), want)
			require.Contains(t, body, `<form method="post" action="/admin/users/pete/`+action+`">`)
			require.Contains(t, body, `name="csrf" value="`+w.csrfOf(t, c)+`"`)
			require.Contains(t, body, `href="/admin/users"`)
		})
	}

	// A GET never changes anything: the confirm page does not act, the action routes are POST only.
	resp := w.send(t, http.MethodGet, "/admin/users/pete/delete", nil, c)
	require.Equal(t, http.StatusMethodNotAllowed, resp.StatusCode)
	_, err := w.db.UserByToken(context.Background(), w.tokens["pete"])
	require.NoError(t, err)

	resp = w.send(t, http.MethodGet, "/admin/users/pete/confirm?action=launch", nil, c)
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)
	resp = w.send(t, http.MethodGet, "/admin/users/pete/confirm?action=endpoint", nil, c)
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)

	// Without the CSRF token the delete is refused.
	resp = w.send(t, http.MethodPost, "/admin/users/pete/delete", url.Values{}, c)
	require.Equal(t, http.StatusForbidden, resp.StatusCode)
	_, ok := w.userInfo(t, "pete")
	require.True(t, ok)

	requireDone(t, w.adminPost(t, c, "/admin/users/pete/delete", nil), "deleted")
	_, ok = w.userInfo(t, "pete")
	require.False(t, ok)
	body := readBody(t, w.send(t, http.MethodGet, "/admin/users?done=deleted", nil, c))
	require.Contains(t, body, `<p class="notice">User deleted</p>`)
}

func TestRotateToken(t *testing.T) {
	w := newWebEnv(t)
	c := w.login(t, "me")

	resp := w.adminPost(t, c, "/admin/users/nobody/token", nil)
	require.Equal(t, http.StatusNotFound, resp.StatusCode)
	body := readBody(t, resp)
	require.Contains(t, body, `role="alert"`)
	require.Nil(t, tokenRE.FindStringSubmatch(body))

	resp = w.adminPost(t, c, "/admin/users/jack/token", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	m := tokenRE.FindStringSubmatch(readBody(t, resp))
	require.Len(t, m, 2)
	_, err := w.db.UserByToken(context.Background(), m[1])
	require.NoError(t, err)
}

func TestToggleAdminDisableEnable(t *testing.T) {
	w := newWebEnv(t)
	c := w.login(t, "me")

	steps := []struct {
		path, key, notice string
		check             func(store.UserInfo) bool
	}{
		{"/admin/users/pete/admin", "admin", "Administrator rights granted", func(u store.UserInfo) bool { return u.Admin }},
		{"/admin/users/pete/unadmin", "unadmin", "Administrator rights removed", func(u store.UserInfo) bool { return !u.Admin }},
		{"/admin/users/pete/disable", "disabled", "User disabled", func(u store.UserInfo) bool { return u.Disabled }},
		{"/admin/users/pete/enable", "enabled", "User enabled", func(u store.UserInfo) bool { return !u.Disabled }},
	}
	for _, st := range steps {
		requireDone(t, w.adminPost(t, c, st.path, nil), st.key)
		u, ok := w.userInfo(t, "pete")
		require.True(t, ok)
		require.True(t, st.check(u), st.path)
		body := readBody(t, w.send(t, http.MethodGet, "/admin/users?done="+st.key, nil, c))
		require.Contains(t, body, `<p class="notice">`+st.notice+`</p>`)
	}

	// An unknown notice key shows nothing; query text never reaches the page.
	body := readBody(t, w.send(t, http.MethodGet, "/admin/users?done=hacked", nil, c))
	require.NotContains(t, body, `class="notice"`)
	require.NotContains(t, body, "hacked")

	// The last administrator cannot lose his rights: the store's error shows on the users page.
	resp := w.adminPost(t, c, "/admin/users/me/unadmin", nil)
	require.Equal(t, http.StatusConflict, resp.StatusCode)
	require.Contains(t, readBody(t, resp), `role="alert"`)
	u, _ := w.userInfo(t, "me")
	require.True(t, u.Admin)
}

func TestRemoveEndpoint(t *testing.T) {
	w := newWebEnv(t)
	_, err := w.db.TouchEndpoint(context.Background(), w.userID(t, "pete"), "cli.laptop")
	require.NoError(t, err)
	c := w.login(t, "me")

	resp := w.send(t, http.MethodGet, "/admin/users/pete/confirm?action=endpoint&endpoint=cli.laptop", nil, c)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	body := readBody(t, resp)
	require.Contains(t, pageText(body), "Remove endpoint cli.laptop of pete?")
	require.Contains(t, body, `action="/admin/users/pete/endpoints/cli.laptop/remove"`)

	requireDone(t, w.adminPost(t, c, "/admin/users/pete/endpoints/cli.laptop/remove", nil), "endpoint")
	u, _ := w.userInfo(t, "pete")
	require.Empty(t, u.Endpoints)

	resp = w.adminPost(t, c, "/admin/users/pete/endpoints/cli.laptop/remove", nil)
	require.Equal(t, http.StatusNotFound, resp.StatusCode)
	require.Contains(t, readBody(t, resp), "endpoint cli.laptop of user pete")
}

func TestManagerCannotUseUsers(t *testing.T) {
	w := newWebEnv(t)
	w.makeManager(t, "ops", "jack")
	c := w.login(t, "jack")

	for _, path := range []string{"/admin/users", "/admin/users/pete/confirm?action=delete"} {
		resp := w.send(t, http.MethodGet, path, nil, c)
		require.Equal(t, http.StatusForbidden, resp.StatusCode, path)
		requireWebHeaders(t, resp)
		body := readBody(t, resp)
		require.Contains(t, body, "Administrator rights required")
		require.NotContains(t, body, `href="/admin/users"`)
	}
	for _, path := range []string{"/admin/users/pete/delete", "/admin/users/pete/admin", "/admin/users/pete/token"} {
		resp := w.adminPost(t, c, path, nil)
		require.Equal(t, http.StatusForbidden, resp.StatusCode, path)
		require.Nil(t, tokenRE.FindStringSubmatch(readBody(t, resp)))
	}
	resp := w.adminPost(t, c, "/admin/users", url.Values{"name": {"sam"}})
	require.Equal(t, http.StatusForbidden, resp.StatusCode)

	u, ok := w.userInfo(t, "pete")
	require.True(t, ok)
	require.False(t, u.Admin)
	_, ok = w.userInfo(t, "sam")
	require.False(t, ok)
	_, err := w.db.UserByToken(context.Background(), w.tokens["pete"])
	require.NoError(t, err)
}

func TestUserActionsWriteAudit(t *testing.T) {
	w := newWebEnv(t)
	ctx := context.Background()
	_, err := w.db.TouchEndpoint(ctx, w.userID(t, "pete"), "cli.laptop")
	require.NoError(t, err)
	c := w.login(t, "me")

	actions := []struct {
		path   string
		form   url.Values
		action string
		target string
	}{
		{"/admin/users", url.Values{"name": {"sam"}}, "user.create", "sam"},
		{"/admin/users/sam/token", nil, "user.token", "sam"},
		{"/admin/users/sam/admin", nil, "user.admin", "sam"},
		{"/admin/users/sam/unadmin", nil, "user.unadmin", "sam"},
		{"/admin/users/sam/disable", nil, "user.disable", "sam"},
		{"/admin/users/sam/enable", nil, "user.enable", "sam"},
		{"/admin/users/pete/endpoints/cli.laptop/remove", nil, "user.endpoint_remove", "pete"},
		{"/admin/users/sam/delete", nil, "user.delete", "sam"},
	}
	for _, a := range actions {
		before, err := w.db.Audit(ctx, 1000)
		require.NoError(t, err)
		resp := w.adminPost(t, c, a.path, a.form)
		require.Less(t, resp.StatusCode, 400, a.path)
		after, err := w.db.Audit(ctx, 1000)
		require.NoError(t, err)
		require.Len(t, after, len(before)+1, a.path)
		require.Equal(t, "me", after[0].Actor, a.path)
		require.Equal(t, a.target, after[0].Target, a.path)
		require.Equal(t, a.action, after[0].Action, a.path)
	}
}
