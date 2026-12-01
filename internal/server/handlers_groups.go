package server

import (
	"net/http"
	"slices"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/store"
)

// groupRoutes registers the group routes open to every user; rights are checked per handler.
func (s *server) groupRoutes(mux *http.ServeMux, p string) {
	mux.HandleFunc("GET "+p+"/groups", s.authed(s.handleGroups))
	mux.HandleFunc("POST "+p+"/groups/{group}/join", s.authed(s.handleJoin))
	mux.HandleFunc("POST "+p+"/groups/{group}/leave", s.authed(s.handleLeave))
	mux.HandleFunc("POST "+p+"/groups/{group}/members/{user}", s.authed(s.handleManagedMember(true)))
	mux.HandleFunc("DELETE "+p+"/groups/{group}/members/{user}", s.authed(s.handleManagedMember(false)))
}

func isAdmin(u store.User) bool { return u.Admin }

func isManager(u store.User, g store.Group) bool { return slices.Contains(g.Managers, u.Name) }

func (s *server) handleGroups(w http.ResponseWriter, r *http.Request, u store.User) {
	gs, err := s.st.Groups(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	out := make([]api.Group, len(gs))
	for i, g := range gs {
		out[i] = api.Group{Name: g.Name, Open: g.Open, Managers: g.Managers, Members: g.Members,
			MeMember: slices.Contains(g.Members, u.Name)}
	}
	writeJSON(w, http.StatusOK, out)
}

// handleJoin adds the caller to an open group.
func (s *server) handleJoin(w http.ResponseWriter, r *http.Request, u store.User) {
	name := r.PathValue("group")
	g, err := s.st.Group(r.Context(), name)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !g.Open {
		forbidden(w, "group "+name+" is closed; ask its manager to add you")
		return
	}
	if err := s.st.AddMember(r.Context(), u.ID, name, u.Name); err != nil {
		s.fail(w, err)
		return
	}
	noContent(w)
}

// handleLeave removes the caller from a group, open or closed.
func (s *server) handleLeave(w http.ResponseWriter, r *http.Request, u store.User) {
	if err := s.st.RemoveMember(r.Context(), u.ID, r.PathValue("group"), u.Name); err != nil {
		s.fail(w, err)
		return
	}
	noContent(w)
}

// handleManagedMember adds or removes a member on behalf of an administrator or a manager of the group.
func (s *server) handleManagedMember(add bool) userHandler {
	return func(w http.ResponseWriter, r *http.Request, u store.User) {
		group, user := r.PathValue("group"), r.PathValue("user")
		g, err := s.st.Group(r.Context(), group)
		if err != nil {
			s.fail(w, err)
			return
		}
		if !isAdmin(u) && !isManager(u, g) {
			forbidden(w, "only a manager of "+group+" or an administrator may change its members")
			return
		}
		if add {
			err = s.st.AddMember(r.Context(), u.ID, group, user)
		} else {
			err = s.st.RemoveMember(r.Context(), u.ID, group, user)
		}
		if err != nil {
			s.fail(w, err)
			return
		}
		noContent(w)
	}
}
