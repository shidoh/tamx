package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/rules"
	"github.com/shidoh/tamx/internal/store"
)

// errBadParam marks a malformed URL parameter (answered with 400).
var errBadParam = errors.New("bad parameter")

const (
	unknownClient     = "unknown"
	maxAttachmentName = 255
	maxSubjectRunes   = 300
	maxClientRunes    = 64
	// maxRecipients caps the different addresses in "to" of a new letter.
	maxRecipients = 100
	viewAwaiting  = "awaiting"
	viewOwed      = "owed"
)

// checkLine checks a single-line text field: at most maxRunes runes, no control, format
// (Unicode Cf) or line/paragraph separator characters.
func checkLine(field, v string, maxRunes int) error {
	if utf8.RuneCountInString(v) > maxRunes {
		return fmt.Errorf("%s must be at most %d characters", field, maxRunes)
	}
	for _, r := range v {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' {
			return fmt.Errorf("%s must not contain control or format character %U", field, r)
		}
	}
	return nil
}

// parseAddress parses "name[+endpoint][@team]" against this server's team.
func (s *server) parseAddress(a string) (model.Address, error) {
	addr, err := model.ParseAddress(a, s.cfg.Team)
	if err != nil {
		return model.Address{}, fmt.Errorf("address %q (this server's team is %q): %w", a, s.cfg.Team, err)
	}
	return addr, nil
}

// parseNames turns addresses into names without the team: "name" or "name+endpoint".
func (s *server) parseNames(addrs []string) ([]string, error) {
	names := make([]string, 0, len(addrs))
	for _, a := range addrs {
		addr, err := s.parseAddress(a)
		if err != nil {
			return nil, err
		}
		names = append(names, addr.Local())
	}
	return names, nil
}

// unique returns addrs without exact duplicates, keeping each first occurrence in order.
// Addresses differing only in endpoint are different.
func unique(addrs []string) []string {
	seen := make(map[string]bool, len(addrs))
	out := make([]string, 0, len(addrs))
	for _, a := range addrs {
		if !seen[a] {
			seen[a] = true
			out = append(out, a)
		}
	}
	return out
}

// attachments checks the attachment list against the limits, the blob store and the
// sender's rights: he must have uploaded the blob or have it through a letter, so knowing
// a hash is not enough to read a blob. A blob he may not attach is reported exactly like a
// missing one (no existence oracle). Sizes come from the stored blob, never from the client.
func (s *server) attachments(ctx context.Context, senderID int64, refs []api.AttachmentRef) ([]model.Attachment, error) {
	if len(refs) > s.cfg.MaxAttachments {
		return nil, &badAttachment{msg: fmt.Sprintf("too many attachments: %d (max %d)", len(refs), s.cfg.MaxAttachments)}
	}
	out := make([]model.Attachment, 0, len(refs))
	for _, ref := range refs {
		if ref.Name == "" || utf8.RuneCountInString(ref.Name) > maxAttachmentName {
			return nil, &badAttachment{msg: fmt.Sprintf("attachment name must be 1-%d characters", maxAttachmentName)}
		}
		if err := checkLine("attachment name", ref.Name, maxAttachmentName); err != nil {
			return nil, &badAttachment{msg: err.Error()}
		}
		ok, err := s.st.CanAttach(ctx, senderID, ref.SHA256)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, unavailableAttachment(ref.Name)
		}
		f, size, err := s.blobs.Open(ref.SHA256)
		if err != nil {
			return nil, unavailableAttachment(ref.Name)
		}
		_ = f.Close()
		out = append(out, model.Attachment{Name: ref.Name, SHA256: ref.SHA256, Size: size})
	}
	return out, nil
}

// badAttachment is a client error in the attachment list (400).
type badAttachment struct{ msg string }

func (e *badAttachment) Error() string { return e.msg }

func unavailableAttachment(name string) error {
	return &badAttachment{msg: fmt.Sprintf("attachment %q is not available", name)}
}

// idempotencyKeyRe is a well-formed Idempotency-Key: the client sends 32 hex characters.
var idempotencyKeyRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func (s *server) handleSend(w http.ResponseWriter, r *http.Request, u store.User) {
	key := r.Header.Get(api.IdempotencyHeader)
	if key != "" && !idempotencyKeyRe.MatchString(key) {
		badRequest(w, "header %s must be 1-128 letters, digits, '-' or '_'", api.IdempotencyHeader)
		return
	}
	in, ok := readJSON[api.SendRequest](s, w, r)
	if !ok {
		return
	}
	if int64(len(in.Body)) > s.cfg.MaxBody {
		writeError(w, http.StatusRequestEntityTooLarge, api.CodeTooLarge,
			fmt.Sprintf("body is %d bytes, limit %d", len(in.Body), s.cfg.MaxBody))
		return
	}
	if err := checkLine("subject", in.Subject, maxSubjectRunes); err != nil {
		badRequest(w, "%v", err)
		return
	}
	if in.InReplyTo == nil && strings.TrimSpace(in.Subject) == "" {
		badRequest(w, "subject is required")
		return
	}
	if strings.TrimSpace(in.Body) == "" && len(in.Attachments) == 0 {
		writeError(w, http.StatusBadRequest, api.CodeEmptyLetter, "the letter is empty: write a body or attach a file")
		return
	}
	if err := checkLine("client", in.Client, maxClientRunes); err != nil {
		badRequest(w, "%v", err)
		return
	}
	kind := model.Kind(in.Kind)
	if !kind.Valid() {
		badRequest(w, "kind must be %q or %q", model.KindRequest, model.KindInfo)
		return
	}
	to, err := s.parseNames(in.To)
	if err != nil {
		s.fail(w, err)
		return
	}
	// A reply takes its recipients from the letter it answers; "to" is not used there.
	if in.InReplyTo == nil {
		if to = unique(to); len(to) > maxRecipients {
			badRequest(w, "to must have at most %d different addresses, got %d", maxRecipients, len(to))
			return
		}
	}
	atts, err := s.attachments(r.Context(), u.ID, in.Attachments)
	var bad *badAttachment
	if errors.As(err, &bad) {
		badRequest(w, "%v", err)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	client := in.Client
	if client == "" {
		client = unknownClient
	}
	msg, err := s.st.CreateMessage(r.Context(), store.NewMessage{
		SenderID: u.ID, SenderEndpoint: endpointOf(r), To: to, Subject: in.Subject, Body: in.Body, Kind: kind, Client: client,
		Attachments: atts, InReplyTo: in.InReplyTo, ReplyAll: in.ReplyAll, IdempotencyKey: key,
		CheckAttachment: func(a model.Attachment) error {
			if !s.blobs.Has(a.SHA256) {
				return unavailableAttachment(a.Name)
			}
			return nil
		},
	}, rules.Router())
	if errors.As(err, &bad) {
		badRequest(w, "%v", err)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	s.watch.notify()
	writeJSON(w, http.StatusOK, api.MessageRef{ID: msg.ID, ThreadID: msg.ThreadID, To: msg.To})
}

// boolParam parses an optional boolean URL parameter.
func boolParam(v url.Values, name string) (bool, error) {
	s := v.Get(name)
	if s == "" {
		return false, nil
	}
	b, err := strconv.ParseBool(s)
	if err != nil {
		return false, fmt.Errorf("%w: invalid %s %q", errBadParam, name, s)
	}
	return b, nil
}

// listQuery builds a store.ListQuery from URL parameters and the request's endpoint.
func (s *server) listQuery(r *http.Request) (store.ListQuery, error) {
	v := r.URL.Query()
	q := store.ListQuery{Folder: v.Get("folder"), Endpoint: endpointOf(r), Search: v.Get("q")}
	var err error
	if q.UnreadOnly, err = boolParam(v, "unread"); err != nil {
		return q, err
	}
	if q.All, err = boolParam(v, "all"); err != nil {
		return q, err
	}
	if q.OpenOnly, err = boolParam(v, "open"); err != nil {
		return q, err
	}
	switch view := v.Get("view"); view {
	case "":
	case viewAwaiting:
		q.Awaiting = true
	case viewOwed:
		q.Owed = true
	default:
		return q, fmt.Errorf("%w: unknown view %q", errBadParam, view)
	}
	if from := v.Get("from"); from != "" {
		addr, err := s.parseAddress(from)
		if err != nil {
			return q, err
		}
		q.From = addr.Name // filter by person: letters from any of his endpoints match
	}
	if q.Limit, err = intParam(v.Get("limit")); err != nil {
		return q, fmt.Errorf("%w: invalid limit: %v", errBadParam, err)
	}
	before, err := intParam(v.Get("before"))
	if err != nil {
		return q, fmt.Errorf("%w: invalid before: %v", errBadParam, err)
	}
	q.BeforeID = int64(before)
	if t := v.Get("thread"); t != "" {
		if q.Thread, err = strconv.ParseInt(t, 10, 64); err != nil || q.Thread <= 0 {
			return q, fmt.Errorf("%w: invalid thread %q", errBadParam, t)
		}
	}
	return q, nil
}

func intParam(s string) (int, error) {
	if s == "" {
		return 0, nil
	}
	return strconv.Atoi(s)
}

func (s *server) handleList(w http.ResponseWriter, r *http.Request, u store.User) {
	q, err := s.listQuery(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	hs, total, unread, err := s.st.ListMessagesCounted(r.Context(), u.ID, q)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, api.MessageList{Messages: apiHeaders(hs), Total: total, Unread: unread})
}

// apiHeaders converts store headers to their API form.
func apiHeaders(hs []store.Header) []api.Header {
	out := make([]api.Header, 0, len(hs))
	for _, h := range hs {
		out = append(out, api.Header{
			ID: h.ID, ThreadID: h.ThreadID, InReplyTo: h.InReplyTo, From: h.From, Subject: h.Subject, Kind: string(h.Kind),
			Read: h.Read, Folder: h.Folder, AttachmentCount: h.AttachmentCount, CreatedAt: h.CreatedAt,
			Groups: h.Groups, To: h.To, Closed: h.Closed, TakenBy: h.TakenBy,
		})
	}
	return out
}

func (s *server) handleGet(w http.ResponseWriter, r *http.Request, u store.User) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	m, err := s.st.GetMessage(r.Context(), u.ID, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	atts := make([]api.AttachmentRef, 0, len(m.Attachments))
	for _, a := range m.Attachments {
		atts = append(atts, api.AttachmentRef{Name: a.Name, SHA256: a.SHA256, Size: a.Size})
	}
	closure, err := s.st.ThreadClosure(r.Context(), m.ThreadID)
	if err != nil {
		s.fail(w, err)
		return
	}
	var closed *api.Closure
	if closure != nil {
		closed = &api.Closure{By: closure.By, At: closure.At, Note: closure.Note}
	}
	claim, err := s.st.ThreadClaim(r.Context(), m.ThreadID)
	if err != nil {
		s.fail(w, err)
		return
	}
	var taken *api.Claim
	if claim != nil {
		c := apiClaim(*claim, u)
		taken = &c
	}
	writeJSON(w, http.StatusOK, api.Message{
		ID: m.ID, ThreadID: m.ThreadID, InReplyTo: m.InReplyTo, From: m.From, To: m.To,
		Subject: m.Subject, Body: m.Body, Kind: string(m.Kind), Client: m.Client,
		Attachments: atts, CreatedAt: m.CreatedAt, Closed: closed, Taken: taken,
	})
}

func (s *server) handleRead(w http.ResponseWriter, r *http.Request, u store.User) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.st.MarkRead(r.Context(), u.ID, id); err != nil {
		s.fail(w, err)
		return
	}
	noContent(w)
}

func (s *server) handleMove(w http.ResponseWriter, r *http.Request, u store.User) {
	in, ok := readJSON[api.MoveRequest](s, w, r)
	if !ok {
		return
	}
	moved, err := s.st.Move(r.Context(), u.ID, selection(in.IDs, in.Ranges), in.Folder)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, api.MoveResult{Moved: nonNil(moved)})
}

func (s *server) handleDelete(w http.ResponseWriter, r *http.Request, u store.User) {
	in, ok := readJSON[api.DeleteRequest](s, w, r)
	if !ok {
		return
	}
	res, err := s.st.DeleteMessages(r.Context(), u, selection(in.IDs, in.Ranges), in.Everyone)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, api.DeleteResult{Deleted: nonNil(res.Deleted), GroupOnly: res.GroupOnly})
}

func selection(ids []int64, ranges []api.IDRange) store.Selection {
	sel := store.Selection{IDs: ids}
	for _, r := range ranges {
		sel.Ranges = append(sel.Ranges, store.IDRange{From: r.From, To: r.To})
	}
	return sel
}

// nonNil makes an empty list encode as [] rather than null.
func nonNil(ids []int64) []int64 {
	if ids == nil {
		return []int64{}
	}
	return ids
}

// handleCloseThread closes the thread of the letter in the path, with an optional note.
func (s *server) handleCloseThread(w http.ResponseWriter, r *http.Request, u store.User) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	in, ok := readOptionalJSON[api.CloseRequest](s, w, r)
	if !ok {
		return
	}
	if err := s.st.CloseThread(r.Context(), u, id, in.Note); err != nil {
		s.fail(w, err)
		return
	}
	noContent(w)
}

// handleReopenThread opens the thread of the letter in the path again.
func (s *server) handleReopenThread(w http.ResponseWriter, r *http.Request, u store.User) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.st.ReopenThread(r.Context(), u, id); err != nil {
		s.fail(w, err)
		return
	}
	noContent(w)
}

// apiClaim is a claim as user u sees it.
func apiClaim(c store.Claim, u store.User) api.Claim {
	return api.Claim{By: c.By, At: c.At, Note: c.Note, TookOverFrom: c.TookOverFrom, Mine: c.UserID == u.ID}
}

// handleTakeThread makes the caller, at their endpoint, the holder of the thread in the path.
func (s *server) handleTakeThread(w http.ResponseWriter, r *http.Request, u store.User) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	in, ok := readOptionalJSON[api.TakeRequest](s, w, r)
	if !ok {
		return
	}
	c, err := s.st.TakeThread(r.Context(), u, endpointOf(r), id, in.Note, in.Force)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apiClaim(c, u))
}

// handleDropThread releases the thread in the path.
func (s *server) handleDropThread(w http.ResponseWriter, r *http.Request, u store.User) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.st.DropThread(r.Context(), u, id); err != nil {
		s.fail(w, err)
		return
	}
	noContent(w)
}
