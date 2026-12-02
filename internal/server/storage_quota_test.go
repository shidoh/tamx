package server

import (
	"bytes"
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

// The quota counts the attachments of a user's existing letters plus his uploads not sent yet.
func TestStorageQuota(t *testing.T) {
	e := newEnvCfg(t, func(c *Config) { c.MaxUserStorage = 10 })
	sent := e.upload(t, "jack", "aaaaa")
	resp := e.postJSON(t, "jack", "/api/v1/messages", letterWith("pete", "a.txt", sent.SHA256))
	require.Equal(t, http.StatusOK, resp.StatusCode)
	ref := decode[api.MessageRef](t, resp)
	e.upload(t, "jack", "bbbbb")

	before := blobFiles(t, e)
	d := requireError(t, e.do(t, "jack", http.MethodPost, "/api/v1/blobs", strings.NewReader("c")),
		http.StatusRequestEntityTooLarge, api.CodeStorageQuota)
	require.Equal(t, "storage quota exceeded: 10 B used of 10 B, this file needs 1 B; "+
		"an administrator can delete old letters for everyone or raise max_user_storage", d.Message)
	require.Equal(t, before, blobFiles(t, e), "a refused upload leaves no file")

	// Uploading again what he already holds adds nothing and is accepted.
	e.upload(t, "jack", "bbbbb")
	e.upload(t, "jack", "aaaaa")
	// Another user has his own quota.
	e.upload(t, "pete", "ccccc")

	// Deleting the letter for everyone frees its attachments once gc has dropped the upload
	// records (until then a recent upload counts as pending).
	_, err := GCBlobs(context.Background(), e.cfg, 24*time.Hour, time.Now().Add(48*time.Hour))
	require.NoError(t, err)
	e.upload(t, "jack", "bbbbb")
	requireError(t, e.do(t, "jack", http.MethodPost, "/api/v1/blobs", strings.NewReader("c")),
		http.StatusRequestEntityTooLarge, api.CodeStorageQuota)
	del := e.do(t, "me", http.MethodPost, "/api/v1/messages/delete",
		strings.NewReader(`{"ids":[`+itoa(ref.ID)+`],"everyone":true}`))
	require.Equal(t, http.StatusOK, del.StatusCode)
	e.upload(t, "jack", "c")
}

// The same content in several letters is stored once and counted once.
func TestStorageQuotaCountsContentOnce(t *testing.T) {
	e := newEnvCfg(t, func(c *Config) { c.MaxUserStorage = 10 })
	for range 3 {
		ref := e.upload(t, "jack", "aaaaa")
		require.Equal(t, http.StatusOK, e.postJSON(t, "jack", "/api/v1/messages", letterWith("pete", "a.txt", ref.SHA256)).StatusCode)
	}
	e.upload(t, "jack", "bbbbb")
	requireError(t, e.do(t, "jack", http.MethodPost, "/api/v1/blobs", strings.NewReader("c")),
		http.StatusRequestEntityTooLarge, api.CodeStorageQuota)
}

func TestStorageQuotaUnlimited(t *testing.T) {
	e := newEnvCfg(t, func(c *Config) { c.MaxUserStorage = -1 })
	for i := range 3 {
		e.upload(t, "jack", strings.Repeat("x", 1000+i))
	}
}

func TestStorageQuotaDefault(t *testing.T) {
	e := newEnv(t)
	require.Equal(t, int64(1<<30), e.cfg.MaxUserStorage)
	e.upload(t, "jack", string(bytes.Repeat([]byte("y"), 4096)))
}

func TestLoadConfigMaxUserStorage(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.toml")
	base := "team = \"acme\"\ndata_dir = \"/d\"\n"
	require.NoError(t, writeFile(p, base))
	cfg, err := LoadConfig(p)
	require.NoError(t, err)
	require.Equal(t, int64(1<<30), cfg.MaxUserStorage)

	require.NoError(t, writeFile(p, base+"max_user_storage = -1\n"))
	cfg, err = LoadConfig(p)
	require.NoError(t, err)
	require.Equal(t, int64(-1), cfg.MaxUserStorage)

	require.NoError(t, writeFile(p, base+"max_user_storage = -2\n"))
	_, err = LoadConfig(p)
	require.ErrorContains(t, err, "max_user_storage")
}

func TestFormatSize(t *testing.T) {
	for in, want := range map[int64]string{
		0: "0 B", 1023: "1023 B", 1024: "1.0 KiB", 1536: "1.5 KiB",
		50 << 20: "50.0 MiB", 1 << 30: "1.0 GiB", 3 << 40: "3.0 TiB",
	} {
		require.Equal(t, want, formatSize(in), in)
	}
}
