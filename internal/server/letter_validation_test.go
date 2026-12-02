package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

func TestEmptyLetterRejected(t *testing.T) {
	e := newEnv(t)
	send := func(r api.SendRequest) *http.Response { return e.postJSON(t, "me", "/api/v1/messages", r) }

	requireError(t, send(api.SendRequest{To: []string{"jack"}, Subject: "s", Body: "", Kind: "info"}), http.StatusBadRequest, "empty_letter")
	requireError(t, send(api.SendRequest{To: []string{"jack"}, Subject: "s", Body: " \n\t", Kind: "info"}), http.StatusBadRequest, "empty_letter")
	d := requireError(t, send(api.SendRequest{To: []string{"jack"}, Subject: "  ", Body: "b", Kind: "info"}), http.StatusBadRequest, "bad_request")
	require.Contains(t, d.Message, "subject")

	ref := e.upload(t, "me", "file only")
	resp := send(api.SendRequest{To: []string{"jack"}, Subject: "s", Kind: "info",
		Attachments: []api.AttachmentRef{{Name: "f.txt", SHA256: ref.SHA256}}})
	require.Equal(t, http.StatusOK, resp.StatusCode, "a file alone is a letter")
	sent := decode[api.MessageRef](t, resp)

	// A reply needs no subject of its own.
	id := sent.ID
	resp = e.postJSON(t, "jack", "/api/v1/messages", api.SendRequest{Body: "ok", Kind: "info", InReplyTo: &id})
	require.Equal(t, http.StatusOK, resp.StatusCode)
}

func TestTooLargeNamesSizeAndLimit(t *testing.T) {
	e := newEnvCfg(t, func(c *Config) { c.MaxAttachment = 10 })
	body := strings.Repeat("x", 65*1024)
	d := requireError(t, e.postJSON(t, "me", "/api/v1/messages", api.SendRequest{To: []string{"jack"}, Subject: "s", Body: body, Kind: "info"}),
		http.StatusRequestEntityTooLarge, "too_large")
	require.Equal(t, "body is 66560 bytes, limit 65536", d.Message)

	d = requireError(t, e.do(t, "me", http.MethodPost, "/api/v1/blobs", strings.NewReader(strings.Repeat("y", 11))),
		http.StatusRequestEntityTooLarge, "too_large")
	require.Equal(t, "attachment is 11 bytes, limit 10", d.Message)
}
