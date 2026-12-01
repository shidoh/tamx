package sqlite

import (
	"context"
	"database/sql"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

// replyContext returns the thread (0 for a new root) and the recipient addresses of the message.
func replyContext(ctx context.Context, tx *sql.Tx, m store.NewMessage, sender string) (int64, []string, error) {
	if m.InReplyTo == nil {
		return 0, m.To, nil
	}
	orig, err := loadMessage(ctx, tx, m.SenderID, *m.InReplyTo)
	if err != nil {
		return 0, nil, err
	}
	return orig.ThreadID, replyRecipients(orig, sender, m.SenderEndpoint, m.ReplyAll), nil
}

// replyRecipients answers the original's From (with its endpoint, so the reply returns to the endpoint
// that wrote), plus its To with replyAll or when the original is the replier's own letter.
// The replier's own addresses are dropped: his plain name and the endpoint he replies from;
// his other endpoints stay. If nothing is left, the reply goes to himself personally.
func replyRecipients(orig model.Message, sender, senderEndpoint string, replyAll bool) []string {
	candidates := []string{orig.From}
	if origSender, _ := model.SplitLocal(orig.From); replyAll || origSender == sender {
		candidates = append(candidates, orig.To...)
	}
	self := model.Address{Name: sender, Endpoint: senderEndpoint}.Local()
	seen := map[string]bool{sender: true, self: true}
	var to []string
	for _, a := range candidates {
		if !seen[a] {
			seen[a] = true
			to = append(to, a)
		}
	}
	if len(to) == 0 {
		return []string{sender}
	}
	return to
}
