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
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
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
			// A substitution runs in a subshell: its directory is its own.
			saved := r.destroyReader
			if r.names(inner, depth+1); r.err != nil {
				return
			}
			r.destroyReader = saved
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
		// `sh -c 'cat ~/.ssh/id_rsa'` and `eval cat …` are the line they
		// carry, as the destruction reading takes them.
		base := path.Base(strings.TrimLeft(t.text, "({"))
		if carried, ok := carriedBy(base, toks[i+1:]); ok {
			if r.carry(carried, toks[:i], depth); r.err != nil || base == "eval" {
				return
			}
		}
	}
	r.changeDir(toks)
}

// carry reads a carried line as the shell that runs it reads it. A
// double-quoted `-c` was expanded by this shell first, so its `$HOME` is this
// shell's home; the carried shell's own home is a HOME= in front of it on
// the same command (`HOME=/ sh -c …`, `env HOME=/ sh -c …`) — the value where
// it is an absolute literal, and nobody's otherwise. What the carried line
// does to its directory and its home is its own.
func (r *nameReader) carry(carried token, before []token, depth int) {
	line := carried.text
	if strings.HasPrefix(carried.raw, `"`) && r.spelled != "" {
		line = homeVar.ReplaceAllLiteralString(line, r.spelled)
	}
	saved := r.destroyReader
	for _, t := range before {
		if v, ok := strings.CutPrefix(t.text, "HOME="); ok {
			r.spelled = ""
			if t.literal && filepath.IsAbs(v) {
				r.spelled = v
			}
		}
	}
	r.names(line, depth+1)
	r.destroyReader = saved
}

// homeVar is `$HOME` or `${HOME}`, and not a longer name that begins HOME.
var homeVar = regexp.MustCompile(`\$\{HOME\}|\$HOME\b`)

// changeDir follows a command that changes directory: `cd` or `pushd` to the
// one directory the reading resolves, which exists (a bare `cd` is the home),
// keeps relative paths proven from there. Any other change un-proves them.
func (r *nameReader) changeDir(toks []token) {
	i := verbAt(toks)
	if i < 0 || !changesDir[path.Base(toks[i].text)] {
		return
	}
	verb, ops, known := path.Base(toks[i].text), toks[i+1:], r.known
	r.known = false
	if verb != "cd" && verb != "pushd" || len(ops) > 1 || len(ops) == 1 && strings.HasPrefix(ops[0].text, "-") {
		return
	}
	dir := r.spelled
	if len(ops) == 1 {
		var ok bool
		if dir, ok = r.expand(ops[0]); !ok {
			dir, _ = r.homeSpelled(ops[0].raw)
		}
		if dir != "" && !filepath.IsAbs(dir) {
			if !known {
				return
			}
			dir = filepath.Join(r.where.Dir, dir)
		}
	}
	if info, err := os.Stat(dir); dir != "" && err == nil && info.IsDir() {
		r.where.Dir, r.known = dir, true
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

// verbAt is where the command a segment runs stands, past the prefixes,
// assignments, flow words and carriers in front of it, or -1.
func verbAt(toks []token) int {
	for i, t := range toks {
		w := strings.TrimLeft(t.text, "({")
		base := path.Base(w)
		if w == "" || safety.FlowWord(w) || argPrefixes[base] || carriers[base] || strings.Contains(w, "=") && !strings.HasPrefix(w, "-") {
			continue
		}
		return i
	}
	return -1
}

// spellings are the words one word of a command can name a path as: each
// part of it on either side of an unquoted redirection operator, which the
// shell splits a word at (`cat</h/k`, `echo x>~/k`); what follows a part's
// first `=`; an option's value glued to it from its first `/`, `~` or `$`
// (`-o/h/k`, `-I~/x`); and each of those without a leading `@` or a
// `file://`. An option names nothing itself.
func spellings(raw string) []string {
	var out []string
	add := func(s string) {
		for _, c := range []string{s, strings.TrimPrefix(s, "@"), strings.TrimPrefix(s, "file://")} {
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
		if i := strings.IndexAny(part, "/~$"); strings.HasPrefix(part, "-") && i > 0 {
			add(part[i:])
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
	case !ok:
		// A glob or a brace list names the directory in front of it
		// literally (`~/.ssh/*` names `~/.ssh`), and a brace list names each
		// of its words (`~/.{ssh,aws}/k` names `~/.ssh/k`).
		if dir := globDir(raw); dir != "" {
			r.judge(dir)
		}
		for _, w := range braces(raw, maxBraced) {
			if r.err != nil {
				return
			}
			r.judge(w)
		}
		return
	case p == "":
		return
	case !filepath.IsAbs(p) && !r.known:
		return
	case !filepath.IsAbs(p):
		// Joined without cleaning, so a `..` after a link is resolved where
		// the link lands, as the shell resolves it.
		p = r.where.Dir + string(filepath.Separator) + p
	}
	// A home of `/` spells its paths with two slashes in front.
	if strings.HasPrefix(p, "//") {
		p = "/" + strings.TrimLeft(p, "/")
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
		if len(toks) != 1 || !toks[0].literal || !strings.HasPrefix(toks[0].text, "/") || strings.ContainsAny(toks[0].text, "{}") {
			// `$HOMEDIR` and `~root` are other names, and anything else
			// expands.
			return "", false
		}
		return r.spelled + toks[0].text, true
	}
	return "", false
}

// unopenable reports whether p is not this rule's to judge: no program could
// open it — a name under a regular file, a loop of links, a name longer than
// a path may be (inline code handed to an interpreter) — or the system will
// not look it up for this user, which a `sudo` in front may change and the
// run's own answer covers. A path that is merely absent is not one of these.
// The read tools keep their own fail-closed answer for every one.
func unopenable(p string) bool {
	_, err := os.Stat(p)
	return errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.ENAMETOOLONG) ||
		errors.Is(err, fs.ErrPermission)
}

// maxBraced bounds how many words a brace list is read as; past it, only the
// directory in front of the list is judged.
const maxBraced = 64

// braces is a word with its first comma brace list expanded, each of the
// results expanded in turn, up to limit words; nil where it has none. A
// `${…}` is a parameter, not a list.
func braces(raw string, limit int) []string {
	open := -1
	for i := 0; i < len(raw); i++ {
		if raw[i] == '{' && (i == 0 || raw[i-1] != '$') {
			open = i
			break
		}
	}
	end := strings.IndexByte(raw[max(open, 0):], '}')
	if open < 0 || end < 0 {
		return nil
	}
	end += open
	inner := raw[open+1 : end]
	if strings.ContainsAny(inner, "{") || !strings.Contains(inner, ",") {
		return nil
	}
	var out []string
	for _, alt := range strings.Split(inner, ",") {
		w := raw[:open] + alt + raw[end+1:]
		more := braces(w, limit-len(out))
		if more == nil {
			more = []string{w}
		}
		out = append(out, more...)
		if len(out) >= limit {
			return out[:limit]
		}
	}
	return out
}

// globDir is the directory a word's first glob character stands in, as the
// word spells it, or "" where the glob is in its first part or it has none.
// The slash that ends the directory is dropped, but the filesystem root and
// the home directory keep a spelling of their own.
func globDir(raw string) string {
	i := strings.IndexAny(strings.ReplaceAll(raw, "${", "$("), "*?[{")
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
