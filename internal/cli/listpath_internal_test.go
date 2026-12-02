package cli

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// Pre-publication review: the list must belong to one config file: a dotfile config must not put it
// in a shared name, and two configs differing in extension must not share it.
func TestListPathIsPerConfigFile(t *testing.T) {
	dir := t.TempDir()
	require.NotEqual(t, filepath.Join(dir, ".last-list.json"), listPath(filepath.Join(dir, ".tamx")))
	require.NotEqual(t, listPath(filepath.Join(dir, "a.toml")), listPath(filepath.Join(dir, "a.json")))
	require.Equal(t, dir, filepath.Dir(listPath(filepath.Join(dir, "config.toml"))))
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
