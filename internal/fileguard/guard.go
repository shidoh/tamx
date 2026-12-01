// Package fileguard decides which local files the agent may attach to mail.
package fileguard

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-git/go-git/v5/plumbing/format/gitignore"
)

// Reasons a path can be denied.
const (
	ReasonOutsideAllowed = "outside_allowed"
	ReasonTamxignore     = "tamxignore"
	ReasonBuiltin        = "builtin"
)

const ignoreFileName = ".tamxignore"

// DeniedError reports a path the agent is not allowed to read.
type DeniedError struct {
	Path   string
	Reason string
}

func (e *DeniedError) Error() string { return e.Path + ": " + e.Reason }

// Guard checks paths against repo/allowed roots, built-in denies and .tamxignore.
type Guard struct {
	repoRoot string // symlink-resolved, may be empty
	allowed  []string
	matcher  gitignore.Matcher // nil when no repo or no patterns
}

// New builds a Guard. repoRoot may be empty. Roots are symlink-resolved;
// allowed dirs that do not exist are skipped (nothing can be read from them).
func New(repoRoot string, allowedDirs []string) (*Guard, error) {
	g := &Guard{}
	if repoRoot != "" {
		root, err := resolveRoot(repoRoot)
		if err != nil {
			return nil, fmt.Errorf("repo root: %w", err)
		}
		g.repoRoot = root
		if g.matcher, err = loadIgnore(root); err != nil {
			return nil, err
		}
	}
	for _, d := range allowedDirs {
		dir, err := resolveRoot(d)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("allowed dir %q: %w", d, err)
		}
		g.allowed = append(g.allowed, dir)
	}
	return g, nil
}

func resolveRoot(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

func loadIgnore(root string) (gitignore.Matcher, error) {
	f, err := os.Open(filepath.Join(root, ignoreFileName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", ignoreFileName, err)
	}
	defer f.Close()
	var patterns []gitignore.Pattern
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), " \t\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		patterns = append(patterns, gitignore.ParsePattern(line, nil))
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read %s: %w", ignoreFileName, err)
	}
	return gitignore.NewMatcher(patterns), nil
}

// Check returns the absolute, symlink-resolved path if the agent may read it,
// a *DeniedError if not, or a plain error if the file cannot be resolved.
func (g *Guard) Check(path string) (string, error) {
	abs := path
	if !filepath.IsAbs(path) {
		if g.repoRoot == "" {
			return "", &DeniedError{Path: path, Reason: ReasonOutsideAllowed}
		}
		abs = filepath.Join(g.repoRoot, path)
	}
	abs = filepath.Clean(abs)
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", path, err)
	}

	root, ok := g.rootFor(real)
	if !ok {
		return "", &DeniedError{Path: path, Reason: ReasonOutsideAllowed}
	}
	rel, _ := filepath.Rel(root, real)
	segs := strings.Split(filepath.ToSlash(rel), "/")

	if builtinDenied(segs) {
		return "", &DeniedError{Path: path, Reason: ReasonBuiltin}
	}
	if root == g.repoRoot && g.ignored(segs) {
		return "", &DeniedError{Path: path, Reason: ReasonTamxignore}
	}
	return real, nil
}

// rootFor returns the repo or allowed root containing p.
func (g *Guard) rootFor(p string) (string, bool) {
	roots := g.allowed
	if g.repoRoot != "" {
		roots = append([]string{g.repoRoot}, roots...)
	}
	for _, r := range roots {
		if isInside(r, p) {
			return r, true
		}
	}
	return "", false
}

func isInside(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	if err != nil || rel == "." {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func builtinDenied(segs []string) bool {
	for _, s := range segs {
		if strings.HasPrefix(s, ".env") || strings.HasSuffix(s, ".pem") ||
			strings.HasSuffix(s, ".key") || strings.HasPrefix(s, "id_") ||
			s == ".git" || s == ".ssh" {
			return true
		}
	}
	return false
}

// ignored reports whether the file or any ancestor directory matches .tamxignore.
func (g *Guard) ignored(segs []string) bool {
	if g.matcher == nil {
		return false
	}
	for i := 1; i < len(segs); i++ {
		if g.matcher.Match(segs[:i], true) {
			return true
		}
	}
	return g.matcher.Match(segs, false)
}

// FindRepoRoot walks up from dir looking for .git; returns "" if none.
func FindRepoRoot(dir string) string {
	d, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	for {
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			return d
		}
		parent := filepath.Dir(d)
		if parent == d {
			return ""
		}
		d = parent
	}
}
