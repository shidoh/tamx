package store

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/shidoh/tamx/internal/model"
)

// UnknownRecipientsError lists recipient names that are neither users nor groups.
type UnknownRecipientsError struct {
	Names []string
}

// NewUnknownRecipientsError builds the error with Names deduplicated and sorted.
func NewUnknownRecipientsError(names []string) *UnknownRecipientsError {
	seen := make(map[string]bool, len(names))
	out := make([]string, 0, len(names))
	for _, n := range names {
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return &UnknownRecipientsError{Names: out}
}

func (e *UnknownRecipientsError) Error() string {
	return "unknown recipients: " + strings.Join(e.Names, ", ")
}

// TooManyUploadsError refuses a new upload: the user already has Pending uploads not yet
// sent in a letter, and Limit is the most he may have.
type TooManyUploadsError struct {
	Pending, Limit int
}

func (e *TooManyUploadsError) Error() string {
	return fmt.Sprintf("%d uploaded files are not attached to a letter yet (limit %d)", e.Pending, e.Limit)
}

// NewMessage is a letter to be sent. With InReplyTo set, To is derived from the original.
// SenderEndpoint is the endpoint the sender wrote from ("" = none); replies return to it.
type NewMessage struct {
	SenderID       int64
	SenderEndpoint string
	To             []string
	Subject        string
	Body           string
	Kind           model.Kind
	Client         string
	Attachments    []model.Attachment
	InReplyTo      *int64
	ReplyAll       bool
	// IdempotencyKey, when set, makes a repeat of the send within IdempotencyWindow return
	// the letter stored the first time instead of a new one.
	IdempotencyKey string
}

// IdempotencyWindow is how long a send key is remembered.
const IdempotencyWindow = 24 * time.Hour

// ListQuery filters ListMessages. An empty Folder means Inbox; Awaiting ignores Folder.
// With Endpoint set and All false, letters targeted at another endpoint of the user are hidden.
type ListQuery struct {
	Folder     string
	Endpoint   string
	All        bool
	UnreadOnly bool
	From       string
	Awaiting   bool
	Limit      int
	BeforeID   int64
}

// Header is the list-view summary of a message.
type Header struct {
	ID, ThreadID    int64
	From, Subject   string
	Kind            model.Kind
	Read            bool
	Folder          string
	AttachmentCount int
	CreatedAt       time.Time
	Groups          []string // the groups among the recipients, in the order the sender listed them
}

// RouteInput is everything a Router may look at; the store loads it inside the transaction.
type RouteInput struct {
	Recipient    string
	Rules        []model.Rule
	SenderGroups []string
	Msg          model.Message
}

// Router decides the folder and read state of a delivery for one recipient.
// It must be pure and must not call the store: it runs inside the open transaction.
type Router func(RouteInput) model.Action

// ErrNoRecipients means the message has nobody to be addressed to.
var ErrNoRecipients = errors.New("no_recipients")
