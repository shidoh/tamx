package client_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/fileguard"
)

// Regression: the file uploaded must be the file the guard checked (no swap in between).
func TestUploadRefusesSwappedFile(t *testing.T) {
	var hits atomic.Int32
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) { hits.Add(1) })
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	checked := filepath.Join(dir, "a.txt")
	other := filepath.Join(dir, "b.txt")
	require.NoError(t, os.WriteFile(checked, []byte("a"), 0o600))
	require.NoError(t, os.WriteFile(other, []byte("b"), 0o600))
	g, err := fileguard.New(dir, nil)
	require.NoError(t, err)
	checked, info, err := g.CheckFile(checked) // the info the MCP send tool passes on
	require.NoError(t, err)
	require.NoError(t, os.Rename(other, checked)) // swapped after the check

	_, err = c.UploadFileChecked(context.Background(), checked, 0, info)
	require.ErrorContains(t, err, "changed after it was checked")
	require.Zero(t, hits.Load())
}
