//go:build !unix

package fileguard

import "os"

// linkCount is not known here; Windows hard links are rare and need extra calls to count.
func linkCount(os.FileInfo) uint64 { return 1 }
