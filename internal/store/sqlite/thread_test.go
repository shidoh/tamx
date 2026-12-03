package sqlite

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

// threadFixture plays a request to a group answered personally: sam writes to the group
// platform, jack answers sam alone, sam answers jack (reply-all keeps it personal), then sam
// writes to the group again in the same thread. An unrelated letter goes to jack in between.
func threadFixture(t *testing.T) (*DB, map[string]int64, []model.Message, model.Message) {
	t.Helper()
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "sam", "jack", "pete")
	require.NoError(t, db.CreateGroup(ctx, 0, "platform"))
	require.NoError(t, db.AddMember(ctx, 0, "platform", "jack"))
	require.NoError(t, db.AddMember(ctx, 0, "platform", "pete"))

	root := send(t, db, u["sam"], model.KindRequest, "platform")
	asked, err := replyFrom(t, db, u["jack"], "", root.ID, false)
	require.NoError(t, err)
	other := send(t, db, u["pete"], model.KindInfo, "jack")
	answered, err := replyFrom(t, db, u["sam"], "", asked.ID, true)
	require.NoError(t, err)
	again, err := replyFrom(t, db, u["sam"], "", root.ID, true)
	require.NoError(t, err)
	return db, u, []model.Message{root, asked, answered, again}, other
}

// A thread listing shows every letter of the thread the user has, received and sent, across
// folders, and nothing else.
func TestListThreadShowsReceivedAndSent(t *testing.T) {
	db, u, th, _ := threadFixture(t)
	q := store.ListQuery{Folder: model.FolderAll, Thread: th[0].ID, All: true}

	require.Equal(t, []int64{th[3].ID, th[2].ID, th[1].ID, th[0].ID}, ids(inbox(t, db, u["sam"], q)))
	require.Equal(t, []int64{th[3].ID, th[2].ID, th[1].ID, th[0].ID}, ids(inbox(t, db, u["jack"], q)))
	require.Equal(t, []int64{th[3].ID, th[0].ID}, ids(inbox(t, db, u["pete"], q)), "pete never saw the personal letters")
}

// The thread filter narrows a single folder too, and counts agree with the listing.
func TestListThreadInOneFolderAndCount(t *testing.T) {
	db, u, th, other := threadFixture(t)
	q := store.ListQuery{Thread: th[0].ID}

	require.Equal(t, []int64{th[3].ID, th[2].ID, th[0].ID}, ids(inbox(t, db, u["jack"], q)))
	require.NotContains(t, ids(inbox(t, db, u["jack"], q)), other.ID)
	total, _, err := db.CountMessages(context.Background(), u["jack"], q)
	require.NoError(t, err)
	require.Equal(t, 3, total)
}

// Headers say which letter each one answers.
func TestListHeadersCarryInReplyTo(t *testing.T) {
	db, u, th, _ := threadFixture(t)
	hs := inbox(t, db, u["jack"], store.ListQuery{Folder: model.FolderAll, Thread: th[0].ID})
	byID := map[int64]store.Header{}
	for _, h := range hs {
		byID[h.ID] = h
	}
	require.Nil(t, byID[th[0].ID].InReplyTo)
	require.Equal(t, th[0].ID, *byID[th[1].ID].InReplyTo)
	require.Equal(t, th[1].ID, *byID[th[2].ID].InReplyTo)
	require.Equal(t, th[0].ID, *byID[th[3].ID].InReplyTo)
}
