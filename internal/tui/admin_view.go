package tui

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/model"
)

// tokenWarning is shown under a new token.
const tokenWarning = "copy it now, it is not shown again"

// Key hints of the Admin tab by section.
const (
	adminHintsCommon = "1 mail  ←→ section  "
	userHints        = adminHintsCommon + "n new  t token  e on/off  a admin  x endpoint  d del  q quit"
	groupHints       = adminHintsCommon + "n new  d del  o open/close  a/r member  m/M manager  q quit"
	auditHints       = adminHintsCommon + "q quit"
	tokenHints       = "enter or esc closes"
	// mailTabHint starts the key hints of the mail for an administrator.
	mailTabHint = "2 admin  "
)

// sectionNames are the section titles in order.
var sectionNames = [sectionCount]string{"Users", "Groups", "Audit"}

// tabBar names the tabs, the open one highlighted; the Admin tab only for an administrator.
func (a app) tabBar() string {
	mail, admin := "Mail", adminTab
	if a.tab == tabAdmin {
		admin = currentFolderStyle.Render(admin)
	} else {
		mail = currentFolderStyle.Render(mail)
	}
	if !a.isAdmin() {
		return mail
	}
	return mail + " │ " + admin
}

// hints is the key hints line of what is open.
func (a app) hints() string {
	switch {
	case a.compose != nil:
		return a.compose.hints()
	case a.tab == tabMail && a.isAdmin():
		return mailTabHint + adminShortHints
	case a.tab == tabMail:
		return shortHints
	case a.adm.token != nil:
		return tokenHints
	}
	return [sectionCount]string{userHints, groupHints, auditHints}[a.adm.section]
}

// adminPane renders the Admin tab in h lines w cells wide, borders included.
func (a app) adminPane(w, h int) string {
	inner, rows := max(w-borderCells, 1), max(h-borderCells, 0)
	lines := []string{fit(a.sectionBar(), inner)}
	if a.adm.token != nil {
		lines = append(lines, tokenBox(*a.adm.token, inner)...)
	} else {
		lines = append(lines, a.sectionRows(inner, max(rows-1, 0))...)
	}
	return paneStyle.Render(strings.Join(padRows(lines, rows, inner)[:rows], "\n"))
}

// sectionBar names the sections, the open one highlighted.
func (a app) sectionBar() string {
	names := make([]string, len(sectionNames))
	for i, n := range sectionNames {
		if adminSection(i) == a.adm.section {
			n = currentFolderStyle.Render(n)
		}
		names[i] = n
	}
	return strings.Join(names, " │ ")
}

// tokenBox shows a new token once, w cells wide, the warning above it so a short screen
// that shows the token shows the warning too. The token is never cut: on a narrow screen it
// runs on over several lines.
func tokenBox(t issuedToken, w int) []string {
	lines := []string{fit("New token for "+safeLine(t.name)+":", w), fit(tokenWarning, w), ""}
	token := []rune(safeLine(t.token))
	for len(token) > w {
		lines, token = append(lines, string(token[:w])), token[w:]
	}
	return append(lines, string(token))
}

// sectionRows renders rows lines of the open section, each w cells wide.
func (a app) sectionRows(w, rows int) []string {
	v := a.adm
	if !v.loaded[v.section] {
		return []string{fit("loading…", w)}
	}
	var items []string
	switch v.section {
	case sectionUsers:
		for _, u := range v.users {
			items = append(items, userRow(u))
		}
	case sectionGroups:
		for _, g := range groupNames(v.dir) {
			items = append(items, groupRow(g, v.dir))
		}
	default:
		for _, e := range v.audit {
			items = append(items, auditRow(e))
		}
	}
	if len(items) == 0 {
		return []string{fit("(none)", w)}
	}
	var out []string
	for i := scrollTop(v.cursor, rows, len(items)); i < len(items) && len(out) < rows; i++ {
		out = append(out, fit(cursorMark(i == v.cursor)+items[i], w))
	}
	return out
}

// userRow is a user with rights, state and endpoints with when each was last seen.
func userRow(u api.UserInfo) string {
	row := safeLine(u.Name)
	if u.Admin {
		row += " [admin]"
	}
	if u.Disabled {
		row += " [disabled]"
	}
	eps := make([]string, len(u.Endpoints))
	for i, e := range u.Endpoints {
		eps[i] = safeLine(e.Name) + " (" + e.LastSeen.Local().Format(time.DateTime) + ")"
	}
	return row + "  endpoints: " + orNone(eps)
}

// groupNames are the groups of the directory, sorted.
func groupNames(dir api.Directory) []string {
	var names []string
	for g := range dir.Groups {
		names = append(names, g)
	}
	for g := range dir.GroupInfo {
		if !slices.Contains(names, g) {
			names = append(names, g)
		}
	}
	sort.Strings(names)
	return names
}

// groupRow is group g: open or closed, who may write when not anyone, and its managers (when the server tells them), members.
func groupRow(g string, dir api.Directory) string {
	row := safeLine(g)
	if info, ok := dir.GroupInfo[g]; ok {
		state := "closed"
		if info.Open {
			state = "open"
		}
		if note := model.PostMode(info.Post).Note(); note != "" {
			state += "; " + note
		}
		if info.MembersHidden {
			state += "; members hidden"
		}
		row += "  " + state + "  managers: " + orNone(safeLines(info.Managers))
		if len(dir.Groups[g]) == 0 && info.HiddenCount > 0 {
			return fmt.Sprintf("%s  members: %d (hidden)", row, info.HiddenCount)
		}
	}
	return row + "  members: " + orNone(safeLines(dir.Groups[g]))
}

// auditRow is an audit entry: time, actor ("(system)" for none), action, target, detail.
func auditRow(e api.AuditEntry) string {
	actor := safeLine(e.Actor)
	if actor == "" {
		actor = "(system)"
	}
	return strings.TrimRight(strings.Join([]string{e.Time.Local().Format(time.DateTime), actor,
		safeLine(e.Action), safeLine(e.Target), safeLine(e.Detail)}, " "), " ")
}

// safeLines makes each server-sourced name a safe line.
func safeLines(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = safeLine(n)
	}
	return out
}

// orNone joins names, or says there are none.
func orNone(names []string) string {
	if len(names) == 0 {
		return "-"
	}
	return strings.Join(names, ", ")
}

// adminPromptLine is the open prompt of the Admin tab as the status line shows it.
func (a app) adminPromptLine() string {
	p := a.adm.prompt
	if !p.typing {
		return p.question
	}
	return p.question + " " + safeLine(p.input) + "▏  (esc cancels)"
}
