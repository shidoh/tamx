package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

func (e *env) sendKeyed(t *testing.T, user, key string, r api.SendRequest) *http.Response {
	t.Helper()
	b, err := json.Marshal(r)
	require.NoError(t, err)
	return e.do(t, user, http.MethodPost, "/api/v1/messages", bytes.NewReader(b), api.IdempotencyHeader, key)
}

func TestIdempotentSend(t *testing.T) {
	e := newEnv(t)
	letter := api.SendRequest{To: []string{"jack"}, Subject: "once", Body: "b", Kind: "info"}
	key := "0123456789abcdef0123456789abcdef"

	first := decode[api.MessageRef](t, e.sendKeyed(t, "me", key, letter))
	again := decode[api.MessageRef](t, e.sendKeyed(t, "me", key, letter))
	require.Equal(t, first, again, "a repeat with the same key returns the original letter")

	list := decode[api.MessageList](t, e.do(t, "jack", http.MethodGet, "/api/v1/messages", nil))
	require.Len(t, list.Messages, 1, "the letter is delivered once")

	// The key is per user.
	other := decode[api.MessageRef](t, e.sendKeyed(t, "pete", key, letter))
	require.NotEqual(t, first.ID, other.ID)

	requireError(t, e.sendKeyed(t, "me", "bad key", letter), http.StatusBadRequest, "bad_request")
}
