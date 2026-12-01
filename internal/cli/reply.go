package cli

import (
	"fmt"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/mcpserver"
)

// parseID parses a positive number given on the command line.
func parseID(s string) (int64, error) {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("invalid number %q", s)
	}
	return n, nil
}

// refHelp describes a letter number argument.
const refHelp = "letter numbers are <team>#<id> as shown by inbox; a bare id works with one account or --account"

func newReplyCmd(deps Deps) *cobra.Command {
	var body, bodyFile string
	var onlySender bool
	var files []string
	cmd := &cobra.Command{
		Use:   "reply TEAM#ID",
		Short: "Reply to a letter in the same thread (to everyone unless --only-sender)",
		Long:  "Reply to a letter in the same thread (to everyone unless --only-sender); " + refHelp + ".",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			text, err := bodyText(body, bodyFile)
			if err != nil {
				return err
			}
			if err := mcpserver.CheckLetter("", text, len(files), true); err != nil {
				return err
			}
			s, err := deps.open(clientTag)
			if err != nil {
				return err
			}
			s.fillTeams(cmd)
			c, acc, id, err := s.set.ForRef(args[0], account(cmd))
			if err != nil {
				return err
			}
			getCtx, cancelGet := call(cmd)
			defer cancelGet()
			orig, err := c.Get(getCtx, id)
			if err != nil {
				return err
			}
			atts, err := upload(cmd, c, files)
			if err != nil {
				return err
			}
			subject := mcpserver.ReplySubject(orig.Subject)
			ref, err := c.SendRetry(cmd.Context(), apiTimeout, api.SendRequest{
				Subject: subject, Body: text, Kind: kindInfo, Client: clientTag,
				Attachments: atts, InReplyTo: &id, ReplyAll: !onlySender,
			})
			if err != nil {
				return err
			}
			return printf(cmd, "Replied %s in thread %d.\n", mcpserver.Ref(acc.Team, ref.ID), ref.ThreadID)
		},
	}
	cmd.Flags().StringVar(&body, "body", "", "reply text")
	cmd.Flags().StringVar(&bodyFile, "body-file", "", "read the reply text from a file")
	cmd.Flags().BoolVar(&onlySender, "only-sender", false, "answer only the sender, not everyone on the letter")
	cmd.Flags().StringArrayVar(&files, "file", nil, "file to attach (repeatable)")
	return cmd
}
