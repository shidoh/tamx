package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Pre-publication review: the list must belong to one config file: a dotfile config must not put it
// in a shared name, and two configs differing in extension must not share it.
func TestListPathIsPerConfigFile(t *testing.T) {
	dir := t.TempDir()
	human := func(cfg string) string {
		p, err := listPath(cfg, noEnv)
		require.NoError(t, err)
		return p
	}
	require.NotEqual(t, filepath.Join(dir, ".last-list.json"), human(filepath.Join(dir, ".tamx")))
	require.NotEqual(t, human(filepath.Join(dir, "a.toml")), human(filepath.Join(dir, "a.json")))
	require.Equal(t, dir, filepath.Dir(human(filepath.Join(dir, "config.toml"))))
}

func noEnv(string) string { return "" }

func envOf(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

// A person keeps config.toml.last-list.json; an agent harness on the same machine keeps its own
// listing, so that its tamx inbox does not renumber the person's letters.
func TestListPathPerHarness(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.toml")
	for _, tc := range []struct {
		env  map[string]string
		want string
	}{
		{nil, cfg + ".last-list.json"},
		{map[string]string{"CLAUDECODE": "1"}, cfg + ".last-list.agent-claude.json"},
		{map[string]string{"CODEX_SANDBOX": "seatbelt"}, cfg + ".last-list.agent-codex.json"},
		{map[string]string{"CODEX_THREAD_ID": "t1"}, cfg + ".last-list.agent-codex.json"},
		{map[string]string{"OPENCODE": "1"}, cfg + ".last-list.agent-opencode.json"},
		{map[string]string{"GEMINI_CLI": "1"}, cfg + ".last-list.agent-gemini.json"},
		{map[string]string{"CURSOR_AGENT": "1"}, cfg + ".last-list.agent-cursor.json"},
		{map[string]string{"HERMES_SESSION_ID": "s1"}, cfg + ".last-list.agent-hermes.json"},
		{map[string]string{"CLAUDECODE": ""}, cfg + ".last-list.json"},
		{map[string]string{"TAMX_LIST_ID": "pete-2", "CLAUDECODE": "1"}, cfg + ".last-list.pete-2.json"},
		{map[string]string{"TAMX_LIST_ID": "Build_1.x"}, cfg + ".last-list.Build_1.x.json"},
	} {
		got, err := listPath(cfg, envOf(tc.env))
		require.NoError(t, err, tc.env)
		require.Equal(t, tc.want, got, tc.env)
	}
}

func TestListPathRejectsBadListID(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.toml")
	for _, id := range []string{"../x", "a/b", `a\b`, "a b", ".hidden", "..", strings.Repeat("a", 65), "é"} {
		_, err := listPath(cfg, envOf(map[string]string{"TAMX_LIST_ID": id}))
		require.ErrorContains(t, err, "TAMX_LIST_ID", id)
	}
}

func TestPlainRemoteServer(t *testing.T) {
	for url, want := range map[string]bool{
		"http://tamx.example.com":    true,
		"http://10.0.0.5:8443":       true,
		"https://tamx.example.com":   false,
		"http://127.0.0.1:8443":      false,
		"http://localhost:8443":      false,
		"http://[::1]:8443":          false,
		"HTTP://Tamx.Example.com/x/": true,
	} {
		require.Equal(t, want, plainRemote(url), url)
	}
}
