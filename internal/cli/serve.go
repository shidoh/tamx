package cli

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/server"
)

func newServeCmd() *cobra.Command {
	var cfgPath string
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the tamx server",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := server.LoadConfig(cfgPath)
			if err != nil {
				return err
			}
			server.Version = Version
			privateUmask()
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return server.Run(ctx, cfg)
		},
	}
	cmd.Flags().StringVar(&cfgPath, "config", "", "server config file")
	_ = cmd.MarkFlagRequired("config")
	return cmd
}

func newInitCmd() *cobra.Command {
	var cfgPath, admin string
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Create the server database and the first administrator; prints their token once",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := server.LoadConfig(cfgPath)
			if err != nil {
				return err
			}
			server.Version = Version
			privateUmask()
			token, err := server.Init(cfg, admin)
			if err != nil {
				return err
			}
			// The label goes to stderr, so `tamx init ... > token` captures the token alone.
			fmt.Fprintln(cmd.ErrOrStderr(), "Admin token (shown once):")
			return line(cmd, token)
		},
	}
	cmd.Flags().StringVar(&cfgPath, "config", "", "server config file")
	cmd.Flags().StringVar(&admin, "admin", "", "name of the first administrator")
	_ = cmd.MarkFlagRequired("config")
	_ = cmd.MarkFlagRequired("admin")
	return cmd
}
