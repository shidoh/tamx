//go:build e2e

// Package e2e drives the real tamx binary the way users and agents do.
package e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
)

var binPath string

func TestMain(m *testing.M) {
	os.Exit(run(m))
}

func run(m *testing.M) int {
	dir, err := os.MkdirTemp("", "tamx-e2e-bin")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(dir)
	binPath = filepath.Join(dir, "tamx")
	build := exec.Command("go", "build", "-o", binPath, "./cmd/tamx")
	build.Dir = ".."
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build failed: %v\n%s", err, out)
		return 1
	}
	return m.Run()
}

// user is one team member with an isolated client config and inbox.
type user struct {
	name, config, inbox string
}

// tamx runs the CLI as the user (config chosen through TAMX_CONFIG).
func (u user) tamx(t *testing.T, args ...string) string {
	t.Helper()
	return runTamx(t, []string{"TAMX_CONFIG=" + u.config}, args...)
}

func runTamx(t *testing.T, env []string, args ...string) string {
	t.Helper()
	cmd := exec.Command(binPath, args...)
	cmd.Env = append(os.Environ(), env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	require.NoError(t, cmd.Run(), "tamx %v: %s", args, stderr.String())
	return strings.TrimSpace(stdout.String())
}

func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	return l.Addr().String()
}

// startServer initialises and runs a server of team acme; returns its URL and the admin token.
func startServer(t *testing.T, adminName string) (url, adminToken string) {
	t.Helper()
	return startTeamServer(t, adminName, "acme")
}

// startTeamServer initialises and runs a server of the team; returns its URL and the admin token.
func startTeamServer(t *testing.T, adminName, team string) (url, adminToken string) {
	t.Helper()
	dir := t.TempDir()
	addr := freeAddr(t)
	cfg := filepath.Join(dir, "server.toml")
	body := fmt.Sprintf("listen = %q\ndata_dir = %q\nteam = %q\n", addr, filepath.Join(dir, "data"), team)
	require.NoError(t, os.WriteFile(cfg, []byte(body), 0o600))

	adminToken = runTamx(t, nil, "init", "--config", cfg, "--admin", adminName)

	srv := exec.Command(binPath, "serve", "--config", cfg)
	var log bytes.Buffer
	srv.Stdout, srv.Stderr = &log, &log
	require.NoError(t, srv.Start())
	exited := make(chan struct{})
	go func() { _ = srv.Wait(); close(exited) }()
	t.Cleanup(func() { _ = srv.Process.Kill(); <-exited })

	url = "http://" + addr
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-exited:
			t.Fatalf("server exited early:\n%s", log.String())
		default:
		}
		req, _ := http.NewRequest(http.MethodGet, url+"/api/v1/version", nil)
		req.Header.Set("X-Tamx-Api", "1")
		if resp, err := http.DefaultClient.Do(req); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return url, adminToken
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("server did not answer in 10s:\n%s", log.String())
	return "", ""
}

func newUser(t *testing.T, name string) user {
	t.Helper()
	dir := t.TempDir()
	return user{name: name, config: filepath.Join(dir, "config.toml"), inbox: filepath.Join(dir, "inbox")}
}

func (u user) login(t *testing.T, url, token string) {
	t.Helper()
	out := u.tamx(t, "login", "--server", url, "--token", token, "--inbox-dir", u.inbox)
	require.Contains(t, out, "Logged in as "+u.name)
}

// session is an MCP client connected to `tamx mcp` for one user.
type session struct {
	t *testing.T
	s *mcp.ClientSession
}

func (u user) mcpSession(t *testing.T, repo string) *session {
	t.Helper()
	return u.mcpSessionWithConfig(t, repo, u.config)
}

// mcpSessionWithConfig starts `tamx mcp` for the user with another client config (e.g. another machine).
func (u user) mcpSessionWithConfig(t *testing.T, repo, config string) *session {
	t.Helper()
	cmd := exec.Command(binPath, "mcp", "--repo", repo, "--client", "e2e")
	cmd.Env = append(os.Environ(), "TAMX_CONFIG="+config)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "e2e", Version: "1"}, nil).
		Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = cs.Close() })
	return &session{t: t, s: cs}
}

// call invokes a tool, asserts it did not fail, and returns its text.
func (s *session) call(name string, args map[string]any) string {
	s.t.Helper()
	argBytes, err := json.Marshal(args)
	require.NoError(s.t, err)
	require.Less(s.t, len(argBytes), 4096, "arguments of %s must stay small", name)
	res, err := s.s.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	require.NoError(s.t, err)
	var sb strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			sb.WriteString(tc.Text)
		}
	}
	require.False(s.t, res.IsError, "%s failed: %s", name, sb.String())
	return sb.String()
}

var idRe = regexp.MustCompile(`[a-z0-9._-]+#\d+`)

// firstID returns the first letter number "<team>#<id>" in text.
func firstID(t *testing.T, text string) string {
	t.Helper()
	ref := idRe.FindString(text)
	require.NotEmpty(t, ref, "no <team>#<id> in %q", text)
	return ref
}

func TestAcceptance(t *testing.T) {
	url, adminToken := startServer(t, "a")

	users := map[string]user{}
	for _, n := range []string{"a", "b", "c", "d"} {
		users[n] = newUser(t, n)
	}
	a, b, c, d := users["a"], users["b"], users["c"], users["d"]

	// a logs in with the admin token and sets up the team.
	a.login(t, url, adminToken)
	tokens := map[string]string{}
	for _, n := range []string{"b", "c", "d"} {
		tokens[n] = a.tamx(t, "admin", "user", "add", n)
		require.NotEmpty(t, tokens[n])
	}
	a.tamx(t, "admin", "group", "add", "team3")
	for _, n := range []string{"b", "c", "d"} {
		a.tamx(t, "admin", "group", "member", "add", "team3", n)
		users[n].login(t, url, tokens[n])
	}

	// b files letters from a into corp/billing.
	b.tamx(t, "rules", "add", "--from", "a", "--folder", "corp/billing")

	// a's repository with a 150 KiB document.
	repo := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(repo, ".git"), 0o755))
	doc := bytes.Repeat([]byte("# spec line of the big document\n"), 150*1024/32)
	require.NoError(t, os.WriteFile(filepath.Join(repo, "spec.md"), doc, 0o600))
	wantSum := sha256.Sum256(doc)

	sa, sb := a.mcpSession(t, repo), b.mcpSession(t, t.TempDir())

	// (1) a sends a request with the document by relative path.
	sent := sa.call("send", map[string]any{
		"to": []string{"b"}, "subject": "Review spec", "body": "Please review.",
		"kind": "request", "files": []string{"spec.md"},
	})
	require.Contains(t, sent, "1 file(s)")
	sentID := firstID(t, sent)

	// (2) b sees it in corp/billing, not in Inbox.
	require.Contains(t, sb.call("inbox", map[string]any{"folder": "corp/billing"}), "Review spec")
	require.Equal(t, "No messages.", sb.call("inbox", map[string]any{}))

	// (3) b reads it: file identical, result text small.
	letter := sb.call("read", map[string]any{"id": sentID})
	require.Less(t, len(letter), 2048)
	require.Contains(t, letter, "[tamx] Message from a")
	var saved string
	for _, line := range strings.Split(letter, "\n") {
		if strings.HasSuffix(line, "spec.md") {
			saved = strings.TrimSpace(line)
		}
	}
	require.NotEmpty(t, saved, "no saved path in %q", letter)
	require.True(t, filepath.IsAbs(saved))
	got, err := os.ReadFile(saved)
	require.NoError(t, err)
	require.Equal(t, wantSum, sha256.Sum256(got))

	// (4) b replies; a no longer awaits an answer.
	require.Contains(t, sa.call("inbox", map[string]any{"folder": "Sent", "awaiting": true}), "Review spec",
		"before the reply the request must be awaiting")
	require.Contains(t, sb.call("inbox", map[string]any{"owed": true}), "Review spec",
		"b owes the answer, though b's rule filed the request out of Inbox")
	require.Contains(t, b.tamx(t, "owed"), "Review spec")
	sb.call("reply", map[string]any{"id": sentID, "body": "Looks good."})
	require.Equal(t, "No messages.", sb.call("inbox", map[string]any{"owed": true}))
	require.Equal(t, "No messages.", sa.call("inbox", map[string]any{"awaiting": true}))
	require.Equal(t, "No messages.", sa.call("inbox", map[string]any{"folder": "Sent", "awaiting": true}))

	// (5) a informs the group: b, c, d each get one new letter; a awaits nothing.
	sa.call("send", map[string]any{"to": []string{"team3"}, "subject": "Release notes", "body": "FYI", "kind": "info"})
	for _, u := range []user{c, d} {
		out := u.tamx(t, "inbox")
		require.Equal(t, 1, strings.Count(out, "Release notes"), "%s inbox: %s", u.name, out)
	}
	// b's rule files everything from a into corp/billing.
	require.Equal(t, 1, strings.Count(b.tamx(t, "inbox", "--folder", "corp/billing"), "Release notes"))
	require.Equal(t, "No messages.", sa.call("inbox", map[string]any{"awaiting": true}))
	require.NotContains(t, a.tamx(t, "inbox"), "Release notes", "sender gets no copy")
}

// onMachine writes a copy of the user's client config with machine set and returns its path.
func (u user) onMachine(t *testing.T, machine string) string {
	t.Helper()
	raw, err := os.ReadFile(u.config)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "config.toml")
	require.NoError(t, os.WriteFile(path, append([]byte(fmt.Sprintf("machine = %q\n", machine)), raw...), 0o600))
	return path
}

func TestEndpointsAndLettersToSelf(t *testing.T) {
	url, adminToken := startServer(t, "a")
	a := newUser(t, "a")
	a.login(t, url, adminToken)

	m1 := a.mcpSessionWithConfig(t, t.TempDir(), a.onMachine(t, "m1"))
	m2 := a.mcpSessionWithConfig(t, t.TempDir(), a.onMachine(t, "m2"))
	require.Contains(t, m1.call("directory", map[string]any{}), "a (e2e.m1, e2e.m2)")

	m1.call("send", map[string]any{"to": []string{"a+e2e.m2"}, "subject": "Note to m2", "body": "remember"})
	require.Contains(t, m2.call("inbox", map[string]any{}), "Note to m2")
	require.Equal(t, "No messages.", m1.call("inbox", map[string]any{}))
	require.Contains(t, m1.call("inbox", map[string]any{"all": true}), "Note to m2")

	// m2 answers: the reply comes back to m1 only
	note := firstID(t, m2.call("inbox", map[string]any{}))
	m2.call("reply", map[string]any{"id": note, "body": "done"})
	require.Contains(t, m1.call("inbox", map[string]any{}), "Re: Note to m2")
	require.NotContains(t, m2.call("inbox", map[string]any{}), "Re: Note to m2")
}

func TestTwoServersOneClient(t *testing.T) {
	workURL, workAdmin := startTeamServer(t, "a", "acme")
	homeURL, homeAdmin := startTeamServer(t, "a", "fam")

	// a has an account on each server; b is on the home server only.
	a := newUser(t, "a")
	require.Contains(t, a.tamx(t, "login", "--server", workURL, "--token", workAdmin, "--account", "work", "--inbox-dir", a.inbox), "Logged in as a@acme")
	require.Contains(t, a.tamx(t, "login", "--server", homeURL, "--token", homeAdmin, "--account", "home"), "Logged in as a@fam")
	b := newUser(t, "b")
	b.login(t, homeURL, a.tamx(t, "--account", "home", "admin", "user", "add", "b"))

	sa := a.mcpSession(t, t.TempDir())
	sb := b.mcpSession(t, t.TempDir())
	dir := sa.call("directory", map[string]any{})
	require.Contains(t, dir, "Account work (acme):\nUsers:\n  a (")
	require.Contains(t, dir, "Account home (fam):\nUsers:\n  a (")

	sent := sa.call("send", map[string]any{"to": []string{"b@fam"}, "subject": "Across servers", "body": "hi"})
	require.Contains(t, sent, "Sent fam#")
	got := sb.call("inbox", map[string]any{})
	require.Contains(t, got, "Across servers")
	sb.call("reply", map[string]any{"id": firstID(t, got), "body": "hello back"})

	inbox := sa.call("inbox", map[string]any{})
	ref := firstID(t, inbox)
	require.True(t, strings.HasPrefix(ref, "fam#"), inbox)
	require.Contains(t, sa.call("read", map[string]any{"id": ref}), "hello back")
	saved, err := filepath.Glob(filepath.Join(a.inbox, "fam", "*", "message.md"))
	require.NoError(t, err)
	require.Len(t, saved, 1)
	require.Contains(t, a.tamx(t, "inbox", "--account", "work"), "No messages.")
}

func TestManagersAndOpenGroups(t *testing.T) {
	url, adminToken := startServer(t, "a")
	a, b, c := newUser(t, "a"), newUser(t, "b"), newUser(t, "c")
	a.login(t, url, adminToken)
	b.login(t, url, a.tamx(t, "admin", "user", "add", "b"))
	c.login(t, url, a.tamx(t, "admin", "user", "add", "c"))

	a.tamx(t, "admin", "group", "add", "backend")
	a.tamx(t, "admin", "group", "manager", "add", "backend", "b")
	a.tamx(t, "admin", "group", "add", "lunch")
	a.tamx(t, "admin", "group", "open", "lunch")

	// the manager b adds c to his group; c joins the open group himself
	require.Equal(t, "Added c to backend.", b.tamx(t, "group", "add", "backend", "c"))
	require.Equal(t, "Joined lunch.", c.tamx(t, "group", "join", "lunch"))
	require.Equal(t, "backend [closed] managers: b; members: 1; you: member\nlunch [open] managers: -; members: 1; you: member",
		c.tamx(t, "group", "list"))

	sc := c.mcpSession(t, t.TempDir())
	require.Contains(t, sc.call("directory", map[string]any{}), "Groups:\n  backend (closed; managers: b): c\n  lunch (open): c")

	a.tamx(t, "send", "--to", "backend", "--subject", "Standup", "--body", "at 10")
	require.Contains(t, c.tamx(t, "inbox"), "Standup")

	audit := a.tamx(t, "admin", "audit", "--limit", "3")
	require.Contains(t, audit, " c group.member.add lunch/c")
	require.Contains(t, audit, " b group.member.add backend/c")
}
