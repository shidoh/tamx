package cli

import (
	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/mcpserver"
)

func newDirectoryCmd(deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "directory",
		Short: "List users and groups you can write to",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := deps.open(clientTag)
			if err != nil {
				return err
			}
			s.fillTeams(cmd)
			ctx, cancel := call(cmd)
			defer cancel()
			if account(cmd) == "" && !s.set.Single() {
				dirs, failed := s.set.Directories(ctx)
				return line(cmd, mcpserver.FormatDirectories(dirs, failed))
			}
			c, _, err := s.set.ForName(account(cmd))
			if err != nil {
				return err
			}
			d, err := c.Directory(ctx)
			if err != nil {
				return err
			}
			return line(cmd, mcpserver.FormatDirectory(d))
		},
	}
}
