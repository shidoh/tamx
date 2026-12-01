package server

import (
	"net/http"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/store"
)

func (s *server) handleCreateUser(w http.ResponseWriter, r *http.Request, u store.User) {
	in, ok := readJSON[api.CreateUserRequest](s, w, r)
	if !ok {
		return
	}
	token, err := s.st.CreateUser(r.Context(), u.ID, in.Name, in.Admin)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, api.TokenResponse{Token: token})
}

func (s *server) handleRotateToken(w http.ResponseWriter, r *http.Request, u store.User) {
	token, err := s.st.RotateToken(r.Context(), u.ID, r.PathValue("name"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, api.TokenResponse{Token: token})
}

func (s *server) handleCreateGroup(w http.ResponseWriter, r *http.Request, u store.User) {
	in, ok := readJSON[api.CreateGroupRequest](s, w, r)
	if !ok {
		return
	}
	if err := s.st.CreateGroup(r.Context(), u.ID, in.Name); err != nil {
		s.fail(w, err)
		return
	}
	noContent(w)
}

func (s *server) handleAddMember(w http.ResponseWriter, r *http.Request, u store.User) {
	if err := s.st.AddMember(r.Context(), u.ID, r.PathValue("group"), r.PathValue("user")); err != nil {
		s.fail(w, err)
		return
	}
	noContent(w)
}

func (s *server) handleRemoveMember(w http.ResponseWriter, r *http.Request, u store.User) {
	if err := s.st.RemoveMember(r.Context(), u.ID, r.PathValue("group"), r.PathValue("user")); err != nil {
		s.fail(w, err)
		return
	}
	noContent(w)
}
