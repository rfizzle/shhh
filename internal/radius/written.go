package radius

// The written-path reading: the paths a command line writes, and the git
// configuration it sets, put to a check the caller supplies. It walks a line
// as the named-path reading does — the same `cd` following, home spellings,
// `sh -c`, `eval` and substitutions — and differs in which words it judges:
// only a redirection's target and the operands of the verbs that write a
// file, so a command that reads the same path is not asked about it.
// See docs/capabilities/approvals-and-safety.md#a-command-that-writes-where-git-runs-it-is-refused.

import (
	"errors"
	"path"
	"strings"

	"github.com/rfizzle/shhh/internal/safety"
)

// ErrGitConfigProgram is what NamesWritten returns for a line that sets a
// git configuration key which names a program git would start, or a file it
// would read as configuration. Such a line writes no path it names, so the
// key is the whole of what is read.
var ErrGitConfigProgram = errors.New("sets a git configuration key that names a program or a configuration file")

// NamesWritten reads a command line for the paths it writes and puts each,
// resolved against where, to refused, and for a `git config` that sets a key
// naming a program or an include. It returns the first refusal — refused's
// own error, or ErrGitConfigProgram — or nil where the line writes nothing
// refused refuses.
//
// A write is a redirection's target (`>`, `>>`, `2>`, `&>`, glued or not), a
// `dd` `of=`, and the operands of tee, touch, cp, mv, ln, install, rsync,
// chmod, chown and `sed -i`. A word the shell builds, and a relative path
// after a `cd` the reading cannot follow, are named by nothing here.
func NamesWritten(command string, where Where, refused func(path string) error) error {
	r := nameReader{destroyReader: destroyReader{where: where, known: where.Dir != "", spelled: where.Home}, refused: refused, writes: true}
	r.names(safety.ExpandIFS(command), 0)
	return r.err
}

// writeOperands says which operands of a verb it writes: all of them, or
// only the last (a copier's destination).
var writeOperands = map[string]struct{ last, needInPlace bool }{
	"tee":     {},
	"touch":   {},
	"chmod":   {},
	"chown":   {},
	"sed":     {needInPlace: true},
	"mv":      {last: true},
	"cp":      {last: true},
	"ln":      {last: true},
	"install": {last: true},
	"rsync":   {last: true},
}

// written judges the paths one command writes, and its `git config`.
func (r *nameReader) written(toks []token) {
	words := r.redirected(toks)
	if r.err != nil {
		return
	}
	at := verbAt(words)
	if at < 0 {
		return
	}
	verb, args := path.Base(strings.TrimLeft(words[at].text, "({")), words[at+1:]
	switch verb {
	case "dd":
		r.judgeDD(args)
	case "git":
		if gitSetsProgram(args) {
			r.err = ErrGitConfigProgram
		}
	default:
		r.judgeOperands(verb, args)
	}
}

// redirected judges the targets of a command's output redirections and
// returns the words left once its redirections are taken out.
func (r *nameReader) redirected(toks []token) []token {
	var words []token
	for i := 0; i < len(toks); i++ {
		lead, outputs, pending, found := redirections(toks[i].raw)
		if !found {
			words = append(words, toks[i])
			continue
		}
		if lead != "" {
			words = append(words, tokenize(lead)...)
		}
		for _, o := range outputs {
			if r.judge(o); r.err != nil {
				return nil
			}
		}
		if pending != 0 && i+1 < len(toks) {
			i++
			if pending == '>' && !strings.HasPrefix(toks[i].raw, "&") {
				if r.judge(toks[i].raw); r.err != nil {
					return nil
				}
			}
		}
	}
	return words
}

// judgeDD judges dd's of= operand, the only place it writes.
func (r *nameReader) judgeDD(args []token) {
	for _, t := range args {
		raw, ok := strings.CutPrefix(t.raw, "of=")
		if !ok && len(t.raw) > 1 && strings.HasPrefix(t.text, "of=") {
			// A quoted word: the quote opens in front of the `of=`.
			raw, ok = t.raw[:1]+strings.TrimPrefix(t.raw[1:], "of="), strings.HasPrefix(t.raw[1:], "of=")
		}
		if ok {
			if r.judge(raw); r.err != nil {
				return
			}
		}
	}
}

// judgeOperands judges the operands a writing verb writes.
func (r *nameReader) judgeOperands(verb string, args []token) {
	rule, ok := writeOperands[verb]
	if !ok || rule.needInPlace && !hasFlag(args, "-i") && !hasFlag(args, "--in-place") {
		return
	}
	// A copier told its directory (-t) writes there, and its last operand is
	// then a source that is read, not written.
	var operands, dirs []token
	for i := 0; i < len(args); i++ {
		t := args[i]
		switch {
		case rule.last && (t.text == "-t" || t.text == "--target-directory") && i+1 < len(args):
			i++
			dirs = append(dirs, args[i])
		case rule.last && strings.HasPrefix(t.text, "--target-directory="):
			dirs = append(dirs, token{text: strings.TrimPrefix(t.text, "--target-directory="), raw: strings.TrimPrefix(t.raw, "--target-directory="), literal: t.literal})
		case strings.HasPrefix(t.text, "-") && t.text != "-":
		default:
			operands = append(operands, t)
		}
	}
	if rule.last && len(dirs) == 0 && len(operands) > 0 {
		operands = operands[len(operands)-1:]
	} else if rule.last {
		operands = dirs
	}
	for _, t := range operands {
		if r.judge(t.raw); r.err != nil {
			return
		}
	}
}

// redirections splits one word at its unquoted redirection operators: lead is
// the text in front of the first (less a descriptor), outputs the targets
// glued to an output operator, and pending the operator, `>` or `<`, whose
// target is the next word. found is whether the word holds an operator at
// all. `>&2` and `>&-` duplicate a descriptor and name no file.
func redirections(raw string) (lead string, outputs []string, pending rune, found bool) {
	runes := []rune(raw)
	var quote, kind rune
	start, dup := 0, false
	end := func(i int) {
		part := string(runes[start:i])
		switch {
		case kind == 0:
			lead = strings.TrimRight(part, "0123456789&")
		case kind == '>' && part != "" && (!dup || part != "-" && strings.Trim(part, "0123456789") != ""):
			outputs = append(outputs, part)
		}
	}
	for i := 0; i < len(runes); i++ {
		switch c := runes[i]; {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '\\':
			i++
		case c == '<' || c == '>':
			end(i)
			found, kind, dup = true, c, false
			for i+1 < len(runes) && strings.ContainsRune("<>&|", runes[i+1]) {
				i++
				dup = dup || runes[i] == '&'
			}
			start = i + 1
		}
	}
	if !found {
		return "", nil, 0, false
	}
	if start >= len(runes) {
		return lead, outputs, kind, true
	}
	end(len(runes))
	return lead, outputs, 0, true
}

// gitSetsProgram reports whether the arguments of a git command are a
// `git config` that sets a key naming a program git would start, or a file it
// would read as configuration. Reading a key, listing, and unsetting are not
// setting one. A key the line builds is not read.
func gitSetsProgram(args []token) bool {
	i := 0
	for ; i < len(args); i++ {
		t := args[i].text
		if t == "-C" || t == "-c" || t == "--git-dir" || t == "--work-tree" || t == "--namespace" || t == "--exec-path" {
			i++
		} else if !strings.HasPrefix(t, "-") {
			break
		}
	}
	if i >= len(args) || args[i].text != "config" {
		return false
	}
	var pos []string
	rest := args[i+1:]
	for j := 0; j < len(rest); j++ {
		t := rest[j].text
		switch {
		case t == "-f" || t == "--file" || t == "--blob" || t == "--type" || t == "-t" || t == "--default" || t == "--comment":
			j++
		case t == "--get" || t == "--get-all" || t == "--get-regexp" || t == "--get-urlmatch" || t == "-l" || t == "--list" ||
			t == "--unset" || t == "--unset-all" || t == "--remove-section" || t == "--rename-section" || t == "-e" || t == "--edit":
			return false
		case strings.HasPrefix(t, "-") && t != "-":
		default:
			pos = append(pos, t)
		}
	}
	if len(pos) > 0 {
		switch pos[0] {
		case "get", "list", "unset", "edit", "rename-section", "remove-section":
			return false
		case "set":
			pos = pos[1:]
		}
	}
	return len(pos) >= 2 && programKey(strings.ToLower(pos[0]), pos[1])
}

// programKey reports whether setting key (lower-cased) to value names a
// program git would start or a file it would read as configuration. The list
// is closed on purpose: each entry is a key git documents as taking a
// command or a path, and a key not listed is one this reading does not know.
func programKey(key, value string) bool {
	section, rest, ok := strings.Cut(key, ".")
	if !ok {
		return false
	}
	name := rest
	sub := ""
	if i := strings.LastIndex(rest, "."); i >= 0 {
		sub, name = rest[:i], rest[i+1:]
	}
	switch section {
	case "alias":
		return strings.HasPrefix(value, "!")
	case "core":
		switch name {
		case "hookspath", "fsmonitor", "sshcommand", "editor", "pager", "askpass", "gitproxy":
			return sub == ""
		}
	case "include":
		return name == "path" && sub == ""
	case "includeif":
		return name == "path" && sub != ""
	case "diff":
		return sub == "" && name == "external" || sub != "" && (name == "command" || name == "textconv")
	case "filter":
		return sub != "" && (name == "clean" || name == "smudge" || name == "process")
	case "merge":
		return sub != "" && name == "driver"
	case "mergetool", "difftool":
		return sub != "" && name == "cmd"
	case "credential":
		return name == "helper"
	case "gpg":
		return name == "program"
	case "sequence":
		return sub == "" && name == "editor"
	case "uploadpack":
		return sub == "" && name == "packobjectshook"
	case "init":
		return sub == "" && name == "templatedir"
	case "remote":
		return sub != "" && (name == "uploadpack" || name == "receivepack" || name == "vcs")
	case "pager":
		// pager.<command> is a boolean or the program that pages it.
		switch strings.ToLower(value) {
		case "true", "false", "yes", "no", "on", "off", "0", "1", "":
			return false
		}
		return sub == "" && name != ""
	}
	return false
}
