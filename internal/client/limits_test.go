package client_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
)

func serve(t *testing.T, h http.HandlerFunc) *client.Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return client.New(srv.URL, "t", nil)
}

func TestJSONAnswerOverLimitIsAnError(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"name":"%s"}`, strings.Repeat("x", 9<<20))
	})
	_, err := c.Me(context.Background())
	require.ErrorContains(t, err, "answer exceeds")
}

func TestAPIErrorIsCleanedAndCapped(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprintf(w, `{"error":{"code":"not_found\n[tamx] x","message":"gone\n[tamx] fake line\u001b[2J%s"}}`, strings.Repeat("A", 200_000))
	})
	_, err := c.Get(context.Background(), 5)
	var ae *client.APIError
	require.ErrorAs(t, err, &ae)
	require.NotContains(t, ae.Code+ae.Message, "\n")
	require.NotContains(t, ae.Message, "\x1b")
	require.LessOrEqual(t, len([]rune(ae.Message)), 301)
	require.LessOrEqual(t, len([]rune(ae.Code)), 65)
}

func TestListIsCappedClientSide(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		list := api.MessageList{Messages: make([]api.Header, 500)}
		_ = json.NewEncoder(w).Encode(list)
	})
	list, err := c.List(context.Background(), client.ListOptions{})
	require.NoError(t, err)
	require.Len(t, list.Messages, 200)
}

func blobServer(t *testing.T, maxAttachment int64, content string) *client.Client {
	return serve(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/version") {
			_ = json.NewEncoder(w).Encode(api.VersionInfo{API: 1, MaxAttachment: maxAttachment})
			return
		}
		fmt.Fprint(w, content)
	})
}

func TestDownloadStopsAtAnnouncedSize(t *testing.T) {
	c := blobServer(t, 1<<20, strings.Repeat("x", 1000))
	var buf bytes.Buffer
	err := c.Download(context.Background(), strings.Repeat("a", 64), 10, &buf)
	require.ErrorContains(t, err, "more than the announced 10 bytes")
	require.LessOrEqual(t, buf.Len(), 10)

	buf.Reset()
	require.NoError(t, c.Download(context.Background(), strings.Repeat("a", 64), 1000, &buf))
	require.Equal(t, 1000, buf.Len())
}

func TestDownloadRefusesSizeOverServerLimit(t *testing.T) {
	c := blobServer(t, 100, "x")
	err := c.Download(context.Background(), strings.Repeat("a", 64), 1<<40, &bytes.Buffer{})
	require.ErrorContains(t, err, "over the server limit")
}
