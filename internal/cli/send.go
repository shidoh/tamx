package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
)

const (
	kindRequest = "request"
	kindInfo    = "info"
	clientTag   = "cli"
)

// bodyText returns --body, or the content of --body-file.
func bodyText(body, bodyFile string) (string, error) {
	if body != "" && bodyFile != "" {
		return "", errors.New("use either --body or --body-file, not both")
	}
	if bodyFile == "" {
		return body, nil
	}
	b, err := os.ReadFile(bodyFile)
	if err != nil {
		return "", fmt.Errorf("read body file: %w", err)
	}
	return string(b), nil
}

// upload sends the files as blobs; a person sending from the CLI is not limited by fileguard,
// only by the server's attachment size.
func upload(cmd *cobra.Command, s session, files []string) ([]api.AttachmentRef, error) {
	if len(files) == 0 {
		return nil, nil
	}
	ctx, cancel := transfer(cmd)
	defer cancel()
	v, err := s.c.Version(ctx)
	if err != nil {
		return nil, err
	}
	refs := make([]api.AttachmentRef, 0, len(files))
	for _, f := range files {
		ref, err := s.c.UploadFile(ctx, f, v.MaxAttachment)
		if errors.Is(err, client.ErrFileTooLarge) {
			return nil, fmt.Errorf("%w (server limit %d bytes)", err, v.MaxAttachment)
		}
		if err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}
	return refs, nil
}

func newSendCmd(deps Deps) *cobra.Command {
	var to, files []string
	var subject, body, bodyFile, kind string
	cmd := &cobra.Command{
		Use:   "send",
		Short: "Send a letter",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if kind != kindRequest && kind != kindInfo {
				return fmt.Errorf("--kind must be %q or %q", kindRequest, kindInfo)
			}
			text, err := bodyText(body, bodyFile)
			if err != nil {
				return err
			}
			s, err := deps.open(clientTag)
			if err != nil {
				return err
			}
			atts, err := upload(cmd, s, files)
			if err != nil {
				return err
			}
			ctx, cancel := call(cmd)
			defer cancel()
			ref, err := s.c.Send(ctx, api.SendRequest{To: to, Subject: subject, Body: text, Kind: kind, Client: clientTag, Attachments: atts})
			if err != nil {
				return err
			}
			return printf(cmd, "Sent #%d (thread %d), %d file(s).\n", ref.ID, ref.ThreadID, len(atts))
		},
	}
	cmd.Flags().StringSliceVar(&to, "to", nil, "recipients: users or groups, comma-separated")
	cmd.Flags().StringVar(&subject, "subject", "", "subject line")
	cmd.Flags().StringVar(&body, "body", "", "letter text")
	cmd.Flags().StringVar(&bodyFile, "body-file", "", "read the letter text from a file")
	cmd.Flags().StringVar(&kind, "kind", kindInfo, "request (an answer is expected) or info")
	cmd.Flags().StringArrayVar(&files, "file", nil, "file to attach (repeatable)")
	_ = cmd.MarkFlagRequired("to")
	_ = cmd.MarkFlagRequired("subject")
	return cmd
}
