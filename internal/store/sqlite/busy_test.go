package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

// openTwo opens one database file twice, as the server and "tamx admin blobs gc" do.
func openTwo(t *testing.T) (db, other *DB) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tamx.db")
	for _, p := range []**DB{&db, &other} {
		h, err := Open(path)
		require.NoError(t, err)
		t.Cleanup(func() { _ = h.Close() })
		*p = h
	}
	return db, other
}

// holdWriteLock starts a write on db and returns the function that commits it.
func holdWriteLock(t *testing.T, db *DB) (release func()) {
	t.Helper()
	tx, err := db.sql.BeginTx(context.Background(), nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback() })
	_, err = tx.Exec(`INSERT INTO blob_uploads(user_id, sha256, created_at) SELECT MIN(id), 'held', '2026-01-01T00:00:00Z' FROM users`)
	require.NoError(t, err)
	return func() { _ = tx.Commit() }
}

// An operation that reads before it writes must wait for another process's write to end, not
// fail with "database is locked" at once.
func TestReadThenWriteWaitsForAnotherProcess(t *testing.T) {
	ctx := context.Background()
	db, other := openTwo(t)
	u := seedUsers(t, db, "me", "jack")
	letter := send(t, db, u["me"], model.KindRequest, "jack")
	me := store.User{ID: u["me"], Name: "me"}

	for _, tc := range []struct {
		name string
		op   func() error
	}{
		{"create message", func() error {
			_, err := db.CreateMessage(ctx, store.NewMessage{SenderID: u["me"], To: []string{"jack"}, Subject: "s", Body: "b", Kind: model.KindInfo}, nil)
			return err
		}},
		{"add rule", func() error {
			_, err := db.AddRule(ctx, u["me"], model.Rule{Cond: model.Condition{From: "jack"}, Act: model.Action{Folder: "Work"}})
			return err
		}},
		{"close thread", func() error { return db.CloseThread(ctx, me, letter.ID, "done") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			release := holdWriteLock(t, other)
			timer := time.AfterFunc(200*time.Millisecond, release)
			defer timer.Stop()
			start := time.Now()
			err := tc.op()
			require.NoError(t, err, "failed after %s", time.Since(start))
			_, err = other.sql.Exec(`DELETE FROM blob_uploads WHERE sha256='held'`)
			require.NoError(t, err)
		})
	}
}

// What only reads must not queue behind another process's write: it answers while the write lock is held.
func TestReadsDoNotWaitForAnotherProcess(t *testing.T) {
	db, other := openTwo(t)
	u := seedUsers(t, db, "me", "jack")
	require.NoError(t, db.CreateGroup(context.Background(), 0, "backend"))
	send(t, db, u["me"], model.KindInfo, "jack")
	touch(t, db, u["me"], "cli.laptop")

	for _, tc := range []struct {
		name string
		op   func(ctx context.Context) error
	}{
		{"list with counts", func(ctx context.Context) error {
			hs, total, _, err := db.ListMessagesCounted(ctx, u["jack"], store.ListQuery{})
			if err == nil {
				require.Len(t, hs, 1)
				require.Equal(t, 1, total)
			}
			return err
		}},
		{"groups", func(ctx context.Context) error {
			gs, err := db.Groups(ctx)
			if err == nil {
				require.Len(t, gs, 1)
			}
			return err
		}},
		{"endpoint seen a moment ago", func(ctx context.Context) error {
			_, err := db.TouchEndpoint(ctx, u["me"], "cli.laptop")
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			release := holdWriteLock(t, other)
			defer func() {
				release()
				_, err := other.sql.Exec(`DELETE FROM blob_uploads WHERE sha256='held'`)
				require.NoError(t, err)
			}()
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			require.NoError(t, tc.op(ctx))
		})
	}
}

// gc asks about every old blob in the store; one a letter still carries must cost it a read,
// not the write lock the server needs.
func TestForgetBlobUploadsOnlyReadsForCarriedBlob(t *testing.T) {
	db, other := openTwo(t)
	u := seedUsers(t, db, "me", "jack")
	_, err := db.CreateMessage(context.Background(), store.NewMessage{
		SenderID: u["me"], To: []string{"jack"}, Subject: "s", Body: "b", Kind: model.KindInfo,
		Attachments: []model.Attachment{{Name: "a.txt", SHA256: "carried", Size: 1}},
	}, nil)
	require.NoError(t, err)
	defer holdWriteLock(t, other)()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	removed, err := db.ForgetBlobUploads(ctx, "carried", time.Now(), func() error {
		t.Error("removed a blob a letter carries")
		return nil
	})
	require.NoError(t, err)
	require.False(t, removed)
}

// A carried blob is left alone, but its old upload records are still dropped.
func TestForgetBlobUploadsDropsOldRecordOfCarriedBlob(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "jack")
	require.NoError(t, db.ClaimBlobUpload(ctx, u["jack"], "carried", 1, store.UploadLimits{MaxPending: 5, MaxStorage: -1}))
	_, err := db.CreateMessage(ctx, store.NewMessage{
		SenderID: u["me"], To: []string{"me"}, Subject: "s", Body: "b", Kind: model.KindInfo,
		Attachments: []model.Attachment{{Name: "a.txt", SHA256: "carried", Size: 1}},
	}, nil)
	require.NoError(t, err)

	removed, err := db.ForgetBlobUploads(ctx, "carried", time.Now().Add(time.Hour), func() error {
		t.Error("removed a blob a letter carries")
		return nil
	})
	require.NoError(t, err)
	require.False(t, removed)
	pending, err := db.PendingUploads(ctx, u["jack"])
	require.NoError(t, err)
	require.Zero(t, pending)
}

// An upload another process commits after gc's first look at the blob must still save the file.
func TestForgetBlobUploadsRechecksUnderWriteLock(t *testing.T) {
	ctx := context.Background()
	db, other := openTwo(t)
	seedUsers(t, db, "me")
	release := holdWriteLock(t, other) // an upload of "held", not committed yet: db sees an orphan
	timer := time.AfterFunc(200*time.Millisecond, release)
	defer timer.Stop()

	cutoff := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC) // the record is younger than this
	removed, err := db.ForgetBlobUploads(ctx, "held", cutoff, func() error {
		t.Error("removed a blob that has just been uploaded")
		return nil
	})
	require.NoError(t, err)
	require.False(t, removed)
}

// A second upload before sending makes the pending record fresh again.
func TestGCLeavesReuploadedBlob(t *testing.T) {
	ctx := context.Background()
	db, other := openTwo(t)
	users := seedUsers(t, db, "me", "jack")
	me := users["me"]
	limits := store.UploadLimits{MaxPending: 1, MaxStorage: 1}
	require.NoError(t, db.ClaimBlobUpload(ctx, users["jack"], "again", 1, limits))
	require.NoError(t, db.ClaimBlobUpload(ctx, me, "again", 1, limits))
	_, err := db.sql.Exec("UPDATE blob_uploads SET created_at='2025-01-01T00:00:00Z'")
	require.NoError(t, err)
	require.NoError(t, db.ClaimBlobUpload(ctx, me, "again", 1, limits))
	_, err = other.ForgetUploadsBefore(ctx, time.Now().Add(-24*time.Hour))
	require.NoError(t, err)
	ok, err := db.CanAttach(ctx, me, "again")
	require.NoError(t, err)
	require.True(t, ok, "the sender should still be able to attach a fresh upload")
	ok, err = db.CanAttach(ctx, users["jack"], "again")
	require.NoError(t, err)
	require.False(t, ok, "another user's claim must still expire")
}
