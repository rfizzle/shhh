// Package covered judges a link met under the paths a checkout's trust answer
// covers. The answer records a link as its target string, not as what it
// points at, so what a loader reads through one was never digested — unless
// it lands inside another covered path, whose files are digested under their
// own names. That is the one link that may load; every other refuses its
// kind, and the error is the sentence the person is shown.
// See docs/capabilities/approvals-and-safety.md#a-link-loads-only-into-what-trust-covers.
package covered

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Inside reports the covered path, one of covered (root-relative, slash
// separated), that path lands in once every link along it is followed. A
// covered path that is itself a link is never one it may land in: its own
// target was never digested. Anything that cannot be followed — a dangling
// link, a loop — is refused, as is a landing outside every covered path,
// elsewhere in the checkout included.
func Inside(root string, covered []string, path string) (string, error) {
	rel := slashRel(root, path)
	target, err := os.Readlink(path)
	if err != nil {
		target = path
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", errors.New(rel + " is a link to " + target + ", which is not there")
	}
	for _, c := range covered {
		p := filepath.Join(root, filepath.FromSlash(c))
		info, err := os.Lstat(p)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		base, err := filepath.EvalSymlinks(p)
		if err != nil {
			continue
		}
		if real == base || strings.HasPrefix(real, base+string(filepath.Separator)) {
			return c, nil
		}
	}
	return "", errors.New(rel + " is a link to " + target + ", outside what trust covers")
}

// slashRel is path stated from root with forward slashes, as every surface
// names a covered path.
func slashRel(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		rel = path
	}
	return filepath.ToSlash(rel)
}
