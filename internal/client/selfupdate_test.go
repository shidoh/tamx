package client_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

func gz(t *testing.T, b []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	_, err := zw.Write(b)
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

func fileOf(b []byte) api.ClientFile {
	h := sha256.Sum256(b)
	return api.ClientFile{OS: "linux", Arch: "amd64", Size: int64(len(b)), SHA256: hex.EncodeToString(h[:])}
}

func TestClientRelease(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/api/v1/client", r.URL.Path)
		require.Empty(t, r.Header.Get("Authorization"), "the release list needs no token")
		fmt.Fprint(w, `{"version":"0.3.0","files":[{"os":"linux","arch":"amd64","size":3,"sha256":"`+fileOf([]byte("abc")).SHA256+`"}]}`)
	})
	rel, err := c.ClientRelease(context.Background())
	require.NoError(t, err)
	require.Equal(t, "0.3.0", rel.Version)
	require.Len(t, rel.Files, 1)
}

func TestClientReleaseRejectsBadAnswers(t *testing.T) {
	good := fileOf([]byte("abc")).SHA256
	for name, body := range map[string]string{
		"version":  `{"version":"dev\u001b[31m","files":[]}`,
		"hash":     `{"version":"0.3.0","files":[{"os":"linux","arch":"amd64","size":3,"sha256":"zz"}]}`,
		"size":     `{"version":"0.3.0","files":[{"os":"linux","arch":"amd64","size":0,"sha256":"` + good + `"}]}`,
		"huge":     `{"version":"0.3.0","files":[{"os":"linux","arch":"amd64","size":99999999999,"sha256":"` + good + `"}]}`,
		"platform": `{"version":"0.3.0","files":[{"os":"../x","arch":"amd64","size":3,"sha256":"` + good + `"}]}`,
	} {
		c := serve(t, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, body) })
		_, err := c.ClientRelease(context.Background())
		require.Error(t, err, name)
		require.NotContains(t, err.Error(), "\x1b", name)
	}
}

func TestDownloadClientVerifies(t *testing.T) {
	bin := []byte("the new tamx")
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/api/v1/client/linux/amd64", r.URL.Path)
		_, _ = w.Write(gz(t, bin))
	})
	var out bytes.Buffer
	require.NoError(t, c.DownloadClient(context.Background(), fileOf(bin), &out))
	require.Equal(t, bin, out.Bytes())

	bad := fileOf(bin)
	bad.SHA256 = fileOf([]byte("other")).SHA256
	require.ErrorContains(t, c.DownloadClient(context.Background(), bad, &bytes.Buffer{}), "SHA-256")

	short := fileOf(bin)
	short.Size--
	require.ErrorContains(t, c.DownloadClient(context.Background(), short, &bytes.Buffer{}), "bytes")

	long := fileOf(bin)
	long.Size++
	require.ErrorContains(t, c.DownloadClient(context.Background(), long, &bytes.Buffer{}), "bytes")
}

func TestDownloadClientRejectsNonGzip(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "plain") })
	require.Error(t, c.DownloadClient(context.Background(), fileOf([]byte("plain")), &bytes.Buffer{}))
}
