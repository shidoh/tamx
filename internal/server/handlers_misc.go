package server

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/blob"
	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

func (s *server) handleVersion(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, api.VersionInfo{API: api.Version, Server: Version, MaxAttachment: s.cfg.MaxAttachment})
}

func (s *server) handleMe(w http.ResponseWriter, _ *http.Request, u store.User) {
	writeJSON(w, http.StatusOK, api.Me{Name: u.Name, Team: s.cfg.Team, Admin: u.Admin})
}

func (s *server) handleDirectory(w http.ResponseWriter, r *http.Request, u store.User) {
	users, gs, err := s.st.Directory(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	if users == nil {
		users = []string{}
	}
	groups := make(map[string][]string, len(gs))
	info := make(map[string]api.GroupMeta, len(gs))
	for _, g := range gs {
		members, hidden := visibleMembers(u, g)
		groups[g.Name] = members
		info[g.Name] = api.GroupMeta{Open: g.Open, Post: string(g.Post), Managers: g.Managers,
			MembersHidden: g.MembersHidden, HiddenCount: hidden}
	}
	endpoints, err := s.st.Endpoints(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	if endpoints == nil {
		endpoints = map[string][]string{}
	}
	writeJSON(w, http.StatusOK, api.Directory{Users: users, Groups: groups, Endpoints: endpoints, GroupInfo: info})
}

func (s *server) handleBlobUpload(w http.ResponseWriter, r *http.Request, u store.User) {
	if r.ContentLength > s.cfg.MaxAttachment {
		writeError(w, http.StatusRequestEntityTooLarge, api.CodeTooLarge,
			fmt.Sprintf("attachment is %d bytes, limit %d", r.ContentLength, s.cfg.MaxAttachment))
		return
	}
	// The content is hashed before the quota is checked: uploading again what the user already
	// uploaded (clients do so before every send) never counts. A refused upload leaves no file.
	staged, err := s.blobs.Stage(r.Body)
	if errors.Is(err, blob.ErrTooLarge) {
		writeError(w, http.StatusRequestEntityTooLarge, api.CodeTooLarge,
			fmt.Sprintf("attachment is over the limit of %d bytes", s.cfg.MaxAttachment))
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	limits := store.UploadLimits{MaxPending: s.cfg.MaxPendingUploads, MaxStorage: s.cfg.MaxUserStorage}
	if err := s.st.ClaimBlobUpload(r.Context(), u.ID, staged.SHA256, staged.Size, limits); err != nil {
		staged.Discard()
		s.refuseUpload(w, err)
		return
	}
	// The record precedes the file, so gc never removes a file a fresh record needs. If the
	// commit fails, the record stays until gc; uploading again commits the file.
	if err := staged.Commit(); err != nil {
		s.fail(w, err)
		return
	}
	sha, size := staged.SHA256, staged.Size
	writeJSON(w, http.StatusOK, api.BlobRef{SHA256: sha, Size: size})
}

// refuseUpload answers an upload the store did not record.
func (s *server) refuseUpload(w http.ResponseWriter, err error) {
	var (
		pending *store.TooManyUploadsError
		storage *store.StorageQuotaError
	)
	switch {
	case errors.As(err, &pending):
		writeError(w, http.StatusTooManyRequests, api.CodeTooManyUploads,
			pending.Error()+"; send them or wait for the administrator's cleanup")
	case errors.As(err, &storage):
		writeError(w, http.StatusRequestEntityTooLarge, api.CodeStorageQuota, fmt.Sprintf(
			"storage quota exceeded: %s used of %s, this file needs %s; "+
				"an administrator can delete old letters for everyone or raise max_user_storage",
			formatSize(storage.Used), formatSize(storage.Limit), formatSize(storage.Size)))
	default:
		s.fail(w, err)
	}
}

// formatSize renders bytes in binary units with one decimal: 512 B, 1.5 KiB, 1.0 GiB.
func formatSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit && exp < 4; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTP"[exp])
}

// handleBlobDownload serves a blob only to users who sent or received a message carrying it.
func (s *server) handleBlobDownload(w http.ResponseWriter, r *http.Request, u store.User) {
	sha := r.PathValue("sha")
	if !s.blobs.Has(sha) {
		s.fail(w, store.ErrNotFound)
		return
	}
	ok, err := s.st.HasAttachmentAccess(r.Context(), u.ID, sha)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !ok {
		s.fail(w, store.ErrNotFound)
		return
	}
	f, size, err := s.blobs.Open(sha)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, blob.ErrBadHash) {
		s.fail(w, store.ErrNotFound)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = io.Copy(w, f)
}

func toModelRule(r api.Rule) model.Rule {
	return model.Rule{
		ID: r.ID, Position: r.Position,
		Cond: model.Condition{From: r.From, To: r.To, SubjectContains: r.SubjectContains,
			Kind: model.Kind(r.Kind), ThreadID: r.ThreadID},
		Act: model.Action{Folder: r.Folder, MarkRead: r.MarkRead, Ignore: r.Ignore},
	}
}

func toAPIRule(r model.Rule) api.Rule {
	return api.Rule{
		ID: r.ID, Position: r.Position,
		From: r.Cond.From, To: r.Cond.To, SubjectContains: r.Cond.SubjectContains,
		Kind: string(r.Cond.Kind), ThreadID: r.Cond.ThreadID,
		Folder: r.Act.Folder, MarkRead: r.Act.MarkRead, Ignore: r.Act.Ignore,
	}
}

func (s *server) handleRulesList(w http.ResponseWriter, r *http.Request, u store.User) {
	rs, err := s.st.ListRules(r.Context(), u.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	out := make([]api.Rule, 0, len(rs))
	for _, rule := range rs {
		out = append(out, toAPIRule(rule))
	}
	writeJSON(w, http.StatusOK, api.RuleList{Rules: out})
}

// ruleNames normalises a rule's From and To like send addresses: this server's @team and a
// +endpoint are dropped, another team is unknown_team. To keeps the special value "me".
// Existence of the names is checked by the store.
func (s *server) ruleNames(in api.Rule) (api.Rule, error) {
	name := func(a string) (string, error) {
		if a == "" {
			return "", nil
		}
		addr, err := s.parseAddress(a)
		if err != nil {
			return "", err
		}
		return addr.Name, nil
	}
	var err error
	if in.From, err = name(in.From); err != nil {
		return in, err
	}
	if in.To != model.ConditionToMe {
		if in.To, err = name(in.To); err != nil {
			return in, err
		}
	}
	return in, nil
}

func (s *server) handleRulesAdd(w http.ResponseWriter, r *http.Request, u store.User) {
	in, ok := readJSON[api.Rule](s, w, r)
	if !ok {
		return
	}
	in, err := s.ruleNames(in)
	if err != nil {
		s.fail(w, err)
		return
	}
	saved, err := s.st.AddRule(r.Context(), u.ID, toModelRule(in))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toAPIRule(saved))
}

func (s *server) handleRulesDelete(w http.ResponseWriter, r *http.Request, u store.User) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.st.DeleteRule(r.Context(), u.ID, id); err != nil {
		s.fail(w, err)
		return
	}
	noContent(w)
}

// pathID parses the {id} path segment.
func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		badRequest(w, "invalid id %q", r.PathValue("id"))
		return 0, false
	}
	return id, true
}
