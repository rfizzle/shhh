package radius

// The named-path reading: every path a command line names, put to the check
// the read tools make on a path the model names. A command that names a
// store behind the deny mask, or one of shhh's own files, is refused for it
// in every mode and on every host, whether it reads the path or writes it
// (docs/capabilities/approvals-and-safety.md#a-command-that-names-a-protected-path-is-refused).
//
// Like the destruction reading it refuses only what it can prove: a word it
// cannot resolve — a variable other than the home directory, a relative path
// after a `cd` — is refused by nothing here. A glob is read for the directory
// it names literally, and a command substitution for the line inside it.

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"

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
// redirection operator are read as words too, and the line inside `sh -c`,
// `eval` and a command substitution is read as a line of its own.
func NamesMasked(command string, where Where, refused func(path string) error) error {
	r := nameReader{destroyReader: destroyReader{where: where, known: where.Dir != "", spelled: where.Home}, refused: refused}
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

// names reads each command of a line in order, and first the line inside
// each command substitution in it: `$(cat ~/.ssh/id_rsa)` names the key as
// plainly as the command around it would, and is read the way `sh -c` is,
// within the same bound.
func (r *nameReader) names(text string, depth int) {
	if depth < maxCarried {
		for _, inner := range substitutions(text) {
			if r.names(inner, depth+1); r.err != nil {
				return
			}
		}
	}
	for _, seg := range splitSegments(text) {
		for _, part := range parens(seg.text) {
			if r.err != nil {
				return
			}
			r.namedIn(tokenize(part), depth)
		}
		// After a command that sets HOME in this shell, a home spelling
		// names a home nobody here can read, and is unproven from then on,
		// as the destruction reading takes it. Only a command of the line's
		// own shell sets it: a prefix assignment is the next command's
		// environment, expanded after its words were, and a subshell's or a
		// carried shell's is its own. A grouped one is not followed, which
		// over-reads toward a refusal.
		if depth == 0 && !strings.ContainsAny(seg.text, "(){}`") && setsHome(tokenize(seg.text)) {
			r.spelled = ""
		}
	}
}

// declarers are the builtins that set a variable named in their operands.
var declarers = map[string]bool{"export": true, "declare": true, "typeset": true, "local": true, "readonly": true}

// setsHome reports whether a command sets HOME in the shell that runs it: an
// assignment standing alone, or a declaring builtin's operand.
func setsHome(toks []token) bool {
	if len(toks) == 0 {
		return false
	}
	declared := declarers[toks[0].text]
	home := false
	for i, t := range toks {
		switch {
		case i == 0 && declared:
		case strings.HasPrefix(t.text, "HOME="):
			home = true
		case !declared && !strings.Contains(t.text, "="):
			return false
		}
	}
	return home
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

// substitutions are the lines inside the outermost `$(…)` and backquoted
// substitutions of text, in order. Single quotes hide one, as the shell's do;
// an arithmetic `$((…))` is not one; an unclosed one runs to the end.
func substitutions(text string) []string {
	var out []string
	runes := []rune(text)
	// double is whether a double quote is open, inside which a single quote
	// is a letter and a substitution still runs.
	double := false
	for i := 0; i < len(runes); i++ {
		switch r := runes[i]; {
		case r == '\\':
			i++
		case r == '"':
			double = !double
		case r == '\'' && !double:
			for i++; i < len(runes) && runes[i] != '\''; i++ {
			}
		case r == '`':
			start := i + 1
			for i++; i < len(runes) && runes[i] != '`'; i++ {
				if runes[i] == '\\' {
					i++
				}
			}
			out = append(out, string(runes[start:min(i, len(runes))]))
		case r == '$' && peek(runes, i+1) == '(' && peek(runes, i+2) != '(':
			start, depth := i+2, 1
			for i += 2; i < len(runes) && depth > 0; i++ {
				switch runes[i] {
				case '(':
					depth++
				case ')':
					depth--
				}
			}
			end := i
			if depth == 0 {
				end--
			}
			out = append(out, string(runes[start:end]))
			i--
		}
	}
	return out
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

// spellings are the words one word of a command can name a path as: each
// part of it on either side of an unquoted redirection operator, which the
// shell splits a word at (`cat</h/k`, `echo x>~/k`); what follows a part's
// first `=`; and each of those without a leading `@`. An option names
// nothing itself.
func spellings(raw string) []string {
	var out []string
	add := func(s string) {
		for _, c := range []string{s, strings.TrimPrefix(s, "@")} {
			if c != "" && !strings.HasPrefix(c, "-") && (len(out) == 0 || out[len(out)-1] != c) {
				out = append(out, c)
			}
		}
	}
	for _, part := range redirectParts(raw) {
		add(part)
		if _, value, ok := strings.Cut(part, "="); ok {
			add(value)
		}
	}
	return out
}

// redirectParts cuts a word at its unquoted `<` and `>`, dropping the
// descriptor in front of an operator (`2>`) and the `&` or `|` after one
// (`>&1`, `>|`).
func redirectParts(raw string) []string {
	var parts []string
	var quote rune
	start := 0
	runes := []rune(raw)
	for i := 0; i < len(runes); i++ {
		switch r := runes[i]; {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '\'' || r == '"':
			quote = r
		case r == '\\':
			i++
		case r == '<' || r == '>':
			parts = append(parts, strings.TrimRight(string(runes[start:i]), "0123456789&"))
			for i+1 < len(runes) && strings.ContainsRune("<>&|", runes[i+1]) {
				i++
			}
			start = i + 1
		}
	}
	return append(parts, string(runes[min(start, len(runes)):]))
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
	if !ok {
		p, ok = r.homeSpelled(raw)
	}
	switch {
	case !ok && !toks[0].literal:
		// A glob names the directory in front of it literally, and what it
		// matches is in that directory: `~/.ssh/*` names `~/.ssh`.
		if dir := globDir(raw); dir != "" {
			r.judge(dir)
		}
		return
	case !ok || p == "":
		return
	case !filepath.IsAbs(p) && !r.known:
		return
	case !filepath.IsAbs(p):
		// Joined without cleaning, so a `..` after a link is resolved where
		// the link lands, as the shell resolves it.
		p = r.where.Dir + string(filepath.Separator) + p
	}
	if unopenable(p) {
		return
	}
	r.err = r.refused(p)
}

// homeSpelled is the path a word names where it opens with the home
// directory (`~`, `$HOME`, `${HOME}`, either of the last two quoted) and the
// rest, quotes of any kind and all, is literal: `~/'.ssh'/k` is the key as
// surely as `~/.ssh/k`, which homeWord, reading the word whole, leaves.
func (r *nameReader) homeSpelled(raw string) (string, bool) {
	if r.spelled == "" {
		return "", false
	}
	for _, pre := range []string{`"${HOME}"`, `"$HOME"`, "${HOME}", "$HOME", "~"} {
		rest, ok := strings.CutPrefix(raw, pre)
		if !ok {
			continue
		}
		if rest == "" {
			return r.spelled, true
		}
		toks := tokenize(rest)
		if len(toks) != 1 || !toks[0].literal || !strings.HasPrefix(toks[0].text, "/") {
			// `$HOMEDIR` and `~root` are other names, and anything else
			// expands.
			return "", false
		}
		return r.spelled + toks[0].text, true
	}
	return "", false
}

// unopenable reports whether no program could open p, so it names no file
// and the command cannot reach one through it: a name under a regular file,
// a loop of links, a name longer than a path may be (inline code handed to
// an interpreter). A path that is merely absent is not one of these.
func unopenable(p string) bool {
	_, err := os.Stat(p)
	return errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.ENAMETOOLONG)
}

// globDir is the directory a word's first glob character stands in, as the
// word spells it, or "" where the glob is in its first part or it has none.
// The slash that ends the directory is dropped, but the filesystem root and
// the home directory keep a spelling of their own.
func globDir(raw string) string {
	i := strings.IndexAny(raw, "*?[")
	if i < 0 {
		return ""
	}
	j := strings.LastIndex(raw[:i], "/")
	switch {
	case j < 0:
		return ""
	case j == 0:
		return "/"
	}
	return raw[:j]
}
