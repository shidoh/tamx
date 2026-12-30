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

// UploadLimits bounds what one user may hold on the server.
type UploadLimits struct {
	// MaxPending is the most uploads not yet attached to a letter he sent.
	MaxPending int
	// MaxStorage is the most bytes he may hold (see Store.StorageUsed); negative means no limit.
	MaxStorage int64
}

// StorageQuotaError refuses a new upload of Size bytes: the user already holds Used bytes,
// and Limit is the most he may hold.
type StorageQuotaError struct {
	Used, Size, Limit int64
}

func (e *StorageQuotaError) Error() string {
	return fmt.Sprintf("storage quota exceeded: %d bytes used of %d, the upload needs %d", e.Used, e.Limit, e.Size)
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
	// CheckAttachment, if set, checks that gc has not removed the file since
	// validation. It runs under the write lock and must not call the store.
	CheckAttachment func(model.Attachment) error
}

// IdempotencyWindow is how long a send key is remembered.
const IdempotencyWindow = 24 * time.Hour

// ListQuery filters ListMessages. An empty Folder means Inbox; Awaiting and Owed ignore Folder.
// Awaiting lists the requests the user sent to someone else that nobody else has answered; Owed is
// its mirror, the same requests as their recipients see them: delivered to the user from someone
// else, in any folder but Muted.
// Folder model.FolderAll lists the deliveries in every folder and the letters the user sent,
// each letter once: one he sent himself is listed by its delivery, the others in Sent, read.
// With Endpoint set and All false, letters targeted at another endpoint of the user are hidden.
// Thread, when not 0, keeps only the letters of that thread.
//
// Watch lists what a watch reports: the user's deliveries with ids above AfterID, oldest
// first, in Folder or with model.FolderAll in every folder (copies in Sent are not news). It
// takes no BeforeID, Awaiting, Owed or Sent. A cursor on ids misses nothing because ids are handed
// out in commit order: the SQLite store writes through one connection and creates a letter and
// all its deliveries in one transaction, and AUTOINCREMENT never reuses an id. A store that
// commits concurrently must keep that order (or report by commit order) before it serves Watch.
type ListQuery struct {
	Folder     string
	Endpoint   string
	All        bool
	UnreadOnly bool
	From       string
	Thread     int64
	Awaiting   bool
	Owed       bool
	Limit      int
	BeforeID   int64
	Watch      bool
	AfterID    int64
	// Search keeps letters whose subject or body contains every word of it, case ignored;
	// each word needs MinSearchRunes characters.
	Search string
	// OpenOnly leaves out letters of closed threads.
	OpenOnly bool
}

// Closure says who closed a thread, when, and why (Note may be empty).
type Closure struct {
	By   string
	At   time.Time
	Note string
}

// Claim says who took a thread (name, or name+endpoint), when, and their note; TookOverFrom
// names the holder it was taken from with force. UserID is the holder's id.
type Claim struct {
	By, Note, TookOverFrom string
	At                     time.Time
	UserID                 int64
}

// TakenError refuses to take a thread someone else holds.
type TakenError struct {
	Claim Claim
}

func (e *TakenError) Error() string {
	msg := fmt.Sprintf("%s took it at %s", e.Claim.By, e.Claim.At.UTC().Format(time.RFC3339))
	if e.Claim.Note != "" {
		msg += fmt.Sprintf(" (note: %q)", e.Claim.Note)
	}
	return msg + "; take it over (force) only if they are not on it"
}

// MaxThreadNoteRunes caps the note that says why a thread was closed or taken.
const MaxThreadNoteRunes = 300

// MinSearchRunes is the shortest word a search can look for.
const MinSearchRunes = 3

// Header is the list-view summary of a message.
type Header struct {
	// Closed: the letter's thread is closed (see Closure).
	Closed bool
	// TakenBy is who holds the letter's thread (see Claim), "" when nobody does.
	TakenBy         string
	ID, ThreadID    int64
	InReplyTo       *int64 // the letter this one answers; nil for the first letter of a thread
	From, Subject   string
	Kind            model.Kind
	Read            bool
	Folder          string
	AttachmentCount int
	CreatedAt       time.Time
	To              []string // the recipients as the sender wrote them, in his order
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

// ErrBadSelection means a selection of letters is empty or has a bad id or range.
var ErrBadSelection = errors.New("bad_selection")

// Limits of one selection: they bound how long a move or delete holds the write lock.
const (
	MaxRangeWidth = 1000 // letter numbers one range may span
	MaxRanges     = 100  // ranges in one selection
	MaxListedIDs  = 1000 // listed ids in one selection
)

// IDRange is the letter numbers From..To, both included.
type IDRange struct{ From, To int64 }

// Selection names letters by number and by range. Listed ids are strict: each must be acted on
// or the request fails. Ranges are lenient: they cover the letters in them the caller may act on.
type Selection struct {
	IDs    []int64
	Ranges []IDRange
}

// Validate checks that the selection names something and that its ids and ranges are sane.
func (s Selection) Validate() error {
	if len(s.IDs) == 0 && len(s.Ranges) == 0 {
		return fmt.Errorf("%w: no letters given", ErrBadSelection)
	}
	if len(s.Ranges) > MaxRanges || len(s.IDs) > MaxListedIDs {
		return fmt.Errorf("%w: at most %d ranges and %d listed letters at once", ErrBadSelection, MaxRanges, MaxListedIDs)
	}
	for _, id := range s.IDs {
		if id <= 0 {
			return fmt.Errorf("%w: letter number %d", ErrBadSelection, id)
		}
	}
	for _, r := range s.Ranges {
		if r.From <= 0 || r.To < r.From {
			return fmt.Errorf("%w: range %d-%d", ErrBadSelection, r.From, r.To)
		}
		if r.To-r.From+1 > MaxRangeWidth {
			return fmt.Errorf("%w: range %d-%d spans more than %d letters", ErrBadSelection, r.From, r.To, MaxRangeWidth)
		}
	}
	return nil
}

var (
	// ErrForbidden means the caller may not do this to the letter.
	ErrForbidden = errors.New("forbidden")
	// ErrGroupLetter means the caller got the letter only through a group: they archive it, the
	// group's administrator or manager deletes it.
	ErrGroupLetter = errors.New("group_letter")
)

// DeleteResult lists the letters deleted and, for a user deleting own copies, the group letters
// in the ranges that were left (to be archived instead). Both ascending.
type DeleteResult struct {
	Deleted   []int64
	GroupOnly []int64
}
