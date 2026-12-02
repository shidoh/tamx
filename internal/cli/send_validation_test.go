package cli_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/server"
)

func TestSendValidation(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")

	_, err := run(t, meCfg, "send", "--to", "jack", "--subject", "s")
	require.ErrorContains(t, err, "body")
	_, err = run(t, meCfg, "send", "--to", "jack", "--subject", " ", "--body", "b")
	require.ErrorContains(t, err, "subject")

	// Mixed teams are reported first, before the body file is even read.
	_, err = run(t, meCfg, "send", "--to", "jack@acme,pete@other", "--subject", "s", "--body-file", "/nonexistent")
	require.ErrorContains(t, err, "recipients belong to different teams")

	// "--to 'a, b'" is trimmed.
	out, err := run(t, meCfg, "send", "--to", "jack, me", "--subject", "s", "--body", "b")
	require.NoError(t, err, out)

	// A file alone is a letter.
	f := filepath.Join(t.TempDir(), "a.txt")
	require.NoError(t, os.WriteFile(f, []byte("a"), 0o600))
	out, err = run(t, meCfg, "send", "--to", "jack", "--subject", "s", "--file", f)
	require.NoError(t, err, out)
}

func TestUploadTooLargeNamesAttachment(t *testing.T) {
	e := newEnv(t) // the test server's attachment limit is 1 MiB
	meCfg, _ := e.login(t, "me")
	f := filepath.Join(t.TempDir(), "big.bin")
	require.NoError(t, os.WriteFile(f, make([]byte, 2<<20), 0o600))
	_, err := run(t, meCfg, "send", "--to", "jack", "--subject", "s", "--body", "b", "--file", f)
	require.EqualError(t, err, "attachment big.bin is 2097152 bytes, limit 1048576")
}

func TestUploadOverStorageQuotaShowsServerMessage(t *testing.T) {
	e := newEnvWith(t, "acme", func(c *server.Config) { c.MaxUserStorage = 1 })
	meCfg, _ := e.login(t, "me")
	f := filepath.Join(t.TempDir(), "two.bin")
	require.NoError(t, os.WriteFile(f, []byte("ab"), 0o600))
	_, err := run(t, meCfg, "send", "--to", "jack", "--subject", "s", "--body", "b", "--file", f)
	require.ErrorContains(t, err, "storage quota exceeded: 0 B used of 1 B, this file needs 2 B; "+
		"an administrator can delete old letters for everyone or raise max_user_storage")
}
