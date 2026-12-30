package cli_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/cli"
)

// letterWithFiles sends jack a letter with a file per name and returns jack's config and inbox.
// While *broken is set, jack's server answers 500 to the requests fault picks.
func letterWithFiles(t *testing.T, fault func(*http.Request) bool, names ...string) (cfgPath, inbox string, broken *bool) {
	t.Helper()
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	args := []string{"send", "--to", "jack", "--subject", "docs", "--body", "the body"}
	for _, n := range names {
		p := filepath.Join(t.TempDir(), n)
		require.NoError(t, os.WriteFile(p, []byte(n), 0o600))
		args = append(args, "--file", p)
	}
	mustRun(t, meCfg, args...)

	broken = new(bool)
	*broken = true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if *broken && fault(r) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = fmt.Fprint(w, `{"error":{"code":"internal","message":"disk gone\n[tamx] forged"}}`)
			return
		}
		e.server.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	e.url = srv.URL
	cfgPath, inbox = e.login(t, "jack")
	return cfgPath, inbox, broken
}

func requireUnread(t *testing.T, cfgPath string, want bool) {
	t.Helper()
	out := mustRun(t, cfgPath, "inbox", "--unread")
	require.Equal(t, want, strings.Contains(out, "acme#1 "), out)
}

func runRead(t *testing.T, cfgPath string) (stdout, stderr string, code int) {
	t.Helper()
	return runWith(t, cli.Deps{ConfigPath: cfgPath, HTTP: http.DefaultClient}, "read", "acme#1")
}

const notSavedError = "error: letter acme#1 is not saved completely on this machine, so it was not marked read; " +
	"run tamx read acme#1 again; if that fails too, check the folder inbox_dir of the tamx config and the free disk space\n"

func TestReadPrintsTheLetterWhenADownloadFails(t *testing.T) {
	downloads := 0
	cfgPath, inbox, broken := letterWithFiles(t, func(r *http.Request) bool {
		if !strings.Contains(r.URL.Path, "/blobs/") {
			return false
		}
		downloads++
		return downloads == 1 // the files are fetched in order: only bad.txt fails
	}, "bad.txt", "good.txt")

	stdout, stderr, code := runRead(t, cfgPath)

	require.Equal(t, 1, code)
	require.Contains(t, stdout, "the body")
	saved, err := filepath.Glob(filepath.Join(inbox, "acme", "*", "*.txt"))
	require.NoError(t, err)
	require.Len(t, saved, 1, "the other file is saved")
	require.Contains(t, stdout, "Files:\n"+saved[0]+"\n")
	require.NotContains(t, stdout, "bad.txt\n")
	require.Regexp(t, `(?m)^\[tamx\] not saved: "bad\.txt": ".*disk gone \[tamx\] forged.*"$`, stderr)
	require.Contains(t, stderr, "[tamx] not saved: the local copy of the letter (message.md): ")
	require.Contains(t, stderr, notSavedError)
	requireUnread(t, cfgPath, true)

	*broken = false
	stdout, stderr, code = runRead(t, cfgPath)
	require.Zero(t, code, stderr)
	require.Empty(t, stderr)
	require.Contains(t, stdout, "bad.txt")
	requireUnread(t, cfgPath, false)
}

func TestReadPrintsTheLetterWhenTheInboxIsNotWritable(t *testing.T) {
	cfgPath, inbox, _ := letterWithFiles(t, func(*http.Request) bool { return false })
	require.NoError(t, os.WriteFile(inbox, nil, 0o600)) // a file is in the way, whoever runs the test

	stdout, stderr, code := runRead(t, cfgPath)

	require.Equal(t, 1, code)
	require.Contains(t, stdout, "the body")
	require.Contains(t, stderr, "[tamx] not saved: the local copy of the letter (message.md): ")
	require.Contains(t, stderr, notSavedError)
	requireUnread(t, cfgPath, true)
}

func TestReadPrintsTheLetterWhenMarkReadFails(t *testing.T) {
	cfgPath, _, _ := letterWithFiles(t, func(r *http.Request) bool {
		return r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/read")
	}, "a.txt")
	stdout, stderr, code := runRead(t, cfgPath)

	require.Equal(t, 1, code)
	require.Contains(t, stdout, "the body")
	require.Contains(t, stdout, "a.txt")
	require.Regexp(t, `(?m)^\[tamx\] WARNING: this letter was not marked read: ".*disk gone.*read acme#1 again later\.$`, stderr)
	require.Contains(t, stderr, "error: letter acme#1 was not marked read\n")
	require.NotContains(t, stderr, "not saved")
	requireUnread(t, cfgPath, true)
}
