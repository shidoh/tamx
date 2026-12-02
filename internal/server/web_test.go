package server

import (
	"crypto/tls"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// adminUIOn turns the admin web UI on for newEnvCfg.
func adminUIOn(c *Config) { c.AdminUI = true }

func TestAdminUIOffIs404(t *testing.T) {
	e := newEnv(t)
	for _, path := range []string{"/admin/", "/admin/login", "/admin/static/admin.css"} {
		t.Run(path, func(t *testing.T) {
			resp := e.do(t, "", http.MethodGet, path, nil)
			requireError(t, resp, http.StatusNotFound, "not_found")
			require.Empty(t, resp.Header.Get("Content-Security-Policy"))
		})
	}
}

// requireWebHeaders checks every header the Global Constraints demand on an /admin/ answer.
func requireWebHeaders(t *testing.T, resp *http.Response) {
	t.Helper()
	want := map[string]string{
		"Content-Security-Policy": "default-src 'none'; style-src 'self'; img-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'",
		"X-Frame-Options":         "DENY",
		"X-Content-Type-Options":  "nosniff",
		"Referrer-Policy":         "same-origin",
		"Cache-Control":           "no-store",
	}
	for k, v := range want {
		require.Equal(t, v, resp.Header.Get(k), k)
	}
}

func TestAdminUIHeaders(t *testing.T) {
	e := newEnvCfg(t, adminUIOn)
	resp := e.do(t, "", http.MethodGet, "/admin/static/admin.css", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, "text/css; charset=utf-8", resp.Header.Get("Content-Type"))
	requireWebHeaders(t, resp)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Contains(t, string(body), "#7ee787")

	// An unknown path under /admin/ carries the headers too.
	resp = e.do(t, "", http.MethodGet, "/admin/no-such-page", nil)
	require.Equal(t, http.StatusNotFound, resp.StatusCode)
	requireWebHeaders(t, resp)

	// The API keeps answering as before.
	resp = e.do(t, "me", http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Empty(t, resp.Header.Get("Content-Security-Policy"))
}

func TestConfigAdminUIDefaultsOff(t *testing.T) {
	base := "listen = \":9\"\ndata_dir = \"/d\"\nteam = \"acme\"\n"
	p := filepath.Join(t.TempDir(), "server.toml")
	require.NoError(t, writeFile(p, base))
	cfg, err := LoadConfig(p)
	require.NoError(t, err)
	require.False(t, cfg.AdminUI)

	require.NoError(t, writeFile(p, base+"admin_ui = true\n"))
	cfg, err = LoadConfig(p)
	require.NoError(t, err)
	require.True(t, cfg.AdminUI)
}

func TestIsHTTPS(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/admin/", nil)
	require.False(t, isHTTPS(r))
	r.Header.Set("X-Forwarded-Proto", "https")
	require.True(t, isHTTPS(r))
	r.Header.Set("X-Forwarded-Proto", "http")
	require.False(t, isHTTPS(r))
	// A chain of proxies lists one scheme each; the first is what the browser used.
	for v, want := range map[string]bool{
		"https, http": true, " HTTPS ,http": true, "http, https": false, "": false, "httpsx": false,
	} {
		r.Header.Set("X-Forwarded-Proto", v)
		require.Equal(t, want, isHTTPS(r), v)
	}
	r = httptest.NewRequest(http.MethodGet, "/admin/", nil)
	r.TLS = &tls.ConnectionState{}
	require.True(t, isHTTPS(r))
}

// renderPage renders a throwaway page built on the real layout and returns the answer.
func renderPage(t *testing.T, r *http.Request, d pageData) *httptest.ResponseRecorder {
	t.Helper()
	s := &server{cfg: Config{AdminUI: true}, log: slog.New(slog.DiscardHandler)}
	s.pages = mustParsePages()
	page := template.Must(template.Must(s.pages[layoutName].Clone()).Parse(`{{define "page"}}<p class="body">{{.Body}}</p>{{end}}`))
	s.pages["test"] = page
	w := httptest.NewRecorder()
	s.render(w, r, http.StatusTeapot, "test", d)
	return w
}

func TestRenderLayoutForAdmin(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/admin/users", nil)
	w := renderPage(t, r, pageData{
		Title: "Users", Tab: "users", CSRF: "csrf-value", User: "sam", IsAdmin: true,
		Notice: "Saved", Error: "Nope", Body: "<script>alert(1)</script>",
	})
	require.Equal(t, http.StatusTeapot, w.Code)
	require.Equal(t, "text/html; charset=utf-8", w.Header().Get("Content-Type"))
	html := w.Body.String()
	require.Contains(t, html, `<title>Users · tamx admin</title>`)
	require.Contains(t, html, `href="/admin/static/admin.css"`)
	require.Contains(t, html, `<a class="on" href="/admin/users">users</a>`)
	require.Contains(t, html, `<a href="/admin/groups">groups</a>`)
	require.Contains(t, html, `<a href="/admin/audit">audit</a>`)
	require.Contains(t, html, `sam · admin`)
	require.Contains(t, html, `<form method="post" action="/admin/logout"`)
	require.Contains(t, html, `<input type="hidden" name="csrf" value="csrf-value">`)
	require.Contains(t, html, `! served over http — the token travels unencrypted`)
	require.Contains(t, html, "Saved")
	require.Contains(t, html, "Nope")
	require.Contains(t, html, "&lt;script&gt;alert(1)&lt;/script&gt;")
	require.NotContains(t, html, "<script>")
	require.NotContains(t, html, "style=")
}

func TestRenderLayoutForManagerOverHTTPS(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/admin/groups", nil)
	r.Header.Set("X-Forwarded-Proto", "https")
	w := renderPage(t, r, pageData{Title: "Groups", Tab: "groups", CSRF: "c", User: "jack"})
	html := w.Body.String()
	require.Contains(t, html, `<a class="on" href="/admin/groups">groups</a>`)
	require.NotContains(t, html, "/admin/users")
	require.NotContains(t, html, "/admin/audit")
	require.Contains(t, html, "jack · manager")
	require.NotContains(t, html, "served over http")
}

func TestRenderLayoutSignedOut(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/admin/login", nil)
	w := renderPage(t, r, pageData{Title: "Sign in"})
	html := w.Body.String()
	require.Contains(t, html, "tamx admin")
	require.NotContains(t, html, "/admin/logout")
	require.NotContains(t, html, "/admin/groups")
	require.True(t, strings.Contains(html, "served over http"))
}
