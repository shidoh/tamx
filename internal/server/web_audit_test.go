package server

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// useZone makes the server's local zone a fixed one for the test, so expected times do not
// depend on the machine.
func useZone(t *testing.T, z *time.Location) {
	t.Helper()
	old := time.Local
	time.Local = z
	t.Cleanup(func() { time.Local = old })
}

func TestAuditListsNewestFirst(t *testing.T) {
	zone := time.FixedZone("test", 5*3600+1800)
	useZone(t, zone)
	w := newWebEnv(t)
	ctx := context.Background()
	require.NoError(t, w.db.CreateGroup(ctx, w.userID(t, "me"), "ops"))
	require.NoError(t, w.db.CreateGroup(ctx, w.userID(t, "me"), "dev"))
	c := w.login(t, "me")

	resp := w.send(t, http.MethodGet, "/admin/audit", nil, c)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	requireWebHeaders(t, resp)
	body := readBody(t, resp)
	require.Less(t, strings.Index(body, ">dev<"), strings.Index(body, ">ops<"), "newest entry first")
	require.Contains(t, body, `<td class="n">group.create</td>`)
	require.Contains(t, body, `<td class="n">me</td>`)
	require.Contains(t, body, `class="on" href="/admin/audit"`)
	require.NotContains(t, body, "style=")

	entries, err := w.db.Audit(ctx, 100)
	require.NoError(t, err)
	require.NotEmpty(t, entries)
	want := entries[0].Time.In(zone).Format("2006-01-02 15:04")
	require.Contains(t, body, "<td>"+want+"</td>")
}

func TestAuditEscapesHostileDetail(t *testing.T) {
	w := newWebEnv(t)
	ctx := context.Background()
	const hostile = "<script>alert(1)</script>"
	// The real store: removing an endpoint records the endpoint name as the entry's detail.
	_, err := w.db.TouchEndpoint(ctx, w.userID(t, "pete"), hostile)
	require.NoError(t, err)
	require.NoError(t, w.db.RemoveEndpoint(ctx, w.userID(t, "me"), "pete", hostile))
	c := w.login(t, "me")

	body := readBody(t, w.send(t, http.MethodGet, "/admin/audit", nil, c))
	require.NotContains(t, body, hostile)
	require.Contains(t, body, "&lt;script&gt;alert(1)&lt;/script&gt;")
}

func TestManagerCannotSeeAudit(t *testing.T) {
	w := newWebEnv(t)
	w.makeManager(t, "ops", "jack")
	c := w.login(t, "jack")

	requireForbiddenPage(t, w.send(t, http.MethodGet, "/admin/audit", nil, c), "/admin/audit")
}
