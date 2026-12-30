package server

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

const watchPath = "/api/v1/messages/watch"

func TestWatchBacklogOldestFirst(t *testing.T) {
	e := newEnv(t)
	first := e.sendAs(t, "jack", "me")
	second := e.sendAs(t, "pete", "me")

	res := decode[api.WatchResult](t, e.do(t, "me", http.MethodGet, watchPath+"?after=0&timeout=0", nil))
	require.False(t, res.TimedOut)
	require.Equal(t, []int64{first, second}, headerIDs(res.Messages))
	require.Equal(t, second, res.Next)
	require.False(t, res.Messages[0].Read, "watching does not mark letters read")

	res = decode[api.WatchResult](t, e.do(t, "me", http.MethodGet, fmt.Sprintf("%s?after=%d&timeout=0", watchPath, first), nil))
	require.Equal(t, []int64{second}, headerIDs(res.Messages))
}

func TestWatchStartsNowWithoutAfter(t *testing.T) {
	e := newEnv(t)
	last := e.sendAs(t, "jack", "me")

	res := decode[api.WatchResult](t, e.do(t, "me", http.MethodGet, watchPath+"?timeout=0", nil))
	require.True(t, res.TimedOut)
	require.Empty(t, res.Messages)
	require.Equal(t, last, res.Next, "next is where 'now' was, so the following call misses nothing")
}

func TestWatchWakesOnSend(t *testing.T) {
	e := newEnv(t)
	got := watchAsync(e.srv.URL+watchPath+"?after=0&timeout=20s", e.tokens["me"])
	time.Sleep(100 * time.Millisecond) // let the watch reach its wait

	start := time.Now()
	resp := e.postJSON(t, "jack", "/api/v1/messages", api.SendRequest{To: []string{"me"}, Subject: "s", Body: "b", Kind: "info"})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	sent := decode[api.MessageRef](t, resp)

	r := <-got
	require.NoError(t, r.err)
	require.Less(t, time.Since(start), 5*time.Second, "the send wakes the watch, no tick needed")
	require.Equal(t, []int64{sent.ID}, headerIDs(r.res.Messages))
}

func TestWatchTimesOut(t *testing.T) {
	e := newEnv(t)
	start := time.Now()
	res := decode[api.WatchResult](t, e.do(t, "me", http.MethodGet, watchPath+"?after=0&timeout=200ms", nil))
	require.True(t, res.TimedOut)
	require.Zero(t, res.Next)
	require.GreaterOrEqual(t, time.Since(start), 200*time.Millisecond)
}

func TestWatchIgnoresOwnSentLetters(t *testing.T) {
	e := newEnv(t)
	e.sendAs(t, "me", "jack")
	res := decode[api.WatchResult](t, e.do(t, "me", http.MethodGet, watchPath+"?after=0&timeout=0&folder=*", nil))
	require.Empty(t, res.Messages)
}

func TestWatchBadParameters(t *testing.T) {
	e := newEnv(t)
	for _, q := range []string{
		"timeout=soon", "timeout=-1s", "timeout=0&after=-1", "timeout=0&after=x", "timeout=0&view=awaiting", "timeout=0&view=owed",
		"timeout=0&before=5", "timeout=0&folder=Sent", "timeout=0&limit=x",
	} {
		requireError(t, e.do(t, "me", http.MethodGet, watchPath+"?"+q, nil), http.StatusBadRequest, api.CodeBadRequest)
	}
}

func TestWatchTimeoutIsCapped(t *testing.T) {
	d, err := watchTimeout("10m")
	require.NoError(t, err)
	require.Equal(t, maxWatchTimeout, d)
	d, err = watchTimeout("")
	require.NoError(t, err)
	require.Equal(t, defaultWatchTimeout, d)
	d, err = watchTimeout("30")
	require.NoError(t, err)
	require.Equal(t, 30*time.Second, d, "a bare number is seconds")
}

func TestWatchCapPerUser(t *testing.T) {
	h := newWatchHub()
	for range maxWatchesPerUser {
		require.True(t, h.enter(1))
	}
	require.False(t, h.enter(1))
	require.True(t, h.enter(2), "the cap is per user")
	h.leave(1)
	require.True(t, h.enter(1))
}

func TestWatchTooManyAnswers429(t *testing.T) {
	e := newEnv(t)
	me := e.userID(t, "me")
	s := newServer(e.cfg, e.db, e.blobs, slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	for range maxWatchesPerUser {
		require.True(t, s.watch.enter(me))
	}
	srv := httptest.NewServer(s.handler())
	t.Cleanup(srv.Close)
	req, err := http.NewRequest(http.MethodGet, srv.URL+watchPath+"?timeout=0", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+e.tokens["me"])
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	requireError(t, resp, http.StatusTooManyRequests, api.CodeTooManyWatches)
}

func TestWatchEndsOnShutdown(t *testing.T) {
	e := newEnv(t)
	s := newServer(e.cfg, e.db, e.blobs, slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	srv := httptest.NewServer(s.handler())
	t.Cleanup(srv.Close)
	got := watchAsync(srv.URL+watchPath+"?after=0&timeout=20s", e.tokens["me"])
	time.Sleep(100 * time.Millisecond)

	start := time.Now()
	s.watch.stop()
	r := <-got
	require.NoError(t, r.err)
	require.True(t, r.res.TimedOut)
	require.Less(t, time.Since(start), 5*time.Second)
}

type watchAnswer struct {
	res api.WatchResult
	err error
}

// watchAsync runs one watch request in the background; tests may not call require off their goroutine.
func watchAsync(url, token string) <-chan watchAnswer {
	out := make(chan watchAnswer, 1)
	go func() {
		req, err := http.NewRequest(http.MethodGet, url, nil)
		if err != nil {
			out <- watchAnswer{err: err}
			return
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			out <- watchAnswer{err: err}
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			out <- watchAnswer{err: fmt.Errorf("status %d", resp.StatusCode)}
			return
		}
		var res api.WatchResult
		err = json.NewDecoder(resp.Body).Decode(&res)
		out <- watchAnswer{res: res, err: err}
	}()
	return out
}

func headerIDs(hs []api.Header) []int64 {
	out := make([]int64, len(hs))
	for i, h := range hs {
		out[i] = h.ID
	}
	return out
}

func (e *env) userID(t *testing.T, name string) int64 {
	t.Helper()
	u, err := e.db.UserByToken(t.Context(), e.tokens[name])
	require.NoError(t, err)
	return u.ID
}
