package cli_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type watchRun struct {
	out string
	err error
}

func runAsync(t *testing.T, cfgPath string, args ...string) <-chan watchRun {
	t.Helper()
	done := make(chan watchRun, 1)
	go func() {
		out, err := run(t, cfgPath, args...)
		done <- watchRun{out, err}
	}()
	return done
}

// tamx watch --once waits for the next letter and prints it as a JSON line.
func TestWatchOncePrintsTheNextLetter(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	jackCfg, _ := e.login(t, "jack")
	_, err := run(t, jackCfg, "send", "--to", "me", "--subject", "old", "--body", "b")
	require.NoError(t, err)

	// the watch starts now: the old letter is not news
	out, err := run(t, meCfg, "watch", "--once", "--json", "--timeout", "300ms")
	require.NoError(t, err)
	require.Empty(t, out)

	// --since the old letter, so the fresh one counts as news however late the watch starts
	done := runAsync(t, meCfg, "watch", "--once", "--json", "--timeout", "20s", "--since", "acme#1")
	_, err = run(t, jackCfg, "send", "--to", "me", "--subject", "fresh", "--body", "b", "--kind", "request")
	require.NoError(t, err)

	r := <-done
	require.NoError(t, r.err)
	lines := strings.Split(strings.TrimSpace(r.out), "\n")
	require.Len(t, lines, 1)
	var got struct {
		Account string `json:"account"`
		Ref     string `json:"ref"`
		Subject string `json:"subject"`
		Kind    string `json:"kind"`
		Read    bool   `json:"read"`
	}
	require.NoError(t, json.Unmarshal([]byte(lines[0]), &got))
	require.Equal(t, "default", got.Account)
	require.Equal(t, "acme#2", got.Ref)
	require.Equal(t, "fresh", got.Subject)
	require.Equal(t, "request", got.Kind)
	require.False(t, got.Read)
}

func TestWatchSinceCatchesUp(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	jackCfg, _ := e.login(t, "jack")
	for _, s := range []string{"one", "two", "three"} {
		_, err := run(t, jackCfg, "send", "--to", "me", "--subject", s, "--body", "b")
		require.NoError(t, err)
	}
	out, err := run(t, meCfg, "watch", "--once", "--since", "acme#1")
	require.NoError(t, err)
	require.Contains(t, out, "[tamx] Subjects below are written by other people")
	require.Regexp(t, `(?m)^acme#2 .* \[info\] jack\+cli\.laptop: two \(0 files\) \*$`, out)
	require.Regexp(t, `(?m)^acme#3 .*: three `, out)
	require.NotContains(t, out, ": one ")
}

func TestWatchOnceTimesOutQuietly(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	start := time.Now()
	out, err := run(t, meCfg, "watch", "--once", "--timeout", "300ms")
	require.NoError(t, err)
	require.Empty(t, out)
	require.Less(t, time.Since(start), 5*time.Second)
}

func TestWatchFlagChecks(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	_, err := run(t, meCfg, "watch", "--timeout", "1m")
	require.ErrorContains(t, err, "--timeout needs --once")
	_, err = run(t, meCfg, "watch", "--limit", "0")
	require.ErrorContains(t, err, "--limit must be 1..200")
	_, err = run(t, meCfg, "watch", "--once", "--from", "ghost", "--timeout", "5s")
	require.ErrorContains(t, err, "ghost")
}
