package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/model"
)

// twoThreads is a mailbox whose Feed holds thread 3 (sam asked jack, jack answered, unread) and
// thread 7 (pete wrote to sam, sam answered from another endpoint: the Sent copy).
func twoThreads() *fakeMailbox {
	r3, r7 := int64(3), int64(7)
	thread3 := []api.Header{
		{ID: 3, ThreadID: 3, From: "sam+cli.laptop", To: []string{"jack"}, Subject: "db schema", CreatedAt: testDay.Add(-time.Hour), Read: true, Folder: model.FolderSent, Kind: "request"},
		{ID: 4, ThreadID: 3, InReplyTo: &r3, From: "jack+mcp.box", To: []string{"sam"}, Subject: "Re: db schema", CreatedAt: testDay, Folder: "Inbox"},
	}
	thread7 := []api.Header{
		{ID: 7, ThreadID: 7, From: "pete+cli.x", To: []string{"sam"}, Subject: "lunch", CreatedAt: testDay.Add(-3 * time.Hour), Read: true, Folder: "Inbox"},
		{ID: 8, ThreadID: 7, InReplyTo: &r7, From: "sam+cli.laptop", To: []string{"pete"}, Subject: "Re: lunch", CreatedAt: testDay.Add(-2 * time.Hour), Read: true, Folder: model.FolderSent},
	}
	feed := []api.Header{thread3[1], thread3[0], thread7[1], thread7[0]}
	return &fakeMailbox{
		lists:   map[string]api.MessageList{model.FolderAll: {Messages: feed}, "Inbox": {Messages: []api.Header{thread3[1], thread7[0]}}},
		threads: map[int64][]api.Header{3: thread3, 7: thread7},
		letters: map[int64]api.Message{},
	}
}

// threadsOptions open the Threads view first, as the TUI does outside tests.
func threadsOptions(mail *fakeMailbox) Options {
	o := samOptions(mail)
	o.StartFolder = ""
	return o
}

func TestThreadsIsFirstFolderAndDefault(t *testing.T) {
	m := start(t, New(threadsOptions(twoThreads())))
	a := m.(app)
	require.Equal(t, threadsView, a.folder)
	folders := a.folders()
	require.Equal(t, threadsView, folders[0])
	require.Equal(t, feedView, folders[len(folders)-1])
	require.NotContains(t, countedFolders(folders), threadsView)
	require.Contains(t, m.View().Content, "Threads")
}

func TestThreadsRowsOneEntryPerThread(t *testing.T) {
	m := start(t, New(threadsOptions(twoThreads())))
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 140, Height: 30})
	content := ansi.Strip(m.View().Content)
	require.Equal(t, 1, strings.Count(content, "db schema"), content)
	require.Equal(t, 1, strings.Count(content, "lunch"), content)
	require.Contains(t, lineWith(t, content, "db schema"), "jack/mcp → sam")
	require.Contains(t, lineWith(t, content, "lunch"), "you → pete")
	require.Less(t, strings.Index(content, "db schema"), strings.Index(content, "lunch"), "most recent activity first")
	require.Contains(t, content, "request · open")
	require.Contains(t, lineWith(t, content, "db schema"), "● 3  ", "a thread shows the number of its first letter")
}

func TestThreadsEnterOpensThreadAndEscReturns(t *testing.T) {
	m := start(t, New(threadsOptions(twoThreads())))
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 140, Height: 30})
	m, _ = send(t, m, downKey)

	m, _ = send(t, m, enterKey)

	a := m.(app)
	require.NotNil(t, a.threadView)
	require.Equal(t, int64(7), a.threadView.id)
	require.Equal(t, threadFolder, a.folder)
	require.Equal(t, []int64{7, 8}, ids(a.list))
	require.Contains(t, m.View().Content, "esc back to Threads")

	m, _ = send(t, m, escKey)

	a = m.(app)
	require.Equal(t, threadsView, a.folder)
	require.Nil(t, a.threadView)
	require.Equal(t, 1, a.cursor, "the cursor comes back to the thread it left")
}

func TestThreadsActionKeysDoNothing(t *testing.T) {
	m := start(t, New(threadsOptions(twoThreads())))
	for _, k := range []rune{'d', 'D', 'm', 'M'} {
		m, _ = send(t, m, key(k))
		require.Nil(t, m.(app).prompt, "key %q on a thread row", k)
	}
}

func TestThreadsNarrowTerminal(t *testing.T) {
	m := start(t, New(threadsOptions(twoThreads())))
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 50, Height: 20})
	for _, l := range strings.Split(m.View().Content, "\n") {
		require.LessOrEqual(t, ansi.StringWidth(l), 50, l)
	}
	require.Contains(t, ansi.Strip(m.View().Content), "●", "the unread thread is marked without colour too")
}

// A letter sam's agent sent to a group sam is in comes back as a delivery; once /me names sam,
// it still reads as sam's own.
func TestThreadsGroupLetterOfYourAgentReadsYou(t *testing.T) {
	mail := twoThreads()
	mail.me = api.Me{Name: "sam", Team: "acme"}
	group := api.Header{ID: 9, ThreadID: 9, From: "sam+claude-code.mac", To: []string{"platform"}, Subject: "status",
		CreatedAt: testDay.Add(time.Minute), Read: true, Folder: "Inbox"}
	feed := mail.lists[model.FolderAll]
	feed.Messages = append([]api.Header{group}, feed.Messages...)
	mail.lists[model.FolderAll] = feed
	m := start(t, New(threadsOptions(mail)))
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 140, Height: 30})
	content := ansi.Strip(m.View().Content)
	require.Contains(t, lineWith(t, content, "status"), "you/claude-code → platform")
	require.Contains(t, lineWith(t, content, "db schema"), "jack/mcp → you")
}

// The highlight of the cursor row covers the whole row, not only up to its first coloured part.
func TestThreadsSelectedRowHighlightIsWhole(t *testing.T) {
	m := start(t, New(threadsOptions(twoThreads())))
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 140, Height: 30})
	row := m.(app).threadsPane(10, 100)[0]
	require.True(t, strings.HasPrefix(row, "\x1b[7m"), "%q", row)
	require.Equal(t, 2, strings.Count(row, "\x1b["), "one reverse, one reset: %q", row)
}

// New letters re-sort the Threads view; the cursor stays on the thread it was on.
func TestThreadsCursorFollowsItsThreadAfterReload(t *testing.T) {
	mail := twoThreads()
	m := start(t, New(threadsOptions(mail)))
	m, _ = send(t, m, downKey)
	require.Equal(t, int64(7), m.(app).threads[m.(app).cursor].ID)

	r8 := int64(8)
	newer := api.Header{ID: 10, ThreadID: 7, InReplyTo: &r8, From: "pete+cli.x", To: []string{"sam"}, Subject: "Re: lunch",
		CreatedAt: testDay.Add(time.Hour), Folder: "Inbox"}
	feed := mail.lists[model.FolderAll]
	feed.Messages = append([]api.Header{newer}, feed.Messages...)
	mail.lists[model.FolderAll] = feed
	m, _ = send(t, m, tickMsg{})

	a := m.(app)
	require.Equal(t, int64(7), a.threads[0].ID, "thread 7 is now the most recent")
	require.Equal(t, int64(7), a.threads[a.cursor].ID, "the cursor moved with it")
}
