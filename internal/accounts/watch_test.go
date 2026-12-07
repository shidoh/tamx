package accounts_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/accounts"
	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/config"
)

// watchServer answers watches with answer(n, after), n counting the watch requests from 1.
func watchServer(t *testing.T, answer func(n int32, after string, w http.ResponseWriter)) string {
	t.Helper()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/version") {
			_ = json.NewEncoder(w).Encode(api.VersionInfo{API: 1, Server: "0.6.0"})
			return
		}
		answer(n.Add(1), r.URL.Query().Get("after"), w)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func letters(next int64, ids ...int64) api.WatchResult {
	res := api.WatchResult{Messages: []api.Header{}, Next: next, TimedOut: len(ids) == 0}
	for _, id := range ids {
		res.Messages = append(res.Messages, api.Header{ID: id})
	}
	return res
}

func TestFollowRetriesFromTheCursor(t *testing.T) {
	var (
		mu     sync.Mutex
		afters []string
	)
	url := watchServer(t, func(n int32, after string, w http.ResponseWriter) {
		mu.Lock()
		afters = append(afters, after)
		mu.Unlock()
		switch n {
		case 1:
			_ = json.NewEncoder(w).Encode(letters(7, 6, 7))
		case 2:
			http.Error(w, `{"error":{"code":"internal","message":"boom"}}`, http.StatusBadGateway)
		case 3:
			_ = json.NewEncoder(w).Encode(letters(9, 9))
		default:
			time.Sleep(50 * time.Millisecond)
			_ = json.NewEncoder(w).Encode(letters(9))
		}
	})
	s := set(t, config.Account{Name: "work", ServerURL: url, Team: "corp"})
	ctx, cancel := context.WithCancel(context.Background())
	out := make(chan accounts.Batch)
	done := make(chan struct{})
	go func() { accounts.Follow(ctx, s.All()[0], client.WatchOptions{FromNow: true}, out); close(done) }()

	first := <-out
	require.NoError(t, first.Err)
	require.Len(t, first.Headers, 2)
	require.Equal(t, "corp", first.Headers[0].Team)
	second := <-out
	require.Equal(t, int64(9), second.Headers[0].ID, "the failed request is retried")
	cancel()
	<-done
	mu.Lock()
	defer mu.Unlock()
	require.Equal(t, []string{"", "7", "7"}, afters[:3], "starts now, then follows next, also after a failure")
}

func TestPermanentErrors(t *testing.T) {
	for status, want := range map[int]bool{
		http.StatusBadRequest: true, http.StatusUnauthorized: true, http.StatusForbidden: true, http.StatusUnprocessableEntity: true,
		http.StatusNotFound: false, http.StatusRequestTimeout: false, http.StatusTooManyRequests: false,
		http.StatusBadGateway: false,
	} {
		require.Equal(t, want, accounts.Permanent(&client.APIError{Status: status}), "status %d", status)
	}
	require.True(t, accounts.Permanent(&client.OldServerError{}))
}

func TestFollowStopsOnPermanentErrors(t *testing.T) {
	url := watchServer(t, func(_ int32, _ string, w http.ResponseWriter) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"code":"unauthorized","message":"bad token"}}`))
	})
	s := set(t, config.Account{Name: "work", ServerURL: url, Team: "corp"})
	out := make(chan accounts.Batch, 1)
	accounts.Follow(context.Background(), s.All()[0], client.WatchOptions{FromNow: true}, out)
	b := <-out
	require.ErrorContains(t, b.Err, "bad token")
	require.Equal(t, "work", b.Account)
}

func TestWatchFirstReturnsTheFirstAccountWithLetters(t *testing.T) {
	quiet := watchServer(t, func(_ int32, _ string, w http.ResponseWriter) {
		time.Sleep(2 * time.Second) // cancelled long before
		_ = json.NewEncoder(w).Encode(letters(3))
	})
	busy := watchServer(t, func(_ int32, _ string, w http.ResponseWriter) {
		_ = json.NewEncoder(w).Encode(letters(12, 12))
	})
	s := set(t,
		config.Account{Name: "home", ServerURL: quiet, Team: "fam"},
		config.Account{Name: "work", ServerURL: busy, Team: "corp"},
	)
	start := time.Now()
	outs := accounts.WatchFirst(context.Background(), s.All(), func(accounts.Entry) client.WatchOptions {
		return client.WatchOptions{FromNow: true, Timeout: time.Second}
	})
	require.Less(t, time.Since(start), time.Second)
	require.Len(t, outs, 2)
	byAccount := map[string]accounts.Outcome{}
	for _, o := range outs {
		byAccount[o.Account] = o
	}
	require.Equal(t, int64(12), byAccount["work"].Result.Next)
	require.ErrorIs(t, byAccount["home"].Err, context.Canceled, "the waiting watch is cancelled, not waited out")
}
