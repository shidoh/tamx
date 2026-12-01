// Package rules decides where an incoming message is filed.
package rules

import (
	"slices"
	"sort"
	"strings"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

// toMe is the Cond.To value meaning "addressed to the recipient personally".
const toMe = "me"

// Route returns the action of the first rule (by Position) matching msg,
// or a plain Inbox delivery when none matches.
func Route(rs []model.Rule, msg model.Message, recipient string, senderGroups []string) model.Action {
	ordered := slices.Clone(rs)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Position < ordered[j].Position })
	for _, r := range ordered {
		if matches(r.Cond, msg, recipient, senderGroups) {
			return r.Act
		}
	}
	return model.Action{Folder: model.FolderInbox}
}

// Router adapts Route to the store.Router used by CreateMessage.
func Router() store.Router {
	return func(in store.RouteInput) model.Action {
		return Route(in.Rules, in.Msg, in.Recipient, in.SenderGroups)
	}
}

func matches(c model.Condition, msg model.Message, recipient string, senderGroups []string) bool {
	if c.From != "" && c.From != msg.From && !slices.Contains(senderGroups, c.From) {
		return false
	}
	if c.To != "" {
		want := c.To
		if want == toMe {
			want = recipient
		}
		if !slices.Contains(msg.To, want) {
			return false
		}
	}
	if c.SubjectContains != "" &&
		!strings.Contains(strings.ToLower(msg.Subject), strings.ToLower(c.SubjectContains)) {
		return false
	}
	if c.Kind != "" && c.Kind != msg.Kind {
		return false
	}
	if c.ThreadID != 0 && c.ThreadID != msg.ThreadID {
		return false
	}
	return true
}
