// Package config reads and writes the tamx client configuration file.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/shidoh/tamx/internal/model"
)

const (
	envConfigPath   = "TAMX_CONFIG"
	configDirName   = "tamx"
	configFileName  = "config.toml"
	defaultInboxDir = "~/tamx/inbox"
	configDirPerm   = 0o700
	configFilePerm  = 0o600
	tempFilePattern = "config-*.toml.tmp"
	homePrefix      = "~/"
	homeTilde       = "~"
)

// ErrNotConfigured is returned by Load when the config file does not exist.
var ErrNotConfigured = errors.New(`tamx client is not configured: run "tamx login" first`)

// Client is the tamx client configuration. Machine names this computer in endpoints
// ("<harness>.<machine>"); empty means the short host name.
type Client struct {
	ServerURL   string   `toml:"server_url"`
	Token       string   `toml:"token"`
	InboxDir    string   `toml:"inbox_dir"`
	AllowedDirs []string `toml:"allowed_dirs"`
	Machine     string   `toml:"machine,omitempty"`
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

// Load reads the config at path. A missing file yields ErrNotConfigured.
// An empty InboxDir becomes the default inbox, and a leading ~ in InboxDir
// and AllowedDirs is expanded to the home directory.
func Load(path string) (Client, error) {
	var c Client
	if _, err := toml.DecodeFile(path, &c); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Client{}, ErrNotConfigured
		}
		return Client{}, fmt.Errorf("read config %s: %w", path, err)
	}
	if c.InboxDir == "" {
		c.InboxDir = defaultInboxDir
	}
	inbox, err := expandHome(c.InboxDir)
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
	if c.Machine == "" {
		host, err := os.Hostname()
		if err != nil {
			return Client{}, fmt.Errorf("machine is not set and the host name is unknown: %w", err)
		}
		c.Machine = shortHost(host)
	}
	return c, nil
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
// Paths are stored as given, without ~ expansion.
func Save(path string, c Client) error {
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
	if err := f.Close(); err != nil {
		return fmt.Errorf("close temp config: %w", err)
	}
	return nil
}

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
