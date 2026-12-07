package sqlite

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

func TestTakeThreadIsALock(t *testing.T) {
	ctx := context.Background()
	db, _, u := postFixture(t) // backend: jack manages, pete member
	require.NoError(t, db.AddMember(ctx, 0, "backend", "sam"))
	req, err := db.CreateMessage(ctx, store.NewMessage{SenderID: u["root"], To: []string{"backend"},
		Subject: "who can look at X?", Body: "b", Kind: model.KindRequest}, nil)
	require.NoError(t, err)
	pete, sam := userOf(t, db, u["pete"]), userOf(t, db, u["sam"])

	c, err := db.TakeThread(ctx, pete, "claude-code.mbp", req.ID, "on it", false)
	require.NoError(t, err)
	require.Equal(t, "pete+claude-code.mbp", c.By)

	_, err = db.TakeThread(ctx, sam, "", req.ID, "", false)
	var taken *store.TakenError
	require.True(t, errors.As(err, &taken), "%v", err)
	require.Equal(t, "pete+claude-code.mbp", taken.Claim.By)
	require.Equal(t, "on it", taken.Claim.Note)
	_, err = db.TakeThread(ctx, pete, "cli.laptop", req.ID, "", false)
	require.ErrorAs(t, err, &taken, "another endpoint of the same person is another agent")

	again, err := db.TakeThread(ctx, pete, "claude-code.mbp", req.ID, "still on it", false)
	require.NoError(t, err, "the holder may take it again to change the note")
	require.Equal(t, "still on it", again.Note)

	over, err := db.TakeThread(ctx, sam, "", req.ID, "pete is away", true)
	require.NoError(t, err)
	require.Equal(t, "sam", over.By)
	require.Equal(t, "pete+claude-code.mbp", over.TookOverFrom)

	got, err := db.ThreadClaim(ctx, req.ThreadID)
	require.NoError(t, err)
	require.Equal(t, "sam", got.By)
	hs, err := db.ListMessages(ctx, u["pete"], store.ListQuery{})
	require.NoError(t, err)
	require.Equal(t, "sam", hs[0].TakenBy)

	_, err = db.TakeThread(ctx, userOf(t, db, u["jack"]), "", req.ID, "", true)
	require.ErrorIs(t, err, store.ErrNotFound, "jack is not in the thread")
}

func TestDropAndCloseReleaseTheThread(t *testing.T) {
	ctx := context.Background()
	db, root, u := postFixture(t)
	m := sendText(t, db, u["sam"], "question", "b", "pete")
	pete, sam := userOf(t, db, u["pete"]), userOf(t, db, u["sam"])

	require.NoError(t, db.DropThread(ctx, pete, m.ID), "dropping a free thread is a no-op")
	_, err := db.TakeThread(ctx, pete, "cli.laptop", m.ID, "", false)
	require.NoError(t, err)
	require.ErrorIs(t, db.DropThread(ctx, sam, m.ID), store.ErrForbidden, "only the holder drops it")
	require.NoError(t, db.DropThread(ctx, pete, m.ID), "the holder drops it from any endpoint")
	c, err := db.ThreadClaim(ctx, m.ThreadID)
	require.NoError(t, err)
	require.Nil(t, c)

	_, err = db.TakeThread(ctx, pete, "", m.ID, "", false)
	require.NoError(t, err)
	require.NoError(t, db.DropThread(ctx, userOf(t, db, root), m.ID), "an administrator may drop it")

	_, err = db.TakeThread(ctx, pete, "", m.ID, "", false)
	require.NoError(t, err)
	reply(t, db, u["pete"], m.ID, "halfway there")
	c, err = db.ThreadClaim(ctx, m.ThreadID)
	require.NoError(t, err)
	require.NotNil(t, c, "a reply does not release it")
	require.NoError(t, db.CloseThread(ctx, pete, m.ID, "done"))
	c, err = db.ThreadClaim(ctx, m.ThreadID)
	require.NoError(t, err)
	require.Nil(t, c, "closing releases it")
}
