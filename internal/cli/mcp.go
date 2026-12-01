package cli

import (
	"log"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/accounts"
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

// announce tells every server this endpoint exists, so others can write to it before the first tool call.
// A failure is only logged: a server may be down now and reachable later.
func announce(cmd *cobra.Command, s session) {
	ctx, cancel := call(cmd)
	defer cancel()
	if err := accounts.Joined(s.set.Announce(ctx)); err != nil {
		log.Printf("tamx: announcing the endpoint failed: %v", err)
	}
}

func newMCPCmd(deps Deps) *cobra.Command {
	var repo, clientName string
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Run the MCP server on stdio for an AI agent",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := deps.open(clientName)
			if err != nil {
				return err
			}
			log.SetOutput(os.Stderr) // stdout carries the MCP protocol only
			announce(cmd, s)
			cwd, err := os.Getwd()
			if err != nil {
				return err
			}
			guard, err := fileguard.New(resolveRepo(repo, cwd), s.cfg.AllowedDirs)
			if err != nil {
				return err
			}
			srv := mcpserver.New(s.set, guard, s.cfg.InboxDir, clientName)
			return srv.Run(cmd.Context(), &mcp.StdioTransport{})
		},
	}
	cmd.Flags().StringVar(&repo, "repo", "", "repository the agent may attach files from (default: git root of the current directory)")
	cmd.Flags().StringVar(&clientName, "client", "mcp", "harness name: recorded on sent letters and used in the endpoint <client>.<machine>")
	return cmd
}
