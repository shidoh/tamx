package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"
)

var ctrlR = tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl}

// sentKinds are the kinds of the letters sent so far.
func sentKinds(mail *fakeMailbox) []string {
	_, sends, _ := mail.sendCalls()
	var out []string
	for _, s := range sends {
		out = append(out, s.Kind)
	}
	return out
}

func TestComposeSwitchesKind(t *testing.T) {
	const info, request = "Kind: info, no answer needed", "Kind: request, an answer is expected"
	mail := composeMailbox()
	m := start(t, New(samOptions(mail)))
	m = compose(t, m, "jack", "Deploy", "", "done?")
	require.Contains(t, m.View().Content, info)

	m, _ = send(t, m, ctrlR)
	require.Contains(t, m.View().Content, request)
	m, _ = send(t, m, ctrlR)
	require.Contains(t, m.View().Content, info)
	m, _ = send(t, m, tea.KeyPressMsg{Code: 'к', Mod: tea.ModCtrl}) // the same key, Russian layout
	require.Contains(t, m.View().Content, request)
	require.Equal(t, "done?", m.(app).compose.body, "the key types nothing")
	m, _ = send(t, m, ctrlS)
	require.Equal(t, []string{"request"}, sentKinds(mail))

	m, _ = send(t, m, key('c'))
	require.Contains(t, m.View().Content, info, "the next letter is info again")
}

func TestReplySwitchesKind(t *testing.T) {
	mail := composeMailbox()
	m := start(t, New(samOptions(mail)))
	m, _ = send(t, m, enterKey)
	m, _ = send(t, m, key('r'))
	m, _ = send(t, m, ctrlR)
	m = typeText(t, m, "when?")
	_, _ = send(t, m, ctrlS)
	require.Equal(t, []string{"request"}, sentKinds(mail))
}

// On a screen too short for the Kind line the last line still names the kind.
func TestKindIsNamedOnShortTerminals(t *testing.T) {
	m := start(t, New(samOptions(composeMailbox())))
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 60, Height: 9})
	m = compose(t, m, "jack", "Deploy", "", "done?")
	require.Contains(t, m.View().Content, "ctrl+s send info")
	m, _ = send(t, m, ctrlR)
	require.Contains(t, m.View().Content, "ctrl+s send request")
	require.Contains(t, m.View().Content, "Body:")
}
