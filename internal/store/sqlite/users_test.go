package sqlite

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/shidoh/tamx/internal/model"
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

	token, err := db.CreateUser(ctx, 0, "jack", true)
	require.NoError(t, err)
	u, err := db.UserByToken(ctx, token)
	require.NoError(t, err)
	require.Equal(t, "jack", u.Name)
	require.True(t, u.Admin)

	var stored string
	require.NoError(t, db.sql.QueryRow(`SELECT token_hash FROM users WHERE name='jack'`).Scan(&stored))
	require.NotEqual(t, token, stored)
	require.NotEmpty(t, stored)

	fresh, err := db.RotateToken(ctx, 0, "jack")
	require.NoError(t, err)
	require.NotEqual(t, token, fresh)
	_, err = db.UserByToken(ctx, token)
	require.ErrorIs(t, err, store.ErrUnauthorized)
	u, err = db.UserByToken(ctx, fresh)
	require.NoError(t, err)
	require.Equal(t, "jack", u.Name)

	_, err = db.RotateToken(ctx, 0, "ghost")
	require.ErrorIs(t, err, store.ErrNotFound)
	_, err = db.CreateUser(ctx, 0, "Bad Name", false)
	require.Error(t, err)
}

func TestNameSharedBetweenUsersAndGroups(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	_, err := db.CreateUser(ctx, 0, "jack", false)
	require.NoError(t, err)
	require.ErrorIs(t, db.CreateGroup(ctx, 0, "jack"), store.ErrConflict)

	require.NoError(t, db.CreateGroup(ctx, 0, "backend"))
	_, err = db.CreateUser(ctx, 0, "backend", false)
	require.ErrorIs(t, err, store.ErrConflict)
	_, err = db.CreateUser(ctx, 0, "jack", false)
	require.ErrorIs(t, err, store.ErrConflict)
}

func TestMembersAndDirectory(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	_, err := db.CreateUser(ctx, 0, "jack", false)
	require.NoError(t, err)
	_, err = db.CreateUser(ctx, 0, "alex", false)
	require.NoError(t, err)
	require.NoError(t, db.CreateGroup(ctx, 0, "backend"))
	require.NoError(t, db.CreateGroup(ctx, 0, "empty"))
	require.NoError(t, db.AddMember(ctx, 0, "backend", "jack"))
	require.NoError(t, db.AddMember(ctx, 0, "backend", "jack")) // idempotent
	require.ErrorIs(t, db.AddMember(ctx, 0, "backend", "ghost"), store.ErrNotFound)
	require.ErrorIs(t, db.AddMember(ctx, 0, "nogroup", "jack"), store.ErrNotFound)

	users, groups, err := db.Directory(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{"alex", "jack"}, users)
	require.Equal(t, []store.Group{
		{Name: "backend", Post: model.PostAnyone, Managers: []string{}, Members: []string{"jack"}},
		{Name: "empty", Post: model.PostAnyone, Managers: []string{}, Members: []string{}},
	}, groups)

	require.NoError(t, db.RemoveMember(ctx, 0, "backend", "jack"))
	_, groups, err = db.Directory(ctx)
	require.NoError(t, err)
	require.Equal(t, "backend", groups[0].Name)
	require.Empty(t, groups[0].Members)
	require.ErrorIs(t, db.RemoveMember(ctx, 0, "backend", "jack"), store.ErrNotFound)
}

func TestUserByTokenUnknown(t *testing.T) {
	db := openTest(t)
	_, err := db.UserByToken(context.Background(), "nope")
	require.ErrorIs(t, err, store.ErrUnauthorized)
}

func TestUserByID(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	token, err := db.CreateUser(ctx, 0, "sam", true)
	require.NoError(t, err)
	created, err := db.UserByToken(ctx, token)
	require.NoError(t, err)

	u, err := db.UserByID(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, created.ID, u.ID)
	require.Equal(t, "sam", u.Name)
	require.True(t, u.Admin)
}

func TestUserByIDDisabled(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	token, err := db.CreateUser(ctx, 0, "sam", false)
	require.NoError(t, err)
	u, err := db.UserByToken(ctx, token)
	require.NoError(t, err)
	require.NoError(t, db.SetDisabled(ctx, 0, "sam", true))

	_, err = db.UserByID(ctx, u.ID)
	require.ErrorIs(t, err, store.ErrNotFound)
}

func TestUserByIDDeleted(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	_, err := db.CreateUser(ctx, 0, "root", true)
	require.NoError(t, err)
	token, err := db.CreateUser(ctx, 0, "sam", false)
	require.NoError(t, err)
	u, err := db.UserByToken(ctx, token)
	require.NoError(t, err)
	require.NoError(t, db.DeleteUser(ctx, 0, "sam"))

	_, err = db.UserByID(ctx, u.ID)
	require.ErrorIs(t, err, store.ErrNotFound)
}

func TestUserByIDUnknown(t *testing.T) {
	db := openTest(t)
	_, err := db.UserByID(context.Background(), 4242)
	require.ErrorIs(t, err, store.ErrNotFound)
}

func TestTokenStampFollowsToken(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	token, err := db.CreateUser(ctx, 0, "sam", true)
	require.NoError(t, err)
	byToken, err := db.UserByToken(ctx, token)
	require.NoError(t, err)
	byID, err := db.UserByID(ctx, byToken.ID)
	require.NoError(t, err)
	require.NotEmpty(t, byToken.TokenStamp)
	require.Equal(t, byToken.TokenStamp, byID.TokenStamp)

	var stored string
	require.NoError(t, db.sql.QueryRow(`SELECT token_hash FROM users WHERE name='sam'`).Scan(&stored))
	require.NotContains(t, stored, byID.TokenStamp, "the stamp is not a piece of the stored hash")
	require.NotContains(t, byID.TokenStamp, token)

	fresh, err := db.RotateToken(ctx, 0, "sam")
	require.NoError(t, err)
	rotated, err := db.UserByID(ctx, byID.ID)
	require.NoError(t, err)
	require.NotEqual(t, byID.TokenStamp, rotated.TokenStamp)
	again, err := db.UserByToken(ctx, fresh)
	require.NoError(t, err)
	require.Equal(t, rotated.TokenStamp, again.TokenStamp)
}
