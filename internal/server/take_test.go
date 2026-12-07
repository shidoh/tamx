package server

import (
	"net/http"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

func TestTakeAndDropThread(t *testing.T) {
	e := newEnv(t) // me (admin), jack, pete
	id := e.sendAs(t, "me", "jack", "pete")
	path := "/api/v1/threads/" + strconv.FormatInt(id, 10)
	letter := "/api/v1/messages/" + strconv.FormatInt(id, 10)

	resp := e.postJSON(t, "jack", path+"/take", api.TakeRequest{Note: "on it"})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	c := decode[api.Claim](t, resp)
	require.Equal(t, "jack", c.By)
	require.True(t, c.Mine)

	d := requireError(t, e.postJSON(t, "pete", path+"/take", api.TakeRequest{}), http.StatusConflict, "taken")
	require.Contains(t, d.Message, "jack took it at ")
	require.Contains(t, d.Message, `"on it"`)

	m := decode[api.Message](t, e.do(t, "pete", http.MethodGet, letter, nil))
	require.NotNil(t, m.Taken)
	require.False(t, m.Taken.Mine)
	require.Equal(t, "on it", m.Taken.Note)
	m = decode[api.Message](t, e.do(t, "jack", http.MethodGet, letter, nil))
	require.True(t, m.Taken.Mine)
	list := decode[api.MessageList](t, e.do(t, "pete", http.MethodGet, "/api/v1/messages", nil))
	require.Equal(t, c.By, list.Messages[0].TakenBy)

	requireError(t, e.do(t, "pete", http.MethodPost, path+"/drop", nil), http.StatusForbidden, "forbidden")
	resp = e.postJSON(t, "pete", path+"/take", api.TakeRequest{Force: true})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, c.By, decode[api.Claim](t, resp).TookOverFrom)
	require.Equal(t, http.StatusNoContent, e.do(t, "pete", http.MethodPost, path+"/drop", nil).StatusCode)
	m = decode[api.Message](t, e.do(t, "jack", http.MethodGet, letter, nil))
	require.Nil(t, m.Taken)
}
