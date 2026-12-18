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
	"slices"
	"strings"
	"syscall"

	"github.com/rfizzle/shhh/internal/safety"
	"github.com/rfizzle/shhh/internal/scope/mask"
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
	// alt is a home the line set HOME to as a literal, whose spellings are
	// judged beside the shell's own: a subshell's setting is not the line's,
	// and which one a spelling meant is not read.
	alt string
	// follow is whether a `cd` in the command being read moves the commands
	// after it (names says when).
	follow bool
	// writes is whether the reading is of the paths a command writes and
	// the git configuration it sets (NamesWritten), not of every word.
	writes bool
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
	prev := ""
	segs := splitSegments(text)
	// listDirs are the directories the and-or list being read has been in, the
	// one it started in and each a followed `cd` moved to: a command behind
	// `||` runs in one of them, according to which command before it failed.
	var listDirs []string
	// afterOr is whether a `||` has been seen in the list being read.
	afterOr := false
	note := func() {
		if r.known && !slices.Contains(listDirs, r.where.Dir) {
			listDirs = append(listDirs, r.where.Dir)
		}
	}
	for k, seg := range segs {
		parts := parens(seg.text)
		if prev != "&&" && prev != "||" && prev != "|" {
			listDirs, afterOr = listDirs[:0], false
			note()
		}
		afterOr = afterOr || prev == "||"
		// A cd moves the commands after it only where it runs in this shell
		// and surely: not in a pipe (`|&` included), not in an and-or list
		// that is piped or put in the background, not in a subshell or a
		// group. Behind `||` it may not have run, so it is followed only to
		// learn where it could have gone (below), never to move the line.
		r.follow = !seg.piped && prev != "|" && seg.op != "|" && len(parts) == 1 &&
			!strings.ContainsAny(seg.text, "{}") && !listForks(segs[k:])
		saved := r.destroyReader
		// A command behind `||`, and every later one of the same list, ran
		// where a failed one left it, so it is read once from every directory
		// the list has been in (a `cd` behind `||` that could have held adds
		// its target), and leaves the line as it found it. Where the list was
		// never in a directory the reading proves, its relative paths stay
		// un-proved. A path is read from a directory it may not have run in
		// before it is left unread: the refusals over-read, never under-read.
		// See docs/capabilities/approvals-and-safety.md#a-command-that-writes-where-git-runs-it-is-refused.
		runs := []destroyReader{saved}
		if afterOr {
			runs = orRuns(saved, listDirs)
		}
		// moved is where the run that began where the line was ended up.
		var moved destroyReader
		hasMoved := false
		for _, run := range runs {
			r.destroyReader = run
			if r.readParts(parts, depth); r.err != nil {
				return
			}
			if afterOr {
				note()
			}
			if run.known == saved.known && run.where.Dir == saved.where.Dir {
				moved, hasMoved = r.destroyReader, true
			}
		}
		if afterOr {
			// A `cd` joined by `&&` is followed as it is with no `||` in the
			// list, from the directory the line was in, so what comes after
			// the list is read from where it leaves the line. One directly
			// behind `||` may not have run, and leaves the directory unproven.
			cd := false
			if toks := tokenize(seg.text); verbAt(toks) >= 0 && changesDir[path.Base(toks[verbAt(toks)].text)] {
				cd = true
			}
			switch {
			case cd && prev == "&&" && r.follow && hasMoved:
				r.destroyReader = moved
			case cd:
				r.destroyReader = saved
				r.known = false
			default:
				r.destroyReader = saved
			}
		}
		note()
		prev = seg.op
	}
}

// orRuns are the states a command behind `||` is read from: one per directory
// the list has been in, or one with the directory unproven where there is none.
func orRuns(saved destroyReader, dirs []string) []destroyReader {
	var runs []destroyReader
	for _, d := range dirs {
		run := saved
		run.where.Dir, run.known = d, true
		runs = append(runs, run)
	}
	if len(runs) == 0 {
		run := saved
		run.known = false
		runs = append(runs, run)
	}
	return runs
}

// readParts reads each part of one segment, stopping at the first refusal.
func (r *nameReader) readParts(parts []string, depth int) {
	for _, part := range parts {
		if r.err != nil {
			return
		}
		toks := tokenize(part)
		r.namedIn(toks, depth)
		// After a command that sets HOME, a home spelling names that home
		// too, and still names the shell's own, since the setting may be a
		// subshell's. A prefix assignment is not one: it is the next
		// command's environment, expanded after its words were.
		if home, ok := setsHome(toks); ok {
			if v, ok := r.homeValue(home); ok {
				r.alt = v
			}
		}
	}
}

// listForks reports whether the and-or list segs opens runs somewhere other
// than this shell: it is put in the background, or a group it is part of is
// piped or put there later on the line. A pipe further along the list joins
// the commands after it, not the one it opens with.
func listForks(segs []segment) bool {
	i := 0
	for i < len(segs)-1 && (segs[i].op == "&&" || segs[i].op == "||" || segs[i].op == "|") {
		i++
	}
	if segs[i].op == "&" {
		return true
	}
	for _, s := range segs[i+1:] {
		if closer := strings.Fields(s.text); len(closer) > 0 && groupClosers[closer[0]] && (s.op == "|" || s.op == "&") {
			return true
		}
	}
	return false
}

// groupClosers are the words that end a group whose whole can be piped or
// put in the background.
var groupClosers = map[string]bool{"}": true, "fi": true, "done": true, "esac": true}

// homeValue is the home a HOME= value sets, as the shell's tilde reads it:
// an empty value is the filesystem root, and a relative literal is that path
// from the run directory where it is known. Anything the shell builds is
// nobody's, and ok is false.
func (r *nameReader) homeValue(home token) (string, bool) {
	switch {
	case !home.literal:
		return "", false
	case home.text == "":
		return "/", true
	case filepath.IsAbs(home.text):
		return home.text, true
	case r.known && r.where.Dir != "":
		return r.where.Dir + string(filepath.Separator) + home.text, true
	}
	return "", false
}

// declarers are the builtins that set a variable named in their operands.
var declarers = map[string]bool{"export": true, "declare": true, "typeset": true, "local": true, "readonly": true}

// setsHome is the value a command sets HOME to in the shell that runs it,
// as an assignment standing alone or a declaring builtin's operand.
func setsHome(toks []token) (token, bool) {
	if len(toks) == 0 {
		return token{}, false
	}
	declared := declarers[toks[0].text]
	var home token
	set := false
	for i, t := range toks {
		switch {
		case i == 0 && declared:
		case strings.HasPrefix(t.text, "HOME="):
			home, set = t, true
			home.text = strings.TrimPrefix(t.text, "HOME=")
		case !declared && !strings.Contains(t.text, "="):
			return token{}, false
		}
	}
	return home, set
}

// namedIn reads every word of one command, and the line a shell or eval in it
// carries. A command that changes directory leaves the commands after it with
// relative paths that no longer mean where.Dir.
func (r *nameReader) namedIn(toks []token, depth int) {
	if r.writes {
		if r.written(toks); r.err != nil {
			return
		}
	}
	for i, t := range toks {
		for _, w := range spellings(t.raw) {
			if r.writes {
				break
			}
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
// the same command (`HOME=/ sh -c …`, `env HOME=/ sh -c …`), read as
// homeValue reads it, and nobody's otherwise. What the carried line
// does to its directory and its home is its own.
func (r *nameReader) carry(carried token, before []token, depth int) {
	lines := []string{carried.text}
	if body, ok := doubleQuoted(carried.raw); ok {
		// This shell expands the line's `$HOME` before the carried shell
		// sees it, with its own home and with a home the line set.
		lines = []string{expandDouble(body, r.spelled)}
		if r.alt != "" && r.alt != r.spelled {
			lines = append(lines, expandDouble(body, r.alt))
		}
	}
	saved, follow := r.destroyReader, r.follow
	for _, t := range before {
		if v, ok := strings.CutPrefix(t.text, "HOME="); ok {
			t.text = v
			r.spelled, _ = r.homeValue(t)
		}
	}
	// Each reading starts where the carried shell does.
	start := r.destroyReader
	for _, line := range lines {
		r.destroyReader = start
		if r.names(line, depth+1); r.err != nil {
			return
		}
	}
	r.destroyReader, r.follow = saved, follow
}

// doubleQuoted is the text inside a word that is one double-quoted string.
func doubleQuoted(raw string) (string, bool) {
	if len(raw) < 2 || raw[0] != '"' || raw[len(raw)-1] != '"' {
		return "", false
	}
	return raw[1 : len(raw)-1], true
}

// expandDouble is what double quotes make of their text, read left to right
// as the shell reads it: a backslash before `\`, `$`, `"` or a backquote is
// dropped, an unescaped `$HOME` or `${HOME}` is home where one is known, and
// everything else stays as written.
func expandDouble(body, home string) string {
	var b strings.Builder
	for i := 0; i < len(body); i++ {
		c := body[i]
		switch {
		case c == '\\' && i+1 < len(body) && strings.IndexByte("\\$\"`", body[i+1]) >= 0:
			i++
			b.WriteByte(body[i])
		case c == '$' && home != "" && strings.HasPrefix(body[i:], "${HOME}"):
			b.WriteString(home)
			i += len("${HOME}") - 1
		case c == '$' && home != "" && strings.HasPrefix(body[i:], "$HOME") && !identChar(body, i+len("$HOME")):
			b.WriteString(home)
			i += len("$HOME") - 1
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// identChar reports whether s holds a character of a variable name at i.
func identChar(s string, i int) bool {
	return i < len(s) && (s[i] == '_' || s[i] >= 'a' && s[i] <= 'z' || s[i] >= 'A' && s[i] <= 'Z' || s[i] >= '0' && s[i] <= '9')
}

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
	if !r.follow || verb != "cd" && verb != "pushd" || len(ops) > 1 || len(ops) == 1 && strings.HasPrefix(ops[0].text, "-") {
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
		if !strings.HasPrefix(part, "-") {
			continue
		}
		// A quoted value glued to an option is a word of its own (`-f"/k"`,
		// `-i"$HOME/k"`); quoted text that is not a path names nothing.
		if q := strings.IndexAny(part, `'"`); q > 1 && isLetters(part[1:q]) {
			add(part[q:])
		} else if i := strings.IndexAny(part, "/~$"); i > 0 && (q < 0 || q > i) {
			add(part[i:])
		}
	}
	return out
}

// isLetters reports whether s is a bundle of option letters.
func isLetters(s string) bool {
	for i := range len(s) {
		if (s[i] < 'a' || s[i] > 'z') && (s[i] < 'A' || s[i] > 'Z') {
			return false
		}
	}
	return true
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

// judge resolves one spelling and puts it to refused, with the shell's home
// and then with a home the line set (alt).
func (r *nameReader) judge(raw string) {
	if r.judgeOne(raw); r.err != nil || r.alt == "" || r.alt == r.spelled {
		return
	}
	spelled := r.spelled
	r.spelled = r.alt
	r.judgeOne(raw)
	r.spelled = spelled
}

// judgeOne resolves one spelling and puts it to refused. A spelling that is
// not one word once the shell has read it, that expands to something
// unproven, or that is relative where the line no longer says to what, names
// nothing this reading can prove.
func (r *nameReader) judgeOne(raw string) {
	toks := tokenize(raw)
	if len(toks) != 1 {
		return
	}
	p, ok := r.expand(toks[0])
	if !ok {
		p, ok = r.homeSpelled(raw)
	}
	// A literal whose braces are letters (`{a}`) is the path it spells.
	if t := toks[0].text; !ok && toks[0].literal && !strings.ContainsAny(t, "()") && !hasBraceList(t) {
		p, ok = t, true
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
		if len(toks) != 1 || !toks[0].literal || !strings.HasPrefix(toks[0].text, "/") || hasBraceList(toks[0].text) {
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
	if errors.Is(err, fs.ErrPermission) {
		// Unless the mask names it by itself: a deny_extra entry under a
		// directory this user cannot search is the mask's whatever the
		// lookup says.
		return !maskedByName(filepath.Clean(p))
	}
	return errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.ENAMETOOLONG)
}

// maskedByName reports whether p is, by name alone, a deny-mask entry or
// under one.
func maskedByName(p string) bool {
	for _, d := range mask.Denied() {
		if d = filepath.Clean(d); p == d || encloses(d, p) {
			return true
		}
	}
	return false
}

// maxBraced bounds how many words a brace list is read as, which only lists
// multiplied together reach; past it, the directory in front of the first
// list is still judged.
const maxBraced = 1024

// braces is a word with its first comma brace list expanded, nested lists
// and the lists after it expanded in turn, up to limit words; nil where it
// has none. A `${…}` is a parameter and a brace with no comma is a letter.
func braces(raw string, limit int) []string {
	open, end, alts := braceList(raw)
	if alts == nil {
		return nil
	}
	var out []string
	for _, alt := range alts {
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

// hasBraceList reports whether s holds a brace list the shell expands.
func hasBraceList(s string) bool {
	_, _, alts := braceList(s)
	return alts != nil
}

// braceList is the first brace in raw whose words at its own depth are
// separated by commas: where it opens and closes, and the words.
func braceList(raw string) (open, end int, alts []string) {
	for open = 0; open < len(raw); open++ {
		if raw[open] != '{' || open > 0 && raw[open-1] == '$' {
			continue
		}
		depth, from := 0, open+1
		for end = open; end < len(raw); end++ {
			switch raw[end] {
			case '{':
				depth++
			case '}':
				depth--
			case ',':
				if depth == 1 {
					alts = append(alts, raw[from:end])
					from = end + 1
				}
			}
			if depth == 0 {
				break
			}
		}
		if end == len(raw) {
			return 0, 0, nil
		}
		if alts != nil {
			return open, end, append(alts, raw[from:end])
		}
	}
	return 0, 0, nil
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
