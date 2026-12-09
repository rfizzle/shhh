package hostgittest

import (
	"os"
	"path/filepath"
	"strings"
)

// A test that asks git about a temporary directory expects to be asked about
// that directory alone. Git walks up from where it runs to find a repository,
// so a temp root inside a checkout (a session that points TMPDIR at its
// scratch space under the project) lets a test of the outside-a-repository
// path find the checkout and commit to it. The ceiling stops the walk at the
// temp root. Importing this package for its side effect sets it for the
// whole test binary:
//
//	import _ "github.com/rfizzle/shhh/internal/hostgit/hostgittest"
func init() {
	if err := os.Setenv("GIT_CEILING_DIRECTORIES", Ceiling(os.TempDir(), os.Getenv("GIT_CEILING_DIRECTORIES"))); err != nil {
		panic(err)
	}
}

// Ceiling is the GIT_CEILING_DIRECTORIES value that stops git's search for a
// repository at root, with existing, which may be empty, kept after it.
//
// Git does not walk up into a listed directory, and does not apply the
// ceiling to the directory it starts in; so the temp root itself is the right
// entry for every directory below it. Git compares an entry as written
// against the working directory it resolved, so the entry is listed both
// as given and with its symlinks resolved (macOS keeps /var as a link to
// /private/var).
func Ceiling(root, existing string) string {
	var entries []string
	seen := map[string]bool{}
	add := func(p string) {
		if p != "" && filepath.IsAbs(p) && !seen[p] {
			seen[p] = true
			entries = append(entries, p)
		}
	}
	if abs, err := filepath.Abs(root); err == nil {
		add(abs)
		if real, err := filepath.EvalSymlinks(abs); err == nil {
			add(real)
		}
	}
	for _, p := range filepath.SplitList(existing) {
		add(p)
	}
	return strings.Join(entries, string(filepath.ListSeparator))
}
