package sqlite

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/shidoh/tamx/internal/store"
	"github.com/stretchr/testify/require"
)

func openTest(t *testing.T) *DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "tamx.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestCreateUserAndToken(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)

	token, err := db.CreateUser(ctx, "ivan", true)
	require.NoError(t, err)
	u, err := db.UserByToken(ctx, token)
	require.NoError(t, err)
	require.Equal(t, "ivan", u.Name)
	require.True(t, u.Admin)

	var stored string
	require.NoError(t, db.sql.QueryRow(`SELECT token_hash FROM users WHERE name='ivan'`).Scan(&stored))
	require.NotEqual(t, token, stored)
	require.NotEmpty(t, stored)

	fresh, err := db.RotateToken(ctx, "ivan")
	require.NoError(t, err)
	require.NotEqual(t, token, fresh)
	_, err = db.UserByToken(ctx, token)
	require.ErrorIs(t, err, store.ErrUnauthorized)
	u, err = db.UserByToken(ctx, fresh)
	require.NoError(t, err)
	require.Equal(t, "ivan", u.Name)

	_, err = db.RotateToken(ctx, "ghost")
	require.ErrorIs(t, err, store.ErrNotFound)
	_, err = db.CreateUser(ctx, "Bad Name", false)
	require.Error(t, err)
}

func TestNameSharedBetweenUsersAndGroups(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	_, err := db.CreateUser(ctx, "ivan", false)
	require.NoError(t, err)
	require.ErrorIs(t, db.CreateGroup(ctx, "ivan"), store.ErrConflict)

	require.NoError(t, db.CreateGroup(ctx, "backend"))
	_, err = db.CreateUser(ctx, "backend", false)
	require.ErrorIs(t, err, store.ErrConflict)
	_, err = db.CreateUser(ctx, "ivan", false)
	require.ErrorIs(t, err, store.ErrConflict)
}

func TestResolveRecipients(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	for _, n := range []string{"ivan", "petr", "anna"} {
		_, err := db.CreateUser(ctx, n, false)
		require.NoError(t, err)
	}
	require.NoError(t, db.CreateGroup(ctx, "backend"))
	require.NoError(t, db.AddMember(ctx, "backend", "ivan"))
	require.NoError(t, db.AddMember(ctx, "backend", "petr"))

	ids, unknown, err := db.ResolveRecipients(ctx, []string{"ivan", "backend", "ghost", "petr"})
	require.NoError(t, err)
	require.Len(t, ids, 2)
	require.Equal(t, []string{"ghost"}, unknown)
}

func TestMembersAndDirectory(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	_, err := db.CreateUser(ctx, "ivan", false)
	require.NoError(t, err)
	_, err = db.CreateUser(ctx, "anna", false)
	require.NoError(t, err)
	require.NoError(t, db.CreateGroup(ctx, "backend"))
	require.NoError(t, db.CreateGroup(ctx, "empty"))
	require.NoError(t, db.AddMember(ctx, "backend", "ivan"))
	require.NoError(t, db.AddMember(ctx, "backend", "ivan")) // idempotent
	require.ErrorIs(t, db.AddMember(ctx, "backend", "ghost"), store.ErrNotFound)
	require.ErrorIs(t, db.AddMember(ctx, "nogroup", "ivan"), store.ErrNotFound)

	users, groups, err := db.Directory(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{"anna", "ivan"}, users)
	require.Equal(t, map[string][]string{"backend": {"ivan"}, "empty": {}}, groups)

	require.NoError(t, db.RemoveMember(ctx, "backend", "ivan"))
	_, groups, err = db.Directory(ctx)
	require.NoError(t, err)
	require.Empty(t, groups["backend"])
	require.ErrorIs(t, db.RemoveMember(ctx, "backend", "ivan"), store.ErrNotFound)
}

func TestUserByTokenUnknown(t *testing.T) {
	db := openTest(t)
	_, err := db.UserByToken(context.Background(), "nope")
	require.ErrorIs(t, err, store.ErrUnauthorized)
}
