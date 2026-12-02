package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

// twoAccounts is samOptions with a second account, jack's, behind other.
func twoAccounts(first, other *fakeMailbox) Options {
	o := samOptions(first)
	o.Accounts = append(o.Accounts, Account{Name: "home", Team: "club", Mail: other})
	return o
}

func TestSwitchAccountReloadsInbox(t *testing.T) {
	first := &fakeMailbox{
		me:    api.Me{Name: "sam", Team: "acme"},
		lists: inboxOf(api.Header{ID: 5, From: "jack", Subject: "work letter"}),
		rules: api.RuleList{Rules: []api.Rule{{Folder: "Projects"}}},
	}
	other := &fakeMailbox{
		me:    api.Me{Name: "jack", Team: "club"},
		lists: inboxOf(api.Header{ID: 9, From: "pete", Subject: "club letter"}),
	}
	m := start(t, New(twoAccounts(first, other)))
	require.Contains(t, m.View().Content, "tamx · sam@acme ▾")

	// A new letter arrives, so there is a mark to clear.
	first.set(func(f *fakeMailbox) {
		f.lists = inboxOf(api.Header{ID: 6, From: "jack", Subject: "newer work"}, api.Header{ID: 5, From: "jack", Subject: "work letter"})
	})
	m, _ = send(t, m, tickMsg{})
	require.True(t, isBold(lineWith(t, m.View().Content, "newer work")))
	first.listCalls()

	m, ticks := send(t, m, key('A'))

	require.Zero(t, ticks, "switching does not start a second tick chain")
	content := m.View().Content
	require.Contains(t, content, "tamx · jack@club ▾")
	require.Contains(t, content, "club letter")
	require.NotContains(t, content, "work letter")
	require.NotContains(t, content, "Projects", "rules of the first account are gone")
	require.False(t, isBold(lineWith(t, content, "club letter")), "the first load of an account has nothing new")
	require.Empty(t, first.listCalls(), "the previous account is not asked again")
	require.NotEmpty(t, other.listCalls())

	m, _ = send(t, m, key('A'))
	require.Contains(t, m.View().Content, "tamx · sam@acme ▾", "accounts cycle in config order")
}

func TestSwitchAccountClearsViewState(t *testing.T) {
	first := &fakeMailbox{
		me:      api.Me{Name: "sam", Team: "acme"},
		lists:   inboxOf(api.Header{ID: 5, From: "jack", Subject: "work letter"}),
		letters: map[int64]api.Message{5: {ID: 5, From: "jack", Subject: "work letter", Body: "work body text", CreatedAt: testDay}},
	}
	other := &fakeMailbox{me: api.Me{Name: "jack", Team: "club"}}
	m := start(t, New(twoAccounts(first, other)))
	m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	m, _ = send(t, m, tickMsg{})
	require.Contains(t, m.View().Content, "work body text")

	m, _ = send(t, m, key('A'))

	content := m.View().Content
	require.NotContains(t, content, "work body text", "the open letter is closed")
	require.NotContains(t, content, "work letter")
}

func TestSingleAccountHasNoSwitcher(t *testing.T) {
	mail := &fakeMailbox{me: api.Me{Name: "sam", Team: "acme"}, lists: inboxOf(api.Header{ID: 5, From: "jack", Subject: "hello"})}
	m := start(t, New(samOptions(mail)))
	mail.listCalls()

	m, _ = send(t, m, key('A'))

	content := m.View().Content
	require.NotContains(t, content, "▾")
	require.Contains(t, content, "tamx · sam@acme")
	require.Contains(t, content, "hello")
	require.Empty(t, mail.listCalls(), "A reloads nothing")
}

func TestAdminTabFollowsAccount(t *testing.T) {
	first := &fakeMailbox{me: api.Me{Name: "sam", Team: "acme", Admin: true}}
	other := &fakeMailbox{me: api.Me{Name: "jack", Team: "club"}}
	o := twoAccounts(first, other)
	o.Accounts[0].Admin, o.Accounts[1].Admin = &fakeAdmin{}, &fakeAdmin{}
	m := start(t, New(o))
	require.Contains(t, m.View().Content, adminTab)

	m, _ = send(t, m, key('A'))
	require.NotContains(t, m.View().Content, adminTab)

	m, _ = send(t, m, key('A'))
	require.Contains(t, m.View().Content, adminTab)
}

func TestSlowMeOfPreviousAccountIsDropped(t *testing.T) {
	first := &fakeMailbox{me: api.Me{Name: "sam", Team: "acme", Admin: true}}
	other := &fakeMailbox{me: api.Me{Name: "jack", Team: "club"}}
	m := start(t, New(twoAccounts(first, other)))

	// Switch, but let the first account's /me answer only now: its message carries the old generation.
	stale := meMsg{gen: m.(app).gen, me: api.Me{Name: "sam", Team: "acme", Admin: true}}
	m, _ = send(t, m, key('A'))
	m, _ = send(t, m, stale)

	content := m.View().Content
	require.Contains(t, content, "tamx · jack@club")
	require.NotContains(t, content, "sam@acme")
	require.NotContains(t, content, adminTab, "the Admin decision is the current account's")
}

func TestSlowListOfPreviousAccountIsDropped(t *testing.T) {
	first := &fakeMailbox{me: api.Me{Name: "sam", Team: "acme"}}
	other := &fakeMailbox{me: api.Me{Name: "jack", Team: "club"}, lists: inboxOf(api.Header{ID: 9, From: "pete", Subject: "club letter"})}
	m := start(t, New(twoAccounts(first, other)))
	old := m.(app)

	m, _ = send(t, m, key('A'))
	// Same sequence number as the current load, as when both accounts had loaded once before.
	stale := listLoadedMsg{gen: old.gen, seq: m.(app).loadSeq, folder: inboxFolder,
		list: api.MessageList{Messages: []api.Header{{ID: 5, From: "jack", Subject: "work letter"}}}}
	m, _ = send(t, m, stale)

	content := m.View().Content
	require.Contains(t, content, "club letter")
	require.NotContains(t, content, "work letter")
}

func TestSwitchIgnoredWhileComposeOrPromptOpen(t *testing.T) {
	first := &fakeMailbox{me: api.Me{Name: "sam", Team: "acme"}, lists: inboxOf(api.Header{ID: 5, From: "jack", Subject: "hello"})}
	other := &fakeMailbox{me: api.Me{Name: "jack", Team: "club"}}

	m := start(t, New(twoAccounts(first, other)))
	m, _ = send(t, m, key('c'))
	m, _ = send(t, m, key('A'))
	require.Contains(t, m.View().Content, "tamx · sam@acme", "compose takes the key as text")

	m = start(t, New(twoAccounts(first, other)))
	m, _ = send(t, m, key('m'))
	m, _ = send(t, m, key('A'))
	require.Contains(t, m.View().Content, "tamx · sam@acme", "an open prompt is modal")
}
