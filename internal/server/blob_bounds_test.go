package server

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestPendingUploadQuota(t *testing.T) {
	e := newEnvCfg(t, func(c *Config) { c.MaxPendingUploads = 2 })
	a := e.upload(t, "me", "first")
	e.upload(t, "me", "second")

	resp := e.do(t, "me", http.MethodPost, "/api/v1/blobs", strings.NewReader("third"))
	d := requireError(t, resp, http.StatusTooManyRequests, "too_many_uploads")
	require.Contains(t, d.Message, "2")

	// Another user has his own quota.
	e.upload(t, "jack", "his own")

	// Sending one of them frees a place.
	require.Equal(t, http.StatusOK, e.postJSON(t, "me", "/api/v1/messages", letterWith("jack", "a.txt", a.SHA256)).StatusCode)
	e.upload(t, "me", "third")
}

func TestLoadConfigMaxPendingUploads(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "s.toml")
	require.NoError(t, writeFile(p, "team = \"acme\"\ndata_dir = \"/d\"\n"))
	cfg, err := LoadConfig(p)
	require.NoError(t, err)
	require.Equal(t, 20, cfg.MaxPendingUploads)

	require.NoError(t, writeFile(p, "team = \"acme\"\ndata_dir = \"/d\"\nmax_pending_uploads = -1\n"))
	_, err = LoadConfig(p)
	require.ErrorContains(t, err, "max_pending_uploads")
}

func TestGCBlobs(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	kept := e.upload(t, "me", "sent with a letter")
	require.Equal(t, http.StatusOK, e.postJSON(t, "me", "/api/v1/messages", letterWith("jack", "k.txt", kept.SHA256)).StatusCode)
	orphan := e.upload(t, "me", "never sent")
	blobPath := func(sha string) string { return filepath.Join(e.dir, "blobs", sha[:2], sha) }

	// Fresh: nothing is old enough yet.
	res, err := GCBlobs(ctx, e.cfg, 24*time.Hour, time.Now())
	require.NoError(t, err)
	require.Zero(t, res.Removed)
	require.FileExists(t, blobPath(orphan.SHA256))

	// Two days later the unsent upload goes, the attached one stays.
	res, err = GCBlobs(ctx, e.cfg, 24*time.Hour, time.Now().Add(48*time.Hour))
	require.NoError(t, err)
	require.Equal(t, 1, res.Removed)
	require.NoFileExists(t, blobPath(orphan.SHA256))
	require.FileExists(t, blobPath(kept.SHA256))
	n, err := e.db.PendingUploads(ctx, userID(t, e, "me"))
	require.NoError(t, err)
	require.Zero(t, n, "the upload record of a removed blob is removed too")

	// The removed blob can be uploaded again and sent.
	again := e.upload(t, "me", "never sent")
	require.Equal(t, http.StatusOK, e.postJSON(t, "me", "/api/v1/messages", letterWith("jack", "o.txt", again.SHA256)).StatusCode)
}

func TestRemoveStaleTemps(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(e.dir, "blobs")
	old := filepath.Join(dir, ".put-old")
	fresh := filepath.Join(dir, ".put-fresh")
	other := filepath.Join(dir, "keep-me")
	for _, p := range []string{old, fresh, other} {
		require.NoError(t, writeFile(p, "x"))
	}
	past := time.Now().Add(-2 * time.Hour)
	require.NoError(t, os.Chtimes(old, past, past))
	require.NoError(t, os.Chtimes(other, past, past))

	removed, err := e.blobs.RemoveStaleTemps(time.Hour, time.Now())
	require.NoError(t, err)
	require.Equal(t, 1, removed)
	require.NoFileExists(t, old)
	require.FileExists(t, fresh)
	require.FileExists(t, other)
}

func userID(t *testing.T, e *env, name string) int64 {
	t.Helper()
	u, err := e.db.UserByToken(context.Background(), e.tokens[name])
	require.NoError(t, err)
	return u.ID
}

// At the limit, uploading content already pending is accepted (CLI and MCP upload again
// before every send), and a letter with it goes out. A new content is refused and leaves
// no file behind.
func TestPendingUploadQuotaReupload(t *testing.T) {
	e := newEnvCfg(t, func(c *Config) { c.MaxPendingUploads = 2 })
	a := e.upload(t, "jack", "first")
	e.upload(t, "jack", "second")

	again := e.upload(t, "jack", "first")
	require.Equal(t, a.SHA256, again.SHA256)
	n, err := e.db.PendingUploads(context.Background(), userID(t, e, "jack"))
	require.NoError(t, err)
	require.Equal(t, 2, n, "a repeated upload adds no record")
	require.Equal(t, http.StatusOK, e.postJSON(t, "jack", "/api/v1/messages", letterWith("pete", "a.txt", again.SHA256)).StatusCode)

	e.upload(t, "jack", "third")
	before := blobFiles(t, e)
	resp := e.do(t, "jack", http.MethodPost, "/api/v1/blobs", strings.NewReader("fourth"))
	requireError(t, resp, http.StatusTooManyRequests, "too_many_uploads")
	require.Equal(t, before, blobFiles(t, e), "a refused upload leaves no file")
}

// A refused upload of content someone else has keeps that content's file.
func TestPendingUploadQuotaKeepsSharedFile(t *testing.T) {
	e := newEnvCfg(t, func(c *Config) { c.MaxPendingUploads = 1 })
	e.upload(t, "jack", "mine")
	shared := e.upload(t, "pete", "shared")
	requireError(t, e.do(t, "jack", http.MethodPost, "/api/v1/blobs", strings.NewReader("shared")),
		http.StatusTooManyRequests, "too_many_uploads")
	require.True(t, e.blobs.Has(shared.SHA256))
}

// blobFiles lists every file under the blob directory, temp files included.
func blobFiles(t *testing.T, e *env) []string {
	t.Helper()
	var out []string
	root := filepath.Join(e.dir, "blobs")
	require.NoError(t, filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			out = append(out, p)
		}
		return err
	}))
	return out
}

// gc clears an old upload record even when the blob is carried by someone else's letter,
// and keeps the file that letter needs.
func TestGCClearsUploadOfSharedBlob(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	x := e.upload(t, "jack", "the same report")
	e.upload(t, "pete", "the same report")
	require.Equal(t, http.StatusOK, e.postJSON(t, "pete", "/api/v1/messages", letterWith("me", "r.txt", x.SHA256)).StatusCode)

	_, err := GCBlobs(ctx, e.cfg, 24*time.Hour, time.Now().Add(30*24*time.Hour))
	require.NoError(t, err)
	n, err := e.db.PendingUploads(ctx, userID(t, e, "jack"))
	require.NoError(t, err)
	require.Zero(t, n)
	require.True(t, e.blobs.Has(x.SHA256), "the letter still carries it")

	// An old record goes even when the file was just written again by someone else.
	y := e.upload(t, "jack", "uploaded again later")
	later := time.Now().Add(60 * 24 * time.Hour)
	require.NoError(t, os.Chtimes(filepath.Join(e.dir, "blobs", y.SHA256[:2], y.SHA256), later, later))
	_, err = GCBlobs(ctx, e.cfg, 24*time.Hour, later)
	require.NoError(t, err)
	n, err = e.db.PendingUploads(ctx, userID(t, e, "jack"))
	require.NoError(t, err)
	require.Zero(t, n)
	require.True(t, e.blobs.Has(y.SHA256), "a fresh file is not removed")
}
