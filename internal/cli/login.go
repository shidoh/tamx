package cli

import (
	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/config"
)

func newLoginCmd(deps Deps) *cobra.Command {
	var server, token, inboxDir string
	var allow []string
	cmd := &cobra.Command{
		Use:   "login",
		Short: "Verify the token against the server and save the client config",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, cancel := call(cmd)
			defer cancel()
			me, err := client.New(server, token, deps.HTTP).Me(ctx)
			if err != nil {
				return err
			}
			path, err := deps.configPath()
			if err != nil {
				return err
			}
			cfg := config.Client{ServerURL: server, Token: token, InboxDir: inboxDir, AllowedDirs: allow}
			if err := config.Save(path, cfg); err != nil {
				return err
			}
			return printf(cmd, "Logged in as %s@%s.\n", me.Name, me.Team)
		},
	}
	cmd.Flags().StringVar(&server, "server", "", "server URL")
	cmd.Flags().StringVar(&token, "token", "", "your token")
	cmd.Flags().StringVar(&inboxDir, "inbox-dir", "", "where letters and files are saved (default ~/tamx/inbox)")
	cmd.Flags().StringArrayVar(&allow, "allow", nil, "extra folder the agent may attach files from (repeatable)")
	_ = cmd.MarkFlagRequired("server")
	_ = cmd.MarkFlagRequired("token")
	return cmd
}
