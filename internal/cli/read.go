package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/localstore"
	"github.com/shidoh/tamx/internal/mcpserver"
)

func newReadCmd(deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "read ID",
		Short: "Read a letter, save it and its files locally, mark it read",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := parseID(args[0])
			if err != nil {
				return err
			}
			s, err := deps.open(clientTag)
			if err != nil {
				return err
			}
			getCtx, cancelGet := call(cmd)
			defer cancelGet()
			m, err := s.c.Get(getCtx, id)
			if err != nil {
				return err
			}
			saveCtx, cancelSave := transfer(cmd)
			defer cancelSave()
			_, paths, err := localstore.Save(saveCtx, s.cfg.InboxDir, m, s.c.Download)
			if err != nil {
				return fmt.Errorf("saving letter #%d locally: %w", id, err)
			}
			markCtx, cancelMark := call(cmd)
			defer cancelMark()
			if err := s.c.MarkRead(markCtx, id); err != nil {
				return err
			}
			return printf(cmd, "%s", mcpserver.FormatLetter(m, paths))
		},
	}
}
