package server

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/shidoh/tamx/internal/store"
)

//go:embed web/templates/*.html web/static/admin.css
var webFS embed.FS

const (
	// adminPrefix is where the admin web UI is mounted when admin_ui is on.
	adminPrefix = "/admin/"
	// layoutName is the template every page is rendered inside.
	layoutName   = "layout"
	templatesDir = "web/templates"
	cssPath      = "web/static/admin.css"
	contentHTML  = "text/html; charset=utf-8"
	contentCSS   = "text/css; charset=utf-8"
)

// webSecurityHeaders go on every /admin/ answer.
var webSecurityHeaders = map[string]string{
	"Content-Security-Policy": "default-src 'none'; style-src 'self'; img-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'",
	"X-Frame-Options":         "DENY",
	"X-Content-Type-Options":  "nosniff",
	"Referrer-Policy":         "same-origin",
	"Cache-Control":           "no-store",
}

// pageData is what the layout and every page template render from.
type pageData struct {
	Title, Tab, CSRF, Notice, Error string
	User                            string // signed-in name, "" on login page
	IsAdmin                         bool   // shows Users and Audit tabs
	InsecureHTTP                    bool   // shows the HTTP warning bar
	Body                            any    // page-specific data
}

// signedInPage is the pageData of a page shown to the signed-in u.
func signedInPage(u store.User, sess session, title, tab string) pageData {
	return pageData{Title: title, Tab: tab, CSRF: sess.CSRF, User: u.Name, IsAdmin: isAdmin(u)}
}

// webHeaders sets the admin UI security headers before next answers.
func webHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		for k, v := range webSecurityHeaders {
			h.Set(k, v)
		}
		next.ServeHTTP(w, r)
	})
}

// isHTTPS reports whether the browser reached us over HTTPS, directly or through a proxy. A
// chain of proxies lists one scheme each in X-Forwarded-Proto; the first is the browser's.
func isHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	first, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Proto"), ",")
	return strings.EqualFold(strings.TrimSpace(first), "https")
}

// webMux holds the admin UI routes; paths not registered here answer the mux's plain 404.
func (s *server) webMux() *http.ServeMux {
	mux := http.NewServeMux()
	css, err := webFS.ReadFile(cssPath)
	if err != nil {
		panic(fmt.Sprintf("admin web: %v", err)) // embedded at build time; cannot happen
	}
	mux.HandleFunc("GET "+adminPrefix+"static/admin.css", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentCSS)
		_, _ = w.Write(css)
	})
	s.webRoutes(mux)
	return mux
}

// mustParsePages parses the embedded templates: the layout alone under layoutName, and every
// other file as a page inside its own copy of the layout, keyed by file name without ".html".
// The templates are part of the binary, so a broken one is a programming error.
func mustParsePages() map[string]*template.Template {
	pages, err := parsePages(webFS)
	if err != nil {
		panic(fmt.Sprintf("admin web templates: %v", err))
	}
	return pages
}

func parsePages(fsys fs.FS) (map[string]*template.Template, error) {
	layout, err := template.ParseFS(fsys, path.Join(templatesDir, layoutName+".html"))
	if err != nil {
		return nil, err
	}
	files, err := fs.Glob(fsys, path.Join(templatesDir, "*.html"))
	if err != nil {
		return nil, err
	}
	pages := map[string]*template.Template{layoutName: layout}
	for _, f := range files {
		name := strings.TrimSuffix(path.Base(f), ".html")
		if name == layoutName {
			continue
		}
		clone, err := layout.Clone()
		if err != nil {
			return nil, err
		}
		if pages[name], err = clone.ParseFS(fsys, f); err != nil {
			return nil, err
		}
	}
	return pages, nil
}

// render writes page tmpl inside the layout with status. The page is rendered into a buffer
// first so a template failure answers 500 instead of half a page.
func (s *server) render(w http.ResponseWriter, r *http.Request, status int, tmpl string, d pageData) {
	page, ok := s.pages[tmpl]
	if !ok {
		s.log.Error("admin web: no such template", "template", tmpl)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	d.InsecureHTTP = !isHTTPS(r)
	var buf bytes.Buffer
	if err := page.ExecuteTemplate(&buf, layoutName, d); err != nil {
		s.log.Error("admin web: render", "template", tmpl, "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", contentHTML)
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}
