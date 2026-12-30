package client_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
)

// oldServer imitates a tamx server of version srv (empty: it names none) from before delete
// and ranges: POST /messages/delete is answered like Go's mux answers an unknown method,
// a move is accepted without a body. moves counts the move requests that reached it.
func oldServer(t *testing.T, srv string, moves *atomic.Int32) *client.Client {
	t.Helper()
	return serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/version"):
			_ = json.NewEncoder(w).Encode(api.VersionInfo{API: 1, Server: srv, MaxAttachment: 1 << 20})
		case strings.HasSuffix(r.URL.Path, "/messages/delete"):
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		case strings.HasSuffix(r.URL.Path, "/messages/move"):
			moves.Add(1)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	})
}

func TestDeleteOnOldServerSaysTheServerIsOld(t *testing.T) {
	for _, tc := range []struct{ srv, want string }{
		{"0.1.1", "(tamx 0.1.1)"},
		{"", "(tamx version unknown)"},
	} {
		c := oldServer(t, tc.srv, &atomic.Int32{})
		_, err := c.Delete(context.Background(), api.DeleteRequest{IDs: []int64{1}})
		require.ErrorContains(t, err, tc.want)
		require.ErrorContains(t, err, "does not support delete")
		require.ErrorContains(t, err, "needs tamx server 0.2.0 or newer")
		require.ErrorContains(t, err, "ask the administrator to upgrade")
		var old *client.OldServerError
		require.ErrorAs(t, err, &old)
	}
}

func TestDeleteNotFoundOnNewServerKeepsTheServerError(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/version") {
			_ = json.NewEncoder(w).Encode(api.VersionInfo{API: 1, Server: "0.3.0"})
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"code":"not_found","message":"no such letter"}}`))
	})
	_, err := c.Delete(context.Background(), api.DeleteRequest{IDs: []int64{9}})
	require.ErrorContains(t, err, "not_found: no such letter")
	require.NotContains(t, err.Error(), "administrator")
}

func TestMoveRangesRefusedBeforeSendingToOldServer(t *testing.T) {
	var moves atomic.Int32
	c := oldServer(t, "0.1.1", &moves)
	_, err := c.Move(context.Background(), []int64{1}, []api.IDRange{{From: 4, To: 8}}, "Archive")
	require.ErrorContains(t, err, "(tamx 0.1.1) does not support letter ranges")
	require.ErrorContains(t, err, "needs tamx server 0.2.0 or newer")
	require.Zero(t, moves.Load(), "the move must not reach a server that would ignore the ranges")

	_, err = c.Move(context.Background(), []int64{1, 2}, nil, "Archive")
	require.NoError(t, err, "single letters work on an old server")
	require.Equal(t, int32(1), moves.Load())
}

func TestMoveRangesSentToServerOfUnknownVersion(t *testing.T) {
	var moves atomic.Int32
	c := oldServer(t, "dev", &moves)
	_, err := c.Move(context.Background(), nil, []api.IDRange{{From: 4, To: 8}}, "Archive")
	require.NoError(t, err, "a development build is not refused")
	require.Equal(t, int32(1), moves.Load())
}

func TestSupportsFeedNewServer(t *testing.T) {
	var moves atomic.Int32
	c := oldServer(t, "0.4.0", &moves)
	require.True(t, c.SupportsFeed(context.Background()))
}

func TestSupportsFeedDevServer(t *testing.T) {
	var moves atomic.Int32
	c := oldServer(t, "", &moves)
	require.True(t, c.SupportsFeed(context.Background()), "a server naming no release is trusted")
}

func TestSupportsFeedOldServer(t *testing.T) {
	var moves atomic.Int32
	c := oldServer(t, "0.3.0", &moves)
	require.False(t, c.SupportsFeed(context.Background()))
}

func TestSupportsFeedUnreachable(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	c := client.New(url, "t", nil)
	require.False(t, c.SupportsFeed(context.Background()))
}

// threadServer answers version srv and a listing of letters of two threads, as a server that
// ignores the thread parameter would; query records the last listing query.
func threadServer(t *testing.T, srv string, query *atomic.Value) *client.Client {
	t.Helper()
	return serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/version"):
			_ = json.NewEncoder(w).Encode(api.VersionInfo{API: 1, Server: srv, MaxAttachment: 1 << 20})
		case strings.HasSuffix(r.URL.Path, "/messages"):
			query.Store(r.URL.RawQuery)
			_ = json.NewEncoder(w).Encode(api.MessageList{Total: 3, Messages: []api.Header{
				{ID: 9, ThreadID: 5}, {ID: 7, ThreadID: 2}, {ID: 5, ThreadID: 5},
			}})
		default:
			http.NotFound(w, r)
		}
	})
}

func TestThreadListsOldestFirstAcrossFolders(t *testing.T) {
	var query atomic.Value
	c := threadServer(t, "0.5.0", &query)
	hs, err := c.Thread(context.Background(), 5)
	require.NoError(t, err)
	require.Equal(t, []int64{5, 9}, []int64{hs[0].ID, hs[1].ID}, "oldest first, other threads dropped")
	require.Len(t, hs, 2)
	q := query.Load().(string)
	for _, want := range []string{"thread=5", "folder=%2A", "all=true"} {
		require.Contains(t, q, want)
	}
}

func TestThreadOnOldServerSaysTheServerIsOld(t *testing.T) {
	c := threadServer(t, "0.4.0", &atomic.Value{})
	_, err := c.Thread(context.Background(), 5)
	require.ErrorContains(t, err, "does not support threads")
	require.ErrorContains(t, err, "needs tamx server 0.5.0 or newer")
}

func TestSearchRefusedBeforeSendingToOldServer(t *testing.T) {
	var lists atomic.Int32
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/version") {
			_ = json.NewEncoder(w).Encode(api.VersionInfo{API: 1, Server: "0.6.0"})
			return
		}
		lists.Add(1)
		_ = json.NewEncoder(w).Encode(api.MessageList{})
	})
	_, err := c.List(context.Background(), client.ListOptions{Folder: "*", Search: "rollout"})
	require.ErrorContains(t, err, "(tamx 0.6.0) does not support search")
	require.ErrorContains(t, err, "needs tamx server 0.7.0 or newer")
	require.Zero(t, lists.Load(), "an old server ignores q= and would list every letter")

	_, err = c.List(context.Background(), client.ListOptions{Folder: "*"})
	require.NoError(t, err)
}

func TestOwedRefusedBeforeSendingToOldServer(t *testing.T) {
	var query atomic.Value
	old := threadServer(t, "0.8.1", &query)
	_, err := old.List(context.Background(), client.ListOptions{Owed: true})
	var ose *client.OldServerError
	require.ErrorAs(t, err, &ose)
	require.ErrorContains(t, err, "(tamx 0.8.1) does not support requests waiting for your answer")
	require.ErrorContains(t, err, "needs tamx server 0.9.0 or newer")
	require.Nil(t, query.Load(), "the listing must not reach a server without the view")

	_, err = threadServer(t, "0.9.0", &query).List(context.Background(), client.ListOptions{Owed: true})
	require.NoError(t, err)
	require.Equal(t, "view=owed", query.Load())
}
