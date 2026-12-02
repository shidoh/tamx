package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/accounts"
	"github.com/shidoh/tamx/internal/config"
	"github.com/shidoh/tamx/internal/update"
)

func newVersionCmd(deps Deps) *cobra.Command {
	var clientOnly bool
	cmd := &cobra.Command{
		Use:   "version",
		Short: "Print the tamx version of this client and of the servers",
		Long: "Print the version of this tamx and of the server of every account (only --account's\n" +
			"with --account). With --client it prints only this tamx's version and needs no network.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			// An older tamx running self-update checks the downloaded binary by running its
			// `version` and comparing the whole output with the version it expects.
			if update.IsStaged(deps.executable()) {
				return line(cmd, Version)
			}
			if err := printf(cmd, "Client Version: %s\n", Version); err != nil || clientOnly {
				return err
			}
			return printServerVersions(cmd, deps)
		},
	}
	cmd.Flags().BoolVar(&clientOnly, "client", false, "print only the client version, without asking a server")
	return cmd
}

// printServerVersions prints the server version of --account, or of every account (one line
// each, named, when there are several); unreachable servers are reported in the error.
func printServerVersions(cmd *cobra.Command, deps Deps) error {
	s, err := deps.open(clientTag)
	if errors.Is(err, config.ErrNotConfigured) {
		// Right after installing, before any login, version still succeeds.
		_, werr := fmt.Fprintln(cmd.ErrOrStderr(), "Server Version: no account yet; run \"tamx login\" to add one")
		return werr
	}
	if err != nil {
		return fmt.Errorf("server version: %w", err)
	}
	entries := s.set.All()
	if name := account(cmd); name != "" {
		c, acc, err := s.set.ForName(name)
		if err != nil {
			return fmt.Errorf("server version: %w", err)
		}
		entries = []accounts.Entry{{Account: acc, Client: c}}
	}
	errs := map[string]error{}
	for _, e := range entries {
		ctx, cancel := call(cmd)
		v, err := e.Client.Version(ctx)
		cancel()
		if err != nil {
			errs[e.Account.Name] = err
			continue
		}
		label := "Server Version"
		if len(entries) > 1 {
			label += " (" + e.Account.Name + ")"
		}
		if err := printf(cmd, "%s: %s\n", label, serverVersionText(v.Server)); err != nil {
			return err
		}
	}
	if err := accounts.Joined(errs); err != nil {
		return fmt.Errorf("server version: %w", err)
	}
	return nil
}

// serverVersionText is the server-sourced version made safe to print.
func serverVersionText(v string) string {
	if v == "" {
		return "unknown"
	}
	return field(v)
}
