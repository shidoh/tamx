package server

import (
	"net/http"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

func TestCloseAndReopenThread(t *testing.T) {
	e := newEnv(t) // me (admin), jack, pete
	id := e.sendAs(t, "jack", "pete")
	path := "/api/v1/threads/" + strconv.FormatInt(id, 10)

	requireError(t, e.postJSON(t, "pete", "/api/v1/threads/999/close", api.CloseRequest{}), http.StatusNotFound, "not_found")
	require.Equal(t, http.StatusNoContent, e.postJSON(t, "pete", path+"/close", api.CloseRequest{Note: "done"}).StatusCode)

	m := decode[api.Message](t, e.do(t, "jack", http.MethodGet, "/api/v1/messages/"+strconv.FormatInt(id, 10), nil))
	require.NotNil(t, m.Closed)
	require.Equal(t, "pete", m.Closed.By)
	require.Equal(t, "done", m.Closed.Note)

	list := decode[api.MessageList](t, e.do(t, "pete", http.MethodGet, "/api/v1/messages", nil))
	require.Len(t, list.Messages, 1)
	require.True(t, list.Messages[0].Closed)
	list = decode[api.MessageList](t, e.do(t, "pete", http.MethodGet, "/api/v1/messages?open=true", nil))
	require.Empty(t, list.Messages)
	requireError(t, e.do(t, "pete", http.MethodGet, "/api/v1/messages?open=maybe", nil), http.StatusBadRequest, "bad_request")

	require.Equal(t, http.StatusNoContent, e.do(t, "jack", http.MethodPost, path+"/reopen", nil).StatusCode)
	m = decode[api.Message](t, e.do(t, "jack", http.MethodGet, "/api/v1/messages/"+strconv.FormatInt(id, 10), nil))
	require.Nil(t, m.Closed)
}
