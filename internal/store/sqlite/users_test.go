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

	token, err := db.CreateUser(ctx, 0, "ivan", true)
	require.NoError(t, err)
	u, err := db.UserByToken(ctx, token)
	require.NoError(t, err)
	require.Equal(t, "ivan", u.Name)
	require.True(t, u.Admin)

	var stored string
	require.NoError(t, db.sql.QueryRow(`SELECT token_hash FROM users WHERE name='ivan'`).Scan(&stored))
	require.NotEqual(t, token, stored)
	require.NotEmpty(t, stored)

	fresh, err := db.RotateToken(ctx, 0, "ivan")
	require.NoError(t, err)
	require.NotEqual(t, token, fresh)
	_, err = db.UserByToken(ctx, token)
	require.ErrorIs(t, err, store.ErrUnauthorized)
	u, err = db.UserByToken(ctx, fresh)
	require.NoError(t, err)
	require.Equal(t, "ivan", u.Name)

	_, err = db.RotateToken(ctx, 0, "ghost")
	require.ErrorIs(t, err, store.ErrNotFound)
	_, err = db.CreateUser(ctx, 0, "Bad Name", false)
	require.Error(t, err)
}

func TestNameSharedBetweenUsersAndGroups(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	_, err := db.CreateUser(ctx, 0, "ivan", false)
	require.NoError(t, err)
	require.ErrorIs(t, db.CreateGroup(ctx, 0, "ivan"), store.ErrConflict)

	require.NoError(t, db.CreateGroup(ctx, 0, "backend"))
	_, err = db.CreateUser(ctx, 0, "backend", false)
	require.ErrorIs(t, err, store.ErrConflict)
	_, err = db.CreateUser(ctx, 0, "ivan", false)
	require.ErrorIs(t, err, store.ErrConflict)
}

func TestMembersAndDirectory(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	_, err := db.CreateUser(ctx, 0, "ivan", false)
	require.NoError(t, err)
	_, err = db.CreateUser(ctx, 0, "anna", false)
	require.NoError(t, err)
	require.NoError(t, db.CreateGroup(ctx, 0, "backend"))
	require.NoError(t, db.CreateGroup(ctx, 0, "empty"))
	require.NoError(t, db.AddMember(ctx, 0, "backend", "ivan"))
	require.NoError(t, db.AddMember(ctx, 0, "backend", "ivan")) // idempotent
	require.ErrorIs(t, db.AddMember(ctx, 0, "backend", "ghost"), store.ErrNotFound)
	require.ErrorIs(t, db.AddMember(ctx, 0, "nogroup", "ivan"), store.ErrNotFound)

	users, groups, err := db.Directory(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{"anna", "ivan"}, users)
	require.Equal(t, []store.Group{
		{Name: "backend", Managers: []string{}, Members: []string{"ivan"}},
		{Name: "empty", Managers: []string{}, Members: []string{}},
	}, groups)

	require.NoError(t, db.RemoveMember(ctx, 0, "backend", "ivan"))
	_, groups, err = db.Directory(ctx)
	require.NoError(t, err)
	require.Equal(t, "backend", groups[0].Name)
	require.Empty(t, groups[0].Members)
	require.ErrorIs(t, db.RemoveMember(ctx, 0, "backend", "ivan"), store.ErrNotFound)
}

func TestUserByTokenUnknown(t *testing.T) {
	db := openTest(t)
	_, err := db.UserByToken(context.Background(), "nope")
	require.ErrorIs(t, err, store.ErrUnauthorized)
}
