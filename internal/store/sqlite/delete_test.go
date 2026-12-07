package sqlite

import (
	"context"
	"fmt"
	"path/filepath"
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

// me, jack, pete; groups backend{me, jack} and ops{jack, pete}; pete manages ops; root is admin.
func newDeleteFixture(t *testing.T) deleteFixture {
	t.Helper()
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "jack", "pete")
	tok, err := db.CreateUser(ctx, 0, "root", true)
	require.NoError(t, err)
	admin, err := db.UserByToken(ctx, tok)
	require.NoError(t, err)
	for g, members := range map[string][]string{"backend": {"me", "jack"}, "ops": {"jack", "pete"}} {
		require.NoError(t, db.CreateGroup(ctx, 0, g))
		for _, m := range members {
			require.NoError(t, db.AddMember(ctx, 0, g, m))
		}
	}
	require.NoError(t, db.AddManager(ctx, 0, "ops", "pete"))
	return deleteFixture{db: db, u: u, admin: admin}
}

func (f deleteFixture) user(name string) store.User { return store.User{ID: f.u[name], Name: name} }

func (f deleteFixture) del(t *testing.T, actor store.User, sel store.Selection, everyone bool) (store.DeleteResult, error) {
	t.Helper()
	return f.db.DeleteMessages(context.Background(), actor, sel, everyone)
}

func TestDeleteOwnPersonalCopy(t *testing.T) {
	f := newDeleteFixture(t)
	m := send(t, f.db, f.u["me"], model.KindInfo, "jack")

	res, err := f.del(t, f.user("jack"), store.Selection{IDs: []int64{m.ID}}, false)
	require.NoError(t, err)
	require.Equal(t, []int64{m.ID}, res.Deleted)
	require.Empty(t, inbox(t, f.db, f.u["jack"], store.ListQuery{}))
	require.Equal(t, []int64{m.ID}, ids(inbox(t, f.db, f.u["me"], store.ListQuery{Folder: model.FolderSent})), "sender keeps it")
}

func TestDeleteOwnCopyByEndpointAddress(t *testing.T) {
	f := newDeleteFixture(t)
	touch(t, f.db, f.u["jack"], "cli.box")
	m := send(t, f.db, f.u["me"], model.KindInfo, "jack+cli.box")
	res, err := f.del(t, f.user("jack"), store.Selection{IDs: []int64{m.ID}}, false)
	require.NoError(t, err)
	require.Equal(t, []int64{m.ID}, res.Deleted)
}

func TestDeleteGroupOnlyRefused(t *testing.T) {
	f := newDeleteFixture(t)
	m := send(t, f.db, f.u["me"], model.KindInfo, "backend")

	_, err := f.del(t, f.user("jack"), store.Selection{IDs: []int64{m.ID}}, false)
	require.ErrorIs(t, err, store.ErrGroupLetter)
	require.Equal(t, []int64{m.ID}, ids(inbox(t, f.db, f.u["jack"], store.ListQuery{})), "copy stays")
}

func TestDeleteRangeMixed(t *testing.T) {
	f := newDeleteFixture(t)
	personal := send(t, f.db, f.u["me"], model.KindInfo, "jack")
	group := send(t, f.db, f.u["me"], model.KindInfo, "backend")
	foreign := send(t, f.db, f.u["me"], model.KindInfo, "me")

	res, err := f.del(t, f.user("jack"), store.Selection{Ranges: []store.IDRange{{From: personal.ID, To: foreign.ID}}}, false)
	require.NoError(t, err)
	require.Equal(t, []int64{personal.ID}, res.Deleted)
	require.Equal(t, []int64{group.ID}, res.GroupOnly)
	require.Equal(t, []int64{group.ID}, ids(inbox(t, f.db, f.u["jack"], store.ListQuery{})))
	require.Equal(t, []int64{foreign.ID}, ids(inbox(t, f.db, f.u["me"], store.ListQuery{})), "others' letters untouched")
}

func TestDeleteForEveryoneByAdmin(t *testing.T) {
	ctx := context.Background()
	f := newDeleteFixture(t)
	orig, err := f.db.CreateMessage(ctx, store.NewMessage{SenderID: f.u["me"], To: []string{"backend"}, Subject: "s", Body: "b",
		Kind: model.KindInfo, Attachments: []model.Attachment{{Name: "a.txt", SHA256: "abc", Size: 3}}}, nil)
	require.NoError(t, err)
	reply, err := replyFrom(t, f.db, f.u["jack"], "", orig.ID, true)
	require.NoError(t, err)

	res, err := f.del(t, f.admin, store.Selection{IDs: []int64{orig.ID}}, true)
	require.NoError(t, err)
	require.Equal(t, []int64{orig.ID}, res.Deleted)

	require.NotContains(t, ids(inbox(t, f.db, f.u["jack"], store.ListQuery{})), orig.ID)
	require.NotContains(t, ids(inbox(t, f.db, f.u["me"], store.ListQuery{Folder: model.FolderSent})), orig.ID)
	_, err = f.db.GetMessage(ctx, f.u["jack"], orig.ID)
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
	personal := send(t, f.db, f.u["me"], model.KindInfo, "pete")

	_, err := f.del(t, f.user("pete"), store.Selection{IDs: []int64{both.ID}}, true)
	require.ErrorIs(t, err, store.ErrForbidden)
	_, err = f.del(t, f.user("pete"), store.Selection{IDs: []int64{personal.ID}}, true)
	require.ErrorIs(t, err, store.ErrForbidden, "a letter to no group is the administrator's")

	res, err := f.del(t, f.user("pete"), store.Selection{Ranges: []store.IDRange{{From: both.ID, To: personal.ID}}}, true)
	require.NoError(t, err)
	require.Equal(t, []int64{opsOnly.ID}, res.Deleted)
	require.ElementsMatch(t, []int64{both.ID}, ids(inbox(t, f.db, f.u["jack"], store.ListQuery{})))
}

func TestDeleteListedStrict(t *testing.T) {
	f := newDeleteFixture(t)
	own := send(t, f.db, f.u["me"], model.KindInfo, "jack")
	foreign := send(t, f.db, f.u["me"], model.KindInfo, "pete")

	_, err := f.del(t, f.user("jack"), store.Selection{IDs: []int64{own.ID, foreign.ID}}, false)
	require.ErrorIs(t, err, store.ErrNotFound)
	require.Equal(t, []int64{own.ID}, ids(inbox(t, f.db, f.u["jack"], store.ListQuery{})))

	_, err = f.del(t, f.admin, store.Selection{IDs: []int64{own.ID, 999}}, true)
	require.ErrorIs(t, err, store.ErrNotFound)
	require.Equal(t, []int64{own.ID}, ids(inbox(t, f.db, f.u["jack"], store.ListQuery{})))
}

// Review finding: the same letter listed twice ("5 acme#5") must not fail the whole delete.
func TestDeleteDuplicateListedID(t *testing.T) {
	f := newDeleteFixture(t)
	m := send(t, f.db, f.u["me"], model.KindInfo, "jack")
	res, err := f.del(t, f.user("jack"), store.Selection{IDs: []int64{m.ID, m.ID}}, false)
	require.NoError(t, err)
	require.Equal(t, []int64{m.ID}, res.Deleted)
}

func TestDeleteForEveryoneManagerOnlyHisGroups(t *testing.T) {
	f := newDeleteFixture(t)
	touch(t, f.db, f.u["jack"], "cli.box")
	withPerson := send(t, f.db, f.u["me"], model.KindInfo, "ops", "jack")
	withHimself := send(t, f.db, f.u["me"], model.KindInfo, "ops", "pete")
	withEndpoint := send(t, f.db, f.u["me"], model.KindInfo, "ops", "jack+cli.box")

	_, err := f.del(t, f.user("pete"), store.Selection{IDs: []int64{withPerson.ID}}, true)
	require.ErrorIs(t, err, store.ErrForbidden)
	require.ErrorContains(t, err, "was also sent to jack; only an administrator deletes it for everyone")

	res, err := f.del(t, f.user("pete"), store.Selection{Ranges: []store.IDRange{{From: withPerson.ID, To: withEndpoint.ID}}}, true)
	require.NoError(t, err)
	require.Equal(t, []int64{withHimself.ID}, res.Deleted, "a letter to his group and to himself is his to delete")
}

func TestDeleteForEveryoneManagerUnmanagedGroupNamed(t *testing.T) {
	f := newDeleteFixture(t)
	both := send(t, f.db, f.u["me"], model.KindInfo, "ops", "backend")
	_, err := f.del(t, f.user("pete"), store.Selection{IDs: []int64{both.ID}}, true)
	require.ErrorIs(t, err, store.ErrForbidden)
	require.ErrorContains(t, err, "was also sent to backend, a group you do not manage")
}

func TestDeleteForEveryoneManagerMustHaveTheLetter(t *testing.T) {
	ctx := context.Background()
	f := newDeleteFixture(t)
	require.NoError(t, f.db.AddManager(ctx, 0, "ops", "me")) // manages ops but is not a member
	fromJack := send(t, f.db, f.u["jack"], model.KindInfo, "ops")
	fromMe := send(t, f.db, f.u["me"], model.KindInfo, "ops")

	_, err := f.del(t, f.user("me"), store.Selection{IDs: []int64{fromJack.ID}}, true)
	require.ErrorIs(t, err, store.ErrNotFound, "a letter that never reached him looks like no letter")

	res, err := f.del(t, f.user("me"), store.Selection{Ranges: []store.IDRange{{From: fromJack.ID, To: fromMe.ID}}}, true)
	require.NoError(t, err)
	require.Equal(t, []int64{fromMe.ID}, res.Deleted, "the sender has the letter in Sent")
}

func TestDeleteForEveryoneRecreatedGroupKeepsNoOldLetters(t *testing.T) {
	ctx := context.Background()
	f := newDeleteFixture(t)
	old := send(t, f.db, f.u["me"], model.KindInfo, "ops")
	require.NoError(t, f.db.DeleteGroup(ctx, 0, "ops"))
	require.NoError(t, f.db.CreateGroup(ctx, 0, "ops"))
	require.NoError(t, f.db.AddMember(ctx, 0, "ops", "pete"))
	require.NoError(t, f.db.AddManager(ctx, 0, "ops", "pete"))
	fresh := send(t, f.db, f.u["me"], model.KindInfo, "ops")

	_, err := f.del(t, f.user("pete"), store.Selection{IDs: []int64{old.ID}}, true)
	require.ErrorIs(t, err, store.ErrForbidden)
	require.ErrorContains(t, err, "was written to an earlier group named ops")

	res, err := f.del(t, f.user("pete"), store.Selection{Ranges: []store.IDRange{{From: old.ID, To: fresh.ID}}}, true)
	require.NoError(t, err)
	require.Equal(t, []int64{fresh.ID}, res.Deleted)

	res, err = f.del(t, f.admin, store.Selection{IDs: []int64{old.ID}}, true)
	require.NoError(t, err)
	require.Equal(t, []int64{old.ID}, res.Deleted, "the administrator still can")
}

func TestDeleteForEveryoneAuditsLetterNumber(t *testing.T) {
	ctx := context.Background()
	db, err := Open(filepath.Join(t.TempDir(), "tamx.db"), WithTeam("acme"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	u := seedUsers(t, db, "sam", "jack")
	m := send(t, db, u["sam"], model.KindInfo, "jack")

	_, err = db.DeleteMessages(ctx, store.User{ID: u["sam"], Name: "sam", Admin: true}, store.Selection{IDs: []int64{m.ID}}, true)
	require.NoError(t, err)

	audit, err := db.Audit(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, "message.delete", audit[0].Action)
	require.Equal(t, fmt.Sprintf("acme#%d", m.ID), audit[0].Target)
}
