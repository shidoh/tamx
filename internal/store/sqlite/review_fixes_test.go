package sqlite

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

func TestDeleteForEveryoneDoesNotNameRecipientsOfLettersYouNeverHad(t *testing.T) {
	ctx := context.Background()
	db, _, u := postFixture(t)
	private, err := db.CreateMessage(ctx, store.NewMessage{SenderID: u["jack"], To: []string{"pete"},
		Subject: "s", Body: "b", Kind: model.KindInfo}, nil)
	require.NoError(t, err)

	_, err = db.DeleteMessages(ctx, userOf(t, db, u["sam"]), store.Selection{IDs: []int64{private.ID}}, true)
	require.ErrorIs(t, err, store.ErrNotFound, "a letter that never reached sam looks like no letter")
	require.NotContains(t, err.Error(), "pete")
}

func TestRuleCannotNameAHiddenGroupFromOutside(t *testing.T) {
	ctx := context.Background()
	db, root, u := postFixture(t) // backend: jack manages, pete member
	require.NoError(t, db.SetGroupMembersHidden(ctx, root, "backend", true))
	rule := model.Rule{Cond: model.Condition{From: "backend"}, Act: model.Action{Folder: "probe"}}

	_, err := db.AddRule(ctx, u["sam"], rule)
	var unknown *store.UnknownRecipientsError
	require.ErrorAs(t, err, &unknown, "an outsider must not learn members of a hidden group through a rule")

	for _, who := range []int64{u["pete"], u["jack"], root} {
		_, err := db.AddRule(ctx, who, rule)
		require.NoError(t, err, "members, managers and administrators see the members anyway")
	}
}

func TestDeletedUserLeavesNoClaimOnAThread(t *testing.T) {
	ctx := context.Background()
	db, root, u := postFixture(t)
	m := sendText(t, db, u["sam"], "question", "b", "pete")
	_, err := db.TakeThread(ctx, userOf(t, db, u["pete"]), "", m.ID, "", false)
	require.NoError(t, err)

	require.NoError(t, db.DeleteUser(ctx, root, "pete"))

	c, err := db.ThreadClaim(ctx, m.ThreadID)
	require.NoError(t, err)
	require.Nil(t, c, "nobody holds a thread for a deleted user")
}

func TestClosedThreadCannotBeTaken(t *testing.T) {
	ctx := context.Background()
	db, _, u := postFixture(t)
	m := sendText(t, db, u["sam"], "question", "b", "pete")
	pete := userOf(t, db, u["pete"])
	require.NoError(t, db.CloseThread(ctx, pete, m.ID, "done"))

	_, err := db.TakeThread(ctx, pete, "", m.ID, "", false)
	require.ErrorIs(t, err, store.ErrConflict)
	require.ErrorContains(t, err, "closed")
}
