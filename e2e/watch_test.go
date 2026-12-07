//go:build e2e

package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// tamx watch --once --json runs in the background and exits when a letter comes; the MCP watch
// tool continues where its previous call stopped.
func TestWatchWakesOnLetter(t *testing.T) {
	url, adminToken := startServer(t, "a")
	a, b := newUser(t, "a"), newUser(t, "b")
	a.login(t, url, adminToken)
	b.login(t, url, a.tamx(t, "admin", "user", "add", "b"))
	before := firstID(t, b.tamx(t, "send", "--to", "a", "--subject", "before", "--body", "x"))
	// the watch starts now: "before" is old news
	require.Empty(t, a.tamx(t, "watch", "--once", "--json", "--timeout", "500ms"))

	// --since "before", so the next letter counts as news however late the watch starts
	cmd := exec.Command(binPath, "watch", "--once", "--json", "--timeout", "30s", "--since", before)
	cmd.Env = append(os.Environ(), "TAMX_CONFIG="+a.config)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	require.NoError(t, cmd.Start())
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	sent := time.Now()
	b.tamx(t, "send", "--to", "a", "--subject", "wake up", "--body", "x", "--kind", "request")
	select {
	case err := <-done:
		require.NoError(t, err, stderr.String())
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("tamx watch did not exit after the letter: %s", stderr.String())
	}
	require.Less(t, time.Since(sent), 5*time.Second)
	var got struct{ Ref, Subject, Kind string }
	require.NoError(t, json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &got), stdout.String())
	require.Equal(t, "wake up", got.Subject)
	require.Equal(t, "request", got.Kind)

	s := a.mcpSession(t, t.TempDir())
	require.Equal(t, "No new letters in 1 s.", s.call("watch", map[string]any{"timeout_seconds": 1}))
	b.tamx(t, "send", "--to", "a", "--subject", "third", "--body", "x")
	out := s.call("watch", map[string]any{"timeout_seconds": 5})
	require.Contains(t, out, "New letters: 1")
	require.True(t, strings.Contains(out, ": third "), out)
}
