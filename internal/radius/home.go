package radius

import (
	"path/filepath"
	"strings"
)

// homeWord is the path a non-literal word names where it spells the home
// directory as `~`, `$HOME` or `${HOME}` and nothing else expands, and false
// for every other word. An empty home is a line whose home nobody can read,
// and expands nothing.
func homeWord(t token, home string) (string, bool) {
	if home == "" || t.raw == "" || strings.ContainsAny(t.raw, `'\`) {
		return "", false
	}
	s := strings.ReplaceAll(t.raw, `"`, "")
	var rest string
	switch {
	case t.raw[0] == '~' && (s == "~" || strings.HasPrefix(s, "~/")):
		rest = s[1:]
	case strings.HasPrefix(s, "${HOME}"):
		rest = s[len("${HOME}"):]
	case strings.HasPrefix(s, "$HOME"):
		rest = s[len("$HOME"):]
	default:
		return "", false
	}
	if rest != "" && !strings.HasPrefix(rest, "/") || strings.ContainsAny(rest, "$`*?[~(){}") {
		return "", false
	}
	return home + rest, true
}

// encloses reports whether dir is a strict ancestor of p.
func encloses(dir, p string) bool {
	return dir != p && strings.HasPrefix(p, strings.TrimSuffix(dir, string(filepath.Separator))+string(filepath.Separator))
}
