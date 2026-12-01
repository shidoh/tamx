package cli_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/blob"
)

func TestAdminBlobsGC(t *testing.T) {
	cfgPath, data := initServer(t)
	store, err := blob.New(filepath.Join(data, "blobs"), 1<<20)
	require.NoError(t, err)
	sha, _, err := store.Put(stringsReader("orphan"))
	require.NoError(t, err)
	p := filepath.Join(data, "blobs", sha[:2], sha)
	past := time.Now().Add(-3 * time.Hour)
	require.NoError(t, os.Chtimes(p, past, past))

	out, _, err := runBoth(t, "", "admin", "blobs", "gc", "--config", cfgPath)
	require.NoError(t, err)
	require.Contains(t, out, "removed 0 of 1")
	require.FileExists(t, p)

	out, _, err = runBoth(t, "", "admin", "blobs", "gc", "--config", cfgPath, "--older-than", "1h")
	require.NoError(t, err)
	require.Contains(t, out, "removed 1 of 1")
	require.NoFileExists(t, p)

	_, _, err = runBoth(t, "", "admin", "blobs", "gc", "--config", cfgPath, "--older-than", "-1h")
	require.ErrorContains(t, err, "older-than")
}
