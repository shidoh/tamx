package cli

import (
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/api"
)

func parseID(s string) (int64, error) { return strconv.ParseInt(s, 10, 64) }

func newReplyCmd(deps Deps) *cobra.Command {
	var body, bodyFile string
	var onlySender bool
	var files []string
	cmd := &cobra.Command{
		Use:   "reply ID",
		Short: "Reply to a letter in the same thread (to everyone unless --only-sender)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := parseID(args[0])
			if err != nil {
				return err
			}
			text, err := bodyText(body, bodyFile)
			if err != nil {
				return err
			}
			s, err := deps.open(clientTag)
			if err != nil {
				return err
			}
			getCtx, cancelGet := call(cmd)
			defer cancelGet()
			orig, err := s.c.Get(getCtx, id)
			if err != nil {
				return err
			}
			atts, err := upload(cmd, s, files)
			if err != nil {
				return err
			}
			subject := orig.Subject
			if !strings.HasPrefix(strings.ToLower(subject), "re:") {
				subject = "Re: " + subject
			}
			sendCtx, cancelSend := call(cmd)
			defer cancelSend()
			ref, err := s.c.Send(sendCtx, api.SendRequest{
				Subject: subject, Body: text, Kind: kindInfo, Client: clientTag,
				Attachments: atts, InReplyTo: &id, ReplyAll: !onlySender,
			})
			if err != nil {
				return err
			}
			return printf(cmd, "Replied #%d in thread %d.\n", ref.ID, ref.ThreadID)
		},
	}
	cmd.Flags().StringVar(&body, "body", "", "reply text")
	cmd.Flags().StringVar(&bodyFile, "body-file", "", "read the reply text from a file")
	cmd.Flags().BoolVar(&onlySender, "only-sender", false, "answer only the sender, not everyone on the letter")
	cmd.Flags().StringArrayVar(&files, "file", nil, "file to attach (repeatable)")
	return cmd
}
