//go:build !unix

package fileguard

import "os"

// pinIdentity makes info carry the file ID of the file the path names now. On Windows
// os.Lstat leaves the ID to be read by path on the first os.SameFile, which would let a file
// swapped in after the check pass as the checked one; SameFile caches the ID once read.
// It reports false if the ID cannot be read.
func pinIdentity(info os.FileInfo) bool { return os.SameFile(info, info) }
