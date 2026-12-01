package store

import (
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

// NewMessage is a letter to be sent. With InReplyTo set, To is derived from the original.
type NewMessage struct {
	SenderID    int64
	To          []string
	Subject     string
	Body        string
	Kind        model.Kind
	Client      string
	Attachments []model.Attachment
	InReplyTo   *int64
	ReplyAll    bool
}

// ListQuery filters ListMessages. An empty Folder means Inbox; Awaiting ignores Folder.
type ListQuery struct {
	Folder     string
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
}

// Router decides the folder and read state of a delivery for one recipient.
type Router func(recipientID int64, msg model.Message) model.Action
