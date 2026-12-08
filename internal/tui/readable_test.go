package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

// openThread7 starts on Threads, 140x30, and opens thread 7 (pete wrote, sam answered).
func openThread7(t *testing.T) tea.Model {
	t.Helper()
	m := start(t, New(threadsOptions(twoThreads())))
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 140, Height: 30})
	m, _ = send(t, m, downKey)
	m, _ = send(t, m, enterKey)
	return m
}

func TestThreadRowShowsPositionsAndDirection(t *testing.T) {
	m := openThread7(t)
	content := ansi.Strip(m.View().Content)
	first := lineWith(t, content, "pete/cli → sam")
	second := lineWith(t, content, "you → pete")
	require.Contains(t, first, " 7  ", "letters show their numbers, as tamx read takes them")
	require.Contains(t, second, " 8  ")
	require.Contains(t, second, "answers 7")
	require.NotContains(t, first, "answers")
}

func TestSelectedRowStaysMarkedWhenLetterFocused(t *testing.T) {
	m := openThread7(t)
	require.Contains(t, screenLine(t, m, "you → pete"), "\x1b[7m", "the cursor row (the newest letter) is highlighted while the list has focus")

	a := m.(app)
	a.focus = focusLetter
	row := lineWith(t, a.View().Content, "you → pete")
	require.Contains(t, ansi.Strip(row), "›", "the cursor row keeps its mark when the letter has focus")
	require.NotContains(t, row, "\x1b[7m")
}

func TestLetterHeaderBlockSeparated(t *testing.T) {
	m := start(t, New(samOptions(twoLetters())))
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	m, _ = send(t, m, enterKey)

	lines := m.(app).letterLines(60)
	rule := -1
	for i, l := range lines {
		if strings.Trim(ansi.Strip(l), "─") == "" && strings.Contains(l, "─") {
			rule = i
			break
		}
	}
	require.Positive(t, rule, "a rule separates the header from the text:\n%s", strings.Join(lines, "\n"))
	require.Contains(t, ansi.Strip(strings.Join(lines[:rule], "\n")), "From: jack")
	require.Contains(t, ansi.Strip(strings.Join(lines[rule:], "\n")), "looks good")
}

func TestHintsFitAndHelpToggles(t *testing.T) {
	m := start(t, New(samOptions(twoLetters())))
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 80, Height: 30})
	require.LessOrEqual(t, ansi.StringWidth(m.(app).hints()), 80)
	require.Contains(t, m.(app).hints(), "? help")

	m, _ = send(t, m, key('?'))

	require.True(t, m.(app).help)
	content := ansi.Strip(m.View().Content)
	require.Contains(t, content, "Delete the letter for everyone")
	require.Contains(t, content, "Mute")

	m, _ = send(t, m, key('?'))
	require.False(t, m.(app).help)
	m, _ = send(t, m, key('?'))
	m, _ = send(t, m, escKey)
	require.False(t, m.(app).help)
}
