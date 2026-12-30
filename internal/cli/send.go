package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/accounts"
	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/mcpserver"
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
func upload(cmd *cobra.Command, c *client.Client, files []string) ([]api.AttachmentRef, error) {
	if len(files) == 0 {
		return nil, nil
	}
	ctx, cancel := transfer(cmd)
	defer cancel()
	v, err := c.Version(ctx)
	if err != nil {
		return nil, err
	}
	refs := make([]api.AttachmentRef, 0, len(files))
	for _, f := range files {
		ref, err := c.UploadFile(ctx, f, v.MaxAttachment)
		if err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}
	return refs, nil
}

// trimList trims every element and drops empty ones ("--to 'jack, pete'").
func trimList(ss []string) []string {
	out := make([]string, 0, len(ss))
	for _, s := range ss {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// kindVar adds the --kind flag of a command that sends a letter; checkKind validates it.
func kindVar(cmd *cobra.Command, kind *string) {
	cmd.Flags().StringVar(kind, "kind", kindInfo, "request (an answer is expected) or info")
}

func checkKind(kind string) error {
	if kind != kindRequest && kind != kindInfo {
		return fmt.Errorf("--kind must be %q or %q", kindRequest, kindInfo)
	}
	return nil
}

func newSendCmd(deps Deps) *cobra.Command {
	var to, files []string
	var subject, body, bodyFile, kind string
	cmd := &cobra.Command{
		Use:   "send",
		Short: "Send a letter",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := checkKind(kind); err != nil {
				return err
			}
			to = trimList(to)
			if err := accounts.CheckRecipientTeams(to); err != nil {
				return err
			}
			text, err := bodyText(body, bodyFile)
			if err != nil {
				return err
			}
			if err := mcpserver.CheckLetter(subject, text, len(files), false); err != nil {
				return err
			}
			s, err := deps.open(clientTag)
			if err != nil {
				return err
			}
			s.fillTeams(cmd)
			c, acc, err := s.set.ForRecipients(to, account(cmd))
			if err != nil {
				return err
			}
			atts, err := upload(cmd, c, files)
			if err != nil {
				return err
			}
			ref, err := c.SendRetry(cmd.Context(), apiTimeout, api.SendRequest{To: to, Subject: subject, Body: text, Kind: kind, Client: clientTag, Attachments: atts})
			if err != nil {
				return err
			}
			return printf(cmd, "Sent %s (thread %d), %d file(s).\n", mcpserver.Ref(acc.Team, ref.ID), ref.ThreadID, len(atts))
		},
	}
	cmd.Flags().StringSliceVar(&to, "to", nil, "recipients: users or groups, comma-separated; name@team picks the account of that team")
	cmd.Flags().StringVar(&subject, "subject", "", "subject line")
	cmd.Flags().StringVar(&body, "body", "", "letter text")
	cmd.Flags().StringVar(&bodyFile, "body-file", "", "read the letter text from a file")
	kindVar(cmd, &kind)
	cmd.Flags().StringArrayVar(&files, "file", nil, "file to attach (repeatable)")
	_ = cmd.MarkFlagRequired("to")
	_ = cmd.MarkFlagRequired("subject")
	return cmd
}
