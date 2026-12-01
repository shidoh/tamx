package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/store"
	"github.com/shidoh/tamx/internal/store/sqlite"
)

var snapshotName = regexp.MustCompile(`^tamx-\d{8}T\d{6}Z\.db$`)

func (e *env) uploadBlob(t *testing.T, size int) api.BlobRef {
	t.Helper()
	data := make([]byte, size)
	_, err := rand.Read(data)
	require.NoError(t, err)
	resp := e.do(t, "me", http.MethodPost, "/api/v1/blobs", bytes.NewReader(data))
	require.Equal(t, http.StatusOK, resp.StatusCode)
	return decode[api.BlobRef](t, resp)
}

func (e *env) sendWithAttachment(t *testing.T, subject string, ref api.BlobRef) {
	t.Helper()
	resp := e.postJSON(t, "me", "/api/v1/messages", api.SendRequest{
		To: []string{"ivan"}, Subject: subject, Body: "b", Kind: "info",
		Attachments: []api.AttachmentRef{{Name: "f.bin", SHA256: ref.SHA256}},
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)
}

func TestBackupConsistentWhileServing(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	const before = 5
	refs := make([]api.BlobRef, before)
	for i := range refs {
		refs[i] = e.uploadBlob(t, 32<<10)
		e.sendWithAttachment(t, fmt.Sprintf("before-%d", i), refs[i])
	}

	// A writer keeps sending letters (reusing a stored attachment) while the backup runs.
	var (
		stop   atomic.Bool
		wg     sync.WaitGroup
		sent   atomic.Int64
		werr   atomic.Value
		client = &http.Client{Timeout: 10 * time.Second}
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; !stop.Load(); i++ {
			b := fmt.Sprintf(`{"to":["ivan"],"subject":"during-%d","body":"b","kind":"info","attachments":[{"name":"f","sha256":%q}]}`, i, refs[0].SHA256)
			req, _ := http.NewRequest(http.MethodPost, e.srv.URL+"/api/v1/messages", bytes.NewBufferString(b))
			req.Header.Set("Authorization", "Bearer "+e.tokens["me"])
			resp, err := client.Do(req)
			if err != nil {
				werr.Store(err)
				return
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				werr.Store(fmt.Errorf("status %d", resp.StatusCode))
				return
			}
			sent.Add(1)
		}
	}()
	for sent.Load() < 3 { // make sure writes overlap the backup
		time.Sleep(time.Millisecond)
	}

	out := filepath.Join(t.TempDir(), "backup")
	now := time.Now()
	ackedBefore := sent.Load() // acknowledged, so committed, before the snapshot started
	res, err := backupAt(ctx, e.cfg, out, now)
	stop.Store(true)
	wg.Wait()
	ackedTotal := sent.Load() // every letter the writer got committed, during the backup or after it
	require.NoError(t, err)
	require.Nil(t, werr.Load())
	require.Equal(t, out, filepath.Dir(res.DBFile))
	require.Regexp(t, snapshotName, filepath.Base(res.DBFile))
	require.Equal(t, before, res.BlobsTotal)
	require.Equal(t, before, res.BlobsCopied)

	snap, err := sqlite.Open(res.DBFile)
	require.NoError(t, err)
	t.Cleanup(func() { _ = snap.Close() })
	ivan, err := snap.UserByToken(ctx, e.tokens["ivan"])
	require.NoError(t, err)
	hdrs, err := snap.ListMessages(ctx, ivan.ID, store.ListQuery{Limit: 10000})
	require.NoError(t, err)
	subjects := map[string]bool{}
	for _, h := range hdrs {
		subjects[h.Subject] = true
	}
	for i := 0; i < before; i++ {
		require.True(t, subjects[fmt.Sprintf("before-%d", i)], "letter before-%d missing in snapshot", i)
	}
	require.GreaterOrEqual(t, int64(len(hdrs)), before+ackedBefore,
		"snapshot must include every letter acknowledged before the backup started")
	require.LessOrEqual(t, int64(len(hdrs)), before+ackedTotal,
		"snapshot cannot hold more letters than the writer ever committed")
	info, err := os.Stat(res.DBFile)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o640), info.Mode().Perm())

	for _, r := range refs {
		data, err := os.ReadFile(filepath.Join(out, "blobs", r.SHA256[:2], r.SHA256))
		require.NoError(t, err)
		sum := sha256.Sum256(data)
		require.Equal(t, r.SHA256, hex.EncodeToString(sum[:]))
	}

	res2, err := backupAt(ctx, e.cfg, out, now.Add(time.Second))
	require.NoError(t, err)
	require.NotEqual(t, res.DBFile, res2.DBFile)
	require.Equal(t, before, res2.BlobsTotal)
	require.Zero(t, res2.BlobsCopied)

	_, err = backupAt(ctx, e.cfg, out, now.Add(time.Second))
	require.ErrorContains(t, err, "exists")
}

func TestBackupMissingDatabase(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")
	require.NoError(t, os.MkdirAll(data, 0o750))
	_, err := Backup(context.Background(), Config{Team: "acme", DataDir: data}, t.TempDir())
	require.Error(t, err)
	_, statErr := os.Stat(filepath.Join(data, "tamx.db"))
	require.True(t, os.IsNotExist(statErr), "backup must not create a database")
}

func TestBackupKeep(t *testing.T) {
	dir := t.TempDir()
	var snaps []string
	for i := 1; i <= 10; i++ {
		name := fmt.Sprintf("tamx-202612%02dT010203Z.db", i)
		snaps = append(snaps, name)
		require.NoError(t, writeFile(filepath.Join(dir, name), "x"))
	}
	others := []string{"tamx-notes.db", "other.db", "tamx-20261201T010203Z.db.tmp", "tamx-20200101T000000Z.txt"}
	for _, n := range others {
		require.NoError(t, writeFile(filepath.Join(dir, n), "x"))
	}
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "blobs", "ab"), 0o750))

	removed, err := PruneBackups(dir, 0)
	require.NoError(t, err)
	require.Empty(t, removed)

	removed, err = PruneBackups(dir, 3)
	require.NoError(t, err)
	require.Len(t, removed, 7)

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	var left []string
	for _, en := range entries {
		left = append(left, en.Name())
	}
	want := append(append([]string{"blobs"}, others...), snaps[7:]...)
	sort.Strings(want)
	require.Equal(t, want, left)

	_, err = PruneBackups(dir, -1)
	require.Error(t, err)
}
