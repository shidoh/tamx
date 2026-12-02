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

	"github.com/shidoh/tamx/internal/namefold"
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
	denied   []string          // namefold keys of always-denied paths (with their subtrees)
}

// New builds a Guard. repoRoot may be empty. Roots are symlink-resolved;
// allowed dirs that do not exist are skipped (nothing can be read from them).
// denyPaths (files or directories, such as the client config) are always denied.
func New(repoRoot string, allowedDirs []string, denyPaths ...string) (*Guard, error) {
	g := &Guard{}
	for _, p := range denyPaths {
		real, err := resolveLoose(p)
		if err != nil {
			return nil, fmt.Errorf("deny path %q: %w", p, err)
		}
		g.denied = append(g.denied, namefold.Key(real))
	}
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

// resolveLoose resolves symlinks in the longest existing prefix of p, so a deny
// path that does not exist yet still compares equal to its future real path.
func resolveLoose(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real, nil
	}
	parent := filepath.Dir(abs)
	if parent == abs {
		return abs, nil
	}
	dir, err := resolveLoose(parent)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, filepath.Base(abs)), nil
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
		// Folded: matching is case- and normalization-insensitive on every OS
		// (fail closed; on case-sensitive filesystems this may over-deny).
		patterns = append(patterns, gitignore.ParsePattern(namefold.Key(line), nil))
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read %s: %w", ignoreFileName, err)
	}
	return gitignore.NewMatcher(patterns), nil
}

// Check returns the absolute, symlink-resolved path (spelled as on disk) if the
// agent may read it, a *DeniedError if not, or a plain error if the file cannot be resolved.
func (g *Guard) Check(path string) (string, error) {
	real, _, err := g.CheckFile(path)
	return real, err
}

// CheckFile is Check that also returns the checked file's info, so the caller can make sure
// the file it opens afterwards is the same one (os.SameFile).
func (g *Guard) CheckFile(path string) (string, os.FileInfo, error) {
	real, err := g.resolve(path)
	if err != nil {
		return "", nil, err
	}
	// Lstat: a last segment swapped for a symlink after resolving is not a regular file.
	info, err := os.Lstat(real)
	if err != nil {
		return "", nil, fmt.Errorf("stat %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return "", nil, fmt.Errorf("%s: not a regular file", path)
	}
	if !pinIdentity(info) {
		return "", nil, fmt.Errorf("%s: cannot identify the file", path)
	}
	// A hard link inside a root can be the same file as one outside every root.
	if linkCount(info) > 1 {
		return "", nil, &DeniedError{Path: path, Reason: ReasonBuiltin}
	}
	return real, info, nil
}

// resolve turns path into its on-disk spelling inside a root and applies the deny lists.
func (g *Guard) resolve(path string) (string, error) {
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
		// Do not let the error text reveal whether files outside the roots exist.
		if _, ok := g.rootFor(abs); !ok {
			return "", &DeniedError{Path: path, Reason: ReasonOutsideAllowed}
		}
		return "", fmt.Errorf("resolve %s: %w", path, err)
	}

	root, ok := g.rootFor(real)
	if !ok {
		return "", &DeniedError{Path: path, Reason: ReasonOutsideAllowed}
	}
	// rootFor guarantees real is inside root, so Rel cannot fail.
	rel, _ := filepath.Rel(root, real)
	// Deny lists apply to the on-disk names: a case-insensitive filesystem opens
	// "ſecrets/x" as "secrets/x", so the spelling the caller used must not decide.
	segs, ok := canonicalSegs(root, strings.Split(filepath.ToSlash(rel), "/"))
	if !ok {
		return "", &DeniedError{Path: path, Reason: ReasonOutsideAllowed}
	}
	real = filepath.Join(append([]string{root}, segs...)...)

	if builtinDenied(segs) || g.explicitlyDenied(real) {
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

// explicitlyDenied reports whether real is, or lies under, one of the deny paths.
func (g *Guard) explicitlyDenied(real string) bool {
	key := namefold.Key(real)
	for _, d := range g.denied {
		if key == d || isInside(d, key) {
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
	folded := make([]string, len(segs))
	for i, s := range segs {
		folded[i] = namefold.Key(s)
	}
	for i := 1; i < len(folded); i++ {
		if g.matcher.Match(folded[:i], true) {
			return true
		}
	}
	return g.matcher.Match(folded, false)
}
