package model

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Kind is the message kind.
type Kind string

const (
	KindRequest Kind = "request"
	KindInfo    Kind = "info"
)

// Valid reports whether k is a known kind.
func (k Kind) Valid() bool { return k == KindRequest || k == KindInfo }

// PostMode says who may write to a group. Administrators may always write.
type PostMode string

const (
	// PostAnyone lets every user write to the group.
	PostAnyone PostMode = "anyone"
	// PostMembers lets its members and managers write.
	PostMembers PostMode = "members"
	// PostAnnounce lets only its managers write.
	PostAnnounce PostMode = "announce"
)

// ErrBadPostMode means the post mode is not one of the known ones.
var ErrBadPostMode = errors.New("bad_post_mode")

// Valid reports whether p is a known post mode.
func (p PostMode) Valid() bool { return p == PostAnyone || p == PostMembers || p == PostAnnounce }

// Note says who may write to a group run in mode p: "only members write", "only managers
// write", or "" for anyone and for an empty mode (servers before 0.7.0 do not say).
func (p PostMode) Note() string {
	switch p {
	case PostMembers:
		return "only members write"
	case PostAnnounce:
		return "only managers write"
	}
	return ""
}

const (
	FolderInbox   = "Inbox"
	FolderArchive = "Archive"
	FolderSent    = "Sent"
	// FolderMuted is an ordinary folder; mute rules file letters into it already read.
	FolderMuted = "Muted"
	// FolderAll is a listing filter, not a folder: every folder of the user plus his sent letters.
	FolderAll = "*"
)

const maxFolderLen = 100

// ErrReservedFolder means the folder is virtual and cannot be a move target.
var ErrReservedFolder = errors.New("reserved_folder")

// ErrBadFolder means the folder name is malformed.
var ErrBadFolder = errors.New("bad_folder")

// ValidateFolder checks a folder name for use as a move target or rule action.
func ValidateFolder(name string) error {
	if name == FolderSent {
		return ErrReservedFolder
	}
	if name == "" || utf8.RuneCountInString(name) > maxFolderLen {
		return fmt.Errorf("%w: length", ErrBadFolder)
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == "" {
			return fmt.Errorf("%w: empty segment", ErrBadFolder)
		}
		if seg == "." || seg == ".." {
			return fmt.Errorf("%w: segment %q", ErrBadFolder, seg)
		}
		for _, r := range seg {
			if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune(" ._-", r) {
				return fmt.Errorf("%w: character %q", ErrBadFolder, r)
			}
		}
	}
	return nil
}

// Attachment describes a file attached to a message.
type Attachment struct {
	Name   string
	SHA256 string
	Size   int64
}

// Message is a single letter.
type Message struct {
	ID, ThreadID int64
	InReplyTo    *int64
	From         string
	To           []string
	Subject      string
	Body         string
	Kind         Kind
	Client       string
	Attachments  []Attachment
	CreatedAt    time.Time
}

// ConditionToMe is the Condition.To value meaning "addressed to the recipient personally".
const ConditionToMe = "me"

// Condition matches messages; an empty field is not checked. From is a user or group name;
// To is ConditionToMe, a group or a user name.
type Condition struct {
	From, To, SubjectContains string
	Kind                      Kind
	ThreadID                  int64
}

// Action says what a rule does with a matching message.
// Ignore drops the delivery altogether and excludes Folder and MarkRead.
type Action struct {
	Folder   string
	MarkRead bool
	Ignore   bool
}

// Rule is a filing rule of one user.
type Rule struct {
	ID       int64
	Position int
	Cond     Condition
	Act      Action
}
