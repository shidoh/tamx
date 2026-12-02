package sqlite

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

type deleteFixture struct {
	db    *DB
	u     map[string]int64
	admin store.User
}

// me, ivan, petr; groups backend{me, ivan} and ops{ivan, petr}; petr manages ops; root is admin.
func newDeleteFixture(t *testing.T) deleteFixture {
	t.Helper()
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "ivan", "petr")
	tok, err := db.CreateUser(ctx, 0, "root", true)
	require.NoError(t, err)
	admin, err := db.UserByToken(ctx, tok)
	require.NoError(t, err)
	for g, members := range map[string][]string{"backend": {"me", "ivan"}, "ops": {"ivan", "petr"}} {
		require.NoError(t, db.CreateGroup(ctx, 0, g))
		for _, m := range members {
			require.NoError(t, db.AddMember(ctx, 0, g, m))
		}
	}
	require.NoError(t, db.AddManager(ctx, 0, "ops", "petr"))
	return deleteFixture{db: db, u: u, admin: admin}
}

func (f deleteFixture) user(name string) store.User { return store.User{ID: f.u[name], Name: name} }

func (f deleteFixture) del(t *testing.T, actor store.User, sel store.Selection, everyone bool) (store.DeleteResult, error) {
	t.Helper()
	return f.db.DeleteMessages(context.Background(), actor, sel, everyone)
}

func TestDeleteOwnPersonalCopy(t *testing.T) {
	f := newDeleteFixture(t)
	m := send(t, f.db, f.u["me"], model.KindInfo, "ivan")

	res, err := f.del(t, f.user("ivan"), store.Selection{IDs: []int64{m.ID}}, false)
	require.NoError(t, err)
	require.Equal(t, []int64{m.ID}, res.Deleted)
	require.Empty(t, inbox(t, f.db, f.u["ivan"], store.ListQuery{}))
	require.Equal(t, []int64{m.ID}, ids(inbox(t, f.db, f.u["me"], store.ListQuery{Folder: model.FolderSent})), "sender keeps it")
}

func TestDeleteOwnCopyByEndpointAddress(t *testing.T) {
	f := newDeleteFixture(t)
	touch(t, f.db, f.u["ivan"], "cli.box")
	m := send(t, f.db, f.u["me"], model.KindInfo, "ivan+cli.box")
	res, err := f.del(t, f.user("ivan"), store.Selection{IDs: []int64{m.ID}}, false)
	require.NoError(t, err)
	require.Equal(t, []int64{m.ID}, res.Deleted)
}

func TestDeleteGroupOnlyRefused(t *testing.T) {
	f := newDeleteFixture(t)
	m := send(t, f.db, f.u["me"], model.KindInfo, "backend")

	_, err := f.del(t, f.user("ivan"), store.Selection{IDs: []int64{m.ID}}, false)
	require.ErrorIs(t, err, store.ErrGroupLetter)
	require.Equal(t, []int64{m.ID}, ids(inbox(t, f.db, f.u["ivan"], store.ListQuery{})), "copy stays")
}

func TestDeleteRangeMixed(t *testing.T) {
	f := newDeleteFixture(t)
	personal := send(t, f.db, f.u["me"], model.KindInfo, "ivan")
	group := send(t, f.db, f.u["me"], model.KindInfo, "backend")
	foreign := send(t, f.db, f.u["me"], model.KindInfo, "me")

	res, err := f.del(t, f.user("ivan"), store.Selection{Ranges: []store.IDRange{{From: personal.ID, To: foreign.ID}}}, false)
	require.NoError(t, err)
	require.Equal(t, []int64{personal.ID}, res.Deleted)
	require.Equal(t, []int64{group.ID}, res.GroupOnly)
	require.Equal(t, []int64{group.ID}, ids(inbox(t, f.db, f.u["ivan"], store.ListQuery{})))
	require.Equal(t, []int64{foreign.ID}, ids(inbox(t, f.db, f.u["me"], store.ListQuery{})), "others' letters untouched")
}

func TestDeleteForEveryoneByAdmin(t *testing.T) {
	ctx := context.Background()
	f := newDeleteFixture(t)
	orig, err := f.db.CreateMessage(ctx, store.NewMessage{SenderID: f.u["me"], To: []string{"backend"}, Subject: "s", Body: "b",
		Kind: model.KindInfo, Attachments: []model.Attachment{{Name: "a.txt", SHA256: "abc", Size: 3}}}, nil)
	require.NoError(t, err)
	reply, err := replyFrom(t, f.db, f.u["ivan"], "", orig.ID, true)
	require.NoError(t, err)

	res, err := f.del(t, f.admin, store.Selection{IDs: []int64{orig.ID}}, true)
	require.NoError(t, err)
	require.Equal(t, []int64{orig.ID}, res.Deleted)

	require.NotContains(t, ids(inbox(t, f.db, f.u["ivan"], store.ListQuery{})), orig.ID)
	require.NotContains(t, ids(inbox(t, f.db, f.u["me"], store.ListQuery{Folder: model.FolderSent})), orig.ID)
	_, err = f.db.GetMessage(ctx, f.u["ivan"], orig.ID)
	require.ErrorIs(t, err, store.ErrNotFound)
	got, err := f.db.GetMessage(ctx, f.u["me"], reply.ID)
	require.NoError(t, err)
	require.Nil(t, got.InReplyTo, "the reply no longer points at the deleted letter")
	var refs int
	require.NoError(t, f.db.sql.QueryRow(`SELECT COUNT(*) FROM attachments WHERE message_id=?`, orig.ID).Scan(&refs))
	require.Zero(t, refs)

	audit, err := f.db.Audit(ctx, 10)
	require.NoError(t, err)
	require.Equal(t, "message.delete", audit[0].Action)
	require.Equal(t, "root", audit[0].Actor)

	// the reply's thread still works: answering it again succeeds
	_, err = replyFrom(t, f.db, f.u["me"], "", reply.ID, true)
	require.NoError(t, err)
}

func TestDeleteForEveryoneManagerScope(t *testing.T) {
	f := newDeleteFixture(t)
	both := send(t, f.db, f.u["me"], model.KindInfo, "ops", "backend")
	opsOnly := send(t, f.db, f.u["me"], model.KindInfo, "ops")
	personal := send(t, f.db, f.u["me"], model.KindInfo, "petr")

	_, err := f.del(t, f.user("petr"), store.Selection{IDs: []int64{both.ID}}, true)
	require.ErrorIs(t, err, store.ErrForbidden)
	_, err = f.del(t, f.user("petr"), store.Selection{IDs: []int64{personal.ID}}, true)
	require.ErrorIs(t, err, store.ErrForbidden, "a letter to no group is the administrator's")

	res, err := f.del(t, f.user("petr"), store.Selection{Ranges: []store.IDRange{{From: both.ID, To: personal.ID}}}, true)
	require.NoError(t, err)
	require.Equal(t, []int64{opsOnly.ID}, res.Deleted)
	require.ElementsMatch(t, []int64{both.ID}, ids(inbox(t, f.db, f.u["ivan"], store.ListQuery{})))
}

func TestDeleteListedStrict(t *testing.T) {
	f := newDeleteFixture(t)
	own := send(t, f.db, f.u["me"], model.KindInfo, "ivan")
	foreign := send(t, f.db, f.u["me"], model.KindInfo, "petr")

	_, err := f.del(t, f.user("ivan"), store.Selection{IDs: []int64{own.ID, foreign.ID}}, false)
	require.ErrorIs(t, err, store.ErrNotFound)
	require.Equal(t, []int64{own.ID}, ids(inbox(t, f.db, f.u["ivan"], store.ListQuery{})))

	_, err = f.del(t, f.admin, store.Selection{IDs: []int64{own.ID, 999}}, true)
	require.ErrorIs(t, err, store.ErrNotFound)
	require.Equal(t, []int64{own.ID}, ids(inbox(t, f.db, f.u["ivan"], store.ListQuery{})))
}

// Review finding: the same letter listed twice ("5 acme#5") must not fail the whole delete.
func TestDeleteDuplicateListedID(t *testing.T) {
	f := newDeleteFixture(t)
	m := send(t, f.db, f.u["me"], model.KindInfo, "ivan")
	res, err := f.del(t, f.user("ivan"), store.Selection{IDs: []int64{m.ID, m.ID}}, false)
	require.NoError(t, err)
	require.Equal(t, []int64{m.ID}, res.Deleted)
}
