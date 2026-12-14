package human_test

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/human"
	"github.com/shidoh/tamx/internal/model"
)

func TestDirectionOutgoing(t *testing.T) {
	sh := human.NewShortener(nil)
	h := api.Header{From: "sam+cli.laptop", To: []string{"jack+mcp.box"}, Folder: model.FolderSent}
	require.Equal(t, "you → jack/mcp", human.Direction(h, sh))
	h = api.Header{From: "jack+mcp.box", Groups: []string{"team"}, Folder: "Inbox"}
	require.Equal(t, "jack/mcp → team", human.Direction(h, sh))
}

func TestThreadRowFitsAndSanitizes(t *testing.T) {
	h := api.Header{ID: 2, ThreadID: 1, Subject: "a\x1b[2Jb", From: "jack+mcp.box", To: []string{"sam"},
		CreatedAt: base, Kind: "request"}
	th := human.GroupThreads([]api.Header{h})[0]
	th.Subject = "a\x1b[2Jb\nc"
	for _, st := range []human.Styles{human.NewStyles(), human.PlainStyles()} {
		rows := human.ThreadRow(th, "1", human.NewShortener(nil), base, 40, st)
		for _, r := range rows {
			require.NotContains(t, r, "\x1b[2J")
			require.NotContains(t, r, "\n")
			require.LessOrEqual(t, ansi.StringWidth(r), 40)
		}
		require.Contains(t, ansi.Strip(rows[0]), "●", "unread shows without colour")
		require.Contains(t, ansi.Strip(rows[1]), "request", "the kind shows even when the state is cut")
	}
}

func TestThreadRowShowsCountsAndLastDirection(t *testing.T) {
	a := api.Header{ID: 1, ThreadID: 1, Subject: "plan", From: "jack+mcp.box", To: []string{"sam"}, CreatedAt: base, Read: true, Kind: "info"}
	b := api.Header{ID: 2, ThreadID: 1, Subject: "Re: plan", From: "sam+cli.laptop", To: []string{"jack"},
		CreatedAt: base.Add(time.Minute), Read: true, Kind: "info", Folder: model.FolderSent, TakenBy: "pete+cli.x"}
	th := human.GroupThreads([]api.Header{b, a})[0]
	rows := human.ThreadRow(th, "3", human.NewShortener(nil), base, 120, human.PlainStyles())
	require.Contains(t, rows[0], "3")
	require.Contains(t, rows[0], "plan")
	require.Contains(t, rows[0], "you → jack")
	require.Contains(t, rows[0], "2")
	require.NotContains(t, rows[0], "●")
	require.Contains(t, rows[1], "info · taken by pete/cli")
}

func TestLetterRowPositionsAnswersAndFiles(t *testing.T) {
	h := api.Header{ID: 7, From: "jack+mcp.box", To: []string{"sam"}, CreatedAt: base, AttachmentCount: 2}
	row := human.LetterRow(h, "47", "45", 1, human.NewShortener(nil), base, 120, human.PlainStyles())
	require.True(t, strings.HasPrefix(ansi.Strip(row), "●"), row)
	require.Contains(t, row, " 47 ")
	require.Contains(t, row, "jack/mcp → sam")
	require.Contains(t, row, "2 files")
	require.Contains(t, row, "answers 45")
	h.AttachmentCount, h.Read = 0, true
	row = human.LetterRow(h, "1", "", 0, human.NewShortener(nil), base, 120, human.PlainStyles())
	require.NotContains(t, row, "files")
	require.NotContains(t, row, "answers")
}

func TestRowTime(t *testing.T) {
	now := time.Date(2026, 12, 8, 18, 0, 0, 0, time.Local)
	require.Equal(t, "15:04", human.RowTime(time.Date(2026, 12, 8, 15, 4, 0, 0, time.Local), now))
	require.Equal(t, "Dec 02", human.RowTime(time.Date(2026, 12, 2, 9, 0, 0, 0, time.Local), now))
	require.Equal(t, "Dec 2025", human.RowTime(time.Date(2025, 12, 2, 9, 0, 0, 0, time.Local), now))
}

func TestInboxRowAlignsSubjects(t *testing.T) {
	sh := human.NewShortener(nil)
	a := api.Header{From: "jack+mcp.box", To: []string{"sam"}, Subject: "first", CreatedAt: base, Read: true}
	b := api.Header{From: "pete+claude-code.x", To: []string{"sam", "team"}, Subject: "second", CreatedAt: base}
	width := human.DirectionWidth([]api.Header{a, b}, sh, 120)
	ra := human.InboxRow(a, " 1", "", width, sh, base, 120, human.PlainStyles())
	rb := human.InboxRow(b, "12", "", width, sh, base, 120, human.PlainStyles())
	col := func(row, s string) int { return ansi.StringWidth(row[:strings.Index(row, s)]) }
	require.Equal(t, col(ra, "first"), col(rb, "second"), "\n%s\n%s", ra, rb)
	require.Contains(t, rb, "pete/claude-code → sam, team")
	require.NotContains(t, ra, "files")
	require.LessOrEqual(t, ansi.StringWidth(human.InboxRow(b, "1", "", width, sh, base, 30, human.PlainStyles())), 30)
}

// A letter you sent to a group you are in comes back as a delivery, not as the Sent copy: it is
// still yours.
func TestDirectionSelfByNameNotFolder(t *testing.T) {
	sh := human.NewShortener(nil).WithSelf("sam")
	h := api.Header{From: "sam+claude-code.mac", To: []string{"platform"}, Folder: "Inbox"}
	require.Equal(t, "you/claude-code → platform", human.Direction(h, sh))
	h = api.Header{From: "jack+mcp.box", To: []string{"sam"}, Folder: "Inbox"}
	require.Equal(t, "jack/mcp → you", human.Direction(h, sh))
	h = api.Header{From: "sam+cli.laptop", To: []string{"jack"}, Folder: model.FolderSent}
	require.Equal(t, "you/cli → jack", human.Direction(h, sh))
}

func TestThreadRowColumnsAlignAcrossThreads(t *testing.T) {
	long := api.Header{ID: 1, ThreadID: 1, Subject: "a very long subject that will be cut somewhere", From: "jack+claude-code.box", To: []string{"platform-agents"}, CreatedAt: base}
	short := api.Header{ID: 2, ThreadID: 2, Subject: "short", From: "pete", To: []string{"sam"}, CreatedAt: base}
	ts := human.GroupThreads([]api.Header{long, short})
	sh := human.NewShortener(human.ThreadAddresses(ts))
	a := human.ThreadRow(ts[0], "1", sh, base, 100, human.PlainStyles())[0]
	b := human.ThreadRow(ts[1], "2", sh, base, 100, human.PlainStyles())[0]
	col := func(row, s string) int { return ansi.StringWidth(row[:strings.LastIndex(row, s)]) }
	at := human.RowTime(base, base)
	require.Equal(t, col(a, at), col(b, at), "\n%s\n%s", a, b)
}

func longThread() human.Thread {
	h := api.Header{ID: 1, ThreadID: 1, Subject: "Deploy checklist for the staging cluster", From: "jack+claude-code.box",
		To: []string{"platform-agents"}, CreatedAt: base}
	return human.GroupThreads([]api.Header{h})[0]
}

// At the width of the TUI list on an 80-column terminal the subject keeps a readable part.
func TestThreadRowKeepsSubjectOnCommonWidths(t *testing.T) {
	rows := human.ThreadRow(longThread(), "1", human.NewShortener(nil), base, 56, human.PlainStyles())
	require.Contains(t, rows[0], "Deploy checklist for")
	require.Contains(t, rows[0]+rows[1], "jack/claude-code")
}

// On a narrow list the direction moves to the second line instead of disappearing.
func TestThreadRowNarrowMovesDirectionToSecondLine(t *testing.T) {
	rows := human.ThreadRow(longThread(), "1", human.NewShortener(nil), base, 36, human.PlainStyles())
	require.Contains(t, rows[0], "Deploy check")
	require.Contains(t, rows[1], "jack/claude-code →")
	for _, r := range rows {
		require.LessOrEqual(t, ansi.StringWidth(r), 36)
	}
}

func TestThreadRowCountNotCut(t *testing.T) {
	th := longThread()
	th.Letters, th.Unread = 200, 13
	rows := human.ThreadRow(th, "1", human.NewShortener(nil), base, 120, human.PlainStyles())
	require.Contains(t, rows[0], "200 (13)")
}

func TestRefShortWithOneAccount(t *testing.T) {
	require.Equal(t, "47", human.Ref("acme", 47, false))
	require.Equal(t, "acme#47", human.Ref("acme", 47, true))
	require.Equal(t, []string{"  7", "123"}, human.PadRefs([]string{"7", "123"}))
}

// A row may name its folder (the TUI's Feed) and keeps the thread's state, as the old rows did.
func TestInboxRowFolderAndState(t *testing.T) {
	sh := human.NewShortener(nil)
	h := api.Header{From: "jack+mcp.box", To: []string{"sam"}, Subject: "plan", CreatedAt: base, Read: true,
		Folder: "Archive", TakenBy: "pete+cli.x"}
	row := human.InboxRow(h, "51", "Archive   ", 20, sh, base, 120, human.PlainStyles())
	require.Contains(t, row, "Archive   ")
	require.Less(t, strings.Index(row, "Archive"), strings.Index(row, "jack/mcp"), "the folder comes before who wrote")
	require.Contains(t, row, "taken by pete/cli")
	h.TakenBy, h.Closed = "", true
	require.Contains(t, human.InboxRow(h, "51", "", 20, sh, base, 120, human.PlainStyles()), "closed")
}

// A long subject is cut before the thread's state and the files, which always show.
func TestInboxRowLongSubjectKeepsStateAndFiles(t *testing.T) {
	sh := human.NewShortener(nil)
	h := api.Header{From: "jack+mcp.box", To: []string{"sam"}, CreatedAt: base, Read: true, Folder: "Inbox",
		Subject: "Re: db schema migration for the billing service and the reporting jobs", TakenBy: "pete+cli.x", AttachmentCount: 2}
	row := human.InboxRow(h, "51", "Inbox     ", 14, sh, base, 96, human.PlainStyles())
	require.LessOrEqual(t, ansi.StringWidth(row), 96)
	require.Contains(t, row, "taken by pete/cli")
	require.Contains(t, row, "2 files")
	require.Contains(t, row, "Re: db schema")
}

// Below 80 cells a row shows the short time, from 80 the date and the time.
func TestInboxRowTimeByWidth(t *testing.T) {
	sh := human.NewShortener(nil)
	h := api.Header{From: "jack", To: []string{"sam"}, Subject: "s", CreatedAt: base.AddDate(0, 0, -3), Read: true}
	now := base
	require.Contains(t, human.InboxRow(h, "1", "", 10, sh, now, 120, human.PlainStyles()), human.LetterTime(h.CreatedAt, now))
	narrow := human.InboxRow(h, "1", "", 10, sh, now, 60, human.PlainStyles())
	require.Contains(t, narrow, human.RowTime(h.CreatedAt, now))
	require.NotContains(t, narrow, human.LetterTime(h.CreatedAt, now))
}

func TestThreadRowStateOnlyWhenItMeansSomething(t *testing.T) {
	cases := []struct {
		name   string
		h      api.Header
		second string
	}{
		{"info nobody closed", api.Header{Kind: "info"}, "info"},
		{"info closed", api.Header{Kind: "info", Closed: true}, "info · closed"},
		{"info taken", api.Header{Kind: "info", TakenBy: "pete+cli.x"}, "info · taken by pete/cli"},
		{"request nobody closed", api.Header{Kind: "request"}, "request · open"},
		{"request closed", api.Header{Kind: "request", Closed: true}, "request · closed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := c.h
			h.ID, h.ThreadID, h.Subject, h.From, h.To, h.CreatedAt, h.Read = 1, 1, "plan", "jack+mcp.box", []string{"sam"}, base, true
			rows := human.ThreadRow(human.GroupThreads([]api.Header{h})[0], "1", human.NewShortener(nil), base, 120, human.PlainStyles())
			require.Equal(t, c.second, strings.TrimSpace(ansi.Strip(rows[1])))
		})
	}
}
