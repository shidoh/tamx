package sqlite

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

// adminFixture creates admin "root" (id returned), users jack and pete, and group backend.
func adminFixture(t *testing.T) (*DB, int64) {
	t.Helper()
	ctx := context.Background()
	db := openTest(t)
	tok, err := db.CreateUser(ctx, 0, "root", true)
	require.NoError(t, err)
	root, err := db.UserByToken(ctx, tok)
	require.NoError(t, err)
	for _, n := range []string{"jack", "pete"} {
		_, err := db.CreateUser(ctx, root.ID, n, false)
		require.NoError(t, err)
	}
	require.NoError(t, db.CreateGroup(ctx, root.ID, "backend"))
	return db, root.ID
}

func TestDisabledUserCannotAuthAndKeepsData(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	_, err := db.CreateUser(ctx, 0, "root", true)
	require.NoError(t, err)
	tok, err := db.CreateUser(ctx, 0, "jack", false)
	require.NoError(t, err)

	require.NoError(t, db.SetDisabled(ctx, 0, "jack", true))
	_, err = db.UserByToken(ctx, tok)
	require.ErrorIs(t, err, store.ErrUnauthorized)

	users, err := db.ListUsers(ctx)
	require.NoError(t, err)
	require.Len(t, users, 2)
	require.Equal(t, "jack", users[0].Name)
	require.True(t, users[0].Disabled)

	require.NoError(t, db.SetDisabled(ctx, 0, "jack", false))
	u, err := db.UserByToken(ctx, tok)
	require.NoError(t, err)
	require.Equal(t, "jack", u.Name)
	require.ErrorIs(t, db.SetDisabled(ctx, 0, "ghost", true), store.ErrNotFound)
}

func TestListUsersShowsEndpoints(t *testing.T) {
	ctx := context.Background()
	db, _ := adminFixture(t)
	tok, err := db.RotateToken(ctx, 0, "jack")
	require.NoError(t, err)
	jack, err := db.UserByToken(ctx, tok)
	require.NoError(t, err)
	touch(t, db, jack.ID, "claude.m1")

	users, err := db.ListUsers(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{"jack", "pete", "root"}, []string{users[0].Name, users[1].Name, users[2].Name})
	require.True(t, users[2].Admin)
	require.Len(t, users[0].Endpoints, 1)
	require.Equal(t, "claude.m1", users[0].Endpoints[0].Name)
	require.False(t, users[0].Endpoints[0].LastSeen.IsZero())
	require.Empty(t, users[1].Endpoints)
}

func TestLastAdminCannotBeRemoved(t *testing.T) {
	ctx := context.Background()
	db, root := adminFixture(t)

	require.ErrorIs(t, db.SetAdmin(ctx, root, "root", false), store.ErrLastAdmin)
	require.ErrorIs(t, db.SetDisabled(ctx, root, "root", true), store.ErrLastAdmin)

	require.NoError(t, db.SetAdmin(ctx, root, "jack", true))
	require.NoError(t, db.SetAdmin(ctx, root, "root", false))
	require.ErrorIs(t, db.SetDisabled(ctx, root, "jack", true), store.ErrLastAdmin)
	// a non-admin can be disabled even when he is not counted
	require.NoError(t, db.SetDisabled(ctx, root, "pete", true))
	require.ErrorIs(t, db.SetAdmin(ctx, root, "ghost", true), store.ErrNotFound)
}

func TestGroupsOpenManagersAndDelete(t *testing.T) {
	ctx := context.Background()
	db, root := adminFixture(t)
	require.NoError(t, db.AddMember(ctx, root, "backend", "pete"))
	require.NoError(t, db.AddManager(ctx, root, "backend", "jack"))
	require.NoError(t, db.AddManager(ctx, root, "backend", "jack")) // idempotent
	require.NoError(t, db.SetGroupOpen(ctx, root, "backend", true))
	require.ErrorIs(t, db.AddManager(ctx, root, "backend", "ghost"), store.ErrNotFound)
	require.ErrorIs(t, db.SetGroupOpen(ctx, root, "nogroup", true), store.ErrNotFound)

	g, err := db.Group(ctx, "backend")
	require.NoError(t, err)
	require.Equal(t, store.Group{Name: "backend", Open: true, Post: model.PostAnyone, Managers: []string{"jack"}, Members: []string{"pete"}}, g)
	_, err = db.Group(ctx, "nogroup")
	require.ErrorIs(t, err, store.ErrNotFound)

	require.NoError(t, db.RemoveManager(ctx, root, "backend", "jack"))
	require.ErrorIs(t, db.RemoveManager(ctx, root, "backend", "jack"), store.ErrNotFound)

	require.NoError(t, db.DeleteGroup(ctx, root, "backend"))
	require.ErrorIs(t, db.DeleteGroup(ctx, root, "backend"), store.ErrNotFound)
	gs, err := db.Groups(ctx)
	require.NoError(t, err)
	require.Empty(t, gs)
	var n int
	require.NoError(t, db.sql.QueryRow(`SELECT COUNT(*) FROM group_members`).Scan(&n))
	require.Zero(t, n)
}

func TestDisabledUserSkippedInDeliveryAndDirectory(t *testing.T) {
	ctx := context.Background()
	db, root := adminFixture(t)
	require.NoError(t, db.AddMember(ctx, root, "backend", "jack"))
	require.NoError(t, db.AddMember(ctx, root, "backend", "pete"))
	require.NoError(t, db.SetDisabled(ctx, root, "pete", true))

	out, unknown, err := resolveDeliveries(ctx, db.sql, []string{"backend", "pete"}, root, "")
	require.NoError(t, err)
	require.Equal(t, []string{"pete"}, unknown)
	require.Len(t, out, 1)

	users, groups, err := db.Directory(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{"jack", "root"}, users)
	require.Len(t, groups, 1)
	require.Equal(t, []string{"jack"}, groups[0].Members)
	g, err := db.Group(ctx, "backend")
	require.NoError(t, err)
	require.Equal(t, []string{"jack"}, g.Members)
}

func TestAuditWrittenWithEachChange(t *testing.T) {
	ctx := context.Background()
	db, root := adminFixture(t)
	require.NoError(t, db.SetGroupOpen(ctx, root, "backend", true))
	// a failed change leaves no audit row
	require.ErrorIs(t, db.SetAdmin(ctx, root, "root", false), store.ErrLastAdmin)

	entries, err := db.Audit(ctx, 2)
	require.NoError(t, err)
	require.Len(t, entries, 2)
	require.Equal(t, "root", entries[0].Actor)
	require.Equal(t, "group.open", entries[0].Action)
	require.Equal(t, "backend", entries[0].Target)
	require.Equal(t, "open=true", entries[0].Detail)
	require.Equal(t, "group.create", entries[1].Action)
	require.False(t, entries[0].Time.IsZero())

	all, err := db.Audit(ctx, 100)
	require.NoError(t, err)
	require.Len(t, all, 5) // root, jack, pete created; group created; opened
	require.Equal(t, "", all[4].Actor, "the first admin is created by the system")
	require.Equal(t, "user.create", all[4].Action)
	require.Equal(t, "admin=true", all[4].Detail)
}
