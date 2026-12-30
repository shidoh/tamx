// Package config reads and writes the tamx client configuration file.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/shidoh/tamx/internal/model"
)

const (
	envConfigPath   = "TAMX_CONFIG"
	configDirName   = "tamx"
	configFileName  = "config.toml"
	legacyInboxDir  = "~/tamx/inbox"
	inboxSubdir     = "inbox"
	draftsSubdir    = "drafts"
	envXDGDataHome  = "XDG_DATA_HOME"
	envLocalAppData = "LocalAppData"
	configDirPerm   = 0o700
	configFilePerm  = 0o600
	tempFilePattern = "config-*.toml.tmp"
	homePrefix      = "~/"
	homeTilde       = "~"
)

// ErrNotConfigured is returned by Load when the config file does not exist.
var ErrNotConfigured = errors.New(`tamx client is not configured: run "tamx login" first`)

// Account is one login on one tamx server. Team is learned from /me at login; empty in an old
// single-account config until the first call fills it in memory. CAFile is a PEM file of CA
// certificates trusted for this server in addition to the system ones (a private CA).
type Account struct {
	Name      string `toml:"name"`
	ServerURL string `toml:"server_url"`
	Token     string `toml:"token"`
	Team      string `toml:"team,omitempty"`
	CAFile    string `toml:"ca_file,omitempty"`
}

// Client is the tamx client configuration. Machine names this computer in endpoints
// ("<harness>.<machine>"); empty means the short host name. The other top-level fields are
// shared by all accounts. MCPAttachments and MCPRules limit what an agent may do through
// "tamx mcp", MCPMailHint what it is told unasked (nil means on); use MCPAttachmentsOn,
// MCPRulesOn and MCPMailHintOn to read them.
type Client struct {
	Machine        string    `toml:"machine,omitempty"`
	InboxDir       string    `toml:"inbox_dir,omitempty"`
	AllowedDirs    []string  `toml:"allowed_dirs"`
	DefaultAccount string    `toml:"default_account,omitempty"`
	MCPAttachments *bool     `toml:"mcp_attachments,omitempty"`
	MCPRules       *bool     `toml:"mcp_rules,omitempty"`
	MCPMailHint    *bool     `toml:"mcp_mail_hint,omitempty"`
	Accounts       []Account `toml:"accounts"`
}

// MCPAttachmentsOn reports whether agents may save received attachments and attach files
// through "tamx mcp": true unless mcp_attachments = false.
func (c *Client) MCPAttachmentsOn() bool { return switchOn(c.MCPAttachments) }

// MCPRulesOn reports whether agents get the rules tool in "tamx mcp": true unless mcp_rules = false.
func (c *Client) MCPRulesOn() bool { return switchOn(c.MCPRules) }

// MCPMailHintOn reports whether "tamx mcp" tells agents in tool results how many new letters came
// in: true unless mcp_mail_hint = false.
func (c *Client) MCPMailHintOn() bool { return switchOn(c.MCPMailHint) }

// switchOn reads an optional switch that is on when absent.
func switchOn(v *bool) bool { return v == nil || *v }

// legacyAccountName is the account an old single-account config is read as.
const legacyAccountName = "default"

var accountNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// ValidateAccountName checks an account name.
func ValidateAccountName(name string) error {
	if !accountNamePattern.MatchString(name) {
		return fmt.Errorf("account name %q: want ^[a-z0-9][a-z0-9_-]{0,31}$", name)
	}
	return nil
}

// Account returns the account with the given name; an empty name means the default account.
func (c *Client) Account(name string) (Account, error) {
	if len(c.Accounts) == 0 {
		return Account{}, ErrNotConfigured
	}
	if name == "" {
		name = c.DefaultAccount
	}
	if name == "" {
		return c.Accounts[0], nil
	}
	names := make([]string, len(c.Accounts))
	for i, a := range c.Accounts {
		if a.Name == name {
			return a, nil
		}
		names[i] = a.Name
	}
	return Account{}, fmt.Errorf("no account %q (configured: %s)", name, strings.Join(names, ", "))
}

// TeamOwner returns the name of an account other than except that uses team, or "" if none does.
// Letter numbers carry only the team, so two accounts of one team cannot be told apart.
func (c *Client) TeamOwner(team, except string) string {
	if team == "" {
		return ""
	}
	for _, a := range c.Accounts {
		if a.Name != except && a.Team == team {
			return a.Name
		}
	}
	return ""
}

// file is the on-disk layout, including the legacy top-level server_url and token.
type file struct {
	Client
	ServerURL string `toml:"server_url"`
	Token     string `toml:"token"`
}

// Path returns the config file location: $TAMX_CONFIG if set, otherwise
// <os.UserConfigDir()>/tamx/config.toml.
func Path() (string, error) {
	if p := os.Getenv(envConfigPath); p != "" {
		return p, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("locate user config dir: %w", err)
	}
	return filepath.Join(base, configDirName, configFileName), nil
}

// Read reads the config at path as written: no ~ expansion and no defaults, except that an old
// single-account file (top-level server_url and token) is returned as one account "default".
// A missing file yields ErrNotConfigured; unknown keys are an error.
func Read(path string) (Client, error) {
	var f file
	md, err := toml.DecodeFile(path, &f)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Client{}, ErrNotConfigured
		}
		return Client{}, fmt.Errorf("read config %s: %w", path, err)
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		keys := make([]string, len(undecoded))
		for i, k := range undecoded {
			keys[i] = k.String()
		}
		return Client{}, fmt.Errorf("config %s: unknown key %s", path, strings.Join(keys, ", "))
	}
	c := f.Client
	if f.ServerURL != "" || f.Token != "" {
		if len(c.Accounts) > 0 {
			return Client{}, fmt.Errorf("config %s has both top-level server_url/token and [[accounts]]: move them into an account", path)
		}
		c.Accounts = []Account{{Name: legacyAccountName, ServerURL: f.ServerURL, Token: f.Token}}
	}
	if err := c.validate(); err != nil {
		return Client{}, fmt.Errorf("config %s: %w", path, err)
	}
	return c, nil
}

func (c *Client) validate() error {
	seen := make(map[string]bool, len(c.Accounts))
	teamOf := make(map[string]string, len(c.Accounts))
	for _, a := range c.Accounts {
		if err := ValidateAccountName(a.Name); err != nil {
			return err
		}
		if a.Team != "" {
			if err := model.ValidateName(a.Team); err != nil {
				return fmt.Errorf("account %q team: %w", a.Name, err)
			}
			if other, ok := teamOf[a.Team]; ok {
				return fmt.Errorf("accounts %s and %s both use team %s; tamx can't tell their letters apart", other, a.Name, a.Team)
			}
			teamOf[a.Team] = a.Name
		}
		if seen[a.Name] {
			return fmt.Errorf("duplicate account %q", a.Name)
		}
		seen[a.Name] = true
	}
	if c.DefaultAccount != "" && !seen[c.DefaultAccount] {
		return fmt.Errorf("default_account %q is not among the accounts", c.DefaultAccount)
	}
	return nil
}

// Load reads the config at path for use: the default account defaults to the first one, an empty
// InboxDir becomes the default inbox (see DefaultInboxDir), a leading ~ in InboxDir, AllowedDirs and
// the accounts' CAFile is expanded to the home directory, and an empty Machine becomes the short host name.
func Load(path string) (Client, error) {
	c, err := Read(path)
	if err != nil {
		return Client{}, err
	}
	if c.DefaultAccount == "" && len(c.Accounts) > 0 {
		c.DefaultAccount = c.Accounts[0].Name
	}
	inbox, err := resolveInboxDir(c.InboxDir)
	if err != nil {
		return Client{}, err
	}
	c.InboxDir = inbox
	dirs := make([]string, 0, len(c.AllowedDirs))
	for _, d := range c.AllowedDirs {
		expanded, err := expandHome(d)
		if err != nil {
			return Client{}, err
		}
		dirs = append(dirs, expanded)
	}
	c.AllowedDirs = dirs
	accs, err := expandCAFiles(c.Accounts)
	if err != nil {
		return Client{}, err
	}
	c.Accounts = accs
	if c.Machine == "" {
		m, err := DefaultMachine()
		if err != nil {
			return Client{}, fmt.Errorf("machine is not set and %w", err)
		}
		c.Machine = m
	}
	return c, nil
}

// expandCAFiles returns a copy of accs with a leading ~ in CAFile expanded.
func expandCAFiles(accs []Account) ([]Account, error) {
	if len(accs) == 0 {
		return accs, nil
	}
	out := make([]Account, len(accs))
	for i, a := range accs {
		ca, err := expandHome(a.CAFile)
		if err != nil {
			return nil, fmt.Errorf("account %q ca_file: %w", a.Name, err)
		}
		a.CAFile = ca
		out[i] = a
	}
	return out, nil
}

// DefaultMachine is the machine segment used when the config sets none: the short host name.
func DefaultMachine() (string, error) {
	host, err := os.Hostname()
	if err != nil {
		return "", fmt.Errorf("the host name is unknown: %w", err)
	}
	return shortHost(host), nil
}

// maxMachineLen is the longest machine segment an endpoint allows.
const maxMachineLen = 32

// shortHost returns the host name up to its first dot as an endpoint segment, capped at maxMachineLen.
func shortHost(host string) string {
	short, _, _ := strings.Cut(host, ".")
	short = model.EndpointPart(short)
	if len(short) > maxMachineLen {
		short = short[:maxMachineLen]
	}
	return short
}

// Save writes c to path atomically: it creates the parent directory (0700),
// writes a temp file (0600) in the same directory, and renames it over path.
// Paths are stored as given, without ~ expansion. An invalid config is not saved.
func Save(path string, c Client) error {
	if err := c.validate(); err != nil {
		return fmt.Errorf("refusing to save config: %w", err)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, configDirPerm); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, tempFilePattern)
	if err != nil {
		return fmt.Errorf("create temp config: %w", err)
	}
	tmpName := tmp.Name()
	if err := writeTemp(tmp, c); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("replace config %s: %w", path, err)
	}
	return nil
}

func writeTemp(f *os.File, c Client) error {
	if err := f.Chmod(configFilePerm); err != nil {
		_ = f.Close()
		return fmt.Errorf("chmod temp config: %w", err)
	}
	if err := toml.NewEncoder(f).Encode(c); err != nil {
		_ = f.Close()
		return fmt.Errorf("encode config: %w", err)
	}
	// The rename must never put a config in place that is not on disk yet.
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("sync temp config: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close temp config: %w", err)
	}
	return nil
}

// resolveInboxDir expands a configured inbox_dir, or picks the default when it is empty.
func resolveInboxDir(configured string) (string, error) {
	if configured != "" {
		return expandHome(configured)
	}
	legacy, err := expandHome(legacyInboxDir)
	if err != nil {
		return "", err
	}
	if fi, err := os.Stat(legacy); err == nil && fi.IsDir() {
		return legacy, nil
	}
	return DefaultInboxDir()
}

// DefaultInboxDir is where letters are saved when inbox_dir is not set: <data dir>/tamx/inbox,
// with the data dir $XDG_DATA_HOME or ~/.local/share, and %LocalAppData% on Windows. The path is
// under the home directory and has no spaces, so agents read it without quoting trouble or macOS
// privacy prompts. An older ~/tamx/inbox that already exists is kept instead (see Load).
func DefaultInboxDir() (string, error) { return dataDir(inboxSubdir) }

// DraftsDir is where "tamx tui" keeps unfinished letters: <data dir>/tamx/drafts, with the data
// dir of DefaultInboxDir. inbox_dir does not move it.
func DraftsDir() (string, error) { return dataDir(draftsSubdir) }

// dataDir is the folder sub of tamx's data in the user's local data dir.
func dataDir(sub string) (string, error) {
	env, fallback := envXDGDataHome, filepath.Join(".local", "share")
	if runtime.GOOS == "windows" {
		env, fallback = envLocalAppData, filepath.Join("AppData", "Local")
	}
	if base := os.Getenv(env); filepath.IsAbs(base) {
		return filepath.Join(base, configDirName, sub), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home dir: %w", err)
	}
	return filepath.Join(home, fallback, configDirName, sub), nil
}

// ExpandHome replaces a leading "~" or "~/" in p with the user's home directory, as Load does.
func ExpandHome(p string) (string, error) { return expandHome(p) }

// expandHome replaces a leading "~" or "~/" with the user's home directory.
func expandHome(p string) (string, error) {
	if p != homeTilde && !strings.HasPrefix(p, homePrefix) {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home dir: %w", err)
	}
	if p == homeTilde {
		return home, nil
	}
	return filepath.Join(home, p[len(homePrefix):]), nil
}
