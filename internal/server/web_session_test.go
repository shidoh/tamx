package server

import (
	"encoding/base64"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// fakeClock is a settable clock for the session store.
type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time          { return c.t }
func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newFakeClock() *fakeClock { return &fakeClock{t: time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)} }

func TestSessionIDsAreRandom32Bytes(t *testing.T) {
	st := newSessionStore(time.Now)
	a, b := st.create(1, ""), st.create(1, "")
	for _, v := range []string{a.ID, a.CSRF, b.ID, b.CSRF} {
		raw, err := base64.RawURLEncoding.DecodeString(v)
		require.NoError(t, err)
		require.Len(t, raw, 32)
	}
	require.NotEqual(t, a.ID, b.ID)
	require.NotEqual(t, a.ID, a.CSRF)
	require.NotEqual(t, a.CSRF, b.CSRF)
}

func TestSessionIdleAndAbsoluteExpiry(t *testing.T) {
	clock := newFakeClock()
	st := newSessionStore(clock.now)

	// Idle: a session not seen for more than 8 h is gone.
	idle := st.create(1, "")
	clock.advance(sessionIdle)
	_, ok := st.get(idle.ID)
	require.True(t, ok, "exactly 8 h idle is still alive")
	clock.advance(sessionIdle + time.Second)
	_, ok = st.get(idle.ID)
	require.False(t, ok, "more than 8 h idle expires")
	_, ok = st.get(idle.ID)
	require.False(t, ok, "an expired session stays gone")

	// Absolute: a session used every 7 h still ends after 24 h.
	busy := st.create(2, "")
	for range 3 {
		clock.advance(7 * time.Hour)
		got, ok := st.get(busy.ID)
		require.True(t, ok)
		require.Equal(t, clock.now(), got.Seen, "get refreshes Seen")
		require.Equal(t, busy.Created, got.Created)
	}
	clock.advance(3*time.Hour + time.Second) // 24 h 1 s after creation, 3 h after last use
	_, ok = st.get(busy.ID)
	require.False(t, ok, "more than 24 h after creation expires")
}

func TestSessionCaps(t *testing.T) {
	clock := newFakeClock()
	st := newSessionStore(clock.now)

	// The 11th session of one user evicts his oldest.
	var mine []session
	for range sessionsPerUser + 1 {
		mine = append(mine, st.create(7, ""))
		clock.advance(time.Second)
	}
	_, ok := st.get(mine[0].ID)
	require.False(t, ok, "oldest session of the user is evicted")
	for _, s := range mine[1:] {
		_, ok := st.get(s.ID)
		require.True(t, ok)
	}

	// The 1001st session overall evicts the oldest overall, whoever owns it.
	st = newSessionStore(clock.now)
	first := st.create(1, "")
	for i := range sessionsTotal - 1 {
		st.create(int64(100+i/sessionsPerUser), "") // spread so the per-user cap never bites
	}
	second := st.create(2, "")
	_, ok = st.get(first.ID)
	require.False(t, ok, "oldest session overall is evicted")
	_, ok = st.get(second.ID)
	require.True(t, ok)
	require.Equal(t, sessionsTotal, st.len())
}

func TestSessionDrop(t *testing.T) {
	st := newSessionStore(time.Now)
	a, b := st.create(1, ""), st.create(1, "")
	st.drop(a.ID)
	st.drop("no-such-session")
	_, ok := st.get(a.ID)
	require.False(t, ok)
	_, ok = st.get(b.ID)
	require.True(t, ok)
	// A dropped session no longer counts towards the user's cap.
	for range sessionsPerUser - 1 {
		st.create(1, "")
	}
	_, ok = st.get(b.ID)
	require.True(t, ok)
}
