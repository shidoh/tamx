package mcpserver_test

import (
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/config"
	"github.com/shidoh/tamx/internal/fileguard"
	"github.com/shidoh/tamx/internal/mcpserver"
)

// faultyURL is a server in front of target: fault answers a request itself and returns true, or
// returns false to pass it on.
func faultyURL(t *testing.T, target string, fault func(w http.ResponseWriter, r *http.Request) bool) string {
	t.Helper()
	u, err := url.Parse(target)
	require.NoError(t, err)
	proxy := httputil.NewSingleHostReverseProxy(u)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !fault(w, r) {
			proxy.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// sessionVia connects "me" through the server at url, saving letters into inbox.
func (e *env) sessionVia(t *testing.T, url, inbox string) *mcp.ClientSession {
	t.Helper()
	g, err := fileguard.New(e.repo, nil)
	require.NoError(t, err)
	set := newSet(t, config.Account{Name: "default", ServerURL: url, Token: e.tokens["me"], Team: e.team})
	return connect(t, mcpserver.New(set, g, inbox, "mcp"))
}

// sendToMe sends a letter from jack to me and returns its number.
func (e *env) sendToMe(t *testing.T, subject string) string {
	t.Helper()
	text, isErr := call(t, e.session(t, "jack"), "send", map[string]any{"to": []string{"me"}, "subject": subject, "body": "the body"})
	require.False(t, isErr, text)
	return sendID(t, text)
}

func isWatch(r *http.Request) bool { return filepath.Base(r.URL.Path) == "watch" }

// The documented start of work: inbox once, then watch. What comes in between is not lost,
// whatever the two calls filter on.
func TestWatchReportsLettersSinceInbox(t *testing.T) {
	for name, c := range map[string]struct{ inbox, watch map[string]any }{
		"as documented":        {map[string]any{"unread": true}, map[string]any{"timeout_seconds": 0}},
		"every folder":         {nil, map[string]any{"timeout_seconds": 0, "folder": "*"}},
		"from one sender":      {map[string]any{"folder": "Archive"}, map[string]any{"timeout_seconds": 0, "from": "jack", "unread": true}},
		"after listing a view": {map[string]any{"awaiting": true}, map[string]any{"timeout_seconds": 0, "all": true}},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			me := e.session(t, "me")
			e.sendToMe(t, "old")
			text, isErr := call(t, me, "inbox", c.inbox)
			require.False(t, isErr, text)

			e.sendToMe(t, "in between")

			text, isErr = call(t, me, "watch", c.watch)
			require.False(t, isErr, text)
			require.Contains(t, text, "jack: in between")
			require.NotContains(t, text, "jack: old")
			text, _ = call(t, me, "watch", c.watch)
			require.Equal(t, "No new letters in 0 s.", text, "reported once")
		})
	}
}

func TestWatchReportsLettersSinceInboxOfEveryAccount(t *testing.T) {
	ts := newTwoServers(t)
	me := ts.session(t)
	ts.work.sendToMe(t, "old work")
	text, isErr := call(t, me, "inbox", nil)
	require.False(t, isErr, text)

	ts.work.sendToMe(t, "new work")
	ts.home.sendToMe(t, "new home")

	// a watch returns with the first account that answers, so two calls may be needed
	seen := ""
	for range 2 {
		text, isErr = call(t, me, "watch", map[string]any{"timeout_seconds": 0})
		require.False(t, isErr, text)
		seen += text + "\n"
	}
	require.Regexp(t, `acme#2 .*jack: new work`, seen)
	require.Regexp(t, `b#1 .*jack: new home`, seen)
	require.NotContains(t, seen, "old work")
}

// An inbox of one account says nothing of the others: their first watch starts now.
func TestInboxOfOneAccountLeavesTheOthers(t *testing.T) {
	ts := newTwoServers(t)
	me := ts.session(t)
	_, isErr := call(t, me, "inbox", map[string]any{"account": "work"})
	require.False(t, isErr)
	ts.work.sendToMe(t, "new work")
	ts.home.sendToMe(t, "unlisted home")

	text, _ := call(t, me, "watch", map[string]any{"timeout_seconds": 0, "account": "home"})
	require.Equal(t, "No new letters in 0 s.", text)
	text, _ = call(t, me, "watch", map[string]any{"timeout_seconds": 0, "account": "work"})
	require.Contains(t, text, "jack: new work")
}

// A letter that arrives while the listing is on its way is in neither the listing nor later
// than it, so the position has to be taken before the listing.
func TestWatchReportsLetterArrivingDuringInbox(t *testing.T) {
	e := newEnv(t)
	inner, err := url.Parse(e.url)
	require.NoError(t, err)
	proxy := httputil.NewSingleHostReverseProxy(inner)
	me := e.sessionVia(t, faultyURL(t, e.url, func(w http.ResponseWriter, r *http.Request) bool {
		if filepath.Base(r.URL.Path) != "messages" {
			return false
		}
		listed := httptest.NewRecorder()
		proxy.ServeHTTP(listed, r)
		e.sendToMe(t, "during the listing")
		w.WriteHeader(listed.Code)
		_, _ = w.Write(listed.Body.Bytes())
		return true
	}), t.TempDir())

	text, _ := call(t, me, "inbox", nil)
	require.Equal(t, "No messages.", text)
	text, _ = call(t, me, "watch", map[string]any{"timeout_seconds": 0})
	require.Contains(t, text, "jack: during the listing")
}

// The position is an extra: without it inbox lists as ever, and the next inbox asks again.
func TestInboxWorksWhenThePositionFails(t *testing.T) {
	e := newEnv(t)
	var broken atomic.Bool
	broken.Store(true)
	me := e.sessionVia(t, faultyURL(t, e.url, func(w http.ResponseWriter, r *http.Request) bool {
		if !isWatch(r) || !broken.Load() {
			return false
		}
		http.Error(w, "boom", http.StatusBadGateway)
		return true
	}), t.TempDir())
	e.sendToMe(t, "old")

	text, isErr := call(t, me, "inbox", nil)
	require.False(t, isErr, text)
	require.Contains(t, text, "jack: old")
	require.NotContains(t, text, "boom")

	broken.Store(false)
	_, _ = call(t, me, "inbox", nil)
	e.sendToMe(t, "in between")
	text, _ = call(t, me, "watch", map[string]any{"timeout_seconds": 0})
	require.Contains(t, text, "jack: in between")
}

// A server slow to tell its position does not hold the listing up, and its late answer counts.
func TestInboxDoesNotWaitForASlowPosition(t *testing.T) {
	e := newEnv(t)
	release := make(chan struct{})
	var positions atomic.Int32
	me := e.sessionVia(t, faultyURL(t, e.url, func(_ http.ResponseWriter, r *http.Request) bool {
		if !isWatch(r) || positions.Add(1) > 1 {
			return false
		}
		// the answer is made now and arrives late
		<-release
		q := r.URL.Query()
		q.Set("after", "1")
		r.URL.RawQuery = q.Encode()
		return false
	}), t.TempDir())
	e.sendToMe(t, "old")

	start := time.Now()
	text, isErr := call(t, me, "inbox", nil)
	require.False(t, isErr, text)
	require.Contains(t, text, "jack: old")
	require.Less(t, time.Since(start), 4*time.Second)

	e.sendToMe(t, "in between")
	close(release)
	text, _ = call(t, me, "watch", map[string]any{"timeout_seconds": 0})
	require.Contains(t, text, "jack: in between")
	require.NotContains(t, text, "jack: old")
}

func TestUnreachableAccountDoesNotStopInboxOrWatch(t *testing.T) {
	ts := newTwoServers(t)
	dead := httptest.NewServer(http.NotFoundHandler())
	dead.Close()
	me := ts.session(t, config.Account{Name: "dead", ServerURL: dead.URL, Token: "x", Team: "gone"})

	start := time.Now()
	text, isErr := call(t, me, "inbox", nil)
	require.False(t, isErr, text)
	require.Contains(t, text, "account dead unavailable")
	require.Less(t, time.Since(start), 4*time.Second)

	ts.home.sendToMe(t, "in between")
	text, isErr = call(t, me, "watch", map[string]any{"timeout_seconds": 0})
	require.False(t, isErr, text)
	require.Contains(t, text, "jack: in between")
	require.Contains(t, text, "account dead unavailable")
}

// A cursor the watch already has wins over the inbox, and after over both.
func TestInboxLeavesWatchCursorsAlone(t *testing.T) {
	e := newEnv(t)
	me := e.session(t, "me")
	_, _ = call(t, me, "inbox", nil)
	first := e.sendToMe(t, "first")
	text, _ := call(t, me, "watch", map[string]any{"timeout_seconds": 0})
	require.Contains(t, text, "jack: first")

	_, _ = call(t, me, "inbox", nil)
	text, _ = call(t, me, "watch", map[string]any{"timeout_seconds": 0})
	require.Equal(t, "No new letters in 0 s.", text)

	e.sendToMe(t, "second")
	text, _ = call(t, me, "watch", map[string]any{"timeout_seconds": 0, "folder": "*", "after": first})
	require.Contains(t, text, "jack: second")
	require.NotContains(t, text, "jack: first")
}

func TestWatchAfterLateOrFailedInboxPosition(t *testing.T) {
	for _, name := range []string{"late", "failed"} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			release := make(chan struct{})
			var started atomic.Bool
			me := e.sessionVia(t, faultyURL(t, e.url, func(w http.ResponseWriter, r *http.Request) bool {
				if !isWatch(r) || started.Swap(true) {
					return false
				}
				if name == "failed" {
					http.Error(w, "unavailable", http.StatusBadGateway)
					return true
				}
				select {
				case <-release:
				case <-r.Context().Done():
				}
				return false
			}), t.TempDir())
			e.sendToMe(t, "old")
			list, _ := call(t, me, "inbox", map[string]any{"folder": "Archive"})
			between := e.sendToMe(t, "between")
			close(release)
			require.NotContains(t, list, between)
			text, _ := call(t, me, "watch", map[string]any{"timeout_seconds": 0})
			require.Contains(t, text, "jack: between")
			require.NotContains(t, text, "jack: old")
		})
	}
}
