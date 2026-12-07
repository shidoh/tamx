package cli

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/accounts"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/config"
	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/safetext"
)

const (
	apiTimeout      = 60 * time.Second
	transferTimeout = 10 * time.Minute
)

func (d Deps) configPath() (string, error) {
	if d.ConfigPath != "" {
		return d.ConfigPath, nil
	}
	return config.Path()
}

// accountFlag is the global flag choosing an account from the client config.
const accountFlag = "account"

// session is the configured accounts plus the config they were built from.
type session struct {
	set *accounts.Set
	cfg config.Client
	// listPath keeps the last inbox listing, whose positions commands take; listErr, when set,
	// says why there is none (a bad TAMX_LIST_ID), and fails only the commands that need one.
	listPath string
	listErr  error
}

// open loads the config and builds clients for all accounts, speaking from the endpoint "<harness>.<machine>".
func (d Deps) open(harness string) (session, error) {
	path, err := d.configPath()
	if err != nil {
		return session{}, err
	}
	cfg, err := config.Load(path)
	if err != nil {
		return session{}, err
	}
	endpoint, err := model.EndpointName(harness, cfg.Machine)
	if err != nil {
		return session{}, fmt.Errorf("endpoint of %q on machine %q (set machine in the config): %w", harness, cfg.Machine, err)
	}
	set, err := accounts.New(cfg, d.HTTP, endpoint)
	if err != nil {
		return session{}, err
	}
	lp, listErr := listPath(path, d.getenv())
	return session{set: set, cfg: cfg, listPath: lp, listErr: listErr}, nil
}

func (d Deps) getenv() func(string) string {
	if d.Getenv != nil {
		return d.Getenv
	}
	return os.Getenv
}

// stdinIsTerminal reports whether a person can answer a prompt on stdin.
func (d Deps) stdinIsTerminal() bool {
	if d.StdinIsTerminal != nil {
		return d.StdinIsTerminal()
	}
	if d.Stdin != nil {
		return false
	}
	return isTerminal(os.Stdin)
}

// isTerminal reports whether f is a terminal a person types into. A character device is not
// enough: /dev/null is one too, and nobody answers a prompt there.
func isTerminal(f *os.File) bool {
	return term.IsTerminal(f.Fd())
}

// openAccount opens the config and picks the account of --account (default account if unset).
func (d Deps) openAccount(cmd *cobra.Command) (*client.Client, error) {
	s, err := d.open(clientTag)
	if err != nil {
		return nil, err
	}
	c, _, err := s.set.ForName(account(cmd))
	return c, err
}

// account returns the value of the global --account flag.
func account(cmd *cobra.Command) string {
	name, _ := cmd.Flags().GetString(accountFlag)
	return name
}

// fillTeams learns the teams missing from an old config; a failure shows up in the call itself.
func (s session) fillTeams(cmd *cobra.Command) {
	ctx, cancel := call(cmd)
	defer cancel()
	s.set.FillTeams(ctx)
}

// call returns a context for one short API call, derived from the command's context.
func call(cmd *cobra.Command) (context.Context, context.CancelFunc) {
	return context.WithTimeout(cmd.Context(), apiTimeout)
}

// transfer returns a context for uploads and downloads.
func transfer(cmd *cobra.Command) (context.Context, context.CancelFunc) {
	return context.WithTimeout(cmd.Context(), transferTimeout)
}

func printf(cmd *cobra.Command, format string, a ...any) error {
	_, err := fmt.Fprintf(cmd.OutOrStdout(), format, a...)
	return err
}

// line prints s with a trailing newline.
func line(cmd *cobra.Command, s string) error {
	_, err := fmt.Fprintln(cmd.OutOrStdout(), s)
	return err
}

// maxFieldRunes caps one server-sourced field printed by the CLI.
const maxFieldRunes = 200

// field makes a server-sourced string safe to print on one line.
func field(s string) string { return safetext.Line(s, maxFieldRunes) }

// fields cleans every element and joins them with ", ".
func fields(ss []string) string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = field(s)
	}
	return strings.Join(out, ", ")
}
