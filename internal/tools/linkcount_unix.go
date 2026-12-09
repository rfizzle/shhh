//go:build unix

package tools

import (
	"os"
	"syscall"
)

// linkCount is how many names the file has, or 0 where the platform does not
// say. 0 is not 1, so a file whose count is unknown is not taken for one with
// a single name.
func linkCount(fi os.FileInfo) uint64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Nlink) //nolint:unconvert // Nlink is a narrower integer on some platforms
	}
	return 0
}
