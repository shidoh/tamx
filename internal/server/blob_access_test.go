package server

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

func (e *env) upload(t *testing.T, user, content string) api.BlobRef {
	t.Helper()
	resp := e.do(t, user, http.MethodPost, "/api/v1/blobs", strings.NewReader(content))
	require.Equal(t, http.StatusOK, resp.StatusCode)
	return decode[api.BlobRef](t, resp)
}

func letterWith(to, name, sha string) api.SendRequest {
	return api.SendRequest{To: []string{to}, Subject: "s", Body: "b", Kind: "info",
		Attachments: []api.AttachmentRef{{Name: name, SHA256: sha}}}
}

// Regression: knowing a blob's hash must not let a user attach (and so read) it.
func TestAttachByHashNeedsUploadOrAccess(t *testing.T) {
	e := newEnv(t)
	ref := e.upload(t, "me", "payroll for corp")
	require.Equal(t, http.StatusOK, e.postJSON(t, "me", "/api/v1/messages", letterWith("ivan", "pay.txt", ref.SHA256)).StatusCode)

	// petr was not party to the letter: claiming the blob by hash fails like a missing blob.
	claim := requireError(t, e.postJSON(t, "petr", "/api/v1/messages", letterWith("petr", "x", ref.SHA256)), http.StatusBadRequest, "bad_request")
	missing := requireError(t, e.postJSON(t, "petr", "/api/v1/messages", letterWith("petr", "x", strings.Repeat("a", 64))), http.StatusBadRequest, "bad_request")
	require.Equal(t, `attachment "x" is not available`, claim.Message)
	require.Equal(t, claim.Message, missing.Message, "no existence oracle")
	requireError(t, e.do(t, "petr", http.MethodGet, "/api/v1/blobs/"+ref.SHA256, nil), http.StatusNotFound, "not_found")

	// ivan received it, so he may forward it to petr, who can then download it.
	require.Equal(t, http.StatusOK, e.postJSON(t, "ivan", "/api/v1/messages", letterWith("petr", "pay.txt", ref.SHA256)).StatusCode)
	got := e.do(t, "petr", http.MethodGet, "/api/v1/blobs/"+ref.SHA256, nil)
	require.Equal(t, http.StatusOK, got.StatusCode)
	b, err := io.ReadAll(got.Body)
	require.NoError(t, err)
	require.Equal(t, "payroll for corp", string(b))
}

// Uploading content someone else uploaded first still lets you attach it.
func TestAttachAfterOwnUploadOfSameContent(t *testing.T) {
	e := newEnv(t)
	first := e.upload(t, "me", "same bytes")
	second := e.upload(t, "petr", "same bytes")
	require.Equal(t, first.SHA256, second.SHA256)
	require.Equal(t, http.StatusOK, e.postJSON(t, "petr", "/api/v1/messages", letterWith("ivan", "a.txt", second.SHA256)).StatusCode)
}
