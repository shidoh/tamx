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
	"runtime"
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
		To: []string{"jack"}, Subject: subject, Body: "b", Kind: "info",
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
			b := fmt.Sprintf(`{"to":["jack"],"subject":"during-%d","body":"b","kind":"info","attachments":[{"name":"f","sha256":%q}]}`, i, refs[0].SHA256)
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
	deadline := time.Now().Add(30 * time.Second)
	for sent.Load() < 3 { // make sure writes overlap the backup
		if werr.Load() != nil || time.Now().After(deadline) {
			stop.Store(true)
			wg.Wait()
			t.Fatalf("writer did not get going: sent %d, err %v", sent.Load(), werr.Load())
		}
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
	jack, err := snap.UserByToken(ctx, e.tokens["jack"])
	require.NoError(t, err)
	hdrs, err := snap.ListMessages(ctx, jack.ID, store.ListQuery{Limit: 10000})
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
	if runtime.GOOS != "windows" { // Windows has no Unix permission bits
		require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	}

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

	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	res, err := PruneBackups(dir, 0, "", now)
	require.NoError(t, err)
	require.Empty(t, res.Removed)

	res, err = PruneBackups(dir, 3, "", now)
	require.NoError(t, err)
	require.Len(t, res.Removed, 7)
	require.Empty(t, res.Future)

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	var left []string
	for _, en := range entries {
		left = append(left, en.Name())
	}
	want := append(append([]string{"blobs"}, others...), snaps[7:]...)
	sort.Strings(want)
	require.Equal(t, want, left)

	_, err = PruneBackups(dir, -1, "", now)
	require.Error(t, err)
}

func TestPruneKeepsCurrentAndReportsFuture(t *testing.T) {
	dir := t.TempDir()
	names := []string{"tamx-20261201T000000Z.db", "tamx-20261202T000000Z.db", "tamx-20991231T000000Z.db"}
	for _, n := range names {
		require.NoError(t, writeFile(filepath.Join(dir, n), "x"))
	}
	current := filepath.Join(dir, "tamx-20261203T000000Z.db")
	require.NoError(t, writeFile(current, "x"))
	now := time.Date(2026, 12, 3, 0, 0, 1, 0, time.UTC)

	res, err := PruneBackups(dir, 2, current, now)
	require.NoError(t, err)
	require.Equal(t, []string{filepath.Join(dir, names[2])}, res.Future)
	require.ElementsMatch(t, []string{filepath.Join(dir, names[0]), filepath.Join(dir, names[1])}, res.Removed)
	_, err = os.Stat(current)
	require.NoError(t, err)

	res, err = PruneBackups(dir, 1, current, now)
	require.NoError(t, err)
	require.Equal(t, []string{filepath.Join(dir, names[2])}, res.Removed, "keep 1 keeps only the current one")
	_, err = os.Stat(current)
	require.NoError(t, err)
}
