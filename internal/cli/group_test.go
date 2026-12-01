package cli_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func mustRun(t *testing.T, cfgPath string, args ...string) string {
	t.Helper()
	out, err := run(t, cfgPath, args...)
	require.NoError(t, err, "tamx %v", args)
	return out
}

func TestAdminUsersAndAudit(t *testing.T) {
	e := newEnv(t)
	adminCfg, _ := e.login(t, "me")
	ivanCfg, _ := e.login(t, "ivan")
	mustRun(t, ivanCfg, "inbox") // ivan gets an endpoint

	require.Equal(t, "Disabled ivan.\n", mustRun(t, adminCfg, "admin", "user", "disable", "ivan"))
	_, err := run(t, ivanCfg, "inbox")
	require.ErrorContains(t, err, "unauthorized")

	list := mustRun(t, adminCfg, "admin", "user", "list")
	require.Contains(t, list, "ivan [disabled] endpoints: cli.laptop (")
	require.Contains(t, list, "me [admin] endpoints: cli.laptop (")

	require.Equal(t, "Enabled ivan.\n", mustRun(t, adminCfg, "admin", "user", "enable", "ivan"))
	require.Equal(t, "ivan is now an administrator.\n", mustRun(t, adminCfg, "admin", "user", "admin", "ivan"))
	require.Equal(t, "ivan is no longer an administrator.\n", mustRun(t, adminCfg, "admin", "user", "unadmin", "ivan"))
	_, err = run(t, adminCfg, "admin", "user", "unadmin", "me")
	require.ErrorContains(t, err, "conflict")

	audit := mustRun(t, adminCfg, "admin", "audit", "--limit", "2")
	lines := strings.Split(strings.TrimSpace(audit), "\n")
	require.Len(t, lines, 2)
	require.Contains(t, lines[0], " me user.unadmin ivan")
	require.Contains(t, lines[1], " me user.admin ivan")
}

func TestGroupCommands(t *testing.T) {
	e := newEnv(t)
	adminCfg, _ := e.login(t, "me")
	ivanCfg, _ := e.login(t, "ivan")
	mustRun(t, adminCfg, "admin", "group", "add", "backend")
	mustRun(t, adminCfg, "admin", "group", "add", "ops")
	require.Equal(t, "ivan now manages backend.\n", mustRun(t, adminCfg, "admin", "group", "manager", "add", "backend", "ivan"))
	require.Equal(t, "Group ops is open.\n", mustRun(t, adminCfg, "admin", "group", "open", "ops"))

	require.Equal(t, "Added me to backend.\n", mustRun(t, ivanCfg, "group", "add", "backend", "me"))
	_, err := run(t, ivanCfg, "group", "add", "ops", "me")
	require.ErrorContains(t, err, "forbidden")
	require.Equal(t, "Joined ops.\n", mustRun(t, ivanCfg, "group", "join", "ops"))

	require.Equal(t,
		"backend managers: ivan; members: 1; you: manager\n"+
			"ops [open] managers: -; members: 1; you: member\n",
		mustRun(t, ivanCfg, "group", "list"))
	require.Equal(t, "Left ops.\n", mustRun(t, ivanCfg, "group", "leave", "ops"))
	require.Equal(t, "Removed me from backend.\n", mustRun(t, ivanCfg, "group", "remove", "backend", "me"))

	require.Equal(t, "Group ops is closed.\n", mustRun(t, adminCfg, "admin", "group", "close", "ops"))
	_, err = run(t, ivanCfg, "group", "join", "ops")
	require.ErrorContains(t, err, "forbidden")
	require.Equal(t, "ivan no longer manages backend.\n", mustRun(t, adminCfg, "admin", "group", "manager", "remove", "backend", "ivan"))
	require.Equal(t, "Group ops deleted.\n", mustRun(t, adminCfg, "admin", "group", "delete", "ops"))
	require.Contains(t, mustRun(t, ivanCfg, "directory"), "Groups: backend ()")
	require.Equal(t, "backend managers: -; members: 0; you: -\n", mustRun(t, ivanCfg, "group", "list"))
}
