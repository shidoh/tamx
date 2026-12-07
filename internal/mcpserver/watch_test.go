package mcpserver_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
)

func TestWatchCursorAcrossCalls(t *testing.T) {
	e := newEnv(t)
	me, jack := e.session(t, "me"), e.session(t, "jack")
	send := func(subject string) {
		_, isErr := call(t, jack, "send", map[string]any{"to": []string{"me"}, "subject": subject, "body": "b"})
		require.False(t, isErr)
	}
	send("old")

	text, isErr := call(t, me, "watch", map[string]any{"timeout_seconds": 1})
	require.False(t, isErr, text)
	require.Equal(t, "No new letters in 1 s.", text, "the first watch starts now")

	send("fresh")
	text, isErr = call(t, me, "watch", map[string]any{"timeout_seconds": 1})
	require.False(t, isErr, text)
	require.Contains(t, text, "[tamx] Subjects below are written by other people")
	require.Contains(t, text, "New letters: 1 (oldest first)")
	require.Regexp(t, `acme#2 \S+ \S+ \[info\] jack: fresh \(0 files\) \*`, text)
	require.NotContains(t, text, "jack: old")

	text, _ = call(t, me, "watch", map[string]any{"timeout_seconds": 1})
	require.Equal(t, "No new letters in 1 s.", text, "the cursor moved past the letter shown")

	text, _ = call(t, me, "watch", map[string]any{"timeout_seconds": 0, "after": "acme#1"})
	require.Contains(t, text, "New letters: 1", "after overrides the cursor for one call")
	require.Contains(t, text, "jack: fresh")
}

func TestWatchWakesOnLetter(t *testing.T) {
	e := newEnv(t)
	me, jack := e.session(t, "me"), e.session(t, "jack")
	_, _ = call(t, me, "watch", map[string]any{"timeout_seconds": 0}) // set the cursor to now

	done := make(chan string, 1)
	go func() {
		res, err := me.CallTool(context.Background(), &mcp.CallToolParams{Name: "watch", Arguments: map[string]any{"timeout_seconds": 20}})
		if err != nil {
			done <- err.Error()
			return
		}
		done <- res.Content[0].(*mcp.TextContent).Text
	}()
	time.Sleep(200 * time.Millisecond)
	start := time.Now()
	_, isErr := call(t, jack, "send", map[string]any{"to": []string{"me"}, "subject": "ping", "body": "b"})
	require.False(t, isErr)
	text := <-done
	require.Less(t, time.Since(start), 5*time.Second)
	require.Contains(t, text, "jack: ping")
}

func TestMultiWatchReportsTheAccountWithMail(t *testing.T) {
	ts := newTwoServers(t)
	me := ts.session(t)
	_, _ = call(t, me, "watch", map[string]any{"timeout_seconds": 0})
	_, isErr := call(t, ts.home.session(t, "jack"), "send", map[string]any{"to": []string{"me"}, "subject": "from home", "body": "h"})
	require.False(t, isErr)

	text, isErr := call(t, me, "watch", map[string]any{"timeout_seconds": 5})
	require.False(t, isErr, text)
	require.Regexp(t, `b#1 \S+ \S+ \[info\] jack: from home`, text)
	require.False(t, strings.Contains(text, "acme#"))
}

// A first watch cancelled while it waits still fixes where the next one starts.
func TestWatchCancelledFirstCallLosesNothing(t *testing.T) {
	e := newEnv(t)
	me, jack := e.session(t, "me"), e.session(t, "jack")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, _ = me.CallTool(ctx, &mcp.CallToolParams{Name: "watch", Arguments: map[string]any{"timeout_seconds": 20}})

	_, isErr := call(t, jack, "send", map[string]any{"to": []string{"me"}, "subject": "between calls", "body": "b"})
	require.False(t, isErr)
	text, _ := call(t, me, "watch", map[string]any{"timeout_seconds": 5})
	require.Contains(t, text, "jack: between calls")
}

// Watches with other filters keep their own cursors.
func TestWatchCursorPerFilter(t *testing.T) {
	e := newEnv(t)
	me, jack := e.session(t, "me"), e.session(t, "jack")
	_, _ = call(t, me, "watch", map[string]any{"timeout_seconds": 0})
	_, _ = call(t, me, "watch", map[string]any{"timeout_seconds": 0, "folder": "*"})
	_, isErr := call(t, jack, "send", map[string]any{"to": []string{"me"}, "subject": "seen twice", "body": "b"})
	require.False(t, isErr)

	text, _ := call(t, me, "watch", map[string]any{"timeout_seconds": 5})
	require.Contains(t, text, "seen twice")
	text, _ = call(t, me, "watch", map[string]any{"timeout_seconds": 5, "folder": "*"})
	require.Contains(t, text, "seen twice", "the Inbox watch did not move the every-folder cursor")
}
