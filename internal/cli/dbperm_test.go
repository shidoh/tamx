//go:build unix

package cli_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestInitDatabaseIsPrivate(t *testing.T) {
	dir := t.TempDir()
	data := filepath.Join(dir, "data")
	cfgPath := filepath.Join(dir, "server.toml")
	content := fmt.Sprintf("listen = \":0\"\ndata_dir = %q\nteam = \"acme\"\n", data)
	require.NoError(t, os.WriteFile(cfgPath, []byte(content), 0o600))

	_, _, err := runBoth(t, "", "init", "--config", cfgPath, "--admin", "root")
	require.NoError(t, err)
	for _, name := range []string{"tamx.db", "tamx.db-wal", "tamx.db-shm"} {
		info, err := os.Stat(filepath.Join(data, name))
		if os.IsNotExist(err) && name != "tamx.db" {
			continue
		}
		require.NoError(t, err)
		require.Equal(t, os.FileMode(0o600), info.Mode().Perm(), name)
	}
}
