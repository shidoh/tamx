package cli

import "github.com/spf13/cobra"

func newMoveCmd(deps Deps) *cobra.Command {
	var folder string
	cmd := &cobra.Command{
		Use:   "move --to-folder FOLDER ID...",
		Short: "Move letters to a folder",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ids := make([]int64, len(args))
			for i, a := range args {
				id, err := parseID(a)
				if err != nil {
					return err
				}
				ids[i] = id
			}
			s, err := deps.open(clientTag)
			if err != nil {
				return err
			}
			ctx, cancel := call(cmd)
			defer cancel()
			if err := s.c.Move(ctx, ids, folder); err != nil {
				return err
			}
			return printf(cmd, "Moved %d message(s) to %s.\n", len(ids), folder)
		},
	}
	cmd.Flags().StringVar(&folder, "to-folder", "", "target folder, e.g. Archive")
	_ = cmd.MarkFlagRequired("to-folder")
	return cmd
}
