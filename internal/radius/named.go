package radius

// The named-path reading: every path a command line names, put to the check
// the read tools make on a path the model names. A command that names a
// store behind the deny mask, or one of shhh's own files, is refused for it
// in every mode and on every host, whether it reads the path or writes it
// (docs/capabilities/approvals-and-safety.md#a-command-that-names-a-protected-path-is-refused).
//
// Like the destruction reading it refuses only what it can prove: a word it
// cannot resolve — a variable other than the home directory, a relative path
// where no directory is known — is refused by nothing here. A relative path
// after a `cd` that may not have run is read from each directory the line
// could be in. A glob is read for the directory it names literally, and a
// command substitution for the line inside it.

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
	// cds are the commands that change directory in the segment being read.
	cds []cdMove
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
	// The line is read from every directory it could be in at each command,
	// kept as cands: a relative path is judged against each, so one that is
	// protected in any of them is refused. A `cd` that surely ran, in this
	// shell, to a directory the line names and that exists moves the line;
	// any other leaves the directory it was in and adds the ones it could
	// have gone to, so a reading is never dropped for want of a proof. A
	// subshell's, a pipe's, a background job's, a body's that may not run, and
	// a `cd` that may not have run (behind `||`, or `&&` after a command that
	// can fail) are the latter, and a target the line does not name is no
	// move at all.
	// See docs/capabilities/approvals-and-safety.md#a-command-that-writes-where-git-runs-it-is-refused.
	outer := r.cds
	defer func() { r.cds = outer }()
	prev := ""
	segs := splitSegments(text)
	cands := []destroyReader{r.destroyReader}
	// seen is every directory the line has been in, where `cd -` and `popd`
	// can have gone back to.
	var seen []string
	// listDirs are the directories the and-or list being read has been in, the
	// one it started in and each one a `cd` moved to: a command behind `||`
	// runs in one of them, according to which command before it failed.
	var listDirs []string
	// afterOr is whether a `||` has been seen in the list being read, and sure
	// whether every command of it so far was a `cd` that surely ran.
	afterOr, sure := false, true
	var nest nesting
	note := func() {
		for _, c := range cands {
			if c.known {
				listDirs, seen = addDir(listDirs, c.where.Dir), addDir(seen, c.where.Dir)
			}
		}
	}
	note()
	for k, seg := range segs {
		parts := parens(seg.text)
		if prev != "&&" && prev != "||" && prev != "|" {
			listDirs, afterOr, sure = listDirs[:0], false, true
			note()
		}
		afterOr = afterOr || prev == "||"
		// A cd moves the commands after it only where it runs in this shell
		// and surely: not in a pipe (`|&` included), not in an and-or list
		// that is piped or put in the background, not in a subshell, a group
		// or a body that may not run, and not behind `||` or behind a command
		// that can fail.
		// A construct opened on an earlier line (a subshell, a group, a body, a
		// case) is the same: nesting is carried across segments, and text
		// whose nesting does not balance is never the certain side.
		r.follow = sure && !afterOr && !seg.piped && prev != "|" && seg.op != "|" && len(parts) == 1 &&
			!strings.ContainsAny(seg.text, "{}") && !listForks(segs[k:]) && !opensBody(seg.text) &&
			nest.depth == 0 && nest.cases == 0 && !nest.broken
		// A command behind `||`, and every later one of the same list, ran
		// where a failed one left it, so it is read from every directory the
		// list has been in as well.
		reads := cands
		if afterOr {
			reads = withDirs(cands, listDirs)
		}
		var next []destroyReader
		segSure := true
		for i, run := range reads {
			r.destroyReader, r.cds = run, nil
			if r.readParts(parts, depth); r.err != nil {
				return
			}
			segSure = segSure && (i >= len(cands) || r.follow && len(r.cds) == 1 && r.cds[0].sure)
			next = append(next, r.advance(i < len(cands), seen)...)
		}
		var over bool
		if cands, over = mergeStates(next); over {
			r.err = ErrTooManyDirectories
			return
		}
		nest.advance(seg.text)
		sure = sure && segSure
		note()
		prev = seg.op
	}
	r.destroyReader = cands[0]
}

// maxCands bounds how many directories a line is read from at once. A line
// that could be in more is refused with ErrTooManyDirectories rather than read
// from some of them, since no directory may be dropped unread.
// See docs/capabilities/approvals-and-safety.md#a-command-that-names-a-protected-path-is-refused.
const maxCands = 32

// ErrTooManyDirectories is what NamesMasked and NamesWritten return for a line
// whose relative paths could point from more than thirty-two directories.
var ErrTooManyDirectories = errors.New("this line could be in more than thirty-two directories, so shhh cannot tell where its relative paths point; name them as absolute paths")

// nesting is how deep in an unclosed construct the walk is, carried across the
// segments of a line, which are cut at newlines: a `cd` inside a subshell, a
// group, a body or a case is not one that surely ran in this shell, whichever
// line the opener is on. Text that closes more than it opened is broken, and
// stays on the uncertain side for the rest of the line, as does a construct
// never closed.
type nesting struct {
	depth, cases int
	broken       bool
}

// advance takes one segment into account.
func (n *nesting) advance(text string) {
	f := strings.Fields(text)
	if len(f) == 0 {
		return
	}
	switch f[0] {
	case "then", "do":
		n.depth++
	case "fi", "done", "elif":
		n.depth--
	case "case":
		n.cases++
	case "esac":
		n.cases--
	}
	for _, w := range f {
		switch w {
		case "{":
			n.depth++
		case "}":
			n.depth--
		}
	}
	// A case arm's pattern closes a parenthesis nothing opened.
	if n.cases == 0 && f[0] != "esac" {
		n.depth += parenDelta(text)
	}
	if n.depth < 0 || n.cases < 0 {
		n.broken, n.depth, n.cases = true, max(n.depth, 0), max(n.cases, 0)
	}
}

// parenDelta is the parentheses text opens less those it closes, outside
// quotes and a `$(…)` substitution.
func parenDelta(text string) int {
	var quote rune
	d, subst := 0, 0
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '\'' || r == '"':
			quote = r
		case r == '\\':
			i++
		case r == '(' && (subst > 0 || i > 0 && runes[i-1] == '$'):
			subst++
		case r == ')' && subst > 0:
			subst--
		case r == '(':
			d++
		case r == ')':
			d--
		}
	}
	return d
}

// advance is the directories the line could be in after the segment just read
// from the state the reader began in, own being whether that state is one the
// line could be in (a state a `||` reads from only for its commands is not).
// A `cd` that surely ran in this shell is the one it moved to; any other
// keeps the state and adds each directory it could have gone to.
func (r *nameReader) advance(own bool, seen []string) []destroyReader {
	after := r.destroyReader
	var moved []destroyReader
	for _, mv := range r.cds {
		dirs := mv.dirs
		if mv.back {
			dirs = append(slices.Clone(dirs), seen...)
		}
		for _, d := range dirs {
			m := after
			m.where.Dir, m.known = d, true
			moved = append(moved, m)
		}
	}
	switch {
	case len(r.cds) == 1 && r.follow && r.cds[0].sure:
		return moved
	case own:
		return append([]destroyReader{after}, moved...)
	}
	return moved
}

// mergeStates is states without repeats, the ones that prove a directory
// first; a line that is in none keeps its first.
// over is whether there were more directories than a line is read from, which
// the caller refuses: dropping one could drop where the shell is.
func mergeStates(states []destroyReader) (out []destroyReader, over bool) {
	for _, s := range states {
		if s.known && !slices.ContainsFunc(out, func(o destroyReader) bool { return o.where.Dir == s.where.Dir }) {
			if len(out) == maxCands {
				return out, true
			}
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return states[:1], false
	}
	return out, false
}

// withDirs is cands and, for each directory of dirs that is not one of them, a
// copy of the first with that directory.
func withDirs(cands []destroyReader, dirs []string) []destroyReader {
	out := slices.Clone(cands)
	for _, d := range dirs {
		if !slices.ContainsFunc(cands, func(c destroyReader) bool { return c.known && c.where.Dir == d }) {
			run := cands[0]
			run.where.Dir, run.known = d, true
			out = append(out, run)
		}
	}
	return out
}

func addDir(dirs []string, d string) []string {
	if slices.Contains(dirs, d) {
		return dirs
	}
	return append(dirs, d)
}

// opensBody reports whether a command is the first of a body that may not run
// or may run again: after `then`, `else`, `elif` or `do`.
func opensBody(text string) bool {
	f := strings.Fields(text)
	return len(f) > 0 && (f[0] == "then" || f[0] == "else" || f[0] == "elif" || f[0] == "do")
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

// changeDir records a command that changes directory, for names to apply to
// the directories the line could be in.
func (r *nameReader) changeDir(toks []token) {
	i := verbAt(toks)
	if i < 0 || !changesDir[path.Base(toks[i].text)] {
		return
	}
	verb, ops := path.Base(toks[i].text), toks[i+1:]
	mv := cdMove{}
	if verb == "cd" || verb == "pushd" || verb == "popd" {
		mv = r.cdMoveOf(verb, ops)
	}
	r.cds = append(r.cds, mv)
}

// cdMove is what one command that changes directory can do to the line: the
// existing directories it names or can stand for, whether it can go back to
// one the line has been in, and whether it surely goes to the one it names.
type cdMove struct {
	dirs []string
	back bool
	sure bool
}

// cdMoveOf reads the operands of a `cd`, `pushd` or `popd`. A directory is
// named by one operand the reading resolves and that exists (a bare `cd` is
// the home, whichever of its spellings the line has set); a word the shell
// expands stands for the home too, since an empty expansion is a bare `cd`;
// `cd -`, `popd` and a `pushd` that swaps go back to a directory the line has
// been in.
func (r *nameReader) cdMoveOf(verb string, ops []token) cdMove {
	var mv cdMove
	ops, odd := cdOperands(verb, withoutRedirects(ops))
	mv.back = verb == "popd" || odd || verb == "pushd" && len(ops) == 0 || len(ops) == 1 && ops[0].text == "-"
	switch {
	case verb == "popd":
	case len(ops) == 0 && verb == "cd":
		mv.dirs = r.homeDirs()
		mv.sure = len(mv.dirs) > 0
	case len(ops) == 1 && ops[0].text != "-":
		mv.dirs = r.named(ops[0])
		mv.sure = len(mv.dirs) > 0 && !mv.back
		if len(mv.dirs) == 0 && !ops[0].literal {
			mv.dirs = r.homeDirs()
		}
	case len(ops) > 1:
		if slices.ContainsFunc(ops, func(t token) bool { return !t.literal }) {
			mv.dirs = r.homeDirs()
		}
	}
	return mv
}

// cdOperands is the operands of a `cd` or `pushd` without its options: `cd`
// takes `-L`, `-P`, `-e`, `-@` and `--`, which change nothing here; any option
// of `pushd` (`-n`, `+1`) is odd, and the line may not have moved.
func cdOperands(verb string, ops []token) ([]token, bool) {
	odd := false
	for len(ops) > 0 {
		t := ops[0].text
		switch {
		case t == "--":
		case t == "-" || len(t) < 2 || t[0] != '-' && t[0] != '+':
			return ops, odd
		case verb == "pushd":
			odd = true
		case t[0] == '-' && strings.Trim(t[1:], "LPe@") == "":
		default:
			return ops, odd
		}
		ops = ops[1:]
	}
	return ops, odd
}

// withoutRedirects is ops without the redirections among them
// (`cd sub 2>/dev/null`, `pushd sub > /dev/null`), which are no operands.
func withoutRedirects(ops []token) []token {
	var out []token
	for i := 0; i < len(ops); i++ {
		op := strings.TrimLeft(ops[i].raw, "0123456789&")
		if !strings.HasPrefix(op, "<") && !strings.HasPrefix(op, ">") {
			out = append(out, ops[i])
		} else if strings.Trim(op, "<>&|") == "" {
			i++
		}
	}
	return out
}

// homes are the directories a home spelling can stand for: the shell's own,
// and a home the line set.
func (r *nameReader) homes() []string {
	if r.alt != "" && r.alt != r.spelled {
		return []string{r.spelled, r.alt}
	}
	return []string{r.spelled}
}

// homeDirs are the homes that exist.
func (r *nameReader) homeDirs() []string {
	var out []string
	for _, h := range r.homes() {
		if d, ok := r.dirNamed(h); ok && !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	return out
}

// named is the existing directories one `cd` operand names, once for each
// home it could spell with.
func (r *nameReader) named(op token) []string {
	var out []string
	spelled := r.spelled
	defer func() { r.spelled = spelled }()
	for _, h := range r.homes() {
		r.spelled = h
		dir, ok := r.expand(op)
		if !ok {
			dir, ok = r.homeSpelled(op.raw)
		}
		if d, found := r.dirNamed(dir); ok && found && !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	return out
}

// dirNamed is p as a directory that exists, a relative one measured from the
// directory the reading proves.
func (r *nameReader) dirNamed(p string) (string, bool) {
	if p == "" {
		return "", false
	}
	if !filepath.IsAbs(p) {
		if !r.known {
			return "", false
		}
		p = filepath.Join(r.where.Dir, p)
	}
	info, err := os.Stat(p)
	return p, err == nil && info.IsDir()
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
