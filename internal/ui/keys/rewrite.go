package keys

// A keymap file rewritten from inside a session: the palette's assign key
// (docs/interface/surfaces.md#a-key-of-your-own).
//
// The file is the person's, so a rewrite changes the lines it has to and no
// others: their comments, their order and every other binding stay where
// they were. It is judged the way a session start judges it — against the
// keyboard shhh ships, by the same five rules — before a byte is written, so
// a key the rules refuse is refused in the panel and the file is not
// touched. Only once it is on disk is it applied to this process, and then
// the whole of it, from the shipped keyboard up: the session runs what the
// file says, and never a file that was not written.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
)

// Edit is one change to a keymap file.
type Edit struct {
	// Act is the dotted name of an act to move — draft.agents — and Keys
	// what it answers after; none unbinds it, which is how a displaced act
	// keeps its name and loses its key.
	Act  string
	Keys []string
	// Chord and Line give a chord a command line, in the `[commands]`
	// table.
	Chord string
	Line  string
	// Drop takes the file's own line for Act or Chord out: an act answers
	// what it shipped with again, and the chord runs nothing.
	Drop bool
}

// Rewrite is the file at path with the edits made, or the reason it would be
// refused. A file that is not there is begun from the scaffold `shhh config
// init` writes, so a first key of one's own arrives in a file that lists
// every other one. Nothing is written and nothing in this process moves.
func Rewrite(path string, edits ...Edit) (string, error) {
	raw, err := os.ReadFile(path)
	text := string(raw)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		text = Scaffold()
	case err != nil:
		return "", err
	}
	for _, e := range edits {
		if text, err = edited(text, e); err != nil {
			return "", err
		}
	}
	return text, Try(text)
}

// Try is whether a session started on this text would run it, and its
// refusal if not, asked of the keyboard shhh ships and leaving this
// process's keyboard as it was.
func Try(text string) error {
	var raw map[string]any
	if _, err := toml.Decode(strings.TrimPrefix(text, bom), &raw); err != nil {
		return err
	}
	moves, cmds, err := readDecoded(raw)
	if err != nil {
		return err
	}
	held, heldCommands := snapshot(), commandBinds
	defer func() { settle(held); commandBinds = heldCommands }()
	settle(declared)
	commandBinds = nil
	_, err = apply(moves, cmds)
	return err
}

// Adopt writes text to path through write and then applies the file to this
// process, from the keyboard shhh ships up. A write that fails changes
// nothing here, and says so.
func Adopt(path, text string, write func(path, text string) error) error {
	if err := write(path, text); err != nil {
		return fmt.Errorf("%s was not written, so nothing changed: %w", path, err)
	}
	held, heldCommands := snapshot(), commandBinds
	settle(declared)
	read, dead, err := load(path)
	if err != nil {
		settle(held)
		commandBinds = heldCommands
		return err
	}
	appliedPath, appliedDead, appliedErr = read, dead, nil
	return nil
}

// InputName is the name a file writes one of the input's acts by —
// draft.editor — found by its words, which no two of the input's acts
// share.
func InputName(b Binding) (string, bool) {
	name := ""
	walk("draft", reflect.ValueOf(&Draft).Elem(), func(n string, d Binding) {
		if name == "" && Words(d) == Words(b) {
			name = n
		}
	})
	return name, name != ""
}

// activeRow is a line that sets a key: its key, bare or quoted, before the
// `=`.
var activeRow = regexp.MustCompile(`^("(?:[^"\\]|\\.)*"|'[^']*'|[A-Za-z0-9_+-]+)\s*=`)

// rowKey is the key an uncommented line sets, unquoted, or false for a line
// that sets none.
func rowKey(trimmed string) (string, bool) {
	m := activeRow.FindStringSubmatch(trimmed)
	if m == nil {
		return "", false
	}
	switch k := m[1]; {
	case strings.HasPrefix(k, `"`):
		s, err := strconv.Unquote(k)
		return s, err == nil
	case strings.HasPrefix(k, "'"):
		return strings.Trim(k, "'"), true
	default:
		return k, true
	}
}

// bom is the byte-order mark an editor may leave at the head of a file.
var bom = string(rune(0xFEFF))

// foldName is a key's name read the way fieldNamed reads it.
func foldName(s string) string { return strings.ToLower(strings.ReplaceAll(s, "_", "")) }

// edited is text with one edit made.
func edited(text string, e Edit) (string, error) {
	table, key, value := commandsTable, e.Chord, fmt.Sprintf("%q = %q", e.Chord, e.Line)
	same := func(k string) bool { return k == e.Chord }
	if e.Act != "" {
		table = tableOf(e.Act)
		key = e.Act[len(table)+1:]
		value = key + " = " + tomlKeys(e.Keys)
		same = func(k string) bool { return foldName(k) == foldName(key) }
	}
	f := scan(text, table, same)
	lines := f.lines
	switch {
	case e.Drop && f.active < 0:
		return "", fmt.Errorf("the file has no line for %s.%s to take out", table, key)
	case e.Drop:
		lines = append(lines[:f.active:f.active], lines[f.active+1:]...)
	case f.active >= 0:
		lines[f.active] = value + f.eol
	case f.commented >= 0:
		lines = insert(lines, f.commented+1, value+f.eol)
	case f.end >= 0:
		lines = insert(lines, f.end, value+f.eol)
	default:
		if n := len(lines); n > 0 && !strings.HasSuffix(lines[n-1], "\n") {
			lines[n-1] += f.eol
		}
		head := f.eol + "[" + table + "]" + f.eol
		if table == commandsTable {
			head = f.eol + "# Chords of your own, each running a command line." + head
		}
		lines = append(lines, head+value+f.eol)
	}
	return strings.Join(lines, ""), nil
}

func insert(lines []string, at int, line string) []string {
	out := make([]string, 0, len(lines)+1)
	out = append(out, lines[:at]...)
	out = append(out, line)
	return append(out, lines[at:]...)
}

// keymapRows is a file's lines as one edit reads them: where the line for a
// key is in its table, set or commented, and where the table ends.
type keymapRows struct {
	lines []string
	// active is the uncommented line setting the key, commented the first
	// commented row naming it, and end the line after the table's last
	// line that is not blank; each is -1 where there is none.
	active, commented, end int
	eol                    string
}

func scan(text, table string, same func(string) bool) keymapRows {
	f := keymapRows{lines: strings.SplitAfter(text, "\n"), active: -1, commented: -1, end: -1, eol: "\n"}
	if n := len(f.lines); n > 0 && f.lines[n-1] == "" {
		f.lines = f.lines[:n-1]
	}
	if strings.Contains(text, "\r\n") {
		f.eol = "\r\n"
	}
	in := ""
	for i, line := range f.lines {
		trimmed := strings.TrimSpace(strings.TrimPrefix(line, bom))
		if t, ok := headerOf(trimmed); ok {
			in = t
			if t == table {
				f.end = i + 1
			}
			continue
		}
		if in != table {
			continue
		}
		if trimmed != "" {
			f.end = i + 1
		}
		if m := commentedRow.FindStringSubmatch(trimmed); m != nil {
			if f.commented < 0 && same(m[1]) {
				f.commented = i
			}
			continue
		}
		if k, ok := rowKey(trimmed); ok && same(k) && f.active < 0 {
			f.active = i
		}
	}
	return f
}
