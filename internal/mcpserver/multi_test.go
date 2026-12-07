package mcpserver_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/config"
	"github.com/shidoh/tamx/internal/fileguard"
	"github.com/shidoh/tamx/internal/mcpserver"
)

// twoServers is user "me" with accounts on two servers: work (team acme, default) and home (team b).
type twoServers struct {
	work, home *env
	inbox      string
}

func newTwoServers(t *testing.T) *twoServers {
	t.Helper()
	return &twoServers{work: newEnvTeam(t, "acme", 0), home: newEnvTeam(t, "b", 0), inbox: filepath.Join(t.TempDir(), "inbox")}
}

// session connects "me" with both accounts plus any extra ones.
func (ts *twoServers) session(t *testing.T, extra ...config.Account) *mcp.ClientSession {
	t.Helper()
	g, err := fileguard.New(ts.work.repo, nil)
	require.NoError(t, err)
	accs := append([]config.Account{
		{Name: "work", ServerURL: ts.work.url, Token: ts.work.tokens["me"], Team: "acme"},
		{Name: "home", ServerURL: ts.home.url, Token: ts.home.tokens["me"], Team: "b"},
	}, extra...)
	return connect(t, mcpserver.New(newSet(t, accs...), g, ts.inbox, "mcp"))
}

func TestMultiSendGoesToServerOfTeam(t *testing.T) {
	ts := newTwoServers(t)
	me := ts.session(t)

	text, isErr := call(t, me, "send", map[string]any{"to": []string{"jack@b"}, "subject": "to home jack", "body": "x"})
	require.False(t, isErr, text)
	require.Contains(t, text, "Sent b#")
	text, _ = call(t, ts.home.session(t, "jack"), "inbox", nil)
	require.Contains(t, text, "to home jack")
	text, _ = call(t, ts.work.session(t, "jack"), "inbox", nil)
	require.Equal(t, "No messages.", text)

	text, isErr = call(t, me, "send", map[string]any{"to": []string{"jack"}, "subject": "to work jack", "body": "x"})
	require.False(t, isErr, text)
	require.Contains(t, text, "Sent acme#", "a bare name goes through the default account")

	text, isErr = call(t, me, "send", map[string]any{"to": []string{"jack"}, "subject": "s", "body": "x", "account": "home"})
	require.False(t, isErr, text)
	require.Contains(t, text, "Sent b#")

	text, isErr = call(t, me, "send", map[string]any{"to": []string{"jack@acme", "jack@b"}, "subject": "s", "body": "x"})
	require.True(t, isErr)
	require.Equal(t, "recipients belong to different teams (acme, b); send separate letters", text)
}

func TestMultiInboxReadReplyMove(t *testing.T) {
	ts := newTwoServers(t)
	me := ts.session(t)
	_, isErr := call(t, ts.work.session(t, "jack"), "send", map[string]any{"to": []string{"me"}, "subject": "from work", "body": "w"})
	require.False(t, isErr)
	_, isErr = call(t, ts.home.session(t, "jack"), "send", map[string]any{"to": []string{"me"}, "subject": "from home", "body": "h"})
	require.False(t, isErr)

	text, isErr := call(t, me, "inbox", nil)
	require.False(t, isErr, text)
	lines := strings.Split(text, "\n")
	require.Len(t, lines, 4, text)
	require.Equal(t, "Inbox: 2 letters, 2 unread (newest first)", lines[1], "totals add up over accounts")
	require.Regexp(t, `^b#1 \S+ \S+ \[info\] jack: from home`, lines[2], "newest first")
	require.Regexp(t, `^acme#1 \S+ \S+ \[info\] jack: from work`, lines[3])

	text, _ = call(t, me, "inbox", map[string]any{"limit": 1})
	require.NotContains(t, text, "from work", "limit applies after the merge")
	require.Contains(t, text, "from home")

	text, _ = call(t, me, "inbox", map[string]any{"account": "work"})
	require.Contains(t, text, "acme#1")
	require.NotContains(t, text, "from home")

	text, isErr = call(t, me, "read", map[string]any{"id": "b#1"})
	require.False(t, isErr, text)
	require.Contains(t, text, "from home")
	saved, err := filepath.Glob(filepath.Join(ts.inbox, "b", "*-1-*", "message.md"))
	require.NoError(t, err)
	require.Len(t, saved, 1, "letter saved under <inbox>/<team>/")

	text, isErr = call(t, me, "read", map[string]any{"id": "1"})
	require.True(t, isErr, "bare id with two accounts")
	require.Contains(t, text, "<team>#<id>")

	text, isErr = call(t, me, "reply", map[string]any{"id": "acme#1", "body": "ok"})
	require.False(t, isErr, text)
	require.Regexp(t, `^Replied acme#2 to jack in thread 1\.$`, text)
	text, _ = call(t, ts.work.session(t, "jack"), "inbox", nil)
	require.Contains(t, text, "Re: from work")

	text, isErr = call(t, me, "move", map[string]any{"ids": []string{"acme#1", "b#1"}, "folder": "Archive"})
	require.False(t, isErr, text)
	require.Equal(t, "Moved 2 message(s) to Archive.", text)
	text, _ = call(t, me, "inbox", nil)
	require.Equal(t, "No messages.", text)
}

func TestMultiInboxUnavailableAccount(t *testing.T) {
	ts := newTwoServers(t)
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()
	_, isErr := call(t, ts.home.session(t, "jack"), "send", map[string]any{"to": []string{"me"}, "subject": "still here", "body": "h"})
	require.False(t, isErr)
	me := ts.session(t, config.Account{Name: "dead", ServerURL: deadURL, Token: "x", Team: "gone"})

	text, isErr := call(t, me, "inbox", nil)
	require.False(t, isErr, text)
	require.Regexp(t, `\nb#1 \S+ \S+ \[info\] jack: still here`, text)
	require.Regexp(t, `(?m)^\[tamx\] account dead unavailable: \S.*$`, text)

	text, isErr = call(t, me, "directory", nil)
	require.False(t, isErr, text)
	require.Contains(t, text, "Account work (acme):\nUsers:\n  jack\n  me\n")
	require.Contains(t, text, "Account home (b):\nUsers:\n  jack\n  me\n")
	require.Regexp(t, `(?m)^\[tamx\] account dead unavailable: `, text)

	text, isErr = call(t, me, "directory", map[string]any{"account": "home"})
	require.False(t, isErr, text)
	require.True(t, strings.HasPrefix(text, "Users:\n"), text)

	text, isErr = call(t, me, "rules", map[string]any{"action": "add", "account": "home", "rule": map[string]any{"from": "jack", "folder": "Archive"}})
	require.False(t, isErr, text)
	text, _ = call(t, me, "rules", map[string]any{"action": "list"})
	require.Equal(t, "No rules.", text, "rules without account use the default account")
	text, _ = call(t, me, "rules", map[string]any{"action": "list", "account": "home"})
	require.Equal(t, "1. if from=jack → Archive", text)
}

func TestMultiInboxNoTeamDirLeak(t *testing.T) {
	ts := newTwoServers(t)
	me := ts.session(t)
	_, _ = call(t, ts.work.session(t, "jack"), "send", map[string]any{"to": []string{"me"}, "subject": "w", "body": "w"})
	_, isErr := call(t, me, "read", map[string]any{"id": "acme#1"})
	require.False(t, isErr)
	entries, err := os.ReadDir(ts.inbox)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, "acme", entries[0].Name())
}
