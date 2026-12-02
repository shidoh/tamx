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
	u := seedUsers(t, db, "me", "jack")

	r1, err := db.AddRule(ctx, u["me"], model.Rule{Cond: model.Condition{From: "jack"}, Act: model.Action{Folder: "A"}})
	require.NoError(t, err)
	r2, err := db.AddRule(ctx, u["me"], model.Rule{Cond: model.Condition{From: "me", Kind: model.KindInfo}, Act: model.Action{Folder: "B", MarkRead: true}})
	require.NoError(t, err)
	require.Equal(t, 1, r1.Position)
	require.Equal(t, 2, r2.Position)

	got, err := db.ListRules(ctx, u["me"])
	require.NoError(t, err)
	require.Equal(t, []model.Rule{r1, r2}, got)

	for name, bad := range map[string]model.Rule{
		"bad folder":      {Cond: model.Condition{From: "jack"}, Act: model.Action{Folder: "a//b"}},
		"reserved folder": {Cond: model.Condition{From: "jack"}, Act: model.Action{Folder: model.FolderSent}},
		"bad kind":        {Cond: model.Condition{Kind: "spam"}, Act: model.Action{Folder: "A"}},
	} {
		_, err := db.AddRule(ctx, u["me"], bad)
		require.Error(t, err, name)
	}
	_, err = db.AddRule(ctx, u["me"], model.Rule{Act: model.Action{Folder: "A"}})
	require.ErrorIs(t, err, store.ErrBadRule)

	require.ErrorIs(t, db.DeleteRule(ctx, u["jack"], r1.ID), store.ErrNotFound)
	require.NoError(t, db.DeleteRule(ctx, u["me"], r1.ID))
	got, err = db.ListRules(ctx, u["me"])
	require.NoError(t, err)
	require.Equal(t, []model.Rule{r2}, got)
}

func TestGroupsOf(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	seedUsers(t, db, "jack")
	require.NoError(t, db.CreateGroup(ctx, 0, "releases"))
	require.NoError(t, db.AddMember(ctx, 0, "releases", "jack"))
	gs, err := db.GroupsOf(ctx, "jack")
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

func sendRouted(t *testing.T, db *DB, from int64, to []string, subject string) model.Message {
	t.Helper()
	m, err := db.CreateMessage(context.Background(), store.NewMessage{SenderID: from, To: to, Subject: subject, Body: "b", Kind: model.KindInfo}, rules.Router())
	require.NoError(t, err)
	return m
}

func TestIgnoreDropsOnlyThatRecipientsDelivery(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "jack", "pete")
	_, err := db.AddRule(ctx, u["jack"], model.Rule{Cond: model.Condition{From: "me"}, Act: model.Action{Ignore: true}})
	require.NoError(t, err)

	sendRouted(t, db, u["me"], []string{"jack", "pete"}, "s")

	require.Empty(t, inbox(t, db, u["jack"], store.ListQuery{Folder: model.FolderInbox}))
	require.Len(t, inbox(t, db, u["pete"], store.ListQuery{Folder: model.FolderInbox}), 1)
	require.Len(t, inbox(t, db, u["me"], store.ListQuery{Folder: model.FolderSent}), 1)
}

func TestIgnoreByEveryRecipientStillSucceeds(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "jack")
	_, err := db.AddRule(ctx, u["jack"], model.Rule{Cond: model.Condition{From: "me"}, Act: model.Action{Ignore: true}})
	require.NoError(t, err)

	sendRouted(t, db, u["me"], []string{"jack"}, "s")

	require.Empty(t, inbox(t, db, u["jack"], store.ListQuery{Folder: model.FolderInbox}))
	require.Len(t, inbox(t, db, u["me"], store.ListQuery{Folder: model.FolderSent}), 1)
}

func TestMuteFilesIntoMutedReadAndOutOfInbox(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "jack")
	_, err := db.AddRule(ctx, u["jack"], model.Rule{Cond: model.Condition{From: "me"}, Act: model.Action{Folder: model.FolderMuted, MarkRead: true}})
	require.NoError(t, err)

	m := sendRouted(t, db, u["me"], []string{"jack"}, "s")

	require.Empty(t, inbox(t, db, u["jack"], store.ListQuery{}), "default listing shows Inbox only")
	muted := inbox(t, db, u["jack"], store.ListQuery{Folder: model.FolderMuted})
	require.Len(t, muted, 1)
	require.Equal(t, m.ID, muted[0].ID)
	require.True(t, muted[0].Read)
}

func TestMuteThreadRule(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "jack")
	first := sendRouted(t, db, u["me"], []string{"jack"}, "first")
	_, err := db.AddRule(ctx, u["jack"], model.Rule{Cond: model.Condition{ThreadID: first.ThreadID}, Act: model.Action{Folder: model.FolderMuted, MarkRead: true}})
	require.NoError(t, err)
	_, err = db.CreateMessage(ctx, store.NewMessage{SenderID: u["me"], InReplyTo: &first.ID, Body: "again", Kind: model.KindInfo}, rules.Router())
	require.NoError(t, err)
	sendRouted(t, db, u["me"], []string{"jack"}, "other thread")

	require.Len(t, inbox(t, db, u["jack"], store.ListQuery{Folder: model.FolderMuted}), 1)
	require.Len(t, inbox(t, db, u["jack"], store.ListQuery{Folder: model.FolderInbox}), 2)
}

func TestIgnoreRuleRejectsFolderOrMarkRead(t *testing.T) {
	db := openTest(t)
	u := seedUsers(t, db, "me")
	for name, act := range map[string]model.Action{
		"folder":    {Ignore: true, Folder: "A"},
		"mark read": {Ignore: true, MarkRead: true},
	} {
		_, err := db.AddRule(context.Background(), u["me"], model.Rule{Cond: model.Condition{From: "jack"}, Act: act})
		require.ErrorIs(t, err, store.ErrBadRule, name)
	}
}
