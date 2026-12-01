package sqlite

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

func TestGroupEmptyNameNotFound(t *testing.T) {
	db, _ := adminFixture(t)
	_, err := db.Group(context.Background(), "")
	require.ErrorIs(t, err, store.ErrNotFound)
}

func TestEndpointsSkipDisabledUsers(t *testing.T) {
	ctx := context.Background()
	db, root := adminFixture(t)
	for _, n := range []string{"ivan", "petr"} {
		var id int64
		require.NoError(t, db.sql.QueryRow(`SELECT id FROM users WHERE name=?`, n).Scan(&id))
		require.NoError(t, db.TouchEndpoint(ctx, id, "cli.box"))
	}
	require.NoError(t, db.SetDisabled(ctx, root, "petr", true))
	eps, err := db.Endpoints(ctx)
	require.NoError(t, err)
	require.Equal(t, map[string][]string{"ivan": {"cli.box"}}, eps)
}

func TestAddRuleChecksNames(t *testing.T) {
	ctx := context.Background()
	db, root := adminFixture(t)
	add := func(c model.Condition) error {
		_, err := db.AddRule(ctx, root, model.Rule{Cond: c, Act: model.Action{Folder: "A"}})
		return err
	}
	require.NoError(t, add(model.Condition{From: "ivan"}))
	require.NoError(t, add(model.Condition{From: "backend"}))
	require.NoError(t, add(model.Condition{To: "me"}))
	require.NoError(t, add(model.Condition{To: "backend"}))
	require.NoError(t, add(model.Condition{To: "petr"}))

	var unknown *store.UnknownRecipientsError
	require.ErrorAs(t, add(model.Condition{From: "ghost"}), &unknown)
	require.Equal(t, []string{"ghost"}, unknown.Names)
	require.ErrorAs(t, add(model.Condition{To: "ghost"}), &unknown)
	require.ErrorIs(t, add(model.Condition{From: "ivan@acme"}), model.ErrBadName)
	require.ErrorIs(t, add(model.Condition{From: "ivan+cli.box"}), model.ErrBadName)

	require.NoError(t, db.SetDisabled(ctx, root, "petr", true))
	require.ErrorAs(t, add(model.Condition{From: "petr"}), &unknown)
}
