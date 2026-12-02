package tui

import (
	"context"
	"errors"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

func samOptions(mail *fakeMailbox) Options {
	return Options{Accounts: []Account{{Name: "work", Team: "acme", Mail: mail}}}
}

// start runs Init and feeds its message back into the model, as the program loop would.
func start(t *testing.T, m tea.Model) tea.Model {
	t.Helper()
	cmd := m.Init()
	require.NotNil(t, cmd)
	m, _ = m.Update(cmd())
	return m
}

func key(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Text: string(r)} }

func TestAppQuitsOnQ(t *testing.T) {
	m := start(t, New(samOptions(&fakeMailbox{me: api.Me{Name: "sam", Team: "acme"}})))
	_, cmd := m.Update(key('q'))
	require.NotNil(t, cmd)
	require.IsType(t, tea.QuitMsg{}, cmd())
}

func TestAppShowsAccountHeader(t *testing.T) {
	m := New(samOptions(&fakeMailbox{me: api.Me{Name: "sam", Team: "acme"}}))
	require.Contains(t, m.View().Content, "tamx · work", "the account name stands in until /me answers")

	v := start(t, m).View()
	require.Contains(t, v.Content, "tamx · sam@acme")
	require.True(t, v.AltScreen)
}

func TestAppHeaderSanitizesServerName(t *testing.T) {
	m := start(t, New(samOptions(&fakeMailbox{me: api.Me{Name: "sam\x1b[2J", Team: "acme\r"}})))
	content := m.View().Content
	require.NotContains(t, content, "\x1b[2J")
	require.NotContains(t, content, "\r")
}

func TestAppShowsMeError(t *testing.T) {
	m := start(t, New(samOptions(&fakeMailbox{meErr: errors.New("connection refused")})))
	content := m.View().Content
	require.Contains(t, content, "tamx · work")
	require.Contains(t, content, "connection refused")
}

func TestAppCallsEndWithOptionsContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	o := samOptions(&fakeMailbox{hang: true})
	o.Context = ctx

	done := make(chan tea.Model, 1)
	go func() { done <- start(t, New(o)) }()
	select {
	case m := <-done:
		require.Contains(t, m.View().Content, "context canceled")
	case <-time.After(5 * time.Second):
		t.Fatal("the /me call did not end with the cancelled Options.Context")
	}
}
