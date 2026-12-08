package keys

// A chord of the person's own that runs a command line
// (docs/capabilities/configuration.md#a-chord-can-run-a-command).
//
// The rest of a keymap file moves an act the register already declares. The
// `[commands]` table is the one thing a file adds: a chord, and the command
// line it stands for — `"ctrl+k" = "/diff"`. It adds no surface. A command
// binding is a key of the input's and nothing else's, so it is inert while a
// takeover holds the keyboard exactly as the palette's chord is, and it is
// held to the same five rules a moved key is by being a binding on the input
// row while the rules are asked: two acts on one keystroke, a destructive act
// on a movement key, a bare key where the draft can take text, half of a
// pair and a reserved chord are each the sentence a moved key gets.
//
// The register cannot know what a command line means: the command table is
// the chat session's, and this package is read by programs that never link
// it. So the table is lent to it (UseCommands), and a line is refused when no
// table has been lent, rather than taken on trust.

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// CommandBinding is one line of a file's `[commands]` table, as this process
// holds it.
type CommandBinding struct {
	// Chord is the keystroke as the file wrote it.
	Chord string
	// Line is the command line, as the file wrote it.
	Line string
	// Waits says the line is written into the draft followed by a space and
	// waits for enter there, rather than running: the file wrote it with a
	// trailing space, or its command needs an argument the line does not
	// give.
	Waits bool
	// discards says running it ends or discards something, which holds it
	// to the rule a destructive act is held to.
	discards bool
}

// Command is what the command table says about a line a file binds.
type Command struct {
	// Waits is a line whose command needs an argument the line does not
	// give, so a press writes it into the draft and waits.
	Waits bool
	// Discards is a command that ends or discards something once it is
	// answered — a turn's edits, the conversation — and asks first. A
	// command that would do it without asking is refused by the table
	// itself, so this is the asking kind, held off the movement keys as the
	// register's destructive acts are.
	Discards bool
}

// commandTable is the chat session's command table, lent for the length of
// the process; nil is a program with no table to check a line against.
var commandTable func(line string) (Command, error)

// UseCommands lends the register the command table a `[commands]` line is
// checked against, and gives back what puts the previous one back.
func UseCommands(table func(line string) (Command, error)) (restore func()) {
	was := commandTable
	commandTable = table
	return func() { commandTable = was }
}

// commandBinds is the `[commands]` table of the file this process applied,
// in the order a listing reads it.
var commandBinds []CommandBinding

// CommandBindings is every chord a file gave a command line, in the order
// the chords sort.
func CommandBindings() []CommandBinding { return slices.Clone(commandBinds) }

// CommandAt is the command line a keystroke runs at the draft, if a file
// bound one. The keystroke's twin is the same keystroke (SameKeystroke).
func CommandAt(pressed string) (CommandBinding, bool) {
	for _, c := range commandBinds {
		if SameKeystroke(c.Chord, pressed) {
			return c, true
		}
	}
	return CommandBinding{}, false
}

// commandBindings is the command bindings as register bindings, which is
// how they join the input's row while the rules are asked: the words are
// the line, so a refusal names the command where it names an act.
func commandBindings() []Binding {
	out := make([]Binding, 0, len(commandBinds))
	for _, c := range commandBinds {
		out = append(out, bind(c.Chord, strings.TrimSpace(c.Line), Keystrokes(c.Chord)...))
	}
	return out
}

// commandDiscards is the command bindings the destructive rule holds.
func commandDiscards() []Binding {
	var out []Binding
	for _, c := range commandBinds {
		if c.discards {
			out = append(out, bind(c.Chord, strings.TrimSpace(c.Line), Keystrokes(c.Chord)...))
		}
	}
	return out
}

// commandsTable is the name of the table a file binds command lines in.
const commandsTable = "commands"

// readCommands takes the `[commands]` table out of a decoded file: each
// key a chord, each value one command line.
func readCommands(raw map[string]any) ([]CommandBinding, error) {
	table, ok := raw[commandsTable]
	if !ok {
		return nil, nil
	}
	delete(raw, commandsTable)
	lines, ok := table.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s: a table of chords, got %T", commandsTable, table)
	}
	out := make([]CommandBinding, 0, len(lines))
	for _, chord := range sorted(lines) {
		line, ok := lines[chord].(string)
		if !ok {
			return nil, fmt.Errorf("%s.%q: a command line is text, got %T", commandsTable, chord, lines[chord])
		}
		out = append(out, CommandBinding{Chord: chord, Line: line})
	}
	return out, nil
}

// resolveCommands asks the command table about each line, filling in what
// it says, and refuses the first line the table refuses or that is not a
// chord. The chord rule is asked here and not of the register as a whole:
// a moved act may take a bare named key — the draft's own enter is one —
// but a line of the person's is always a chord, because a bare key at the
// draft is either a letter of the sentence or a key the draft already
// answers.
func resolveCommands(cs []CommandBinding) error {
	for i, c := range cs {
		line := strings.TrimSpace(c.Line)
		if !IsChord(c.Chord) && !Typed(c.Chord) {
			return NotAChord(c.Chord, line)
		}
		if commandTable == nil {
			return fmt.Errorf("%q: this program has no command table to check it against", line)
		}
		cmd, err := commandTable(c.Line)
		if err != nil {
			return err
		}
		cs[i].Waits = cmd.Waits || strings.HasSuffix(c.Line, " ")
		cs[i].discards = cmd.Discards
	}
	return nil
}

// NotAChord is the refusal of a bare named key — enter, an arrow, a page key
// — as a key of the person's own at the input. A letter has the draft's own
// sentence (checkBareAtTheDraft); this is the same rule for the keys a
// sentence does not type, which the draft already answers or moves on.
func NotAChord(k, words string) error {
	return fmt.Errorf("%q is not a chord, so it cannot be %q on the input; a key live at the input is a chord", k, words)
}

// IsChord reports a keystroke no sentence produces and no surface reads as
// movement: one under ctrl, alt or shift, or a function key.
func IsChord(k string) bool {
	if mod, rest, ok := strings.Cut(k, "+"); ok && rest != "" {
		switch mod {
		case "ctrl", "alt", "shift":
			return true
		}
	}
	if n, ok := strings.CutPrefix(k, "f"); ok && n != "" {
		_, err := strconv.Atoi(n)
		return err == nil
	}
	return false
}

// sameByte is the spellings that arrive as one keystroke: a terminal without
// the enhanced keyboard protocol sends ctrl+/ as the byte ctrl+_ is, ctrl+i
// as tab, ctrl+m as enter, ctrl+[ as esc, ctrl+h as backspace and ctrl+@ as
// ctrl+space (docs/interface/reserved-keys.md#what-the-encoding-can-carry).
// A key bound on one of a pair is bound on both, so the register counts them
// as one keystroke.
var sameByte = [][2]string{
	{"ctrl+/", "ctrl+_"},
	{"ctrl+i", "tab"},
	{"ctrl+m", "enter"},
	{"ctrl+[", "esc"},
	{"ctrl+h", "backspace"},
	{"ctrl+@", "ctrl+space"},
}

// Keystrokes is a keystroke and the spelling that arrives as the same one,
// if it has one: what a binding on it has to answer.
func Keystrokes(k string) []string {
	for _, p := range sameByte {
		switch k {
		case p[0]:
			return []string{k, p[1]}
		case p[1]:
			return []string{k, p[0]}
		}
	}
	return []string{k}
}

// SameKeystroke reports two spellings a terminal cannot deliver apart.
func SameKeystroke(a, b string) bool { return slices.Contains(Keystrokes(a), b) }

// canonical is the one spelling a keystroke is counted under, so the rule of
// one act per keystroke reads ctrl+/ and ctrl+_ as the press they are.
func canonical(k string) string {
	for _, p := range sameByte {
		if k == p[1] {
			return p[0]
		}
	}
	return k
}
