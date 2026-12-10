// Package datadirtest keeps a test binary away from the person's data
// directory.
package datadirtest

import (
	"os"
	"path/filepath"
	"strings"
)

// A test binary resolves the data directory the way shhh does, and shhh's
// readers refuse every path under it. A shhh session gives the commands it
// runs a temp root inside the data directory, so under it every t.TempDir()
// path is a path the readers refuse. Importing this package for its side
// effect pins the data directory for the whole test binary, away from the
// temp root:
//
//	import _ "github.com/rfizzle/shhh/internal/storage/datadir/datadirtest"
//
// A test that pins its own with t.Setenv still overrides it.
func init() {
	if v, ok := Pin(os.TempDir(), os.Getenv("XDG_DATA_HOME")); ok {
		if err := os.Setenv("XDG_DATA_HOME", v); err != nil {
			panic(err)
		}
	}
}

// Pin reports the XDG_DATA_HOME a test binary should have, and whether it
// differs from current. current is kept when it is set and its data directory
// (current/shhh) is not the temp root or an ancestor of it, in either
// spelling of the root. Otherwise the answer is a directory beside the
// tests' scratch space, under the root. Nothing is created: the variable is
// only a name.
func Pin(root, current string) (string, bool) {
	roots := spellings(root)
	if current != "" && !ancestor(filepath.Join(current, "shhh"), roots) {
		return current, false
	}
	return filepath.Join(roots[0], "shhh-test-data"), true
}

// spellings is root as given, made absolute, and with symlinks resolved
// (macOS keeps /var as a link to /private/var).
func spellings(root string) []string {
	abs, err := filepath.Abs(root)
	if err != nil {
		abs = root
	}
	out := []string{abs}
	if real, err := filepath.EvalSymlinks(abs); err == nil && real != abs {
		out = append(out, real)
	}
	return out
}

// ancestor reports whether dir is, or contains, any of the roots.
func ancestor(dir string, roots []string) bool {
	dir = filepath.Clean(dir)
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	candidates := []string{dir}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		candidates = append(candidates, real)
	}
	for _, d := range candidates {
		for _, r := range roots {
			if r == d || strings.HasPrefix(r, d+string(filepath.Separator)) {
				return true
			}
		}
	}
	return false
}
