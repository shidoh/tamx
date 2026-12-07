package server

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

const (
	groupsPath      = adminPrefix + "groups"
	groupsTab       = "groups"
	msgGroupManager = "Group manager rights required"
	// confirmGroupDelete is the confirm template's action for deleting a group.
	confirmGroupDelete = "group-delete"
)

// groupNotices are the notices a redirect to a groups page may name by key; the text never
// travels in the URL.
var groupNotices = map[string]string{
	"created":   "Group created",
	"deleted":   "Group deleted",
	"opened":    "Group opened",
	"closed":    "Group closed",
	"post":      "Who may write changed",
	"hidden":    "Members hidden from people outside the group",
	"shown":     "Members visible to everyone",
	"member":    "Member added",
	"unmember":  "Member removed",
	"manager":   "Manager added",
	"unmanager": "Manager removed",
}

// groupChangeFunc changes group on behalf of actor; user is the member or manager named, if any.
type groupChangeFunc func(ctx context.Context, actor int64, group, user string) error

type groupsBody struct{ Groups []groupRow }

type groupRow struct {
	Name, Path string // Path is Name escaped for a URL path
	Open       bool
	PostNote   string // who may write, "" for anyone
	Hidden     bool   // members hidden from people outside the group
	Members    int
	Managers   []string
}

type groupBody struct {
	Name, Path        string
	Open              bool
	Post              model.PostMode
	PostNote          string
	PostModes         []postOption
	Hidden            bool
	Managers, Members []nameRow
}

// postOption is a choice of who may write to a group, as the group page offers it.
type postOption struct {
	Mode  model.PostMode
	Label string
}

var postOptions = []postOption{
	{model.PostAnyone, "anyone"},
	{model.PostMembers, "members"},
	{model.PostAnnounce, "only managers"},
}

// nameRow is a user name with its escaped path segment.
type nameRow struct{ Name, Path string }

func nameRows(names []string) []nameRow {
	rows := make([]nameRow, len(names))
	for i, n := range names {
		rows[i] = nameRow{Name: n, Path: url.PathEscape(n)}
	}
	return rows
}

// groupPagePath is the page of group, with notice key when not "".
func groupPagePath(group, notice string) string {
	p := groupsPath + "/" + url.PathEscape(group)
	if notice != "" {
		p += "?" + doneParam + "=" + notice
	}
	return p
}

// webGroupRoutes registers the groups pages: lists and member changes for administrators and
// managers of the group, everything else for administrators only.
func (s *server) webGroupRoutes(mux *http.ServeMux) {
	admin := func(h webHandler) http.HandlerFunc { return s.web(s.webAdmin(h)) }
	g := groupsPath + "/{name}"
	mux.HandleFunc("GET "+groupsPath, s.web(s.handleGroupsPage))
	mux.HandleFunc("POST "+groupsPath, admin(s.handleWebCreateGroup))
	mux.HandleFunc("GET "+g, s.web(s.handleGroupPage))
	mux.HandleFunc("GET "+g+"/confirm", admin(s.handleGroupConfirm))
	mux.HandleFunc("POST "+g+"/delete", admin(s.handleWebDeleteGroup))

	member := func(notice string, change groupChangeFunc) http.HandlerFunc {
		return s.web(s.webGroupChange(notice, change, canManageMembers))
	}
	mux.HandleFunc("POST "+g+"/members", member("member", s.st.AddMember))
	mux.HandleFunc("POST "+g+"/members/{user}/remove", member("unmember", s.st.RemoveMember))

	adminOnly := func(notice string, change groupChangeFunc) http.HandlerFunc {
		return admin(s.webGroupChange(notice, change, func(store.User, store.Group) bool { return true }))
	}
	mux.HandleFunc("POST "+g+"/managers", adminOnly("manager", s.st.AddManager))
	mux.HandleFunc("POST "+g+"/managers/{user}/remove", adminOnly("unmanager", s.st.RemoveManager))
	mux.HandleFunc("POST "+g+"/open", adminOnly("opened", func(ctx context.Context, actor int64, group, _ string) error {
		return s.st.SetGroupOpen(ctx, actor, group, true)
	}))
	mux.HandleFunc("POST "+g+"/close", adminOnly("closed", func(ctx context.Context, actor int64, group, _ string) error {
		return s.st.SetGroupOpen(ctx, actor, group, false)
	}))
	mux.HandleFunc("POST "+g+"/hide-members", adminOnly("hidden", func(ctx context.Context, actor int64, group, _ string) error {
		return s.st.SetGroupMembersHidden(ctx, actor, group, true)
	}))
	mux.HandleFunc("POST "+g+"/show-members", adminOnly("shown", func(ctx context.Context, actor int64, group, _ string) error {
		return s.st.SetGroupMembersHidden(ctx, actor, group, false)
	}))
	mux.HandleFunc("POST "+g+"/post", admin(func(w http.ResponseWriter, r *http.Request, u store.User, sess session) {
		mode := model.PostMode(r.PostFormValue("mode"))
		set := func(ctx context.Context, actor int64, group, _ string) error {
			return s.st.SetGroupPost(ctx, actor, group, mode)
		}
		s.webGroupChange("post", set, func(store.User, store.Group) bool { return true })(w, r, u, sess)
	}))
}

func (s *server) handleGroupsPage(w http.ResponseWriter, r *http.Request, u store.User, sess session) {
	s.groupsPage(w, r, u, sess, http.StatusOK, groupNotices[r.URL.Query().Get(doneParam)], "")
}

// groupsPage renders the groups u may manage with status and a notice or an error.
func (s *server) groupsPage(w http.ResponseWriter, r *http.Request, u store.User, sess session, status int, notice, errText string) {
	gs, err := s.st.Groups(r.Context())
	if err != nil {
		s.webFail(w, r, err)
		return
	}
	mine := managedGroups(u, gs)
	rows := make([]groupRow, len(mine))
	for i, g := range mine {
		rows[i] = groupRow{Name: g.Name, Path: url.PathEscape(g.Name), Open: g.Open, PostNote: g.Post.Note(), Hidden: g.MembersHidden, Members: len(g.Members), Managers: g.Managers}
	}
	d := signedInPage(u, sess, "Groups", groupsTab)
	d.Notice, d.Error, d.Body = notice, errText, groupsBody{Groups: rows}
	s.render(w, r, status, "groups", d)
}

func (s *server) handleWebCreateGroup(w http.ResponseWriter, r *http.Request, u store.User, sess session) {
	name := strings.TrimSpace(r.PostFormValue("name"))
	if err := s.st.CreateGroup(r.Context(), u.ID, name); err != nil {
		e, ok := classifyError(err)
		if !ok {
			s.webFail(w, r, err)
			return
		}
		s.groupsPage(w, r, u, sess, e.status, "", e.text())
		return
	}
	http.Redirect(w, r, groupPagePath(name, "created"), http.StatusSeeOther)
}

// managedGroup loads the group named in the path for u. A missing group is an error page, a
// group u may not manage the 403 page; ok is false when the page has been written.
func (s *server) managedGroup(w http.ResponseWriter, r *http.Request, u store.User, sess session,
	may func(store.User, store.Group) bool) (store.Group, bool) {
	g, err := s.st.Group(r.Context(), r.PathValue("name"))
	if err != nil {
		s.webErrorPage(w, r, u, sess, err)
		return store.Group{}, false
	}
	if !may(u, g) {
		d := signedInPage(u, sess, "Forbidden", groupsTab)
		d.Error = msgGroupManager
		s.render(w, r, http.StatusForbidden, layoutName, d)
		return store.Group{}, false
	}
	return g, true
}

// webErrorPage shows a store error alone on a page; an unexpected one is a plain 500.
func (s *server) webErrorPage(w http.ResponseWriter, r *http.Request, u store.User, sess session, err error) {
	e, ok := classifyError(err)
	if !ok {
		s.webFail(w, r, err)
		return
	}
	d := signedInPage(u, sess, "Groups", groupsTab)
	d.Error = e.text()
	s.render(w, r, e.status, layoutName, d)
}

func (s *server) handleGroupPage(w http.ResponseWriter, r *http.Request, u store.User, sess session) {
	g, ok := s.managedGroup(w, r, u, sess, canManageMembers)
	if !ok {
		return
	}
	s.groupPage(w, r, u, sess, g, http.StatusOK, groupNotices[r.URL.Query().Get(doneParam)], "")
}

// groupPage renders g with status and a notice or an error.
func (s *server) groupPage(w http.ResponseWriter, r *http.Request, u store.User, sess session, g store.Group, status int, notice, errText string) {
	d := signedInPage(u, sess, g.Name, groupsTab)
	d.Notice, d.Error = notice, errText
	d.Body = groupBody{Name: g.Name, Path: url.PathEscape(g.Name), Open: g.Open,
		Post: g.Post, PostNote: g.Post.Note(), PostModes: postOptions, Hidden: g.MembersHidden,
		Managers: nameRows(g.Managers), Members: nameRows(g.Members)}
	s.render(w, r, status, "group", d)
}

// webGroupChange applies change to the group in the path when may allows u, then goes back to
// the group page with notice; a store error shows on the group page.
func (s *server) webGroupChange(notice string, change groupChangeFunc, may func(store.User, store.Group) bool) webHandler {
	return func(w http.ResponseWriter, r *http.Request, u store.User, sess session) {
		g, ok := s.managedGroup(w, r, u, sess, may)
		if !ok {
			return
		}
		user := r.PathValue("user")
		if user == "" {
			user = strings.TrimSpace(r.PostFormValue("user"))
		}
		if err := change(r.Context(), u.ID, g.Name, user); err != nil {
			s.groupFail(w, r, u, sess, g.Name, err)
			return
		}
		http.Redirect(w, r, groupPagePath(g.Name, notice), http.StatusSeeOther)
	}
}

// groupFail shows a store error on the page of group, or alone when the group is gone.
func (s *server) groupFail(w http.ResponseWriter, r *http.Request, u store.User, sess session, group string, err error) {
	e, ok := classifyError(err)
	if !ok {
		s.webFail(w, r, err)
		return
	}
	g, gerr := s.st.Group(r.Context(), group)
	if gerr != nil || !canManageMembers(u, g) {
		s.webErrorPage(w, r, u, sess, err)
		return
	}
	s.groupPage(w, r, u, sess, g, e.status, "", e.text())
}

func (s *server) handleWebDeleteGroup(w http.ResponseWriter, r *http.Request, u store.User, sess session) {
	if err := s.st.DeleteGroup(r.Context(), u.ID, r.PathValue("name")); err != nil {
		s.webErrorPage(w, r, u, sess, err)
		return
	}
	http.Redirect(w, r, groupsPath+"?"+doneParam+"=deleted", http.StatusSeeOther)
}

// handleGroupConfirm asks before deleting a group; it changes nothing, its form posts the delete.
func (s *server) handleGroupConfirm(w http.ResponseWriter, r *http.Request, u store.User, sess session) {
	name := r.PathValue("name")
	d := signedInPage(u, sess, "Confirm", groupsTab)
	if r.URL.Query().Get("action") != "delete" {
		d.Error = "Unknown action"
		s.render(w, r, http.StatusBadRequest, layoutName, d)
		return
	}
	page := groupPagePath(name, "")
	d.Body = confirmBody{Action: confirmGroupDelete, Name: name, Post: page + "/delete", Cancel: page,
		Button: "delete group", Danger: true}
	s.render(w, r, http.StatusOK, "confirm", d)
}
