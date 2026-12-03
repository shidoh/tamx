package server

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

// GET /messages?thread= lists the caller's letters of one thread, each saying what it answers;
// a send answers with the recipients the letter actually went to.
func TestThreadListAndSendRecipients(t *testing.T) {
	e := newEnv(t)
	root := e.sendAs(t, "me", "jack", "pete")
	e.sendAs(t, "pete", "jack") // another thread

	reply := decode[api.MessageRef](t, e.postJSON(t, "jack", "/api/v1/messages",
		api.SendRequest{Body: "only you", Kind: "info", InReplyTo: &root}))
	require.Equal(t, []string{"me"}, reply.To, "a reply to the sender alone names him")

	resp := e.do(t, "jack", http.MethodGet, "/api/v1/messages?folder=*&thread="+itoa(root), nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	list := decode[api.MessageList](t, resp)
	require.Equal(t, 2, list.Total)
	require.Len(t, list.Messages, 2)
	require.Equal(t, reply.ID, list.Messages[0].ID)
	require.Equal(t, &root, list.Messages[0].InReplyTo)
	require.Equal(t, root, list.Messages[1].ID)
	require.Nil(t, list.Messages[1].InReplyTo)
}

func TestBadThreadParamIsBadRequest(t *testing.T) {
	e := newEnv(t)
	for _, q := range []string{"thread=x", "thread=0", "thread=-3"} {
		requireError(t, e.do(t, "me", http.MethodGet, "/api/v1/messages?"+q, nil), http.StatusBadRequest, "bad_request")
	}
}
