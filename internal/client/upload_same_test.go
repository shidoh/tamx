package client_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

// Regression: the file uploaded must be the file the guard checked (no swap in between).
func TestUploadRefusesSwappedFile(t *testing.T) {
	var hits atomic.Int32
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) { hits.Add(1) })
	dir := t.TempDir()
	checked := filepath.Join(dir, "a.txt")
	other := filepath.Join(dir, "b.txt")
	require.NoError(t, os.WriteFile(checked, []byte("a"), 0o600))
	require.NoError(t, os.WriteFile(other, []byte("b"), 0o600))
	info, err := os.Stat(checked)
	require.NoError(t, err)
	require.NoError(t, os.Rename(other, checked)) // swapped after the check

	_, err = c.UploadFileChecked(context.Background(), checked, 0, info)
	require.ErrorContains(t, err, "changed after it was checked")
	require.Zero(t, hits.Load())
}
