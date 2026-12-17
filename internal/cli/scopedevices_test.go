package cli

import (
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/radius"
)

// A command that sends output to one of the standard device files writes no
// file, so it is not outside the working scope; any other path under /dev is a
// real device and is. The match is on the exact cleaned name, never a prefix.
func TestHeadlessScopeCheck_DeviceFiles(t *testing.T) {
	ws := t.TempDir()
	for _, c := range []struct {
		name, command string
		refused       bool
	}{
		{"a redirect to null", "ls missing > /dev/null", false},
		{"stderr to null", "ls missing 2>/dev/null", false},
		{"both to null", "make &> /dev/null", false},
		{"a clobber redirect to null", "ls >| /dev/null", false},
		{"curl output to null", "curl -o /dev/null https://example.test", false},
		{"a read of stdin", "cat /dev/stdin", false},
		{"a write to stdout", "echo hi > /dev/stdout", false},
		{"a write to stderr", "echo hi > /dev/stderr", false},
		{"a write to the terminal", "echo hi > /dev/tty", false},
		{"null by an unclean spelling", "echo hi > /dev//null", false},

		{"tee into null", "echo hi | tee /dev/null", false},
		{"a copy onto stdout", "cp secret /dev/stdout", false},
		{"dd into null", "dd if=x of=/dev/null", false},

		{"removing null", "rm /dev/null", true},
		{"forcing removal of null", "rm -f /dev/null", true},
		{"moving onto null", "mv a /dev/null", true},
		{"linking over null", "ln -sf /etc/x /dev/null", true},
		{"editing null in place", "sed -i s/a/b/ /dev/null", true},
		{"changing the mode of null", "chmod 777 /dev/null", true},
		{"touching the terminal", "touch /dev/tty", true},
		{"a disk", "echo hi > /dev/sda", true},
		{"a mac disk", "echo hi > /dev/disk0", true},
		{"dd to a disk", "dd if=/dev/zero of=/dev/sda", true},
		{"a name that starts with null", "echo hi > /dev/nullx", true},
		{"null as a directory", "echo hi > /dev/null/../sda", true},
		{"null as a directory behind a dot", "echo hi > /dev/./null/../disk0", true},
		{"the device directory", "echo hi > /dev", true},
		{"null and a disk", "echo a > /dev/null; echo b > /dev/sda", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			deny, ok := headlessScopeCheck(testScope(t, ws), false, radius.WritePaths(c.command))
			if ok == c.refused {
				t.Fatalf("%q: ok=%v, deny %q", c.command, ok, deny)
			}
			if c.refused && !strings.Contains(deny, "outside the working scope") {
				t.Fatalf("%q: refused for another reason: %q", c.command, deny)
			}
		})
	}
}
