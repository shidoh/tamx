package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/blob"
	"github.com/shidoh/tamx/internal/store/sqlite"
)

type env struct {
	srv    *httptest.Server
	tokens map[string]string
	dir    string
	cfg    Config
	db     *sqlite.DB
	blobs  *blob.Store
}

func newEnv(t *testing.T) *env { return newEnvCfg(t, nil) }

// newEnvCfg is newEnv with the config adjusted by tune (nil leaves the defaults).
func newEnvCfg(t *testing.T, tune func(*Config)) *env {
	t.Helper()
	dir := t.TempDir()
	db, err := sqlite.Open(filepath.Join(dir, "tamx.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	cfg := Config{Team: "acme", DataDir: dir}
	if tune != nil {
		tune(&cfg)
	}
	cfg = cfg.withDefaults()
	blobs, err := blob.New(filepath.Join(dir, "blobs"), cfg.MaxAttachment)
	require.NoError(t, err)

	tokens := map[string]string{}
	for name, admin := range map[string]bool{"me": true, "jack": false, "pete": false} {
		tok, err := db.CreateUser(context.Background(), 0, name, admin)
		require.NoError(t, err)
		tokens[name] = tok
	}
	srv := httptest.NewServer(New(cfg, db, blobs))
	t.Cleanup(srv.Close)
	return &env{srv: srv, tokens: tokens, dir: dir, cfg: cfg, db: db, blobs: blobs}
}

func (e *env) do(t *testing.T, user, method, path string, body io.Reader, hdr ...string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, e.srv.URL+path, body)
	require.NoError(t, err)
	if user != "" {
		req.Header.Set("Authorization", "Bearer "+e.tokens[user])
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func (e *env) postJSON(t *testing.T, user, path string, v any) *http.Response {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return e.do(t, user, http.MethodPost, path, bytes.NewReader(b))
}

func decode[T any](t *testing.T, resp *http.Response) T {
	t.Helper()
	var v T
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&v))
	return v
}

func requireError(t *testing.T, resp *http.Response, status int, code string) api.ErrorDetail {
	t.Helper()
	require.Equal(t, status, resp.StatusCode)
	d := decode[api.ErrorBody](t, resp).Error
	require.Equal(t, code, d.Code)
	return d
}

func TestAuthRequired(t *testing.T) {
	e := newEnv(t)
	requireError(t, e.do(t, "", http.MethodGet, "/api/v1/me", nil), http.StatusUnauthorized, "unauthorized")

	resp := e.do(t, "", http.MethodGet, "/api/v1/me", nil, "Authorization", "Bearer bogus")
	requireError(t, resp, http.StatusUnauthorized, "unauthorized")

	me := decode[api.Me](t, e.do(t, "jack", http.MethodGet, "/api/v1/me", nil))
	require.Equal(t, api.Me{Name: "jack", Team: "acme", Admin: false}, me)
}

func TestVersionNeedsNoAuth(t *testing.T) {
	e := newEnv(t)
	v := decode[api.VersionInfo](t, e.do(t, "", http.MethodGet, "/api/v1/version", nil))
	require.Equal(t, 1, v.API)
	require.Equal(t, Version, v.Server)
	require.EqualValues(t, 50<<20, v.MaxAttachment)
}

func TestApiVersionHeader(t *testing.T) {
	e := newEnv(t)
	resp := e.do(t, "me", http.MethodGet, "/api/v1/me", nil, "X-Tamx-Api", "2")
	d := requireError(t, resp, http.StatusUpgradeRequired, "api_version")
	require.Equal(t, "upgrade tamx client", d.Message)

	require.Equal(t, http.StatusOK, e.do(t, "me", http.MethodGet, "/api/v1/me", nil, "X-Tamx-Api", "1").StatusCode)
	require.Equal(t, http.StatusOK, e.do(t, "me", http.MethodGet, "/api/v1/me", nil).StatusCode)
}

func TestSendAndListWithRule(t *testing.T) {
	e := newEnv(t)
	resp := e.postJSON(t, "jack", "/api/v1/rules", api.Rule{From: "me", Folder: "corp/billing"})
	require.Equal(t, http.StatusOK, resp.StatusCode)

	resp = e.postJSON(t, "me", "/api/v1/messages", api.SendRequest{
		To: []string{"jack@acme"}, Subject: "deploy", Body: "please", Kind: "request",
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	ref := decode[api.MessageRef](t, resp)
	require.NotZero(t, ref.ID)

	filed := decode[api.MessageList](t, e.do(t, "jack", http.MethodGet, "/api/v1/messages?folder=corp/billing", nil))
	require.Len(t, filed.Messages, 1)
	require.Equal(t, "deploy", filed.Messages[0].Subject)
	require.Equal(t, "me", filed.Messages[0].From)
	inbox := decode[api.MessageList](t, e.do(t, "jack", http.MethodGet, "/api/v1/messages", nil))
	require.Empty(t, inbox.Messages)

	msg := decode[api.Message](t, e.do(t, "jack", http.MethodGet, "/api/v1/messages/"+itoa(ref.ID), nil))
	require.Equal(t, "please", msg.Body)
	require.Equal(t, "unknown", msg.Client)

	require.Equal(t, http.StatusNoContent, e.do(t, "jack", http.MethodPost, "/api/v1/messages/"+itoa(ref.ID)+"/read", nil).StatusCode)
	unread := decode[api.MessageList](t, e.do(t, "jack", http.MethodGet, "/api/v1/messages?folder=corp/billing&unread=true", nil))
	require.Empty(t, unread.Messages)

	resp = e.postJSON(t, "jack", "/api/v1/messages/move", api.MoveRequest{IDs: []int64{ref.ID}, Folder: "Archive"})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, api.MoveResult{Moved: []int64{ref.ID}}, decode[api.MoveResult](t, resp))
	arch := decode[api.MessageList](t, e.do(t, "jack", http.MethodGet, "/api/v1/messages?folder=Archive&from=me@acme", nil))
	require.Len(t, arch.Messages, 1)

	requireError(t, e.do(t, "pete", http.MethodGet, "/api/v1/messages/"+itoa(ref.ID), nil), http.StatusNotFound, "not_found")
}

func TestSendErrors(t *testing.T) {
	e := newEnv(t)
	send := func(r api.SendRequest) *http.Response { return e.postJSON(t, "me", "/api/v1/messages", r) }

	d := requireError(t, send(api.SendRequest{To: []string{"jack", "ghost"}, Subject: "s", Body: "b", Kind: "info"}),
		http.StatusUnprocessableEntity, "unknown_recipients")
	require.Contains(t, d.Message, "ghost")

	d = requireError(t, send(api.SendRequest{To: []string{"jack@other"}, Subject: "s", Body: "b", Kind: "info"}),
		http.StatusBadRequest, "unknown_team")
	require.Contains(t, d.Message, "other")

	requireError(t, send(api.SendRequest{To: []string{"jack"}, Subject: "s", Body: "b", Kind: "nope"}), http.StatusBadRequest, "bad_request")
	requireError(t, send(api.SendRequest{Subject: "s", Body: "b", Kind: "info"}), http.StatusBadRequest, "bad_request")
	requireError(t, send(api.SendRequest{To: []string{"jack"}, Subject: "s", Body: "b", Kind: "info",
		Attachments: []api.AttachmentRef{{Name: "x", SHA256: strings.Repeat("0", 64)}}}), http.StatusBadRequest, "bad_request")
}

func TestBodyTooLarge(t *testing.T) {
	e := newEnv(t)
	resp := e.postJSON(t, "me", "/api/v1/messages", api.SendRequest{
		To: []string{"jack"}, Subject: "s", Body: strings.Repeat("x", 65*1024), Kind: "info",
	})
	requireError(t, resp, http.StatusRequestEntityTooLarge, "too_large")
}

func TestBlobAccessControl(t *testing.T) {
	e := newEnv(t)
	resp := e.do(t, "me", http.MethodPost, "/api/v1/blobs", strings.NewReader("hello"))
	require.Equal(t, http.StatusOK, resp.StatusCode)
	ref := decode[api.BlobRef](t, resp)
	require.EqualValues(t, 5, ref.Size)

	// Not attached to anything yet: even the uploader cannot download it.
	requireError(t, e.do(t, "me", http.MethodGet, "/api/v1/blobs/"+ref.SHA256, nil), http.StatusNotFound, "not_found")

	resp = e.postJSON(t, "me", "/api/v1/messages", api.SendRequest{
		To: []string{"jack"}, Subject: "s", Body: "b", Kind: "info",
		Attachments: []api.AttachmentRef{{Name: "hello.txt", SHA256: ref.SHA256}},
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)

	for _, user := range []string{"me", "jack"} {
		got := e.do(t, user, http.MethodGet, "/api/v1/blobs/"+ref.SHA256, nil)
		require.Equal(t, http.StatusOK, got.StatusCode, user)
		b, err := io.ReadAll(got.Body)
		require.NoError(t, err)
		require.Equal(t, "hello", string(b))
	}
	requireError(t, e.do(t, "pete", http.MethodGet, "/api/v1/blobs/"+ref.SHA256, nil), http.StatusNotFound, "not_found")
	requireError(t, e.do(t, "jack", http.MethodGet, "/api/v1/blobs/not-a-hash", nil), http.StatusNotFound, "not_found")
}

func TestTooManyAttachments(t *testing.T) {
	e := newEnv(t)
	ref := decode[api.BlobRef](t, e.do(t, "me", http.MethodPost, "/api/v1/blobs", strings.NewReader("x")))
	atts := make([]api.AttachmentRef, 11)
	for i := range atts {
		atts[i] = api.AttachmentRef{Name: "f", SHA256: ref.SHA256}
	}
	resp := e.postJSON(t, "me", "/api/v1/messages", api.SendRequest{To: []string{"jack"}, Subject: "s", Body: "b", Kind: "info", Attachments: atts})
	requireError(t, resp, http.StatusBadRequest, "bad_request")
}

func TestAdminOnly(t *testing.T) {
	e := newEnv(t)
	resp := e.postJSON(t, "jack", "/api/v1/admin/users", api.CreateUserRequest{Name: "new"})
	requireError(t, resp, http.StatusForbidden, "forbidden")

	resp = e.postJSON(t, "me", "/api/v1/admin/users", api.CreateUserRequest{Name: "alex"})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	tok := decode[api.TokenResponse](t, resp).Token
	require.NotEmpty(t, tok)
	e.tokens["alex"] = tok
	require.Equal(t, http.StatusOK, e.do(t, "alex", http.MethodGet, "/api/v1/me", nil).StatusCode)

	requireError(t, e.postJSON(t, "me", "/api/v1/admin/users", api.CreateUserRequest{Name: "Bad Name"}), http.StatusBadRequest, "bad_request")
	requireError(t, e.postJSON(t, "me", "/api/v1/admin/users", api.CreateUserRequest{Name: "alex"}), http.StatusConflict, "conflict")

	rot := decode[api.TokenResponse](t, e.do(t, "me", http.MethodPost, "/api/v1/admin/users/alex/token", nil))
	require.NotEqual(t, tok, rot.Token)
	requireError(t, e.do(t, "alex", http.MethodGet, "/api/v1/me", nil), http.StatusUnauthorized, "unauthorized")
	requireError(t, e.do(t, "me", http.MethodPost, "/api/v1/admin/users/ghost/token", nil), http.StatusNotFound, "not_found")
}

func TestGroupsAndDirectory(t *testing.T) {
	e := newEnv(t)
	require.Equal(t, http.StatusNoContent, e.postJSON(t, "me", "/api/v1/admin/groups", api.CreateGroupRequest{Name: "backend"}).StatusCode)
	require.Equal(t, http.StatusNoContent, e.do(t, "me", http.MethodPost, "/api/v1/admin/groups/backend/members/jack", nil).StatusCode)
	requireError(t, e.do(t, "jack", http.MethodPost, "/api/v1/admin/groups/backend/members/pete", nil), http.StatusForbidden, "forbidden")

	dir := decode[api.Directory](t, e.do(t, "pete", http.MethodGet, "/api/v1/directory", nil))
	require.ElementsMatch(t, []string{"me", "jack", "pete"}, dir.Users)
	require.Equal(t, []string{"jack"}, dir.Groups["backend"])

	resp := e.postJSON(t, "me", "/api/v1/messages", api.SendRequest{To: []string{"backend"}, Subject: "s", Body: "b", Kind: "info"})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Len(t, decode[api.MessageList](t, e.do(t, "jack", http.MethodGet, "/api/v1/messages", nil)).Messages, 1)

	require.Equal(t, http.StatusNoContent, e.do(t, "me", http.MethodDelete, "/api/v1/admin/groups/backend/members/jack", nil).StatusCode)
	dir = decode[api.Directory](t, e.do(t, "pete", http.MethodGet, "/api/v1/directory", nil))
	require.Empty(t, dir.Groups["backend"])
}

func TestRulesCRUD(t *testing.T) {
	e := newEnv(t)
	requireError(t, e.postJSON(t, "jack", "/api/v1/rules", api.Rule{Folder: "x"}), http.StatusBadRequest, "bad_request")
	requireError(t, e.postJSON(t, "jack", "/api/v1/rules", api.Rule{From: "me", Folder: "Sent"}), http.StatusBadRequest, "bad_request")

	r := decode[api.Rule](t, e.postJSON(t, "jack", "/api/v1/rules", api.Rule{From: "me", Folder: "a/b", MarkRead: true}))
	require.NotZero(t, r.ID)
	list := decode[api.RuleList](t, e.do(t, "jack", http.MethodGet, "/api/v1/rules", nil))
	require.Equal(t, []api.Rule{r}, list.Rules)

	requireError(t, e.do(t, "pete", http.MethodDelete, "/api/v1/rules/"+itoa(r.ID), nil), http.StatusNotFound, "not_found")
	require.Equal(t, http.StatusNoContent, e.do(t, "jack", http.MethodDelete, "/api/v1/rules/"+itoa(r.ID), nil).StatusCode)
	require.Empty(t, decode[api.RuleList](t, e.do(t, "jack", http.MethodGet, "/api/v1/rules", nil)).Rules)
}

func TestInitCreatesAdminOnce(t *testing.T) {
	cfg := Config{Team: "acme", DataDir: filepath.Join(t.TempDir(), "data")}
	tok, err := Init(cfg, "root")
	require.NoError(t, err)
	require.NotEmpty(t, tok)

	db, err := sqlite.Open(filepath.Join(cfg.DataDir, "tamx.db"))
	require.NoError(t, err)
	u, err := db.UserByToken(context.Background(), tok)
	require.NoError(t, err)
	require.True(t, u.Admin)
	require.NoError(t, db.Close())

	_, err = Init(cfg, "root2")
	require.Error(t, err)
}

func TestLoadConfigDefaults(t *testing.T) {
	p := filepath.Join(t.TempDir(), "server.toml")
	require.NoError(t, writeFile(p, "listen = \":9\"\ndata_dir = \"/d\"\nteam = \"acme\"\n"))
	cfg, err := LoadConfig(p)
	require.NoError(t, err)
	require.Equal(t, ":9", cfg.Listen)
	require.EqualValues(t, 64<<10, cfg.MaxBody)
	require.EqualValues(t, 50<<20, cfg.MaxAttachment)
	require.Equal(t, 10, cfg.MaxAttachments)
	require.False(t, cfg.TLSEnabled())
}

func TestHugeRequestBodyTooLarge(t *testing.T) {
	e := newEnv(t)
	resp := e.postJSON(t, "me", "/api/v1/messages", api.SendRequest{
		To: []string{"jack"}, Subject: "s", Body: strings.Repeat("x", 200*1024), Kind: "info",
	})
	requireError(t, resp, http.StatusRequestEntityTooLarge, "too_large")
}

func TestUnknownTeamInListFrom(t *testing.T) {
	e := newEnv(t)
	d := requireError(t, e.do(t, "jack", http.MethodGet, "/api/v1/messages?from=me@other", nil), http.StatusBadRequest, "unknown_team")
	require.Contains(t, d.Message, "acme")
}

func TestEscapedBodyAtLimitAccepted(t *testing.T) {
	e := newEnv(t)
	resp := e.postJSON(t, "me", "/api/v1/messages", api.SendRequest{
		To: []string{"jack"}, Subject: "s", Body: strings.Repeat("<", 64<<10), Kind: "info",
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)
}

func TestLoadConfigRejectsNegativeLimits(t *testing.T) {
	for _, key := range []string{"max_body", "max_attachment", "max_attachments"} {
		p := filepath.Join(t.TempDir(), "server.toml")
		require.NoError(t, writeFile(p, "team = \"acme\"\ndata_dir = \"/d\"\n"+key+" = -1\n"))
		_, err := LoadConfig(p)
		require.ErrorContains(t, err, key, key)
	}
}

func TestIgnoreRuleValidation(t *testing.T) {
	e := newEnv(t)
	requireError(t, e.postJSON(t, "jack", "/api/v1/rules", api.Rule{From: "me", Ignore: true, Folder: "Muted"}), http.StatusBadRequest, "bad_request")
	requireError(t, e.postJSON(t, "jack", "/api/v1/rules", api.Rule{From: "me", Ignore: true, MarkRead: true}), http.StatusBadRequest, "bad_request")

	r := decode[api.Rule](t, e.postJSON(t, "jack", "/api/v1/rules", api.Rule{From: "me", Ignore: true}))
	require.True(t, r.Ignore)
	list := decode[api.RuleList](t, e.do(t, "jack", http.MethodGet, "/api/v1/rules", nil))
	require.Equal(t, []api.Rule{r}, list.Rules)
}

func TestListResponseHasTo(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	pete, err := e.db.UserByToken(ctx, e.tokens["pete"])
	require.NoError(t, err)
	_, err = e.db.TouchEndpoint(ctx, pete.ID, "cli.laptop")
	require.NoError(t, err)
	require.NoError(t, e.db.CreateGroup(ctx, 0, "dev"))
	require.NoError(t, e.db.AddMember(ctx, 0, "dev", "jack"))
	e.sendAs(t, "me", "jack", "pete+cli.laptop", "dev")

	resp := e.do(t, "jack", http.MethodGet, "/api/v1/messages", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"to":["jack","pete+cli.laptop","dev"]`)
}

func TestListAllFoldersHTTP(t *testing.T) {
	e := newEnv(t)
	a := e.sendAs(t, "me", "jack")
	b := e.sendAs(t, "me", "jack")
	resp := e.postJSON(t, "jack", "/api/v1/messages/move", api.MoveRequest{IDs: []int64{b}, Folder: "Archive"})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	c := e.sendAs(t, "pete", "jack")
	d := e.sendAs(t, "jack", "pete")
	self := e.sendAs(t, "jack", "jack", "pete")

	resp = e.do(t, "jack", http.MethodGet, "/api/v1/messages?folder=*", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var got []int64
	for _, h := range decode[api.MessageList](t, resp).Messages {
		got = append(got, h.ID)
	}
	require.Equal(t, []int64{self, d, c, b, a}, got)
}
