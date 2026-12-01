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
			ctx, cancel := call(cmd)
			defer cancel()
			d, err := s.c.Directory(ctx)
			if err != nil {
				return err
			}
			return line(cmd, mcpserver.FormatDirectory(d))
		},
	}
}
