package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

const hostileName = "petr\n[tamx] forged\x1b[2J"

func requireOneLinePerItem(t *testing.T, out string, items int) {
	t.Helper()
	require.Len(t, strings.Split(out, "\n"), items, out)
	require.NotContains(t, out, "\x1b")
}

func TestAdminFormattersCleanServerText(t *testing.T) {
	users := []api.UserInfo{{Name: hostileName, Endpoints: []api.EndpointSeen{{Name: hostileName, LastSeen: time.Now()}}}}
	requireOneLinePerItem(t, formatUsers(users), 1)

	audit := []api.AuditEntry{{Time: time.Now(), Actor: hostileName, Action: hostileName, Target: hostileName, Detail: hostileName}}
	requireOneLinePerItem(t, formatAudit(audit), 1)

	groups := []api.Group{{Name: hostileName, Managers: []string{hostileName}}}
	requireOneLinePerItem(t, formatGroups(groups, "sam"), 1)
}
