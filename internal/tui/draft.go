package tui

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/shidoh/tamx/internal/localstore"
	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/safetext"
)

// keepTimeout bounds the last save when the program ends, so that a disk that does not answer
// cannot hold the terminal.
const keepTimeout = 2 * time.Second

// afterSave is what waits for a save of the draft.
type afterSave int

const (
	thenNothing afterSave = iota
	thenEdit
	thenQuit
)

// draftState is how the letter being written stands to the draft saved on disk.
type draftState struct {
	// letter numbers the letter among those of this run; key says whose draft it is, once known.
	letter int64
	key    localstore.DraftKey
	// on tells that the letter may be saved: a draft saved before was looked for, and none was
	// found or the person was asked about it.
	on bool
	// looking is true while a new form waits for that; early are the keys and pastes meanwhile.
	looking bool
	early   []tea.Msg
	// found is the saved draft the person is asked about, nil when none; restored tells that
	// the letter came from it.
	found    *localstore.Draft
	restored bool
	// dirty tells of changes not saved yet, ticking that the timer to save them runs.
	dirty, ticking bool
	// failed tells that the last save failed.
	failed bool
	// then is what waits for a save under way.
	then afterSave
}

// draftFoundMsg answers the look for a saved draft; err is fs.ErrNotExist without one.
type draftFoundMsg struct {
	gen    int
	letter int64
	draft  localstore.Draft
	err    error
}

// draftTickMsg is the time to save the letter.
type draftTickMsg struct {
	gen    int
	letter int64
}

// draftSavedMsg answers a save.
type draftSavedMsg struct {
	gen    int
	letter int64
	then   afterSave
	err    error
}

// draftRemovedMsg answers the removal of the draft of a letter sent or discarded.
type draftRemovedMsg struct {
	gen int
	err error
}

// letterContent is what of a letter is saved, as typed.
type letterContent struct {
	to, subject, body, attach string
	kind                      model.Kind
}

func (c composeForm) content() letterContent {
	return letterContent{to: c.to, subject: c.subject, body: c.body, attach: c.attach, kind: c.kind}
}

// toDraft is the letter as it is saved.
func (c composeForm) toDraft() localstore.Draft {
	d := localstore.Draft{To: splitList(c.to), Subject: c.subject, Body: c.body, Attach: splitList(c.attach), Kind: string(c.kind)}
	if c.reply != nil {
		d.Reply = &localstore.DraftReply{ID: c.reply.id, All: c.reply.all, Shown: c.reply.shown}
	}
	return d
}

// openForm shows form c and looks for a saved draft, about which the person is asked first.
func (a app) openForm(c composeForm) (app, tea.Cmd) {
	if a.drafts != nil {
		c.draft.letter = a.drafts.NewLetter()
	}
	a.compose = &c
	a, look := a.lookForDraft()
	if look != nil {
		opened := *a.compose
		opened.draft.looking = true
		a.compose = &opened
	}
	return a, look
}

// lookForDraft looks for the draft saved for the signed-in user, once it is known who that is.
// Until then the letter is not saved.
func (a app) lookForDraft() (app, tea.Cmd) {
	if a.compose == nil || a.drafts == nil || a.me == nil || a.me.Name == "" || a.compose.draft.key.User != "" {
		return a, nil
	}
	c := *a.compose
	acc := a.account()
	c.draft.key = localstore.DraftKey{Account: acc.Name, Server: acc.Server, User: a.me.Name}
	a.compose = &c
	load, gen, letter := a.drafts.Load(c.draft.key), a.gen, c.draft.letter
	return a, func() tea.Msg {
		d, err := load()
		return draftFoundMsg{gen: gen, letter: letter, draft: d, err: err}
	}
}

// onDraftFound asks about the draft found, or lets the letter be saved when there is none. A
// letter begun before it was known whose draft to look for is not saved over the draft, nor is
// a question put in the way of the typing.
func (a app) onDraftFound(msg draftFoundMsg) (app, tea.Cmd) {
	if a.compose == nil || a.compose.draft.letter != msg.letter {
		return a, nil
	}
	c := *a.compose
	early := c.draft.early
	c.draft.looking, c.draft.early = false, nil
	if msg.err == nil && c.drafted() {
		a.notice = aboutDraft(`Saved draft "`, msg.draft.Subject, `" is kept, so this letter is not saved`, a.lineWidth())
		a.compose = &c
		return a, nil
	}
	c.draft.on = true
	if msg.err == nil {
		c.draft.found = &msg.draft
		a.compose = &c
		return a, nil
	}
	a.compose = &c
	if !errors.Is(msg.err, fs.ErrNotExist) {
		a.notice = draftNotice("Saved draft not loaded: ", msg.err)
	}
	a, save := a.scheduleSave()
	cmds := []tea.Cmd{save}
	for _, m := range early {
		next, cmd := a.Update(m)
		a, cmds = next.(app), append(cmds, cmd)
	}
	return a, tea.Batch(cmds...)
}

// restoreKey answers whether to restore the saved draft: y or Y puts it into the form; n or
// enter starts afresh and esc closes the form, and both leave the draft on disk.
func (a app) restoreKey(k string) (app, tea.Cmd) {
	c := *a.compose
	switch k {
	case "y", "Y":
		return a.restoreDraft()
	case "n", "N", "enter":
		c.draft.found = nil
		a.compose = &c
	case "esc":
		a.compose = nil
	}
	return a, nil
}

// restoreDraft fills the form from the draft found.
func (a app) restoreDraft() (app, tea.Cmd) {
	old, d := *a.compose, a.compose.draft.found
	c := composeForm{to: strings.Join(d.To, ", "), subject: d.Subject, body: d.Body, attach: strings.Join(d.Attach, ", "),
		kind: model.Kind(d.Kind), field: fieldBody, dir: old.dir, dirErr: old.dirErr, draft: old.draft}
	c.draft.found, c.draft.restored = nil, true
	if d.Reply != nil {
		c.reply = &replyTo{id: d.Reply.ID, all: d.Reply.All, shown: d.Reply.Shown}
	} else if c.to == "" {
		c.field = fieldTo
	}
	a.compose = &c
	if c.reply == nil && old.reply != nil {
		return a, a.loadDirectory() // a reply had no use for it
	}
	return a, nil
}

// letterUpdate runs fn, which may change the letter, and starts the timer to save it if it did.
func (a app) letterUpdate(fn func(app) (app, tea.Cmd)) (app, tea.Cmd) {
	before := a.compose
	a, cmd := fn(a)
	if before == nil || a.compose == nil || a.compose.content() == before.content() {
		return a, cmd
	}
	c := *a.compose
	c.draft.dirty = true
	a.compose = &c
	a, save := a.scheduleSave()
	return a, tea.Batch(cmd, save)
}

// scheduleSave starts the timer to save the letter's changes unless it runs already.
func (a app) scheduleSave() (app, tea.Cmd) {
	c := *a.compose
	if !c.draft.on || !c.draft.dirty || c.draft.ticking {
		return a, nil
	}
	c.draft.ticking = true
	a.compose = &c
	gen, letter := a.gen, c.draft.letter
	return a, tea.Tick(a.opts.DraftDelay, func(time.Time) tea.Msg { return draftTickMsg{gen: gen, letter: letter} })
}

// onDraftTick saves the changes made since the last save.
func (a app) onDraftTick(msg draftTickMsg) (app, tea.Cmd) {
	if a.compose == nil || a.compose.draft.letter != msg.letter {
		return a, nil
	}
	c := *a.compose
	c.draft.ticking = false
	a.compose = &c
	if !c.draft.dirty {
		return a, nil
	}
	return a.saveDraft(thenNothing)
}

// saveDraft saves the letter, or removes its draft when all text was deleted again; then waits
// for the answer.
func (a app) saveDraft(then afterSave) (app, tea.Cmd) {
	c := *a.compose
	c.draft.dirty = false
	if then != thenNothing {
		c.draft.then = then
	}
	a.compose = &c
	save, gen, letter := a.noteDraft(), a.gen, c.draft.letter
	return a, func() tea.Msg { return draftSavedMsg{gen: gen, letter: letter, then: then, err: save()} }
}

// noteDraft asks the store to bring the draft on disk up to the letter.
func (a app) noteDraft() func() error {
	c := a.compose
	if !c.drafted() {
		return a.drafts.Remove(c.draft.key, c.draft.letter, c.draft.restored)
	}
	return a.drafts.Save(c.draft.key, c.draft.letter, c.toDraft())
}

// onDraftSaved tells once that saving failed, and goes on with what waited for the save. The
// editor opens either way; quitting would lose the letter, so that question is asked again.
func (a app) onDraftSaved(msg draftSavedMsg) (app, tea.Cmd) {
	if a.compose == nil || a.compose.draft.letter != msg.letter {
		if msg.then == thenQuit { // the letter was sent meanwhile
			return a, tea.Quit
		}
		return a, nil
	}
	c := *a.compose
	if msg.err != nil && !c.draft.failed {
		a.notice = draftNotice("Draft not saved: ", msg.err)
	}
	c.draft.failed = msg.err != nil
	waited := msg.then != thenNothing && c.draft.then == msg.then
	if waited {
		c.draft.then = thenNothing
	}
	a.compose = &c
	switch {
	case waited && msg.then == thenEdit:
		return a.editBody()
	case waited && !(c.draft.failed && c.drafted()):
		return a, tea.Quit
	}
	return a, nil
}

// closeForm closes the form of a letter that is no longer wanted as a draft: sent, discarded
// or empty.
func (a app) closeForm() (app, tea.Cmd) {
	d := a.compose.draft
	a.compose = nil
	if !d.on {
		return a, nil
	}
	remove, gen := a.drafts.Remove(d.key, d.letter, d.restored), a.gen
	return a, func() tea.Msg { return draftRemovedMsg{gen: gen, err: remove()} }
}

func (a app) onDraftRemoved(msg draftRemovedMsg) app {
	if msg.err == nil {
		return a
	}
	notice := draftNotice("Draft not removed: ", msg.err)
	if a.notice != "" {
		notice = a.notice + " · " + notice
	}
	a.notice = notice
	return a
}

// keepLetter saves the letter still open in final, the model the program ended with, and
// finishes the file work under way. Quitting with ctrl+c has saved it already; this is for a
// program ended by a signal, when nobody is left to tell of a failure.
func keepLetter(final tea.Model) {
	a, ok := final.(app)
	if !ok || a.drafts == nil {
		return
	}
	if a.compose != nil && a.compose.draft.on && (a.compose.draft.dirty || a.compose.drafted()) {
		_ = a.noteDraft()
	}
	done := make(chan struct{})
	go func() { defer close(done); a.drafts.Flush() }()
	select {
	case <-done:
	case <-time.After(keepTimeout):
	}
}

// lineWidth is the width of the status line.
func (a app) lineWidth() int { w, _ := a.size(); return w }

// aboutDraft names a draft by its subject between before and after, the subject cut so that
// the line fits w cells.
func aboutDraft(before, subject, after string, w int) string {
	if subject = safeLine(subject); subject == "" {
		subject = "(no subject)"
	}
	return before + ansi.Truncate(subject, max(w-ansi.StringWidth(before+after), 1), "…") + after
}

// draftNotice is what went wrong with a draft as one safe line, without the path of its file.
func draftNotice(what string, err error) string {
	var pathErr *os.PathError
	var linkErr *os.LinkError
	switch {
	case errors.Is(err, localstore.ErrDraftDamaged):
		err = localstore.ErrDraftDamaged
	case errors.As(err, &pathErr):
		err = pathErr.Err
	case errors.As(err, &linkErr):
		err = linkErr.Err
	}
	return safetext.Line(what+err.Error(), maxStatusRunes)
}
