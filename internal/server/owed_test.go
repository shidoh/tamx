package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

// letter sends a letter as user, optionally from an endpoint, and returns its number.
func (e *env) letter(t *testing.T, user string, in api.SendRequest, hdr ...string) int64 {
	t.Helper()
	b, err := json.Marshal(in)
	require.NoError(t, err)
	resp := e.do(t, user, http.MethodPost, "/api/v1/messages", bytes.NewReader(b), hdr...)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	return decode[api.MessageRef](t, resp).ID
}

// ask sends a request with the subject "ask" and returns its number.
func (e *env) ask(t *testing.T, from string, to ...string) int64 {
	t.Helper()
	return e.letter(t, from, api.SendRequest{To: to, Subject: "ask", Body: "b", Kind: "request"})
}

// answer replies to everyone on letter id with a letter of kind and returns its number.
func (e *env) answer(t *testing.T, user string, id int64, kind string) int64 {
	t.Helper()
	return e.letter(t, user, api.SendRequest{Subject: "re", Body: "b", Kind: kind, InReplyTo: &id, ReplyAll: true})
}

// view lists a view of the user's mail ("owed", "awaiting"), with more parameters in query ("&all=true").
func (e *env) view(t *testing.T, user, view, query string, hdr ...string) api.MessageList {
	t.Helper()
	resp := e.do(t, user, http.MethodGet, "/api/v1/messages?view="+view+query, nil, hdr...)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	return decode[api.MessageList](t, resp)
}

// requireView checks the letter numbers of a view, newest first, and that the total agrees.
func (e *env) requireView(t *testing.T, user, view string, want ...int64) {
	t.Helper()
	list := e.view(t, user, view, "")
	got := []int64{}
	for _, h := range list.Messages {
		got = append(got, h.ID)
	}
	require.Equal(t, append([]int64{}, want...), got, "%s of %s", view, user)
	require.Equal(t, len(want), list.Total, "total of %s of %s", view, user)
}

func TestOwedListsADirectRequestUntilItsAnswer(t *testing.T) {
	e := newEnv(t)
	id := e.ask(t, "me", "jack")
	e.letter(t, "me", api.SendRequest{To: []string{"jack"}, Subject: "fyi", Body: "b", Kind: "info"})

	e.requireView(t, "jack", "owed", id)
	e.requireView(t, "me", "owed")
	e.requireView(t, "pete", "owed")
	e.requireView(t, "me", "awaiting", id)

	e.answer(t, "jack", id, "info")

	e.requireView(t, "jack", "owed")
	e.requireView(t, "me", "awaiting")
}

func TestOwedLeavesOutLettersToOneself(t *testing.T) {
	e := newEnv(t)
	e.ask(t, "me", "me")
	both := e.ask(t, "me", "me", "jack")

	e.requireView(t, "me", "owed")
	e.requireView(t, "jack", "owed", both)
	e.requireView(t, "me", "awaiting", both)
}

func TestOwedLeavesOutMutedRequests(t *testing.T) {
	e := newEnv(t)
	resp := e.postJSON(t, "jack", "/api/v1/rules", api.Rule{From: "pete", Folder: "Muted", MarkRead: true})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	muted := e.ask(t, "pete", "jack")
	id := e.ask(t, "me", "jack")

	e.requireView(t, "jack", "owed", id)
	e.requireView(t, "pete", "awaiting", muted)
}

// group makes the group backend of jack and pete.
func (e *env) group(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, e.db.CreateGroup(ctx, 0, "backend"))
	require.NoError(t, e.db.AddMember(ctx, 0, "backend", "jack"))
	require.NoError(t, e.db.AddMember(ctx, 0, "backend", "pete"))
}

func TestOwedGroupRequestIsClearedForAllByOneAnswer(t *testing.T) {
	e := newEnv(t)
	e.group(t)
	id := e.ask(t, "me", "backend")
	e.requireView(t, "jack", "owed", id)
	e.requireView(t, "pete", "owed", id)

	// jack answers me alone: pete never sees the answer, but the request is no longer open
	e.letter(t, "jack", api.SendRequest{Subject: "re", Body: "b", Kind: "info", InReplyTo: &id})

	e.requireView(t, "jack", "owed")
	e.requireView(t, "pete", "owed")
	e.requireView(t, "me", "awaiting")
}

func TestOwedStaysAfterAFollowUpByTheRequester(t *testing.T) {
	e := newEnv(t)
	id := e.ask(t, "me", "jack")
	e.answer(t, "me", id, "info")
	e.requireView(t, "jack", "owed", id)
	e.requireView(t, "me", "awaiting", id)

	again := e.answer(t, "me", id, "request")
	e.requireView(t, "jack", "owed", again, id)
	e.requireView(t, "me", "awaiting", again, id)
}

func TestOwedLeavesOutClosedThreadsUntilReopened(t *testing.T) {
	e := newEnv(t)
	id := e.ask(t, "me", "jack")
	e.ok(t, "me", http.MethodPost, "/api/v1/threads/"+itoa(id)+"/close")
	e.requireView(t, "jack", "owed")
	e.requireView(t, "me", "awaiting")

	e.ok(t, "me", http.MethodPost, "/api/v1/threads/"+itoa(id)+"/reopen")
	e.requireView(t, "jack", "owed", id)
	e.requireView(t, "me", "awaiting", id)
}

func TestOwedKeepsReadAndArchivedRequests(t *testing.T) {
	e := newEnv(t)
	id := e.ask(t, "me", "jack")
	e.ok(t, "jack", http.MethodPost, "/api/v1/messages/"+itoa(id)+"/read")
	require.Equal(t, http.StatusOK,
		e.postJSON(t, "jack", "/api/v1/messages/move", api.MoveRequest{IDs: []int64{id}, Folder: "Archive"}).StatusCode)

	e.requireView(t, "jack", "owed", id)
	list := e.view(t, "jack", "owed", "")
	require.Equal(t, "Archive", list.Messages[0].Folder)
	require.True(t, list.Messages[0].Read)
}

func TestOwedHidesRequestsToAnotherEndpoint(t *testing.T) {
	e := newEnv(t)
	require.Equal(t, http.StatusOK, e.do(t, "jack", http.MethodGet, "/api/v1/me", nil, endpointHeader, "hermes.home").StatusCode)
	id := e.ask(t, "me", "jack+hermes.home")

	require.Len(t, e.view(t, "jack", "owed", "", endpointHeader, "hermes.home").Messages, 1)
	hidden := e.view(t, "jack", "owed", "", endpointHeader, "cli.laptop")
	require.Empty(t, hidden.Messages)
	require.Zero(t, hidden.Total)
	all := e.view(t, "jack", "owed", "&all=true", endpointHeader, "cli.laptop")
	require.Len(t, all.Messages, 1)
	require.Equal(t, id, all.Messages[0].ID)
}

// A reply that asks clears the request it answers and is itself awaited and owed.
func TestRequestSentAsAReply(t *testing.T) {
	e := newEnv(t)
	e.group(t)
	id := e.ask(t, "me", "backend")

	back := e.answer(t, "jack", id, "request")

	e.requireView(t, "me", "awaiting")
	e.requireView(t, "jack", "awaiting", back)
	e.requireView(t, "me", "owed", back)
	e.requireView(t, "pete", "owed", back)
	e.requireView(t, "jack", "owed")

	e.answer(t, "me", back, "info")

	e.requireView(t, "jack", "awaiting")
	e.requireView(t, "me", "owed")
	e.requireView(t, "pete", "owed")
	e.requireView(t, "me", "awaiting")
}

func TestOwedShowsWhoTookTheThread(t *testing.T) {
	e := newEnv(t)
	e.group(t)
	id := e.ask(t, "me", "backend")
	require.Equal(t, http.StatusOK, e.do(t, "pete", http.MethodPost, "/api/v1/threads/"+itoa(id)+"/take", nil).StatusCode)

	list := e.view(t, "jack", "owed", "")

	require.Len(t, list.Messages, 1, "taking a thread does not answer it")
	require.Equal(t, "pete", list.Messages[0].TakenBy)
}

func TestOwedFiltersPagesAndCounts(t *testing.T) {
	e := newEnv(t)
	first := e.ask(t, "me", "jack")
	second := e.letter(t, "pete", api.SendRequest{To: []string{"jack"}, Subject: "rollout", Body: "b", Kind: "request"})
	third := e.ask(t, "me", "jack")
	e.ok(t, "jack", http.MethodPost, "/api/v1/messages/"+itoa(third)+"/read")

	for query, want := range map[string]struct {
		ids           []int64
		total, unread int
	}{
		"":                         {[]int64{third, second, first}, 3, 2},
		"&folder=Archive":          {[]int64{third, second, first}, 3, 2}, // the view covers every folder
		"&limit=1":                 {[]int64{third}, 3, 2},
		"&before=" + itoa(third):   {[]int64{second, first}, 3, 2},
		"&from=pete":               {[]int64{second}, 1, 1},
		"&unread=true":             {[]int64{second, first}, 2, 2},
		"&q=rollout":               {[]int64{second}, 1, 1},
		"&thread=" + itoa(first):   {[]int64{first}, 1, 1},
		"&open=true&limit=2&all=1": {[]int64{third, second}, 3, 2},
	} {
		list := e.view(t, "jack", "owed", query)
		got := []int64{}
		for _, h := range list.Messages {
			got = append(got, h.ID)
		}
		require.Equal(t, want.ids, got, query)
		require.Equal(t, []int{want.total, want.unread}, []int{list.Total, list.Unread}, query)
	}
}
