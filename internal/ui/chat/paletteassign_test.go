package chat

// A key of the person's own, given from the palette: the capture, what it
// displaces, the rules' refusals in their own sentences, the write, the
// chord answered from the draft and nowhere else, and the second press that
// takes it back.

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/rfizzle/shhh/internal/project"
	"github.com/rfizzle/shhh/internal/ui/golden"
	"github.com/rfizzle/shhh/internal/ui/keys"
)

var (
	assignKey = tea.KeyPressMsg{Code: tea.KeyF2}
	f5        = tea.KeyPressMsg{Code: tea.KeyF5}
	ctrlG     = tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl}
	yesKey    = tea.KeyPressMsg{Code: 'y', Text: "y"}
)

// ownKeymap gives a test a keymap file of its own under a scratch directory
// and the command table the register checks a line against, and puts the
// shipped keyboard back when the test ends: a write applies the file to the
// register, which is package data.
func ownKeymap(t testing.TB) KeymapFile {
	t.Helper()
	// A golden calls this once per width inside one test, so what an earlier
	// width bound is let go of here and not only when the test ends.
	_ = keys.Load()
	resetCommandTables()
	was := keys.Draft
	restore := keys.UseCommands(KeymapCommand)
	t.Cleanup(func() {
		keys.Draft = was
		_ = keys.Load()
		restore()
		resetCommandTables()
	})
	return KeymapFile{
		Path:  filepath.Join(t.TempDir(), "keybindings.toml"),
		Write: func(p, s string) error { return os.WriteFile(p, []byte(s), 0o600) },
	}
}

// paletteOn opens the palette, types the query and leaves the pointer on the
// first row it found.
func paletteOn(t testing.TB, m Model, query string) Model {
	t.Helper()
	// The FILES group would otherwise walk the checkout the suite runs in,
	// and a file edited a minute ago would outrank the row under test.
	if m.recentFiles == nil {
		m.recentFiles = func() []project.RecentFile { return nil }
	}
	opened, _ := m.openPalette()
	m = opened.(Model)
	for _, r := range query {
		next, _ := m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		m = next.(Model)
	}
	return m
}

func TestPaletteAssign_AScreenRowTakesAChordTheDraftThenRuns(t *testing.T) {
	file := ownKeymap(t)
	m := paletteOn(t, frameModelWith(t, 110, 40, Wiring{Keymap: file}), "context")
	if row, ok := m.paletteFocus(); !ok || row.door == "" {
		t.Fatalf("the query should leave the pointer on the screen's row, got %+v", row)
	}
	m = pressKeys(t, m, assignKey)
	if a := m.palette.assign; a == nil || a.say != "press the chord for /context" {
		t.Fatalf("the assign key should ask for the chord, got %+v", m.palette.assign)
	}
	m = pressKeys(t, m, f5)
	if m.palette.assign != nil {
		t.Fatalf("a free chord should be written at once, got %q", m.palette.assign.say)
	}
	raw, err := os.ReadFile(file.Path)
	if err != nil || !strings.Contains(string(raw), "[commands]\n\"f5\" = \"/context\"\n") {
		t.Fatalf("the file should hold the chord: %v\n%s", err, raw)
	}
	if row, _ := m.paletteFocus(); row.meta != "f5" {
		t.Errorf("the row should draw the chord it was given, got %q", row.meta)
	}

	m = pressKeys(t, m, escKey, escKey)
	if m.palette != nil {
		t.Fatal("esc should close the palette")
	}
	base := m.state
	m = pressKeys(t, m, f5)
	if m.state == base {
		t.Error("the chord should open the screen from the draft")
	}
}

// The whole route through the program: the palette's row takes a chord, a
// bare letter is refused, the chord opens the screen from the draft, and the
// same key on the row takes it back.
func TestProgram_AKeyOfYourOwnIsGivenFromThePalette(t *testing.T) {
	file := ownKeymap(t)
	m, _ := scriptedSessionWith(Wiring{Keymap: file}, programTurn{text: "Hello from the scripted provider."})
	m.recentFiles = func() []project.RecentFile { return nil }
	tm := runProgramAt(t, m, 110, 40)
	send(tm, "say hello")
	waitForText(t, tm, "Hello from the scripted provider.")
	open := func() {
		programPress(t, tm, "ctrl+/")
		waitForText(t, tm, "SCREENS")
		programPress(t, tm, "c", "o", "n", "t")
		waitForText(t, tm, "❯ CONTEXT")
	}
	open()
	programPress(t, tm, "f2")
	waitForText(t, tm, "press the chord for /context")
	programPress(t, tm, "p")
	waitForText(t, tm, "is a letter while the draft can take text")
	programPress(t, tm, "esc")
	waitForGone(t, tm, "is a letter while")
	programPress(t, tm, "f2")
	waitForText(t, tm, "press the chord for /context")
	programPress(t, tm, "f5")
	waitForText(t, tm, "[f2] key")
	programPress(t, tm, "esc", "esc")
	waitForGone(t, tm, "SCREENS")
	programPress(t, tm, "f5")
	waitForText(t, tm, "❯ context")
	programPress(t, tm, "esc")
	waitForGone(t, tm, "❯ context")
	open()
	programPress(t, tm, "f2")
	waitForText(t, tm, "f5 is yours for /context: remove it?")
	programPress(t, tm, "y")
	waitForText(t, tm, "[f2] key")
	if _, ok := keys.CommandAt("f5"); ok {
		t.Error("the chord should be taken out")
	}
}

// A bare letter is refused in the draft's own sentence, and nothing is
// written; esc puts the list back.
func TestPaletteAssign_ABareLetterIsRefused(t *testing.T) {
	file := ownKeymap(t)
	m := paletteOn(t, frameModelWith(t, 110, 40, Wiring{Keymap: file}), "context")
	m = pressKeys(t, m, assignKey, tea.KeyPressMsg{Code: 'p', Text: "p"})
	want := `"p" is a letter while the draft can take text, so it cannot also be "/context" on the input; a key live at the input is a chord`
	if a := m.palette.assign; a == nil || a.stage != assignRefused || a.say != want {
		t.Fatalf("want the refusal %q, got %+v", want, m.palette.assign)
	}
	if _, err := os.Stat(file.Path); !errors.Is(err, os.ErrNotExist) {
		t.Error("a refused chord wrote the file")
	}
	m = pressKeys(t, m, escKey)
	if m.palette == nil || m.palette.assign != nil || m.picker.card.Warning != "" {
		t.Error("esc should put the palette's list back")
	}
}

// A chord a shipped act holds is asked about, and a yes leaves the act
// unbound by its name rather than moved; the session runs the file at once.
func TestPaletteAssign_ADisplacedActIsUnbound(t *testing.T) {
	file := ownKeymap(t)
	m := paletteOn(t, frameModelWith(t, 110, 40, Wiring{Keymap: file}), "context")
	m = pressKeys(t, m, assignKey, ctrlG)
	want := "ctrl+g is open the draft in $EDITOR: replace it?"
	if a := m.palette.assign; a == nil || a.stage != assignAsk || a.say != want {
		t.Fatalf("want %q, got %+v", want, m.palette.assign)
	}
	m = pressKeys(t, m, yesKey)
	if keys.Bound(keys.Draft.Editor) {
		t.Errorf("the displaced act should be unbound, has %v", keys.Draft.Editor.Keys())
	}
	if got, ok := keys.CommandAt("ctrl+g"); !ok || got.Line != "/context" {
		t.Errorf("the chord should run the row's command, got %+v", got)
	}
	raw, _ := os.ReadFile(file.Path)
	if !strings.Contains(string(raw), "editor = []\n") {
		t.Errorf("the file should unbind the editor by name:\n%s", raw)
	}
}

// An act with two keys loses only the one taken, and keeps the other.
func TestPaletteAssign_ADisplacedActKeepsItsOtherKey(t *testing.T) {
	file := ownKeymap(t)
	m := paletteOn(t, frameModelWith(t, 110, 40, Wiring{Keymap: file}), "context")
	m = pressKeys(t, m, assignKey, tea.KeyPressMsg{Code: 'y', Mod: tea.ModCtrl})
	if a := m.palette.assign; a == nil || a.stage != assignAsk {
		t.Fatalf("ctrl+y should ask to replace the answer, got %+v", a)
	}
	_ = pressKeys(t, m, yesKey)
	if got := keys.Draft.Answer.Keys(); slices.Contains(got, "ctrl+y") || !slices.Contains(got, "ctrl+space") {
		t.Errorf("the answer should keep ctrl+space and lose ctrl+y, has %v", got)
	}
	if got, ok := keys.CommandAt("ctrl+y"); !ok || got.Line != "/context" {
		t.Errorf("the chord should run the row's command, got %+v", got)
	}
}

// The same key on a row that has a chord of the person's own offers to take
// it out, and a yes does.
func TestPaletteAssign_ASecondPressRemovesIt(t *testing.T) {
	file := ownKeymap(t)
	m := paletteOn(t, frameModelWith(t, 110, 40, Wiring{Keymap: file}), "context")
	m = pressKeys(t, m, assignKey, f5, assignKey)
	want := "f5 is yours for /context: remove it?"
	if a := m.palette.assign; a == nil || a.say != want {
		t.Fatalf("want %q, got %+v", want, m.palette.assign)
	}
	m = pressKeys(t, m, yesKey)
	if _, ok := keys.CommandAt("f5"); ok {
		t.Error("the chord should be gone")
	}
	if raw, _ := os.ReadFile(file.Path); strings.Contains(string(raw), `"f5"`) {
		t.Errorf("the line should be gone:\n%s", raw)
	}
	if row, _ := m.paletteFocus(); row.meta != "/context" {
		t.Errorf("the row should draw its command again, got %q", row.meta)
	}
}

// An act row takes a chord the way a command row does, and the file moves
// the act by its name.
func TestPaletteAssign_AnActRowMovesTheAct(t *testing.T) {
	file := ownKeymap(t)
	m := paletteOn(t, frameModelWith(t, 110, 40, Wiring{Keymap: file}), "redraw")
	if row, ok := m.paletteFocus(); !ok || row.act == nil {
		t.Fatalf("the query should leave the pointer on the act's row, got %+v", row)
	}
	m = pressKeys(t, m, assignKey, f5)
	if m.palette.assign != nil {
		t.Fatalf("a free chord should be written at once, got %q", m.palette.assign.say)
	}
	if !keys.Is("f5", keys.Draft.Redraw) || keys.Is("ctrl+l", keys.Draft.Redraw) {
		t.Errorf("the act should answer f5 alone, has %v", keys.Draft.Redraw.Keys())
	}
	if raw, _ := os.ReadFile(file.Path); !strings.Contains(string(raw), "redraw = \"f5\"\n") {
		t.Errorf("the file should move the act by its name:\n%s", raw)
	}
	if row, _ := m.paletteFocus(); row.meta != "f5" {
		t.Errorf("the row should draw the chord it was given, got %q", row.meta)
	}
	m = pressKeys(t, m, assignKey)
	if a := m.palette.assign; a == nil || a.say != "f5 is yours for redraw: remove it?" {
		t.Fatalf("a second press should offer to take it out, got %+v", m.palette.assign)
	}
	pressKeys(t, m, yesKey)
	if !keys.Is("ctrl+l", keys.Draft.Redraw) {
		t.Errorf("taken out, the act should answer what it shipped with, has %v", keys.Draft.Redraw.Keys())
	}
}

// A command that ends the session without asking is not a single press.
func TestPaletteAssign_ACommandThatEndsTheSessionIsRefused(t *testing.T) {
	file := ownKeymap(t)
	m := paletteOn(t, frameModelWith(t, 110, 40, Wiring{Keymap: file}), "exit")
	m = pressKeys(t, m, assignKey, f5)
	if a := m.palette.assign; a == nil || a.stage != assignRefused || !strings.Contains(a.say, "ends the session without asking") {
		t.Fatalf("want the single-press refusal, got %+v", m.palette.assign)
	}
}

// A write that fails says so in the panel and the session runs what it ran.
func TestPaletteAssign_AFailedWriteChangesNothing(t *testing.T) {
	file := ownKeymap(t)
	file.Write = func(string, string) error { return errors.New("read-only file system") }
	m := paletteOn(t, frameModelWith(t, 110, 40, Wiring{Keymap: file}), "context")
	m = pressKeys(t, m, assignKey, f5)
	if a := m.palette.assign; a == nil || !strings.Contains(a.say, "nothing changed") {
		t.Fatalf("the failure should be said in the panel, got %+v", m.palette.assign)
	}
	if _, ok := keys.CommandAt("f5"); ok {
		t.Error("a failed write bound the chord")
	}
}

// A session with no keymap file to write offers no key of one's own.
func TestPaletteAssign_NoFileNoKey(t *testing.T) {
	m := paletteOn(t, frameModel(t, 110, 40), "context")
	m = pressKeys(t, m, assignKey)
	if a := m.palette.assign; a == nil || a.stage != assignRefused {
		t.Fatalf("want a refusal, got %+v", m.palette.assign)
	}
}

// A chord of one's own answers at the draft only: a takeover holds the
// keyboard ahead of it, and attached to a child the keyboard is pointed
// elsewhere. A line that waits is written into the draft.
func TestOwnChord_AnswersAtTheDraftOnly(t *testing.T) {
	file := ownKeymap(t)
	if err := os.WriteFile(file.Path, []byte("[commands]\nf5 = \"/context\"\nf6 = \"/model \"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := keys.Load(file.Path); err != nil {
		t.Fatalf("the file was refused: %v", err)
	}
	m := frameModelWith(t, 110, 40, Wiring{Keymap: file})
	m = pressKeys(t, m, tea.KeyPressMsg{Code: tea.KeyF6})
	if got := m.input.Value(); got != "/model " {
		t.Errorf("a waiting line should be written into the draft, got %q", got)
	}

	attached := frameModelWith(t, 110, 40, Wiring{Keymap: file})
	attached.attachedTo = "writer-1"
	if got := pressKeys(t, attached, f5); got.state != attached.state {
		t.Error("attached to a child, the chord should be inert")
	}

	opened, _ := frameModelWith(t, 110, 40, Wiring{Keymap: file}).openKeyPopup()
	list := opened.(Model)
	if got := pressKeys(t, list, f5); got.state != list.state || got.state != stateKeyPopup {
		t.Errorf("under a takeover, the chord should be inert: %v -> %v", list.state, got.state)
	}
}

// The command table's judgement of a line, named: what may not run on a
// press, what waits, and what is not a command at all.
func TestKeymapCommand_JudgesALine(t *testing.T) {
	for _, line := range []string{"/exit", "/quit", "/q", "/clear", "/new", "/compact", "/logout", "/todo drop x", "/evidence purge", "/sandbox destroy", "/plan drop", "/load old-chat"} {
		if _, err := KeymapCommand(line); err == nil || !strings.Contains(err.Error(), "cannot run on a single press") {
			t.Errorf("%s should be refused as a single press, got %v", line, err)
		}
	}
	for _, line := range []string{"/exit ", "/undo", "/rewind", "/run", "/notes clear", "/diff", "/context", "/load", "/plan"} {
		if _, err := KeymapCommand(line); err != nil {
			t.Errorf("%s should be bindable, got %v", line, err)
		}
	}
	if c, _ := KeymapCommand("/edit"); !c.Waits {
		t.Error("a command that needs its argument, bound bare, should wait")
	}
	if c, _ := KeymapCommand("/undo"); !c.Discards {
		t.Error("/undo discards once asked")
	}
	if _, err := KeymapCommand("/frob"); err == nil || !strings.Contains(err.Error(), `"/frob" names no command shhh has`) {
		t.Errorf("an unknown command should be named, got %v", err)
	}
}

// TestGolden_PaletteAssign captures the assign's line in the palette's panel:
// the capture, what a chord would displace, a refusal, and the row drawing
// the chord it was given.
func TestGolden_PaletteAssign(t *testing.T) {
	captureGolden(t, "palette-assign", "a key of your own, given from the palette", goldenWidths, func(width int) []golden.Panel {
		file := ownKeymap(t)
		open := func() Model {
			m := paletteOn(t, frameModelWith(t, width, 40, Wiring{Keymap: file}), "context")
			pinPaletteReach(&m)
			return m
		}
		capture := pressKeys(t, open(), assignKey)
		displace := pressKeys(t, open(), assignKey, ctrlG)
		refused := pressKeys(t, open(), assignKey, tea.KeyPressMsg{Code: 'p', Text: "p"})
		given := pressKeys(t, open(), assignKey, f5)
		view := func(m Model) string { return strings.Join(m.pickerLines(), "\n") }
		return []golden.Panel{
			{Label: "the capture", View: view(capture)},
			{Label: "what the chord would displace", View: view(displace)},
			{Label: "a bare letter, refused", View: view(refused)},
			{Label: "the row drawing the chord it was given", View: view(given)},
		}
	})
}

// TestGolden_KeyListYours captures the key list with a chord of the person's
// own, apart from the keys shhh ships.
func TestGolden_KeyListYours(t *testing.T) {
	captureGolden(t, "key-list-yours", "the key list with a key of your own", goldenWidths, func(width int) []golden.Panel {
		file := ownKeymap(t)
		if err := os.WriteFile(file.Path, []byte("[commands]\nf5 = \"/context\"\n[draft]\nagents = \"f12\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := keys.Load(file.Path); err != nil {
			t.Fatalf("the file was refused: %v", err)
		}
		m := frameModel(t, width, 40)
		opened, _ := m.openKeyPopup()
		m = opened.(Model)
		m = typeInto(t, m, "yours")
		return []golden.Panel{{Label: "filtered to yours", View: strings.Join(m.keyPopupLines(), "\n")}}
	})
}
