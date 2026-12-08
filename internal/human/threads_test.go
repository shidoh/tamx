package human_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/human"
)

var base = time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)

func letter(id, thread int64, at time.Duration, subject string) api.Header {
	return api.Header{ID: id, ThreadID: thread, Subject: subject, CreatedAt: base.Add(at), Read: true, Kind: "info"}
}

func TestGroupThreadsOrdersByLastActivity(t *testing.T) {
	a := letter(1, 1, 0, "plan")
	b := letter(5, 5, time.Hour, "other")
	c := letter(6, 1, 2*time.Hour, "Re: plan")
	c.Read = false
	ts := human.GroupThreads([]api.Header{c, b, a})
	require.Len(t, ts, 2)
	require.Equal(t, int64(1), ts[0].ID)
	require.Equal(t, "plan", ts[0].Subject)
	require.Equal(t, 2, ts[0].Letters)
	require.Equal(t, 1, ts[0].Unread)
	require.Equal(t, int64(6), ts[0].Last.ID)
	require.Equal(t, int64(5), ts[1].ID)
}

func TestGroupThreadsSubjectWithoutRoot(t *testing.T) {
	ts := human.GroupThreads([]api.Header{letter(9, 1, time.Hour, "Re: x"), letter(7, 1, 0, "Re: x (old)")})
	require.Len(t, ts, 1)
	require.Equal(t, "Re: x (old)", ts[0].Subject, "the oldest letter in the window names the thread")
	require.Equal(t, 2, ts[0].Letters)
}

func TestGroupThreadsRequestAndState(t *testing.T) {
	root := letter(1, 1, 0, "plan")
	root.Kind = "request"
	last := letter(2, 1, time.Hour, "Re: plan")
	last.Closed, last.TakenBy = true, "jack+cli.laptop"
	ts := human.GroupThreads([]api.Header{last, root})
	require.True(t, ts[0].Request)
	require.True(t, ts[0].Closed)
	require.Equal(t, "jack+cli.laptop", ts[0].TakenBy)
}

func TestGroupThreadsEqualTimesHigherIDFirst(t *testing.T) {
	ts := human.GroupThreads([]api.Header{letter(3, 3, 0, "a"), letter(4, 4, 0, "b")})
	require.Equal(t, int64(4), ts[0].ID)
}

func TestThreadAddressesCollectsLastLetters(t *testing.T) {
	h := letter(1, 1, 0, "x")
	h.From, h.To = "jack+cli.a", []string{"sam"}
	require.ElementsMatch(t, []string{"jack+cli.a", "sam"}, human.ThreadAddresses(human.GroupThreads([]api.Header{h})))
}

func TestThreadTreeRepliesFollowTheirParent(t *testing.T) {
	r1, r2 := int64(1), int64(2)
	a, b, c := letter(1, 1, 0, "x"), letter(2, 1, time.Minute, "x"), letter(3, 1, 2*time.Minute, "x")
	b.InReplyTo, c.InReplyTo = &r1, &r2
	d := letter(4, 1, 3*time.Minute, "x")
	d.InReplyTo = &r1
	tree := human.ThreadTree([]api.Header{a, b, c, d})
	var got []int64
	var depths []int
	for _, n := range tree {
		got, depths = append(got, n.H.ID), append(depths, n.Depth)
	}
	require.Equal(t, []int64{1, 2, 3, 4}, got)
	require.Equal(t, []int{0, 1, 2, 1}, depths)
}

// A thread is opened by its first letter; when that one is not loaded, by its oldest loaded one,
// which the reader can open.
func TestThreadAnchor(t *testing.T) {
	ts := human.GroupThreads([]api.Header{letter(2, 1, time.Hour, "Re: x"), letter(1, 1, 0, "x")})
	require.Equal(t, int64(1), ts[0].Anchor)
	ts = human.GroupThreads([]api.Header{letter(9, 1, time.Hour, "Re: x"), letter(7, 1, 0, "Re: x")})
	require.Equal(t, int64(7), ts[0].Anchor)
}
