package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/mcpserver"
)

func newRulesCmd(deps Deps) *cobra.Command {
	cmd := &cobra.Command{Use: "rules", Short: "Manage incoming-mail rules"}
	cmd.AddCommand(newRulesListCmd(deps), newRulesAddCmd(deps), newRulesDeleteCmd(deps))
	return cmd
}

func newRulesListCmd(deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List rules",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := deps.openAccount(cmd)
			if err != nil {
				return err
			}
			ctx, cancel := call(cmd)
			defer cancel()
			list, err := c.Rules(ctx)
			if err != nil {
				return err
			}
			return line(cmd, mcpserver.FormatRules(list.Rules))
		},
	}
}

func newRulesAddCmd(deps Deps) *cobra.Command {
	var (
		r      api.Rule
		thread string
	)
	cmd := &cobra.Command{
		Use:   "add --folder FOLDER [conditions]",
		Short: "Add a rule filing matching letters into a folder",
		Long:  "Add a rule filing matching letters into a folder; --thread takes a letter and matches its thread; " + refHelp + ".",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := deps.open(clientTag)
			if err != nil {
				return err
			}
			s.fillTeams(cmd)
			ctx, cancel := call(cmd)
			defer cancel()
			var c *client.Client
			if thread != "" {
				if c, r.ThreadID, err = s.threadOf(ctx, cmd, thread, account(cmd)); err != nil {
					return err
				}
			} else if c, _, err = s.set.ForName(account(cmd)); err != nil {
				return err
			}
			added, err := c.AddRule(ctx, r)
			if err != nil {
				return err
			}
			return printf(cmd, "Added rule %d.\n", added.Position)
		},
	}
	f := cmd.Flags()
	f.StringVar(&r.From, "from", "", "match sender")
	f.StringVar(&r.To, "to", "", "match recipient; me means you")
	f.StringVar(&r.SubjectContains, "subject-contains", "", "match text in subject")
	f.StringVar(&r.Kind, "kind", "", "match kind: request or info")
	f.StringVar(&thread, "thread", "", "match the thread of this letter (NUMBER or TEAM#NUMBER)")
	f.StringVar(&r.Folder, "folder", "", "folder to file matching letters into")
	f.BoolVar(&r.MarkRead, "mark-read", false, "mark matching letters read")
	_ = cmd.MarkFlagRequired("folder")
	return cmd
}

func newRulesDeleteCmd(deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "delete N",
		Short: "Delete a rule by its number from `rules list`",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			n, err := parseID(args[0])
			if err != nil {
				return err
			}
			c, err := deps.openAccount(cmd)
			if err != nil {
				return err
			}
			ctx, cancel := call(cmd)
			defer cancel()
			list, err := c.Rules(ctx)
			if err != nil {
				return err
			}
			for _, r := range list.Rules {
				if int64(r.Position) == n {
					if err := c.DeleteRule(ctx, r.ID); err != nil {
						return err
					}
					return line(cmd, "Deleted.")
				}
			}
			return fmt.Errorf("no rule %d", n)
		},
	}
}
