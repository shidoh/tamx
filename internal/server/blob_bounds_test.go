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
	e.upload(t, "ivan", "his own")

	// Sending one of them frees a place.
	require.Equal(t, http.StatusOK, e.postJSON(t, "me", "/api/v1/messages", letterWith("ivan", "a.txt", a.SHA256)).StatusCode)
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
	require.Equal(t, http.StatusOK, e.postJSON(t, "me", "/api/v1/messages", letterWith("ivan", "k.txt", kept.SHA256)).StatusCode)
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
	require.Equal(t, http.StatusOK, e.postJSON(t, "me", "/api/v1/messages", letterWith("ivan", "o.txt", again.SHA256)).StatusCode)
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
