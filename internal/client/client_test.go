package client_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/blob"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/server"
	"github.com/shidoh/tamx/internal/store/sqlite"
)

type env struct {
	url        string
	tokens     map[string]string
	blobPosts  *atomic.Int32
	httpServer *httptest.Server
}

func newEnv(t *testing.T, cfg server.Config) *env {
	t.Helper()
	dir := t.TempDir()
	db, err := sqlite.Open(filepath.Join(dir, "tamx.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	cfg.Team = "acme"
	cfg.DataDir = dir
	maxAtt := cfg.MaxAttachment
	if maxAtt == 0 {
		maxAtt = 50 << 20
	}
	blobs, err := blob.New(filepath.Join(dir, "blobs"), maxAtt)
	require.NoError(t, err)
	tokens := map[string]string{}
	for name, admin := range map[string]bool{"me": true, "jack": false} {
		tok, err := db.CreateUser(context.Background(), 0, name, admin)
		require.NoError(t, err)
		tokens[name] = tok
	}
	var posts atomic.Int32
	inner := server.New(cfg, db, blobs)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/blobs") {
			posts.Add(1)
		}
		inner.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return &env{url: srv.URL, tokens: tokens, blobPosts: &posts, httpServer: srv}
}

func (e *env) client(user string) *client.Client {
	return client.New(e.url, e.tokens[user], nil)
}

func TestSendFileRoundTrip(t *testing.T) {
	e := newEnv(t, server.Config{})
	ctx := context.Background()
	content := bytes.Repeat([]byte("# line of markdown\n"), 150*1024/19)
	path := filepath.Join(t.TempDir(), "notes.md")
	require.NoError(t, os.WriteFile(path, content, 0o600))

	me := e.client("me")
	ver, err := me.Version(ctx)
	require.NoError(t, err)
	ref, err := me.UploadFile(ctx, path, ver.MaxAttachment)
	require.NoError(t, err)
	sum := sha256.Sum256(content)
	require.Equal(t, "notes.md", ref.Name)
	require.Equal(t, hex.EncodeToString(sum[:]), ref.SHA256)
	require.EqualValues(t, len(content), ref.Size)

	sent, err := me.Send(ctx, api.SendRequest{
		To: []string{"jack"}, Subject: "doc", Body: "see file", Kind: "info",
		Attachments: []api.AttachmentRef{ref},
	})
	require.NoError(t, err)

	jack := e.client("jack")
	msg, err := jack.Get(ctx, sent.ID)
	require.NoError(t, err)
	require.Len(t, msg.Attachments, 1)
	var got bytes.Buffer
	require.NoError(t, jack.Download(ctx, msg.Attachments[0].SHA256, msg.Attachments[0].Size, &got))
	require.Equal(t, content, got.Bytes())

	list, err := jack.List(ctx, client.ListOptions{Unread: true})
	require.NoError(t, err)
	require.Len(t, list.Messages, 1)
	require.NoError(t, jack.MarkRead(ctx, sent.ID))
	list, err = jack.List(ctx, client.ListOptions{Unread: true})
	require.NoError(t, err)
	require.Empty(t, list.Messages)
}

func TestFileTooLargeBeforeUpload(t *testing.T) {
	e := newEnv(t, server.Config{MaxAttachment: 1024})
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "big.bin")
	require.NoError(t, os.WriteFile(path, make([]byte, 2048), 0o600))

	me := e.client("me")
	ver, err := me.Version(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 1024, ver.MaxAttachment)

	_, err = me.UploadFile(ctx, path, ver.MaxAttachment)
	require.ErrorIs(t, err, client.ErrFileTooLarge)
	require.Contains(t, err.Error(), "attachment big.bin is 2048 bytes, limit 1024")
	require.Zero(t, e.blobPosts.Load())
}

func TestAPIErrorDecoded(t *testing.T) {
	e := newEnv(t, server.Config{})
	_, err := e.client("me").Send(context.Background(), api.SendRequest{
		To: []string{"nobody"}, Subject: "s", Body: "b", Kind: "info",
	})
	var apiErr *client.APIError
	require.True(t, errors.As(err, &apiErr))
	require.Equal(t, http.StatusUnprocessableEntity, apiErr.Status)
	require.Equal(t, api.CodeUnknownRecipients, apiErr.Code)
	require.Equal(t, apiErr.Code+": "+apiErr.Message, apiErr.Error())
}

func TestNonJSONErrorBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "bad gateway", http.StatusBadGateway)
	}))
	t.Cleanup(srv.Close)
	_, err := client.New(srv.URL, "t", nil).Me(context.Background())
	var apiErr *client.APIError
	require.True(t, errors.As(err, &apiErr))
	require.Equal(t, 502, apiErr.Status)
	require.Equal(t, "http_502", apiErr.Code)
}

func TestHeadersAndTrailingSlash(t *testing.T) {
	var gotVer, gotAuth, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotVer, gotAuth, gotPath = r.Header.Get(api.VersionHeader), r.Header.Get("Authorization"), r.URL.Path
		_, _ = w.Write([]byte(`{"name":"me","team":"acme","admin":true}`))
	}))
	t.Cleanup(srv.Close)
	me, err := client.New(srv.URL+"/", "tok", nil).Me(context.Background())
	require.NoError(t, err)
	require.Equal(t, "me", me.Name)
	require.Equal(t, "1", gotVer)
	require.Equal(t, "Bearer tok", gotAuth)
	require.Equal(t, "/api/v1/me", gotPath)
}

func TestRulesDirectoryMoveAdmin(t *testing.T) {
	e := newEnv(t, server.Config{})
	ctx := context.Background()
	admin := e.client("me")

	tok, err := admin.AdminCreateUser(ctx, "pete", false)
	require.NoError(t, err)
	require.NotEmpty(t, tok)
	require.NoError(t, admin.AdminCreateGroup(ctx, "devs"))
	require.NoError(t, admin.AdminAddMember(ctx, "devs", "pete"))
	dir, err := admin.Directory(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{"pete"}, dir.Groups["devs"])
	require.NoError(t, admin.AdminRemoveMember(ctx, "devs", "pete"))
	rot, err := admin.AdminRotateToken(ctx, "pete")
	require.NoError(t, err)
	require.NotEqual(t, tok, rot)

	jack := e.client("jack")
	rule, err := jack.AddRule(ctx, api.Rule{From: "me", Folder: "Archive"})
	require.NoError(t, err)
	rules, err := jack.Rules(ctx)
	require.NoError(t, err)
	require.Len(t, rules.Rules, 1)
	require.NoError(t, jack.DeleteRule(ctx, rule.ID))
	rules, err = jack.Rules(ctx)
	require.NoError(t, err)
	require.Empty(t, rules.Rules)

	sent, err := admin.Send(ctx, api.SendRequest{To: []string{"jack"}, Subject: "s", Body: "b", Kind: "info"})
	require.NoError(t, err)
	_, err = jack.Move(ctx, []int64{sent.ID}, nil, "Archive")
	require.NoError(t, err)
	list, err := jack.List(ctx, client.ListOptions{Folder: "Archive"})
	require.NoError(t, err)
	require.Len(t, list.Messages, 1)
}

func TestEndpointHeaderAndAll(t *testing.T) {
	var gotEndpoint, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotEndpoint, gotQuery = r.Header.Get(api.EndpointHeader), r.URL.RawQuery
		_, _ = w.Write([]byte(`{"messages":[]}`))
	}))
	t.Cleanup(srv.Close)
	plain := client.New(srv.URL, "tok", nil)
	withEP := plain.WithEndpoint("cli.laptop")

	_, err := withEP.List(context.Background(), client.ListOptions{All: true})
	require.NoError(t, err)
	require.Equal(t, "cli.laptop", gotEndpoint)
	require.Equal(t, "all=true", gotQuery)

	_, err = plain.List(context.Background(), client.ListOptions{})
	require.NoError(t, err)
	require.Empty(t, gotEndpoint, "WithEndpoint must not change the original client")
	require.Empty(t, gotQuery)
}
