package localstore

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/shidoh/tamx/internal/model"
)

const (
	// draftVersion is the layout of a draft file; a file of another one is not read.
	draftVersion = 1
	// maxDraftBytes caps a draft file, written or read: far above the longest letter a server
	// takes by default, and little enough to read at once.
	maxDraftBytes = 4 << 20
	draftExt      = ".json"
)

var (
	// ErrDraftDamaged means that a draft file is there but is not a draft this version reads.
	ErrDraftDamaged = errors.New("the file is damaged")
	// ErrDraftTooLarge means that a letter is longer than a draft may be.
	ErrDraftTooLarge = errors.New("too large")
)

// DraftKey says whose draft it is: the account's name in the config, its server and the user
// signed in there.
type DraftKey struct{ Account, Server, User string }

// file is the draft's file name: a hash, so that no name can lead out of the folder and the
// server's address is not written down.
func (k DraftKey) file() string {
	h := sha256.New()
	for _, s := range []string{k.Account, strings.TrimRight(k.Server, "/"), k.User} {
		fmt.Fprintf(h, "%d:%s", len(s), s) // the length keeps "ab"+"c" apart from "a"+"bc"
	}
	return hex.EncodeToString(h.Sum(nil)) + draftExt
}

// Draft is an unfinished letter. Reply is the letter it answers, nil for a new one.
type Draft struct {
	To      []string    `json:"to,omitempty"`
	Subject string      `json:"subject"`
	Body    string      `json:"body"`
	Attach  []string    `json:"attach,omitempty"`
	Kind    string      `json:"kind"`
	Reply   *DraftReply `json:"reply,omitempty"`
}

// DraftReply is the letter a draft answers, to everyone on it when All, and the recipients
// shown for it.
type DraftReply struct {
	ID    int64    `json:"id"`
	All   bool     `json:"all"`
	Shown []string `json:"shown"`
}

// draftFile is a draft on disk.
type draftFile struct {
	Version int `json:"version"`
	Draft
}

// Drafts keeps one unfinished letter per DraftKey in a folder. Save, Load and Remove only note
// what is to be done and return a function that does the file work; whichever of these functions
// runs first does everything noted before it too. So the order of the calls is the order on
// disk, however late or out of turn the functions run.
type Drafts struct {
	dir string

	mu     sync.Mutex // guards queue and lastID; never held during file work
	queue  []func()
	lastID int64

	work  sync.Mutex       // held during file work; guards owner
	owner map[string]int64 // the letter last saved in each file
}

// NewDrafts keeps drafts in dir, which is created with the first one.
func NewDrafts(dir string) *Drafts { return &Drafts{dir: dir, owner: map[string]int64{}} }

// NewLetter returns a number for a letter being written, unused so far.
func (d *Drafts) NewLetter() int64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.lastID++
	return d.lastID
}

// Flush does the file work noted and not done yet.
func (d *Drafts) Flush() {
	d.work.Lock()
	defer d.work.Unlock()
	d.mu.Lock()
	queue := d.queue
	d.queue = nil
	d.mu.Unlock()
	for _, do := range queue {
		do()
	}
}

func (d *Drafts) note(do func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.queue = append(d.queue, do)
}

// Save makes draft, of the given letter, the draft of key. Relative attachment paths are kept
// as absolute ones: the draft may be restored in another folder.
func (d *Drafts) Save(key DraftKey, letter int64, draft Draft) func() error {
	var err error
	d.note(func() {
		if err = d.write(key.file(), draft); err == nil {
			d.owner[key.file()] = letter
		}
	})
	return func() error { d.Flush(); return err }
}

// Remove deletes the draft of key if it is the given letter's: saved last by it, or restored
// into it.
func (d *Drafts) Remove(key DraftKey, letter int64, restored bool) func() error {
	var err error
	d.note(func() {
		if !restored && d.owner[key.file()] != letter {
			return
		}
		if err = os.Remove(filepath.Join(d.dir, key.file())); errors.Is(err, fs.ErrNotExist) {
			err = nil
		}
	})
	return func() error { d.Flush(); return err }
}

// Load reads the draft of key; without one the error is fs.ErrNotExist.
func (d *Drafts) Load(key DraftKey) func() (Draft, error) {
	var draft Draft
	var err error
	d.note(func() { draft, err = readDraft(filepath.Join(d.dir, key.file())) })
	return func() (Draft, error) { d.Flush(); return draft, err }
}

func (d *Drafts) write(name string, draft Draft) error {
	draft.Attach = absPaths(draft.Attach)
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(draftFile{Version: draftVersion, Draft: draft}); err != nil {
		return fmt.Errorf("encode draft: %w", err)
	}
	if b.Len() > maxDraftBytes {
		return ErrDraftTooLarge
	}
	if err := os.MkdirAll(d.dir, dirMode); err != nil {
		return fmt.Errorf("create drafts dir: %w", err)
	}
	if err := os.Chmod(d.dir, dirMode); err != nil { // it may have been there, open to others
		return fmt.Errorf("protect drafts dir: %w", err)
	}
	if err := writeAtomic(filepath.Join(d.dir, name), func(w io.Writer) error {
		_, err := w.Write(b.Bytes())
		return err
	}); err != nil {
		return fmt.Errorf("write draft: %w", err)
	}
	return nil
}

// absPaths returns paths made absolute; one that cannot be is kept as it is.
func absPaths(paths []string) []string {
	if paths == nil {
		return nil
	}
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = p
		if abs, err := filepath.Abs(p); err == nil {
			out[i] = abs
		}
	}
	return out
}

func readDraft(path string) (Draft, error) {
	st, err := os.Stat(path)
	if err != nil {
		return Draft{}, fmt.Errorf("read draft: %w", err)
	}
	if !st.Mode().IsRegular() {
		return Draft{}, ErrDraftDamaged
	}
	f, err := os.Open(path)
	if err != nil {
		return Draft{}, fmt.Errorf("read draft: %w", err)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxDraftBytes+1))
	if err != nil {
		return Draft{}, fmt.Errorf("read draft: %w", err)
	}
	if len(b) > maxDraftBytes {
		return Draft{}, ErrDraftTooLarge
	}
	var got draftFile
	if err := json.Unmarshal(b, &got); err != nil {
		return Draft{}, fmt.Errorf("%w: %w", ErrDraftDamaged, err)
	}
	if got.Version != draftVersion || !model.Kind(got.Kind).Valid() || (got.Reply != nil && got.Reply.ID <= 0) {
		return Draft{}, ErrDraftDamaged
	}
	return got.Draft, nil
}
