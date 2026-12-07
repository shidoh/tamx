package tui

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
)

// fakeAdmin answers AdminUsers with users and AdminAudit with audit; err fails every call.
// Each call is recorded in calls as "method arg…"; token answers create and rotate.
type fakeAdmin struct {
	mu    sync.Mutex
	users []api.UserInfo
	audit []api.AuditEntry
	token string
	err   error
	calls []string
}

func (f *fakeAdmin) record(call string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
	return f.err
}

// recorded returns the calls made so far.
func (f *fakeAdmin) recorded() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func (f *fakeAdmin) AdminCreateUser(_ context.Context, name string, admin bool) (string, error) {
	call := "create-user " + name
	if admin {
		call += " admin"
	}
	if err := f.record(call); err != nil {
		return "", err
	}
	return f.token, nil
}

func (f *fakeAdmin) AdminRotateToken(_ context.Context, name string) (string, error) {
	if err := f.record("rotate " + name); err != nil {
		return "", err
	}
	return f.token, nil
}

func (f *fakeAdmin) AdminCreateGroup(_ context.Context, name string) error {
	return f.record("create-group " + name)
}

func (f *fakeAdmin) AdminAddMember(_ context.Context, group, user string) error {
	return f.record("add-member " + group + " " + user)
}

func (f *fakeAdmin) AdminRemoveMember(_ context.Context, group, user string) error {
	return f.record("remove-member " + group + " " + user)
}

func (f *fakeAdmin) AdminUsers(context.Context) ([]api.UserInfo, error) {
	return f.users, f.record("users")
}

func (f *fakeAdmin) AdminUserAction(_ context.Context, name, action string) error {
	return f.record(action + " " + name)
}

func (f *fakeAdmin) AdminDeleteUser(_ context.Context, name string) error {
	return f.record("delete-user " + name)
}

func (f *fakeAdmin) AdminDeleteGroup(_ context.Context, name string) error {
	return f.record("delete-group " + name)
}

func (f *fakeAdmin) AdminSetGroupOpen(_ context.Context, name string, open bool) error {
	if open {
		return f.record("open " + name)
	}
	return f.record("close " + name)
}

func (f *fakeAdmin) AdminAddManager(_ context.Context, group, user string) error {
	return f.record("add-manager " + group + " " + user)
}

func (f *fakeAdmin) AdminRemoveManager(_ context.Context, group, user string) error {
	return f.record("remove-manager " + group + " " + user)
}

func (f *fakeAdmin) AdminAudit(_ context.Context, limit int) ([]api.AuditEntry, error) {
	return f.audit, f.record("audit " + strconv.Itoa(limit))
}

func (f *fakeAdmin) AdminRemoveEndpoint(_ context.Context, name, endpoint string) error {
	return f.record("remove-endpoint " + name + " " + endpoint)
}

var _ Admin = (*fakeAdmin)(nil)

var (
	leftKey  = tea.KeyPressMsg{Code: tea.KeyLeft}
	rightKey = tea.KeyPressMsg{Code: tea.KeyRight}
)

// adminOptions is samOptions for sam, an administrator, with adm as the admin API.
func adminOptions(mail *fakeMailbox, adm *fakeAdmin) Options {
	if mail.me.Name == "" {
		mail.me = api.Me{Name: "sam", Team: "acme", Admin: true}
	}
	o := samOptions(mail)
	o.Accounts[0].Admin = adm
	return o
}

// twoUsers is an admin API with jack and pete.
func twoUsers() *fakeAdmin {
	return &fakeAdmin{users: []api.UserInfo{
		{Name: "jack", Endpoints: []api.EndpointSeen{{Name: "cli.laptop", LastSeen: testDay}}},
		{Name: "pete", Admin: true, Disabled: true},
	}}
}

// openAdmin starts the TUI and opens the Admin tab.
func openAdmin(t *testing.T, o Options) tea.Model {
	t.Helper()
	m := start(t, New(o))
	m, _ = send(t, m, key('2'))
	require.Equal(t, tabAdmin, m.(app).tab)
	return m
}

func TestAdminTabHiddenForPlainUser(t *testing.T) {
	adm := twoUsers()
	mail := &fakeMailbox{me: api.Me{Name: "jack", Team: "acme"}}
	m := start(t, New(adminOptions(mail, adm)))
	require.NotContains(t, m.View().Content, "Admin")

	m, _ = send(t, m, key('2'))

	require.Equal(t, tabMail, m.(app).tab)
	require.NotContains(t, m.View().Content, "Admin")
	require.Empty(t, adm.recorded(), "no admin call for a plain user")
}

func TestAdminTabListsUsers(t *testing.T) {
	adm := twoUsers()
	m := openAdmin(t, adminOptions(&fakeMailbox{}, adm))

	content := m.View().Content
	require.Contains(t, content, "Admin")
	require.Contains(t, content, "jack")
	require.Contains(t, content, "cli.laptop")
	require.Contains(t, lineWith(t, content, "pete"), "[admin]")
	require.Contains(t, lineWith(t, content, "pete"), "[disabled]")
	require.Equal(t, []string{"users"}, adm.recorded())

	m, _ = send(t, m, key('1'))
	require.Equal(t, tabMail, m.(app).tab)
	require.NotContains(t, m.View().Content, "cli.laptop")
}

func TestCreateUserShowsTokenOnce(t *testing.T) {
	adm := twoUsers()
	adm.token = "tamx_secret_token_123"
	m := openAdmin(t, adminOptions(&fakeMailbox{}, adm))

	m, _ = send(t, m, key('n'))
	require.Contains(t, m.View().Content, "New user name:")
	m = typeText(t, m, "alex")
	m, _ = send(t, m, enterKey)
	require.Contains(t, m.View().Content, "Make alex an administrator? y/N")
	m, _ = send(t, m, key('n'))

	require.Equal(t, []string{"users", "create-user alex"}, adm.recorded(), "the reload waits for the box to close")
	content := m.View().Content
	require.Contains(t, content, "tamx_secret_token_123")
	require.Contains(t, content, "copy it now, it is not shown again")

	m, _ = send(t, m, escKey)
	require.Equal(t, []string{"users", "create-user alex", "users"}, adm.recorded(), "the users reload once the box closes")

	require.NotContains(t, m.View().Content, "tamx_secret_token_123")
	require.NotContains(t, m.View().Content, "copy it now")
	require.Nil(t, m.(app).adm.token, "the token is dropped from the model")
}

func TestCreateAdminUser(t *testing.T) {
	adm := twoUsers()
	adm.token = "tok"
	m := openAdmin(t, adminOptions(&fakeMailbox{}, adm))

	m, _ = send(t, m, key('n'))
	m = typeText(t, m, "alex")
	m, _ = send(t, m, enterKey)
	m, _ = send(t, m, key('y'))
	m, _ = send(t, m, enterKey)

	require.Contains(t, adm.recorded(), "create-user alex admin")
	require.Nil(t, m.(app).adm.token, "enter closes the token box too")
}

func TestRotateTokenNeedsConfirmAndShowsToken(t *testing.T) {
	adm := twoUsers()
	adm.token = "fresh_token_456"
	m := openAdmin(t, adminOptions(&fakeMailbox{}, adm))

	m, _ = send(t, m, key('t'))
	require.Contains(t, m.View().Content, "New token for jack? The old one stops working. y/N")
	m, _ = send(t, m, key('n'))
	require.NotContains(t, adm.recorded(), "rotate jack")

	m, _ = send(t, m, key('t'))
	m, _ = send(t, m, key('y'))
	require.Contains(t, adm.recorded(), "rotate jack")
	content := m.View().Content
	require.Contains(t, content, "fresh_token_456")
	require.Contains(t, content, "copy it now, it is not shown again")
}

func TestDeleteUserNeedsConfirm(t *testing.T) {
	adm := twoUsers()
	m := openAdmin(t, adminOptions(&fakeMailbox{}, adm))
	m, _ = send(t, m, downKey)

	m, _ = send(t, m, key('d'))
	require.Contains(t, m.View().Content, "Delete user pete? Sent letters stay, the name stays taken. y/N")
	m, _ = send(t, m, key('x'))
	require.Contains(t, m.View().Content, "Delete user pete?", "other keys leave the question open")
	m, _ = send(t, m, key('n'))
	require.NotContains(t, m.View().Content, "Delete user pete?")
	m, _ = send(t, m, key('d'))
	m, _ = send(t, m, escKey)
	require.NotContains(t, m.View().Content, "Delete user pete?")
	require.Equal(t, []string{"users"}, adm.recorded(), "nothing deleted without y")

	m, _ = send(t, m, key('d'))
	m, _ = send(t, m, key('y'))

	require.Equal(t, []string{"users", "delete-user pete", "users"}, adm.recorded())
	require.Contains(t, m.View().Content, "Deleted pete.")
}

func TestDisableEnableToggles(t *testing.T) {
	adm := twoUsers()
	m := openAdmin(t, adminOptions(&fakeMailbox{}, adm))

	m, _ = send(t, m, key('e'))
	m, _ = send(t, m, downKey)
	_, _ = send(t, m, key('e'))

	require.Equal(t, []string{"users", "disable jack", "users", "enable pete", "users"}, adm.recorded())
}

func TestRemoveEndpoint(t *testing.T) {
	adm := twoUsers()
	m := openAdmin(t, adminOptions(&fakeMailbox{}, adm))

	m, _ = send(t, m, key('x'))
	require.Contains(t, m.View().Content, "Remove endpoint of jack:")
	m = typeText(t, m, "cli.laptop")
	_, _ = send(t, m, enterKey)

	require.Contains(t, adm.recorded(), "remove-endpoint jack cli.laptop")
}

func TestAdminRefusalShownSanitized(t *testing.T) {
	adm := twoUsers()
	m := openAdmin(t, adminOptions(&fakeMailbox{}, adm))
	adm.err = &client.APIError{Status: http.StatusConflict, Code: "conflict", Message: "name jack\x1b[2J is already taken"}

	m, _ = send(t, m, key('n'))
	m = typeText(t, m, "jack")
	m, _ = send(t, m, enterKey)
	m, _ = send(t, m, key('n'))

	content := m.View().Content
	require.Contains(t, content, "conflict: name jack")
	require.NotContains(t, content, "\x1b[2J")
	require.Equal(t, tabAdmin, m.(app).tab)
	require.Nil(t, m.(app).adm.token)
}

// devsDirectory is a directory with one closed group, devs, of sam and jack, managed by jack.
func devsDirectory() api.Directory {
	return api.Directory{
		Users:     []string{"sam", "jack", "pete"},
		Groups:    map[string][]string{"devs": {"sam", "jack"}},
		GroupInfo: map[string]api.GroupMeta{"devs": {Managers: []string{"jack"}}},
	}
}

func TestGroupMemberAdd(t *testing.T) {
	adm := twoUsers()
	mail := &fakeMailbox{dir: devsDirectory()}
	m := openAdmin(t, adminOptions(mail, adm))

	m, _ = send(t, m, key('g'))
	row := lineWith(t, m.View().Content, "devs")
	require.Contains(t, row, "closed")
	require.Contains(t, row, "managers: jack")
	require.Contains(t, row, "members: sam, jack")

	m, _ = send(t, m, key('a'))
	require.Contains(t, m.View().Content, "Add member to devs:")
	mail.set(func(f *fakeMailbox) {
		f.dir.Groups = map[string][]string{"devs": {"sam", "jack", "pete"}}
	})
	m = typeText(t, m, "pete")
	m, _ = send(t, m, enterKey)

	require.Equal(t, []string{"users", "add-member devs pete"}, adm.recorded())
	content := m.View().Content
	require.Contains(t, lineWith(t, content, "members:"), "members: sam, jack, pete", "the groups reload after the change")
	require.Contains(t, content, "Added pete to devs.")
}

func TestGroupActions(t *testing.T) {
	adm := twoUsers()
	m := openAdmin(t, adminOptions(&fakeMailbox{dir: devsDirectory()}, adm))
	m, _ = send(t, m, rightKey)
	require.Equal(t, sectionGroups, m.(app).adm.section)

	m, _ = send(t, m, key('o'))
	m, _ = send(t, m, key('r'))
	m = typeText(t, m, "sam")
	m, _ = send(t, m, enterKey)
	m, _ = send(t, m, key('m'))
	m = typeText(t, m, "pete")
	m, _ = send(t, m, enterKey)
	m, _ = send(t, m, key('M'))
	m = typeText(t, m, "jack")
	m, _ = send(t, m, enterKey)
	m, _ = send(t, m, key('n'))
	m = typeText(t, m, "ops")
	m, _ = send(t, m, enterKey)
	m, _ = send(t, m, key('d'))
	require.Contains(t, m.View().Content, "Delete group devs? y/N")
	_, _ = send(t, m, key('y'))

	require.Equal(t, []string{"users", "open devs", "remove-member devs sam", "add-manager devs pete",
		"remove-manager devs jack", "create-group ops", "delete-group devs"}, adm.recorded())
}

func TestAuditListed(t *testing.T) {
	adm := twoUsers()
	adm.audit = []api.AuditEntry{
		{ID: 2, Time: testDay.Add(time.Minute), Actor: "sam", Action: "user.disable", Target: "pete"},
		{ID: 1, Time: testDay, Actor: "sam\x1b[31m", Action: "user.create", Target: "jack", Detail: "admin\r"},
		{ID: 0, Time: testDay, Action: "init", Target: "sam"},
	}
	m := openAdmin(t, adminOptions(&fakeMailbox{}, adm))

	m, _ = send(t, m, key('l'))

	require.Equal(t, []string{"users", "audit 100"}, adm.recorded())
	content := m.View().Content
	require.NotContains(t, content, "\x1b[31m")
	require.NotContains(t, content, "\r")
	first, second := strings.Index(content, "user.disable"), strings.Index(content, "user.create")
	require.True(t, first >= 0 && second > first, "newest first")
	require.Contains(t, lineWith(t, content, "init"), "(system)")

	m, _ = send(t, m, leftKey)
	require.Equal(t, sectionGroups, m.(app).adm.section)
}

func TestAdminForbiddenHidesTab(t *testing.T) {
	adm := twoUsers()
	adm.err = &client.APIError{Status: http.StatusForbidden, Code: "forbidden", Message: "administrator rights required"}
	m := start(t, New(adminOptions(&fakeMailbox{}, adm)))

	m, _ = send(t, m, key('2'))

	require.Equal(t, tabMail, m.(app).tab)
	content := m.View().Content
	require.NotContains(t, content, "Admin")
	require.Contains(t, content, "not an administrator any more")
	m, _ = send(t, m, key('2'))
	require.Equal(t, tabMail, m.(app).tab, "the tab stays hidden")
}

func TestStaleAdminAnswerIsDropped(t *testing.T) {
	first, other := &fakeMailbox{me: api.Me{Name: "sam", Team: "acme", Admin: true}}, &fakeMailbox{me: api.Me{Name: "jack", Team: "club"}}
	o := twoAccounts(first, other)
	o.Accounts[0].Admin = twoUsers()
	m := openAdmin(t, o)
	old := m.(app).gen

	m, _ = send(t, m, key('A'))
	m, _ = send(t, m, adminDoneMsg{gen: old, err: &client.APIError{Status: http.StatusForbidden, Code: "forbidden"}})
	m, _ = send(t, m, adminDoneMsg{gen: old, token: "stale_token", tokenFor: "jack"})

	content := m.View().Content
	require.NotContains(t, content, "not an administrator any more")
	require.NotContains(t, content, "stale_token")
	require.Equal(t, tabMail, m.(app).tab)
}

func TestTokenBoxOnNarrowTerminal(t *testing.T) {
	adm := twoUsers()
	adm.token = strings.Repeat("abcdefghij", 4) + "xyz" // as long as a real token, 43 characters
	m := openAdmin(t, adminOptions(&fakeMailbox{}, adm))
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 40, Height: 12})

	m, _ = send(t, m, key('t'))
	m, _ = send(t, m, key('y'))

	content := m.View().Content
	require.Contains(t, content, strings.Repeat("abcdefghij", 3)+"abcdefgh", "the first 38 characters fill the line")
	require.Contains(t, content, "│ijxyz", "the rest runs on, nothing is cut")
	require.Contains(t, content, "copy it now, it is not shown again")

	m, _ = send(t, m, tea.WindowSizeMsg{Width: 20, Height: 3})
	require.NotPanics(t, func() { _ = m.View() })
}

// twoAdminAccounts is twoAccounts with sam an administrator of the first, behind adm.
func twoAdminAccounts(adm *fakeAdmin) Options {
	o := twoAccounts(&fakeMailbox{me: api.Me{Name: "sam", Team: "acme", Admin: true}},
		&fakeMailbox{me: api.Me{Name: "jack", Team: "club"}})
	o.Accounts[0].Admin = adm
	return o
}

func TestAccountSwitchWaitsForAdminChange(t *testing.T) {
	adm := twoUsers()
	adm.token = "rotated_token_789"
	m := openAdmin(t, twoAdminAccounts(adm))
	m, _ = send(t, m, key('t'))
	m, pending := m.Update(key('y'))

	m, _ = send(t, m, key('A'))
	require.Contains(t, m.View().Content, "tamx · sam@acme", "no switch in the Admin tab")
	require.Contains(t, m.View().Content, "wait for the admin change to finish")
	m, _ = send(t, m, key('1'))
	m, _ = send(t, m, key('A'))
	require.Contains(t, m.View().Content, "tamx · sam@acme", "no switch in the mail either")
	require.Contains(t, m.View().Content, "wait for the admin change to finish")

	m, _ = drive(t, m, pending)
	require.Contains(t, m.View().Content, "rotated_token_789")
	m, _ = send(t, m, escKey)
	m, _ = send(t, m, key('A'))
	require.Contains(t, m.View().Content, "tamx · jack@club", "the switch works once the change is done")
}

func TestTokenShownWhenItArrivesOnMailTab(t *testing.T) {
	adm := twoUsers()
	adm.token = "tamx_new_token"
	m := openAdmin(t, adminOptions(&fakeMailbox{}, adm))
	m, _ = send(t, m, key('n'))
	m = typeText(t, m, "alex")
	m, _ = send(t, m, enterKey)
	m, pending := m.Update(key('n'))
	m, _ = send(t, m, key('1'))
	require.Equal(t, tabMail, m.(app).tab)

	m, _ = drive(t, m, pending)

	require.Equal(t, tabAdmin, m.(app).tab, "the Admin tab opens for the token")
	require.Contains(t, m.View().Content, "tamx_new_token")
	require.Equal(t, []string{"users", "create-user alex"}, adm.recorded())
	m, _ = send(t, m, enterKey)
	require.Equal(t, []string{"users", "create-user alex", "users"}, adm.recorded())
}

func TestLostAdminKeepsTokenBox(t *testing.T) {
	adm := twoUsers()
	adm.token = "kept_token"
	m := openAdmin(t, adminOptions(&fakeMailbox{}, adm))
	m, _ = send(t, m, key('t'))
	m, _ = send(t, m, key('y'))
	require.Contains(t, m.View().Content, "kept_token")

	forbidden := &client.APIError{Status: http.StatusForbidden, Code: "forbidden"}
	m, _ = send(t, m, adminLoadedMsg{gen: m.(app).gen, section: sectionUsers, err: forbidden})

	require.Contains(t, m.View().Content, "kept_token", "the token stays until the box closes")
	calls := adm.recorded()
	m, _ = send(t, m, escKey)
	require.Equal(t, tabMail, m.(app).tab)
	require.NotContains(t, m.View().Content, "kept_token")
	require.Contains(t, m.View().Content, notAdminStatus)
	require.Equal(t, calls, adm.recorded(), "no reload once the rights are gone")
}

func TestAdminFlagNeedsConfirmAndToggles(t *testing.T) {
	adm := twoUsers()
	m := openAdmin(t, adminOptions(&fakeMailbox{}, adm))
	hints := lineWith(t, m.View().Content, "a admin")
	require.Contains(t, hints, "q quit", "the hints fit 80 cells")

	m, _ = send(t, m, key('a'))
	require.Contains(t, m.View().Content, "Make jack an administrator? y/N")
	m, _ = send(t, m, escKey)
	m, _ = send(t, m, key('a'))
	m, _ = send(t, m, key('n'))
	require.Equal(t, []string{"users"}, adm.recorded(), "nothing changes without y")

	m, _ = send(t, m, key('a'))
	m, _ = send(t, m, key('y'))
	require.Equal(t, []string{"users", "admin jack", "users"}, adm.recorded(), "the users reload after the change")
	require.Contains(t, m.View().Content, "jack is now an administrator.")

	m, _ = send(t, m, downKey)
	m, _ = send(t, m, key('a'))
	require.Contains(t, m.View().Content, "Remove administrator rights from pete? y/N")
	m, _ = send(t, m, key('y'))
	require.Equal(t, []string{"users", "admin jack", "users", "unadmin pete", "users"}, adm.recorded())
	require.Contains(t, m.View().Content, "pete is no longer an administrator.")
}

func TestAdminFlagKeepsTheNameAsked(t *testing.T) {
	adm := twoUsers()
	m := openAdmin(t, adminOptions(&fakeMailbox{}, adm))
	m, _ = send(t, m, key('a'))

	// The users reload while the question is open, pete now first under the cursor.
	reordered := []api.UserInfo{{Name: "pete", Admin: true}, {Name: "jack"}}
	m, _ = send(t, m, adminLoadedMsg{gen: m.(app).gen, section: sectionUsers, users: reordered})
	_, _ = send(t, m, key('y'))

	require.Contains(t, adm.recorded(), "admin jack")
	require.NotContains(t, adm.recorded(), "unadmin pete")
}

func TestGroupRowShowsWhoMayWrite(t *testing.T) {
	dir := devsDirectory()
	require.Contains(t, groupRow("devs", dir), "devs  closed  managers: jack")
	dir.GroupInfo["devs"] = api.GroupMeta{Post: "announce", Managers: []string{"jack"}}
	require.Contains(t, groupRow("devs", dir), "devs  closed; only managers write  managers: jack")
	dir.Groups["devs"] = []string{}
	dir.GroupInfo["devs"] = api.GroupMeta{Managers: []string{"jack"}, MembersHidden: true, HiddenCount: 2}
	require.Equal(t, "devs  closed; members hidden  managers: jack  members: 2 (hidden)", groupRow("devs", dir))
}
