package cli

import (
	"errors"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/config"
)

const defaultAccountName = "default"

type loginOpts struct {
	server, token, inboxDir, account string
	allow                            []string
	makeDefault                      bool
}

func newLoginCmd(deps Deps) *cobra.Command {
	var o loginOpts
	cmd := &cobra.Command{
		Use:   "login",
		Short: "Verify the token against the server and add or update an account in the client config",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := config.ValidateAccountName(o.account); err != nil {
				return err
			}
			ctx, cancel := call(cmd)
			defer cancel()
			me, err := client.New(o.server, o.token, deps.HTTP).Me(ctx)
			if err != nil {
				return err
			}
			path, err := deps.configPath()
			if err != nil {
				return err
			}
			cfg, err := config.Read(path)
			if err != nil && !errors.Is(err, config.ErrNotConfigured) {
				return err
			}
			cfg = withAccount(cfg, o, config.Account{Name: o.account, ServerURL: o.server, Token: o.token, Team: me.Team})
			if err := config.Save(path, cfg); err != nil {
				return err
			}
			return printf(cmd, "Logged in as %s@%s.\n", me.Name, me.Team)
		},
	}
	f := cmd.Flags()
	f.StringVar(&o.server, "server", "", "server URL")
	f.StringVar(&o.token, "token", "", "your token")
	f.StringVar(&o.account, "account", defaultAccountName, "name of the account to add or update")
	f.BoolVar(&o.makeDefault, "default", false, "make this account the default one")
	f.StringVar(&o.inboxDir, "inbox-dir", "", "where letters and files are saved (default ~/tamx/inbox)")
	f.StringArrayVar(&o.allow, "allow", nil, "extra folder the agent may attach files from (repeatable; replaces the saved list)")
	_ = cmd.MarkFlagRequired("server")
	_ = cmd.MarkFlagRequired("token")
	return cmd
}

// withAccount returns cfg with acc added, or replacing the account of the same name. The first
// account, or one logged in with --default, becomes the default. --inbox-dir and --allow replace
// the saved values only when given.
func withAccount(cfg config.Client, o loginOpts, acc config.Account) config.Client {
	out := cfg
	out.Accounts = make([]config.Account, 0, len(cfg.Accounts)+1)
	replaced := false
	for _, a := range cfg.Accounts {
		if a.Name == acc.Name {
			a, replaced = acc, true
		}
		out.Accounts = append(out.Accounts, a)
	}
	if !replaced {
		out.Accounts = append(out.Accounts, acc)
	}
	switch {
	case o.makeDefault:
		out.DefaultAccount = acc.Name
	case out.DefaultAccount == "":
		out.DefaultAccount = out.Accounts[0].Name
	}
	if o.inboxDir != "" {
		out.InboxDir = o.inboxDir
	}
	if o.allow != nil {
		out.AllowedDirs = o.allow
	}
	return out
}
