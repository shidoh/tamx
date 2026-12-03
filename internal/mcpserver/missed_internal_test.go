package mcpserver

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

func TestMissedBy(t *testing.T) {
	for name, c := range map[string]struct {
		wanted, sent []string
		want         []string
	}{
		"group lost":                {[]string{"me", "platform"}, []string{"jack"}, []string{"platform"}},
		"person by another address": {[]string{"jack+cli.box", "me"}, []string{"jack"}, nil},
		"endpoint reached by name":  {[]string{"jack"}, []string{"jack+hermes.home"}, nil},
		"me is never missed":        {[]string{"me+claude.mac"}, []string{"jack"}, nil},
		"listed once":               {[]string{"pete", "pete+cli.box"}, []string{"jack"}, []string{"pete"}},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, c.want, missedBy(c.wanted, c.sent, "me"))
		})
	}
}

func TestFormatThreadWithoutItsFirstLetter(t *testing.T) {
	out := FormatThread("acme", 5, []api.Header{{ID: 9, ThreadID: 5, From: "jack", To: []string{"me"}, Subject: "Re: x", Kind: "info", Read: true}})
	require.Contains(t, out, "Thread acme#5 (its first letter is not among these")
	require.Contains(t, out, "jack → me: Re: x (0 files)")
}
