package components

import (
	"net/url"
	"path/filepath"
	"strconv"
	"sync/atomic"

	"github.com/charmbracelet/x/ansi"
)

// A path on a row is a link in a terminal that takes one. The link adds no
// column: OSC 8 is zero-width to every measurement here (ansi.StringWidth,
// ansi.Truncate), so the row's layout is the row's layout with or without it,
// and a terminal that does not draw links is sent nothing at all — the switch
// is off until the host says the terminal takes them (SetLinks).
//
// It is a package value for the reason the palette is: the components'
// contract is View(width) string, which leaves nowhere to thread a setting.

// linkRoot is the directory a relative path on a row resolves against, and
// nil while links are off.
var linkRoot atomic.Pointer[string]

// SetLinks turns file links on, resolving against the session's working
// directory, or off with an empty root. The host calls it with every frame.
func SetLinks(root string) {
	if root == "" || !filepath.IsAbs(root) {
		linkRoot.Store(nil)
		return
	}
	linkRoot.Store(&root)
}

// fileURL is the file:// form of a path the screen already prints, and false
// where there is no link to make: links are off, the path is empty, it holds
// a control character (which would end the sequence early and leave the rest
// for the terminal to read as instructions), or it leads outside the
// session's directory — a link is never made to a place the session does not
// already show. line, when positive, becomes the #L fragment.
func fileURL(path string, line int) (string, bool) {
	rootp := linkRoot.Load()
	if rootp == nil || path == "" || hasControl(path) {
		return "", false
	}
	abs := path
	if !filepath.IsAbs(path) {
		abs = filepath.Join(*rootp, path)
	}
	if rel, err := filepath.Rel(*rootp, abs); err != nil || !filepath.IsLocal(rel) {
		return "", false
	}
	// url.URL escapes the space, '#', '%', '?' and every non-ASCII byte in
	// the path, so the target is one well-formed URI whatever the file is
	// called.
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
	if line > 0 {
		u.Fragment = "L" + strconv.Itoa(line)
	}
	return u.String(), true
}

// hasControl reports a C0, DEL or C1 control character, or an unpaired byte
// that is not valid text.
func hasControl(s string) bool {
	for _, r := range s {
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) || r == 0xfffd {
			return true
		}
	}
	return false
}

// linkFile wraps already-drawn text in a link to path. Text it cannot link is
// returned as it came.
func linkFile(drawn, path string, line int) string {
	if drawn == "" {
		return drawn
	}
	target, ok := fileURL(path, line)
	if !ok {
		return drawn
	}
	return ansi.SetHyperlink(target) + drawn + ansi.ResetHyperlink()
}
