package sqlite

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
	"github.com/stretchr/testify/require"
)

func seedUsers(t *testing.T, db *DB, names ...string) map[string]int64 {
	t.Helper()
	ids := map[string]int64{}
	for _, n := range names {
		tok, err := db.CreateUser(context.Background(), 0, n, false)
		require.NoError(t, err)
		u, err := db.UserByToken(context.Background(), tok)
		require.NoError(t, err)
		ids[n] = u.ID
	}
	return ids
}

func inbox(t *testing.T, db *DB, uid int64, q store.ListQuery) []store.Header {
	t.Helper()
	hs, err := db.ListMessages(context.Background(), uid, q)
	require.NoError(t, err)
	return hs
}

func TestUnknownRecipientsRejectAll(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "jack")

	_, err := db.CreateMessage(ctx, store.NewMessage{
		SenderID: u["me"], To: []string{"jack", "ghost", "nobody", "ghost"}, Subject: "s", Body: "b", Kind: model.KindInfo,
	}, nil)
	var ue *store.UnknownRecipientsError
	require.True(t, errors.As(err, &ue))
	require.Equal(t, []string{"ghost", "nobody"}, ue.Names)
	require.Contains(t, err.Error(), "ghost")
	require.Empty(t, inbox(t, db, u["jack"], store.ListQuery{Folder: model.FolderInbox}))
	require.Empty(t, inbox(t, db, u["me"], store.ListQuery{Folder: model.FolderSent}))
}

func TestGroupDeliveryDedupAndSenderExcluded(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "jack", "pete")
	require.NoError(t, db.CreateGroup(ctx, 0, "backend"))
	for _, n := range []string{"me", "jack", "pete"} {
		require.NoError(t, db.AddMember(ctx, 0, "backend", n))
	}

	var routed []string
	msg, err := db.CreateMessage(ctx, store.NewMessage{
		SenderID: u["me"], To: []string{"backend", "jack"}, Subject: "s", Body: "b", Kind: model.KindInfo,
		Attachments: []model.Attachment{{Name: "a.txt", SHA256: "abc", Size: 3}},
	}, func(in store.RouteInput) model.Action {
		routed = append(routed, in.Recipient)
		require.Equal(t, []string{"backend"}, in.SenderGroups)
		require.NotZero(t, in.Msg.ID)
		require.Equal(t, in.Msg.ID, in.Msg.ThreadID)
		return model.Action{}
	})
	require.NoError(t, err)
	require.Equal(t, "me", msg.From)
	require.Equal(t, []string{"backend", "jack"}, msg.To)
	require.ElementsMatch(t, []string{"jack", "pete"}, routed)

	for _, n := range []string{"jack", "pete"} {
		hs := inbox(t, db, u[n], store.ListQuery{Folder: model.FolderInbox})
		require.Len(t, hs, 1)
		require.False(t, hs[0].Read)
		require.Equal(t, 1, hs[0].AttachmentCount)
		require.Equal(t, "me", hs[0].From)
	}
	require.Empty(t, inbox(t, db, u["me"], store.ListQuery{Folder: model.FolderInbox}))
	sent := inbox(t, db, u["me"], store.ListQuery{Folder: model.FolderSent})
	require.Len(t, sent, 1)
	require.Equal(t, msg.ID, sent[0].ID)
}

func TestRouteAppliesActionAndNilRouteIsInbox(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "jack")
	_, err := db.CreateMessage(ctx, store.NewMessage{SenderID: u["me"], To: []string{"jack"}, Subject: "s", Body: "b", Kind: model.KindInfo},
		func(store.RouteInput) model.Action { return model.Action{Folder: "Work/Boss", MarkRead: true} })
	require.NoError(t, err)
	hs := inbox(t, db, u["jack"], store.ListQuery{Folder: "Work/Boss"})
	require.Len(t, hs, 1)
	require.True(t, hs[0].Read)
	require.Empty(t, inbox(t, db, u["jack"], store.ListQuery{Folder: model.FolderInbox}))
	require.Empty(t, inbox(t, db, u["jack"], store.ListQuery{Folder: "Work/Boss", UnreadOnly: true}))
}

func TestReplyThreadAndAwaiting(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "jack")

	req, err := db.CreateMessage(ctx, store.NewMessage{SenderID: u["me"], To: []string{"jack"}, Subject: "q", Body: "b", Kind: model.KindRequest}, nil)
	require.NoError(t, err)
	_, err = db.CreateMessage(ctx, store.NewMessage{SenderID: u["me"], To: []string{"jack"}, Subject: "fyi", Body: "b", Kind: model.KindInfo}, nil)
	require.NoError(t, err)
	require.Len(t, inbox(t, db, u["me"], store.ListQuery{Awaiting: true}), 1)

	rep, err := db.CreateMessage(ctx, store.NewMessage{SenderID: u["jack"], Subject: "re", Body: "ok", Kind: model.KindInfo, InReplyTo: &req.ID}, nil)
	require.NoError(t, err)
	require.Equal(t, req.ThreadID, rep.ThreadID)
	require.Equal(t, []string{"me"}, rep.To)
	require.Equal(t, &req.ID, rep.InReplyTo)
	require.Empty(t, inbox(t, db, u["me"], store.ListQuery{Awaiting: true}))
	require.Len(t, inbox(t, db, u["me"], store.ListQuery{Folder: model.FolderInbox}), 1)

	got, err := db.GetMessage(ctx, u["me"], rep.ID)
	require.NoError(t, err)
	require.Equal(t, rep.ThreadID, got.ThreadID)
	require.Equal(t, "ok", got.Body)

	// a reply to a message the sender cannot access
	third := seedUsers(t, db, "eve")
	_, err = db.CreateMessage(ctx, store.NewMessage{SenderID: third["eve"], Subject: "x", Body: "y", Kind: model.KindInfo, InReplyTo: &req.ID}, nil)
	require.ErrorIs(t, err, store.ErrNotFound)
}

func TestReplyAllKeepsGroups(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "jack", "pete")
	require.NoError(t, db.CreateGroup(ctx, 0, "backend"))
	require.NoError(t, db.AddMember(ctx, 0, "backend", "jack"))
	require.NoError(t, db.AddMember(ctx, 0, "backend", "pete"))

	orig, err := db.CreateMessage(ctx, store.NewMessage{SenderID: u["me"], To: []string{"backend"}, Subject: "s", Body: "b", Kind: model.KindRequest}, nil)
	require.NoError(t, err)
	rep, err := db.CreateMessage(ctx, store.NewMessage{SenderID: u["jack"], Subject: "re", Body: "r", Kind: model.KindInfo, InReplyTo: &orig.ID, ReplyAll: true}, nil)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"me", "backend"}, rep.To)
	require.Len(t, inbox(t, db, u["me"], store.ListQuery{Folder: model.FolderInbox}), 1)
	require.Len(t, inbox(t, db, u["pete"], store.ListQuery{Folder: model.FolderInbox}), 2)
	require.Len(t, inbox(t, db, u["jack"], store.ListQuery{Folder: model.FolderInbox}), 1) // only the original
}

func TestMoveAndReservedFolder(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "jack")
	m1, err := db.CreateMessage(ctx, store.NewMessage{SenderID: u["me"], To: []string{"jack"}, Subject: "1", Body: "b", Kind: model.KindInfo}, nil)
	require.NoError(t, err)
	m2, err := db.CreateMessage(ctx, store.NewMessage{SenderID: u["me"], To: []string{"jack"}, Subject: "2", Body: "b", Kind: model.KindInfo}, nil)
	require.NoError(t, err)

	require.ErrorIs(t, moveErr(db.Move(ctx, u["jack"], store.Selection{IDs: []int64{m1.ID}}, model.FolderSent)), model.ErrReservedFolder)
	require.ErrorIs(t, moveErr(db.Move(ctx, u["jack"], store.Selection{IDs: []int64{m1.ID}}, "bad//x")), model.ErrBadFolder)
	require.ErrorIs(t, moveErr(db.Move(ctx, u["jack"], store.Selection{IDs: []int64{m1.ID, 999}}, model.FolderArchive)), store.ErrNotFound)
	require.Len(t, inbox(t, db, u["jack"], store.ListQuery{Folder: model.FolderInbox}), 2) // rolled back

	require.NoError(t, moveErr(db.Move(ctx, u["jack"], store.Selection{IDs: []int64{m1.ID, m2.ID}}, model.FolderArchive)))
	hs := inbox(t, db, u["jack"], store.ListQuery{Folder: model.FolderArchive})
	require.Len(t, hs, 2)
	require.Equal(t, m2.ID, hs[0].ID) // newest first

	require.NoError(t, db.MarkRead(ctx, u["jack"], m1.ID))
	unread := inbox(t, db, u["jack"], store.ListQuery{Folder: model.FolderArchive, UnreadOnly: true})
	require.Len(t, unread, 1)
	require.Equal(t, m2.ID, unread[0].ID)
	require.NoError(t, db.MarkRead(ctx, u["me"], m1.ID)) // the sender reading his own letter: no-op

	page := inbox(t, db, u["jack"], store.ListQuery{Folder: model.FolderArchive, BeforeID: m2.ID, Limit: 1})
	require.Len(t, page, 1)
	require.Equal(t, m1.ID, page[0].ID)
	require.Len(t, inbox(t, db, u["jack"], store.ListQuery{Folder: model.FolderArchive, From: "me"}), 2)
	_, err = db.ListMessages(ctx, u["jack"], store.ListQuery{Folder: model.FolderArchive, From: "pete"})
	var unknown *store.UnknownRecipientsError
	require.ErrorAs(t, err, &unknown, "an unknown sender is an error, not an empty list")
}

func TestGetMessageForeignUser(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "jack", "eve")
	m, err := db.CreateMessage(ctx, store.NewMessage{SenderID: u["me"], To: []string{"jack"}, Subject: "s", Body: "b", Kind: model.KindInfo,
		Attachments: []model.Attachment{{Name: "a", SHA256: "h", Size: 1}}}, nil)
	require.NoError(t, err)
	_, err = db.GetMessage(ctx, u["eve"], m.ID)
	require.ErrorIs(t, err, store.ErrNotFound)
	got, err := db.GetMessage(ctx, u["jack"], m.ID)
	require.NoError(t, err)
	require.Equal(t, m.Attachments, got.Attachments)
	require.True(t, got.CreatedAt.Equal(m.CreatedAt))
}

func TestInvalidRouteFolderFallsBackToInbox(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "jack")
	for _, folder := range []string{model.FolderSent, "", "bad//x"} {
		_, err := db.CreateMessage(ctx, store.NewMessage{SenderID: u["me"], To: []string{"jack"}, Subject: "s", Body: "b", Kind: model.KindInfo},
			func(store.RouteInput) model.Action { return model.Action{Folder: folder, MarkRead: true} })
		require.NoError(t, err)
	}
	hs := inbox(t, db, u["jack"], store.ListQuery{Folder: model.FolderInbox})
	require.Len(t, hs, 3)
	for _, h := range hs {
		require.True(t, h.Read)
	}
}

func TestSelfReplyGoesToOriginalRecipients(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "jack")
	orig, err := db.CreateMessage(ctx, store.NewMessage{SenderID: u["me"], To: []string{"jack"}, Subject: "s", Body: "b", Kind: model.KindRequest}, nil)
	require.NoError(t, err)
	rep, err := db.CreateMessage(ctx, store.NewMessage{SenderID: u["me"], Subject: "again", Body: "b", Kind: model.KindInfo, InReplyTo: &orig.ID}, nil)
	require.NoError(t, err)
	require.Equal(t, []string{"jack"}, rep.To)
	require.Len(t, inbox(t, db, u["jack"], store.ListQuery{Folder: model.FolderInbox}), 2)
}

func TestNoRecipients(t *testing.T) {
	db := openTest(t)
	u := seedUsers(t, db, "me")
	_, err := db.CreateMessage(context.Background(), store.NewMessage{SenderID: u["me"], Subject: "s", Body: "b", Kind: model.KindInfo}, nil)
	require.ErrorIs(t, err, store.ErrNoRecipients)
}

func TestHasAttachmentAccess(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "jack", "pete")
	sha := strings.Repeat("ab", 32)

	_, err := db.CreateMessage(ctx, store.NewMessage{
		SenderID: u["me"], To: []string{"jack"}, Subject: "s", Body: "b", Kind: model.KindInfo,
		Attachments: []model.Attachment{{Name: "f.txt", SHA256: sha, Size: 3}},
	}, nil)
	require.NoError(t, err)

	for name, want := range map[string]bool{"me": true, "jack": true, "pete": false} {
		got, err := db.HasAttachmentAccess(ctx, u[name], sha)
		require.NoError(t, err)
		require.Equal(t, want, got, name)
	}
	got, err := db.HasAttachmentAccess(ctx, u["me"], strings.Repeat("cd", 32))
	require.NoError(t, err)
	require.False(t, got)
}

func TestCanAttach(t *testing.T) {
	db := openTest(t)
	ctx := context.Background()
	tok, err := db.CreateUser(ctx, 0, "sam", false)
	require.NoError(t, err)
	u, err := db.UserByToken(ctx, tok)
	require.NoError(t, err)
	sha := strings.Repeat("ab", 32)
	ok, err := db.CanAttach(ctx, u.ID, sha)
	require.NoError(t, err)
	require.False(t, ok)
	one := store.UploadLimits{MaxPending: 1, MaxStorage: -1}
	require.NoError(t, db.ClaimBlobUpload(ctx, u.ID, sha, 5, one))
	require.NoError(t, db.ClaimBlobUpload(ctx, u.ID, sha, 5, one), "a repeated upload is accepted at the limit")
	var quota *store.TooManyUploadsError
	require.ErrorAs(t, db.ClaimBlobUpload(ctx, u.ID, strings.Repeat("cd", 32), 5, one), &quota)
	require.Equal(t, 1, quota.Pending)
	ok, err = db.CanAttach(ctx, u.ID, sha)
	require.NoError(t, err)
	require.True(t, ok)
}

func TestClaimBlobUploadStorageQuota(t *testing.T) {
	db := openTest(t)
	ctx := context.Background()
	tok, err := db.CreateUser(ctx, 0, "sam", false)
	require.NoError(t, err)
	u, err := db.UserByToken(ctx, tok)
	require.NoError(t, err)
	limits := store.UploadLimits{MaxPending: 10, MaxStorage: 100}
	require.NoError(t, db.ClaimBlobUpload(ctx, u.ID, strings.Repeat("ab", 32), 60, limits))
	used, err := db.StorageUsed(ctx, u.ID)
	require.NoError(t, err)
	require.Equal(t, int64(60), used)

	var quota *store.StorageQuotaError
	require.ErrorAs(t, db.ClaimBlobUpload(ctx, u.ID, strings.Repeat("cd", 32), 41, limits), &quota)
	require.Equal(t, store.StorageQuotaError{Used: 60, Size: 41, Limit: 100}, *quota)
	used, err = db.StorageUsed(ctx, u.ID)
	require.NoError(t, err)
	require.Equal(t, int64(60), used, "a refused upload is not recorded")

	require.NoError(t, db.ClaimBlobUpload(ctx, u.ID, strings.Repeat("cd", 32), 40, limits), "exactly at the limit")
	require.NoError(t, db.ClaimBlobUpload(ctx, u.ID, strings.Repeat("ef", 32), 1000,
		store.UploadLimits{MaxPending: 10, MaxStorage: -1}), "a negative limit is no limit")
}

// allFoldersFixture gives jack letter A in Inbox, B moved to Archive, C muted into Muted,
// D sent to pete and E sent to himself and pete; ids are returned in that order.
func allFoldersFixture(t *testing.T) (*DB, map[string]int64, []int64) {
	t.Helper()
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "jack", "pete", "sam")
	_, err := db.AddRule(ctx, u["jack"], model.Rule{Cond: model.Condition{From: "pete"}, Act: model.Action{Folder: model.FolderMuted, MarkRead: true}})
	require.NoError(t, err)
	a := sendRouted(t, db, u["sam"], []string{"jack"}, "a")
	b := sendRouted(t, db, u["sam"], []string{"jack"}, "b")
	_, err = db.Move(ctx, u["jack"], store.Selection{IDs: []int64{b.ID}}, model.FolderArchive)
	require.NoError(t, err)
	c := sendRouted(t, db, u["pete"], []string{"jack"}, "c")
	d := sendRouted(t, db, u["jack"], []string{"pete"}, "d")
	e := sendRouted(t, db, u["jack"], []string{"jack", "pete"}, "e")
	return db, u, []int64{a.ID, b.ID, c.ID, d.ID, e.ID}
}

func TestListAllFoldersMergesFoldersAndSent(t *testing.T) {
	db, u, m := allFoldersFixture(t)
	a, b, c, d, e := m[0], m[1], m[2], m[3], m[4]

	hs := inbox(t, db, u["jack"], store.ListQuery{Folder: model.FolderAll})
	require.Equal(t, []int64{e, d, c, b, a}, ids(hs))
	folders := map[int64]string{}
	for _, h := range hs {
		folders[h.ID] = h.Folder
	}
	require.Equal(t, map[int64]string{
		a: model.FolderInbox, b: model.FolderArchive, c: model.FolderMuted, d: model.FolderSent, e: model.FolderInbox,
	}, folders)
	require.True(t, hs[1].Read, "a sent letter is read")
	require.Equal(t, []string{"pete"}, hs[1].To)
}

func TestListAllFoldersPagingAndUnread(t *testing.T) {
	db, u, m := allFoldersFixture(t)
	a, b, c, d, e := m[0], m[1], m[2], m[3], m[4]

	require.Equal(t, []int64{e, d}, ids(inbox(t, db, u["jack"], store.ListQuery{Folder: model.FolderAll, Limit: 2})))
	require.Equal(t, []int64{c, b}, ids(inbox(t, db, u["jack"], store.ListQuery{Folder: model.FolderAll, Limit: 2, BeforeID: d})))
	require.Equal(t, []int64{e, b, a}, ids(inbox(t, db, u["jack"], store.ListQuery{Folder: model.FolderAll, UnreadOnly: true})))
	require.Equal(t, []int64{b, a}, ids(inbox(t, db, u["jack"], store.ListQuery{Folder: model.FolderAll, From: "sam"})))
}

func TestListAllFoldersEndpointFilter(t *testing.T) {
	db := openTest(t)
	u := seedUsers(t, db, "jack", "pete")
	touch(t, db, u["jack"], "hermes.home")
	touch(t, db, u["jack"], "cli.laptop")
	targeted := send(t, db, u["pete"], model.KindInfo, "jack+hermes.home")
	sent := send(t, db, u["jack"], model.KindInfo, "pete")

	all := store.ListQuery{Folder: model.FolderAll, Endpoint: "cli.laptop"}
	require.Equal(t, []int64{sent.ID}, ids(inbox(t, db, u["jack"], all)))
	all.All = true
	require.Equal(t, []int64{sent.ID, targeted.ID}, ids(inbox(t, db, u["jack"], all)))
}

// A letter the user sends only to his own other endpoint is listed once: by its delivery where
// that delivery is visible, as the Sent copy elsewhere.
func TestListAllFoldersOwnLetterToOtherEndpoint(t *testing.T) {
	db := openTest(t)
	u := seedUsers(t, db, "jack")
	touch(t, db, u["jack"], "hermes.home")
	touch(t, db, u["jack"], "cli.laptop")
	m := send(t, db, u["jack"], model.KindInfo, "jack+hermes.home")

	q := store.ListQuery{Folder: model.FolderAll, Endpoint: "cli.laptop"}
	hs := inbox(t, db, u["jack"], q)
	require.Equal(t, []int64{m.ID}, ids(hs))
	require.Equal(t, model.FolderSent, hs[0].Folder)

	q.All = true
	hs = inbox(t, db, u["jack"], q)
	require.Equal(t, []int64{m.ID}, ids(hs))
	require.Equal(t, model.FolderInbox, hs[0].Folder)
}
