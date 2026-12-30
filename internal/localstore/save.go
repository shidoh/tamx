// Package localstore saves received letters into the user's local inbox folder.
package localstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/namefold"
)

const (
	dirMode        = 0o700 // saved letters are private mail: owner only
	fileMode       = 0o600
	maxSlugRunes   = 40
	letterFileName = "message.md"
	// reservedRename replaces an attachment name that would clobber the letter.
	reservedRename = "message-attachment.md"
)

// Downloader streams the blob with the given sha256 and announced size into w.
type Downloader func(ctx context.Context, sha string, size int64, w io.Writer) error

type frontmatter struct {
	ID          int64           `yaml:"id"`
	Thread      int64           `yaml:"thread"`
	From        string          `yaml:"from"`
	To          []string        `yaml:"to"`
	Subject     string          `yaml:"subject"`
	Kind        string          `yaml:"kind"`
	Date        string          `yaml:"date"`
	Attachments []frontmatterAt `yaml:"attachments"`
}

type frontmatterAt struct {
	Name   string `yaml:"name"`
	SHA256 string `yaml:"sha256"`
	Size   int64  `yaml:"size"`
}

// Save writes the letter to <inboxDir>/<date>-<id>-<slug>/ as message.md plus its
// attachments. It returns the absolute directory and the absolute attachment paths
// in attachment order. Re-saving is idempotent: intact files are not downloaded again.
// It stops at the first failure; SaveEach goes on.
func Save(ctx context.Context, inboxDir string, m api.Message, dl Downloader) (string, []string, error) {
	dir, err := makeLetterDir(inboxDir, m)
	if err != nil {
		return "", nil, err
	}
	names := attachmentNames(m.Attachments)
	files := make([]string, 0, len(names))
	for i, a := range m.Attachments {
		dst := filepath.Join(dir, names[i])
		if err := ensureFile(ctx, dst, a.SHA256, a.Size, dl); err != nil {
			return "", nil, fmt.Errorf("attachment %q: %w", names[i], err)
		}
		files = append(files, dst)
	}
	if err := writeLetter(dir, m, names); err != nil {
		return "", nil, err
	}
	return dir, files, nil
}

// SavedFile is one attachment after SaveEach: saved at the absolute Path, or not, with Err.
type SavedFile struct {
	Name string // as the sender named it: not safe to print or to use as a path
	Path string // "" when Err is set
	Err  error
}

// Saved is what SaveEach saved: the files in attachment order and message.md, unless LetterErr.
type Saved struct {
	Files     []SavedFile
	LetterErr error
}

// Complete tells whether everything was saved.
func (s Saved) Complete() bool { return s.LetterErr == nil }

// Paths are the absolute paths of the files that were saved, in attachment order.
func (s Saved) Paths() []string {
	var out []string
	for _, f := range s.Files {
		if f.Err == nil {
			out = append(out, f.Path)
		}
	}
	return out
}

// errIncomplete keeps message.md, which lists the attachments, out of a folder that lacks some.
var errIncomplete = errors.New("skipped, because some of its files are missing")

// SaveEach saves the letter like Save, but a file that fails does not keep the others from
// being saved. message.md is written last and only once every file is there, so a folder that
// has it is complete.
func SaveEach(ctx context.Context, inboxDir string, m api.Message, dl Downloader) Saved {
	out := Saved{Files: make([]SavedFile, len(m.Attachments))}
	dir, dirErr := makeLetterDir(inboxDir, m)
	names := attachmentNames(m.Attachments)
	for i, a := range m.Attachments {
		f := SavedFile{Name: a.Name, Err: dirErr}
		if dirErr == nil {
			dst := filepath.Join(dir, names[i])
			if f.Err = ensureFile(ctx, dst, a.SHA256, a.Size, dl); f.Err == nil {
				f.Path = dst
			}
		}
		if f.Err != nil {
			out.LetterErr = errIncomplete
		}
		out.Files[i] = f
	}
	switch {
	case dirErr != nil:
		out.LetterErr = dirErr
	case out.LetterErr == nil:
		out.LetterErr = writeLetter(dir, m, names)
	}
	return out
}

// makeLetterDir creates the letter's folder in inboxDir and returns its absolute path.
func makeLetterDir(inboxDir string, m api.Message) (string, error) {
	absInbox, err := filepath.Abs(inboxDir)
	if err != nil {
		return "", fmt.Errorf("resolve inbox dir: %w", err)
	}
	dir := filepath.Join(absInbox, fmt.Sprintf("%s-%d-%s", m.CreatedAt.UTC().Format("2006-01-02"), m.ID, slug(m.Subject)))
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return "", fmt.Errorf("create message dir: %w", err)
	}
	return dir, nil
}

// writeLetter writes message.md into dir; names are the attachments' local file names.
func writeLetter(dir string, m api.Message, names []string) error {
	meta := make([]frontmatterAt, len(names))
	for i, a := range m.Attachments {
		meta[i] = frontmatterAt{Name: names[i], SHA256: a.SHA256, Size: a.Size}
	}
	letter, err := renderLetter(m, meta)
	if err != nil {
		return err
	}
	if err := writeAtomic(filepath.Join(dir, letterFileName), func(w io.Writer) error {
		_, err := w.Write(letter)
		return err
	}); err != nil {
		return fmt.Errorf("write %s: %w", letterFileName, err)
	}
	return nil
}

func renderLetter(m api.Message, atts []frontmatterAt) ([]byte, error) {
	fm, err := yaml.Marshal(frontmatter{
		ID: m.ID, Thread: m.ThreadID, From: m.From, To: m.To, Subject: m.Subject,
		Kind: m.Kind, Date: m.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"), Attachments: atts,
	})
	if err != nil {
		return nil, fmt.Errorf("encode frontmatter: %w", err)
	}
	return []byte("---\n" + string(fm) + "---\n" + m.Body), nil
}

// ensureFile makes dst hold the blob with the given sha, downloading only if needed.
func ensureFile(ctx context.Context, dst, sha string, size int64, dl Downloader) error {
	if got, err := fileSHA(dst); err == nil && got == sha {
		return nil
	}
	return writeAtomic(dst, func(w io.Writer) error {
		h := sha256.New()
		if err := dl(ctx, sha, size, io.MultiWriter(w, h)); err != nil {
			return fmt.Errorf("download: %w", err)
		}
		if got := hex.EncodeToString(h.Sum(nil)); got != sha {
			return fmt.Errorf("sha256 mismatch: got %s, want %s", got, sha)
		}
		return nil
	})
}

func fileSHA(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// writeAtomic writes via a temp file in the target directory and renames it into place.
func writeAtomic(dst string, fill func(w io.Writer) error) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".tmp-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if err = fill(tmp); err != nil {
		return err
	}
	if err = tmp.Chmod(fileMode); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dst)
}

// attachmentNames derives a safe, unique, deterministic file name per attachment.
func attachmentNames(atts []api.AttachmentRef) []string {
	used := map[string]bool{}
	out := make([]string, len(atts))
	for i, a := range atts {
		name := safeBase(a.Name)
		if name == "" {
			name = "attachment-" + strconv.Itoa(i+1)
		}
		if namefold.Equal(name, letterFileName) {
			name = reservedRename
		}
		if isInstructionFile(name) {
			name += instructionSuffix
		}
		out[i] = uniqueName(name, used)
	}
	return out
}

// instructionSuffix is appended to attachments named like files that agent harnesses load as instructions.
const instructionSuffix = ".attachment"

// instructionFiles are names (namefold keys) harnesses read as instructions or
// configuration when found in a directory.
var instructionFiles = foldSet(
	"claude.md", "claude.local.md", "agents.md", "agent.md", "agents.override.md", "gemini.md",
	"conventions.md", "copilot-instructions.md", ".cursorrules", ".windsurfrules", ".clinerules",
	".roorules", ".goosehints", ".mcp.json", ".git",
	"opencode.json", "opencode.jsonc", "crush.md", "qwen.md", ".aider.conf.yml", ".continuerules",
	".envrc", ".cursorignore",
)

func foldSet(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[namefold.Key(n)] = true
	}
	return m
}

func isInstructionFile(name string) bool { return instructionFiles[namefold.Key(name)] }

// windowsDevice matches names Windows reserves for devices, with any extension.
var windowsDevice = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[1-9]|lpt[1-9])(\..*)?$`)

// safeBase returns the last path element (treating both / and \ as separators),
// or "" if it is not acceptable as a file name on any supported system.
func safeBase(name string) string {
	// Trailing dots and spaces are dropped by Windows ("CLAUDE.md." opens CLAUDE.md).
	base := strings.TrimRight(path.Base(strings.ReplaceAll(name, `\`, "/")), ". ")
	if base == "" || base == "." || base == ".." || base == "/" || strings.ContainsAny(base, "\x00:<>\"|?*") || windowsDevice.MatchString(base) {
		return ""
	}
	for _, r := range base {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' {
			return ""
		}
	}
	return base
}

// uniqueName adds -2, -3 ... before the extension until the name is unused
// (under namefold, so it is stable on case- and normalization-insensitive filesystems too).
func uniqueName(name string, used map[string]bool) string {
	cand := name
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	if stem == "" { // dotfile such as ".bashrc"
		stem, ext = name, ""
	}
	for n := 2; used[namefold.Key(cand)]; n++ {
		cand = stem + "-" + strconv.Itoa(n) + ext
	}
	used[namefold.Key(cand)] = true
	return cand
}

// slug lower-cases s, keeps Unicode letters and digits, collapses other runs into
// '-', trims and limits to maxSlugRunes. Empty result becomes "message".
func slug(s string) string {
	var b []rune
	pendingDash := false
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if pendingDash && len(b) > 0 {
				b = append(b, '-')
			}
			pendingDash = false
			b = append(b, r)
		} else {
			pendingDash = true
		}
	}
	if len(b) > maxSlugRunes {
		b = b[:maxSlugRunes]
	}
	out := strings.Trim(string(b), "-")
	if out == "" {
		return "message"
	}
	return out
}
