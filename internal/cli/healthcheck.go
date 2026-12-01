package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/client"
)

const (
	defaultHealthURL   = "http://127.0.0.1:8443/readyz"
	healthcheckTimeout = 3 * time.Second
)

// newHealthcheckCmd probes a server endpoint; it replaces curl in shell-less (distroless) images.
func newHealthcheckCmd() *cobra.Command {
	var url string
	cmd := &cobra.Command{
		Use:   "healthcheck [URL]",
		Short: "Exit 0 if the URL answers 200 within 3s, else 1 (for container health checks)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				if cmd.Flags().Changed("url") {
					return errors.New("give the URL either as an argument or with --url, not both")
				}
				url = args[0]
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), healthcheckTimeout)
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
			if err != nil {
				return fmt.Errorf("healthcheck: %w", err)
			}
			resp, err := client.NoRedirect(nil).Do(req) // a redirect is not "healthy"
			if err != nil {
				return fmt.Errorf("healthcheck: %w", err)
			}
			defer resp.Body.Close()
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
			if resp.StatusCode != http.StatusOK {
				return fmt.Errorf("healthcheck: %s answered %s", url, resp.Status)
			}
			return line(cmd, "ok")
		},
	}
	cmd.Flags().StringVar(&url, "url", defaultHealthURL, "URL to probe")
	return cmd
}
