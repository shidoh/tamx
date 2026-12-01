package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBackupKeepNeverRemovesNewSnapshot(t *testing.T) {
	cfgPath, _ := initServer(t)
	out := filepath.Join(t.TempDir(), "backup")
	require.NoError(t, os.MkdirAll(out, 0o750))
	future := "tamx-20991231T235959Z.db"
	require.NoError(t, os.WriteFile(filepath.Join(out, future), []byte("x"), 0o600))

	stdout, stderr, err := runBoth(t, "", "backup", "--config", cfgPath, "--out", out, "--keep", "1")
	require.NoError(t, err)
	i := strings.Index(stdout, "snapshot ")
	require.GreaterOrEqual(t, i, 0, stdout)
	created := strings.TrimSuffix(strings.Fields(stdout[i+len("snapshot "):])[0], ";")
	_, statErr := os.Stat(created)
	require.NoError(t, statErr, "the snapshot just created must survive --keep 1")
	require.Contains(t, stderr, future, "a snapshot dated in the future must be reported")
	require.Contains(t, stderr, "future")
}
