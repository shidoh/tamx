package server

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

func (e *env) sendAs(t *testing.T, from string, to ...string) int64 {
	t.Helper()
	ctx := context.Background()
	u, err := e.db.UserByToken(ctx, e.tokens[from])
	require.NoError(t, err)
	m, err := e.db.CreateMessage(ctx, store.NewMessage{SenderID: u.ID, To: to, Subject: "s", Body: "b", Kind: model.KindInfo}, nil)
	require.NoError(t, err)
	return m.ID
}

func TestDeleteEndpoint(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	require.NoError(t, e.db.CreateGroup(ctx, 0, "backend"))
	require.NoError(t, e.db.AddMember(ctx, 0, "backend", "jack"))
	personal := e.sendAs(t, "me", "jack")
	group := e.sendAs(t, "me", "backend")

	post := func(user, body string) *http.Response {
		return e.do(t, user, http.MethodPost, "/api/v1/messages/delete", strings.NewReader(body))
	}
	resp := post("jack", `{"ids":[`+itoa(personal)+`]}`)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, api.DeleteResult{Deleted: []int64{personal}}, decode[api.DeleteResult](t, resp))

	resp = post("jack", `{"ids":[`+itoa(group)+`]}`)
	require.Equal(t, http.StatusConflict, resp.StatusCode)
	require.Equal(t, api.CodeGroupLetter, decode[api.ErrorBody](t, resp).Error.Code)

	resp = post("jack", `{"ranges":[{"from":1,"to":`+itoa(group)+`}]}`)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, api.DeleteResult{Deleted: []int64{}, GroupOnly: []int64{group}}, decode[api.DeleteResult](t, resp))

	resp = post("jack", `{"ids":[`+itoa(group)+`],"everyone":true}`)
	require.Equal(t, http.StatusForbidden, resp.StatusCode)

	resp = post("jack", `{"ranges":[{"from":5,"to":4}]}`)
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)

	resp = post("me", `{"ids":[`+itoa(group)+`],"everyone":true}`)
	require.Equal(t, http.StatusOK, resp.StatusCode, "me is an administrator")
}

func TestMoveRangesAndAnswer(t *testing.T) {
	e := newEnv(t)
	a := e.sendAs(t, "me", "jack")
	e.sendAs(t, "me", "pete")
	c := e.sendAs(t, "me", "jack")
	resp := e.do(t, "jack", http.MethodPost, "/api/v1/messages/move",
		strings.NewReader(`{"ranges":[{"from":`+itoa(a)+`,"to":`+itoa(c)+`}],"folder":"Archive"}`))
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, api.MoveResult{Moved: []int64{a, c}}, decode[api.MoveResult](t, resp))
}

func TestListReturnsTotal(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 5; i++ {
		e.sendAs(t, "me", "jack")
	}
	resp := e.do(t, "jack", http.MethodGet, "/api/v1/messages?limit=2", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	list := decode[api.MessageList](t, resp)
	require.Len(t, list.Messages, 2)
	require.Equal(t, 5, list.Total)
	require.Equal(t, 5, list.Unread)
}
