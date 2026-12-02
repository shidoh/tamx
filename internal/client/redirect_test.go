package client_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
)

// Regression: a redirect (http -> https, or to another port) must not be followed.
// Go turns a followed 301 on POST into a GET, so the letter would be silently lost.
func TestSendRedirectIsAnError(t *testing.T) {
	var target atomic.Int32
	final := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		target.Add(1)
		_ = json.NewEncoder(w).Encode(api.MessageRef{ID: 1, ThreadID: 1})
	}))
	defer final.Close()
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, final.URL+r.URL.Path, http.StatusMovedPermanently)
	}))
	defer front.Close()

	for _, hc := range []*http.Client{nil, {}} {
		c := client.New(front.URL, "secret-token", hc)
		_, err := c.Send(context.Background(), api.SendRequest{To: []string{"jack"}, Subject: "s", Body: "b"})
		require.Error(t, err)
		require.Contains(t, err.Error(), "server redirected to "+final.URL+"/api/v1/messages")
		require.Contains(t, err.Error(), "set server_url to the final address")
	}
	require.Zero(t, target.Load(), "redirect target must not be contacted")
}

func TestRedirectNeverForwardsAuthorization(t *testing.T) {
	var gotAuth atomic.Value
	gotAuth.Store("")
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth.Store(r.Header.Get("Authorization"))
		_ = json.NewEncoder(w).Encode(api.Me{Name: "sam"})
	}))
	defer other.Close()
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusFound)
	}))
	defer front.Close()

	_, err := client.New(front.URL, "secret-token", nil).Me(context.Background())
	require.ErrorContains(t, err, "server redirected to")
	require.Equal(t, "", gotAuth.Load())
}

func TestSendRejectsZeroIDs(t *testing.T) {
	for _, ref := range []api.MessageRef{{}, {ID: 5}, {ThreadID: 5}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(ref)
		}))
		_, err := client.New(srv.URL, "t", nil).Send(context.Background(), api.SendRequest{To: []string{"jack"}, Subject: "s"})
		srv.Close()
		require.ErrorContains(t, err, "protocol error")
	}
}
