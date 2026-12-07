package server

import (
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/store"
)

const (
	// defaultWatchTimeout and maxWatchTimeout bound how long a watch waits for a letter. The cap
	// stays under the 60 s an nginx ingress allows an idle upstream by default.
	defaultWatchTimeout = 25 * time.Second
	maxWatchTimeout     = 50 * time.Second
	// watchFallbackTick re-checks a waiting watch in case a wake-up was missed. Only a send
	// creates deliveries and it wakes every watch of this process, so the tick is a safety net
	// and stays rare: each tick is a query on the single database connection.
	watchFallbackTick = 15 * time.Second
	// maxWatchesPerUser bounds the open watches of one user: several endpoints (agents, the TUI)
	// on several machines, each with a watch or two.
	maxWatchesPerUser = 16
)

// watchHub wakes waiting watches when a letter is sent, counts the open watches per user and
// ends them all when the server shuts down.
type watchHub struct {
	mu       sync.Mutex
	wake     chan struct{}
	active   map[int64]int
	done     chan struct{}
	stopOnce sync.Once
}

func newWatchHub() *watchHub {
	return &watchHub{wake: make(chan struct{}), active: map[int64]int{}, done: make(chan struct{})}
}

// changed returns a channel closed at the next notify. Take it before querying the store, so a
// letter sent between the query and the wait still wakes the watch.
func (h *watchHub) changed() <-chan struct{} {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.wake
}

// notify wakes every waiting watch.
func (h *watchHub) notify() {
	h.mu.Lock()
	defer h.mu.Unlock()
	close(h.wake)
	h.wake = make(chan struct{})
}

// enter counts a new watch of the user; false means the user has too many open.
func (h *watchHub) enter(userID int64) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.active[userID] >= maxWatchesPerUser {
		return false
	}
	h.active[userID]++
	return true
}

func (h *watchHub) leave(userID int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.active[userID]--; h.active[userID] <= 0 {
		delete(h.active, userID)
	}
}

// stop ends every watch, now and later: the server is shutting down.
func (h *watchHub) stop() { h.stopOnce.Do(func() { close(h.done) }) }

// watchTimeout parses the timeout parameter: a Go duration ("25s") or whole seconds ("25").
// Empty means the default; a longer wait than the cap is cut to it.
func watchTimeout(v string) (time.Duration, error) {
	if v == "" {
		return defaultWatchTimeout, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		n, nerr := strconv.Atoi(v)
		if nerr != nil {
			return 0, fmt.Errorf("%w: invalid timeout %q: want a duration such as 25s", errBadParam, v)
		}
		d = time.Duration(n) * time.Second
	}
	if d < 0 {
		return 0, fmt.Errorf("%w: timeout must not be negative", errBadParam)
	}
	return min(d, maxWatchTimeout), nil
}

// watchQuery builds the store query of a watch and how long it waits. Without after the watch
// starts at the newest letter on the server: ids are global, and the query checks visibility.
func (s *server) watchQuery(r *http.Request) (store.ListQuery, time.Duration, error) {
	q, err := s.listQuery(r)
	if err != nil {
		return q, 0, err
	}
	q.Watch = true
	v := r.URL.Query()
	timeout, err := watchTimeout(v.Get("timeout"))
	if err != nil {
		return q, 0, err
	}
	if a := v.Get("after"); a != "" {
		if q.AfterID, err = strconv.ParseInt(a, 10, 64); err != nil || q.AfterID < 0 {
			return q, 0, fmt.Errorf("%w: invalid after %q", errBadParam, a)
		}
		return q, timeout, nil
	}
	if q.AfterID, err = s.st.LastMessageID(r.Context()); err != nil {
		return q, 0, err
	}
	return q, timeout, nil
}

// handleWatch answers with the letters delivered after the cursor, waiting for one up to the
// timeout. It holds no database connection while it waits.
func (s *server) handleWatch(w http.ResponseWriter, r *http.Request, u store.User) {
	q, timeout, err := s.watchQuery(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !s.watch.enter(u.ID) {
		writeError(w, http.StatusTooManyRequests, api.CodeTooManyWatches,
			fmt.Sprintf("too many open watches: at most %d per user", maxWatchesPerUser))
		return
	}
	defer s.watch.leave(u.ID)
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	tick := time.NewTicker(watchFallbackTick)
	defer tick.Stop()
	timedOut := api.WatchResult{Messages: []api.Header{}, Next: q.AfterID, TimedOut: true}
	for {
		changed := s.watch.changed()
		hs, err := s.st.ListMessages(r.Context(), u.ID, q)
		if err != nil {
			s.fail(w, err)
			return
		}
		if len(hs) > 0 {
			writeJSON(w, http.StatusOK, api.WatchResult{Messages: apiHeaders(hs), Next: hs[len(hs)-1].ID})
			return
		}
		if timeout == 0 {
			writeJSON(w, http.StatusOK, timedOut)
			return
		}
		select {
		case <-changed:
		case <-tick.C:
		case <-deadline.C:
			writeJSON(w, http.StatusOK, timedOut)
			return
		case <-s.watch.done:
			writeJSON(w, http.StatusOK, timedOut)
			return
		case <-r.Context().Done():
			return
		}
	}
}
