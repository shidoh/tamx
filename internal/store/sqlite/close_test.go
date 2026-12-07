package sqlite

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

func userOf(t *testing.T, db *DB, id int64) store.User {
	t.Helper()
	u, err := db.UserByID(context.Background(), id)
	require.NoError(t, err)
	return u
}

func reply(t *testing.T, db *DB, from, to int64, body string) model.Message {
	t.Helper()
	m, err := db.CreateMessage(context.Background(), store.NewMessage{SenderID: from, InReplyTo: &to, ReplyAll: true,
		Body: body, Kind: model.KindInfo}, nil)
	require.NoError(t, err)
	return m
}

func TestCloseThreadByAnyParticipantShowsForEveryone(t *testing.T) {
	ctx := context.Background()
	db, _, u := postFixture(t) // root, jack, pete, sam; backend: jack manages, pete member
	req, err := db.CreateMessage(ctx, store.NewMessage{SenderID: u["sam"], To: []string{"backend"},
		Subject: "need a db", Body: "b", Kind: model.KindRequest}, nil)
	require.NoError(t, err)
	ans := reply(t, db, u["pete"], req.ID, "here it is")

	// jack manages backend but is not a member: he never got the letter, so the thread is not his
	require.ErrorIs(t, db.CloseThread(ctx, userOf(t, db, u["jack"]), ans.ID, ""), store.ErrNotFound)
	// pete answered: any letter of the thread names it
	require.NoError(t, db.CloseThread(ctx, userOf(t, db, u["pete"]), ans.ID, "created db1"))

	c, err := db.ThreadClosure(ctx, req.ThreadID)
	require.NoError(t, err)
	require.NotNil(t, c)
	require.Equal(t, "pete", c.By)
	require.Equal(t, "created db1", c.Note)
	require.False(t, c.At.IsZero())

	hs, err := db.ListMessages(ctx, u["sam"], store.ListQuery{Folder: model.FolderAll})
	require.NoError(t, err)
	for _, h := range hs {
		require.True(t, h.Closed, h.ID)
	}
	open, err := db.ListMessages(ctx, u["sam"], store.ListQuery{Folder: model.FolderAll, OpenOnly: true})
	require.NoError(t, err)
	require.Empty(t, open)
	awaiting, err := db.ListMessages(ctx, u["sam"], store.ListQuery{Awaiting: true})
	require.NoError(t, err)
	require.Empty(t, awaiting, "a closed request awaits nothing")
}

func TestCloseThreadRulesAndReopen(t *testing.T) {
	ctx := context.Background()
	db, root, u := postFixture(t)
	first := sendText(t, db, u["sam"], "question", "b", "pete")

	require.ErrorIs(t, db.CloseThread(ctx, userOf(t, db, u["jack"]), first.ID, ""), store.ErrNotFound, "jack is outside the thread")
	require.ErrorIs(t, db.CloseThread(ctx, userOf(t, db, u["sam"]), 999, ""), store.ErrNotFound)
	require.ErrorIs(t, db.CloseThread(ctx, userOf(t, db, u["sam"]), first.ID, strings.Repeat("x", store.MaxThreadNoteRunes+1)), store.ErrBadSelection)
	require.NoError(t, db.CloseThread(ctx, userOf(t, db, root), first.ID, ""), "an administrator may close any thread")
	require.NoError(t, db.CloseThread(ctx, userOf(t, db, u["sam"]), first.ID, "again"), "closing a closed thread updates it")
	c, err := db.ThreadClosure(ctx, first.ThreadID)
	require.NoError(t, err)
	require.Equal(t, "sam", c.By)

	require.NoError(t, db.ReopenThread(ctx, userOf(t, db, u["pete"]), first.ID))
	c, err = db.ThreadClosure(ctx, first.ThreadID)
	require.NoError(t, err)
	require.Nil(t, c)

	// a new letter in a closed thread opens it again
	require.NoError(t, db.CloseThread(ctx, userOf(t, db, u["sam"]), first.ID, ""))
	reply(t, db, u["pete"], first.ID, "one more thing")
	c, err = db.ThreadClosure(ctx, first.ThreadID)
	require.NoError(t, err)
	require.Nil(t, c, "the reply reopened it")
}
