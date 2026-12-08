package tui

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/blob"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/server"
	"github.com/shidoh/tamx/internal/store/sqlite"
)

// realServer starts a tamx server of team acme with users sam and jack and returns a client
// for each, speaking as endpoint cli.test.
func realServer(t *testing.T) (sam, jack *client.Client) {
	t.Helper()
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	dir := t.TempDir()
	db, err := sqlite.Open(filepath.Join(dir, "tamx.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	blobs, err := blob.New(filepath.Join(dir, "blobs"), 1<<20)
	require.NoError(t, err)
	srv := httptest.NewServer(server.New(server.Config{Team: "acme", DataDir: dir, MaxAttachment: 1 << 20}, db, blobs))
	t.Cleanup(srv.Close)
	clientFor := func(name string) *client.Client {
		tok, err := db.CreateUser(context.Background(), 0, name, false)
		require.NoError(t, err)
		return client.New(srv.URL, tok, nil).WithEndpoint("cli.test")
	}
	return clientFor("sam"), clientFor("jack")
}

// inboxHeader is letter id as sam's Inbox lists it on the server.
func inboxHeader(t *testing.T, c *client.Client, id int64) api.Header {
	t.Helper()
	list, err := c.List(context.Background(), client.ListOptions{Folder: inboxFolder})
	require.NoError(t, err)
	for _, h := range list.Messages {
		if h.ID == id {
			return h
		}
	}
	t.Fatalf("letter %d is not in the Inbox", id)
	return api.Header{}
}

func TestTUIAgainstRealServer(t *testing.T) {
	ctx := context.Background()
	sam, jack := realServer(t)
	_, err := sam.Send(ctx, api.SendRequest{To: []string{"jack"}, Subject: "status report", Body: "all green", Kind: "info"})
	require.NoError(t, err)

	m := start(t, New(Options{Accounts: []Account{{Name: "work", Team: "acme", Mail: sam, Admin: sam}},
		Poll: time.Millisecond, StartFolder: inboxFolder}))
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	content := m.View().Content
	require.Contains(t, content, "tamx · sam@acme")
	require.Contains(t, content, "(no letters)")

	ref, err := jack.Send(ctx, api.SendRequest{To: []string{"sam"}, Subject: "deploy is done", Body: "see the log", Kind: "info"})
	require.NoError(t, err)
	require.False(t, inboxHeader(t, sam, ref.ID).Read)

	m, _ = send(t, m, tickMsg{})
	content = m.View().Content
	require.Contains(t, content, "deploy is done", "the poll shows the new letter")
	require.Contains(t, ansi.Strip(content), "jack/cli → you", "the row names the recipients the server lists")

	m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	content = m.View().Content
	require.Contains(t, content, "see the log")
	require.True(t, inboxHeader(t, sam, ref.ID).Read, "opening the letter marks it read on the server")

	m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})
	m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	for range folderNames(api.RuleList{}, nil) {
		m, _ = send(t, m, key('j'))
	}
	m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	content = m.View().Content
	require.Contains(t, content, "deploy is done", "the Feed lists the Inbox")
	require.Contains(t, content, "status report", "the Feed lists the sent letters")
}

// The Threads view groups a real server's Feed: the letter sam sent reads "you → jack", and
// jack's answer joins the same thread instead of a row of its own.
func TestThreadsAgainstRealServer(t *testing.T) {
	ctx := context.Background()
	sam, jack := realServer(t)
	ref, err := sam.Send(ctx, api.SendRequest{To: []string{"jack"}, Subject: "status report", Body: "all green", Kind: "request"})
	require.NoError(t, err)
	_, err = jack.Send(ctx, api.SendRequest{InReplyTo: &ref.ID, Body: "seen", Kind: "info"})
	require.NoError(t, err)
	_, err = sam.Send(ctx, api.SendRequest{To: []string{"jack"}, Subject: "other", Body: "x", Kind: "info"})
	require.NoError(t, err)

	m := start(t, New(Options{Accounts: []Account{{Name: "work", Team: "acme", Mail: sam}}, Poll: time.Millisecond}))
	m, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 30})

	a := m.(app)
	require.Len(t, a.threads, 2)
	content := ansi.Strip(m.View().Content)
	require.Regexp(t, `you(/\S+)? → jack`, lineWith(t, content, "other"))
	require.Contains(t, lineWith(t, content, "status report"), "2 (1)", "two letters, jack's answer unread")
}
