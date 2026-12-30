package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

type gcBeforeSend struct {
	store.Store
	cfg Config
}

func (s gcBeforeSend) CreateMessage(ctx context.Context, m store.NewMessage, route store.Router) (model.Message, error) {
	if _, err := GCBlobs(ctx, s.cfg, 24*time.Hour, time.Now().Add(48*time.Hour)); err != nil {
		return model.Message{}, err
	}
	return s.Store.CreateMessage(ctx, m, route)
}

func TestGCBetweenAttachmentCheckAndSend(t *testing.T) {
	e := newEnv(t)
	x := e.upload(t, "me", "pending")
	e.srv = httptest.NewServer(New(e.cfg, gcBeforeSend{e.db, e.cfg}, e.blobs))
	t.Cleanup(e.srv.Close)
	resp := e.postJSON(t, "me", "/api/v1/messages", letterWith("jack", "file", x.SHA256))
	require.False(t, e.blobs.Has(x.SHA256))
	requireError(t, resp, http.StatusBadRequest, "bad_request")
	require.Zero(t, e.view(t, "jack", "", "").Total)
}
