package mcpserver

import (
	"errors"
	"strings"
	"unicode/utf8"
)

// maxSubjectRunes is the server's subject limit; a built reply subject is cut to it.
const maxSubjectRunes = 300

// ReplySubject is the subject of a reply to a letter with subject orig: "Re: orig" unless it
// already starts with "re:", cut to the server's subject limit.
func ReplySubject(orig string) string {
	s := orig
	if !strings.HasPrefix(strings.ToLower(s), "re:") {
		s = "Re: " + s
	}
	if utf8.RuneCountInString(s) > maxSubjectRunes {
		s = string([]rune(s)[:maxSubjectRunes])
	}
	return s
}

// CheckLetter checks what the server would refuse anyway, before any file is uploaded: a new
// letter needs a subject, and every letter needs a body or at least one file.
func CheckLetter(subject, body string, files int, reply bool) error {
	if !reply && strings.TrimSpace(subject) == "" {
		return errors.New("subject is required")
	}
	if strings.TrimSpace(body) == "" && files == 0 {
		return errors.New("the letter is empty: write a body or attach a file")
	}
	return nil
}
