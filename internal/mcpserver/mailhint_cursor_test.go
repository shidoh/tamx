package mcpserver

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/accounts"
	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/config"
	"github.com/shidoh/tamx/internal/model"
)

func TestLimitedWatchPreservesHintForLaterLetters(t *testing.T) {
	set, err := accounts.New(config.Client{DefaultAccount: "work", Accounts: []config.Account{{Name: "work", Team: "acme"}}}, nil, "")
	require.NoError(t, err)
	h := newMailHint(set, hintInterval)
	h.mail["work"] = mailState{found: []int64{2, 1}}
	h.watched("work", client.WatchOptions{Folder: model.FolderInbox, Limit: 1}, api.WatchResult{Next: 1, Messages: []api.Header{{ID: 1}}})
	require.Equal(t, "[tamx] 1 new letter since you last looked: inbox unread=true.", h.take())
	require.Empty(t, h.take())
}
