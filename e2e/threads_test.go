//go:build e2e

package e2e

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// tamxFails runs the CLI as the user, asserts that it fails, and returns its stderr.
func (u user) tamxFails(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.Command(binPath, args...)
	cmd.Env = append(os.Environ(), "TAMX_CONFIG="+u.config)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	require.Error(t, cmd.Run(), "tamx %v must fail; stdout: %s", args, stdout.String())
	return strings.TrimSpace(stderr.String())
}

// team starts a server with sam as the administrator and logs in sam and the others.
func team(t *testing.T, others ...string) (sam user, users map[string]user) {
	t.Helper()
	url, adminToken := startServer(t, "sam")
	sam = newUser(t, "sam")
	sam.login(t, url, adminToken)
	users = map[string]user{}
	for _, n := range others {
		u := newUser(t, n)
		u.login(t, url, sam.tamx(t, "admin", "user", "add", n))
		users[n] = u
	}
	return sam, users
}

// Closing a thread marks its letters [closed] for everyone and drops its requests from pending;
// reopening brings them back.
func TestCloseAndReopenThread(t *testing.T) {
	sam, users := team(t, "jack")
	jack := users["jack"]
	ref := firstID(t, jack.tamx(t, "send", "--to", "sam", "--subject", "need a db", "--body", "x", "--kind", "request"))
	require.Contains(t, jack.tamx(t, "pending"), "need a db")

	require.Equal(t, "Closed thread "+ref+".", sam.tamx(t, "close", ref, "--note", "done"))
	require.Contains(t, sam.tamx(t, "inbox"), "[closed]")
	require.Contains(t, jack.tamx(t, "inbox", "--folder", "Sent"), "[closed]", "closed for everyone in the thread")
	require.Equal(t, "No messages.", jack.tamx(t, "pending"))
	require.Contains(t, jack.tamx(t, "read", ref), "[tamx] Thread closed by sam")

	require.Equal(t, "Reopened thread "+ref+".", jack.tamx(t, "reopen", ref))
	require.NotContains(t, sam.tamx(t, "inbox"), "[closed]")
	require.Contains(t, jack.tamx(t, "pending"), "need a db")
}

// One person works on a thread at a time: a second taker is refused unless --force, and a closed
// thread cannot be taken.
func TestTakeAndDropThread(t *testing.T) {
	sam, users := team(t, "jack", "pete")
	jack, pete := users["jack"], users["pete"]
	ref := firstID(t, jack.tamx(t, "send", "--to", "sam,pete", "--subject", "fix the build", "--body", "x", "--kind", "request"))

	require.True(t, strings.HasPrefix(sam.tamx(t, "take", ref, "--note", "on it"), "Took thread "+ref+" as sam+"))
	require.Contains(t, jack.tamx(t, "inbox", "--folder", "Sent"), "[taken: sam+")
	require.Contains(t, pete.tamxFails(t, "take", ref), "took it at")

	took := pete.tamx(t, "take", ref, "--force")
	require.True(t, strings.HasPrefix(took, "Took thread "+ref+" as pete+"), took)
	require.Contains(t, took, "Taken over from sam+")
	require.Equal(t, "Dropped thread "+ref+".", pete.tamx(t, "drop", ref))
	require.NotContains(t, jack.tamx(t, "inbox", "--folder", "Sent"), "[taken:")

	sam.tamx(t, "close", ref)
	require.Contains(t, pete.tamxFails(t, "take", ref), "closed")
}

// tamx search finds letters by words in the subject and the body, in every folder.
func TestSearchLetters(t *testing.T) {
	sam, users := team(t, "jack")
	jack := users["jack"]
	ref := firstID(t, jack.tamx(t, "send", "--to", "sam", "--subject", "Database migration", "--body", "rollout tomorrow"))
	jack.tamx(t, "send", "--to", "sam", "--subject", "lunch", "--body", "pizza")
	sam.tamx(t, "move", "--to-folder", "Archive", ref)

	out := sam.tamx(t, "search", "ROLLOUT")
	require.Contains(t, out, `Search "ROLLOUT": 1 letter`)
	require.Contains(t, out, "Database migration", "the search covers every folder")
	require.NotContains(t, out, "lunch")
	require.Equal(t, "No messages.", sam.tamx(t, "search", "rollout", "--folder", "Inbox"))
	require.Contains(t, sam.tamx(t, "search", "pizza"), "lunch")
	require.Contains(t, sam.tamxFails(t, "search", "db"), "at least 3 characters")
}

// A group with hidden members shows them only to its members; an outsider cannot name the group
// in a rule either.
func TestGroupWithHiddenMembers(t *testing.T) {
	sam, users := team(t, "jack", "pete", "alex")
	jack, alex := users["jack"], users["alex"]
	sam.tamx(t, "admin", "group", "add", "ops")
	sam.tamx(t, "admin", "group", "member", "add", "ops", "jack")
	sam.tamx(t, "admin", "group", "member", "add", "ops", "pete")
	require.Equal(t, "Members of ops are hidden from people outside it.", sam.tamx(t, "admin", "group", "hide-members", "ops"))

	outside := alex.tamx(t, "directory")
	require.Contains(t, outside, "  ops (closed; members hidden): 2 members")
	require.NotContains(t, outside, "jack, pete")
	require.Contains(t, jack.tamx(t, "directory"), "  ops (closed; members hidden): jack, pete")

	require.Contains(t, alex.tamxFails(t, "rules", "add", "--from", "ops", "--folder", "ops"), "unknown")
	jack.tamx(t, "rules", "add", "--from", "ops", "--folder", "ops")
	require.Contains(t, jack.tamx(t, "rules", "list"), "ops")
}
