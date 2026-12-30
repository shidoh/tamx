package cli

import (
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/accounts"
	"github.com/shidoh/tamx/internal/config"
	"github.com/shidoh/tamx/internal/fileguard"
	"github.com/shidoh/tamx/internal/mcpserver"
)

// resolveRepo picks the repository whose files an agent may attach:
// the --repo flag if given, otherwise the git root above cwd ("" if none; never $HOME or /).
func resolveRepo(flag, cwd string) string {
	if flag != "" {
		return flag
	}
	return fileguard.FindRepoRoot(cwd)
}

// newGuard builds the attachment guard. The client config (it holds tokens) is always
// denied, and so is its directory unless that directory is or contains a root the agent
// was given (a config kept in the repo root must not deny the whole repo).
func newGuard(repo string, allowed []string, cfgPath string) (*fileguard.Guard, error) {
	denies := []string{cfgPath}
	dir := filepath.Dir(cfgPath)
	if !containsRoot(dir, append([]string{repo}, allowed...)) {
		denies = append(denies, dir)
	}
	return fileguard.New(repo, allowed, denies...)
}

// containsRoot reports whether dir is one of roots or an ancestor of one.
func containsRoot(dir string, roots []string) bool {
	d := realOrAbs(dir)
	for _, r := range roots {
		if r == "" {
			continue
		}
		rel, err := filepath.Rel(d, realOrAbs(r))
		if err == nil && (rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))) {
			return true
		}
	}
	return false
}

func realOrAbs(p string) string {
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return abs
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

// mcpOptions turns the client config's agent switches and the update notice into server options.
func mcpOptions(cfg config.Client, notice func() string) []mcpserver.Option {
	var opts []mcpserver.Option
	if notice != nil {
		opts = append(opts, mcpserver.WithNotice(notice))
	}
	if !cfg.MCPAttachmentsOn() {
		opts = append(opts, mcpserver.WithoutAttachments())
	}
	if !cfg.MCPRulesOn() {
		opts = append(opts, mcpserver.WithoutRules())
	}
	if cfg.MCPMailHintOn() {
		opts = append(opts, mcpserver.WithMailHint())
	}
	return opts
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
			cfgPath, err := deps.configPath()
			if err != nil {
				return err
			}
			guard, err := newGuard(resolveRepo(repo, cwd), s.cfg.AllowedDirs, cfgPath)
			if err != nil {
				return err
			}
			mcpserver.Version = Version
			notice := func() string { return deps.updates.Notice(Version, deps.executable()) }
			srv := mcpserver.New(s.set, guard, s.cfg.InboxDir, clientName, mcpOptions(s.cfg, notice)...)
			return srv.Run(cmd.Context(), &mcp.StdioTransport{})
		},
	}
	cmd.Flags().StringVar(&repo, "repo", "", "repository the agent may attach files from (default: git root of the current directory)")
	cmd.Flags().StringVar(&clientName, "client", "mcp", "harness name: recorded on sent letters and used in the endpoint <client>.<machine>")
	return cmd
}
