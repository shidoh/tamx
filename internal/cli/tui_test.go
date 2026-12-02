package cli_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/cli"
)

func TestTUIRejectsShortPoll(t *testing.T) {
	_, stderr, code := runWith(t, cli.Deps{StdinIsTerminal: func() bool { return true }}, "tui", "--poll", "2s")
	require.Equal(t, 1, code)
	require.Contains(t, stderr, "--poll must be at least 5s")
}

func TestTUINeedsTerminal(t *testing.T) {
	_, stderr, code := runWith(t, cli.Deps{StdinIsTerminal: func() bool { return false }}, "tui")
	require.Equal(t, 1, code)
	require.Contains(t, stderr, "tamx tui needs a terminal")
}
