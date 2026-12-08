package chat

// Chords of the person's own that run a command line: the keymap file's
// `[commands]` table, as the session answers it and as the command table
// judges it (docs/capabilities/configuration.md#a-chord-can-run-a-command).
//
// The register holds the chords and the rules; what a line means is the
// command table's, which is here. So the table is lent to the register when
// the process starts (KeymapCommand), and a line naming a command the table
// does not have is refused there, with the rest of the file.

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"
	"github.com/rfizzle/shhh/internal/ui/keys"
)

// KeymapCommand is what the command table says about a line a keymap file
// binds to a chord: whether a press writes it into the draft to wait for
// the rest, whether it ends or discards something, or why it is refused.
//
// It builds the table afresh rather than reading the session's, because it
// is asked before the session exists, while the file is still being read,
// and a table built then would carry the keys the file was about to move.
func KeymapCommand(line string) (keys.Command, error) {
	parts := strings.Fields(line)
	if len(parts) == 0 || commandName(line) == "" {
		return keys.Command{}, fmt.Errorf("%q is not a command line; a chord of your own runs a command, which begins with /", line)
	}
	var c *command
	for _, row := range buildCommands() {
		if row.name == parts[0] || slices.Contains(row.aliases, parts[0]) {
			c = row
			break
		}
	}
	if c == nil {
		return keys.Command{}, fmt.Errorf("%q names no command shhh has", parts[0])
	}
	waits := strings.HasSuffix(line, " ") ||
		(len(parts) == 1 && c.slash != nil && strings.HasPrefix(c.slash.args, "<"))
	if !waits {
		if why := singlePress(c.name, parts[1:]); why != "" {
			return keys.Command{}, fmt.Errorf("%q %s, so it cannot run on a single press; bind %q to write it into the draft instead",
				strings.TrimSpace(line), why, strings.TrimSpace(line)+" ")
		}
	}
	return keys.Command{Waits: waits, Discards: discards(c.name, parts[1:])}, nil
}

// singlePress is why a command line may not run on one press, or "" where it
// may: the commands that end the session, discard work or spend a request
// without a question of their own. A command that asks before it acts —
// /undo, /rewind, /run, /notes clear, /handoff, the chat picker's delete —
// is bindable, because the press opens the question rather than answering
// it. Each is read off the command table's own row: a command that does it
// only under one of its words is refused only under that word.
func singlePress(name string, args []string) string {
	word := ""
	if len(args) > 0 {
		word = args[0]
	}
	switch name {
	case "/exit":
		return "ends the session without asking"
	case "/clear":
		return "ends this session without asking"
	case "/compact":
		return "spends a request rewriting the conversation without asking"
	case "/logout":
		return "signs out without asking"
	case "/skill":
		return "sends a message to the model without asking"
	case "/load":
		// Bare, it opens the picker; named, it replaces the conversation.
		if word != "" {
			return "replaces the conversation without asking"
		}
	case "/plan":
		if word == "drop" {
			return "forgets the approved plan without asking"
		}
	}
	deletes := map[string][]string{
		"/sandbox":  {"destroy", "prune"},
		"/evidence": {"purge"},
		"/memory":   {"forget"},
		"/secret":   {"forget"},
		"/notes":    {"drop"},
		"/todo":     {"drop"},
		"/paste":    {"drop", "clear"},
	}
	if slices.Contains(deletes[name], word) {
		return "deletes without asking"
	}
	if name == "/todo" && word == "run" {
		return "starts a run that spends requests without asking"
	}
	return ""
}

// discards is a bindable command that ends or discards something once its
// own question is answered, held off the movement keys the way the
// register's destructive acts are.
func discards(name string, args []string) bool {
	switch name {
	case "/undo", "/rewind":
		return true
	case "/notes":
		return len(args) > 0 && args[0] == "clear"
	}
	return false
}

// resetCommandTables drops the command table and the completion rows built
// from it, so the next reader builds them against the register as it now
// stands. Rows carry a few chords in their words (/help's paragraph names the
// key list's), and the palette's assign moves keys while the session runs.
func resetCommandTables() {
	commandOnce, slashOnce = sync.Once{}, sync.Once{}
}

// chord is the key drawn on a command's palette row: the register's chord
// for the act it stands for, read now, or none.
func (c slashCommand) chord() string {
	if c.key == nil {
		return ""
	}
	return keys.Shown(*c.key)
}

// ownChord is the chord of the person's own that runs this command bare, or
// writes it into the draft — the binding a palette row draws and offers to
// take back.
func ownChord(name string) (keys.CommandBinding, bool) {
	for _, b := range keys.CommandBindings() {
		parts := strings.Fields(b.Line)
		if len(parts) != 1 {
			continue
		}
		if c, ok := commands()[parts[0]]; ok && c.name == name {
			return b, true
		}
	}
	return keys.CommandBinding{}, false
}

// runOwnChord answers a chord of the person's own at the draft: a line that
// waits is written into the draft, at its end, followed by a space; any other
// runs as the palette would run it, refusals and all.
func (m Model) runOwnChord(b keys.CommandBinding) (tea.Model, tea.Cmd) {
	line := strings.TrimSpace(b.Line)
	if b.Waits {
		m.paletteInsert(paletteEntry{text: line, space: true})
		m.syncViewport()
		return m, nil
	}
	m.recordInput(line)
	return m.runCommand(line, commandName(line))
}
