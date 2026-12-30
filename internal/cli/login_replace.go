package cli

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/config"
	"github.com/shidoh/tamx/internal/model"
)

// savedAccount returns the account of cfg with exactly this name.
func savedAccount(cfg config.Client, name string) (config.Account, bool) {
	for _, a := range cfg.Accounts {
		if a.Name == name {
			return a, true
		}
	}
	return config.Account{}, false
}

// whoami asks a saved account's own server, trusting the account's CA file, who its token belongs
// to. It waits no longer than teamLookupTimeout.
func whoami(cmd *cobra.Command, deps Deps, a config.Account) (api.Me, error) {
	hc, err := accountHTTP(deps, a.CAFile)
	if err != nil {
		return api.Me{}, err
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), teamLookupTimeout)
	defer cancel()
	return client.New(a.ServerURL, a.Token, hc).Me(ctx)
}

// checkReplace refuses a login that would drop a saved account of the same name which is of
// another team, on another server URL, or of another user on the same server: its token was shown
// only once. The config does not keep the user name, so the saved account's own server is asked
// who the old token belongs to; the old token is never sent to the new URL. me is the owner of the
// new token. --replace skips the check.
func checkReplace(cmd *cobra.Command, deps Deps, cfg config.Client, o loginOpts, me api.Me) error {
	old, found := savedAccount(cfg, o.account)
	if !found || o.replace {
		return nil
	}
	moved := serverKey(old.ServerURL) != serverKey(o.server)
	otherTeam := old.Team != "" && old.Team != me.Team
	if !moved && !otherTeam && old.Token == o.token {
		return nil // the same token on the same server is the same user
	}
	was, lookupErr := whoami(cmd, deps, old)
	blocking := blockingAccount{Account: old}
	if lookupErr == nil {
		blocking.user = was.Name
		if blocking.Team == "" && model.ValidateName(was.Team) == nil {
			blocking.Team = was.Team // an old config saved no team
		}
	}
	login := field(me.Name) + "@" + field(me.Team)
	const sameTeam = "(two accounts cannot share a team)"
	switch {
	case blocking.Team != "" && blocking.Team != me.Team:
		return blocking.refuse("this login is %s. Nothing changed: log in with --account NAME to keep both, "+
			"or add --replace to drop the old one", login)
	case moved && blocking.Team == "":
		return blocking.refuse("this login is %s on %s. Nothing changed: log in with --account NAME to keep both, "+
			"or add --replace if the server has moved", login, field(o.server))
	case moved:
		return blocking.refuse("this login is on %s. Nothing changed: if the server has moved, add --replace %s",
			field(o.server), sameTeam)
	case tokenRejected(lookupErr):
		return nil // the saved token was rotated: nothing says it was another user's
	case lookupErr != nil:
		return blocking.refuse("cannot tell whether this token is the same user's: %s. "+
			"Nothing changed: add --replace to replace the account anyway", lookupFailure(lookupErr))
	case was.Name != me.Name:
		return blocking.refuse("this token is %s. Nothing changed: add --replace to replace it %s", login, sameTeam)
	}
	return nil
}

// teamTaken refuses a login under a second name for the team of account other, and names the
// login that works: under other, with --replace when checkReplace would ask for it there.
func teamTaken(cmd *cobra.Command, deps Deps, cfg config.Client, o loginOpts, me api.Me, other string) error {
	o.account, o.replace = other, false
	what, flags := "update it", "--account "+other
	if checkReplace(cmd, deps, cfg, o, me) != nil {
		what, flags = "replace its server or user", flags+" --replace"
	}
	return fmt.Errorf("account %s already uses team %s; to %s, run this login with %s", other, field(me.Team), what, flags)
}

// blockingAccount is the saved account in the way of a login, with what is known about its user.
type blockingAccount struct {
	config.Account
	user string
}

// refuse is the error naming the account in the way, followed by why and what to type.
func (b blockingAccount) refuse(why string, args ...any) error {
	var head string
	switch {
	case b.user != "" && b.Team != "":
		head = fmt.Sprintf("is already logged in as %s@%s on", field(b.user), field(b.Team))
	case b.Team != "":
		head = fmt.Sprintf("is already used for team %s on", field(b.Team))
	default:
		head = "is already in use on"
	}
	return fmt.Errorf("account %s %s %s; %s", b.Name, head, field(b.ServerURL), fmt.Sprintf(why, args...))
}

// tokenRejected reports a tamx server saying that the token is not valid. Any other 401 (a proxy
// asking for a password) says nothing about the token.
func tokenRejected(err error) bool {
	var apiErr *client.APIError
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusUnauthorized && apiErr.Code == api.CodeUnauthorized
}

// lookupFailure says why the owner of a saved token could not be asked. An error answer is reduced
// to its status: its body is the server's or a proxy's own text and may repeat the token.
func lookupFailure(err error) string {
	var apiErr *client.APIError
	if errors.As(err, &apiErr) {
		return fmt.Sprintf("the server answered HTTP %d", apiErr.Status)
	}
	return field(err.Error())
}

// serverKey is a server URL in the form two spellings of one server share: the host in lower case,
// without the scheme's default port and trailing slashes. A string that is no URL stands for itself.
func serverKey(server string) string {
	// Trim literal slashes as client.New does. Trimming the decoded path also
	// discards a trailing %2F, which can select a different server behind a proxy.
	u, err := url.Parse(strings.TrimRight(server, "/"))
	if err != nil || u.Host == "" {
		return server
	}
	host, port := strings.ToLower(u.Hostname()), u.Port()
	if (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443") {
		port = ""
	}
	switch {
	case port != "":
		u.Host = net.JoinHostPort(host, port)
	case strings.Contains(host, ":"):
		u.Host = "[" + host + "]"
	default:
		u.Host = host
	}
	return u.String()
}
