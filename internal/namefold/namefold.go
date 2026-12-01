// Package namefold compares file names the way case- and normalization-insensitive
// filesystems (APFS, NTFS) may: full Unicode case folding plus NFC.
package namefold

import (
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// Key returns the comparison key of s: NFC, full case fold, NFC again
// (folding can produce decomposed sequences).
func Key(s string) string {
	return norm.NFC.String(cases.Fold().String(norm.NFC.String(s)))
}

// Equal reports whether a and b are the same name under Key.
func Equal(a, b string) bool { return a == b || Key(a) == Key(b) }
