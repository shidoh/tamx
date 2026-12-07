package tui

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

func (f *fakeMailbox) setInbox(hs ...api.Header) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lists = map[string]api.MessageList{inboxFolder: {Messages: hs, Total: len(hs)}}
}

func (f *fakeMailbox) listLoads() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, o := range f.calls {
		if !o.Unread {
			n++
		}
	}
	return n
}

// A letter the watch reports shows at once, without waiting for a tick; the watch goes on from
// the letter it reported.
func TestWatchShowsNewLetterAtOnce(t *testing.T) {
	letter := api.Header{ID: 7, From: "jack", Subject: "deploy is done", Kind: "info", Folder: inboxFolder}
	mail := &fakeMailbox{me: api.Me{Name: "sam", Team: "acme"}, watches: []watchAnswer{
		{res: api.WatchResult{Messages: []api.Header{letter}, Next: 7}},
	}}
	m := start(t, New(samOptions(mail)))
	require.NotContains(t, m.View().Content, "deploy is done")

	mail.setInbox(letter)
	m, ticks := send(t, m, watchStartMsg{})
	require.Zero(t, ticks, "the watch reloads the view itself")
	require.Contains(t, m.View().Content, "deploy is done")

	m, _ = send(t, m, watchStartMsg{}) // the next watch: the fake answers as an old server
	require.Len(t, mail.watchCalls, 2)
	require.True(t, mail.watchCalls[0].FromNow, "the first watch starts now")
	require.Equal(t, int64(7), mail.watchCalls[1].After)
	require.False(t, mail.watchCalls[1].FromNow)
	require.Equal(t, "*", mail.watchCalls[0].Folder, "letters filed by rules count too")
	require.False(t, m.(app).watchLive, "an old server leaves the view to the ticks")
}

// While the watch works, ticks reload the view once a minute instead of at every poll.
func TestTicksSlowDownWhileWatchWorks(t *testing.T) {
	mail := &fakeMailbox{me: api.Me{Name: "sam", Team: "acme"}, watches: []watchAnswer{
		{res: api.WatchResult{Messages: []api.Header{}, Next: 3, TimedOut: true}},
	}}
	clock := &fakeClock{now: testDay}
	opts := samOptions(mail)
	opts.Now = clock.Now
	m := start(t, New(opts))
	m, _ = send(t, m, tickMsg{})
	m, _ = send(t, m, watchStartMsg{})
	require.True(t, m.(app).watchLive)

	loads := mail.listLoads()
	clock.advance(10 * time.Second)
	m, ticks := send(t, m, tickMsg{})
	require.Equal(t, 1, ticks, "the tick chain goes on")
	require.Equal(t, loads, mail.listLoads(), "no reload while the watch works")

	clock.advance(time.Minute)
	_, _ = send(t, m, tickMsg{})
	require.Greater(t, mail.listLoads(), loads, "a minute later the tick reloads anyway")
}

// A failed watch keeps the ticks at their pace and tries again after a poll interval.
func TestWatchRetriesAfterFailure(t *testing.T) {
	mail := &fakeMailbox{me: api.Me{Name: "sam", Team: "acme"}, watches: []watchAnswer{
		{err: errors.New("connection refused")},
	}}
	m := start(t, New(samOptions(mail)))
	m, cmd := m.Update(watchMsg{err: errors.New("connection refused")})
	require.False(t, m.(app).watchLive)
	require.IsType(t, watchStartMsg{}, cmd(), "the retry waits one poll interval, then starts a watch")
}

func TestTUIWatchAgainstRealServer(t *testing.T) {
	sam, jack := realServer(t)
	m := start(t, New(Options{Accounts: []Account{{Name: "work", Team: "acme", Mail: sam, Admin: sam}}, Poll: time.Millisecond}))
	go func() {
		time.Sleep(300 * time.Millisecond)
		_, _ = jack.Send(context.Background(), api.SendRequest{To: []string{"sam"}, Subject: "woken up", Body: "b", Kind: "info"})
	}()
	start := time.Now()
	m, _ = send(t, m, watchStartMsg{})
	require.Less(t, time.Since(start), 10*time.Second)
	require.Contains(t, m.View().Content, "woken up")
}
