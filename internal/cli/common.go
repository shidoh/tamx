package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/config"
	"github.com/shidoh/tamx/internal/model"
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

// session is a configured client plus the config it was built from.
type session struct {
	c   *client.Client
	cfg config.Client
}

// open loads the config and builds a client speaking from the endpoint "<harness>.<machine>".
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
	return session{c: client.New(cfg.ServerURL, cfg.Token, d.HTTP).WithEndpoint(endpoint), cfg: cfg}, nil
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
