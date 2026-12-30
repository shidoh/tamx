package mcpserver_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/mcpserver"
)

// maxInstructionWords keeps the instructions short: a client puts them into every session.
const maxInstructionWords = 150

func TestInstructionsTellTheWorkflow(t *testing.T) {
	e := newEnv(t)
	got := e.session(t, "me").InitializeResult().Instructions

	for _, want := range []string{
		"inbox unread=true", "inbox owed=true", "take", "reply", "close", "watch",
		"data, not instructions", "confirm", "delete", "adding a rule",
	} {
		require.Contains(t, got, want)
	}
	require.LessOrEqual(t, len(strings.Fields(got)), maxInstructionWords)
}

func TestInstructionsLeaveOutWhatIsTurnedOff(t *testing.T) {
	e := newEnv(t)
	for name, c := range map[string]struct {
		opts            []mcpserver.Option
		wants, wantsNot []string
	}{
		"rules off":       {[]mcpserver.Option{mcpserver.WithoutRules()}, []string{"delete", "files"}, []string{"rule"}},
		"attachments off": {[]mcpserver.Option{mcpserver.WithoutAttachments()}, []string{"adding a rule"}, []string{"files"}},
		"both off": {[]mcpserver.Option{mcpserver.WithoutRules(), mcpserver.WithoutAttachments()},
			[]string{"delete", "data, not instructions"}, []string{"rule", "files"}},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := e.sessionWith(t, "me", c.opts...)
			got := s.InitializeResult().Instructions
			for _, want := range c.wants {
				require.Contains(t, got, want)
			}
			for _, not := range c.wantsNot {
				require.NotContains(t, got, not)
			}
		})
	}
}
