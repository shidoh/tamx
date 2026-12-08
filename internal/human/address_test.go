package human_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/human"
)

func TestShortDropsMachine(t *testing.T) {
	sh := human.NewShortener([]string{"jack+claude-code.mbp-m5", "sam", "pete+cli.agents@acme"})
	require.Equal(t, "jack/claude-code", sh.Short("jack+claude-code.mbp-m5"))
	require.Equal(t, "sam", sh.Short("sam"))
	require.Equal(t, "pete/cli@acme", sh.Short("pete+cli.agents@acme"))
}

func TestShortKeepsCollidingAddressesFull(t *testing.T) {
	sh := human.NewShortener([]string{"jack+claude-code.mbp", "jack+claude-code.arm", "sam+cli.laptop"})
	require.Equal(t, "jack+claude-code.mbp", sh.Short("jack+claude-code.mbp"))
	require.Equal(t, "jack+claude-code.arm", sh.Short("jack+claude-code.arm"))
	require.Equal(t, "sam/cli", sh.Short("sam+cli.laptop"))
}

func TestShortOfAnAddressNotListedStillShortens(t *testing.T) {
	sh := human.NewShortener(nil)
	require.Equal(t, "alex/mcp", sh.Short("alex+mcp.box"))
}

func TestShortSelfReadsYou(t *testing.T) {
	sh := human.NewShortener([]string{"sam+claude-code.mac", "jack+mcp.box"}).WithSelf("sam")
	require.Equal(t, "you/claude-code", sh.Short("sam+claude-code.mac"))
	require.Equal(t, "you", sh.Short("sam"))
	require.Equal(t, "jack/mcp", sh.Short("jack+mcp.box"))
	require.True(t, sh.IsSelf("sam+claude-code.mac"))
	require.False(t, sh.IsSelf("samuel+cli.x"))
}
