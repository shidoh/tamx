package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/config"
	"github.com/shidoh/tamx/internal/model"
)

const (
	defaultAccountName = "default"
	// teamLookupTimeout bounds asking the other servers for their teams during login.
	teamLookupTimeout = 5 * time.Second
)

type loginOpts struct {
	server, token, inboxDir, account, caFile string
	allow                                    []string
	makeDefault, replace                     bool
}

func newLoginCmd(deps Deps) *cobra.Command {
	var o loginOpts
	cmd := &cobra.Command{
		Use:   "login",
		Short: "Verify the token against the server and add or update an account in the client config",
		Args:  cobra.NoArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return login(cmd, deps, o) },
	}
	f := cmd.Flags()
	f.StringVar(&o.server, "server", "", "server URL")
	f.StringVar(&o.token, "token", "", "your token; - reads it from stdin (default: $"+envToken+")")
	f.StringVar(&o.account, "account", defaultAccountName, "name of the account to add or update")
	f.BoolVar(&o.makeDefault, "default", false, "make this account the default one")
	f.BoolVar(&o.replace, "replace", false, "replace the saved account of this name even if it is of another server, team or user")
	f.StringVar(&o.inboxDir, "inbox-dir", "", "where letters and files are saved (default ~/.local/share/tamx/inbox, %LocalAppData%\\tamx\\inbox on Windows)")
	f.StringArrayVar(&o.allow, "allow", nil, "extra folder the agent may attach files from (repeatable; replaces the saved list)")
	f.StringVar(&o.caFile, caFileFlag, "", "PEM file of the CA that signed the server's certificate, trusted on top of the system CAs (kept by a later login to the same server URL without it)")
	_ = cmd.MarkFlagRequired("server")
	return cmd
}

func login(cmd *cobra.Command, deps Deps, o loginOpts) error {
	if err := config.ValidateAccountName(o.account); err != nil {
		return err
	}
	token, err := loginToken(o.token, cmd.InOrStdin())
	if err != nil {
		return err
	}
	o.token = token
	path, err := deps.configPath()
	if err != nil {
		return err
	}
	cfg, err := config.Read(path)
	if err != nil && !errors.Is(err, config.ErrNotConfigured) {
		return err
	}
	caFile, err := loginCAFile(cmd, o, cfg)
	if err != nil {
		return err
	}
	me, err := loginMe(cmd, deps, o, caFile)
	if err != nil {
		return err
	}
	cfg = fillMissingTeams(cmd, deps, cfg, o.account)
	if other := cfg.TeamOwner(me.Team, o.account); other != "" {
		return teamTaken(cmd, deps, cfg, o, me, other)
	}
	if err := checkReplace(cmd, deps, cfg, o, me); err != nil {
		return err
	}
	cfg = withAccount(cfg, o, config.Account{Name: o.account, ServerURL: o.server, Token: o.token, Team: me.Team, CAFile: caFile})
	if err := config.Save(path, cfg); err != nil {
		return err
	}
	if plainRemote(o.server) {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s is plain HTTP: the token and letters cross the network "+
			"unencrypted; use https:// unless you trust every network in between\n", field(o.server))
	}
	return printf(cmd, "Logged in as %s@%s.\n", field(me.Name), field(me.Team))
}

// loginMe verifies the token: it asks the server who it belongs to, trusting caFile.
func loginMe(cmd *cobra.Command, deps Deps, o loginOpts, caFile string) (api.Me, error) {
	hc, err := accountHTTP(deps, caFile)
	if err != nil {
		return api.Me{}, err
	}
	ctx, cancel := call(cmd)
	defer cancel()
	me, err := client.New(o.server, o.token, hc).Me(ctx)
	if err != nil {
		return api.Me{}, err
	}
	if err := model.ValidateName(me.Team); err != nil {
		return api.Me{}, fmt.Errorf("server team: %w", err)
	}
	return me, nil
}

// envToken supplies the token when --token is not given, keeping it out of argv.
const envToken = "TAMX_TOKEN"

// maxTokenLine bounds the line read for `--token -`.
const maxTokenLine = 4096

// loginToken resolves --token: "-" reads one line from stdin, "" falls back to $TAMX_TOKEN.
func loginToken(flag string, stdin io.Reader) (string, error) {
	switch flag {
	case "-":
		line, err := bufio.NewReader(io.LimitReader(stdin, maxTokenLine)).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", fmt.Errorf("read token from stdin: %w", err)
		}
		token := strings.TrimSpace(line)
		if token == "" {
			return "", errors.New("empty token on stdin")
		}
		return token, nil
	case "":
		if token := strings.TrimSpace(os.Getenv(envToken)); token != "" {
			return token, nil
		}
		return "", fmt.Errorf("no token: pass --token <token>, --token - (stdin) or set %s", envToken)
	default:
		return flag, nil
	}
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

// fillMissingTeams returns cfg with the teams of accounts saved without one (an old single-account
// file) asked from their servers, so that login can check teams and save them. It is best effort:
// an account whose server does not answer, or whose team another account already uses, keeps an
// empty team. The account being logged in is skipped.
func fillMissingTeams(cmd *cobra.Command, deps Deps, cfg config.Client, skip string) config.Client {
	out := cfg
	out.Accounts = append([]config.Account(nil), cfg.Accounts...)
	for i, a := range out.Accounts {
		if a.Team != "" || a.Name == skip {
			continue
		}
		hc, err := accountHTTP(deps, a.CAFile)
		if err != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), teamLookupTimeout)
		me, err := client.New(a.ServerURL, a.Token, hc).Me(ctx)
		cancel()
		if err != nil || model.ValidateName(me.Team) != nil || out.TeamOwner(me.Team, a.Name) != "" {
			continue
		}
		out.Accounts[i].Team = me.Team
	}
	return out
}

const caFileFlag = "ca-file"

// loginCAFile is the ca_file the server is verified with and the account is saved with: --ca-file
// made absolute when given (a later run from another folder, such as an agent's MCP server, must
// find it), otherwise the one saved for the account before. A saved one is not carried over to
// another server URL: that would go on trusting the old private CA for the new server.
func loginCAFile(cmd *cobra.Command, o loginOpts, cfg config.Client) (string, error) {
	flag := o.caFile
	if !cmd.Flags().Changed(caFileFlag) {
		old, found := savedAccount(cfg, o.account)
		if !found || old.CAFile == "" || serverKey(old.ServerURL) == serverKey(o.server) {
			return old.CAFile, nil
		}
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: the saved ca_file %s of account %s is not used for %s: "+
			"it was saved for %s; pass --%s if the new server needs it\n",
			field(old.CAFile), old.Name, field(o.server), field(old.ServerURL), caFileFlag)
		return "", nil
	}
	if flag == "" || strings.HasPrefix(flag, "~") || filepath.IsAbs(flag) {
		return flag, nil
	}
	abs, err := filepath.Abs(flag)
	if err != nil {
		return "", fmt.Errorf("ca_file %s: %w", flag, err)
	}
	return abs, nil
}

// accountHTTP is deps.HTTP trusting caFile (as written in the config: a leading ~ is expanded).
func accountHTTP(deps Deps, caFile string) (*http.Client, error) {
	expanded, err := config.ExpandHome(caFile)
	if err != nil {
		return nil, fmt.Errorf("ca_file %s: %w", caFile, err)
	}
	return client.WithCAFile(deps.HTTP, expanded)
}

// plainRemote reports a plain-HTTP server URL whose host is not this machine.
func plainRemote(server string) bool {
	u, err := url.Parse(server)
	if err != nil || !strings.EqualFold(u.Scheme, "http") {
		return false
	}
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") {
		return false
	}
	ip := net.ParseIP(host)
	return ip == nil || !ip.IsLoopback()
}
