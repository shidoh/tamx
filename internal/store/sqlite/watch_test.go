package sqlite

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

func TestWatchListsDeliveriesAfterIDOldestFirst(t *testing.T) {
	db := openTest(t)
	u := seedUsers(t, db, "me", "jack", "pete")
	first := sendRouted(t, db, u["jack"], []string{"me"}, "one")
	second := sendRouted(t, db, u["pete"], []string{"me"}, "two")
	third := sendRouted(t, db, u["jack"], []string{"me"}, "three")

	all := inbox(t, db, u["me"], store.ListQuery{Watch: true})
	require.Equal(t, []int64{first.ID, second.ID, third.ID}, ids(all), "after 0 is the backlog, oldest first")

	after := inbox(t, db, u["me"], store.ListQuery{Watch: true, AfterID: first.ID})
	require.Equal(t, []int64{second.ID, third.ID}, ids(after))

	limited := inbox(t, db, u["me"], store.ListQuery{Watch: true, AfterID: first.ID, Limit: 1})
	require.Equal(t, []int64{second.ID}, ids(limited), "the limit keeps the oldest, so the cursor misses nothing")

	fromJack := inbox(t, db, u["me"], store.ListQuery{Watch: true, From: "jack"})
	require.Equal(t, []int64{first.ID, third.ID}, ids(fromJack))
}

func TestWatchAllFoldersSkipsOwnSentCopies(t *testing.T) {
	db := openTest(t)
	u := seedUsers(t, db, "me", "jack")
	sendRouted(t, db, u["me"], []string{"jack"}, "mine")
	got := sendRouted(t, db, u["jack"], []string{"me"}, "theirs")
	toSelf := sendRouted(t, db, u["me"], []string{"me"}, "note to self")

	hs := inbox(t, db, u["me"], store.ListQuery{Watch: true, Folder: model.FolderAll})
	require.Equal(t, []int64{got.ID, toSelf.ID}, ids(hs), "a letter to oneself is a delivery, a letter to others is not news")
}

func TestWatchFollowsRulesThroughFolders(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "jack", "pete")
	_, err := db.AddRule(ctx, u["me"], model.Rule{Cond: model.Condition{From: "jack"}, Act: model.Action{Folder: model.FolderMuted, MarkRead: true}})
	require.NoError(t, err)
	_, err = db.AddRule(ctx, u["me"], model.Rule{Cond: model.Condition{From: "pete"}, Act: model.Action{Ignore: true}})
	require.NoError(t, err)
	muted := sendRouted(t, db, u["jack"], []string{"me"}, "muted")
	sendRouted(t, db, u["pete"], []string{"me"}, "ignored")

	require.Empty(t, inbox(t, db, u["me"], store.ListQuery{Watch: true}), "Inbox sees neither")
	require.Equal(t, []int64{muted.ID}, ids(inbox(t, db, u["me"], store.ListQuery{Watch: true, Folder: model.FolderAll})),
		"every folder includes Muted; an ignored letter has no delivery")
	require.Empty(t, inbox(t, db, u["me"], store.ListQuery{Watch: true, Folder: model.FolderAll, UnreadOnly: true}),
		"a muted letter is filed read")
}

func TestWatchHidesOtherEndpoints(t *testing.T) {
	db := openTest(t)
	u := seedUsers(t, db, "me", "jack")
	touch(t, db, u["me"], "hermes.home")
	touch(t, db, u["me"], "cli.pc")
	other := sendFrom(t, db, u["jack"], "", "me+hermes.home")
	mine := sendFrom(t, db, u["jack"], "", "me+cli.pc")

	q := store.ListQuery{Watch: true, Endpoint: "cli.pc"}
	require.Equal(t, []int64{mine.ID}, ids(inbox(t, db, u["me"], q)))
	q.All = true
	require.Equal(t, []int64{other.ID, mine.ID}, ids(inbox(t, db, u["me"], q)))
}

func TestWatchRejectsBeforeAndSent(t *testing.T) {
	db := openTest(t)
	u := seedUsers(t, db, "me")
	for _, q := range []store.ListQuery{
		{Watch: true, BeforeID: 5},
		{Watch: true, Folder: model.FolderSent},
		{Watch: true, Awaiting: true},
		{Watch: true, Owed: true},
	} {
		_, err := db.ListMessages(context.Background(), u["me"], q)
		require.True(t, errors.Is(err, store.ErrBadSelection), "%+v: %v", q, err)
	}
}

func TestLastMessageID(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "jack")
	last, err := db.LastMessageID(ctx)
	require.NoError(t, err)
	require.Zero(t, last)

	m := sendRouted(t, db, u["jack"], []string{"me"}, "s")
	last, err = db.LastMessageID(ctx)
	require.NoError(t, err)
	require.Equal(t, m.ID, last)
}
