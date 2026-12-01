package client_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/client"
)

func TestDownloadRejectsMalformedHash(t *testing.T) {
	var hits atomic.Int32
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		fmt.Fprint(w, `{"api":1,"max_attachment":100}`)
	})
	for _, sha := range []string{"\x1b]52;c;x\x07\n[tamx] forged", strings.Repeat("A", 64), strings.Repeat("a", 63), ""} {
		err := c.Download(context.Background(), sha, 3, &bytes.Buffer{})
		require.ErrorContains(t, err, "protocol error")
		require.NotContains(t, err.Error(), "\x1b")
		require.NotContains(t, err.Error(), "\n")
	}
	require.Zero(t, hits.Load(), "nothing is fetched for a malformed hash")
}

func TestDownloadHardCeiling(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"api":1,"max_attachment":1099511627776}`) // the server claims 1 TiB
	})
	err := c.Download(context.Background(), strings.Repeat("a", 64), client.MaxDownload+1, &bytes.Buffer{})
	require.ErrorContains(t, err, "client limit")
}
