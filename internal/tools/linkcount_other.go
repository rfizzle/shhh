//go:build !unix

package tools

import "os"

// linkCount is 0 where the platform has no link count to read: unknown, which
// is not 1, so nothing there is taken for a file with a single name.
func linkCount(os.FileInfo) uint64 { return 0 }
