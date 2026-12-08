package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/mcpserver"
)

const archiveCmd = "tamx move --to-folder Archive "

func newDeleteCmd(deps Deps) *cobra.Command {
	var everyone, yes bool // yes is kept for old scripts: nothing asks any more
	cmd := &cobra.Command{
		Use:   "delete [--everyone] NUMBER|FROM-TO|TEAM#NUMBER|TEAM#FROM-TO...",
		Short: "Delete letters",
		Long: "Delete your copies of letters addressed to you personally; group letters are archived instead " +
			"(tamx move --to-folder Archive). With --everyone an administrator deletes any letter for everyone; a group " +
			"manager only a letter they have that was written just to groups they manage (and to themselves). A range covers the letters in it you may delete and " +
			"skips the rest; single letters must all be deletable or nothing is deleted; " + refHelp + ".",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := deps.open(clientTag)
			if err != nil {
				return err
			}
			s.fillTeams(cmd)
			sels, err := s.selections(cmd, args, account(cmd))
			if err != nil {
				return err
			}
			ctx, cancel := call(cmd)
			defer cancel()
			archive := func(refs []string) string { return archiveCmd + strings.Join(refs, " ") }
			outs := make([]mcpserver.DeleteOutcome, 0, len(sels))
			for _, sel := range sels {
				for _, req := range requests(sel) {
					res, err := req.Client.Delete(ctx, api.DeleteRequest{IDs: req.IDs, Ranges: req.Ranges, Everyone: everyone})
					if err != nil {
						err = withArchiveHint(err, archiveCmd+"<letter number>")
						if len(outs) > 0 { // earlier requests already deleted: that cannot be undone, so say it
							err = fmt.Errorf("%w\nBefore that: %s", err, mcpserver.FormatDeleted(outs, archive))
						}
						return err
					}
					outs = append(outs, mcpserver.DeleteOutcome{Team: req.Account.Team, Result: res})
				}
			}
			return line(cmd, mcpserver.FormatDeleted(outs, archive))
		},
	}
	cmd.Flags().BoolVar(&everyone, "everyone", false, "delete for everyone (administrators and group managers)")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "no effect: kept for scripts written for positions")
	_ = cmd.Flags().MarkHidden("yes")
	return cmd
}

// withArchiveHint tells how to clear a group letter a member may not delete.
func withArchiveHint(err error, how string) error {
	var ae *client.APIError
	if errors.As(err, &ae) && ae.Code == api.CodeGroupLetter {
		return fmt.Errorf("%w; %s%s", err, mcpserver.GroupLetterHint, how)
	}
	return err
}
