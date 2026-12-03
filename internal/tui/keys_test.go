package tui

import (
	"net/http"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
)

// A Russian layout sends Cyrillic letters for the same keys: д (d) asks to delete, н (y) agrees.
func TestCommandKeysWorkInRussianLayout(t *testing.T) {
	mail := twoLetters()
	m := start(t, New(samOptions(mail)))

	m, _ = send(t, m, key('в'))
	_, _ = send(t, m, key('н'))

	deletes, _, _ := mail.actionCalls()
	require.Equal(t, []api.DeleteRequest{{IDs: []int64{4}}}, deletes)
}

// A terminal that reports the key's place on a US keyboard (BaseCode) is trusted over the table.
func TestCommandKeysUseBaseCode(t *testing.T) {
	mail := twoLetters()
	m := start(t, New(samOptions(mail)))

	m, _ = send(t, m, tea.KeyPressMsg{Code: 'ß', Text: "ß", BaseCode: 'd'})
	_, _ = send(t, m, tea.KeyPressMsg{Code: 'н', Text: "н", BaseCode: 'y'})

	deletes, _, _ := mail.actionCalls()
	require.Equal(t, []api.DeleteRequest{{IDs: []int64{4}}}, deletes)
}

func TestKeyOf(t *testing.T) {
	for _, c := range []struct {
		msg  tea.KeyPressMsg
		want string
	}{
		{key('е'), "t"},
		{tea.KeyPressMsg{Code: 'Р', Text: "Р", Mod: tea.ModShift}, "H"},
		{key('d'), "d"},
		{tea.KeyPressMsg{Code: tea.KeyEnter}, "enter"},
		{tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}, "ctrl+c"},
		{key('ß'), "ß"},
	} {
		require.Equal(t, c.want, keyOf(c.msg), "%q", c.msg.Text)
	}
}

// Typed text keeps the letters as written: a Russian folder name is not turned into Latin.
func TestTypedTextStaysAsWritten(t *testing.T) {
	mail := twoLetters()
	m := start(t, New(samOptions(mail)))
	m, _ = send(t, m, key('m'))
	m = typeText(t, m, "Архив")
	_, _ = send(t, m, enterKey)
	_, moves, _ := mail.actionCalls()
	require.Equal(t, []movedTo{{ids: []int64{4}, folder: "Архив"}}, moves)
}

// A group letter cannot be deleted by a member: the TUI offers to archive it instead.
func TestGroupLetterDeleteOffersArchive(t *testing.T) {
	mail := twoLetters()
	mail.deleteErr = &client.APIError{Status: http.StatusForbidden, Code: api.CodeGroupLetter, Message: "message 4 came through a group"}
	m := start(t, New(samOptions(mail)))

	m, _ = send(t, m, key('d'))
	m, _ = send(t, m, key('y'))
	require.Contains(t, m.(app).statusLine(), "Group letters can be archived, not deleted")
	m, _ = send(t, m, key('y'))

	_, moves, _ := mail.actionCalls()
	require.Equal(t, []movedTo{{ids: []int64{4}, folder: "Archive"}}, moves)
}

// Opening a letter loads its whole thread from a 0.5.0 server and shows who wrote to whom,
// replies indented under what they answer, without pressing t.
func TestOpenLetterShowsWholeThreadAsTree(t *testing.T) {
	mail := twoLetters()
	r := int64(3)
	r4 := int64(4)
	mail.threads = map[int64][]api.Header{3: {
		{ID: 3, ThreadID: 3, From: "sam", To: []string{"platform"}, Subject: "db schema", CreatedAt: testDay},
		{ID: 4, ThreadID: 3, InReplyTo: &r, From: "jack", To: []string{"sam"}, Subject: "Re: db schema", CreatedAt: testDay},
		{ID: 5, ThreadID: 3, InReplyTo: &r4, From: "sam", To: []string{"jack"}, Subject: "Re: db schema", CreatedAt: testDay},
	}}
	m := start(t, New(samOptions(mail)))
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m, _ = send(t, m, enterKey)

	pane := letterPaneText(t, m)
	require.Contains(t, pane, "Thread: 3 letters")
	lines := strings.Split(pane, "\n")
	find := func(s string) string {
		for _, l := range lines {
			if strings.Contains(l, s) {
				return l
			}
		}
		t.Fatalf("no line with %q in\n%s", s, pane)
		return ""
	}
	root, reply, answer := find("sam → platform"), find("jack → sam"), find("sam → jack")
	col := func(l, s string) int { return ansi.StringWidth(l[:strings.Index(l, s)]) }
	require.Less(t, col(root, "sam → platform"), col(reply, "jack → sam"))
	require.Less(t, col(reply, "jack → sam"), col(answer, "sam → jack"))
	require.Contains(t, reply, currentMark, "the open letter is marked")
	require.NotContains(t, pane, threadNotLoaded)
}

// An old server has no thread listing: the letter opens as before and t pages for the thread.
func TestOpenLetterOnOldServerKeepsPaging(t *testing.T) {
	mail := twoLetters()
	mail.threadErr = &client.OldServerError{Feature: "threads", Since: "0.5.0"}
	m := start(t, New(samOptions(mail)))
	m, _ = send(t, m, enterKey)
	require.Empty(t, m.(app).letterConn, "an old server is not an error to show")
	require.False(t, m.(app).open.started, "t still pages for the thread")
}
