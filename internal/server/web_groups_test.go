package server

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

// group returns the stored group name; ok is false when there is none.
func (w *webEnv) group(t *testing.T, name string) (store.Group, bool) {
	t.Helper()
	gs, err := w.db.Groups(context.Background())
	require.NoError(t, err)
	for _, g := range gs {
		if g.Name == name {
			return g, true
		}
	}
	return store.Group{}, false
}

// requireGroupDone checks a 303 back to the page of group with notice key.
func requireGroupDone(t *testing.T, resp *http.Response, group, key string) {
	t.Helper()
	require.Equal(t, http.StatusSeeOther, resp.StatusCode)
	require.Equal(t, "/admin/groups/"+group+"?done="+key, resp.Header.Get("Location"))
}

// requireForbiddenPage checks the 403 page that changes nothing.
func requireForbiddenPage(t *testing.T, resp *http.Response, path string) {
	t.Helper()
	require.Equal(t, http.StatusForbidden, resp.StatusCode, path)
	requireWebHeaders(t, resp)
	require.Contains(t, readBody(t, resp), `role="alert"`, path)
}

func TestAdminSeesAllGroups(t *testing.T) {
	w := newWebEnv(t)
	ctx := context.Background()
	w.makeManager(t, "ops", "jack")
	require.NoError(t, w.db.AddMember(ctx, 0, "ops", "pete"))
	require.NoError(t, w.db.CreateGroup(ctx, 0, "dev"))
	require.NoError(t, w.db.SetGroupOpen(ctx, 0, "dev", true))
	c := w.login(t, "me")

	resp := w.send(t, http.MethodGet, "/admin/groups", nil, c)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	requireWebHeaders(t, resp)
	body := readBody(t, resp)
	require.Contains(t, body, `<td class="n"><a href="/admin/groups/ops">ops</a></td>`)
	require.Contains(t, body, `<td class="n"><a href="/admin/groups/dev">dev</a></td>`)
	require.Contains(t, body, `<span class="tag">open</span>`)
	require.Contains(t, body, `<span class="tag off">closed</span>`)
	require.Contains(t, body, `<td class="n">jack</td>`)
	require.Contains(t, body, `<form method="post" action="/admin/groups" class="inline">`)
	require.Contains(t, body, `class="on" href="/admin/groups"`)
	require.NotContains(t, body, "style=")

	// The group page shows members, managers and every administrator control.
	resp = w.send(t, http.MethodGet, "/admin/groups/ops", nil, c)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	body = readBody(t, resp)
	require.Contains(t, body, `action="/admin/groups/ops/members/pete/remove"`)
	require.Contains(t, body, `action="/admin/groups/ops/members"`)
	require.Contains(t, body, `action="/admin/groups/ops/managers/jack/remove"`)
	require.Contains(t, body, `action="/admin/groups/ops/managers"`)
	require.Contains(t, body, `action="/admin/groups/ops/open"`)
	require.Contains(t, body, `href="/admin/groups/ops/confirm?action=delete"`)
	require.Contains(t, body, `name="csrf" value="`+w.csrfOf(t, c)+`"`)
	require.NotContains(t, body, "style=")

	// An administrator creates a group and lands on its page.
	resp = w.adminPost(t, c, "/admin/groups", url.Values{"name": {"qa"}})
	requireGroupDone(t, resp, "qa", "created")
	_, ok := w.group(t, "qa")
	require.True(t, ok)
	body = readBody(t, w.send(t, http.MethodGet, "/admin/groups/qa?done=created", nil, c))
	require.Contains(t, body, `<p class="notice">Group created</p>`)

	// A taken name shows the store's error on the groups page.
	resp = w.adminPost(t, c, "/admin/groups", url.Values{"name": {"pete"}})
	require.Equal(t, http.StatusConflict, resp.StatusCode)
	require.Contains(t, readBody(t, resp), `role="alert"`)

	// Open and close.
	requireGroupDone(t, w.adminPost(t, c, "/admin/groups/qa/open", nil), "qa", "opened")
	g, _ := w.group(t, "qa")
	require.True(t, g.Open)
	body = readBody(t, w.send(t, http.MethodGet, "/admin/groups/qa", nil, c))
	require.Contains(t, body, `action="/admin/groups/qa/close"`)
	requireGroupDone(t, w.adminPost(t, c, "/admin/groups/qa/close", nil), "qa", "closed")
	g, _ = w.group(t, "qa")
	require.False(t, g.Open)

	// Who may write: the page offers the modes, a set mode shows as a tag, a bad one is an error.
	body = readBody(t, w.send(t, http.MethodGet, "/admin/groups/qa", nil, c))
	require.Contains(t, body, `action="/admin/groups/qa/post"`)
	require.Contains(t, body, `<option value="announce">only managers</option>`)
	requireGroupDone(t, w.adminPost(t, c, "/admin/groups/qa/post", url.Values{"mode": {"announce"}}), "qa", "post")
	g, _ = w.group(t, "qa")
	require.Equal(t, model.PostAnnounce, g.Post)
	body = readBody(t, w.send(t, http.MethodGet, "/admin/groups/qa?done=post", nil, c))
	require.Contains(t, body, `<span class="tag">only managers write</span>`)
	require.Contains(t, body, `<option value="announce" selected>only managers</option>`)
	require.Contains(t, readBody(t, w.send(t, http.MethodGet, "/admin/groups", nil, c)), `<span class="tag">only managers write</span>`)
	resp = w.adminPost(t, c, "/admin/groups/qa/post", url.Values{"mode": {"everyone"}})
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)
	require.Contains(t, readBody(t, resp), `role="alert"`)

	// Hide and show the member list.
	require.Contains(t, readBody(t, w.send(t, http.MethodGet, "/admin/groups/qa", nil, c)), `action="/admin/groups/qa/hide-members"`)
	requireGroupDone(t, w.adminPost(t, c, "/admin/groups/qa/hide-members", nil), "qa", "hidden")
	g, _ = w.group(t, "qa")
	require.True(t, g.MembersHidden)
	body = readBody(t, w.send(t, http.MethodGet, "/admin/groups/qa?done=hidden", nil, c))
	require.Contains(t, body, `<span class="tag">members hidden</span>`)
	require.Contains(t, body, `action="/admin/groups/qa/show-members"`)
	require.Contains(t, readBody(t, w.send(t, http.MethodGet, "/admin/groups", nil, c)), `<span class="tag">members hidden</span>`)
	requireGroupDone(t, w.adminPost(t, c, "/admin/groups/qa/show-members", nil), "qa", "shown")
	g, _ = w.group(t, "qa")
	require.False(t, g.MembersHidden)

	// Managers are added and removed by name.
	requireGroupDone(t, w.adminPost(t, c, "/admin/groups/qa/managers", url.Values{"user": {" pete "}}), "qa", "manager")
	g, _ = w.group(t, "qa")
	require.Equal(t, []string{"pete"}, g.Managers)
	requireGroupDone(t, w.adminPost(t, c, "/admin/groups/qa/managers/pete/remove", nil), "qa", "unmanager")
	g, _ = w.group(t, "qa")
	require.Empty(t, g.Managers)

	// A missing group is a 404 page.
	resp = w.send(t, http.MethodGet, "/admin/groups/nope", nil, c)
	require.Equal(t, http.StatusNotFound, resp.StatusCode)
	require.Contains(t, readBody(t, resp), `role="alert"`)
}

func TestManagerSeesOnlyOwnGroups(t *testing.T) {
	w := newWebEnv(t)
	w.makeManager(t, "ops", "jack")
	w.makeManager(t, "dev", "pete")
	c := w.login(t, "jack")

	resp := w.send(t, http.MethodGet, "/admin/groups", nil, c)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	body := readBody(t, resp)
	require.Contains(t, body, `href="/admin/groups/ops"`)
	require.NotContains(t, body, `href="/admin/groups/dev"`)
	require.NotContains(t, body, `action="/admin/groups"`)
	require.NotContains(t, body, "New group")

	// His own group page has the member controls only.
	resp = w.send(t, http.MethodGet, "/admin/groups/ops", nil, c)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	body = readBody(t, resp)
	require.Contains(t, body, `action="/admin/groups/ops/members"`)
	require.NotContains(t, body, `action="/admin/groups/ops/open"`)
	require.NotContains(t, body, `action="/admin/groups/ops/managers"`)
	require.NotContains(t, body, `action="/admin/groups/ops/managers/jack/remove"`)
	require.NotContains(t, body, "confirm?action=delete")
}

func TestManagerAddsAndRemovesMember(t *testing.T) {
	w := newWebEnv(t)
	w.makeManager(t, "ops", "jack")
	c := w.login(t, "jack")

	requireGroupDone(t, w.adminPost(t, c, "/admin/groups/ops/members", url.Values{"user": {"pete"}}), "ops", "member")
	g, _ := w.group(t, "ops")
	require.Equal(t, []string{"pete"}, g.Members)
	body := readBody(t, w.send(t, http.MethodGet, "/admin/groups/ops?done=member", nil, c))
	require.Contains(t, body, `<p class="notice">Member added</p>`)
	require.Contains(t, body, `<td class="n">pete</td>`)

	// An unknown user is refused by the store and shown on the group page.
	resp := w.adminPost(t, c, "/admin/groups/ops/members", url.Values{"user": {"nobody"}})
	require.Equal(t, http.StatusNotFound, resp.StatusCode)
	body = readBody(t, resp)
	require.Contains(t, body, `role="alert"`)
	require.Contains(t, body, "user nobody")

	requireGroupDone(t, w.adminPost(t, c, "/admin/groups/ops/members/pete/remove", nil), "ops", "unmember")
	g, _ = w.group(t, "ops")
	require.Empty(t, g.Members)

	// An unknown notice key shows nothing.
	body = readBody(t, w.send(t, http.MethodGet, "/admin/groups/ops?done=hacked", nil, c))
	require.NotContains(t, body, `class="notice"`)
	require.NotContains(t, body, "hacked")
}

func TestManagerCannotChangeOtherGroup(t *testing.T) {
	w := newWebEnv(t)
	ctx := context.Background()
	w.makeManager(t, "ops", "jack")
	w.makeManager(t, "dev", "pete")
	require.NoError(t, w.db.AddMember(ctx, 0, "dev", "pete"))
	c := w.login(t, "jack")

	requireForbiddenPage(t, w.send(t, http.MethodGet, "/admin/groups/dev", nil, c), "/admin/groups/dev")
	for _, a := range []struct {
		path string
		form url.Values
	}{
		{"/admin/groups/dev/members", url.Values{"user": {"jack"}}},
		{"/admin/groups/dev/members/pete/remove", nil},
	} {
		requireForbiddenPage(t, w.adminPost(t, c, a.path, a.form), a.path)
	}
	g, _ := w.group(t, "dev")
	require.Equal(t, []string{"pete"}, g.Members)
}

func TestManagerCannotOpenCloseOrManagers(t *testing.T) {
	w := newWebEnv(t)
	w.makeManager(t, "ops", "jack")
	c := w.login(t, "jack")

	requireForbiddenPage(t, w.send(t, http.MethodGet, "/admin/groups/ops/confirm?action=delete", nil, c), "confirm")
	for _, a := range []struct {
		path string
		form url.Values
	}{
		{"/admin/groups", url.Values{"name": {"qa"}}},
		{"/admin/groups/ops/open", nil},
		{"/admin/groups/ops/close", nil},
		{"/admin/groups/ops/managers", url.Values{"user": {"pete"}}},
		{"/admin/groups/ops/managers/jack/remove", nil},
		{"/admin/groups/ops/delete", nil},
	} {
		requireForbiddenPage(t, w.adminPost(t, c, a.path, a.form), a.path)
	}
	g, ok := w.group(t, "ops")
	require.True(t, ok)
	require.False(t, g.Open)
	require.Equal(t, []string{"jack"}, g.Managers)
	_, ok = w.group(t, "qa")
	require.False(t, ok)
}

func TestDemotedManagerLosesGroup(t *testing.T) {
	w := newWebEnv(t)
	ctx := context.Background()
	w.makeManager(t, "ops", "jack")
	w.makeManager(t, "dev", "jack")
	c := w.login(t, "jack")
	require.Equal(t, http.StatusOK, w.send(t, http.MethodGet, "/admin/groups/ops", nil, c).StatusCode)

	require.NoError(t, w.db.RemoveManager(ctx, 0, "ops", "jack"))
	requireForbiddenPage(t, w.send(t, http.MethodGet, "/admin/groups/ops", nil, c), "/admin/groups/ops")
	requireForbiddenPage(t, w.adminPost(t, c, "/admin/groups/ops/members", url.Values{"user": {"pete"}}), "add")
	g, _ := w.group(t, "ops")
	require.Empty(t, g.Members)
	body := readBody(t, w.send(t, http.MethodGet, "/admin/groups", nil, c))
	require.NotContains(t, body, `href="/admin/groups/ops"`)
	require.Contains(t, body, `href="/admin/groups/dev"`)

	require.NoError(t, w.db.RemoveManager(ctx, 0, "dev", "jack"))
	resp := w.send(t, http.MethodGet, "/admin/groups/dev", nil, c)
	require.Equal(t, http.StatusSeeOther, resp.StatusCode)
	require.Negative(t, sessionCookie(resp).MaxAge)
	page := w.send(t, http.MethodGet, resp.Header.Get("Location"), nil, nil)
	require.Contains(t, readBody(t, page), "Nothing to administer here: you are not an administrator or a group manager")
	_, ok := w.s.sessions.get(c.Value)
	require.False(t, ok)
}

func TestDeleteGroupNeedsConfirm(t *testing.T) {
	w := newWebEnv(t)
	w.makeManager(t, "ops", "jack")
	c := w.login(t, "me")

	resp := w.send(t, http.MethodGet, "/admin/groups/ops/confirm?action=delete", nil, c)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	body := readBody(t, resp)
	require.Contains(t, pageText(body), "Delete group ops? Members and managers are removed; sent letters keep the address.")
	require.Contains(t, body, `<form method="post" action="/admin/groups/ops/delete">`)
	require.Contains(t, body, `name="csrf" value="`+w.csrfOf(t, c)+`"`)
	require.Contains(t, body, `href="/admin/groups/ops">cancel</a>`)
	require.Contains(t, body, `class="btn danger">delete group</button>`)

	resp = w.send(t, http.MethodGet, "/admin/groups/ops/confirm?action=launch", nil, c)
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)

	// A GET never deletes; without the CSRF token the POST is refused.
	require.Equal(t, http.StatusMethodNotAllowed, w.send(t, http.MethodGet, "/admin/groups/ops/delete", nil, c).StatusCode)
	require.Equal(t, http.StatusForbidden, w.send(t, http.MethodPost, "/admin/groups/ops/delete", url.Values{}, c).StatusCode)
	_, ok := w.group(t, "ops")
	require.True(t, ok)

	resp = w.adminPost(t, c, "/admin/groups/ops/delete", nil)
	require.Equal(t, http.StatusSeeOther, resp.StatusCode)
	require.Equal(t, "/admin/groups?done=deleted", resp.Header.Get("Location"))
	_, ok = w.group(t, "ops")
	require.False(t, ok)
	body = readBody(t, w.send(t, http.MethodGet, "/admin/groups?done=deleted", nil, c))
	require.Contains(t, body, `<p class="notice">Group deleted</p>`)

	resp = w.adminPost(t, c, "/admin/groups/ops/delete", nil)
	require.Equal(t, http.StatusNotFound, resp.StatusCode)
	require.Contains(t, readBody(t, resp), `role="alert"`)
}

func TestGroupActionsWriteAudit(t *testing.T) {
	w := newWebEnv(t)
	ctx := context.Background()
	c := w.login(t, "me")

	actions := []struct {
		path   string
		form   url.Values
		action string
		target string
	}{
		{"/admin/groups", url.Values{"name": {"qa"}}, "group.create", "qa"},
		{"/admin/groups/qa/open", nil, "group.open", "qa"},
		{"/admin/groups/qa/close", nil, "group.open", "qa"},
		{"/admin/groups/qa/managers", url.Values{"user": {"jack"}}, "group.manager.add", "qa/jack"},
		{"/admin/groups/qa/members", url.Values{"user": {"pete"}}, "group.member.add", "qa/pete"},
		{"/admin/groups/qa/members/pete/remove", nil, "group.member.remove", "qa/pete"},
		{"/admin/groups/qa/managers/jack/remove", nil, "group.manager.remove", "qa/jack"},
		{"/admin/groups/qa/delete", nil, "group.delete", "qa"},
	}
	for _, a := range actions {
		before, err := w.db.Audit(ctx, 1000)
		require.NoError(t, err)
		resp := w.adminPost(t, c, a.path, a.form)
		require.Less(t, resp.StatusCode, 400, a.path)
		after, err := w.db.Audit(ctx, 1000)
		require.NoError(t, err)
		require.Len(t, after, len(before)+1, a.path)
		require.Equal(t, "me", after[0].Actor, a.path)
		require.Equal(t, a.target, after[0].Target, a.path)
		require.Equal(t, a.action, after[0].Action, a.path)
	}

	// A manager's change is written under his own name.
	w.makeManager(t, "ops", "jack")
	jc := w.login(t, "jack")
	requireGroupDone(t, w.adminPost(t, jc, "/admin/groups/ops/members", url.Values{"user": {"pete"}}), "ops", "member")
	after, err := w.db.Audit(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, "jack", after[0].Actor)
	require.Equal(t, "group.member.add", after[0].Action)
}
