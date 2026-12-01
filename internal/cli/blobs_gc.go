package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/server"
)

const defaultGCAge = 24 * time.Hour

// newAdminBlobsCmd is run on the server host, like backup: it works on the data directory.
func newAdminBlobsCmd() *cobra.Command {
	blobs := &cobra.Command{Use: "blobs", Short: "Maintain the server's attachment store (run on the server host)"}
	var (
		cfgPath   string
		olderThan time.Duration
	)
	gc := &cobra.Command{
		Use:   "gc",
		Short: "Remove uploaded files no letter carries, older than --older-than; safe while the server runs",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if olderThan < 0 {
				return fmt.Errorf("--older-than must not be negative, got %s", olderThan)
			}
			cfg, err := server.LoadConfig(cfgPath)
			if err != nil {
				return err
			}
			res, err := server.GCBlobs(cmd.Context(), cfg, olderThan, time.Now())
			if err != nil {
				return err
			}
			return line(cmd, fmt.Sprintf("attachments: removed %d of %d stored (not in any letter, older than %s)", res.Removed, res.Checked, olderThan))
		},
	}
	gc.Flags().StringVar(&cfgPath, "config", "", "server config file")
	gc.Flags().DurationVar(&olderThan, "older-than", defaultGCAge, "remove only files uploaded longer ago than this")
	_ = gc.MarkFlagRequired("config")
	blobs.AddCommand(gc)
	return blobs
}
