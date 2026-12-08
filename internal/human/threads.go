package human

import (
	"sort"

	"github.com/shidoh/tamx/internal/api"
)

// requestKind is the kind of a letter that asks for an answer.
const requestKind = "request"

// Thread is one conversation as far as the loaded letters show it. Account and Team are set by
// a caller that lists several accounts.
type Thread struct {
	ID            int64
	Account, Team string
	// Anchor is the letter a person opens the thread by: its first letter, or its oldest loaded
	// one when the first is not loaded (it may not be theirs to see).
	Anchor  int64
	Subject string
	// Letters and Unread count the loaded letters of the thread.
	Letters, Unread int
	// Last is the newest loaded letter.
	Last api.Header
	// Request tells that a loaded letter is a request; Closed and TakenBy are the thread's state
	// as its newest letter tells it.
	Request, Closed bool
	TakenBy         string
}

// GroupThreads groups letters by thread, the most recently active thread first. A thread is
// named by its first letter, or by its oldest loaded one when the first is not loaded.
func GroupThreads(hs []api.Header) []Thread {
	byID := map[int64]*Thread{}
	oldest := map[int64]api.Header{}
	var order []int64
	for _, h := range hs {
		t := byID[h.ThreadID]
		if t == nil {
			t = &Thread{ID: h.ThreadID, Last: h}
			byID[h.ThreadID] = t
			oldest[h.ThreadID] = h
			order = append(order, h.ThreadID)
		}
		t.Letters++
		if !h.Read {
			t.Unread++
		}
		if h.Kind == requestKind {
			t.Request = true
		}
		if later(h, t.Last) {
			t.Last = h
		}
		if later(oldest[h.ThreadID], h) {
			oldest[h.ThreadID] = h
		}
		if h.ID == h.ThreadID {
			t.Subject = h.Subject
		}
	}
	out := make([]Thread, 0, len(order))
	for _, id := range order {
		t := *byID[id]
		t.Anchor = oldest[id].ID
		if t.Subject == "" {
			t.Subject = oldest[id].Subject
		}
		t.Closed, t.TakenBy = t.Last.Closed, t.Last.TakenBy
		out = append(out, t)
	}
	sort.SliceStable(out, func(i, j int) bool { return later(out[i].Last, out[j].Last) })
	return out
}

// later reports whether a came after b: by time, then by id.
func later(a, b api.Header) bool {
	if !a.CreatedAt.Equal(b.CreatedAt) {
		return a.CreatedAt.After(b.CreatedAt)
	}
	return a.ID > b.ID
}

// ThreadAddresses are the addresses the rows of ts show, for NewShortener.
func ThreadAddresses(ts []Thread) []string {
	var out []string
	for _, t := range ts {
		out = append(out, LetterAddresses(t.Last)...)
		if t.TakenBy != "" {
			out = append(out, t.TakenBy)
		}
	}
	return out
}

// LetterAddresses are the sender, recipients and holder of h, for NewShortener.
func LetterAddresses(h api.Header) []string {
	out := append([]string{h.From}, recipients(h)...)
	if h.TakenBy != "" {
		out = append(out, h.TakenBy)
	}
	return out
}

// TreeNode is a letter of a thread at its depth under the letters it answers.
type TreeNode struct {
	H     api.Header
	Depth int
}

// ThreadTree orders the letters of a thread (oldest first) as a tree: each reply right after
// the letter it answers, after that letter's earlier replies. A letter whose parent is not among
// them is a root.
func ThreadTree(thread []api.Header) []TreeNode {
	present := map[int64]bool{}
	for _, h := range thread {
		present[h.ID] = true
	}
	children := map[int64][]api.Header{}
	var roots []api.Header
	for _, h := range thread {
		if h.InReplyTo != nil && present[*h.InReplyTo] && *h.InReplyTo != h.ID {
			children[*h.InReplyTo] = append(children[*h.InReplyTo], h)
		} else {
			roots = append(roots, h)
		}
	}
	out := make([]TreeNode, 0, len(thread))
	var walk func(h api.Header, depth int)
	walk = func(h api.Header, depth int) {
		out = append(out, TreeNode{H: h, Depth: depth})
		for _, c := range children[h.ID] {
			walk(c, depth+1)
		}
	}
	for _, r := range roots {
		walk(r, 0)
	}
	return out
}
