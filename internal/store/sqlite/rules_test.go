package sqlite

import (
	"context"
	"testing"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/rules"
	"github.com/shidoh/tamx/internal/store"
	"github.com/stretchr/testify/require"
)

func TestRulesCRUD(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "ivan")

	r1, err := db.AddRule(ctx, u["me"], model.Rule{Cond: model.Condition{From: "a"}, Act: model.Action{Folder: "A"}})
	require.NoError(t, err)
	r2, err := db.AddRule(ctx, u["me"], model.Rule{Cond: model.Condition{From: "b", Kind: model.KindInfo}, Act: model.Action{Folder: "B", MarkRead: true}})
	require.NoError(t, err)
	require.Equal(t, 1, r1.Position)
	require.Equal(t, 2, r2.Position)

	got, err := db.ListRules(ctx, u["me"])
	require.NoError(t, err)
	require.Equal(t, []model.Rule{r1, r2}, got)

	for name, bad := range map[string]model.Rule{
		"bad folder":      {Cond: model.Condition{From: "a"}, Act: model.Action{Folder: "a//b"}},
		"reserved folder": {Cond: model.Condition{From: "a"}, Act: model.Action{Folder: model.FolderSent}},
		"bad kind":        {Cond: model.Condition{Kind: "spam"}, Act: model.Action{Folder: "A"}},
	} {
		_, err := db.AddRule(ctx, u["me"], bad)
		require.Error(t, err, name)
	}
	_, err = db.AddRule(ctx, u["me"], model.Rule{Act: model.Action{Folder: "A"}})
	require.ErrorIs(t, err, store.ErrBadRule)

	require.ErrorIs(t, db.DeleteRule(ctx, u["ivan"], r1.ID), store.ErrNotFound)
	require.NoError(t, db.DeleteRule(ctx, u["me"], r1.ID))
	got, err = db.ListRules(ctx, u["me"])
	require.NoError(t, err)
	require.Equal(t, []model.Rule{r2}, got)
}

func TestGroupsOf(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	seedUsers(t, db, "ivan")
	require.NoError(t, db.CreateGroup(ctx, 0, "releases"))
	require.NoError(t, db.AddMember(ctx, 0, "releases", "ivan"))
	gs, err := db.GroupsOf(ctx, "ivan")
	require.NoError(t, err)
	require.Equal(t, []string{"releases"}, gs)
	_, err = db.GroupsOf(ctx, "nobody")
	require.ErrorIs(t, err, store.ErrNotFound)
}

func TestCreateMessageAppliesRecipientRules(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "me-sender")
	_, err := db.AddRule(ctx, u["me"], model.Rule{Cond: model.Condition{From: "me-sender"}, Act: model.Action{Folder: "corp/billing"}})
	require.NoError(t, err)

	_, err = db.CreateMessage(ctx, store.NewMessage{SenderID: u["me-sender"], To: []string{"me"}, Subject: "s", Body: "b", Kind: model.KindInfo}, rules.Router())
	require.NoError(t, err)

	require.Len(t, inbox(t, db, u["me"], store.ListQuery{Folder: "corp/billing"}), 1)
	require.Empty(t, inbox(t, db, u["me"], store.ListQuery{Folder: model.FolderInbox}))
}
