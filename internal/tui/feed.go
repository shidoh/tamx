package tui

import (
	"context"
	"sort"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/model"
)

// folderColumnWidth is the width of the folder column of a Feed row.
const folderColumnWidth = 10

// loadFeed lists the newest letters of every folder and the sent ones, newest first. A server
// that knows the Feed answers in one request; an older one is asked folder by folder (folders
// are the ones to ask, without Sent) and Sent last, and the answers are merged. Support is
// asked on every load, but the client keeps a successful version lookup for its life, so only
// a failed lookup is retried: an upgrade of the server mid-session is noticed after a restart.
func loadFeed(ctx context.Context, m Mailbox, folders []string, limit int) (api.MessageList, error) {
	if m.SupportsFeed(ctx) {
		return m.List(ctx, client.ListOptions{Folder: model.FolderAll, All: true, Limit: limit})
	}
	var merged []api.Header
	seen := map[int64]bool{}
	ask := func(o client.ListOptions) error {
		list, err := m.List(ctx, o)
		if err != nil {
			return err
		}
		for _, h := range list.Messages {
			if !seen[h.ID] {
				seen[h.ID] = true
				merged = append(merged, h)
			}
		}
		return nil
	}
	for _, f := range folders {
		if err := ask(client.ListOptions{Folder: f, All: true, Limit: limit}); err != nil {
			return api.MessageList{}, err
		}
	}
	// Sent goes last so a letter sent to oneself shows once, as the copy in the folder.
	if err := ask(client.ListOptions{Folder: sentFolder, Limit: limit}); err != nil {
		return api.MessageList{}, err
	}
	sort.SliceStable(merged, func(i, j int) bool { return merged[i].ID > merged[j].ID })
	if len(merged) > limit {
		merged = merged[:limit]
	}
	return api.MessageList{Messages: merged, Total: len(merged)}, nil
}
