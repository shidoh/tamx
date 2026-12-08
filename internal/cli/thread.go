package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/accounts"
	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/config"
	"github.com/shidoh/tamx/internal/human"
	"github.com/shidoh/tamx/internal/mcpserver"
	"github.com/shidoh/tamx/internal/model"
)

func newThreadCmd(deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "thread POSITION|TEAM#ID",
		Short: "Show the whole conversation of a letter: who wrote to whom and what each letter answers",
		Long: "Show every letter of the thread of a letter, received and sent, oldest first, with who wrote " +
			"to whom and which letter each answers; " + refHelp + ", or after tamx threads by the thread's " +
			"number there. On a terminal the letters are numbered, and tamx read N reads letter N of the thread.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := deps.open(clientTag)
			if err != nil {
				return err
			}
			s.fillTeams(cmd)
			c, acc, id, err := s.letter(args[0], account(cmd))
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
			return showHumanThread(cmd, deps, s, mode, acc, hs, s.selfNames(ctx, []string{acc.Name}))
		},
	}
}

// showHumanThread prints a thread for a person and remembers its letters, so that tamx read N
// reads letter N.
func showHumanThread(cmd *cobra.Command, deps Deps, s session, mode outputMode, acc config.Account, hs []api.Header, self []string) error {
	if s.listErr != nil {
		return s.listErr
	}
	text, tree := formatHumanThread(hs, self, mode, time.Now(), deps.stdoutWidth(mode))
	if err := mode.print(cmd, text); err != nil {
		return err
	}
	if len(tree) == 0 {
		return nil
	}
	listed := make([]accounts.Header, len(tree))
	for i, n := range tree {
		listed[i] = accounts.Header{Account: acc.Name, Team: acc.Team, Header: n.H}
	}
	return saveList(s.listPath, newWorkList(model.FolderAll, listed))
}

// formatHumanThread renders a thread: its subject and state, then its letters in tree order,
// numbered, with who wrote to whom and which letter each answers. It returns the letters in the
// order shown.
func formatHumanThread(hs []api.Header, self []string, mode outputMode, now time.Time, w int) (string, []human.TreeNode) {
	if len(hs) == 0 {
		return "No messages.", nil
	}
	tree := human.ThreadTree(hs)
	pos := make(map[int64]int, len(tree))
	var addrs []string
	for i, n := range tree {
		pos[n.H.ID] = i + 1
		addrs = append(addrs, human.LetterAddresses(n.H)...)
	}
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
		answers := 0
		if n.H.InReplyTo != nil {
			answers = pos[*n.H.InReplyTo]
		}
		lines = append(lines, human.LetterRow(n.H, i+1, answers, n.Depth, sh, now, w, mode.Styles))
	}
	return strings.Join(lines, "\n"), tree
}

// pluralWord is word for n things.
func pluralWord(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}
