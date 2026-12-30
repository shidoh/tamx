package tui

import (
	"context"
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/mcpserver"
	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/safetext"
	"github.com/shidoh/tamx/internal/store"
)

// promptKind is what an open prompt asks.
type promptKind int

const (
	promptDelete   promptKind = iota // delete this letter (own copy)? y/N
	promptEveryone                   // delete for everyone? y/N
	promptMove                       // the folder to move to
	promptMute                       // what to mute: sender, group or thread
	promptArchive                    // a group letter cannot be deleted: archive it? y/N
	promptClose                      // close the thread: the note, which may stay empty
	promptReopen                     // open the closed thread again? y/N
	promptSearch                     // the words to search every folder for
)

// maxCloseNoteRunes caps the note typed when closing a thread, as the server does.
const maxCloseNoteRunes = store.MaxThreadNoteRunes

// letterRef is the letter an action applies to, with what a mute rule is built from.
type letterRef struct {
	id      int64
	subject string
	from    string
	groups  []string
	thread  int64
	// closed tells that the letter's thread is closed, as the view last showed it.
	closed bool
}

// prompt is the question on the status line; while it is open it takes every key.
type prompt struct {
	kind   promptKind
	target letterRef
	// input is the folder (promptMove), the note (promptClose) or the words (promptSearch) typed
	// so far; err is why a folder or the words were refused.
	input, err string
}

// actionMsg answers an action on letter id; gone tells that the letter left the view, so an
// open pane of it closes.
type actionMsg struct {
	gen  int
	id   int64
	gone bool
	// threadAction tells that the action changed the state of thread (0 on servers that number
	// no threads), so an open letter of it is read again.
	threadAction bool
	thread       int64
	err          error
}

// isActionKey says whether k starts an action on a letter.
func isActionKey(k string) bool { return k == "d" || k == "D" || k == "m" || k == "M" }

// target is the letter an action applies to: the open one while its pane has focus, else the
// one under the list cursor when the list has focus.
func (a app) target() (letterRef, bool) {
	if a.open != nil && (a.focus == focusLetter || a.focus == focusAttachments) {
		o := a.open
		return letterRef{id: o.msg.ID, subject: o.msg.Subject, from: o.msg.From, groups: o.groups, thread: o.msg.ThreadID, closed: o.msg.Closed != nil}, true
	}
	if a.focus != focusList || len(a.list.Messages) == 0 || a.folder == threadsView {
		return letterRef{}, false
	}
	h := a.list.Messages[a.cursor]
	return letterRef{id: h.ID, subject: h.Subject, from: h.From, groups: h.Groups, thread: h.ThreadID, closed: h.Closed}, true
}

// threadTarget is the thread x applies to: in the Threads view the one under the cursor, named
// by its newest letter; elsewhere the thread of the letter an action applies to.
func (a app) threadTarget() (letterRef, bool) {
	if a.folder == threadsView && a.focus == focusList && a.threadView == nil {
		if a.cursor >= len(a.threads) {
			return letterRef{}, false
		}
		t := a.threads[a.cursor]
		return letterRef{id: t.Last.ID, thread: t.ID, closed: t.Closed}, true
	}
	return a.target()
}

// closeKey handles x: it asks for a note to close the thread in reach, or whether to open a
// closed one again; ok is false when no thread is in reach.
func (a app) closeKey() (app, bool) {
	t, ok := a.threadTarget()
	if !ok {
		return a, false
	}
	kind := promptClose
	if t.closed {
		kind = promptReopen
	}
	a.prompt = &prompt{kind: kind, target: t}
	return a, true
}

// actionKey handles d, D, m and M; ok is false when no letter is in reach of the key.
func (a app) actionKey(k string) (m app, cmd tea.Cmd, ok bool) {
	t, ok := a.target()
	if !ok {
		return a, nil, false
	}
	kinds := map[string]promptKind{"d": promptDelete, "D": promptEveryone, "m": promptMove, "M": promptMute}
	a.prompt = &prompt{kind: kinds[k], target: t}
	return a, nil, true
}

// runAction runs fn against the mailbox and answers with an actionMsg for letter id.
func (a app) runAction(id int64, gone bool, fn func(context.Context, Mailbox) error) tea.Cmd {
	mail, gen := a.mail(), a.gen
	return func() tea.Msg {
		ctx, cancel := a.call()
		defer cancel()
		return actionMsg{gen: gen, id: id, gone: gone, err: fn(ctx, mail)}
	}
}

// promptKey handles a key while a prompt is open; ctrl+c still quits.
func (a app) promptKey(msg tea.KeyPressMsg) (app, tea.Cmd) {
	k := keyOf(msg)
	switch k {
	case "ctrl+c":
		return a, tea.Quit
	case "esc":
		a.prompt = nil
		return a, nil
	}
	p := *a.prompt
	switch p.kind {
	case promptDelete, promptEveryone:
		return a.confirmKey(p.target, p.kind == promptEveryone, k)
	case promptArchive:
		return a.archiveKey(p.target, k)
	case promptMove:
		return a.moveKey(p, msg)
	case promptClose:
		return a.closeNoteKey(p, msg)
	case promptReopen:
		return a.reopenKey(p.target, k)
	case promptSearch:
		return a.searchKey(p, msg)
	}
	return a.muteKey(p.target, k)
}

// confirmKey answers a delete question about letter t, captured when it was asked: only y or
// Y deletes (for everyone, or only this user's copy); n or enter backs out.
func (a app) confirmKey(t letterRef, everyone bool, k string) (app, tea.Cmd) {
	switch k {
	case "y", "Y":
		a.prompt = nil
		return a, a.runAction(t.id, true, func(ctx context.Context, mail Mailbox) error {
			_, err := mail.Delete(ctx, api.DeleteRequest{IDs: []int64{t.id}, Everyone: everyone})
			return err
		})
	case "n", "N", "enter":
		a.prompt = nil
	}
	return a, nil
}

// archiveKey answers the offer to archive group letter t: y or Y moves it to Archive.
func (a app) archiveKey(t letterRef, k string) (app, tea.Cmd) {
	switch k {
	case "y", "Y":
		a.prompt = nil
		return a, a.runAction(t.id, true, func(ctx context.Context, mail Mailbox) error {
			_, err := mail.Move(ctx, []int64{t.id}, nil, archiveFolder)
			return err
		})
	case "n", "N", "enter":
		a.prompt = nil
	}
	return a, nil
}

// moveKey edits the folder name; enter moves the letter once the name is valid, else the
// prompt stays open with the reason.
func (a app) moveKey(p prompt, msg tea.KeyPressMsg) (app, tea.Cmd) {
	switch k := msg.String(); {
	case k == "enter":
		if err := model.ValidateFolder(p.input); err != nil {
			p.err = err.Error()
			a.prompt = &p
			return a, nil
		}
		a.prompt = nil
		id, folder := p.target.id, p.input
		return a, a.runAction(id, true, func(ctx context.Context, mail Mailbox) error {
			_, err := mail.Move(ctx, []int64{id}, nil, folder)
			return err
		})
	case k == "backspace":
		if r := []rune(p.input); len(r) > 0 {
			p.input = string(r[:len(r)-1])
		}
	case msg.Text != "":
		p.input += msg.Text
	default:
		return a, nil
	}
	p.err = ""
	a.prompt = &p
	return a, nil
}

// closeNoteKey edits the note; enter closes the thread with it, empty or not.
func (a app) closeNoteKey(p prompt, msg tea.KeyPressMsg) (app, tea.Cmd) {
	switch k := msg.String(); {
	case k == "enter":
		a.prompt = nil
		t, note := p.target, strings.TrimSpace(p.input)
		return a, a.runThreadAction(t, func(ctx context.Context, mail Mailbox) error {
			return mail.CloseThread(ctx, t.id, note)
		})
	case k == "backspace":
		if r := []rune(p.input); len(r) > 0 {
			p.input = string(r[:len(r)-1])
		}
	case msg.Text != "":
		if r := []rune(p.input + msg.Text); len(r) > maxCloseNoteRunes {
			p.input = string(r[:maxCloseNoteRunes])
		} else {
			p.input += msg.Text
		}
	}
	a.prompt = &p
	return a, nil
}

// reopenKey answers whether to open closed thread t again: only y or Y does.
func (a app) reopenKey(t letterRef, k string) (app, tea.Cmd) {
	switch k {
	case "y", "Y":
		a.prompt = nil
		return a, a.runThreadAction(t, func(ctx context.Context, mail Mailbox) error {
			return mail.ReopenThread(ctx, t.id)
		})
	case "n", "N", "enter":
		a.prompt = nil
	}
	return a, nil
}

// runThreadAction runs fn, which changes the state of thread t, against the mailbox.
func (a app) runThreadAction(t letterRef, fn func(context.Context, Mailbox) error) tea.Cmd {
	mail, gen := a.mail(), a.gen
	return func() tea.Msg {
		ctx, cancel := a.call()
		defer cancel()
		return actionMsg{gen: gen, id: t.id, threadAction: true, thread: t.thread, err: fn(ctx, mail)}
	}
}

// muteChoices are the conditions a mute of letter t can use, by the key that picks them.
func muteChoices(t letterRef) map[string]api.Rule {
	choices := map[string]api.Rule{}
	if t.from != "" {
		choices["s"] = api.Rule{From: t.from}
	}
	if len(t.groups) > 0 {
		choices["g"] = api.Rule{To: t.groups[0]}
	}
	if t.thread != 0 {
		choices["t"] = api.Rule{ThreadID: t.thread}
	}
	return choices
}

// muteKey adds the mute rule picked by k; a key that is not offered does nothing.
func (a app) muteKey(t letterRef, k string) (app, tea.Cmd) {
	rule, ok := muteChoices(t)[k]
	if !ok {
		return a, nil
	}
	a.prompt = nil
	return a, a.runAction(t.id, false, func(ctx context.Context, mail Mailbox) error {
		_, err := mail.AddRule(ctx, mcpserver.SilenceRule(rule, false))
		return err
	})
}

// onAction shows a refusal on the status line; after a success the view reloads and a letter
// that left it closes its pane.
func (a app) onAction(msg actionMsg) (app, tea.Cmd) {
	var apiErr *client.APIError
	if errors.As(msg.err, &apiErr) && apiErr.Code == api.CodeGroupLetter {
		a.prompt = &prompt{kind: promptArchive, target: letterRef{id: msg.id}}
		return a, nil
	}
	if msg.err != nil {
		a.actionConn = actionStatus(msg.err)
		return a, nil
	}
	a.actionConn = ""
	if msg.gone && a.opening == msg.id {
		a.opening = 0
	}
	if msg.gone && a.open != nil && a.open.msg.ID == msg.id {
		a.open = nil
		if a.focus == focusLetter || a.focus == focusAttachments {
			a.focus = focusList
		}
	}
	if msg.gone && a.search != nil && a.search.open != nil && a.search.open.msg.ID == msg.id {
		sv := *a.search
		sv.open = nil
		a.search = &sv
	}
	if msg.threadAction && a.open != nil && (a.open.msg.ID == msg.id || (msg.thread != 0 && a.open.msg.ThreadID == msg.thread)) {
		a, cmd := a.reload()
		return a, tea.Batch(cmd, a.refreshOpen())
	}
	return a.reload()
}

// refreshOpen reads the open letter again, so its header shows what changed in its thread;
// focus stays where it is and the letter is not marked read again.
func (a app) refreshOpen() tea.Cmd {
	id, mail, gen := a.open.msg.ID, a.mail(), a.gen
	return func() tea.Msg {
		ctx, cancel := a.call()
		defer cancel()
		m, err := mail.Get(ctx, id)
		return letterMsg{gen: gen, id: id, msg: m, err: err, refresh: true}
	}
}

// reload loads the open view and counts every folder again, after a change made from the TUI.
func (a app) reload() (app, tea.Cmd) {
	a = a.startLoad()
	a.counting = true
	return a, tea.Batch(a.loadView(), a.countUnread(countedFolders(a.folders())))
}

// actionStatus is the server's refusal, or the failure of the call, as one safe line.
func actionStatus(err error) string {
	var apiErr *client.APIError
	if errors.As(err, &apiErr) {
		return connStatus(err)
	}
	return safetext.Line(err.Error(), maxStatusRunes)
}

// aboutLetter puts the number and subject of letter t before question. The subject is cut, and
// on a very narrow screen the name left out, so that the question stays whole.
func (a app) aboutLetter(t letterRef, question string) string {
	w, _ := a.size()
	ref := mcpserver.Ref("", t.id)
	room := w - ansi.StringWidth(ref+` "": `+question)
	if subject := ansi.Truncate(safeLine(t.subject), max(room, 0), "…"); subject != "" && subject != "…" {
		return ref + ` "` + subject + `": ` + question
	}
	if line := ref + ": " + question; ansi.StringWidth(line) <= w {
		return line
	}
	return question
}

// promptLine is the open prompt as the status line shows it.
func (a app) promptLine() string {
	p := a.prompt
	switch p.kind {
	case promptDelete:
		return a.aboutLetter(p.target, "Delete this letter? y/N")
	case promptEveryone:
		return a.aboutLetter(p.target, "Delete for everyone? y/N")
	case promptArchive:
		return "Group letters can be archived, not deleted (the group's manager deletes them). Archive it? y/N"
	case promptClose:
		return "Close the thread, note (optional): " + safetext.Line(p.input, maxCloseNoteRunes) + "▏  (enter closes, esc cancels)"
	case promptReopen:
		return "Reopen the thread? y/N"
	case promptSearch:
		w, _ := a.size()
		return searchPromptLine(*p, w)
	case promptMove:
		line := "Move to folder: " + safetext.Line(p.input, maxFieldRunes) + "▏"
		if p.err != "" {
			line += "  (" + safetext.Line(p.err, maxStatusRunes) + ")"
		}
		return line
	}
	names := map[string]string{"s": "sender", "g": "group", "t": "thread"}
	choices := muteChoices(p.target)
	var offered []string
	for _, k := range []string{"s", "g", "t"} {
		if _, ok := choices[k]; ok {
			offered = append(offered, k+" "+names[k])
		}
	}
	if len(offered) == 0 {
		return "Nothing to mute by  (esc cancels)"
	}
	return "Mute: " + strings.Join(offered, " / ") + "  (esc cancels)"
}
