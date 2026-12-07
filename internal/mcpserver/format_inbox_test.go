package mcpserver_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/accounts"
	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/mcpserver"
)

func header(id int64, at time.Time, read bool) accounts.Header {
	return accounts.Header{Team: "acme", Header: api.Header{ID: id, From: "me", Subject: "s", Kind: "info", Read: read, CreatedAt: at}}
}

func TestFormatHeadersRefsWithTimes(t *testing.T) {
	t1 := time.Date(2026, 12, 2, 2, 43, 5, 0, time.UTC)
	t2 := t1.Add(-time.Hour)
	hs := make([]accounts.Header, 0, 10)
	for i := 0; i < 10; i++ {
		hs = append(hs, header(int64(20-i), t1.Add(-time.Duration(i)*time.Minute), i > 0))
	}
	hs = append(hs, header(3, t2, true))

	lines := strings.Split(mcpserver.FormatHeaders(hs, mcpserver.Summary{Folder: "Inbox", Total: 11, Unread: 1}), "\n")
	require.Len(t, lines, 13)
	require.Equal(t, "Inbox: 11 letters, 1 unread (newest first)", lines[1])
	require.Equal(t, "acme#20 2026-12-02 08:13 [info] me: s (0 files) *", lines[2], "agents get letter numbers, no positions")
	require.Equal(t, "acme#3 2026-12-02 07:13 [info] me: s (0 files)", lines[12])
}

// The CLI numbers the lines by position and shows no letter numbers: commands take the positions.
func TestFormatNumberedPositionsOnly(t *testing.T) {
	t1 := time.Date(2026, 12, 2, 2, 43, 5, 0, time.UTC)
	hs := make([]accounts.Header, 0, 10)
	for i := 0; i < 10; i++ {
		hs = append(hs, header(int64(57-i), t1, i > 0))
	}
	lines := strings.Split(mcpserver.FormatNumbered(hs, mcpserver.Summary{Folder: "Inbox", Total: 10, Unread: 1}), "\n")
	require.Len(t, lines, 12)
	require.Equal(t, "Inbox: 10 letters, 1 unread (newest first)", lines[1])
	require.Equal(t, " 1  2026-12-02 08:13 [info] me: s (0 files) *", lines[2])
	require.Equal(t, "10  2026-12-02 08:13 [info] me: s (0 files)", lines[11])
	require.NotContains(t, strings.Join(lines, "\n"), "acme#")
}

func TestFormatHeadersShowingOf(t *testing.T) {
	at := time.Date(2026, 12, 2, 2, 0, 0, 0, time.UTC)
	text := mcpserver.FormatHeaders([]accounts.Header{header(2, at, false), header(1, at, true)},
		mcpserver.Summary{Folder: "Archive", Total: 54, Unread: 3})
	require.Contains(t, text, "\nArchive: showing 2 of 54 letters, 3 unread (newest first)\n")
}

func TestFormatHeadersWithoutServerTotals(t *testing.T) {
	at := time.Date(2026, 12, 2, 2, 0, 0, 0, time.UTC)
	text := mcpserver.FormatHeaders([]accounts.Header{header(2, at, false), header(1, at, true)}, mcpserver.Summary{Folder: "Inbox"})
	require.Contains(t, text, "\nInbox: 2 letters, 1 unread (newest first)\n", "an older server sends no totals: count what is shown")
}

func TestFormatHeadersEmpty(t *testing.T) {
	require.Equal(t, "No messages.", mcpserver.FormatHeaders(nil, mcpserver.Summary{Folder: "Inbox"}))
}

func TestFormatLetterDate(t *testing.T) {
	at := time.Date(2026, 12, 2, 2, 7, 48, 0, time.UTC)
	m := api.Message{ID: 5, From: "me", To: []string{"backend"}, Subject: "s", Body: "b", Kind: "info", CreatedAt: at}
	text := mcpserver.FormatLetter("acme", m, nil)
	require.Contains(t, text, "\nTo: backend\nDate: 2026-12-02 07:37:48 +05:30\n")
}

// In the awaiting view each request says how long it has waited for an answer.
func TestFormatAwaitingSaysHowLongEachWaits(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	hs := []accounts.Header{
		header(9, now.Add(-30*time.Second), true),
		header(8, now.Add(-40*time.Minute), true),
		header(7, now.Add(-5*time.Hour), true),
		header(6, now.Add(-47*time.Hour), true),
		header(5, now.Add(-73*time.Hour), true),
	}
	lines := strings.Split(mcpserver.FormatHeaders(hs, mcpserver.Summary{Folder: "Awaiting", Total: 5, Now: now}), "\n")
	require.Len(t, lines, 7)
	for i, want := range []string{"waiting 1m", "waiting 40m", "waiting 5h", "waiting 47h", "waiting 3d"} {
		require.True(t, strings.HasSuffix(lines[i+2], "(0 files), "+want), lines[i+2])
	}
	plain := mcpserver.FormatHeaders(hs[:1], mcpserver.Summary{Folder: "Inbox", Total: 1})
	require.NotContains(t, plain, "waiting", "other listings say nothing about waiting")
}
