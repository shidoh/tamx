package mcpserver_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/accounts"
	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/mcpserver"
)

func TestFormatHeadersNamesGroups(t *testing.T) {
	hs := []accounts.Header{
		{Team: "acme", Header: api.Header{ID: 2, From: "me", Subject: "s", Kind: "info", Groups: []string{"backend", "ops"}}},
		{Team: "acme", Header: api.Header{ID: 1, From: "me", Subject: "s", Kind: "info", Read: true}},
	}
	text := mcpserver.FormatHeaders(hs, mcpserver.Summary{Folder: "Inbox", Total: 2, Unread: 1})
	require.Contains(t, text, "\nacme#2 "+localMinute(time.Time{})+" [info] me to backend, ops: s (0 files) *\n")
	require.Contains(t, text, "\nacme#1 "+localMinute(time.Time{})+" [info] me: s (0 files)")
}
