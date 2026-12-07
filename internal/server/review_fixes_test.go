package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

func TestFailOnCancelledRequestIsNotAnInternalError(t *testing.T) {
	var logs bytes.Buffer
	s := &server{log: slog.New(slog.NewTextHandler(&logs, nil))}
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded} {
		w := httptest.NewRecorder()
		s.fail(w, fmt.Errorf("list messages: %w", cause))
		require.Equal(t, statusClientClosed, w.Code)
		var body api.ErrorBody
		require.NoError(t, json.NewDecoder(w.Body).Decode(&body))
		require.Equal(t, codeCanceled, body.Error.Code)
	}
	require.NotContains(t, logs.String(), "internal error")
	require.NotContains(t, logs.String(), "level=ERROR")
}

func TestCloseAndTakeAcceptEmptyBody(t *testing.T) {
	e := newEnv(t) // me (admin), jack, pete
	id := e.sendAs(t, "jack", "pete")
	path := "/api/v1/threads/" + strconv.FormatInt(id, 10)

	resp := e.do(t, "pete", http.MethodPost, path+"/take", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, http.StatusNoContent, e.do(t, "pete", http.MethodPost, path+"/close", nil).StatusCode)

	// A body that is present but broken is still rejected.
	requireError(t, e.do(t, "pete", http.MethodPost, path+"/close", bytes.NewReader([]byte("{"))), http.StatusBadRequest, "bad_request")
}

func TestAttachmentNameRejectsControlAndFormatCharacters(t *testing.T) {
	e := newEnv(t)
	ref := e.upload(t, "me", "data")
	for _, name := range []string{"a\nb.txt", "a\x00b.txt", "evil‮txt.exe", "a b"} {
		d := requireError(t, e.postJSON(t, "me", "/api/v1/messages", api.SendRequest{To: []string{"jack"}, Subject: "s", Kind: "info",
			Attachments: []api.AttachmentRef{{Name: name, SHA256: ref.SHA256}}}), http.StatusBadRequest, "bad_request")
		require.Contains(t, d.Message, "attachment name", name)
	}
}
