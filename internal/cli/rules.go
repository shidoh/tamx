package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/api"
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
			s, err := deps.open(clientTag)
			if err != nil {
				return err
			}
			ctx, cancel := call(cmd)
			defer cancel()
			list, err := s.c.Rules(ctx)
			if err != nil {
				return err
			}
			return line(cmd, mcpserver.FormatRules(list.Rules))
		},
	}
}

func newRulesAddCmd(deps Deps) *cobra.Command {
	var r api.Rule
	cmd := &cobra.Command{
		Use:   "add --folder FOLDER [conditions]",
		Short: "Add a rule filing matching letters into a folder",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := deps.open(clientTag)
			if err != nil {
				return err
			}
			ctx, cancel := call(cmd)
			defer cancel()
			added, err := s.c.AddRule(ctx, r)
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
	f.Int64Var(&r.ThreadID, "thread", 0, "match thread id")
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
			s, err := deps.open(clientTag)
			if err != nil {
				return err
			}
			ctx, cancel := call(cmd)
			defer cancel()
			list, err := s.c.Rules(ctx)
			if err != nil {
				return err
			}
			for _, r := range list.Rules {
				if int64(r.Position) == n {
					if err := s.c.DeleteRule(ctx, r.ID); err != nil {
						return err
					}
					return line(cmd, "Deleted.")
				}
			}
			return fmt.Errorf("no rule %d", n)
		},
	}
}
