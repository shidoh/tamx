package cli_test

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/cli"
	"github.com/shidoh/tamx/internal/server"
)

func stringsReader(s string) *strings.Reader { return strings.NewReader(s) }

// runBoth runs the CLI and returns stdout and stderr separately.
func runBoth(t *testing.T, cfgPath string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	var out, errb bytes.Buffer
	root := cli.NewRoot(hermetic(cli.Deps{Stdout: &out, Stderr: &errb, ConfigPath: cfgPath, HTTP: http.DefaultClient}))
	root.SetArgs(args)
	err = root.Execute()
	return out.String(), errb.String(), err
}

// initServer writes a server config with a fresh data dir, initialises it and returns the config path.
func initServer(t *testing.T) (cfgPath, dataDir string) {
	t.Helper()
	dir := t.TempDir()
	dataDir = filepath.Join(dir, "data")
	cfgPath = filepath.Join(dir, "server.toml")
	content := fmt.Sprintf("listen = \":0\"\ndata_dir = %q\nteam = \"acme\"\n", dataDir)
	require.NoError(t, os.WriteFile(cfgPath, []byte(content), 0o600))
	cfg, err := server.LoadConfig(cfgPath)
	require.NoError(t, err)
	_, err = server.Init(cfg, "root")
	require.NoError(t, err)
	return cfgPath, dataDir
}
