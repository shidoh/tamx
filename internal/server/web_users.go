package server

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/shidoh/tamx/internal/store"
)

const (
	usersPath    = adminPrefix + "users"
	usersTab     = "users"
	msgAdminOnly = "Administrator rights required"
	// doneParam names the notice a redirect back to the users page shows.
	doneParam = "done"
)

// userNotices are the notices a redirect to the users page may name by key; the text never
// travels in the URL, so a link cannot put words on the page.
var userNotices = map[string]string{
	"deleted":  "User deleted",
	"admin":    "Administrator rights granted",
	"unadmin":  "Administrator rights removed",
	"disabled": "User disabled",
	"enabled":  "User enabled",
	"endpoint": "Endpoint removed",
}

// confirmButtons are the actions a confirm page may ask about, with the label of their button;
// danger marks those that take something away for good.
var confirmButtons = map[string]struct {
	label  string
	danger bool
}{
	"token":    {"issue new token", false},
	"delete":   {"delete user", true},
	"admin":    {"make administrator", false},
	"unadmin":  {"remove rights", false},
	"endpoint": {"remove endpoint", true},
}

// userChangeFunc changes the user name on behalf of actor.
type userChangeFunc func(ctx context.Context, actor int64, name string) error

type usersBody struct{ Users []userRow }

type userRow struct {
	Name, Path      string // Path is Name escaped for a URL path
	Admin, Disabled bool
	Endpoints       []string
}

type confirmBody struct {
	Action, Name, Endpoint string
	Post                   string // the action the form posts to
	Cancel                 string // the page cancel goes back to
	Button                 string
	Danger                 bool
}

type tokenBody struct {
	Name, Token string
	Rotated     bool // the token replaces one that stops working
}

// webUserRoutes registers the users pages; all of them are for administrators only.
func (s *server) webUserRoutes(mux *http.ServeMux) {
	admin := func(h webHandler) http.HandlerFunc { return s.web(s.webAdmin(h)) }
	mux.HandleFunc("GET "+usersPath, admin(s.handleUsers))
	mux.HandleFunc("POST "+usersPath, admin(s.handleWebCreateUser))
	mux.HandleFunc("GET "+usersPath+"/{name}/confirm", admin(s.handleUserConfirm))
	mux.HandleFunc("POST "+usersPath+"/{name}/token", admin(s.handleWebRotateToken))
	changes := map[string]struct {
		notice string
		change userChangeFunc
	}{
		"delete": {"deleted", func(ctx context.Context, actor int64, name string) error {
			return s.st.DeleteUser(ctx, actor, name)
		}},
		"admin": {"admin", func(ctx context.Context, actor int64, name string) error {
			return s.st.SetAdmin(ctx, actor, name, true)
		}},
		"unadmin": {"unadmin", func(ctx context.Context, actor int64, name string) error {
			return s.st.SetAdmin(ctx, actor, name, false)
		}},
		"disable": {"disabled", func(ctx context.Context, actor int64, name string) error {
			return s.st.SetDisabled(ctx, actor, name, true)
		}},
		"enable": {"enabled", func(ctx context.Context, actor int64, name string) error {
			return s.st.SetDisabled(ctx, actor, name, false)
		}},
	}
	for verb, c := range changes {
		mux.HandleFunc("POST "+usersPath+"/{name}/"+verb, admin(s.webUserChange(c.notice, c.change)))
	}
	mux.HandleFunc("POST "+usersPath+"/{name}/endpoints/{endpoint}/remove", admin(s.handleWebRemoveEndpoint))
}

// webAdmin lets only administrators through; anyone else gets a 403 page.
func (s *server) webAdmin(h webHandler) webHandler {
	return func(w http.ResponseWriter, r *http.Request, u store.User, sess session) {
		if !isAdmin(u) {
			d := signedInPage(u, sess, "Forbidden", "")
			d.Error = msgAdminOnly
			s.render(w, r, http.StatusForbidden, layoutName, d)
			return
		}
		h(w, r, u, sess)
	}
}

func (s *server) handleUsers(w http.ResponseWriter, r *http.Request, u store.User, sess session) {
	s.usersPage(w, r, u, sess, http.StatusOK, userNotices[r.URL.Query().Get(doneParam)], "")
}

// usersPage renders the users list with status and a notice or an error.
func (s *server) usersPage(w http.ResponseWriter, r *http.Request, u store.User, sess session, status int, notice, errText string) {
	users, err := s.st.ListUsers(r.Context())
	if err != nil {
		s.webFail(w, r, err)
		return
	}
	rows := make([]userRow, len(users))
	for i, ui := range users {
		eps := make([]string, len(ui.Endpoints))
		for j, e := range ui.Endpoints {
			eps[j] = e.Name
		}
		rows[i] = userRow{Name: ui.Name, Path: url.PathEscape(ui.Name), Admin: ui.Admin, Disabled: ui.Disabled, Endpoints: eps}
	}
	d := signedInPage(u, sess, "Users", usersTab)
	d.Notice, d.Error, d.Body = notice, errText, usersBody{Users: rows}
	s.render(w, r, status, "users", d)
}

// userFail shows a store error on the users page; an unexpected one is a plain 500.
func (s *server) userFail(w http.ResponseWriter, r *http.Request, u store.User, sess session, err error) {
	e, ok := classifyError(err)
	if !ok {
		s.webFail(w, r, err)
		return
	}
	s.usersPage(w, r, u, sess, e.status, "", e.text())
}

func (s *server) handleWebCreateUser(w http.ResponseWriter, r *http.Request, u store.User, sess session) {
	name := strings.TrimSpace(r.PostFormValue("name"))
	token, err := s.st.CreateUser(r.Context(), u.ID, name, r.PostFormValue("admin") != "")
	if err != nil {
		s.userFail(w, r, u, sess, err)
		return
	}
	s.tokenPage(w, r, u, sess, tokenBody{Name: name, Token: token})
}

func (s *server) handleWebRotateToken(w http.ResponseWriter, r *http.Request, u store.User, sess session) {
	name := r.PathValue("name")
	token, err := s.st.RotateToken(r.Context(), u.ID, name)
	if err != nil {
		s.userFail(w, r, u, sess, err)
		return
	}
	s.tokenPage(w, r, u, sess, tokenBody{Name: name, Token: token, Rotated: true})
}

// tokenPage shows a new token once, straight from the POST that made it: no redirect carries
// it, and the answer is no-store like every admin page.
func (s *server) tokenPage(w http.ResponseWriter, r *http.Request, u store.User, sess session, b tokenBody) {
	d := signedInPage(u, sess, "New token", usersTab)
	d.Body = b
	s.render(w, r, http.StatusOK, "token", d)
}

// webUserChange applies change to the user named in the path.
func (s *server) webUserChange(notice string, change userChangeFunc) webHandler {
	return func(w http.ResponseWriter, r *http.Request, u store.User, sess session) {
		s.userDone(w, r, u, sess, notice, change(r.Context(), u.ID, r.PathValue("name")))
	}
}

func (s *server) handleWebRemoveEndpoint(w http.ResponseWriter, r *http.Request, u store.User, sess session) {
	err := s.st.RemoveEndpoint(r.Context(), u.ID, r.PathValue("name"), r.PathValue("endpoint"))
	s.userDone(w, r, u, sess, "endpoint", err)
}

// userDone ends a change: back to the users page with notice, or the error shown there.
func (s *server) userDone(w http.ResponseWriter, r *http.Request, u store.User, sess session, notice string, err error) {
	if err != nil {
		s.userFail(w, r, u, sess, err)
		return
	}
	http.Redirect(w, r, usersPath+"?"+doneParam+"="+notice, http.StatusSeeOther)
}

// handleUserConfirm asks before an action; it changes nothing, its form posts the action.
func (s *server) handleUserConfirm(w http.ResponseWriter, r *http.Request, u store.User, sess session) {
	name, action := r.PathValue("name"), r.URL.Query().Get("action")
	endpoint := r.URL.Query().Get("endpoint")
	btn, ok := confirmButtons[action]
	d := signedInPage(u, sess, "Confirm", usersTab)
	if !ok || (action == "endpoint" && endpoint == "") {
		d.Error = "Unknown action"
		s.render(w, r, http.StatusBadRequest, layoutName, d)
		return
	}
	post := usersPath + "/" + url.PathEscape(name) + "/" + action
	if action == "endpoint" {
		post = usersPath + "/" + url.PathEscape(name) + "/endpoints/" + url.PathEscape(endpoint) + "/remove"
	}
	d.Body = confirmBody{Action: action, Name: name, Endpoint: endpoint, Post: post, Cancel: usersPath,
		Button: btn.label, Danger: btn.danger}
	s.render(w, r, http.StatusOK, "confirm", d)
}
