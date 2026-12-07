package sqlite

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

// postFixture: root (admin), jack manages backend, pete is a member, sam is outside.
func postFixture(t *testing.T) (db *DB, root int64, ids map[string]int64) {
	t.Helper()
	ctx := context.Background()
	db, root = adminFixture(t)
	_, err := db.CreateUser(ctx, root, "sam", false)
	require.NoError(t, err)
	require.NoError(t, db.AddManager(ctx, root, "backend", "jack"))
	require.NoError(t, db.AddMember(ctx, root, "backend", "pete"))
	ids = map[string]int64{"root": root}
	for _, n := range []string{"jack", "pete", "sam"} {
		var id int64
		require.NoError(t, db.sql.QueryRow(`SELECT id FROM users WHERE name=?`, n).Scan(&id))
		ids[n] = id
	}
	return db, root, ids
}

func trySend(db *DB, from int64, to ...string) error {
	_, err := db.CreateMessage(context.Background(),
		store.NewMessage{SenderID: from, To: to, Subject: "s", Body: "b", Kind: model.KindInfo}, nil)
	return err
}

func TestGroupPostModeDefaultsToAnyone(t *testing.T) {
	db, _, ids := postFixture(t)
	g, err := db.Group(context.Background(), "backend")
	require.NoError(t, err)
	require.Equal(t, model.PostAnyone, g.Post)
	require.NoError(t, trySend(db, ids["sam"], "backend"))
}

func TestGroupPostModeDecidesWhoWrites(t *testing.T) {
	cases := []struct {
		mode    model.PostMode
		allowed map[string]bool
	}{
		{model.PostMembers, map[string]bool{"root": true, "jack": true, "pete": true, "sam": false}},
		{model.PostAnnounce, map[string]bool{"root": true, "jack": true, "pete": false, "sam": false}},
	}
	for _, c := range cases {
		t.Run(string(c.mode), func(t *testing.T) {
			db, root, ids := postFixture(t)
			require.NoError(t, db.SetGroupPost(context.Background(), root, "backend", c.mode))
			for who, ok := range c.allowed {
				err := trySend(db, ids[who], "backend", "sam")
				if ok {
					require.NoError(t, err, who)
					continue
				}
				require.ErrorIs(t, err, store.ErrForbidden, who)
				require.ErrorContains(t, err, "backend", who)
			}
		})
	}
}

func TestSetGroupPostValidatesAndAudits(t *testing.T) {
	ctx := context.Background()
	db, root, _ := postFixture(t)
	require.Error(t, db.SetGroupPost(ctx, root, "backend", "everyone"))
	require.ErrorIs(t, db.SetGroupPost(ctx, root, "nogroup", model.PostMembers), store.ErrNotFound)
	require.NoError(t, db.SetGroupPost(ctx, root, "backend", model.PostAnnounce))
	g, err := db.Group(ctx, "backend")
	require.NoError(t, err)
	require.Equal(t, model.PostAnnounce, g.Post)
	var detail string
	require.NoError(t, db.sql.QueryRow(`SELECT detail FROM audit WHERE action='group.post'`).Scan(&detail))
	require.Equal(t, "post=announce", detail)
}

func TestReplyLeavesOutGroupTheReplierMayNotWriteTo(t *testing.T) {
	ctx := context.Background()
	db, root, ids := postFixture(t)
	require.NoError(t, db.SetGroupPost(ctx, root, "backend", model.PostAnnounce))
	news, err := db.CreateMessage(ctx, store.NewMessage{SenderID: ids["jack"], To: []string{"backend", "sam"},
		Subject: "release", Body: "b", Kind: model.KindInfo}, nil)
	require.NoError(t, err)

	reply, err := db.CreateMessage(ctx, store.NewMessage{SenderID: ids["pete"], InReplyTo: &news.ID, ReplyAll: true,
		Body: "thanks", Kind: model.KindInfo}, nil)
	require.NoError(t, err)
	require.Equal(t, []string{"jack", "sam"}, reply.To)

	// the manager may write to the group, so his reply-all keeps it
	again, err := db.CreateMessage(ctx, store.NewMessage{SenderID: ids["jack"], InReplyTo: &news.ID, ReplyAll: true,
		Body: "ok", Kind: model.KindInfo}, nil)
	require.NoError(t, err)
	require.Equal(t, []string{"backend", "sam"}, again.To)
}

func TestReplyOnlyToForbiddenGroupIsRefused(t *testing.T) {
	ctx := context.Background()
	db, root, ids := postFixture(t)
	first, err := db.CreateMessage(ctx, store.NewMessage{SenderID: ids["sam"], To: []string{"backend"},
		Subject: "q", Body: "b", Kind: model.KindInfo}, nil)
	require.NoError(t, err)
	require.NoError(t, db.SetGroupPost(ctx, root, "backend", model.PostMembers))
	_, err = db.CreateMessage(ctx, store.NewMessage{SenderID: ids["sam"], InReplyTo: &first.ID, ReplyAll: true,
		Body: "ping", Kind: model.KindInfo}, nil)
	require.ErrorIs(t, err, store.ErrForbidden, "nobody left: say why instead of no_recipients")
	require.ErrorContains(t, err, "only members write to group backend")
}

func TestSetGroupMembersHiddenAndAudit(t *testing.T) {
	ctx := context.Background()
	db, root, _ := postFixture(t)
	g, err := db.Group(ctx, "backend")
	require.NoError(t, err)
	require.False(t, g.MembersHidden, "members are visible by default")

	require.NoError(t, db.SetGroupMembersHidden(ctx, root, "backend", true))
	g, err = db.Group(ctx, "backend")
	require.NoError(t, err)
	require.True(t, g.MembersHidden)
	require.Equal(t, []string{"pete"}, g.Members, "the store keeps every member; the server decides who sees them")
	require.ErrorIs(t, db.SetGroupMembersHidden(ctx, root, "nogroup", true), store.ErrNotFound)

	var detail string
	require.NoError(t, db.sql.QueryRow(`SELECT detail FROM audit WHERE action='group.members_hidden'`).Scan(&detail))
	require.Equal(t, "hidden=true", detail)
}
