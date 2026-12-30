package tui

import (
	"net/http"
	"testing"

	tea "charm.land/bubbletea/v2"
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
		{tea.KeyPressMsg{Code: 'к', Mod: tea.ModCtrl}, "ctrl+r"},
		{tea.KeyPressMsg{Code: 'к', BaseCode: 'r', Mod: tea.ModCtrl}, "ctrl+r"},
		{tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModCtrl}, "ctrl+up"},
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
