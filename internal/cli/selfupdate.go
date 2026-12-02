package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/semver"
	"github.com/shidoh/tamx/internal/update"
)

// probeTimeout bounds running the downloaded binary's `version` before it is installed.
const probeTimeout = 10 * time.Second

// withRecorder makes the API clients remember the servers' versions for the update notice.
func withRecorder(d Deps) Deps {
	if d.updates != nil {
		return d
	}
	hc := &http.Client{}
	if d.HTTP != nil {
		cp := *d.HTTP
		hc = &cp
	}
	d.updates = update.NewRecorder(hc.Transport)
	hc.Transport = d.updates
	d.HTTP = hc
	return d
}

// noticeSkipped lists commands after which the update notice is not printed: they do not
// talk to a mail server as a client, or report versions themselves.
var noticeSkipped = map[string]bool{"self-update": true, "version": true, "serve": true, "mcp": true}

// printNotice tells the user, once and on stderr, that a server runs a newer tamx.
func printNotice(d Deps, cmd *cobra.Command) {
	if cmd == nil || noticeSkipped[cmd.Name()] {
		return
	}
	if n := d.updates.Notice(Version, d.executable()); n != "" {
		fmt.Fprintln(d.Stderr, n)
	}
}

// executable is the binary to update with symlinks resolved, or "" if unknown.
func (d Deps) executable() string {
	if d.Executable != "" {
		return d.Executable
	}
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		return real
	}
	return exe
}

type selfUpdateOpts struct {
	check, allowHTTP, force bool
}

func newSelfUpdateCmd(deps Deps) *cobra.Command {
	var o selfUpdateOpts
	cmd := &cobra.Command{
		Use:   "self-update",
		Short: "Replace this tamx with the version your server hands out",
		Long: "Downloads the tamx binary for this platform from the server of the account (--account),\n" +
			"checks its size and SHA-256, and puts it in place of the running one. Agents keep the old\n" +
			"version until you restart them. A tamx installed by Homebrew or Scoop is updated with them.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return selfUpdate(cmd, deps, o) },
	}
	cmd.Flags().BoolVar(&o.check, "check", false, "only say whether a newer version is available")
	cmd.Flags().BoolVar(&o.force, "force", false, "replace a development build too")
	cmd.Flags().BoolVar(&o.allowHTTP, "allow-http", false,
		"update from a plain-HTTP server: anyone on the network path could replace the binary")
	return cmd
}

func selfUpdate(cmd *cobra.Command, deps Deps, o selfUpdateOpts) error {
	exe := deps.executable()
	if exe == "" {
		return errors.New("self-update: cannot find the running binary")
	}
	update.CleanOld(exe)
	how := update.ManagedBy(exe)
	if how != "" && !o.check {
		return fmt.Errorf("self-update: this tamx was installed by a package manager; update with `%s`", how)
	}
	if how == "" {
		how = "tamx self-update"
	}
	s, err := deps.open(clientTag)
	if err != nil {
		return err
	}
	c, acc, err := s.set.ForName(account(cmd))
	if err != nil {
		return err
	}
	if plainRemote(acc.ServerURL) && !o.allowHTTP && !o.check {
		return fmt.Errorf("self-update: %s is plain HTTP, so anyone on the network path could swap the binary; "+
			"use HTTPS, or pass --allow-http if you accept that", acc.ServerURL)
	}
	ctx, cancel := call(cmd)
	rel, err := c.ClientRelease(ctx)
	cancel()
	if err != nil {
		return fmt.Errorf("self-update: %w", err)
	}
	if !semver.Valid(Version) && !o.force && !o.check {
		return fmt.Errorf("self-update: this is a development build (%s); pass --force to replace it with %s", field(Version), rel.Version)
	}
	if newer, _ := semver.Compare(rel.Version, Version); newer <= 0 && semver.Valid(Version) {
		return printf(cmd, "tamx %s is up to date (the server hands out %s).\n", Version, rel.Version)
	}
	if o.check {
		return printf(cmd, "tamx %s is available, this is %s: run `%s`.\n", rel.Version, Version, how)
	}
	file, ok := platformFile(rel)
	if !ok {
		return fmt.Errorf("self-update: the server has no tamx %s for %s/%s", rel.Version, runtime.GOOS, runtime.GOARCH)
	}
	ctx, cancel = transfer(cmd)
	defer cancel()
	staged, err := update.Stage(exe, func(f *os.File) error { return c.DownloadClient(ctx, file, f) })
	if err != nil {
		return fmt.Errorf("self-update: %w", err)
	}
	if err := probe(cmd.Context(), staged, rel.Version); err != nil {
		_ = os.Remove(staged)
		return fmt.Errorf("self-update: %w", err)
	}
	if err := update.Replace(exe, staged); err != nil {
		return fmt.Errorf("self-update: %w", err)
	}
	return printf(cmd, "Updated tamx %s -> %s (%s).\nRestart your agents (Claude Code, Hermes, ...) so their `tamx mcp` runs the new version.\n",
		Version, rel.Version, exe)
}

func platformFile(rel api.ClientRelease) (api.ClientFile, bool) {
	for _, f := range rel.Files {
		if f.OS == runtime.GOOS && f.Arch == runtime.GOARCH {
			return f, true
		}
	}
	return api.ClientFile{}, false
}

// probe runs the staged binary's `version` and checks it is the version announced: a
// binary that does not start, or is not what the server said, is never installed.
func probe(ctx context.Context, path, want string) error {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, path, "version") //nolint:gosec // the binary was just checked against the announced SHA-256
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("the downloaded binary does not run: %w", err)
	}
	got := strings.TrimSpace(out.String())
	if c, ok := semver.Compare(got, want); !ok || c != 0 {
		return fmt.Errorf("the downloaded binary reports version %q, the server announced %s", firstLine(got), want)
	}
	return nil
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return field(s)
}
