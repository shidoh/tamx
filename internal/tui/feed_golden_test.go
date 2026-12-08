package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/model"
)

// A Feed row keeps everything the old one showed (time, folder, who wrote to whom, taken or
// closed, subject) and adds the letter number.
func TestFeedRowsKeepTheirInformation(t *testing.T) {
	mail := &fakeMailbox{lists: map[string]api.MessageList{model.FolderAll: {Messages: []api.Header{
		{ID: 4, ThreadID: 3, From: "jack+mcp.box", To: []string{"sam"}, Subject: "Re: db schema", CreatedAt: testDay,
			Folder: "Inbox", TakenBy: "pete+cli.x"},
		{ID: 3, ThreadID: 3, From: "sam+cli.laptop", To: []string{"jack"}, Subject: "db schema", CreatedAt: testDay,
			Folder: model.FolderSent, Read: true, Closed: true},
	}}}}
	o := samOptions(mail)
	o.StartFolder = feedView
	m := start(t, New(o))
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 160, Height: 20})
	content := ansi.Strip(m.View().Content)

	row := lineWith(t, content, "Re: db schema")
	for _, want := range []string{"●", " 4  ", "12:00", "Inbox", "jack/mcp → sam", "taken by pete/cli"} {
		require.Contains(t, row, want)
	}
	sent := lineWith(t, content, "  db schema")
	for _, want := range []string{" 3  ", "Sent", "you → jack", "closed"} {
		require.Contains(t, sent, want)
	}
}

// The folder rows show letter numbers and short addresses, as tamx inbox does on a terminal.
func TestFolderRowsShowNumbersAndShortAddresses(t *testing.T) {
	m := start(t, New(samOptions(twoThreads())))
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 140, Height: 20})
	row := lineWith(t, ansi.Strip(m.View().Content), "Re: db schema")
	require.Contains(t, row, " 4  ")
	require.Contains(t, row, "jack/mcp → sam")
}
