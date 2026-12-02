//go:build unix

package tools

import "syscall"

// openNoFollow makes an open fail on a final component that is a link.
const openNoFollow = syscall.O_NOFOLLOW
