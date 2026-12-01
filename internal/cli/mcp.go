package cli

import (
	"log"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/fileguard"
	"github.com/shidoh/tamx/internal/mcpserver"
)

// resolveRepo picks the repository whose files an agent may attach:
// the --repo flag if given, otherwise the git root above cwd ("" if none).
func resolveRepo(flag, cwd string) string {
	if flag != "" {
		return flag
	}
	return fileguard.FindRepoRoot(cwd)
}

func newMCPCmd(deps Deps) *cobra.Command {
	var repo, clientName string
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Run the MCP server on stdio for an AI agent",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := deps.open()
			if err != nil {
				return err
			}
			cwd, err := os.Getwd()
			if err != nil {
				return err
			}
			guard, err := fileguard.New(resolveRepo(repo, cwd), s.cfg.AllowedDirs)
			if err != nil {
				return err
			}
			log.SetOutput(os.Stderr) // stdout carries the MCP protocol only
			srv := mcpserver.New(s.c, guard, s.cfg.InboxDir, clientName)
			return srv.Run(cmd.Context(), &mcp.StdioTransport{})
		},
	}
	cmd.Flags().StringVar(&repo, "repo", "", "repository the agent may attach files from (default: git root of the current directory)")
	cmd.Flags().StringVar(&clientName, "client", "mcp", "client name recorded on sent letters")
	return cmd
}
