//go:build unix

package fileguard

import "os"

// pinIdentity is a no-op on Unix: os.Lstat already carries the device and inode.
func pinIdentity(os.FileInfo) bool { return true }
