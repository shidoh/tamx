package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/server"
)

const defaultBackupKeep = 7

func newBackupCmd() *cobra.Command {
	var (
		cfgPath, outDir string
		keep            int
	)
	cmd := &cobra.Command{
		Use:   "backup",
		Short: "Snapshot the server database and copy new attachments; safe while the server runs",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if keep < 0 {
				return fmt.Errorf("--keep must not be negative, got %d", keep)
			}
			cfg, err := server.LoadConfig(cfgPath)
			if err != nil {
				return err
			}
			res, err := server.Backup(cmd.Context(), cfg, outDir)
			if err != nil {
				return err
			}
			pruned, err := server.PruneBackups(outDir, keep, res.DBFile, time.Now())
			if err != nil {
				return err
			}
			for _, f := range pruned.Future {
				fmt.Fprintf(cmd.ErrOrStderr(), "warning: snapshot %s is dated in the future; check the clock\n", f)
			}
			return line(cmd, fmt.Sprintf("snapshot %s; attachments: %d copied, %d total; removed %d old snapshots",
				res.DBFile, res.BlobsCopied, res.BlobsTotal, len(pruned.Removed)))
		},
	}
	cmd.Flags().StringVar(&cfgPath, "config", "", "server config file")
	cmd.Flags().StringVar(&outDir, "out", "", "backup directory (snapshots tamx-*.db and blobs/)")
	cmd.Flags().IntVar(&keep, "keep", defaultBackupKeep, "database snapshots to keep; 0 keeps all")
	_ = cmd.MarkFlagRequired("config")
	_ = cmd.MarkFlagRequired("out")
	return cmd
}
