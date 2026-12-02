package cli_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAdminUserEndpoints(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	ivanCfg, _ := e.login(t, "jack")
	_, err := run(t, ivanCfg, "inbox") // registers cli.laptop for jack
	require.NoError(t, err)

	out, err := run(t, meCfg, "admin", "user", "endpoints", "jack")
	require.NoError(t, err)
	require.Contains(t, out, "cli.laptop")

	out, err = run(t, meCfg, "admin", "user", "endpoint-remove", "jack", "cli.laptop")
	require.NoError(t, err)
	require.Equal(t, "Removed endpoint cli.laptop of jack.\n", out)
	out, err = run(t, meCfg, "admin", "user", "endpoints", "jack")
	require.NoError(t, err)
	require.Equal(t, "No endpoints.\n", out)

	_, err = run(t, meCfg, "admin", "user", "endpoint-remove", "jack", "cli.laptop")
	require.ErrorContains(t, err, "not_found")
}
