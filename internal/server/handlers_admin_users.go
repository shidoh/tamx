package server

import (
	"context"
	"net/http"
	"strconv"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

const (
	defaultAuditLimit = 50
	maxAuditLimit     = 500
)

// adminRoutes registers the administrator-only routes added with roles and audit.
func (s *server) adminRoutes(mux *http.ServeMux, p string) {
	mux.HandleFunc("GET "+p+"/admin/users", s.admin(s.handleListUsers))
	mux.HandleFunc("POST "+p+"/admin/users/{name}/disable", s.admin(s.userChange(func(ctx context.Context, actor int64, name string) error {
		return s.st.SetDisabled(ctx, actor, name, true)
	})))
	mux.HandleFunc("POST "+p+"/admin/users/{name}/enable", s.admin(s.userChange(func(ctx context.Context, actor int64, name string) error {
		return s.st.SetDisabled(ctx, actor, name, false)
	})))
	mux.HandleFunc("DELETE "+p+"/admin/users/{name}", s.admin(s.userChange(s.st.DeleteUser)))
	mux.HandleFunc("POST "+p+"/admin/users/{name}/admin", s.admin(s.userChange(func(ctx context.Context, actor int64, name string) error {
		return s.st.SetAdmin(ctx, actor, name, true)
	})))
	mux.HandleFunc("POST "+p+"/admin/users/{name}/unadmin", s.admin(s.userChange(func(ctx context.Context, actor int64, name string) error {
		return s.st.SetAdmin(ctx, actor, name, false)
	})))
	mux.HandleFunc("DELETE "+p+"/admin/users/{name}/endpoints/{endpoint}", s.admin(func(w http.ResponseWriter, r *http.Request, u store.User) {
		if err := s.st.RemoveEndpoint(r.Context(), u.ID, r.PathValue("name"), r.PathValue("endpoint")); err != nil {
			s.fail(w, err)
			return
		}
		noContent(w)
	}))
	mux.HandleFunc("DELETE "+p+"/admin/groups/{group}", s.admin(s.handleDeleteGroup))
	mux.HandleFunc("POST "+p+"/admin/groups/{group}/open", s.admin(s.handleGroupOpen))
	mux.HandleFunc("POST "+p+"/admin/groups/{group}/post", s.admin(s.handleGroupPost))
	mux.HandleFunc("POST "+p+"/admin/groups/{group}/members-hidden", s.admin(s.handleGroupMembersHidden))
	mux.HandleFunc("POST "+p+"/admin/groups/{group}/managers/{user}", s.admin(s.handleManager(true)))
	mux.HandleFunc("DELETE "+p+"/admin/groups/{group}/managers/{user}", s.admin(s.handleManager(false)))
	mux.HandleFunc("GET "+p+"/admin/audit", s.admin(s.handleAudit))
}

func (s *server) handleListUsers(w http.ResponseWriter, r *http.Request, _ store.User) {
	users, err := s.st.ListUsers(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	out := make([]api.UserInfo, len(users))
	for i, u := range users {
		eps := make([]api.EndpointSeen, len(u.Endpoints))
		for j, e := range u.Endpoints {
			eps[j] = api.EndpointSeen{Name: e.Name, LastSeen: e.LastSeen}
		}
		out[i] = api.UserInfo{Name: u.Name, Admin: u.Admin, Disabled: u.Disabled, Endpoints: eps}
	}
	writeJSON(w, http.StatusOK, out)
}

// userChange applies change to the user named in the path.
func (s *server) userChange(change func(ctx context.Context, actor int64, name string) error) userHandler {
	return func(w http.ResponseWriter, r *http.Request, u store.User) {
		if err := change(r.Context(), u.ID, r.PathValue("name")); err != nil {
			s.fail(w, err)
			return
		}
		noContent(w)
	}
}

func (s *server) handleDeleteGroup(w http.ResponseWriter, r *http.Request, u store.User) {
	if err := s.st.DeleteGroup(r.Context(), u.ID, r.PathValue("group")); err != nil {
		s.fail(w, err)
		return
	}
	noContent(w)
}

func (s *server) handleGroupOpen(w http.ResponseWriter, r *http.Request, u store.User) {
	in, ok := readJSON[api.GroupOpenRequest](s, w, r)
	if !ok {
		return
	}
	if err := s.st.SetGroupOpen(r.Context(), u.ID, r.PathValue("group"), in.Open); err != nil {
		s.fail(w, err)
		return
	}
	noContent(w)
}

func (s *server) handleGroupPost(w http.ResponseWriter, r *http.Request, u store.User) {
	in, ok := readJSON[api.GroupPostRequest](s, w, r)
	if !ok {
		return
	}
	if err := s.st.SetGroupPost(r.Context(), u.ID, r.PathValue("group"), model.PostMode(in.Mode)); err != nil {
		s.fail(w, err)
		return
	}
	noContent(w)
}

func (s *server) handleGroupMembersHidden(w http.ResponseWriter, r *http.Request, u store.User) {
	in, ok := readJSON[api.GroupMembersHiddenRequest](s, w, r)
	if !ok {
		return
	}
	if err := s.st.SetGroupMembersHidden(r.Context(), u.ID, r.PathValue("group"), in.Hidden); err != nil {
		s.fail(w, err)
		return
	}
	noContent(w)
}

func (s *server) handleManager(add bool) userHandler {
	return func(w http.ResponseWriter, r *http.Request, u store.User) {
		group, user := r.PathValue("group"), r.PathValue("user")
		var err error
		if add {
			err = s.st.AddManager(r.Context(), u.ID, group, user)
		} else {
			err = s.st.RemoveManager(r.Context(), u.ID, group, user)
		}
		if err != nil {
			s.fail(w, err)
			return
		}
		noContent(w)
	}
}

// handleAudit lists the newest audit entries; ?limit= defaults to 50 and is capped at 500.
func (s *server) handleAudit(w http.ResponseWriter, r *http.Request, _ store.User) {
	limit := defaultAuditLimit
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			badRequest(w, "invalid limit %q", v)
			return
		}
		limit = min(n, maxAuditLimit)
	}
	entries, err := s.st.Audit(r.Context(), limit)
	if err != nil {
		s.fail(w, err)
		return
	}
	out := make([]api.AuditEntry, len(entries))
	for i, e := range entries {
		out[i] = api.AuditEntry{ID: e.ID, Time: e.Time, Actor: e.Actor, Action: e.Action, Target: e.Target, Detail: e.Detail}
	}
	writeJSON(w, http.StatusOK, out)
}
