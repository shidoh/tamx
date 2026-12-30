package tui

import (
	"context"
	"errors"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/shidoh/tamx/internal/accounts"
	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/mcpserver"
	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/safetext"
)

const (
	// sendClient is what a letter from the TUI is sent as, the same as from the CLI.
	sendClient = "cli"
	// maxErrorLines caps a send error on screen; its end, which says what to do, is kept.
	maxErrorLines = 3
	// minBodyLines is the Body label and one line of text.
	minBodyLines = 2
)

var errNoRecipient = errors.New("a recipient is required")

// composeField is a field of the compose form.
type composeField int

const (
	fieldTo composeField = iota
	fieldSubject
	fieldAttach
	fieldBody
)

// replyTo is the letter a reply answers and the recipients shown for it.
type replyTo struct {
	id    int64
	all   bool
	shown []string
}

// composeForm is the letter being written; while it is open it takes every key.
type composeForm struct {
	// to and attach are comma-separated; body may hold several lines.
	to, subject, body, attach string
	field                     composeField
	// kind says whether an answer is expected.
	kind model.Kind
	// reply is the letter answered, nil for a new letter; its recipients are not editable.
	reply *replyTo
	// startSubject is the subject the form opened with, so that only typing counts as a draft.
	startSubject string
	// dir offers recipients once Directory answered; dirErr says why it did not.
	dir    *api.Directory
	dirErr string
	// matches are the recipients the last tab offered, matchAt the one put into To after base.
	matches []string
	matchAt int
	base    string
	// sending is true while the letter is under way; discarding while "Discard letter?" is asked
	// and quitting while ctrl+c asks whether to quit.
	sending, discarding, quitting bool
	// err is why the last send or editor run failed.
	err string
	// draft is how the letter stands to the draft saved on disk.
	draft draftState
}

// directoryMsg answers Directory for recipient completion.
type directoryMsg struct {
	gen int
	dir api.Directory
	err error
}

// sentMsg answers sending the letter.
type sentMsg struct {
	gen int
	ref api.MessageRef
	err error
}

// newLetter opens the form for a new letter and loads the directory for completion.
func (a app) newLetter() (app, tea.Cmd) {
	a, look := a.openForm(composeForm{field: fieldTo, kind: model.KindInfo})
	return a, tea.Batch(look, a.loadDirectory())
}

// loadDirectory asks for the recipients to complete.
func (a app) loadDirectory() tea.Cmd {
	mail, gen := a.mail(), a.gen
	return func() tea.Msg {
		ctx, cancel := a.call()
		defer cancel()
		dir, err := mail.Directory(ctx)
		return directoryMsg{gen: gen, dir: dir, err: err}
	}
}

// reply opens the form for a reply to the open letter, to everyone on it when all, else to its
// sender; the recipients are shown, the server picks them.
func (a app) reply(all bool) (app, tea.Cmd) {
	m := a.open.msg
	shown := []string{m.From}
	if all {
		for _, r := range m.To {
			if !slices.Contains(shown, r) {
				shown = append(shown, r)
			}
		}
	}
	subject := mcpserver.ReplySubject(m.Subject)
	return a.openForm(composeForm{field: fieldBody, kind: model.KindInfo, subject: subject, startSubject: subject,
		reply: &replyTo{id: m.ID, all: all, shown: shown}})
}

// onDirectory keeps the directory for completion.
func (a app) onDirectory(msg directoryMsg) app {
	if a.compose == nil {
		return a
	}
	c := *a.compose
	if msg.err != nil {
		c.dirErr = connStatus(msg.err)
	} else {
		dir := msg.dir
		c.dir, c.dirErr = &dir, ""
	}
	a.compose = &c
	return a
}

// composeKey handles a key while the form is open.
func (a app) composeKey(msg tea.KeyPressMsg) (app, tea.Cmd) {
	k := keyOf(msg)
	c := *a.compose
	switch {
	case c.draft.looking && (len(c.draft.early) > 0 || (k != "esc" && k != "ctrl+c")):
		// A discard or quit must see any text already typed.
		c.draft.early = append(slices.Clone(c.draft.early), msg)
		a.compose = &c
		return a, nil
	case k == "ctrl+c":
		return a.interruptLetter()
	case c.draft.then != thenNothing:
		return a, nil // the editor opens or the program ends in a moment
	case c.quitting:
		return a.quitKey(k)
	case c.discarding:
		return a.discardKey(k)
	case c.draft.found != nil:
		return a.restoreKey(k)
	case c.sending:
		return a, nil
	}
	if k != "tab" {
		c.matches = nil
	}
	switch k {
	case "esc":
		if !c.drafted() {
			return a.closeForm()
		}
		c.discarding = true
	case "ctrl+s":
		a.compose = &c
		return a.sendLetter()
	case "ctrl+e":
		a.compose = &c
		if c.draft.on && c.drafted() {
			return a.saveDraft(thenEdit)
		}
		return a.editBody()
	case "ctrl+r":
		c.kind = c.otherKind()
	case "tab":
		c = c.tab()
	case "shift+tab":
		c.field = c.nextField(-1)
	case "enter":
		if c.field == fieldBody {
			c = c.typed("\n")
		} else {
			c.field = c.nextField(1)
		}
	case "backspace":
		if r := []rune(c.value()); len(r) > 0 {
			c = c.with(string(r[:len(r)-1]))
		}
	default:
		c = c.typed(msg.Text)
	}
	a.compose = &c
	return a, nil
}

// interruptLetter handles ctrl+c: with a letter in the form it asks before quitting, and saves
// the draft meanwhile, so that the question tells whether it is kept. A second one quits, and a
// third does not wait for the save.
func (a app) interruptLetter() (app, tea.Cmd) {
	c := *a.compose
	switch {
	case c.draft.then == thenQuit:
		return a, tea.Quit
	case c.quitting:
		return a.quitLetter()
	case !c.sending && !c.drafted():
		if c.draft.on && c.draft.dirty { // the text deleted again may be on disk still
			return a.saveDraft(thenQuit)
		}
		return a, tea.Quit
	}
	c.quitting, c.discarding, c.draft.then = true, false, thenNothing
	a.compose = &c
	if !c.draft.on {
		return a, nil
	}
	return a.saveDraft(thenNothing)
}

// quitLetter quits, once the draft is saved if it can be.
func (a app) quitLetter() (app, tea.Cmd) {
	if !a.compose.keepsDraft() {
		return a, tea.Quit
	}
	return a.saveDraft(thenQuit)
}

// keepsDraft tells whether the letter is on disk after quitting, as far as is known.
func (c composeForm) keepsDraft() bool { return c.draft.on && !c.draft.failed }

// discardKey answers Discard letter?: only y or Y closes the form; n, enter or esc go back to it.
func (a app) discardKey(k string) (app, tea.Cmd) {
	switch k {
	case "y", "Y":
		return a.closeForm()
	case "n", "N", "enter", "esc":
		c := *a.compose
		c.discarding = false
		a.compose = &c
	}
	return a, nil
}

// quitKey answers whether to quit: only y or Y quits; n, enter or esc go back to the form.
func (a app) quitKey(k string) (app, tea.Cmd) {
	switch k {
	case "y", "Y":
		return a.quitLetter()
	case "n", "N", "enter", "esc":
		c := *a.compose
		c.quitting = false
		a.compose = &c
	}
	return a, nil
}

// question is what the form asks on the status line, w cells wide; empty when nothing.
func (c composeForm) question(w int) string {
	switch {
	case c.quitting && c.sending:
		return "Letter is still being sent. Quit anyway? y/N"
	case c.quitting && c.keepsDraft():
		return "Quit? The letter is kept as a draft. y/N"
	case c.quitting:
		return "Draft not saved. Quit and lose it? y/N"
	case c.discarding:
		return "Discard letter? y/N"
	case c.draft.found != nil:
		return aboutDraft(`Restore the saved draft "`, c.draft.found.Subject, `"? y/N`, w)
	}
	return ""
}

// onPaste adds pasted text to the field with focus; a one-line field gets it as one line.
func (a app) onPaste(msg tea.PasteMsg) app {
	if a.compose == nil || a.compose.sending || a.compose.draft.then != thenNothing || a.compose.question(0) != "" {
		return a
	}
	c := *a.compose
	if c.draft.looking {
		c.draft.early = append(slices.Clone(c.draft.early), msg)
		a.compose = &c
		return a
	}
	text := msg.Content
	if c.field != fieldBody {
		text = strings.Join(strings.Fields(text), " ")
	}
	c.matches = nil
	c = c.typed(text)
	a.compose = &c
	return a
}

// drafted tells whether anything was typed.
func (c composeForm) drafted() bool {
	return c.to != "" || c.subject != c.startSubject || c.body != "" || c.attach != ""
}

// otherKind is the kind ctrl+r switches to.
func (c composeForm) otherKind() model.Kind {
	if c.kind == model.KindRequest {
		return model.KindInfo
	}
	return model.KindRequest
}

// kindLine names the kind of the letter and what it asks of the reader.
func (c composeForm) kindLine() string {
	meaning := "no answer needed"
	if c.kind == model.KindRequest {
		meaning = "an answer is expected"
	}
	return "  Kind: " + string(c.kind) + ", " + meaning + "  (ctrl+r: " + string(c.otherKind()) + ")"
}

// hints is the last line of the screen while a letter is being written.
func (c composeForm) hints() string {
	return "ctrl+s send " + string(c.kind) + "  ctrl+r kind  ctrl+e editor  tab complete/next  shift+tab back  enter next/newline  esc discard"
}

// fields are the editable fields in order; a reply has no To.
func (c composeForm) fields() []composeField {
	if c.reply != nil {
		return []composeField{fieldSubject, fieldAttach, fieldBody}
	}
	return []composeField{fieldTo, fieldSubject, fieldAttach, fieldBody}
}

// nextField is the field d steps from the one with focus, staying within the form.
func (c composeForm) nextField(d int) composeField {
	fields := c.fields()
	return fields[clamp(slices.Index(fields, c.field)+d, len(fields))]
}

// value is the text of the field with focus.
func (c composeForm) value() string {
	switch c.field {
	case fieldTo:
		return c.to
	case fieldSubject:
		return c.subject
	case fieldBody:
		return c.body
	}
	return c.attach
}

// with returns the form with s as the text of the field with focus.
func (c composeForm) with(s string) composeForm {
	switch c.field {
	case fieldTo:
		c.to = s
	case fieldSubject:
		c.subject = s
	case fieldBody:
		c.body = s
	default:
		c.attach = s
	}
	return c
}

// typed returns the form with s added to the field with focus.
func (c composeForm) typed(s string) composeForm { return c.with(c.value() + s) }

// tab completes the recipient being typed in To, or cycles the matches; anywhere else, or with
// nothing to complete, it moves to the next field.
func (c composeForm) tab() composeForm {
	if c.field == fieldTo && len(c.matches) > 1 {
		c.matchAt = (c.matchAt + 1) % len(c.matches)
		c.to = c.base + c.matches[c.matchAt]
		return c
	}
	if c.field == fieldTo {
		if next, ok := c.complete(); ok {
			return next
		}
	}
	c.matches, c.field = nil, c.nextField(1)
	return c
}

// complete puts the first recipient matching the name being typed in To into it; ok is false
// with nothing typed, no match, or only the name already typed matching.
func (c composeForm) complete() (composeForm, bool) {
	base, name := "", c.to
	if i := strings.LastIndex(c.to, ","); i >= 0 {
		base, name = c.to[:i+1], c.to[i+1:]
	}
	typed := strings.TrimLeft(name, " ")
	base += name[:len(name)-len(typed)]
	var matches []string
	for _, cand := range c.candidates() {
		if strings.HasPrefix(strings.ToLower(cand), strings.ToLower(typed)) {
			matches = append(matches, cand)
		}
	}
	if typed == "" || len(matches) == 0 || (len(matches) == 1 && strings.EqualFold(matches[0], typed)) {
		return c, false
	}
	c.base, c.matches, c.matchAt = base, matches, 0
	c.to = base + matches[0]
	return c, true
}

// candidates are the recipients the directory offers: users, their endpoints and groups.
func (c composeForm) candidates() []string {
	if c.dir == nil {
		return nil
	}
	out := slices.Clone(c.dir.Users)
	for user, endpoints := range c.dir.Endpoints {
		for _, e := range endpoints {
			out = append(out, user+"+"+e)
		}
	}
	for g := range c.dir.Groups {
		out = append(out, g)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// request is the letter to send and the files to upload first; err is what the server would
// refuse anyway.
func (c composeForm) request() (api.SendRequest, []string, error) {
	files := splitList(c.attach)
	r := api.SendRequest{Subject: c.subject, Body: c.body, Kind: string(c.kind), Client: sendClient}
	if c.reply != nil {
		id := c.reply.id
		r.InReplyTo, r.ReplyAll = &id, c.reply.all
	} else {
		r.To = splitList(c.to)
		if len(r.To) == 0 {
			return r, nil, errNoRecipient
		}
		if err := accounts.CheckRecipientTeams(r.To); err != nil {
			return r, nil, err
		}
	}
	return r, files, mcpserver.CheckLetter(c.subject, c.body, len(files), c.reply != nil)
}

// splitList splits a comma-separated field, trimming every element and dropping empty ones.
func splitList(s string) []string {
	var out []string
	for _, e := range strings.Split(s, ",") {
		if e = strings.TrimSpace(e); e != "" {
			out = append(out, e)
		}
	}
	return out
}

// sendLetter uploads the attachments, then sends the letter; the form stays open until the
// server answers.
func (a app) sendLetter() (app, tea.Cmd) {
	c := *a.compose
	req, files, err := c.request()
	if err != nil {
		c.err = err.Error()
		a.compose = &c
		return a, nil
	}
	c.sending, c.err = true, ""
	a.compose = &c
	mail, parent, gen := a.mail(), a.opts.Context, a.gen
	deliver := func() tea.Msg {
		atts, err := uploadFiles(parent, mail, files)
		if err != nil {
			return sentMsg{gen: gen, err: err}
		}
		req.Attachments = atts
		ref, err := mail.SendRetry(parent, apiTimeout, req)
		return sentMsg{gen: gen, ref: ref, err: err}
	}
	if !c.draft.on {
		return a, deliver
	}
	a, save := a.saveDraft(thenNothing) // the outcome may stay unknown
	return a, tea.Batch(save, deliver)
}

// uploadFiles uploads the files within the server's attachment size, as the CLI does.
func uploadFiles(parent context.Context, mail Mailbox, files []string) ([]api.AttachmentRef, error) {
	if len(files) == 0 {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(parent, transferTimeout)
	defer cancel()
	v, err := mail.Version(ctx)
	if err != nil {
		return nil, err
	}
	refs := make([]api.AttachmentRef, 0, len(files))
	for _, f := range files {
		ref, err := mail.UploadFile(ctx, f, v.MaxAttachment)
		if err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}
	return refs, nil
}

// onSent closes the form and reloads the view after a send; after a failure the form stays
// filled and says why.
func (a app) onSent(msg sentMsg) (app, tea.Cmd) {
	if a.compose == nil {
		return a, nil
	}
	if msg.err != nil {
		c := *a.compose
		c.sending, c.err = false, sendStatus(msg.err)
		a.compose = &c
		return a, nil
	}
	a, remove := a.closeForm()
	a.notice = safetext.Line("Sent "+mcpserver.Ref(a.team(), msg.ref.ID), maxStatusRunes)
	a, load := a.reload()
	return a, tea.Batch(remove, load)
}

// sendStatus is why a send failed as one safe line, kept whole: a "delivery status unknown"
// error tells to check Sent before sending again.
func sendStatus(err error) string {
	var apiErr *client.APIError
	if errors.As(err, &apiErr) {
		return connStatus(err)
	}
	return safetext.Line(err.Error(), 0)
}

// team is the team of the open account, from /me when the config does not name it.
func (a app) team() string {
	if t := a.account().Team; t != "" || a.me == nil {
		return t
	}
	return a.me.Team
}

// composePane renders the form in its border on a screen w cells wide, in h lines. On a short
// screen how sending went is kept first, then the fields, the Body label and the end of the body.
func (a app) composePane(w, h int) string {
	c := a.compose
	rows, w := max(h-borderCells, 0), max(w-borderCells, 1)
	status := c.statusLines(w)
	status = status[max(len(status)-rows, 0):]
	room := rows - len(status)
	head := c.headLines()
	if len(head)+minBodyLines < room { // else the hints alone name the kind
		head = append(head, c.kindLine())
	}
	head = head[:min(len(head), room)]
	room -= len(head)
	lines := slices.Concat(head, status)
	if room > 0 {
		body := c.bodyLines(w)
		lines = append(lines, cursorMark(c.field == fieldBody)+"Body:")
		lines = append(lines, body[max(len(body)-(room-1), 0):]...)
	}
	out := make([]string, 0, rows)
	for _, l := range lines {
		out = append(out, fit(l, w))
	}
	return paneStyle.Render(strings.Join(padRows(out, rows, w), "\n"))
}

// statusLines say how sending goes, w cells wide; a long error keeps its last maxErrorLines
// lines, where "delivery status unknown; check the Sent folder" is.
func (c composeForm) statusLines(w int) []string {
	switch {
	case c.sending:
		return []string{"sending…"}
	case c.draft.looking && len(c.draft.early) > 0:
		return []string{"looking for a saved draft…"}
	case c.draft.then != thenNothing:
		return []string{"saving the draft…"}
	case c.err != "":
		lines := wrapLines("not sent: "+safetext.Line(c.err, 0), w)
		return lines[max(len(lines)-maxErrorLines, 0):]
	}
	return nil
}

// headLines are the fields above the body: recipients with suggestions, subject, attachments.
func (c composeForm) headLines() []string {
	field := func(f composeField, label, text string) string {
		line := cursorMark(c.field == f) + label + safeLine(text)
		if c.field == f {
			line += "▏"
		}
		return line
	}
	var lines []string
	if c.reply != nil {
		who := "reply to sender"
		if c.reply.all {
			who = "reply to everyone"
		}
		lines = append(lines, "  To: "+safeLine(strings.Join(c.reply.shown, ", "))+"  ("+who+")")
	} else {
		lines = append(lines, field(fieldTo, "To: ", c.to))
		lines = append(lines, c.suggestionLines()...)
	}
	return append(lines, field(fieldSubject, "Subject: ", c.subject), field(fieldAttach, "Attach: ", c.attach))
}

// suggestionLines list the recipients tab offered, the one in To in brackets, or why there are
// none.
func (c composeForm) suggestionLines() []string {
	if c.dirErr != "" {
		return []string{"    no suggestions: " + safetext.Line(c.dirErr, maxStatusRunes)}
	}
	if len(c.matches) == 0 {
		return nil
	}
	names := make([]string, len(c.matches))
	for i, m := range c.matches {
		names[i] = safeLine(m)
		if i == c.matchAt {
			names[i] = "[" + names[i] + "]"
		}
	}
	return []string{"    " + strings.Join(names, "  ")}
}

// bodyLines are the lines of the body w cells wide, the caret at its end while it has focus.
func (c composeForm) bodyLines(w int) []string {
	text := strings.ReplaceAll(safetext.Body(c.body), "\t", tabSpaces)
	if c.field == fieldBody {
		text += "▏"
	}
	var lines []string
	for _, l := range strings.Split(text, "\n") {
		lines = append(lines, wrapLines(l, w)...)
	}
	return lines
}

// wrapLines wraps s to lines w cells wide.
func wrapLines(s string, w int) []string {
	return strings.Split(ansi.Wrap(s, max(w, 1), ""), "\n")
}
