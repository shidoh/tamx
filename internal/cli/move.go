package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/api"
)

func newMoveCmd(deps Deps) *cobra.Command {
	var folder string
	cmd := &cobra.Command{
		Use:   "move --to-folder FOLDER POSITION|FROM-TO|TEAM#ID|TEAM#FROM-TO...",
		Short: "Move letters to a folder",
		Long: "Move letters to a folder. A range moves your letters in it and skips the rest; " +
			"single letters must all be yours or nothing is moved; " + refHelp + ".",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := deps.open(clientTag)
			if err != nil {
				return err
			}
			if err := s.checkNotSent(args); err != nil {
				return err
			}
			s.fillTeams(cmd)
			sels, err := s.selections(args, account(cmd))
			if err != nil {
				return err
			}
			ctx, cancel := call(cmd)
			defer cancel()
			moved := 0
			for _, sel := range sels {
				for _, req := range requests(sel) {
					res, err := req.Client.Move(ctx, req.IDs, req.Ranges, folder)
					if err != nil {
						if moved > 0 { // earlier requests already moved letters: say so
							err = fmt.Errorf("%w\nBefore that: moved %d message(s) to %s.", err, moved, folder)
						}
						return err
					}
					moved += movedCount(res, req.IDs)
				}
			}
			return printf(cmd, "Moved %d message(s) to %s.\n", moved, folder)
		},
	}
	cmd.Flags().StringVar(&folder, "to-folder", "", "target folder, e.g. Archive")
	_ = cmd.MarkFlagRequired("to-folder")
	return cmd
}

// movedCount is how many letters a move moved; a server older than ranges does not say, and
// then the listed ids are all moved (it refuses otherwise).
func movedCount(res api.MoveResult, ids []int64) int {
	if res.Moved == nil {
		return len(ids)
	}
	return len(res.Moved)
}
