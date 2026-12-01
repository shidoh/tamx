package sqlite

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

func send(t *testing.T, db *DB, from int64, kind model.Kind, to ...string) model.Message {
	t.Helper()
	m, err := db.CreateMessage(context.Background(), store.NewMessage{SenderID: from, To: to, Subject: "s", Body: "b", Kind: kind}, nil)
	require.NoError(t, err)
	return m
}

func ids(hs []store.Header) []int64 {
	out := make([]int64, len(hs))
	for i, h := range hs {
		out[i] = h.ID
	}
	return out
}

func TestTouchEndpointAndList(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "ivan")
	require.NoError(t, db.TouchEndpoint(ctx, u["me"], "hermes.home"))
	require.NoError(t, db.TouchEndpoint(ctx, u["me"], "cli.laptop"))
	require.NoError(t, db.TouchEndpoint(ctx, u["me"], "cli.laptop")) // upsert
	eps, err := db.Endpoints(ctx)
	require.NoError(t, err)
	require.Equal(t, map[string][]string{"me": {"cli.laptop", "hermes.home"}}, eps)
}

func TestSelfDelivery(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "ivan")
	require.NoError(t, db.CreateGroup(ctx, 0, "backend"))
	require.NoError(t, db.AddMember(ctx, 0, "backend", "me"))
	require.NoError(t, db.AddMember(ctx, 0, "backend", "ivan"))

	personal := send(t, db, u["me"], model.KindInfo, "me")
	require.Equal(t, []int64{personal.ID}, ids(inbox(t, db, u["me"], store.ListQuery{})))

	group := send(t, db, u["me"], model.KindInfo, "backend")
	require.Equal(t, []int64{personal.ID}, ids(inbox(t, db, u["me"], store.ListQuery{})), "no copy through a group")
	require.Equal(t, []int64{group.ID}, ids(inbox(t, db, u["ivan"], store.ListQuery{})))

	// personally and through the group: one copy
	both := send(t, db, u["me"], model.KindInfo, "backend", "me")
	require.Equal(t, []int64{both.ID, personal.ID}, ids(inbox(t, db, u["me"], store.ListQuery{})))
	require.Len(t, inbox(t, db, u["me"], store.ListQuery{Folder: model.FolderSent}), 3)
}

func TestEndpointTargeting(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "ivan")
	require.NoError(t, db.TouchEndpoint(ctx, u["me"], "hermes.home"))
	require.NoError(t, db.TouchEndpoint(ctx, u["me"], "cli.laptop"))

	m := send(t, db, u["me"], model.KindInfo, "me+hermes.home")
	require.Equal(t, []string{"me+hermes.home"}, m.To)
	require.Equal(t, []int64{m.ID}, ids(inbox(t, db, u["me"], store.ListQuery{Endpoint: "hermes.home"})))
	require.Empty(t, inbox(t, db, u["me"], store.ListQuery{Endpoint: "cli.laptop"}))
	require.Equal(t, []int64{m.ID}, ids(inbox(t, db, u["me"], store.ListQuery{Endpoint: "cli.laptop", All: true})))
	require.Equal(t, []int64{m.ID}, ids(inbox(t, db, u["me"], store.ListQuery{})), "no endpoint means everything")

	// another person writes to an endpoint
	fromIvan := send(t, db, u["ivan"], model.KindInfo, "me+cli.laptop")
	require.Equal(t, []int64{fromIvan.ID}, ids(inbox(t, db, u["me"], store.ListQuery{Endpoint: "cli.laptop"})))

	// personally and through an endpoint: one copy, visible everywhere
	both := send(t, db, u["ivan"], model.KindInfo, "me+hermes.home", "me")
	require.Equal(t, []int64{both.ID, fromIvan.ID}, ids(inbox(t, db, u["me"], store.ListQuery{Endpoint: "cli.laptop"})))

	// an untargeted letter is visible in every endpoint
	plain := send(t, db, u["ivan"], model.KindInfo, "me")
	require.Contains(t, ids(inbox(t, db, u["me"], store.ListQuery{Endpoint: "hermes.home"})), plain.ID)
}

func TestUnknownEndpoint(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "ivan")
	require.NoError(t, db.CreateGroup(ctx, 0, "backend"))
	require.NoError(t, db.TouchEndpoint(ctx, u["ivan"], "cli.pc"))

	_, err := db.CreateMessage(ctx, store.NewMessage{SenderID: u["me"],
		To:      []string{"ivan+cli.pc", "ivan+hermes.home", "backend+cli.pc", "ghost+cli.pc", "me+cli.pc"},
		Subject: "s", Body: "b", Kind: model.KindInfo}, nil)
	var ue *store.UnknownRecipientsError
	require.True(t, errors.As(err, &ue))
	require.Equal(t, []string{"backend+cli.pc", "ghost+cli.pc", "ivan+hermes.home", "me+cli.pc"}, ue.Names)
	require.Empty(t, inbox(t, db, u["ivan"], store.ListQuery{}))
}

func TestAwaitingExcludesLettersToSelf(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "ivan")
	require.NoError(t, db.TouchEndpoint(ctx, u["me"], "hermes.home"))

	send(t, db, u["me"], model.KindRequest, "me")
	send(t, db, u["me"], model.KindRequest, "me+hermes.home", "me")
	mixed := send(t, db, u["me"], model.KindRequest, "me+hermes.home", "ivan")
	require.Equal(t, []int64{mixed.ID}, ids(inbox(t, db, u["me"], store.ListQuery{Awaiting: true})))
}

// sendFrom sends a letter from the sender's endpoint ("" = none).
func sendFrom(t *testing.T, db *DB, from int64, endpoint string, to ...string) model.Message {
	t.Helper()
	m, err := db.CreateMessage(context.Background(), store.NewMessage{
		SenderID: from, SenderEndpoint: endpoint, To: to, Subject: "s", Body: "b", Kind: model.KindInfo}, nil)
	require.NoError(t, err)
	return m
}

// replyFrom replies to id from the sender's endpoint.
func replyFrom(t *testing.T, db *DB, from int64, endpoint string, id int64, all bool) (model.Message, error) {
	t.Helper()
	return db.CreateMessage(context.Background(), store.NewMessage{
		SenderID: from, SenderEndpoint: endpoint, Subject: "re", Body: "b", Kind: model.KindInfo, InReplyTo: &id, ReplyAll: all}, nil)
}

func TestSenderEndpointIsPartOfFrom(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "ivan")
	m := sendFrom(t, db, u["me"], "cli.laptop", "ivan")
	require.Equal(t, "me+cli.laptop", m.From)
	got, err := db.GetMessage(ctx, u["ivan"], m.ID)
	require.NoError(t, err)
	require.Equal(t, "me+cli.laptop", got.From)
	hs := inbox(t, db, u["ivan"], store.ListQuery{From: "me"})
	require.Len(t, hs, 1, "from= filters by the person")
	require.Equal(t, "me+cli.laptop", hs[0].From)
	require.Equal(t, "me", sendFrom(t, db, u["me"], "", "ivan").From)
}

func TestReplyReturnsToSenderEndpoint(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "ivan")
	for _, ep := range []string{"hermes.home", "cli.laptop"} {
		require.NoError(t, db.TouchEndpoint(ctx, u["me"], ep))
	}
	ids := func(ep string) []int64 { return ids(inbox(t, db, u["me"], store.ListQuery{Endpoint: ep})) }

	// laptop writes to Hermes; Hermes' reply comes back to the laptop only
	orig := sendFrom(t, db, u["me"], "cli.laptop", "me+hermes.home")
	rep, err := replyFrom(t, db, u["me"], "hermes.home", orig.ID, true)
	require.NoError(t, err)
	require.Equal(t, []string{"me+cli.laptop"}, rep.To)
	require.Contains(t, ids("cli.laptop"), rep.ID)
	require.NotContains(t, ids("hermes.home"), rep.ID)

	// a letter to me personally, answered from another endpoint, goes back to the writing endpoint
	note := sendFrom(t, db, u["me"], "cli.laptop", "me")
	rep, err = replyFrom(t, db, u["me"], "hermes.home", note.ID, true)
	require.NoError(t, err)
	require.Equal(t, []string{"me+cli.laptop"}, rep.To)

	// answering a note to self from the same endpoint falls back to me personally
	rep, err = replyFrom(t, db, u["me"], "cli.laptop", note.ID, true)
	require.NoError(t, err)
	require.Equal(t, []string{"me"}, rep.To)

	// another person's reply is targeted at my writing endpoint
	toIvan := sendFrom(t, db, u["me"], "cli.laptop", "ivan")
	rep, err = replyFrom(t, db, u["ivan"], "", toIvan.ID, false)
	require.NoError(t, err)
	require.Equal(t, []string{"me+cli.laptop"}, rep.To)
	require.Contains(t, ids("cli.laptop"), rep.ID)
	require.NotContains(t, ids("hermes.home"), rep.ID)
}

func TestReplyAllGivesNoCopyToReplier(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "ivan", "petr")
	require.NoError(t, db.TouchEndpoint(ctx, u["me"], "cli.laptop"))
	orig := sendFrom(t, db, u["ivan"], "", "me", "petr")
	rep, err := replyFrom(t, db, u["me"], "cli.laptop", orig.ID, true)
	require.NoError(t, err)
	require.Equal(t, []string{"ivan", "petr"}, rep.To)
	require.NotContains(t, ids(inbox(t, db, u["me"], store.ListQuery{})), rep.ID)
}

func TestGroupOfOnlySenderHasNoRecipients(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me")
	require.NoError(t, db.CreateGroup(ctx, 0, "solo"))
	require.NoError(t, db.AddMember(ctx, 0, "solo", "me"))
	_, err := db.CreateMessage(ctx, store.NewMessage{SenderID: u["me"], To: []string{"solo"}, Subject: "s", Body: "b", Kind: model.KindInfo}, nil)
	require.ErrorIs(t, err, store.ErrNoRecipients)
	require.Empty(t, inbox(t, db, u["me"], store.ListQuery{Folder: model.FolderSent}), "nothing stored")
}

func TestMarkReadOwnSentLetter(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "ivan", "eve")
	m := send(t, db, u["me"], model.KindInfo, "ivan")
	require.NoError(t, db.MarkRead(ctx, u["me"], m.ID), "the sender reading his own letter is a no-op")
	require.ErrorIs(t, db.MarkRead(ctx, u["eve"], m.ID), store.ErrNotFound)
	require.ErrorIs(t, db.MarkRead(ctx, u["me"], 999), store.ErrNotFound)
	require.NoError(t, db.MarkRead(ctx, u["ivan"], m.ID))
	require.True(t, inbox(t, db, u["ivan"], store.ListQuery{})[0].Read)
}
