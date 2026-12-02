package server

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// syncBuffer is a log sink safe to read while the server writes to it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// webEnv is an env with the admin UI on, a captured server log, a recorded login delay and a
// settable session clock.
type webEnv struct {
	*env
	s     *server
	srv   *httptest.Server
	logs  *syncBuffer
	clock *fakeClock

	mu    sync.Mutex
	slept []time.Duration
}

func newWebEnv(t *testing.T) *webEnv {
	t.Helper()
	e := newEnvCfg(t, adminUIOn)
	logs := &syncBuffer{}
	log, err := NewLogger("text", logs)
	require.NoError(t, err)
	w := &webEnv{env: e, logs: logs, clock: newFakeClock()}
	w.s = newServer(e.cfg, e.db, e.blobs, log, nil)
	w.s.sessions = newSessionStore(w.clock.now)
	w.s.sleep = func(_ context.Context, d time.Duration) {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.slept = append(w.slept, d)
	}
	w.srv = httptest.NewServer(w.s.handler())
	t.Cleanup(w.srv.Close)
	return w
}

func (w *webEnv) sleeps() []time.Duration {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]time.Duration(nil), w.slept...)
}

// send makes one request without following redirects; form, when not nil, is the POST body.
func (w *webEnv) send(t *testing.T, method, path string, form url.Values, c *http.Cookie, hdr ...string) *http.Response {
	t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequest(method, w.srv.URL+path, body)
	require.NoError(t, err)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if c != nil {
		req.AddCookie(c)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

// login signs user in with his token and returns the session cookie.
func (w *webEnv) login(t *testing.T, user string, hdr ...string) *http.Cookie {
	t.Helper()
	resp := w.send(t, http.MethodPost, "/admin/login", url.Values{"token": {w.tokens[user]}}, nil, hdr...)
	require.Equal(t, http.StatusSeeOther, resp.StatusCode)
	require.Equal(t, "/admin/", resp.Header.Get("Location"))
	c := sessionCookie(resp)
	require.NotNil(t, c, "login sets the session cookie")
	return c
}

// csrfOf returns the CSRF token of the session behind c.
func (w *webEnv) csrfOf(t *testing.T, c *http.Cookie) string {
	t.Helper()
	sess, ok := w.s.sessions.get(c.Value)
	require.True(t, ok)
	return sess.CSRF
}

// makeManager makes user a manager of a new group g.
func (w *webEnv) makeManager(t *testing.T, g, user string) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, w.db.CreateGroup(ctx, 0, g))
	require.NoError(t, w.db.AddManager(ctx, 0, g, user))
}

func sessionCookie(resp *http.Response) *http.Cookie {
	for _, c := range resp.Cookies() {
		if c.Name == sessionCookieName {
			return c
		}
	}
	return nil
}

func readBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	b, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return string(b)
}

// requireSignedIn checks that c still opens the admin UI.
func (w *webEnv) requireSignedIn(t *testing.T, c *http.Cookie) {
	t.Helper()
	resp := w.send(t, http.MethodGet, "/admin/", nil, c)
	require.Equal(t, http.StatusSeeOther, resp.StatusCode)
	require.NotContains(t, resp.Header.Get("Location"), "/admin/login")
}

func TestLoginPageForm(t *testing.T) {
	w := newWebEnv(t)
	resp := w.send(t, http.MethodGet, "/admin/login", nil, nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	requireWebHeaders(t, resp)
	html := readBody(t, resp)
	require.Contains(t, html, `<form method="post" action="/admin/login"`)
	require.Contains(t, html, `name="token" type="password" autocomplete="off"`)
	require.NotContains(t, html, "/admin/logout")
}

func TestLoginSetsSessionCookie(t *testing.T) {
	w := newWebEnv(t)
	resp := w.send(t, http.MethodPost, "/admin/login", url.Values{"token": {w.tokens["me"]}}, nil)
	require.Equal(t, http.StatusSeeOther, resp.StatusCode)
	require.Equal(t, "/admin/", resp.Header.Get("Location"))
	requireWebHeaders(t, resp)
	c := sessionCookie(resp)
	require.NotNil(t, c)
	require.True(t, c.HttpOnly)
	require.Equal(t, http.SameSiteLaxMode, c.SameSite)
	require.Equal(t, "/admin/", c.Path)
	require.False(t, c.Secure, "plain HTTP: no Secure")
	_, ok := w.s.sessions.get(c.Value)
	require.True(t, ok, "the cookie names a live session")

	secure := w.login(t, "me", "X-Forwarded-Proto", "https")
	require.True(t, secure.Secure, "HTTPS behind a proxy: Secure")

	// The session opens the UI: an administrator lands on users.
	resp = w.send(t, http.MethodGet, "/admin/", nil, c)
	require.Equal(t, http.StatusSeeOther, resp.StatusCode)
	require.Equal(t, "/admin/users", resp.Header.Get("Location"))
	require.Contains(t, w.logs.String(), "path=/admin/ status=303")
	require.Contains(t, w.logs.String(), "user=me")
}

func TestLoginWrongTokenDelaysAndRefuses(t *testing.T) {
	w := newWebEnv(t)
	for _, tok := range []string{"bogus", ""} {
		resp := w.send(t, http.MethodPost, "/admin/login", url.Values{"token": {tok}}, nil)
		require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		require.Nil(t, sessionCookie(resp))
		html := readBody(t, resp)
		require.Contains(t, html, "Invalid token")
		require.Contains(t, html, `name="token"`)
	}
	require.Equal(t, []time.Duration{time.Second, time.Second}, w.sleeps())

	// A disabled user's token is just as invalid.
	require.NoError(t, w.db.SetDisabled(context.Background(), 0, "jack", true))
	resp := w.send(t, http.MethodPost, "/admin/login", url.Values{"token": {w.tokens["jack"]}}, nil)
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	require.Contains(t, readBody(t, resp), "Invalid token")
	require.Len(t, w.sleeps(), 3)
}

func TestLoginPlainUserRefused(t *testing.T) {
	w := newWebEnv(t)
	resp := w.send(t, http.MethodPost, "/admin/login", url.Values{"token": {w.tokens["jack"]}}, nil)
	require.Equal(t, http.StatusForbidden, resp.StatusCode)
	require.Nil(t, sessionCookie(resp))
	require.Contains(t, readBody(t, resp), "Nothing to administer here: you are not an administrator or a group manager")
	require.Empty(t, w.sleeps(), "a valid token is not delayed")
	require.Zero(t, w.s.sessions.len())
}

func TestLoginManagerAllowed(t *testing.T) {
	w := newWebEnv(t)
	w.makeManager(t, "ops", "jack")
	c := w.login(t, "jack")
	resp := w.send(t, http.MethodGet, "/admin/", nil, c)
	require.Equal(t, http.StatusSeeOther, resp.StatusCode)
	require.Equal(t, "/admin/groups", resp.Header.Get("Location"))
}

func TestLoginNeverEchoesToken(t *testing.T) {
	w := newWebEnv(t)
	tok := w.tokens["me"]
	ok := w.send(t, http.MethodPost, "/admin/login", url.Values{"token": {tok}}, nil)
	require.Equal(t, http.StatusSeeOther, ok.StatusCode)
	bad := w.send(t, http.MethodPost, "/admin/login", url.Values{"token": {tok + "x"}}, nil)
	require.Equal(t, http.StatusUnauthorized, bad.StatusCode)
	plain := w.send(t, http.MethodPost, "/admin/login", url.Values{"token": {w.tokens["pete"]}}, nil)
	require.Equal(t, http.StatusForbidden, plain.StatusCode)

	for _, tc := range []struct {
		resp *http.Response
		tok  string
	}{{ok, tok}, {bad, tok + "x"}, {plain, w.tokens["pete"]}} {
		for _, v := range tc.resp.Header.Values("Set-Cookie") {
			require.NotContains(t, v, tc.tok)
		}
		require.NotContains(t, tc.resp.Header.Get("Location"), tc.tok)
		require.NotContains(t, readBody(t, tc.resp), tc.tok)
	}
	logs := w.logs.String()
	require.Contains(t, logs, "path=/admin/login", "the requests were logged")
	require.NotContains(t, logs, tok)
	require.NotContains(t, logs, w.tokens["pete"])
}

func TestPostWithoutCSRFIsRefused(t *testing.T) {
	w := newWebEnv(t)
	c := w.login(t, "me")
	for _, form := range []url.Values{{}, {"csrf": {"forged"}}, {"csrf": {w.csrfOf(t, c) + "x"}}} {
		resp := w.send(t, http.MethodPost, "/admin/logout", form, c)
		require.Equal(t, http.StatusForbidden, resp.StatusCode)
		requireWebHeaders(t, resp)
		require.Nil(t, sessionCookie(resp), "the session cookie is left alone")
		w.requireSignedIn(t, c)
	}
}

func TestPostFromOtherOriginIsRefused(t *testing.T) {
	w := newWebEnv(t)
	c := w.login(t, "me")
	form := url.Values{"csrf": {w.csrfOf(t, c)}}
	for _, hdr := range [][]string{
		{"Origin", "https://evil.example"},
		{"Origin", strings.Replace(w.srv.URL, "http://", "https://", 1)}, // same host, other scheme
		{"Referer", "https://evil.example/admin/users"},
		{"Referer", strings.Replace(w.srv.URL, "http://", "https://", 1) + "/admin/users"}, // same host, other scheme
		{"Origin", "null"}, // forced by a no-referrer page or a sandboxed frame
	} {
		resp := w.send(t, http.MethodPost, "/admin/logout", form, c, hdr...)
		require.Equal(t, http.StatusForbidden, resp.StatusCode, hdr)
		w.requireSignedIn(t, c)
	}

	// Sign-in from another site is refused too, and makes no session.
	resp := w.send(t, http.MethodPost, "/admin/login", url.Values{"token": {w.tokens["me"]}}, nil,
		"Origin", "https://evil.example")
	require.Equal(t, http.StatusForbidden, resp.StatusCode)
	require.Nil(t, sessionCookie(resp))
	require.Equal(t, 1, w.s.sessions.len())
	resp = w.send(t, http.MethodPost, "/admin/login", url.Values{"token": {w.tokens["me"]}}, nil,
		"Origin", "null")
	require.Equal(t, http.StatusForbidden, resp.StatusCode)
	require.Nil(t, sessionCookie(resp))
	require.Equal(t, 1, w.s.sessions.len())

	// Our own origin, our own referer, or none at all: allowed, the CSRF token decides.
	for _, hdr := range [][]string{
		{"Origin", w.srv.URL},
		{"Referer", w.srv.URL + "/admin/users"},
		nil,
	} {
		c := w.login(t, "me")
		resp := w.send(t, http.MethodPost, "/admin/logout", url.Values{"csrf": {w.csrfOf(t, c)}}, c, hdr...)
		require.Equal(t, http.StatusSeeOther, resp.StatusCode, hdr)
	}
}

func TestSessionOfDisabledUserLogsOut(t *testing.T) {
	w := newWebEnv(t)
	ctx := context.Background()
	w.makeManager(t, "ops", "jack")
	c := w.login(t, "jack")
	require.NoError(t, w.db.SetDisabled(ctx, 0, "jack", true))

	resp := w.send(t, http.MethodGet, "/admin/", nil, c)
	require.Equal(t, http.StatusSeeOther, resp.StatusCode)
	loc := resp.Header.Get("Location")
	require.True(t, strings.HasPrefix(loc, "/admin/login"), loc)
	expired := sessionCookie(resp)
	require.NotNil(t, expired)
	require.Negative(t, expired.MaxAge, "the cookie is expired")

	page := w.send(t, http.MethodGet, loc, nil, nil)
	require.Contains(t, readBody(t, page), "Signed out: your account is no longer active")

	// The session is gone for good, even once jack is enabled again.
	require.NoError(t, w.db.SetDisabled(ctx, 0, "jack", false))
	resp = w.send(t, http.MethodGet, "/admin/", nil, c)
	require.Equal(t, http.StatusSeeOther, resp.StatusCode)
	require.Equal(t, "/admin/login", resp.Header.Get("Location"))
}

func TestSessionEndsWhenTokenRotated(t *testing.T) {
	w := newWebEnv(t)
	w.makeManager(t, "ops", "jack")
	c := w.login(t, "jack")
	other := w.login(t, "me")
	// As the API or tamx admin would: straight through the store.
	_, err := w.db.RotateToken(context.Background(), 0, "jack")
	require.NoError(t, err)

	resp := w.send(t, http.MethodGet, "/admin/", nil, c)
	require.Equal(t, http.StatusSeeOther, resp.StatusCode)
	loc := resp.Header.Get("Location")
	require.Equal(t, "/admin/login?notice=rotated", loc)
	require.Negative(t, sessionCookie(resp).MaxAge, "the cookie is expired")
	_, ok := w.s.sessions.get(c.Value)
	require.False(t, ok, "the session is gone")
	page := w.send(t, http.MethodGet, loc, nil, nil)
	require.Contains(t, readBody(t, page), "Signed out: your token was replaced")

	w.requireSignedIn(t, other)
}

func TestOwnTokenRotationSignsOutAfterTokenPage(t *testing.T) {
	w := newWebEnv(t)
	w.makeManager(t, "ops", "jack")
	other := w.login(t, "jack")
	c := w.login(t, "me")

	resp := w.adminPost(t, c, "/admin/users/me/token", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Len(t, tokenRE.FindStringSubmatch(readBody(t, resp)), 2, "the new token is shown")

	resp = w.send(t, http.MethodGet, "/admin/users", nil, c)
	require.Equal(t, http.StatusSeeOther, resp.StatusCode)
	require.Equal(t, "/admin/login?notice=rotated", resp.Header.Get("Location"))
	_, ok := w.s.sessions.get(c.Value)
	require.False(t, ok)

	w.requireSignedIn(t, other)
}

func TestSessionOfUserWithoutRoleLogsOut(t *testing.T) {
	w := newWebEnv(t)
	w.makeManager(t, "ops", "jack")
	c := w.login(t, "jack")
	require.NoError(t, w.db.RemoveManager(context.Background(), 0, "ops", "jack"))

	resp := w.send(t, http.MethodGet, "/admin/", nil, c)
	require.Equal(t, http.StatusSeeOther, resp.StatusCode)
	loc := resp.Header.Get("Location")
	require.Negative(t, sessionCookie(resp).MaxAge)
	page := w.send(t, http.MethodGet, loc, nil, nil)
	require.Contains(t, readBody(t, page), "Nothing to administer here: you are not an administrator or a group manager")
	_, ok := w.s.sessions.get(c.Value)
	require.False(t, ok)
}

func TestSessionExpiryLogsOut(t *testing.T) {
	w := newWebEnv(t)
	c := w.login(t, "me")
	w.clock.advance(sessionIdle + time.Second)
	resp := w.send(t, http.MethodGet, "/admin/", nil, c)
	require.Equal(t, http.StatusSeeOther, resp.StatusCode)
	require.Equal(t, "/admin/login", resp.Header.Get("Location"))
}

func TestNoSessionRedirectsToLogin(t *testing.T) {
	w := newWebEnv(t)
	for _, c := range []*http.Cookie{nil, {Name: sessionCookieName, Value: "made-up"}} {
		resp := w.send(t, http.MethodGet, "/admin/", nil, c)
		require.Equal(t, http.StatusSeeOther, resp.StatusCode)
		require.Equal(t, "/admin/login", resp.Header.Get("Location"))
		requireWebHeaders(t, resp)
	}
	// A forged notice key shows nothing.
	page := readBody(t, w.send(t, http.MethodGet, "/admin/login?notice=pwned", nil, nil))
	require.NotContains(t, page, "pwned")
}

func TestLogout(t *testing.T) {
	w := newWebEnv(t)
	c := w.login(t, "me")
	other := w.login(t, "me")
	resp := w.send(t, http.MethodPost, "/admin/logout", url.Values{"csrf": {w.csrfOf(t, c)}}, c,
		"Origin", w.srv.URL)
	require.Equal(t, http.StatusSeeOther, resp.StatusCode)
	require.Equal(t, "/admin/login", resp.Header.Get("Location"))
	expired := sessionCookie(resp)
	require.NotNil(t, expired)
	require.Negative(t, expired.MaxAge)
	require.Equal(t, "/admin/", expired.Path)

	_, ok := w.s.sessions.get(c.Value)
	require.False(t, ok, "the session is dropped on the server")
	resp = w.send(t, http.MethodGet, "/admin/", nil, c)
	require.Equal(t, "/admin/login", resp.Header.Get("Location"))
	w.requireSignedIn(t, other) // other sessions of the user stay

	// Logout is POST only.
	resp = w.send(t, http.MethodGet, "/admin/logout", nil, other)
	require.Equal(t, http.StatusMethodNotAllowed, resp.StatusCode)
	w.requireSignedIn(t, other)
}

func TestHTTPWarningShownOnlyOverHTTP(t *testing.T) {
	w := newWebEnv(t)
	const warning = "! served over http — the token travels unencrypted"
	require.Contains(t, readBody(t, w.send(t, http.MethodGet, "/admin/login", nil, nil)), warning)
	https := w.send(t, http.MethodGet, "/admin/login", nil, nil, "X-Forwarded-Proto", "https")
	require.NotContains(t, readBody(t, https), warning)
	failed := w.send(t, http.MethodPost, "/admin/login", url.Values{"token": {"bogus"}}, nil)
	require.Contains(t, readBody(t, failed), warning)
}

func TestAdminWithoutSlashRedirectsWithHeaders(t *testing.T) {
	w := newWebEnv(t)
	resp := w.send(t, http.MethodGet, "/admin", nil, nil)
	require.Equal(t, http.StatusSeeOther, resp.StatusCode)
	require.Equal(t, "/admin/", resp.Header.Get("Location"))
	requireWebHeaders(t, resp)

	// With the UI off, /admin is the usual JSON 404.
	off := newEnv(t)
	requireError(t, off.do(t, "", http.MethodGet, "/admin", nil), http.StatusNotFound, "not_found")
}
