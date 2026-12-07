package client_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/server"
)

func TestWatchFollowsTheCursor(t *testing.T) {
	e := newEnv(t, server.Config{})
	ctx := context.Background()
	me, jack := e.client("me"), e.client("jack")
	send := func(subject string) int64 {
		ref, err := jack.Send(ctx, api.SendRequest{To: []string{"me"}, Subject: subject, Body: "b", Kind: "info"})
		require.NoError(t, err)
		return ref.ID
	}
	old := send("before the watch")

	start, err := me.Watch(ctx, client.WatchOptions{FromNow: true})
	require.NoError(t, err)
	require.True(t, start.TimedOut)
	require.Equal(t, old, start.Next)

	done := make(chan api.WatchResult, 1)
	go func() {
		res, _ := me.Watch(ctx, client.WatchOptions{After: start.Next, Timeout: 10 * time.Second})
		done <- res
	}()
	time.Sleep(100 * time.Millisecond)
	fresh := send("new")
	res := <-done
	require.Len(t, res.Messages, 1)
	require.Equal(t, fresh, res.Messages[0].ID)
	require.Equal(t, fresh, res.Next)

	backlog, err := me.Watch(ctx, client.WatchOptions{After: 0})
	require.NoError(t, err)
	require.Len(t, backlog.Messages, 2, "after 0 is sent explicitly and returns the backlog")
}

func TestWatchOnOldServerSaysTheServerIsOld(t *testing.T) {
	c := oldServer(t, "0.5.2", &atomic.Int32{})
	_, err := c.Watch(context.Background(), client.WatchOptions{FromNow: true})
	require.ErrorContains(t, err, "(tamx 0.5.2) does not support watch")
	require.ErrorContains(t, err, "needs tamx server 0.6.0 or newer")
}
