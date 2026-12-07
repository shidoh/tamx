package cli

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/mcpserver"
	"github.com/shidoh/tamx/internal/model"
)

func newSearchCmd(deps Deps) *cobra.Command {
	var folder, from string
	var all bool
	var limit int
	cmd := &cobra.Command{
		Use:   "search WORD...",
		Short: "Find letters whose subject or body contains every word (any part of a word, case ignored)",
		Long: "Find letters whose subject or body contains every word given, in every folder and your sent\n" +
			"letters unless --folder. Each word needs at least 3 characters and matches any part of a\n" +
			"word, case ignored: \"migrat\" finds \"Migration\" and \"migrated\".",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			search := strings.Join(args, " ")
			opts := client.ListOptions{Folder: folder, From: from, Limit: limit, All: all, Search: search}
			return listLetters(cmd, deps, opts, mcpserver.Summary{Folder: mcpserver.SearchLabel(search, folder)})
		},
	}
	cmd.Flags().StringVar(&folder, "folder", model.FolderAll, "search only this folder (Sent: letters you sent)")
	cmd.Flags().StringVar(&from, "from", "", "only letters from this sender")
	cmd.Flags().BoolVar(&all, "all", false, "also letters sent to your other endpoints")
	cmd.Flags().IntVar(&limit, "limit", defaultInboxLimit, "maximum letters to show")
	return cmd
}
