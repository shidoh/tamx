package mcpserver

import (
	"context"
	"fmt"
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
	lines := []string{inboxWarning, title,
		fmt.Sprintf("%s, %d unread (oldest first)", plural(len(hs), "letter"), unread)}
	for _, h := range hs {
		lines = append(lines, threadLine(team, h, subject))
	}
	return strings.Join(lines, "\n")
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

// FormatReplied reports a sent reply: its number, who it went to (servers before 0.5.0 do not
// say) and, when it missed people of the thread's first letter, who and how to reach them.
func FormatReplied(team string, ref api.MessageRef, missed []string) string {
	to := ""
	if len(ref.To) > 0 {
		to = " to " + cleanAll(ref.To)
	}
	out := fmt.Sprintf("Replied %s%s in thread %d.", Ref(team, ref.ID), to, ref.ThreadID)
	if len(missed) > 0 {
		root := Ref(team, ref.ThreadID)
		out += fmt.Sprintf("\n[tamx] Not reached: %s, who got the first letter of this thread (%s); "+
			"this reply did not go to them. To include them, reply to %s.", cleanAll(missed), root, root)
	}
	return out
}

// ReplyMissed lists who got the first letter of the thread (its sender and recipients) and got
// none of a reply-all sent as ref in answer to orig. Answering only the sender is a choice, and
// a reply to the first letter itself reaches all of them, so both give nil. The note is advice:
// when the server is old (it names no recipients) or does not answer, it is nil too.
func ReplyMissed(ctx context.Context, c *client.Client, orig api.Message, ref api.MessageRef, replyAll bool) []string {
	if !replyAll || len(ref.To) == 0 || orig.ID == orig.ThreadID {
		return nil
	}
	ctx, cancel := apiCall(ctx)
	defer cancel()
	root, err := c.Get(ctx, orig.ThreadID)
	if err != nil {
		return nil
	}
	me, err := c.Me(ctx)
	if err != nil {
		return nil
	}
	return missedBy(append([]string{root.From}, root.To...), ref.To, me.Name)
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
