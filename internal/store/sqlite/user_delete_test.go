package sqlite

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

// deletedJack sets up jack with a token, endpoint, rule, group roles, a received and a sent
// letter and a pending upload, then deletes him as root. It returns jack's old token.
func deletedJack(t *testing.T) (db *DB, root int64, tok string) {
	t.Helper()
	ctx := context.Background()
	db, root = adminFixture(t)
	tok, err := db.RotateToken(ctx, root, "jack")
	require.NoError(t, err)
	jack, err := db.UserByToken(ctx, tok)
	require.NoError(t, err)
	require.NoError(t, db.AddMember(ctx, root, "backend", "jack"))
	require.NoError(t, db.AddMember(ctx, root, "backend", "pete"))
	require.NoError(t, db.AddManager(ctx, root, "backend", "jack"))
	touch(t, db, jack.ID, "cli.laptop")
	_, err = db.AddRule(ctx, jack.ID, model.Rule{Cond: model.Condition{From: "pete"}, Act: model.Action{Folder: "x"}})
	require.NoError(t, err)
	send(t, db, root, model.KindInfo, "jack")
	send(t, db, jack.ID, model.KindInfo, "pete")
	require.NoError(t, db.ClaimBlobUpload(ctx, jack.ID, "abc", 10, store.UploadLimits{MaxPending: 10, MaxStorage: -1}))

	require.NoError(t, db.DeleteUser(ctx, root, "jack"))
	return db, root, tok
}

func count(t *testing.T, db *DB, query string) int {
	t.Helper()
	var n int
	require.NoError(t, db.sql.QueryRow(query).Scan(&n))
	return n
}

func TestDeletedUserIsGoneButHisSentLettersStay(t *testing.T) {
	ctx := context.Background()
	db, root, tok := deletedJack(t)

	_, err := db.UserByToken(ctx, tok)
	require.ErrorIs(t, err, store.ErrUnauthorized)

	users, err := db.ListUsers(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{"pete", "root"}, []string{users[0].Name, users[1].Name})
	require.Len(t, users, 2)

	names, groups, err := db.Directory(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{"pete", "root"}, names)
	require.Equal(t, store.Group{Name: "backend", Post: model.PostAnyone, Managers: []string{}, Members: []string{"pete"}}, groups[0])

	_, unknown, err := resolveDeliveries(ctx, db.sql, []string{"jack"}, root, "")
	require.NoError(t, err)
	require.Equal(t, []string{"jack"}, unknown)

	for _, table := range []string{"endpoints", "rules", "deliveries", "group_members", "group_managers", "blob_uploads", "send_keys"} {
		require.Zero(t, count(t, db, `SELECT COUNT(*) FROM `+table+` WHERE user_id=(SELECT id FROM users WHERE name='jack')`), table)
	}

	var pete int64
	require.NoError(t, db.sql.QueryRow(`SELECT id FROM users WHERE name='pete'`).Scan(&pete))
	got := inbox(t, db, pete, store.ListQuery{})
	require.Len(t, got, 1)
	require.Equal(t, "jack", got[0].From)
	msg, err := db.GetMessage(ctx, pete, got[0].ID)
	require.NoError(t, err)
	require.Equal(t, "jack", msg.From)
}

func TestDeletedUserNameStaysTaken(t *testing.T) {
	ctx := context.Background()
	db, root, _ := deletedJack(t)
	_, err := db.CreateUser(ctx, root, "jack", false)
	require.ErrorIs(t, err, store.ErrConflict)
	require.ErrorContains(t, err, "name jack belonged to a deleted user; choose another name")
	require.ErrorIs(t, db.CreateGroup(ctx, root, "jack"), store.ErrConflict)
}

func TestDeletedUserCannotBeChangedOrDeletedAgain(t *testing.T) {
	ctx := context.Background()
	db, root, _ := deletedJack(t)
	require.ErrorIs(t, db.DeleteUser(ctx, root, "jack"), store.ErrNotFound)
	require.ErrorIs(t, db.SetDisabled(ctx, root, "jack", false), store.ErrNotFound)
	require.ErrorIs(t, db.SetAdmin(ctx, root, "jack", true), store.ErrNotFound)
	_, err := db.RotateToken(ctx, root, "jack")
	require.ErrorIs(t, err, store.ErrNotFound)
	require.ErrorIs(t, db.AddMember(ctx, root, "backend", "jack"), store.ErrNotFound)
	require.ErrorIs(t, db.AddManager(ctx, root, "backend", "jack"), store.ErrNotFound)
	require.ErrorIs(t, db.DeleteUser(ctx, root, "ghost"), store.ErrNotFound)
}

func TestDeleteUserAudited(t *testing.T) {
	ctx := context.Background()
	db, _, _ := deletedJack(t)
	entries, err := db.Audit(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, "user.delete", entries[0].Action)
	require.Equal(t, "jack", entries[0].Target)
	require.Equal(t, "root", entries[0].Actor)
}

func TestDeleteUserNotSelfNorLastAdmin(t *testing.T) {
	ctx := context.Background()
	db, root := adminFixture(t)
	require.ErrorIs(t, db.DeleteUser(ctx, root, "root"), store.ErrForbidden)
	require.ErrorIs(t, db.DeleteUser(ctx, 0, "root"), store.ErrLastAdmin)
	require.NoError(t, db.SetAdmin(ctx, root, "jack", true))
	require.NoError(t, db.DeleteUser(ctx, root, "jack"))
	users, err := db.ListUsers(ctx)
	require.NoError(t, err)
	require.Len(t, users, 2)
}
