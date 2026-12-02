package client_test

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

func TestSendRetriesOnceWithSameKey(t *testing.T) {
	var (
		mu   sync.Mutex
		keys []string
	)
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		keys = append(keys, r.Header.Get(api.IdempotencyHeader))
		n := len(keys)
		mu.Unlock()
		if n == 1 {
			time.Sleep(300 * time.Millisecond) // the first answer is lost to the timeout
		}
		fmt.Fprint(w, `{"id":7,"thread_id":7}`)
	})
	ref, err := c.SendRetry(context.Background(), 100*time.Millisecond, api.SendRequest{To: []string{"jack"}, Subject: "s", Body: "b"})
	require.NoError(t, err)
	require.Equal(t, int64(7), ref.ID)
	mu.Lock()
	defer mu.Unlock()
	require.Len(t, keys, 2)
	require.Len(t, keys[0], 32)
	require.Equal(t, keys[0], keys[1])
}

func TestSendTimeoutSaysStatusUnknown(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(300 * time.Millisecond)
		fmt.Fprint(w, `{"id":7,"thread_id":7}`)
	})
	_, err := c.SendRetry(context.Background(), 50*time.Millisecond, api.SendRequest{To: []string{"jack"}, Subject: "s", Body: "b"})
	require.ErrorContains(t, err, "delivery status unknown; check the Sent folder before sending again")
}
