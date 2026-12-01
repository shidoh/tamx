package fileguard

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/shidoh/tamx/internal/namefold"
)

// canonicalSegs maps each segment below root to the name its directory entry has
// on disk: the exact match if present, else the entry equal under namefold.
// ok is false if some segment has no such entry (the filesystem resolved it in a
// way we cannot reproduce, so the caller must deny).
func canonicalSegs(root string, segs []string) ([]string, bool) {
	out := make([]string, 0, len(segs))
	dir := root
	for _, seg := range segs {
		name, ok := onDiskName(dir, seg)
		if !ok {
			return nil, false
		}
		out = append(out, name)
		dir = filepath.Join(dir, name)
	}
	return out, true
}

func onDiskName(dir, seg string) (string, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	folded := ""
	for _, e := range entries {
		if e.Name() == seg {
			return seg, true
		}
		if folded == "" && namefold.Equal(e.Name(), seg) {
			folded = e.Name()
		}
	}
	return folded, folded != ""
}

// Built-in denies, compared against namefold keys of the on-disk names.
var (
	deniedNames = map[string]bool{
		".git": true, ".ssh": true, ".aws": true, ".kube": true, ".docker": true,
		".gnupg": true, ".netrc": true, ".git-credentials": true, ".npmrc": true, ".pypirc": true,
	}
	deniedPrefixes = []string{".env", "id_"}
	deniedSuffixes = []string{
		".pem", ".key", ".p12", ".pfx", ".jks", ".keystore", ".tfstate",
		"_history", // shell and REPL histories: .bash_history, .zsh_history, ...
	}
	deniedInfixes = []string{".tfstate."} // terraform.tfstate.backup and similar
)

// builtinDenied checks every segment case- and normalization-insensitively
// (APFS/NTFS) after trimming trailing dots and spaces (Windows aliasing).
// A segment with ':' (Windows alternate data streams) is denied outright.
func builtinDenied(segs []string) bool {
	for _, raw := range segs {
		if strings.Contains(raw, ":") {
			return true
		}
		if deniedSegment(namefold.Key(strings.TrimRight(raw, ". "))) {
			return true
		}
	}
	return false
}

func deniedSegment(s string) bool {
	if deniedNames[s] {
		return true
	}
	for _, p := range deniedPrefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	for _, suf := range deniedSuffixes {
		if strings.HasSuffix(s, suf) {
			return true
		}
	}
	for _, in := range deniedInfixes {
		if strings.Contains(s, in) {
			return true
		}
	}
	return false
}

// FindRepoRoot walks up from dir looking for .git; returns "" if none. It never
// returns the home directory or the filesystem root (a dotfiles repo in $HOME
// would expose the whole home): those must be passed explicitly with --repo.
func FindRepoRoot(dir string) string {
	d, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	home := homeDirs()
	for {
		parent := filepath.Dir(d)
		if parent == d || isHome(home, d) {
			return ""
		}
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			return d
		}
		d = parent
	}
}

func isHome(home map[string]bool, d string) bool {
	if home[d] {
		return true
	}
	real, err := filepath.EvalSymlinks(d)
	return err == nil && home[real]
}

// homeDirs returns the home directory as given and symlink-resolved.
func homeDirs() map[string]bool {
	out := map[string]bool{}
	h, err := os.UserHomeDir()
	if err != nil || h == "" {
		return out
	}
	out[filepath.Clean(h)] = true
	if real, err := filepath.EvalSymlinks(h); err == nil {
		out[real] = true
	}
	return out
}
