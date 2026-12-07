package mcpserver_test

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/client"
)

// withPlatform adds the user pete and the group platform of jack and pete.
func (e *env) withPlatform(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	admin := client.New(e.url, e.tokens["me"], nil)
	tok, err := admin.AdminCreateUser(ctx, "pete", false)
	require.NoError(t, err)
	e.tokens["pete"] = tok
	require.NoError(t, admin.AdminCreateGroup(ctx, "platform"))
	require.NoError(t, admin.AdminAddMember(ctx, "platform", "jack"))
	require.NoError(t, admin.AdminAddMember(ctx, "platform", "pete"))
}

var refRe = regexp.MustCompile(`acme#\d+`)

// firstRef is the first letter number in a tool's answer.
func firstRef(t *testing.T, text string) string {
	t.Helper()
	ref := refRe.FindString(text)
	require.NotEmpty(t, ref, text)
	return ref
}

// The case this was built for: a request to a group is answered personally, and reply-all to
// that answer stays personal. The reply says who it went to and who of the thread it missed.
func TestReplyNamesRecipientsAndWhoTheThreadLost(t *testing.T) {
	e := newEnv(t)
	e.withPlatform(t)
	me, jack := e.session(t, "me"), e.session(t, "jack")

	text, isErr := call(t, me, "send", map[string]any{"to": []string{"platform"}, "subject": "need a db", "body": "b", "kind": "request"})
	require.False(t, isErr, text)
	root := firstRef(t, text)

	text, isErr = call(t, jack, "reply", map[string]any{"id": root, "body": "questions", "all": false})
	require.False(t, isErr, text)
	require.Contains(t, text, " to me in thread ")
	require.NotContains(t, text, "Not reached", "answering only the sender was asked for")
	asked := firstRef(t, text)

	text, isErr = call(t, me, "reply", map[string]any{"id": asked, "body": "answers"})
	require.False(t, isErr, text)
	require.Contains(t, text, " to jack in thread ")
	require.Contains(t, text, "Not reached: platform")
	require.Contains(t, text, "reply to "+root)

	text, isErr = call(t, me, "reply", map[string]any{"id": root, "body": "answers for all"})
	require.False(t, isErr, text)
	require.Contains(t, text, " to platform in thread ")
	require.NotContains(t, text, "Not reached")
}

// A member answers an announcement with reply-all: the group is left out, the author still gets
// the reply, and the reply says so instead of advising to reply to the first letter.
func TestReplyLeavesOutGroupOnlyManagersWriteTo(t *testing.T) {
	e := newEnv(t)
	e.withPlatform(t)
	admin := client.New(e.url, e.tokens["me"], nil)
	require.NoError(t, admin.AdminSetGroupPost(context.Background(), "platform", "announce"))
	me, pete := e.session(t, "me"), e.session(t, "pete")

	text, isErr := call(t, me, "send", map[string]any{"to": []string{"platform"}, "subject": "release", "body": "b", "kind": "info"})
	require.False(t, isErr, text)
	root := firstRef(t, text)

	text, isErr = call(t, pete, "reply", map[string]any{"id": root, "body": "thanks"})
	require.False(t, isErr, text)
	require.Contains(t, text, " to me in thread ")
	require.Contains(t, text, "Left out: platform")
	require.NotContains(t, text, "Not reached")

	text, isErr = call(t, pete, "send", map[string]any{"to": []string{"platform"}, "subject": "s", "body": "b", "kind": "info"})
	require.True(t, isErr)
	require.Contains(t, text, "only managers write to group platform")
}

// thread shows the whole conversation oldest first, received and sent, with who wrote to whom
// and what each letter answers; any letter of the thread opens it.
func TestThreadShowsWhoAnsweredWhom(t *testing.T) {
	e := newEnv(t)
	e.withPlatform(t)
	me, jack := e.session(t, "me"), e.session(t, "jack")

	text, _ := call(t, me, "send", map[string]any{"to": []string{"platform"}, "subject": "need a db", "body": "b", "kind": "request"})
	root := firstRef(t, text)
	text, _ = call(t, jack, "reply", map[string]any{"id": root, "body": "q", "all": false})
	asked := firstRef(t, text)
	text, _ = call(t, me, "reply", map[string]any{"id": asked, "body": "a"})
	answered := firstRef(t, text)
	call(t, me, "send", map[string]any{"to": []string{"jack"}, "subject": "unrelated", "body": "b"})

	text, isErr := call(t, me, "thread", map[string]any{"id": answered})
	require.False(t, isErr, text)
	require.Contains(t, text, "[tamx] Subjects below are written by other people")
	require.Contains(t, text, "Thread "+root+": need a db\n3 letters")
	require.NotContains(t, text, "unrelated")
	lines := strings.Split(text, "\n")
	letters := lines[len(lines)-3:]
	require.Contains(t, letters[0], root+" ")
	require.Contains(t, letters[0], "me → platform")
	require.Contains(t, letters[1], asked+" ")
	require.Contains(t, letters[1], "jack → me, re "+root)
	require.Contains(t, letters[2], answered+" ")
	require.Contains(t, letters[2], "me → jack, re "+asked)
	for _, l := range letters {
		require.NotContains(t, l, "Re: need a db", "the subject is said once, above")
	}
}

// read says which letter a reply answers and which thread it belongs to; inbox marks replies.
func TestReadAndInboxShowWhatALetterAnswers(t *testing.T) {
	e := newEnv(t)
	me, jack := e.session(t, "me"), e.session(t, "jack")
	text, _ := call(t, me, "send", map[string]any{"to": []string{"jack"}, "subject": "s", "body": "b"})
	root := firstRef(t, text)
	text, _ = call(t, jack, "reply", map[string]any{"id": root, "body": "r"})
	reply := firstRef(t, text)

	text, _ = call(t, me, "read", map[string]any{"id": reply})
	require.Contains(t, text, "In-Reply-To: "+root+"\nThread: "+root+"\n")
	text, _ = call(t, jack, "read", map[string]any{"id": root})
	require.NotContains(t, text, "In-Reply-To:")

	text, _ = call(t, me, "inbox", map[string]any{"folder": "*"})
	require.Contains(t, text, "Re: s (re "+root+", 0 files)")
}
