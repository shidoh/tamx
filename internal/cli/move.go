package cli

import "github.com/spf13/cobra"

func newMoveCmd(deps Deps) *cobra.Command {
	var folder string
	cmd := &cobra.Command{
		Use:   "move --to-folder FOLDER TEAM#ID...",
		Short: "Move letters to a folder",
		Long:  "Move letters to a folder; " + refHelp + ".",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := deps.open(clientTag)
			if err != nil {
				return err
			}
			s.fillTeams(cmd)
			groups, err := s.set.GroupRefs(args, account(cmd))
			if err != nil {
				return err
			}
			ctx, cancel := call(cmd)
			defer cancel()
			for _, g := range groups {
				if _, err := g.Client.Move(ctx, g.IDs, nil, folder); err != nil {
					return err
				}
			}
			return printf(cmd, "Moved %d message(s) to %s.\n", len(args), folder)
		},
	}
	cmd.Flags().StringVar(&folder, "to-folder", "", "target folder, e.g. Archive")
	_ = cmd.MarkFlagRequired("to-folder")
	return cmd
}
