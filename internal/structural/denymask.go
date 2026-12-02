package structural

import (
	"path/filepath"
	"strings"

	"github.com/rfizzle/shhh/internal/scope/mask"
	"github.com/rfizzle/shhh/internal/tools"
)

// The structural tools spawn external binaries that read the tree themselves,
// so the readers' check on a named path is not enough: a walk rooted above a
// masked directory would list or read it from inside the child. A path at or
// inside the mask is refused where it is resolved (resolvePath); a walk
// above one is told to leave it out, and what comes back is filtered by the
// same judgement, because a flag alone is no guarantee. Nothing is said of
// what was left out.
// See docs/capabilities/containment.md#the-readers-honour-the-deny-mask.

// maskedBelow are the deny-mask directories strictly inside dir, as paths
// relative to it, by the name the mask gives and by where it resolves to.
func maskedBelow(dir string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		rel, err := filepath.Rel(dir, p)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return
		}
		rel = filepath.ToSlash(rel)
		if !seen[rel] {
			seen[rel] = true
			out = append(out, rel)
		}
	}
	for _, p := range mask.Denied() {
		if p == "" {
			continue
		}
		p = filepath.Clean(p)
		add(p)
		if real, err := filepath.EvalSymlinks(p); err == nil {
			add(real)
		}
	}
	return out
}

// globEscaped quotes the characters a glob reads as syntax, so a masked
// directory's name matches only itself.
func globEscaped(s string) string {
	var b strings.Builder
	for i, r := range s {
		if strings.ContainsRune(`\*?[]{}`, r) || (i == 0 && (r == '!' || r == '#')) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// fdExcludes are fd's --exclude flags for the masked directories under dir,
// anchored at the search path.
func fdExcludes(dir string) []string {
	var out []string
	for _, rel := range maskedBelow(dir) {
		out = append(out, "--exclude=/"+globEscaped(rel))
	}
	return out
}

// anyDepthGlobs are the masked directories under dir as globs that match them
// wherever the binary anchors its patterns.
func anyDepthGlobs(dir string) []string {
	var out []string
	for _, rel := range maskedBelow(dir) {
		out = append(out, "**/"+globEscaped(rel))
	}
	return out
}

// unmasked drops the lines of a listing that name a path under the mask, as
// written or once resolved. A line that cannot be judged is dropped too: the
// guard fails closed.
func (t *Toolset) unmasked(listing string) string {
	if listing == "" {
		return listing
	}
	lines := strings.Split(listing, "\n")
	kept := lines[:0]
	for _, line := range lines {
		if line == "" {
			continue
		}
		p := line
		if !filepath.IsAbs(p) {
			p = filepath.Join(t.root, p)
		}
		if tools.RefuseSecret(p) != nil {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}
