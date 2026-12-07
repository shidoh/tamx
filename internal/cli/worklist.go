package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/shidoh/tamx/internal/accounts"
)

// The CLI numbers inbox lines by position, like taskwarrior, and remembers the last listing so
// that commands can take those positions. The list lives next to the client config, one per
// config file: "config.toml" keeps it in "config.toml.last-list.json". An agent harness keeps its
// own listing beside it (listowner.go), so that it does not renumber the person's.
const (
	listFileSuffix = ".last-list.json"
	listFilePerm   = 0o600
	listDirPerm    = 0o700
)

// listedLetter is one line of the last listing.
type listedLetter struct {
	Account string `json:"account"`
	Team    string `json:"team,omitempty"`
	ID      int64  `json:"id"`
}

// workList is the last listing, in the order shown: position N is Letters[N-1].
type workList struct {
	// Folder is the folder listed; Sent holds the recipients' copies, which the sender cannot move
	// or delete.
	Folder  string         `json:"folder,omitempty"`
	Letters []listedLetter `json:"letters"`
}

var errNoList = errors.New("no list yet: run tamx inbox first, or give the letter number (e.g. corp#57)")

func newWorkList(folder string, hs []accounts.Header) workList {
	l := workList{Folder: folder, Letters: make([]listedLetter, len(hs))}
	for i, h := range hs {
		l.Letters[i] = listedLetter{Account: h.Account, Team: h.Team, ID: h.ID}
	}
	return l
}

// saveList replaces the last listing atomically. When it cannot, it removes the old one, so that
// positions never point into a listing other than the one shown.
func saveList(path string, l workList) error {
	if err := writeList(path, l); err != nil {
		_ = os.Remove(path)
		return fmt.Errorf("remembering the list for commands that take positions: %w", err)
	}
	return nil
}

func writeList(path string, l workList) error {
	data, err := json.Marshal(l)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, listDirPerm); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if err := writeAndClose(tmp, data); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

func writeAndClose(f *os.File, data []byte) error {
	if err := f.Chmod(listFilePerm); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	// The rename must never put a list in place that is not on disk yet.
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// loadList reads the last listing; errNoList when there is none.
func loadList(path string) (workList, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return workList{}, errNoList
	}
	if err != nil {
		return workList{}, fmt.Errorf("reading the last list: %w", err)
	}
	var l workList
	if err := json.Unmarshal(data, &l); err != nil {
		return workList{}, fmt.Errorf("reading the last list %s: %w; run tamx inbox again", path, err)
	}
	return l, nil
}

// at returns the letters at positions from..to (1-based, inclusive).
func (l workList) at(from, to int) ([]listedLetter, error) {
	if to > len(l.Letters) {
		return nil, fmt.Errorf("no letter at position %d: the last list has %s; run tamx inbox to list again",
			to, positionsText(len(l.Letters)))
	}
	return l.Letters[from-1 : to], nil
}

func positionsText(n int) string {
	switch n {
	case 0:
		return "no letters"
	case 1:
		return "position 1 only"
	}
	return fmt.Sprintf("positions 1-%d", n)
}
