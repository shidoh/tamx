package mcpserver

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/model"
)

// FormatThread renders the letters of thread threadID of a team, oldest first: one line per
// letter with who wrote to whom and which letter it answers. The subject is said once, in the
// title; a line repeats it only when it differs from the first letter's. Other people's fields
// are sanitized.
func FormatThread(team string, threadID int64, hs []api.Header) string {
	if len(hs) == 0 {
		return "No messages."
	}
	subject := threadSubject(threadID, hs)
	lines := []string{threadTitle(team, threadID, subject, hs)}
	for _, h := range hs {
		lines = append(lines, threadLine(team, h, subject))
	}
	return strings.Join(lines, "\n")
}

// threadTitle renders the lines that lead a thread: the warning, its title and its counts.
func threadTitle(team string, threadID int64, subject string, hs []api.Header) string {
	unread := 0
	for _, h := range hs {
		if !h.Read {
			unread++
		}
	}
	title := "Thread " + Ref(team, threadID)
	if subject != "" {
		title += ": " + clean(subject)
	} else {
		title += " (its first letter is not among these: not yours, or older than the letters shown)"
	}
	if slices.ContainsFunc(hs, func(h api.Header) bool { return h.Closed }) {
		title += " (closed)"
	}
	return fmt.Sprintf("%s\n%s\n%s, %d unread (oldest first)", inboxWarning, title, plural(len(hs), "letter"), unread)
}

// threadSubject is the subject of the thread's first letter, "" when the caller does not have it.
func threadSubject(threadID int64, hs []api.Header) string {
	for _, h := range hs {
		if h.ID == threadID {
			return h.Subject
		}
	}
	return ""
}

// threadLine renders one letter of a thread.
func threadLine(team string, h api.Header, subject string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s [%s] %s → %s", Ref(team, h.ID), h.CreatedAt.Local().Format(listTimeLayout),
		clean(h.Kind), clean(h.From), cleanAll(h.To))
	if h.InReplyTo != nil {
		b.WriteString(", re " + Ref(team, *h.InReplyTo))
	}
	if subject == "" || (h.Subject != subject && h.Subject != ReplySubject(subject)) {
		b.WriteString(": " + clean(h.Subject))
	}
	fmt.Fprintf(&b, " (%d files)", h.AttachmentCount)
	if !h.Read {
		b.WriteString(" *")
	}
	return b.String()
}

// ReplyNote is what a sent reply did not reach. LeftOut are addresses of the answered letter the
// server dropped because the replier may not write to them (a group only its members or managers
// write to); Missed are people of the thread's first letter the reply did not reach otherwise.
type ReplyNote struct {
	LeftOut, Missed []string
}

// FormatReplied reports a sent reply: its number, who it went to (servers before 0.5.0 do not
// say) and what it did not reach, with how to reach those who can be.
func FormatReplied(team string, ref api.MessageRef, note ReplyNote) string {
	to := ""
	if len(ref.To) > 0 {
		to = " to " + cleanAll(ref.To)
	}
	out := fmt.Sprintf("Replied %s%s in thread %d.", Ref(team, ref.ID), to, ref.ThreadID)
	if len(note.LeftOut) > 0 {
		out += fmt.Sprintf("\n[tamx] Left out: %s; you may not write there, so this reply did not go to it.",
			cleanAll(note.LeftOut))
	}
	if len(note.Missed) > 0 {
		root := Ref(team, ref.ThreadID)
		out += fmt.Sprintf("\n[tamx] Not reached: %s, who got the first letter of this thread (%s); "+
			"this reply did not go to them. To include them, reply to %s.", cleanAll(note.Missed), root, root)
	}
	return out
}

// ReplyNotes tells what a reply sent as ref in answer to orig did not reach. LeftOut: addresses
// of orig the reply was meant for (its sender, and its recipients with replyAll or when orig is
// the replier's own) and the server dropped. Missed, for a reply-all only: who got the first
// letter of the thread and none of the reply, apart from what was left out; answering only the
// sender is a choice, and a reply to the first letter reaches all of them. The note is advice:
// when the server is old (it names no recipients) or does not answer, it is empty.
func ReplyNotes(ctx context.Context, c *client.Client, orig api.Message, ref api.MessageRef, replyAll bool) ReplyNote {
	if len(ref.To) == 0 {
		return ReplyNote{}
	}
	ctx, cancel := apiCall(ctx)
	defer cancel()
	me, err := c.Me(ctx)
	if err != nil {
		return ReplyNote{}
	}
	meant := []string{orig.From}
	if replyAll || plainName(orig.From) == me.Name {
		meant = append(meant, orig.To...)
	}
	note := ReplyNote{LeftOut: missedBy(meant, ref.To, me.Name)}
	if !replyAll || orig.ID == orig.ThreadID {
		return note
	}
	root, err := c.Get(ctx, orig.ThreadID)
	if err != nil {
		return note
	}
	note.Missed = missedBy(append([]string{root.From}, root.To...), append(slices.Clone(ref.To), note.LeftOut...), me.Name)
	return note
}

// missedBy lists the addresses of wanted that sent does not cover, leaving out me. A person is
// covered by any of his addresses (name or name+endpoint); a group only by its name.
func missedBy(wanted, sent []string, me string) []string {
	covered := map[string]bool{me: true}
	for _, a := range sent {
		covered[plainName(a)] = true
	}
	var out []string
	for _, a := range wanted {
		if p := plainName(a); !covered[p] {
			covered[p] = true
			out = append(out, a)
		}
	}
	return out
}

// plainName is an address without its endpoint.
func plainName(addr string) string {
	name, _ := model.SplitLocal(addr)
	return name
}
