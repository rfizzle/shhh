package radius

// The named-path reading: every path a command line names, put to the check
// the read tools make on a path the model names. A command that names a
// store behind the deny mask, or one of shhh's own files, is refused for it
// in every mode and on every host, whether it reads the path or writes it
// (docs/capabilities/approvals-and-safety.md#a-command-that-names-a-protected-path-is-refused).
//
// Like the destruction reading it refuses only what it can prove: a word it
// cannot resolve — a variable other than the home directory, a glob, a
// substitution, a relative path after a `cd` — is refused by nothing here.

import (
	"path"
	"path/filepath"
	"strings"

	"github.com/rfizzle/shhh/internal/safety"
)

// NamesMasked reads a command line for the paths it names and puts each,
// resolved against where, to refused: the check the read tools make before
// they open a path. It returns the first refusal, in refused's own words, or
// nil where the line names no path refused refuses.
//
// Every word of every command is read, not only the operands of the verbs
// shhh knows, because what the rule asks is whether the line names the path,
// not what the program does with it: the value after a `=` (`if=`, `--file=`,
// an assignment), after a leading `@` (curl's `-d @file`) and after a
// redirection operator are read as words too, and the line inside `sh -c`
// and `eval` is read as a line of its own.
func NamesMasked(command string, where Where, refused func(path string) error) error {
	r := nameReader{destroyReader: destroyReader{where: where, known: where.Dir != "", spelled: where.Home}, refused: refused}
	// A line that assigns HOME has a home nobody here can read, so its home
	// spellings are unproven, as the destruction reading takes them.
	if strings.Contains(command, "HOME=") {
		r.spelled = ""
	}
	r.names(safety.ExpandIFS(command), 0)
	return r.err
}

// nameReader walks a line as the destruction reading does, keeping the same
// facts — where a relative path is measured from, whether a `cd` ended that,
// and what the home directory's spellings expand to — and stops at the first
// path refused refuses.
type nameReader struct {
	destroyReader
	refused func(string) error
	err     error
}

// names reads each command of a line in order.
func (r *nameReader) names(text string, depth int) {
	for _, seg := range splitSegments(text) {
		for _, part := range parens(seg.text) {
			if r.err != nil {
				return
			}
			r.namedIn(tokenize(part), depth)
		}
	}
}

// namedIn reads every word of one command, and the line a shell or eval in it
// carries. A command that changes directory leaves the commands after it with
// relative paths that no longer mean where.Dir.
func (r *nameReader) namedIn(toks []token, depth int) {
	for i, t := range toks {
		for _, w := range spellings(t.raw) {
			if r.judge(w); r.err != nil {
				return
			}
		}
		if !t.literal || depth >= maxCarried {
			continue
		}
		switch base := path.Base(strings.TrimLeft(t.text, "({")); {
		case base == "eval":
			r.carriedLine(toks[i+1:], depth)
			return
		case shells[base]:
			// `sh -c 'cat ~/.ssh/id_rsa'` is the line in the quotes, as the
			// destruction reading takes it.
			for j := i + 1; j < len(toks)-1; j++ {
				if a := toks[j].text; strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.Contains(a, "c") {
					r.names(toks[j+1].text, depth+1)
					break
				}
			}
		}
		if r.err != nil {
			return
		}
	}
	if changesDir[verbOf(toks)] {
		r.known = false
	}
}

// carriedLine reads the words eval was handed as the line they spell.
func (r *nameReader) carriedLine(args []token, depth int) {
	parts := make([]string, len(args))
	for i, t := range args {
		parts[i] = t.text
	}
	r.names(strings.Join(parts, " "), depth+1)
}

// verbOf is the command a segment runs, past the prefixes, assignments, flow
// words and carriers in front of it, or "".
func verbOf(toks []token) string {
	for _, t := range toks {
		w := strings.TrimLeft(t.text, "({")
		base := path.Base(w)
		if w == "" || safety.FlowWord(w) || argPrefixes[base] || carriers[base] || strings.Contains(w, "=") && !strings.HasPrefix(w, "-") {
			continue
		}
		return base
	}
	return ""
}

// spellings are the words one word of a command can name a path as: the word
// itself, unless it is an option; what follows a redirection operator at its
// front; what follows its first `=`; and each of those without a leading `@`.
func spellings(raw string) []string {
	var out []string
	add := func(s string) {
		for _, c := range []string{s, strings.TrimPrefix(s, "@")} {
			if c != "" && !strings.HasPrefix(c, "-") && (len(out) == 0 || out[len(out)-1] != c) {
				out = append(out, c)
			}
		}
	}
	if body := strings.TrimLeft(raw, "0123456789&"); strings.HasPrefix(body, ">") || strings.HasPrefix(body, "<") {
		raw = strings.TrimLeft(body, "<>&|")
	}
	add(raw)
	if _, value, ok := strings.Cut(raw, "="); ok {
		add(value)
	}
	return out
}

// judge resolves one spelling and puts it to refused. A spelling that is not
// one word once the shell has read it, that expands to something unproven,
// or that is relative where the line no longer says to what, names nothing
// this reading can prove.
func (r *nameReader) judge(raw string) {
	toks := tokenize(raw)
	if len(toks) != 1 {
		return
	}
	p, ok := r.expand(toks[0])
	switch {
	case !ok || p == "":
		return
	case !filepath.IsAbs(p) && !r.known:
		return
	case !filepath.IsAbs(p):
		// Joined without cleaning, so a `..` after a link is resolved where
		// the link lands, as the shell resolves it.
		p = r.where.Dir + string(filepath.Separator) + p
	}
	if !openable(p) {
		return
	}
	r.err = r.refused(p)
}

// openable reports whether p is short enough for the system to open at all:
// a word longer than a path may be — inline code handed to an interpreter —
// names no file, and the command cannot open it either.
func openable(p string) bool {
	if len(p) >= 4096 {
		return false
	}
	for _, part := range strings.Split(p, string(filepath.Separator)) {
		if len(part) > 255 {
			return false
		}
	}
	return true
}
