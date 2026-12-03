package cli_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// tamx thread prints the conversation oldest first, sent letters included; tamx reply names who
// the reply went to.
func TestThreadAndReplyRecipients(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	jackCfg, _ := e.login(t, "jack")
	_, err := run(t, meCfg, "send", "--to", "jack", "--subject", "q", "--body", "b")
	require.NoError(t, err)

	out, err := run(t, jackCfg, "reply", "acme#1", "--body", "answer")
	require.NoError(t, err)
	require.Contains(t, out, "Replied acme#2 to me+cli.laptop in thread 1.")

	out, err = run(t, jackCfg, "thread", "acme#2")
	require.NoError(t, err)
	require.Contains(t, out, "Thread acme#1: q\n2 letters, 1 unread (oldest first)\n")
	require.Regexp(t, `acme#1 [^\n]* \[info\] me\+cli\.laptop → jack \(0 files\) \*\n`, out)
	require.Regexp(t, `acme#2 [^\n]* \[info\] jack\+cli\.laptop → me\+cli\.laptop, re acme#1 \(0 files\)\n$`, out)
}
