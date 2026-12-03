package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

// threeInThread is twoLetters with the server's answer for thread 3: sam asks the group
// platform, jack answers sam, sam answers jack.
func threeInThread() *fakeMailbox {
	mail := twoLetters()
	r3, r4 := int64(3), int64(4)
	mail.threads = map[int64][]api.Header{3: {
		{ID: 3, ThreadID: 3, From: "sam", To: []string{"platform"}, Subject: "db schema", CreatedAt: testDay, Read: true},
		{ID: 4, ThreadID: 3, InReplyTo: &r3, From: "jack", To: []string{"sam"}, Subject: "Re: db schema", CreatedAt: testDay},
		{ID: 5, ThreadID: 3, InReplyTo: &r4, From: "sam", To: []string{"jack"}, Subject: "Re: db schema", CreatedAt: testDay, Read: true},
	}}
	mail.letters[5] = api.Message{ID: 5, ThreadID: 3, InReplyTo: &r4, From: "sam", To: []string{"jack"}, Subject: "Re: db schema", Body: "answers", CreatedAt: testDay}
	return mail
}

// screenLine is the one line of the screen holding s.
func screenLine(t *testing.T, m tea.Model, s string) string {
	t.Helper()
	return lineWith(t, m.View().Content, s)
}

// t shows the thread of the letter under the cursor in place of the list, as a tree, with the
// cursor on that letter; esc goes back to the folder and to where the cursor was.
func TestThreadViewReplacesListAndEscReturns(t *testing.T) {
	mail := threeInThread()
	m := start(t, New(samOptions(mail)))
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})

	m, _ = send(t, m, key('t'))

	a := m.(app)
	require.Equal(t, []int64{3, 4, 5}, ids(a.list), "tree order")
	require.Equal(t, 1, a.cursor, "the cursor stays on the letter t was pressed on")
	require.Contains(t, m.View().Content, "Thread: db schema · 3 letters · esc back to Inbox")
	// col is the screen column of sender in the row of the letter to to.
	col := func(to, sender string) int {
		l := screenLine(t, m, "→ "+to)
		return ansi.StringWidth(l[:strings.Index(l, sender)])
	}
	require.Less(t, col("platform", "sam"), col("sam", "jack"))
	require.Less(t, col("sam", "jack"), col("jack", "sam"))
	require.Contains(t, a.hints(), "esc back")

	m, _ = send(t, m, escKey)

	a = m.(app)
	require.Equal(t, inboxFolder, a.folder)
	require.Nil(t, a.threadView)
	require.Equal(t, []int64{4, 3}, ids(a.list))
	require.Equal(t, 0, a.cursor)
}

// In the thread, the arrows move and enter opens the letter below the thread.
func TestThreadViewOpensLetters(t *testing.T) {
	mail := threeInThread()
	m := start(t, New(samOptions(mail)))
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
	m, _ = send(t, m, key('t'))

	m, _ = send(t, m, downKey)
	m, _ = send(t, m, enterKey)

	gets, _ := mail.readCalls()
	require.Equal(t, []int64{5}, gets)
	require.Contains(t, letterPaneText(t, m), "answers")
	require.NotNil(t, m.(app).threadView, "the thread stays above the open letter")

	m, _ = send(t, m, escKey) // letter → list
	m, _ = send(t, m, escKey) // thread → Inbox
	require.Nil(t, m.(app).threadView)
}

// t works from an open letter too, and the open letter says how big its thread is.
func TestOpenLetterOffersItsThread(t *testing.T) {
	mail := threeInThread()
	m := start(t, New(samOptions(mail)))
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
	m, _ = send(t, m, enterKey)

	require.Contains(t, letterPaneText(t, m), "Thread: 3 letters (t shows them)")

	m, _ = send(t, m, key('t'))
	require.Equal(t, []int64{3, 4, 5}, ids(m.(app).list))
}

// A server before 0.5.0 cannot list a thread: t says so and the folder stays.
func TestThreadViewOnOldServer(t *testing.T) {
	mail := twoLetters()
	m := start(t, New(samOptions(mail)))

	m, _ = send(t, m, key('t'))

	a := m.(app)
	require.Nil(t, a.threadView)
	require.Equal(t, inboxFolder, a.folder)
	require.Contains(t, a.statusLine(), "0.5.0")
}
