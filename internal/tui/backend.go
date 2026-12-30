// Package tui is the full-screen terminal UI of tamx (`tamx tui`).
package tui

import (
	"context"
	"io"
	"os/exec"
	"time"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
)

// Mailbox is what the TUI asks of one account's server; *client.Client satisfies it.
type Mailbox interface {
	Me(ctx context.Context) (api.Me, error)
	List(ctx context.Context, o client.ListOptions) (api.MessageList, error)
	Get(ctx context.Context, id int64) (api.Message, error)
	MarkRead(ctx context.Context, id int64) error
	Move(ctx context.Context, ids []int64, ranges []api.IDRange, folder string) (api.MoveResult, error)
	Delete(ctx context.Context, r api.DeleteRequest) (api.DeleteResult, error)
	Rules(ctx context.Context) (api.RuleList, error)
	AddRule(ctx context.Context, r api.Rule) (api.Rule, error)
	Directory(ctx context.Context) (api.Directory, error)
	Version(ctx context.Context) (api.VersionInfo, error)
	UploadFile(ctx context.Context, path string, maxSize int64) (api.AttachmentRef, error)
	SendRetry(ctx context.Context, timeout time.Duration, r api.SendRequest) (api.MessageRef, error)
	Download(ctx context.Context, sha string, size int64, w io.Writer) error
	SupportsFeed(ctx context.Context) bool
	Thread(ctx context.Context, threadID int64) ([]api.Header, error)
	Watch(ctx context.Context, o client.WatchOptions) (api.WatchResult, error)
	CloseThread(ctx context.Context, id int64, note string) error
	ReopenThread(ctx context.Context, id int64) error
}

// Admin is the administration API of one account's server; *client.Client satisfies it.
type Admin interface {
	AdminCreateUser(ctx context.Context, name string, admin bool) (string, error)
	AdminRotateToken(ctx context.Context, name string) (string, error)
	AdminCreateGroup(ctx context.Context, name string) error
	AdminAddMember(ctx context.Context, group, user string) error
	AdminRemoveMember(ctx context.Context, group, user string) error
	AdminUsers(ctx context.Context) ([]api.UserInfo, error)
	AdminUserAction(ctx context.Context, name, action string) error
	AdminDeleteUser(ctx context.Context, name string) error
	AdminDeleteGroup(ctx context.Context, name string) error
	AdminSetGroupOpen(ctx context.Context, name string, open bool) error
	AdminAddManager(ctx context.Context, group, user string) error
	AdminRemoveManager(ctx context.Context, group, user string) error
	AdminAudit(ctx context.Context, limit int) ([]api.AuditEntry, error)
	AdminRemoveEndpoint(ctx context.Context, name, endpoint string) error
}

// Account is one configured account as the TUI sees it.
type Account struct {
	Name, Team string
	// Server is the server's URL. With Name and the signed-in user it says whose a saved draft is.
	Server string
	// InboxDir is where saved letters and attachments of the account go.
	InboxDir string
	Mail     Mailbox
	Admin    Admin
}

// Options configure the TUI.
type Options struct {
	// Context ends every API call of the TUI when it is done; nil means context.Background().
	// Run sets it to its own context.
	Context context.Context
	// Accounts in config order, the one to open first at the front.
	Accounts []Account
	// Poll is how often the open view is reloaded; zero means DefaultPoll. While the server's
	// watch works, new letters show at once and the view is reloaded at most once a minute.
	Poll time.Duration
	// Now is the clock; nil means time.Now.
	Now func() time.Time
	// Editor builds the command that edits a draft at path; nil means $VISUAL, $EDITOR, then vi
	// (notepad on Windows).
	Editor func(path string) *exec.Cmd
	// Getenv reads the environment ($VISUAL, $EDITOR); nil means os.Getenv.
	Getenv func(string) string
	// StartFolder is the view shown first; empty means the Threads view.
	StartFolder string
	// DraftDir is where the unfinished letter of each account is kept; empty keeps none.
	DraftDir string
	// DraftDelay is how long after a change the letter is saved; zero means DefaultDraftDelay.
	DraftDelay time.Duration
}

// DefaultDraftDelay is the wait before a changed letter is saved when Options.DraftDelay is zero.
const DefaultDraftDelay = time.Second

// DefaultPoll is the reload interval when Options.Poll is zero.
const DefaultPoll = 15 * time.Second
