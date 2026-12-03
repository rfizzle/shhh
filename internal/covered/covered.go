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
	"unicode"
)

// Inside reports the covered path, one of covered (root-relative, slash
// separated), that path lands in once every link along it is followed. Every
// hop has to stay inside the checkout: a link through a directory outside it
// lands where that directory's owner says, and can be pointed elsewhere while
// a session runs without any digest moving. A covered path that is itself a
// link is never one it may land in: its own target was never digested.
// Anything that cannot be followed — a dangling link, a loop — is refused, as
// is a landing outside every covered path, elsewhere in the checkout
// included.
func Inside(root string, covered []string, path string) (string, error) {
	target, err := os.Readlink(path)
	if err != nil {
		target = path
	}
	say := Plain(slashRel(root, path)) + " is a link to " + Plain(target)
	real, err := follow(root, path)
	switch {
	case errors.Is(err, errMissing):
		return "", errors.New(say + ", which is not there")
	case err != nil:
		return "", errors.New(say + ", outside what trust covers")
	}
	for _, c := range covered {
		p := filepath.Join(root, filepath.FromSlash(c))
		info, err := os.Lstat(p)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		base, err := follow(root, p)
		if err != nil {
			continue
		}
		if _, ok := under(base, real); ok {
			return c, nil
		}
	}
	return "", errors.New(say + ", outside what trust covers")
}

var (
	errMissing = errors.New("not there")
	errOutside = errors.New("outside the checkout")
)

// maxHops bounds the links one path may pass through, as the kernel does: a
// chain longer than this is a loop as far as anyone can tell.
const maxHops = 40

// follow resolves path, which lies under root, one component and one link at
// a time from the checkout's real root, and refuses the first hop that
// leaves it.
func follow(root, path string) (string, error) {
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", errMissing
	}
	rel, ok := under(root, path)
	if !ok {
		return "", errOutside
	}
	done, todo := real, split(rel)
	for hops := 0; len(todo) > 0; {
		c := todo[0]
		todo = todo[1:]
		switch c {
		case "", ".":
			continue
		case "..":
			if done == real {
				return "", errOutside
			}
			done = filepath.Dir(done)
			continue
		}
		next := filepath.Join(done, c)
		info, err := os.Lstat(next)
		if err != nil {
			return "", errMissing
		}
		if info.Mode()&os.ModeSymlink == 0 {
			done = next
			continue
		}
		if hops++; hops > maxHops {
			return "", errMissing
		}
		target, err := os.Readlink(next)
		if err != nil {
			return "", errMissing
		}
		if filepath.IsAbs(target) {
			r, ok := under(real, target)
			if !ok {
				r, ok = under(root, target)
			}
			if !ok {
				return "", errOutside
			}
			done, target = real, r
		}
		todo = append(split(target), todo...)
	}
	return done, nil
}

// under is p stated from base, and false where p is not base or below it.
func under(base, p string) (string, bool) {
	rel, err := filepath.Rel(base, filepath.Clean(p))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

func split(p string) []string { return strings.Split(p, string(filepath.Separator)) }

// maxRunes bounds a path or a target inside a sentence: both are the
// checkout's own text, and a surface or a prompt carrying them is not theirs
// to fill.
const maxRunes = 200

// Plain is s as a sentence may carry it: without the control characters a
// file name may legally hold, so nothing a checkout names can steer a
// terminal or break a line, and cut to a bound with an ellipsis.
func Plain(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > maxRunes {
		return string(r[:maxRunes]) + "…"
	}
	return s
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
