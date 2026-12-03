package cli

import (
	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/mcpserver"
)

func newThreadCmd(deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "thread POSITION|TEAM#ID",
		Short: "Show the whole conversation of a letter: who wrote to whom and what each letter answers",
		Long: "Show every letter of the thread of a letter, received and sent, oldest first, with who wrote " +
			"to whom and which letter each answers; " + refHelp + ".",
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
			return line(cmd, mcpserver.FormatThread(acc.Team, m.ThreadID, hs))
		},
	}
}
