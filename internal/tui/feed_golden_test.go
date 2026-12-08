package tui

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

// The Feed rows must stay as they were before the Threads view: Feed and the folders share
// letterRow, which this work leaves alone.
func TestFeedRowsUnchanged(t *testing.T) {
	h := api.Header{ID: 4, ThreadID: 3, From: "jack+mcp.box", To: []string{"sam"}, Subject: "Re: db schema",
		CreatedAt: testDay, Folder: "Inbox", TakenBy: "pete+cli.x"}
	require.Equal(t, "● 12:00  Inbox      jack+mcp.box     → sam            [taken: pete+cli.x] Re: db schema",
		letterRow(h, testDay, 120, true))
}
