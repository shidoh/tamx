package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/human"
	"github.com/shidoh/tamx/internal/mcpserver"
)

func newThreadCmd(deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "thread NUMBER|TEAM#NUMBER",
		Short: "Show the whole conversation of a letter: who wrote to whom and what each letter answers",
		Long: "Show every letter of the thread of a letter, received and sent, oldest first, with who wrote " +
			"to whom and which letter each answers; " + refHelp + ". tamx threads shows each thread by such a number.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := deps.open(clientTag)
			if err != nil {
				return err
			}
			s.fillTeams(cmd)
			c, acc, id, err := s.letter(cmd, args[0], account(cmd))
			if err != nil {
				return err
			}
			ctx, cancel := call(cmd)
			defer cancel()
			m, err := c.Get(ctx, id)
			if err != nil {
				return err
			}
			hs, err := c.Thread(ctx, m.ThreadID)
			if err != nil {
				return err
			}
			mode := deps.outputMode(cmd)
			if !mode.Human {
				return line(cmd, mcpserver.FormatThread(acc.Team, m.ThreadID, hs))
			}
			text := formatHumanThread(hs, s.selfNames(ctx, []string{acc.Name}), !s.set.Single(), acc.Team, mode, time.Now(), deps.stdoutWidth(mode))
			return mode.print(cmd, text)
		},
	}
}

// formatHumanThread renders a thread: its subject and state, then its letters in tree order, each
// by its number (with team when withTeam: several accounts), who wrote to whom and which letter
// it answers.
func formatHumanThread(hs []api.Header, self []string, withTeam bool, team string, mode outputMode, now time.Time, w int) string {
	if len(hs) == 0 {
		return "No messages."
	}
	tree := human.ThreadTree(hs)
	refs := make([]string, len(tree))
	var addrs []string
	for i, n := range tree {
		refs[i] = human.Ref(team, n.H.ID, withTeam)
		addrs = append(addrs, human.LetterAddresses(n.H)...)
	}
	refs = human.PadRefs(refs)
	t := human.GroupThreads(hs)[0]
	kind, state := "info", "open"
	if t.Request {
		kind = "request"
	}
	sh := human.NewShortener(append(addrs, t.TakenBy)).WithSelf(self...)
	switch {
	case t.Closed:
		state = "closed"
	case t.TakenBy != "":
		state = "taken by " + sh.Short(field(t.TakenBy))
	}
	lines := []string{
		mode.Styles.Unread.Render(field(t.Subject)),
		mode.Styles.Label.Render(fmt.Sprintf("%s · %s · %d %s", kind, state, len(tree), pluralWord(len(tree), "letter"))),
	}
	for i, n := range tree {
		answers := ""
		if n.H.InReplyTo != nil {
			answers = human.Ref(team, *n.H.InReplyTo, withTeam)
		}
		lines = append(lines, human.LetterRow(n.H, refs[i], answers, n.Depth, sh, now, w, mode.Styles))
	}
	return strings.Join(lines, "\n")
}

// pluralWord is word for n things.
func pluralWord(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}
