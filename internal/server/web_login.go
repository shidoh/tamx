package server

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/shidoh/tamx/internal/store"
)

const (
	sessionCookieName = "tamx_admin"
	loginPath         = adminPrefix + "login"
	// loginDelay slows every failed sign-in so tokens cannot be guessed quickly.
	loginDelay = time.Second
	// webMaxForm caps an admin form body; the forms hold a few short fields.
	webMaxForm = 64 << 10

	msgInvalidToken = "Invalid token"
	msgNoRole       = "Nothing to administer here: you are not an administrator or a group manager"
	msgInactive     = "Signed out: your account is no longer active"
	msgRotated      = "Signed out: your token was replaced"
	msgForbidden    = "Forbidden: this request did not come from a form of this site"
	msgInternal     = "Internal error"
)

// loginNotices are the notices a redirect to the login page may name by key; the text never
// travels in the URL, so a link cannot put words on the sign-in page.
var loginNotices = map[string]string{
	"inactive": msgInactive,
	"norole":   msgNoRole,
	"rotated":  msgRotated,
}

// webHandler serves a signed-in administrator or group manager.
type webHandler func(w http.ResponseWriter, r *http.Request, u store.User, sess session)

// sleepCtx waits d or until ctx ends.
func sleepCtx(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
	case <-ctx.Done():
	}
}

// webRoutes registers sign-in, sign-out and the landing page on the admin mux.
func (s *server) webRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+loginPath, s.handleLoginForm)
	mux.HandleFunc("POST "+loginPath, s.handleLogin)
	mux.HandleFunc("POST "+adminPrefix+"logout", s.web(s.handleLogout))
	mux.HandleFunc("GET "+adminPrefix+"{$}", s.web(handleLanding))
	s.webUserRoutes(mux)
	s.webGroupRoutes(mux)
	s.webAuditRoutes(mux)
}

// web resolves the session cookie to a user who still administers something and still has the
// token the session was opened with, checks that a state-changing request came from our own form, names
// the user in the request log and calls h. Rights are looked up on every request, never kept in
// the session.
func (s *server) web(h webHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookieName)
		if err != nil {
			http.Redirect(w, r, loginPath, http.StatusSeeOther)
			return
		}
		sess, ok := s.sessions.get(c.Value)
		if !ok {
			expireSessionCookie(w, r)
			http.Redirect(w, r, loginPath, http.StatusSeeOther)
			return
		}
		u, err := s.st.UserByID(r.Context(), sess.UserID)
		if errors.Is(err, store.ErrNotFound) {
			s.signOut(w, r, sess, "inactive")
			return
		}
		if err != nil {
			s.webFail(w, r, err)
			return
		}
		setLogUser(r, u.Name)
		if subtle.ConstantTimeCompare([]byte(u.TokenStamp), []byte(sess.TokenStamp)) != 1 {
			s.signOut(w, r, sess, "rotated")
			return
		}
		gs, err := s.st.Groups(r.Context())
		if err != nil {
			s.webFail(w, r, err)
			return
		}
		if !hasAdminRole(u, gs) {
			s.signOut(w, r, sess, "norole")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !validPost(w, r, sess) {
			http.Error(w, msgForbidden, http.StatusForbidden)
			return
		}
		h(w, r, u, sess)
	}
}

// validPost says whether a state-changing request came from our own page: same origin when the
// browser says, and the session's CSRF token in the form.
func validPost(w http.ResponseWriter, r *http.Request, sess session) bool {
	if !sameOrigin(r) {
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, webMaxForm)
	got := r.PostFormValue("csrf")
	return got != "" && subtle.ConstantTimeCompare([]byte(got), []byte(sess.CSRF)) == 1
}

// sameOrigin checks Origin, else Referer, against our own scheme and host. Our pages send
// Referrer-Policy: same-origin, so browsers post our forms with the real Origin; any other
// value, "null" included (a no-referrer page or a sandboxed frame), is refused. With neither
// header the request is allowed (old browsers); the CSRF token is still required for a session.
func sameOrigin(r *http.Request) bool {
	self := requestOrigin(r)
	if o := r.Header.Get("Origin"); o != "" {
		return o == self
	}
	if ref := r.Header.Get("Referer"); ref != "" {
		u, err := url.Parse(ref)
		return err == nil && u.Scheme+"://"+u.Host == self
	}
	return true
}

// requestOrigin is scheme://host as the browser reached us.
func requestOrigin(r *http.Request) string {
	if isHTTPS(r) {
		return "https://" + r.Host
	}
	return "http://" + r.Host
}

// signOut drops sess, expires the cookie and sends the browser to the login page with notice.
func (s *server) signOut(w http.ResponseWriter, r *http.Request, sess session, notice string) {
	s.sessions.drop(sess.ID)
	expireSessionCookie(w, r)
	to := loginPath
	if notice != "" {
		to += "?notice=" + url.QueryEscape(notice)
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, id string) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName, Value: id, Path: adminPrefix,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: isHTTPS(r),
	})
}

func expireSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName, Value: "", Path: adminPrefix, MaxAge: -1,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: isHTTPS(r),
	})
}

// webFail logs an unexpected error and answers a plain 500 page.
func (s *server) webFail(w http.ResponseWriter, r *http.Request, err error) {
	s.log.Error("admin web: internal error", "path", r.URL.Path, "err", err)
	http.Error(w, msgInternal, http.StatusInternalServerError)
}

func (s *server) handleLoginForm(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, "login", pageData{Title: "Sign in", Notice: loginNotices[r.URL.Query().Get("notice")]})
}

// handleLogin signs in with a token. A wrong token answers after loginDelay; a valid token of a
// user with nothing to administer makes no session. The token is never written anywhere.
func (s *server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		http.Error(w, msgForbidden, http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, webMaxForm)
	var (
		u   store.User
		err = store.ErrUnauthorized
	)
	if token := strings.TrimSpace(r.PostFormValue("token")); token != "" {
		u, err = s.st.UserByToken(r.Context(), token)
	}
	if errors.Is(err, store.ErrUnauthorized) {
		s.sleep(r.Context(), loginDelay)
		s.render(w, r, http.StatusUnauthorized, "login", pageData{Title: "Sign in", Error: msgInvalidToken})
		return
	}
	if err != nil {
		s.webFail(w, r, err)
		return
	}
	setLogUser(r, u.Name)
	gs, err := s.st.Groups(r.Context())
	if err != nil {
		s.webFail(w, r, err)
		return
	}
	if !hasAdminRole(u, gs) {
		s.render(w, r, http.StatusForbidden, "login", pageData{Title: "Sign in", Error: msgNoRole})
		return
	}
	if old, err := r.Cookie(sessionCookieName); err == nil {
		s.sessions.drop(old.Value)
	}
	sess := s.sessions.create(u.ID, u.TokenStamp)
	setSessionCookie(w, r, sess.ID)
	http.Redirect(w, r, adminPrefix, http.StatusSeeOther)
}

func (s *server) handleLogout(w http.ResponseWriter, r *http.Request, _ store.User, sess session) {
	s.signOut(w, r, sess, "")
}

// handleLanding sends an administrator to users and a group manager to groups.
func handleLanding(w http.ResponseWriter, r *http.Request, u store.User, _ session) {
	to := adminPrefix + "groups"
	if isAdmin(u) {
		to = adminPrefix + "users"
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}
