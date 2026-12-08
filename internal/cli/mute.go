package cli

import (
	"errors"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/mcpserver"
)

func newMuteCmd(deps Deps) *cobra.Command {
	return newSilenceCmd(deps, false,
		"Mute a person, a group or a thread: letters go to Muted, already read",
		"Mute letters: they arrive in the folder Muted already read, not in Inbox. Undo with `tamx rules delete N`. Exactly one of the keys is required; "+refHelp+".")
}

func newIgnoreCmd(deps Deps) *cobra.Command {
	return newSilenceCmd(deps, true,
		"Ignore a person, a group or a thread: letters are not delivered at all",
		"Ignore letters: they are not delivered; the sender is not told. Undo with `tamx rules delete N`. Exactly one of the keys is required; "+refHelp+".")
}

// newSilenceCmd builds `mute` (ignore=false) or `ignore` (ignore=true); both add one rule.
func newSilenceCmd(deps Deps, ignore bool, short, long string) *cobra.Command {
	var from, group, thread string
	use := "mute"
	if ignore {
		use = "ignore"
	}
	cmd := &cobra.Command{
		Use:   use + " --from PERSON_OR_GROUP | --group GROUP | --thread NUMBER|TEAM#NUMBER",
		Short: short,
		Long:  long,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if n := countSet(from, group, thread); n != 1 {
				return errors.New("give exactly one of --from, --group, --thread")
			}
			s, err := deps.open(clientTag)
			if err != nil {
				return err
			}
			s.fillTeams(cmd)
			ctx, cancel := call(cmd)
			defer cancel()
			rule := api.Rule{From: from, To: group}
			var c *client.Client
			if thread != "" {
				if c, rule.ThreadID, err = s.threadOf(ctx, cmd, thread, account(cmd)); err != nil {
					return err
				}
			} else if c, _, err = s.set.ForName(account(cmd)); err != nil {
				return err
			}
			added, err := c.AddRule(ctx, mcpserver.SilenceRule(rule, ignore))
			if err != nil {
				return err
			}
			return printf(cmd, "Added rule %d.\n", added.Position)
		},
	}
	f := cmd.Flags()
	f.StringVar(&from, "from", "", "a person, or a group whose members' letters to match")
	f.StringVar(&group, "group", "", "letters addressed to this group")
	f.StringVar(&thread, "thread", "", "the thread of this letter (NUMBER or TEAM#NUMBER)")
	return cmd
}

func countSet(vals ...string) int {
	n := 0
	for _, v := range vals {
		if v != "" {
			n++
		}
	}
	return n
}
