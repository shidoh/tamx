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
			ref := mcpserver.Ref(acc.Team, id)
			saved := localstore.SaveEach(saveCtx, accounts.InboxDir(s.cfg.InboxDir, acc), m, c.Download)
			// A letter that is not saved completely stays unread, so it is not forgotten.
			var markErr error
			if saved.Complete() {
				markCtx, cancelMark := call(cmd)
				defer cancelMark()
				markErr = c.MarkRead(markCtx, id)
			}
			if err := printf(cmd, "%s", mcpserver.FormatLetter(acc.Team, m, saved.Paths())); err != nil {
				return err
			}
			switch {
			case !saved.Complete():
				fmt.Fprint(cmd.ErrOrStderr(), mcpserver.NotSavedLines(saved))
				return fmt.Errorf("letter %s is not saved completely on this machine, so it was not marked read; "+
					"run tamx read %s again; if that fails too, check the folder inbox_dir of the tamx config "+
					"and the free disk space", ref, ref)
			case markErr != nil:
				fmt.Fprint(cmd.ErrOrStderr(), mcpserver.NotMarkedWarning(ref, markErr))
				return fmt.Errorf("letter %s was not marked read", ref)
			}
			return nil
		},
	}
}
