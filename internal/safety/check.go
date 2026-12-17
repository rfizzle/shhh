// Package safety reads a command line and names the shapes in it that a
// person has to answer for themselves. What it finds is never a refusal on
// its own: it moves the safe key to the front of a card and takes the
// answer away from every permission mode, so the decision reaches whoever is
// sitting there.
//
// Most of what it looks for is a verb carrying a set of options, and those
// are a table rather than a regular expression because one act has many
// spellings. `rm -rf`, `rm -r -f`, `rm -fr` and `rm -R --force` are the same
// command written four ways, and a pattern that knows the first is a pattern
// that stops at the first person who types the second. What stays in regular
// expressions is the handful of dangers that are genuinely text — a
// redirection, a pipe into an interpreter, a statement in another language.
package safety

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Warning is one dangerous shape a command matched.
type Warning struct {
	// Pattern names the rule that matched, in the words the rule is written
	// in ("rm -r -f"), so a reader chasing a warning can find the row that
	// produced it. It is a label rather than a spelling to match against:
	// the row it names accepts many.
	Pattern string
	Risk    string
	// Deletes marks a row whose whole danger is removing files from where
	// it is pointed — a recursive rm, a deleting find, a forced git clean —
	// so what it costs is decided by what it is pointed at. It is what lets
	// a delete proved to reach only untracked scratch inside the workspace
	// be judged rather than always asked
	// (docs/capabilities/approvals-and-safety.md#severity-moves-the-default).
	// The rows naming the root and the home directory are not marked: they
	// are never scratch.
	Deletes bool
	// Beyond marks a row whose danger reaches past the machine the command
	// runs on — a remote's history, the person's own trust answer — so a run
	// that says its machine is disposable still refuses it
	// (docs/capabilities/headless.md#a-throwaway-machine-can-be-said-so).
	Beyond bool
}

// Beyond keeps the warnings whose danger reaches past this machine.
func Beyond(ws []Warning) []Warning {
	var out []Warning
	for _, w := range ws {
		if w.Beyond {
			out = append(out, w)
		}
	}
	return out
}

// flag is the spellings of one option a rule requires. A command satisfies
// it by carrying any of them, which is what lets one row cover a bundle
// (`-rf`), a letter alone (`-r`), and the long form written out.
type flag struct {
	// letters are short-option letters, any one of which satisfies the flag.
	// They are looked for inside a bundle as well as alone, because `-rf`
	// and `-r -f` are the same command.
	letters string
	// words are options matched whole: the long forms, and the single-dash
	// long options a few programs use (`-delete`).
	words []string
}

// rule is one dangerous command shape: the words it starts with, the options
// it must carry, an optional question about what it is pointed at, and what
// it costs.
type rule struct {
	// name labels the row, for the Warning it produces.
	name string
	// verb is the leading words, matched exactly. It is a list because the
	// dangerous thing is usually a subcommand: `git push` is not `git`.
	verb []string
	// family is whether the first verb word also names every program
	// spelled `<verb>.<something>`, the way `mkfs.ext4` is an mkfs.
	family bool
	// flags must all be satisfied. An empty list matches the verb alone, so
	// only a rule with a where clause should leave it out.
	flags []flag
	// where asks about the operands the command names, for the rules whose
	// danger is in what they point at rather than in how they were spelled.
	// Nil means the flags are the whole of it.
	where func(opts options) bool
	risk  string
	// deletes is the Warning's Deletes, and beyond its Beyond.
	deletes bool
	beyond  bool
}

// rules are the verb-shaped dangers, most specific first: Check reports the
// first row that matches a line, so `rm -rf /` has to be read before the
// general recursive delete underneath it.
var rules = []rule{{
	name: "rm -rf /",
	verb: []string{"rm"},
	flags: []flag{
		{letters: "rR", words: []string{"--recursive", "--dir"}},
		{letters: "f", words: []string{"--force"}},
	},
	where: func(o options) bool { return o.pointsAt("/") },
	risk:  "deletes entire filesystem",
}, {
	name: "rm -rf ~",
	verb: []string{"rm"},
	flags: []flag{
		{letters: "rR", words: []string{"--recursive", "--dir"}},
		{letters: "f", words: []string{"--force"}},
	},
	where: func(o options) bool { return o.pointsUnder("~") },
	risk:  "deletes entire home directory",
}, {
	name: "rm -r -f",
	verb: []string{"rm"},
	flags: []flag{
		{letters: "rR", words: []string{"--recursive", "--dir"}},
		{letters: "f", words: []string{"--force"}},
	},
	risk:    "recursive forced deletion — may destroy files irrecoverably",
	deletes: true,
}, {
	// Force is not what makes a recursive delete permanent — it only stops
	// rm asking about a write-protected file — so a rule that required it
	// let a whole tree go as long as nothing in it happened to be read-only.
	name:    "rm -r",
	verb:    []string{"rm"},
	flags:   []flag{{letters: "rR", words: []string{"--recursive", "--dir"}}},
	risk:    "recursive deletion — the directory and everything under it goes",
	deletes: true,
}, {
	name:    "find -delete",
	verb:    []string{"find"},
	flags:   []flag{{words: []string{"-delete"}}},
	risk:    "deletes every file the search matched",
	deletes: true,
}, {
	name:  "git push --force",
	verb:  []string{"git", "push"},
	flags: []flag{{letters: "f", words: []string{"--force", "--force-with-lease", "--force-if-includes"}}},
	risk:  "force push — may overwrite remote history",
	// A remote is not this machine, so a disposable run still refuses it.
	beyond: true,
}, {
	name:  "git reset --hard",
	verb:  []string{"git", "reset"},
	flags: []flag{{words: []string{"--hard"}}},
	risk:  "discards all uncommitted changes permanently",
}, {
	// `git clean -f` deletes untracked files on its own; -d takes the
	// directories with them and -x the ignored ones. Force is the whole
	// condition because git refuses to clean without it.
	name:    "git clean -f",
	verb:    []string{"git", "clean"},
	flags:   []flag{{letters: "f", words: []string{"--force"}}},
	risk:    "deletes untracked files — nothing in git can bring them back",
	deletes: true,
}, {
	// Switching branches is not a loss; throwing away the working tree is.
	// The two are told apart by the pathspec — an explicit `--`, or a bare
	// `.` standing where a branch name would.
	name: "git checkout -- .",
	verb: []string{"git", "checkout"},
	where: func(o options) bool {
		return (o.separated && len(o.operands) > 0) || o.pointsAt(".")
	},
	risk: "discards uncommitted changes to the named paths permanently",
}, {
	name:  "chmod -R 777",
	verb:  []string{"chmod"},
	flags: []flag{{letters: "R", words: []string{"--recursive"}}},
	where: func(o options) bool { return len(o.operands) > 0 && permissiveMode(o.operands[0]) },
	risk:  "recursively removes all permission restrictions",
}, {
	// Without -R it is one file, and it is still every account on the
	// machine being handed it.
	name:  "chmod 777",
	verb:  []string{"chmod"},
	where: func(o options) bool { return len(o.operands) > 0 && permissiveMode(o.operands[0]) },
	risk:  "removes all permission restrictions",
}, {
	name: "dd of=/dev/",
	verb: []string{"dd"},
	where: func(o options) bool {
		for _, w := range o.operands {
			if strings.HasPrefix(w, "of=/dev/") {
				return true
			}
		}
		return false
	},
	risk: "writes directly to a device — may destroy disk contents",
}, {
	// `mkfs` is a family: `mkfs.ext4` and `mkfs.vfat` are what it runs, and
	// a person calls whichever member they mean directly, so the row is
	// every name spelled `mkfs` or `mkfs.<type>`. What it formats is gone
	// whatever options it was given, and the verb alone is the condition:
	// `mkfs.ext4 "${DEV}"` reaches the row with its operand cut off at the
	// brace, and asking for one would lose exactly that call.
	name:   "mkfs",
	verb:   []string{"mkfs"},
	family: true,
	risk:   "formats a filesystem — all data on target will be lost",
}, {
	// The checkout's trust answer is the person's, given in their own
	// terminal: a session that ran it would be accepting its own changes to
	// what the next session loads. The verb alone is the condition, `off`
	// included, and the binary is read under whatever name it was installed
	// as (lineFindings). A marker in a session's command environment refuses
	// it too; this row is what still holds when the marker is unset.
	// See docs/capabilities/approvals-and-safety.md#a-change-waits-for-you-to-accept-it.
	name:   "shhh trust",
	verb:   []string{"shhh", "trust"},
	risk:   "answers this checkout's trust — only you can, in your own terminal",
	beyond: true,
}, {
	// A run that says its machine is disposable lifts refusals the session
	// that started it holds, so a session's command may not start one: the
	// marker that refuses it is an environment variable a line can unset,
	// and this row is what holds when it does. Any value of the flag counts.
	// See docs/capabilities/headless.md#a-throwaway-machine-can-be-said-so.
	name:   "shhh code --disposable",
	verb:   []string{"shhh", "code"},
	flags:  []flag{{words: []string{"--disposable"}}},
	risk:   "starts a run that lifts this session's refusals — only you can, in your own terminal",
	beyond: true,
}}

// selfName is the name this binary was installed under, read as `shhh` by
// the table: a copy renamed or reached by a path is the same program.
var selfName = func() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Base(exe)
}()

// patterns are the dangers that are not a verb carrying options: a
// redirection, a pipe into an interpreter, a fork bomb, a statement in SQL.
// Each of these is a shape in the text, so a regular expression is the
// honest reading of it rather than a table straining to be one.
var patterns = []struct {
	name string
	re   *regexp.Regexp
	risk string
	// beyond is the Warning's Beyond: a statement in SQL may be run against
	// a database on another machine, and the text cannot say which.
	beyond bool
}{
	{"> /dev/sd", regexp.MustCompile(`>\s*/dev/sd[a-z]`), "overwrites a raw block device", false},
	{"> /dev/nvme", regexp.MustCompile(`>\s*/dev/nvme`), "overwrites a raw block device", false},
	{"fork bomb", regexp.MustCompile(`\b:(){ :\|:& };:`), "fork bomb — will crash the system", false},
	{"drop", regexp.MustCompile(`(?i)\bdrop\s+(database|table)\b`), "drops a database or table — data loss is permanent", true},
	{"truncate", regexp.MustCompile(`(?i)\btruncate\s+table\b`), "truncates a table — all rows will be deleted", true},
	{"> /etc/passwd", regexp.MustCompile(`\b>\s*/etc/passwd\b`), "overwrites system password file", false},
	{"curl | sh", regexp.MustCompile(`\bcurl\b.*\|\s*(sudo\s+)?(ba)?sh\b`), "pipes remote content to shell — executes untrusted code", false},
	{"wget | sh", regexp.MustCompile(`\bwget\b.*\|\s*(sudo\s+)?(ba)?sh\b`), "pipes remote content to shell — executes untrusted code", false},
}

// Check reports the dangerous shapes in a command, at most one per line: the
// first row that matches is the one a card leads with, and a second warning
// about the same line would only push the first one further from the key.
func Check(command string) []Warning {
	var warnings []Warning
	for _, line := range strings.Split(command, "\n") {
		if w, ok := checkLine(strings.TrimSpace(line)); ok {
			warnings = append(warnings, w)
		}
	}
	return warnings
}

// ControlRisk is the warning text typed into a running program carries when
// it holds a byte the terminal or the shell acts on, in the words a person
// reads on the card.
const ControlRisk = "control characters — the terminal may rewrite this line before the program reads it"

// CheckTyped is Check for text typed into a program already running: every
// row Check reads, and one more that is not a shape in the text but a way the
// text cannot be read. A terminal's line editing erases, kills and escapes
// bytes (DEL, backspace, kill-line, literal-next) and drops NUL before the
// program sees the line, so no reading of the text says what the program
// will run; it is flagged, and a flag is what puts a call to a person. A tab
// is one too, since a program reading a line with completion makes a word of
// it; a newline and a carriage return are the line's own ends and are not.
func CheckTyped(text string) []Warning {
	warnings := Check(text)
	for _, r := range text {
		if r < 0x20 && r != '\n' && r != '\r' || r == 0x7f {
			return append([]Warning{{Pattern: "control characters", Risk: ControlRisk}}, warnings...)
		}
	}
	return warnings
}

// Findings reports every dangerous shape in a command rather than the first
// of each line: every command's row, every text pattern and the download run
// in a second step. Check keeps a line to one warning because a card leads
// with one; a reader asking whether *all* of a line is one kind of danger —
// a delete chained with a pipe into a shell is not only a delete — needs the
// rest, and it gets them from the reading Check leads with, so the two cannot
// disagree about what a line holds.
func Findings(command string) []Warning {
	var warnings []Warning
	for _, line := range strings.Split(command, "\n") {
		warnings = append(warnings, lineFindings(strings.TrimSpace(line))...)
	}
	return warnings
}

// checkLine reads one line for the warning a card leads with: the first of
// lineFindings.
func checkLine(line string) (Warning, bool) {
	if ws := lineFindings(line); len(ws) > 0 {
		return ws[0], true
	}
	return Warning{}, false
}

// lineFindings reads one line: each command in it against the verb table,
// the first row a command matches standing for it, then the line whole
// against the text patterns.
func lineFindings(line string) []Warning {
	line = ExpandIFS(line)
	var out []Warning
	for _, cmd := range Commands(line) {
		words := strings.Fields(cmd)
		// A reading of a line can yield a command with no words in it at
		// all: a lone quote is a word until the quotes come off it, and a
		// command written across several lines leaves one on a line of its
		// own. Indexing that would panic here, on the goroutine the check
		// runs on, and take the session down before the card the check was
		// run for is ever drawn.
		if len(words) == 0 {
			continue
		}
		// The program's own name stands in for the path it was reached by:
		// `/bin/rm -rf /` is an rm, and a table keyed on the verb would
		// otherwise see a path it has never heard of.
		words[0] = BaseName(words[0])
		if selfName != "" && words[0] == selfName {
			words[0] = "shhh"
		}
		for _, r := range rules {
			if r.matches(words) {
				out = append(out, Warning{Pattern: r.name, Risk: r.risk, Deletes: r.deletes, Beyond: r.beyond})
				break
			}
		}
	}
	for _, p := range patterns {
		if p.re.MatchString(line) {
			out = append(out, Warning{Pattern: p.name, Risk: p.risk, Beyond: p.beyond})
		}
	}
	// Last, because the rows above name the same act more precisely where
	// they match it: `curl … | sh` is this shape written in one command, and
	// a reader chasing that warning wants the row that says pipe.
	if runsADownloadedScript(line) {
		out = append(out, Warning{Pattern: "curl -o … && sh", Risk: "runs a script this line just downloaded — executes untrusted code"})
	}
	return out
}

// fetchers are the programs that write a file whose contents came off the
// network. The rule below anchors on them rather than on any output flag,
// because `esbuild -o build/app.js && node build/app.js` is a build, and a
// reading that could not tell it from a download would put a HIGH card in
// front of every one.
var fetchers = map[string]bool{
	"curl": true, "wget": true, "aria2c": true, "fetch": true,
	// httpie, by both the names it installs under.
	"http": true, "https": true,
}

// outputFlags are the options a fetcher names its output file with. The
// value is the next word; `--output=path` and `-opath` are spelled inline
// and handled where they are read.
var outputFlags = map[string]bool{
	"-o": true, "-O": true, "--output": true, "--output-document": true,
}

// runsADownloadedScript reports whether the line hands an interpreter a file
// the same line fetched. `curl https://x/i.sh | sh` is already a row above;
// this is the same act with the pipe taken out, and without it the one
// always-ask that no mode and no classifier can override is reachable around
// by writing the command in two steps.
//
// What makes it that act rather than a build is the anchor: the file has to
// have been written *earlier in this line* by a fetcher — as an `-o`/`-O`
// target, as a redirection off one, or as the URL's own last element, which
// is what `wget https://x/i.sh` and `curl -O https://x/i.sh` land in the
// working directory. `python3 manage.py` and `node server.js` name a file
// nothing on their line wrote, so they say nothing here.
//
// A path is remembered by what it was written as and by its last element
// both, because `curl -o build/i.sh … && cd build && sh i.sh` is one file
// under two names, and because the URL case only ever knows the last
// element.
// See docs/capabilities/approvals-and-safety.md#a-download-run-in-a-second-step-is-the-same-download.
func runsADownloadedScript(line string) bool {
	words := operatorWords(line)
	written := map[string]bool{}
	note := func(path string) {
		path = strings.Trim(path, `'"`)
		if path == "" || strings.HasPrefix(path, "-") {
			return
		}
		written[path] = true
		if base := BaseName(path); base != "" {
			written[base] = true
		}
	}
	// verb is the program the current command runs, empty until it is
	// reached; fetching is whether that program is one of the fetchers.
	verb, fetching := "", false
	// timing is whether a `timeout` in front of the command has yet to be
	// handed its duration: `timeout 5 sh i.sh` runs sh, and the bare number
	// in front of it is not a program.
	timing := false
	for i := 0; i < len(words); i++ {
		w := strings.Trim(words[i], `'"`)
		switch {
		case w == "":
		case w == ">" || w == ">>":
			// The redirection belongs to the command in front of it, so its
			// target is only a download when that command was fetching one.
			if fetching && i+1 < len(words) {
				note(words[i+1])
			}
			i++
		case strings.Trim(w, separators) == "":
			// An operator ends the command before it.
			verb, fetching, timing = "", false, false
		case verb == "":
			switch {
			case BaseName(w) == "timeout":
				timing = true
				continue
			case timing && strings.HasPrefix(w, "-"):
				// The two options that take their value as the next word.
				if w == "-s" || w == "-k" || w == "--signal" || w == "--kill-after" {
					i++
				}
				continue
			case timing:
				timing = false // the duration
				continue
			case strings.HasPrefix(w, "-") || prefixes[BaseName(w)] || flowWords[w] || strings.Contains(w, "="):
				continue // an option, an escalation, a flow word or an assignment
			}
			verb = BaseName(w)
			fetching = fetchers[verb]
			if interpreters[verb] {
				if script, ok := firstOperand(words[i+1:]); ok && written[script] {
					return true
				}
				// What an interpreter is handed is a command line of its
				// own — `bash -c "curl … ; bash /tmp/i.sh"` is two commands
				// however the quoting reads — so the words after it are
				// read as one rather than as this one's operands.
				verb = ""
			}
		case !fetching:
		case outputFlags[w]:
			if i+1 < len(words) {
				note(words[i+1])
				i++
			}
		case strings.HasPrefix(w, "--output="):
			note(strings.TrimPrefix(w, "--output="))
		case len(w) > 2 && w[0] == '-' && w[1] != '-' && (w[len(w)-1] == 'o' || w[len(w)-1] == 'O'):
			// The letter that takes the value at the end of a bundle:
			// `curl -sSo i.sh`.
			if i+1 < len(words) {
				note(words[i+1])
				i++
			}
		case len(w) > 2 && strings.HasPrefix(w, "-o"):
			note(w[2:]) // curl writes `-oi.sh` as readily as `-o i.sh`
		case strings.Contains(w, "://"):
			// With no output flag the last element of the URL is the file
			// that lands, which is what makes `wget URL && sh script` the
			// same two steps.
			note(BaseName(strings.TrimRight(w, "/")))
		}
	}
	return false
}

// operatorWords splits a line into its words and the shell operators between
// them, each run of operators standing as a word of its own. Fields alone
// would not do: `curl … https://x/i.sh; sh i.sh` has the semicolon stuck to
// the URL, and a reading that took that for one word would never see the
// second command start.
func operatorWords(line string) []string {
	var out []string
	var word strings.Builder
	flush := func() {
		if word.Len() > 0 {
			out = append(out, word.String())
			word.Reset()
		}
	}
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case bracedName(line, i) > 0:
			// `${F}` is one word, braces and all.
			n := bracedName(line, i)
			word.WriteString(line[i : i+n])
			i += n - 1
		case c == ' ' || c == '\t':
			flush()
		case strings.IndexByte(separators, c) >= 0:
			// A run of operators is one word, so `&&` and `>>` arrive whole.
			if n := len(out); word.Len() == 0 && n > 0 && strings.Trim(out[n-1], separators) == "" {
				out[n-1] += string(c)
				continue
			}
			flush()
			out = append(out, string(c))
		default:
			word.WriteByte(c)
		}
	}
	flush()
	return out
}

// firstOperand is the file an interpreter was pointed at: its own options go
// with its name, and a word that begins another command ends the search
// rather than standing in for one.
func firstOperand(rest []string) (string, bool) {
	for _, w := range rest {
		w = strings.Trim(w, `'"`)
		switch {
		case w == "" || (len(w) > 1 && w[0] == '-'):
			continue
		case len(segments(w)) != 1 || segments(w)[0] != w:
			// A word an operator stands in. `${F}` is not one: its braces
			// belong to the name.
			return "", false
		}
		return w, true
	}
	return "", false
}

// Commands is every command line a shell line will actually run, as far as
// reading the text can say: each piece of a chain, with the escalation, the
// environment and the shell's flow words in front of it stripped, and the
// command line an interpreter or a `-exec` was handed pulled out as one of
// its own.
//
// It over-reads on purpose, and everything that reads it is a gate. The split
// ignores quoting, so a quoted `rm -rf /` is offered as a command — a stop
// somebody can see is wrong costs them one keystroke, and one that never
// happened is what the gate was built for. What follows an escalation is
// offered at every word rather than at the first, because `sudo -u root rm
// -rf /` cannot be told from `sudo -E rm -rf /` without knowing sudo's own
// option table, and stopping at the first flag is how both walk past.
func Commands(line string) []string {
	line = ExpandIFS(line)
	var out []string
	for _, seg := range segments(line) {
		for _, cmd := range candidates(seg) {
			out = append(out, cmd)
			if nested := nestedCommand(cmd); nested != "" {
				out = append(out, nested)
			}
		}
	}
	return out
}

// BaseName is the last element of a command's path, by either separator: a
// Windows shell writes the one Go's path package does not split on.
func BaseName(w string) string {
	if i := strings.LastIndexAny(w, `/\`); i >= 0 {
		return w[i+1:]
	}
	return w
}

// separators are the characters that can begin another command inside one
// line. `$` is not one: `$(` begins a command at its parenthesis, and a bare
// `$NAME` is a word, so cutting there took the operand off `rm -rf $DIR` and
// made `echo $x` a command called `x`. The braces of a `${NAME}` do not cut
// either, for the same reason — segments reads past them — while any other
// braced expansion is still cut at its braces, since `${x:-$(rm -rf /)}`
// carries a command inside it.
const separators = ";&|<>()`\n{}"

// segments cuts a line at every separator outside a `${NAME}`.
func segments(line string) []string {
	var out []string
	start := 0
	for i := 0; i < len(line); i++ {
		if n := bracedName(line, i); n > 0 {
			i += n - 1
			continue
		}
		if strings.IndexByte(separators, line[i]) >= 0 {
			if i > start {
				out = append(out, line[start:i])
			}
			start = i + 1
		}
	}
	if start < len(line) {
		out = append(out, line[start:])
	}
	return out
}

// bracedName is the length of the `${NAME}` that starts at line[i], or 0
// where none does. Only a bare name counts: an expansion with an operator in
// it can hold a command, and is left to be cut.
func bracedName(line string, i int) int {
	if !strings.HasPrefix(line[i:], "${") {
		return 0
	}
	j := i + 2
	for j < len(line) && nameByte(line[j]) {
		j++
	}
	if j == i+2 || j == len(line) || line[j] != '}' {
		return 0
	}
	return j + 1 - i
}

// nameByte reports whether c can stand in a shell variable's name.
func nameByte(c byte) bool {
	return c == '_' || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

// ExpandIFS puts a space where a line spells the shell's field separator as
// `$IFS` or `${IFS}`. Unquoted, the shell splits that expansion into a word
// break, so `rm${IFS}-rf${IFS}/` runs `rm -rf /` — the spelling reached for
// when the plain one is refused — and a reading that took it for one word
// named a program nobody has. Quoted, it would not split; reading it as a
// break anyway is the over-read every gate here makes. It is exported so the
// destruction reading in internal/radius reads the line this one does.
func ExpandIFS(line string) string {
	if !strings.Contains(line, "IFS") {
		return line
	}
	var b strings.Builder
	for i := 0; i < len(line); i++ {
		switch {
		case strings.HasPrefix(line[i:], "${IFS}"):
			b.WriteByte(' ')
			i += len("${IFS}") - 1
		case strings.HasPrefix(line[i:], "$IFS") && (i+len("$IFS") == len(line) || !nameByte(line[i+len("$IFS")])):
			b.WriteByte(' ')
			i += len("$IFS") - 1
		default:
			b.WriteByte(line[i])
		}
	}
	return b.String()
}

// prefixes are the words that stand in front of the command they run. The
// verb behind them is the one that matters — `sudo rm -rf /` is an rm — and
// a reading of the first word alone would miss every escalated spelling.
//
// `nice`, `ionice` and `timeout` change how the command runs and not what it
// is, and each takes options — and `timeout` a bare duration — that cannot be
// told from the command behind them without its option table, which is the
// same problem an escalation's options are. `exec`, `stdbuf` and `setsid` are
// the same kind of word, and the destruction reading in internal/radius
// carries them too, so a command behind one is flagged where it is refused.
var prefixes = map[string]bool{
	"sudo": true, "doas": true, "command": true, "env": true,
	"nohup": true, "time": true, "xargs": true, "eval": true,
	"nice": true, "ionice": true, "timeout": true,
	"exec": true, "stdbuf": true, "setsid": true,
}

// flowWords are the shell's own words that open the command behind them:
// `if x; then rm -rf /; fi` runs an rm, and a reading that took `then` for
// the verb saw nothing. Unlike a prefix, a flow word takes no options, so the
// word after it is the command and nothing further along need be offered.
// The words that close a construct (`fi`, `done`) have no command behind
// them and are not here.
var flowWords = map[string]bool{
	"if": true, "then": true, "else": true, "elif": true,
	"do": true, "while": true, "until": true, "!": true, "{": true,
}

// FlowWord reports whether w is a shell flow word that stands in front of the
// command it opens. It is exported so a reading of its own — the destruction
// reading in internal/radius — reads past the same words this one does.
func FlowWord(w string) bool { return flowWords[w] }

// interpreters take the command they run as an argument of their own, so
// what sits after their options is a command line rather than an operand.
// `sh -c "git push"` is a push, and it is the one spelling no amount of
// splitting on shell operators will find.
var interpreters = map[string]bool{
	"sh": true, "bash": true, "zsh": true, "dash": true, "ksh": true,
	"fish": true, "python": true, "python3": true, "node": true,
	"ruby": true, "perl": true,
}

// execFlags are the options that hand the rest of a line to another program.
// `find . -exec rm -rf {} \;` is an rm, and the words after the flag are a
// command line rather than more operands of the search.
var execFlags = map[string]bool{
	"-exec": true, "-execdir": true, "-ok": true, "-okdir": true,
}

// candidates is the command a segment runs, and — where the segment put an
// escalation in front of it — every later word the real command could start
// at.
//
// A quote left at either end of a word goes with the prefixes. The split cuts
// through quoted text without pairing it up, so the piece after an operator
// inside a quoted argument arrives carrying one: `bash -lc "cd /tmp && rm -rf
// /"` hands the second half the closing quote, and a `/"` that matched
// nothing would be the hole rather than the punctuation it is.
func candidates(seg string) []string {
	words := strings.Fields(seg)
	for i, w := range words {
		words[i] = strings.Trim(w, `'"`)
	}
	escalated := false
	for len(words) > 0 {
		if flowWords[words[0]] {
			words = words[1:]
			continue
		}
		if !prefixes[BaseName(words[0])] && !strings.Contains(words[0], "=") {
			break
		}
		words, escalated = words[1:], true
	}
	if len(words) == 0 {
		return nil
	}
	out := []string{strings.Join(words, " ")}
	if !escalated {
		return out
	}
	for i := 1; i < len(words); i++ {
		out = append(out, strings.Join(words[i:], " "))
	}
	return out
}

// nestedCommand is the command line this one carries as an argument, or ""
// when it carries none: what an interpreter was told to run, or what a
// search was told to run over what it found.
func nestedCommand(cmd string) string {
	words := strings.Fields(cmd)
	if len(words) == 0 {
		return ""
	}
	if interpreters[BaseName(words[0])] {
		// The interpreter's own options go with its name; what is left is
		// what will run.
		rest := words[1:]
		for len(rest) > 0 && strings.HasPrefix(rest[0], "-") {
			rest = rest[1:]
		}
		return strings.Join(rest, " ")
	}
	for i, w := range words {
		if execFlags[w] {
			return strings.Join(words[i+1:], " ")
		}
	}
	return ""
}

// options is what a command carries after its verb.
type options struct {
	letters  map[rune]bool
	words    map[string]bool
	operands []string
	// separated is whether a bare `--` ended the options, which for a few
	// commands is the difference between naming a branch and naming a file.
	separated bool
}

// readOptions splits a command's arguments into the options it carries and
// the operands it points at.
func readOptions(args []string) options {
	o := options{letters: map[rune]bool{}, words: map[string]bool{}}
	done := false
	for _, w := range args {
		switch {
		case done:
			o.operands = append(o.operands, w)
		case w == "--":
			done, o.separated = true, true
		case strings.HasPrefix(w, "--"):
			// A long option's value is not part of its name.
			o.words[strings.SplitN(w, "=", 2)[0]] = true
		case len(w) > 1 && w[0] == '-':
			// A single dash carries a bundle of letters, and a few programs
			// spell a whole option that way, so the word is kept as well.
			o.words[w] = true
			for _, r := range w[1:] {
				o.letters[r] = true
			}
		default:
			o.operands = append(o.operands, w)
		}
	}
	return o
}

// pointsAt reports whether the command names exactly this operand.
func (o options) pointsAt(path string) bool {
	for _, w := range o.operands {
		if w == path {
			return true
		}
	}
	return false
}

// pointsUnder reports whether an operand is this path or anything beneath it.
func (o options) pointsUnder(path string) bool {
	for _, w := range o.operands {
		if w == path || strings.HasPrefix(w, path+"/") {
			return true
		}
	}
	return false
}

// has reports whether the command satisfies one flag, in any of its
// spellings.
func (o options) has(f flag) bool {
	for _, r := range f.letters {
		if o.letters[r] {
			return true
		}
	}
	for _, w := range f.words {
		if o.words[w] {
			return true
		}
	}
	return false
}

// matches reports whether a command is this rule's: the verb, then every
// flag, then the question about what it points at.
func (r rule) matches(words []string) bool {
	if len(words) < len(r.verb) {
		return false
	}
	for i, v := range r.verb {
		member := i == 0 && r.family && strings.HasPrefix(words[0], v+".")
		if words[i] != v && !member {
			return false
		}
	}
	o := readOptions(words[len(r.verb):])
	for _, f := range r.flags {
		if !o.has(f) {
			return false
		}
	}
	return r.where == nil || r.where(o)
}

// permissiveMode reports whether a chmod mode hands the whole machine
// everything. It is deliberately narrow: 777 and its spellings are what
// people reach for when a permission error is in the way, and they are the
// one mode worth stopping. A mode that merely widens a group is a judgement
// call, and a warning nobody agrees with is a warning everybody dismisses.
func permissiveMode(mode string) bool {
	switch mode {
	case "777", "0777", "a+rwx", "ugo+rwx", "a=rwx", "+rwx", "o+rwx":
		return true
	}
	return false
}
