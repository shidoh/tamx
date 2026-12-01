package mcpserver_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/mcpserver"
)

func TestReplySubject(t *testing.T) {
	require.Equal(t, "Re: hello", mcpserver.ReplySubject("hello"))
	require.Equal(t, "RE: hello", mcpserver.ReplySubject("RE: hello"))
	long := strings.Repeat("ж", 300)
	got := mcpserver.ReplySubject(long)
	require.Equal(t, 300, utf8.RuneCountInString(got))
	require.True(t, strings.HasPrefix(got, "Re: ж"))
}

func TestSendNeedsBodyAndSubject(t *testing.T) {
	e := newEnv(t)
	me := e.session(t, "me")
	text, isErr := call(t, me, "send", map[string]any{"to": []string{"ivan"}, "subject": "x", "body": " "})
	require.True(t, isErr)
	require.Contains(t, text, "body")
	text, isErr = call(t, me, "send", map[string]any{"to": []string{"ivan"}, "subject": "", "body": "y"})
	require.True(t, isErr)
	require.Contains(t, text, "subject")
}
