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
	jackCfg, _ := e.login(t, "jack")
	mustRun(t, jackCfg, "inbox") // jack gets an endpoint

	require.Equal(t, "Disabled jack.\n", mustRun(t, adminCfg, "admin", "user", "disable", "jack"))
	_, err := run(t, jackCfg, "inbox")
	require.ErrorContains(t, err, "unauthorized")

	list := mustRun(t, adminCfg, "admin", "user", "list")
	require.Contains(t, list, "jack [disabled] endpoints: cli.laptop (")
	require.Contains(t, list, "me [admin] endpoints: cli.laptop (")

	require.Equal(t, "Enabled jack.\n", mustRun(t, adminCfg, "admin", "user", "enable", "jack"))
	require.Equal(t, "jack is now an administrator.\n", mustRun(t, adminCfg, "admin", "user", "admin", "jack"))
	require.Equal(t, "jack is no longer an administrator.\n", mustRun(t, adminCfg, "admin", "user", "unadmin", "jack"))
	_, err = run(t, adminCfg, "admin", "user", "unadmin", "me")
	require.ErrorContains(t, err, "conflict")

	audit := mustRun(t, adminCfg, "admin", "audit", "--limit", "2")
	lines := strings.Split(strings.TrimSpace(audit), "\n")
	require.Len(t, lines, 2)
	require.Contains(t, lines[0], " me user.unadmin jack")
	require.Contains(t, lines[1], " me user.admin jack")
}

func TestGroupCommands(t *testing.T) {
	e := newEnv(t)
	adminCfg, _ := e.login(t, "me")
	jackCfg, _ := e.login(t, "jack")
	mustRun(t, adminCfg, "admin", "group", "add", "backend")
	mustRun(t, adminCfg, "admin", "group", "add", "ops")
	require.Equal(t, "jack now manages backend.\n", mustRun(t, adminCfg, "admin", "group", "manager", "add", "backend", "jack"))
	require.Equal(t, "Group ops is open.\n", mustRun(t, adminCfg, "admin", "group", "open", "ops"))
	require.Equal(t, "Group backend: only members write to it.\n", mustRun(t, adminCfg, "admin", "group", "post", "backend", "members"))
	_, err := run(t, adminCfg, "admin", "group", "post", "backend", "everyone")
	require.ErrorContains(t, err, "anyone, members or announce")

	require.Equal(t, "Added me to backend.\n", mustRun(t, jackCfg, "group", "add", "backend", "me"))
	_, err = run(t, jackCfg, "group", "add", "ops", "me")
	require.ErrorContains(t, err, "forbidden")
	require.Equal(t, "Joined ops.\n", mustRun(t, jackCfg, "group", "join", "ops"))

	require.Equal(t,
		"backend [closed; only members write] managers: jack; members: 1; you: manager\n"+
			"ops [open] managers: -; members: 1; you: member\n",
		mustRun(t, jackCfg, "group", "list"))
	require.Equal(t, "Left ops.\n", mustRun(t, jackCfg, "group", "leave", "ops"))
	require.Equal(t, "Removed me from backend.\n", mustRun(t, jackCfg, "group", "remove", "backend", "me"))

	require.Equal(t, "Group ops is closed.\n", mustRun(t, adminCfg, "admin", "group", "close", "ops"))
	_, err = run(t, jackCfg, "group", "join", "ops")
	require.ErrorContains(t, err, "forbidden")
	require.Equal(t, "jack no longer manages backend.\n", mustRun(t, adminCfg, "admin", "group", "manager", "remove", "backend", "jack"))
	require.Equal(t, "Group ops deleted.\n", mustRun(t, adminCfg, "admin", "group", "delete", "ops"))
	require.Contains(t, mustRun(t, jackCfg, "directory"), "  backend (closed; only members write): no members")
	require.Equal(t, "Group backend: anyone writes to it.\n", mustRun(t, adminCfg, "admin", "group", "post", "backend", "anyone"))
	require.Equal(t, "Members of backend are hidden from people outside it.\n", mustRun(t, adminCfg, "admin", "group", "hide-members", "backend"))
	require.Contains(t, mustRun(t, jackCfg, "directory"), "  backend (closed; members hidden): no members")
	require.Equal(t, "backend [closed; members hidden] managers: -; members: 0; you: -\n", mustRun(t, jackCfg, "group", "list"))
	require.Equal(t, "Members of backend are visible to everyone.\n", mustRun(t, adminCfg, "admin", "group", "show-members", "backend"))
	require.Equal(t, "backend [closed] managers: -; members: 0; you: -\n", mustRun(t, jackCfg, "group", "list"))
}
