package tui

import (
	"context"
	"errors"
	"net/http"

	tea "charm.land/bubbletea/v2"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
)

// tab is the part of the screen shown: the mail or, for an administrator, the Admin tab.
type tab int

const (
	tabMail tab = iota
	tabAdmin
)

// adminSection is the part of the Admin tab shown.
type adminSection int

const (
	sectionUsers adminSection = iota
	sectionGroups
	sectionAudit
	sectionCount
)

// auditLimit is how many of the newest audit entries the Audit section shows.
const auditLimit = 100

// notAdminStatus replaces the Admin tab when the server refuses an admin call with 403.
const notAdminStatus = "not an administrator any more"

// waitAdminStatus answers A while an admin change is under way.
const waitAdminStatus = "wait for the admin change to finish"

// issuedToken is a token just made for user name, shown once in a box.
type issuedToken struct{ name, token string }

// adminPrompt is a question or a line to type on the status line of the Admin tab; while it
// is open it takes every key. A question is answered with y (onYes) or n/enter (onNo; nil
// closes it); a typed line is handed to onText on enter.
type adminPrompt struct {
	question string
	typing   bool
	input    string
	onYes    func(app) (app, tea.Cmd)
	onNo     func(app) (app, tea.Cmd)
	onText   func(app, string) (app, tea.Cmd)
}

// adminView is the state of the Admin tab.
type adminView struct {
	section adminSection
	cursor  int
	users   []api.UserInfo
	dir     api.Directory
	audit   []api.AuditEntry
	loaded  [sectionCount]bool
	// conn is the server's refusal of, or the failure of, the last admin call; empty once one
	// succeeds.
	conn   string
	prompt *adminPrompt
	// token is the token box, open until enter or esc; closing it drops the token.
	token *issuedToken
}

// adminLoadedMsg answers the load of a section of the Admin tab.
type adminLoadedMsg struct {
	gen     int
	section adminSection
	users   []api.UserInfo
	dir     api.Directory
	audit   []api.AuditEntry
	err     error
}

// adminDoneMsg answers a change made from the Admin tab: done tells what was done and token,
// when not empty, is a new token of user tokenFor.
type adminDoneMsg struct {
	gen             int
	done            string
	token, tokenFor string
	err             error
}

// isAdmin says whether the open account may see the Admin tab.
func (a app) isAdmin() bool {
	return a.me != nil && a.me.Admin && a.account().Admin != nil
}

// openAdminTab shows the Admin tab and loads its section.
func (a app) openAdminTab() (app, tea.Cmd) {
	a.tab = tabAdmin
	return a, a.loadAdmin(a.adm.section)
}

// loadAdmin loads section s: users and audit from the admin API, groups from the directory.
func (a app) loadAdmin(s adminSection) tea.Cmd {
	adm, mail, gen := a.account().Admin, a.mail(), a.gen
	return func() tea.Msg {
		ctx, cancel := a.call()
		defer cancel()
		msg := adminLoadedMsg{gen: gen, section: s}
		switch s {
		case sectionUsers:
			msg.users, msg.err = adm.AdminUsers(ctx)
		case sectionGroups:
			msg.dir, msg.err = mail.Directory(ctx)
		default:
			msg.audit, msg.err = adm.AdminAudit(ctx, auditLimit)
		}
		return msg
	}
}

// runAdmin makes a change with the admin API; done is the notice shown once it succeeds and
// tokenFor the user a token the call returns belongs to. The change counts as under way until
// its answer comes.
func (a app) runAdmin(done, tokenFor string, call func(context.Context, Admin) (string, error)) (app, tea.Cmd) {
	adm, gen := a.account().Admin, a.gen
	a.adminChanges++
	return a, func() tea.Msg {
		ctx, cancel := a.call()
		defer cancel()
		token, err := call(ctx, adm)
		return adminDoneMsg{gen: gen, done: done, token: token, tokenFor: tokenFor, err: err}
	}
}

// change wraps an admin call that returns no token.
func change(fn func(context.Context, Admin) error) func(context.Context, Admin) (string, error) {
	return func(ctx context.Context, adm Admin) (string, error) { return "", fn(ctx, adm) }
}

// isForbidden says whether err is the server's 403.
func isForbidden(err error) bool {
	var apiErr *client.APIError
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusForbidden
}

// lostAdmin hides the Admin tab after a 403 and goes back to the mail; a token box still open
// stays on screen until it is closed, for the token is already issued.
func (a app) lostAdmin() app {
	me := *a.me
	me.Admin = false
	a.me, a.adm, a.status = &me, adminView{token: a.adm.token}, notAdminStatus
	if a.adm.token == nil {
		a.tab = tabMail
	}
	return a
}

// closeToken closes the token box and reloads the section the change left behind, or goes
// back to the mail when the rights were lost meanwhile.
func (a app) closeToken() (app, tea.Cmd) {
	a.adm.token = nil
	if !a.isAdmin() {
		a.tab = tabMail
		return a, nil
	}
	return a, a.loadAdmin(a.adm.section)
}

// switchAllowed says whether A may open the next account: not while an admin change is under
// way, whose answer (perhaps a new token) would otherwise be dropped. When not, it says so.
func (a app) switchAllowed() (app, bool) {
	if a.adminChanges > 0 {
		a.notice = waitAdminStatus
		return a, false
	}
	return a, true
}

// onAdminLoaded shows a loaded section; a failure keeps what is shown and says why.
func (a app) onAdminLoaded(msg adminLoadedMsg) app {
	if msg.err != nil {
		if isForbidden(msg.err) {
			return a.lostAdmin()
		}
		a.adm.conn = actionStatus(msg.err)
		return a
	}
	v := a.adm
	switch msg.section {
	case sectionUsers:
		v.users = msg.users
	case sectionGroups:
		v.dir = msg.dir
	default:
		v.audit = msg.audit
	}
	v.loaded[msg.section] = true
	v.conn = ""
	v.cursor = clamp(v.cursor, v.rows())
	a.adm = v
	return a
}

// onAdminDone shows the refusal of a change, or its notice and reloads the section. A new token
// opens the Admin tab with the token box, and the reload waits until the box closes.
func (a app) onAdminDone(msg adminDoneMsg) (app, tea.Cmd) {
	a.adminChanges = max(a.adminChanges-1, 0)
	if msg.err != nil {
		if isForbidden(msg.err) {
			return a.lostAdmin(), nil
		}
		a.adm.conn = actionStatus(msg.err)
		return a, nil
	}
	a.adm.conn, a.notice = "", msg.done
	if msg.token != "" {
		a.adm.token = &issuedToken{name: msg.tokenFor, token: msg.token}
		a.tab, a.prompt = tabAdmin, nil
		return a, nil
	}
	return a, a.loadAdmin(a.adm.section)
}

// rows is how many rows the open section has.
func (v adminView) rows() int {
	switch v.section {
	case sectionUsers:
		return len(v.users)
	case sectionGroups:
		return len(groupNames(v.dir))
	}
	return len(v.audit)
}

// adminKey handles a key in the Admin tab: the token box and a prompt take every key.
func (a app) adminKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	switch {
	case k == "ctrl+c":
		return a, tea.Quit
	case a.adm.token != nil:
		if k == "esc" || k == "enter" {
			return a.closeToken()
		}
		return a, nil
	case a.adm.prompt != nil:
		return a.adminPromptKey(msg)
	}
	switch k {
	case "q":
		return a, tea.Quit
	case "1":
		a.tab = tabMail
	case "A":
		if len(a.opts.Accounts) > 1 {
			if a, ok := a.switchAllowed(); !ok {
				return a, nil
			}
			return a.switchAccount()
		}
	case "left", "right", "u", "g", "l":
		return a.switchSection(k)
	case "up", "k":
		a.adm.cursor = clamp(a.adm.cursor-1, a.adm.rows())
	case "down", "j":
		a.adm.cursor = clamp(a.adm.cursor+1, a.adm.rows())
	default:
		return a.sectionKey(k)
	}
	return a, nil
}

// switchSection opens the section k names (or the one beside the open one) and loads it.
func (a app) switchSection(k string) (app, tea.Cmd) {
	s := a.adm.section
	switch k {
	case "left":
		s = max(s-1, sectionUsers)
	case "right":
		s = min(s+1, sectionAudit)
	case "u":
		s = sectionUsers
	case "g":
		s = sectionGroups
	case "l":
		s = sectionAudit
	}
	if s == a.adm.section {
		return a, nil
	}
	a.adm.section, a.adm.cursor, a.adm.conn = s, 0, ""
	return a, a.loadAdmin(s)
}

// sectionKey handles an action key of the open section; the audit log is read-only.
func (a app) sectionKey(k string) (app, tea.Cmd) {
	switch a.adm.section {
	case sectionUsers:
		return a.userKey(k)
	case sectionGroups:
		return a.groupKey(k)
	}
	return a, nil
}

// ask opens p as the prompt of the Admin tab.
func (a app) ask(p adminPrompt) (app, tea.Cmd) {
	a.adm.prompt = &p
	return a, nil
}

// adminPromptKey answers the open prompt; esc cancels it.
func (a app) adminPromptKey(msg tea.KeyPressMsg) (app, tea.Cmd) {
	p := *a.adm.prompt
	k := msg.String()
	if k == "esc" {
		a.adm.prompt = nil
		return a, nil
	}
	if !p.typing {
		switch k {
		case "y", "Y":
			a.adm.prompt = nil
			return p.onYes(a)
		case "n", "N", "enter":
			a.adm.prompt = nil
			if p.onNo != nil {
				return p.onNo(a)
			}
		}
		return a, nil
	}
	switch {
	case k == "enter":
		if p.input == "" {
			return a, nil
		}
		a.adm.prompt = nil
		return p.onText(a, p.input)
	case k == "backspace":
		if r := []rune(p.input); len(r) > 0 {
			p.input = string(r[:len(r)-1])
		}
	case msg.Text != "":
		p.input += msg.Text
	}
	a.adm.prompt = &p
	return a, nil
}

// userKey handles n (new user), t (new token), e (disable or enable), a (grant or revoke
// administrator rights), x (remove an endpoint) and d (delete) on the user under the cursor.
func (a app) userKey(k string) (app, tea.Cmd) {
	if k == "n" {
		return a.ask(adminPrompt{question: "New user name:", typing: true, onText: askAdminFlag})
	}
	if len(a.adm.users) == 0 {
		return a, nil
	}
	u := a.adm.users[a.adm.cursor]
	name, shown := u.Name, safeLine(u.Name)
	switch k {
	case "t":
		return a.ask(adminPrompt{
			question: "New token for " + shown + "? The old one stops working. y/N",
			onYes: func(a app) (app, tea.Cmd) {
				return a.runAdmin("New token for "+shown+".", name, func(ctx context.Context, adm Admin) (string, error) {
					return adm.AdminRotateToken(ctx, name)
				})
			},
		})
	case "e":
		action, done := "disable", "Disabled "+shown+"."
		if u.Disabled {
			action, done = "enable", "Enabled "+shown+"."
		}
		return a.runAdmin(done, "", change(func(ctx context.Context, adm Admin) error {
			return adm.AdminUserAction(ctx, name, action)
		}))
	case "a":
		return a.ask(adminFlagPrompt(u))
	case "x":
		return a.ask(adminPrompt{question: "Remove endpoint of " + shown + ":", typing: true,
			onText: func(a app, ep string) (app, tea.Cmd) {
				return a.runAdmin("Removed endpoint "+safeLine(ep)+" of "+shown+".", "",
					change(func(ctx context.Context, adm Admin) error { return adm.AdminRemoveEndpoint(ctx, name, ep) }))
			}})
	case "d":
		return a.ask(adminPrompt{
			question: "Delete user " + shown + "? Sent letters stay, the name stays taken. y/N",
			onYes: func(a app) (app, tea.Cmd) {
				return a.runAdmin("Deleted "+shown+".", "",
					change(func(ctx context.Context, adm Admin) error { return adm.AdminDeleteUser(ctx, name) }))
			},
		})
	}
	return a, nil
}

// adminFlagPrompt asks whether to make user u an administrator, or to remove the rights of
// one, and makes the change on y.
func adminFlagPrompt(u api.UserInfo) adminPrompt {
	name, shown := u.Name, safeLine(u.Name)
	action, question, done := "admin", "Make "+shown+" an administrator? y/N", shown+" is now an administrator."
	if u.Admin {
		action, question, done = "unadmin", "Remove administrator rights from "+shown+"? y/N", shown+" is no longer an administrator."
	}
	return adminPrompt{question: question, onYes: func(a app) (app, tea.Cmd) {
		return a.runAdmin(done, "", change(func(ctx context.Context, adm Admin) error {
			return adm.AdminUserAction(ctx, name, action)
		}))
	}}
}

// askAdminFlag asks whether the new user name is an administrator, then creates the user;
// the server checks the name.
func askAdminFlag(a app, name string) (app, tea.Cmd) {
	create := func(admin bool) func(app) (app, tea.Cmd) {
		return func(a app) (app, tea.Cmd) {
			return a.runAdmin("Created "+safeLine(name)+".", name, func(ctx context.Context, adm Admin) (string, error) {
				return adm.AdminCreateUser(ctx, name, admin)
			})
		}
	}
	return a.ask(adminPrompt{question: "Make " + safeLine(name) + " an administrator? y/N",
		onYes: create(true), onNo: create(false)})
}

// groupKey handles n (new group), d (delete), o (open or close), a and r (add or remove a
// member) and m and M (add or remove a manager) on the group under the cursor.
func (a app) groupKey(k string) (app, tea.Cmd) {
	if k == "n" {
		return a.ask(adminPrompt{question: "New group name:", typing: true,
			onText: func(a app, name string) (app, tea.Cmd) {
				return a.runAdmin("Group "+safeLine(name)+" created.", "",
					change(func(ctx context.Context, adm Admin) error { return adm.AdminCreateGroup(ctx, name) }))
			}})
	}
	groups := groupNames(a.adm.dir)
	if len(groups) == 0 {
		return a, nil
	}
	g := groups[a.adm.cursor]
	shown := safeLine(g)
	switch k {
	case "d":
		return a.ask(adminPrompt{question: "Delete group " + shown + "? y/N",
			onYes: func(a app) (app, tea.Cmd) {
				return a.runAdmin("Group "+shown+" deleted.", "",
					change(func(ctx context.Context, adm Admin) error { return adm.AdminDeleteGroup(ctx, g) }))
			}})
	case "o":
		open := !a.adm.dir.GroupInfo[g].Open
		done := "Group " + shown + " is closed."
		if open {
			done = "Group " + shown + " is open."
		}
		return a.runAdmin(done, "", change(func(ctx context.Context, adm Admin) error {
			return adm.AdminSetGroupOpen(ctx, g, open)
		}))
	case "a", "r", "m", "M":
		return a.ask(memberPrompt(k, g))
	}
	return a, nil
}

// memberChange is a change of who is in or runs a group: the question asked, the notice for
// the user once done, and the call.
type memberChange struct {
	question string
	done     func(user string) string
	call     func(ctx context.Context, adm Admin, group, user string) error
}

// memberChanges are the member and manager changes by their key, for group shown.
func memberChanges(shown string) map[string]memberChange {
	return map[string]memberChange{
		"a": {"Add member to " + shown + ":", func(u string) string { return "Added " + u + " to " + shown + "." },
			func(ctx context.Context, adm Admin, g, u string) error { return adm.AdminAddMember(ctx, g, u) }},
		"r": {"Remove member from " + shown + ":", func(u string) string { return "Removed " + u + " from " + shown + "." },
			func(ctx context.Context, adm Admin, g, u string) error { return adm.AdminRemoveMember(ctx, g, u) }},
		"m": {"Add manager to " + shown + ":", func(u string) string { return u + " now manages " + shown + "." },
			func(ctx context.Context, adm Admin, g, u string) error { return adm.AdminAddManager(ctx, g, u) }},
		"M": {"Remove manager from " + shown + ":", func(u string) string { return u + " no longer manages " + shown + "." },
			func(ctx context.Context, adm Admin, g, u string) error { return adm.AdminRemoveManager(ctx, g, u) }},
	}
}

// memberPrompt asks for the user of member change k of group g.
func memberPrompt(k, g string) adminPrompt {
	c := memberChanges(safeLine(g))[k]
	return adminPrompt{question: c.question, typing: true, onText: func(a app, user string) (app, tea.Cmd) {
		return a.runAdmin(c.done(safeLine(user)), "", change(func(ctx context.Context, adm Admin) error {
			return c.call(ctx, adm, g, user)
		}))
	}}
}
