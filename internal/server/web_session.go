package server

import (
	"crypto/rand"
	"encoding/base64"
	"slices"
	"sync"
	"time"
)

const (
	// sessionIdle ends a session not used for this long.
	sessionIdle = 8 * time.Hour
	// sessionLifetime ends a session this long after sign-in, however busy.
	sessionLifetime = 24 * time.Hour
	// sessionsTotal caps the sessions the server holds; the oldest goes first.
	sessionsTotal = 1000
	// sessionsPerUser caps the sessions of one user; his oldest goes first.
	sessionsPerUser = 10
	// secretBytes is the size of a session id and of a CSRF token before encoding.
	secretBytes = 32
)

// session is a signed-in browser. It holds no token and no rights: those are looked up on
// every request. TokenStamp is the user's store.User.TokenStamp at sign-in; once the token is
// replaced the session ends.
type session struct {
	ID, CSRF, TokenStamp string
	UserID               int64
	Created, Seen        time.Time
}

// sessionEntry is a session with its place in the creation order.
type sessionEntry struct {
	session
	seq uint64
}

// sessionStore keeps sessions in memory: a restart signs everyone out.
type sessionStore struct {
	mu     sync.Mutex
	byID   map[string]sessionEntry
	byUser map[int64][]string // session ids of a user, oldest first
	seq    uint64
	now    func() time.Time
}

func newSessionStore(now func() time.Time) *sessionStore {
	return &sessionStore{byID: map[string]sessionEntry{}, byUser: map[int64][]string{}, now: now}
}

// newSecret returns 32 random bytes, base64url without padding.
func newSecret() string {
	b := make([]byte, secretBytes)
	_, _ = rand.Read(b) // never fails: crypto/rand.Read panics rather than return an error
	return base64.RawURLEncoding.EncodeToString(b)
}

// create starts a session of userID signed in with the token stamped tokenStamp. Expired sessions are cleared first; then, at a cap, the
// user's oldest session or the oldest overall makes room.
func (st *sessionStore) create(userID int64, tokenStamp string) session {
	st.mu.Lock()
	defer st.mu.Unlock()
	now := st.now()
	st.pruneLocked(now)
	if ids := st.byUser[userID]; len(ids) >= sessionsPerUser {
		st.dropLocked(ids[0])
	}
	if len(st.byID) >= sessionsTotal {
		st.dropLocked(st.oldestLocked())
	}
	st.seq++
	s := session{ID: newSecret(), CSRF: newSecret(), TokenStamp: tokenStamp, UserID: userID, Created: now, Seen: now}
	st.byID[s.ID] = sessionEntry{session: s, seq: st.seq}
	st.byUser[userID] = append(st.byUser[userID], s.ID)
	return s
}

// get returns the live session id and marks it used now; an expired one is removed.
func (st *sessionStore) get(id string) (session, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	e, ok := st.byID[id]
	if !ok {
		return session{}, false
	}
	now := st.now()
	if expired(e.session, now) {
		st.dropLocked(id)
		return session{}, false
	}
	e.Seen = now
	st.byID[id] = e
	return e.session, true
}

// drop ends the session id; an unknown id is ignored.
func (st *sessionStore) drop(id string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.dropLocked(id)
}

// len counts the sessions held, expired ones not yet cleared included.
func (st *sessionStore) len() int {
	st.mu.Lock()
	defer st.mu.Unlock()
	return len(st.byID)
}

func expired(s session, now time.Time) bool {
	return now.Sub(s.Seen) > sessionIdle || now.Sub(s.Created) > sessionLifetime
}

func (st *sessionStore) pruneLocked(now time.Time) {
	for id, e := range st.byID {
		if expired(e.session, now) {
			st.dropLocked(id)
		}
	}
}

func (st *sessionStore) oldestLocked() string {
	var (
		oldest string
		seq    uint64
	)
	for id, e := range st.byID {
		if oldest == "" || e.seq < seq {
			oldest, seq = id, e.seq
		}
	}
	return oldest
}

func (st *sessionStore) dropLocked(id string) {
	e, ok := st.byID[id]
	if !ok {
		return
	}
	delete(st.byID, id)
	ids := slices.DeleteFunc(slices.Clone(st.byUser[e.UserID]), func(v string) bool { return v == id })
	if len(ids) == 0 {
		delete(st.byUser, e.UserID)
		return
	}
	st.byUser[e.UserID] = ids
}
