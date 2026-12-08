package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/accounts"
	"github.com/shidoh/tamx/internal/localstore"
	"github.com/shidoh/tamx/internal/mcpserver"
)

func newReadCmd(deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "read NUMBER|TEAM#NUMBER",
		Short: "Read a letter, save it and its files locally, mark it read",
		Long:  "Read a letter, save it and its files locally under <inbox_dir>/<team>/, mark it read; " + refHelp + ".",
		Args:  cobra.ExactArgs(1),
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
			getCtx, cancelGet := call(cmd)
			defer cancelGet()
			m, err := c.Get(getCtx, id)
			if err != nil {
				return err
			}
			saveCtx, cancelSave := transfer(cmd)
			defer cancelSave()
			_, paths, err := localstore.Save(saveCtx, accounts.InboxDir(s.cfg.InboxDir, acc), m, c.Download)
			if err != nil {
				return fmt.Errorf("saving letter %s locally: %w", mcpserver.Ref(acc.Team, id), err)
			}
			markCtx, cancelMark := call(cmd)
			defer cancelMark()
			if err := c.MarkRead(markCtx, id); err != nil {
				return err
			}
			return printf(cmd, "%s", mcpserver.FormatLetter(acc.Team, m, paths))
		},
	}
}
