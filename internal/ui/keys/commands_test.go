package keys

// A chord of the person's own that runs a command line, against the five
// rules a moved key is held to and the command table that says what a line
// means.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeCommands lends the register a command table of four commands for the
// length of a test: /diff and /context run bare, /model waits for its
// argument when bound bare, /undo discards, and /exit may not run on a press.
func fakeCommands(t *testing.T) {
	t.Helper()
	restoreRegister(t)
	restore := UseCommands(func(line string) (Command, error) {
		name := strings.Fields(line)[0]
		switch name {
		case "/diff", "/context":
			return Command{}, nil
		case "/model":
			return Command{Waits: len(strings.Fields(line)) == 1}, nil
		case "/undo":
			return Command{Discards: true}, nil
		case "/exit":
			return Command{}, fmt.Errorf("%q ends the session without asking, so it cannot run on a single press", name)
		}
		return Command{}, fmt.Errorf("%q names no command shhh has", name)
	})
	t.Cleanup(func() {
		restore()
		_ = Load()
	})
}

func TestCommands_AChordRunsTheLineItIsGiven(t *testing.T) {
	fakeCommands(t)
	path := keymapFile(t, "[commands]\nf5 = \"/diff\"\n\"f6\" = \"/model\"\n\"f7\" = \"/context \"\n")
	if err := Load(path); err != nil {
		t.Fatalf("the file was refused: %v", err)
	}
	got, ok := CommandAt("f5")
	if !ok || got.Line != "/diff" || got.Waits {
		t.Fatalf("f5 should run /diff, got %+v %v", got, ok)
	}
	if got, _ := CommandAt("f6"); !got.Waits {
		t.Errorf("a command that needs its argument, bound bare, should wait in the draft: %+v", got)
	}
	if got, _ := CommandAt("f7"); !got.Waits {
		t.Errorf("a line written with a trailing space should wait in the draft: %+v", got)
	}
	kb := Keyboard()
	if kb[0].Name != "commands" || len(kb[0].Acts) != 3 || !kb[0].Acts[0].Own || !kb[0].Acts[0].Yours() {
		t.Errorf("the person's chords should lead the keyboard as their own group, got %+v", kb[0])
	}
}

// Each of the five rules a moved key is held to refuses a command line in the
// sentence it refuses a moved key with, naming the line where it names an
// act; a line the table does not know, or will not run on a press, is
// refused naming the command.
func TestCommands_TheRulesRefuseALineInTheirOwnSentences(t *testing.T) {
	cases := []struct {
		name, file, want string
	}{
		{"a bare letter at the draft", `p = "/diff"`,
			`"p" is a letter while the draft can take text, so it cannot also be "/diff" on the input; a key live at the input is a chord`},
		{"a bare key that is not a letter", `enter = "/diff"`,
			`"enter" is not a chord, so it cannot be "/diff" on the input; a key live at the input is a chord`},
		{"two acts on one keystroke", `"ctrl+g" = "/diff"`,
			`on the input, "ctrl+g" would be both "open the draft in $EDITOR" and "/diff"`},
		{"a reserved chord", `"ctrl+b" = "/diff"`, `"ctrl+b" is tmux's prefix's on tmux, so it cannot be "/diff" on the input`},
		{"the twin of a bound chord", `"ctrl+_" = "/diff"` + "\n[draft]\npalette = \"ctrl+/\"",
			`on the input, "ctrl+_" would be both "the command palette" and "/diff"`},
		{"a command the table does not have", `f5 = "/frob"`, `"/frob" names no command shhh has`},
		{"a command that may not run on a press", `f5 = "/exit"`, `cannot run on a single press`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fakeCommands(t)
			err := Load(keymapFile(t, "[commands]\n"+tc.file+"\n"))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want a refusal containing %q, got %v", tc.want, err)
			}
			if len(CommandBindings()) != 0 || len(Draft.Palette.Keys()) != 2 {
				t.Errorf("a refused file left something behind: %v, palette %v", CommandBindings(), Draft.Palette.Keys())
			}
		})
	}
}

// The destructive rule reaches a command that discards: the register's own
// list grows by it, so a file that could put one on a movement key would be
// refused the way a moved stop is. A command line is always a chord, which
// no movement key is, so the chord rule answers first and says so.
func TestCommands_ADiscardingLineIsHeldOffTheMovementKeys(t *testing.T) {
	fakeCommands(t)
	if err := Load(keymapFile(t, "[commands]\nf5 = \"/undo\"\n")); err != nil {
		t.Fatalf("the file was refused: %v", err)
	}
	found := false
	for _, b := range destructive() {
		found = found || Words(b) == "/undo"
	}
	if !found {
		t.Error("a discarding command line should be among the destructive acts")
	}
	err := Load(keymapFile(t, "[commands]\nhome = \"/undo\"\n"))
	if err == nil || !strings.Contains(err.Error(), "is not a chord") {
		t.Errorf("a command on a movement key should be refused, got %v", err)
	}
}

// A program with no command table lent to it cannot say what a line means,
// so it refuses the line rather than trusting it.
func TestCommands_NoTableRefusesTheLine(t *testing.T) {
	restoreRegister(t)
	restore := UseCommands(nil)
	t.Cleanup(func() { restore(); _ = Load() })
	if err := Load(keymapFile(t, "[commands]\nf5 = \"/diff\"\n")); err == nil {
		t.Fatal("a line no table checked was taken")
	}
}

// Two spellings one press arrives as are one keystroke to the capture and to
// the rules.
func TestKeystrokes_TheSameByteIsOneKeystroke(t *testing.T) {
	for _, pair := range [][2]string{{"ctrl+/", "ctrl+_"}, {"ctrl+i", "tab"}, {"ctrl+m", "enter"}, {"ctrl+[", "esc"}} {
		if !SameKeystroke(pair[0], pair[1]) || !SameKeystroke(pair[1], pair[0]) {
			t.Errorf("%s and %s should be one keystroke", pair[0], pair[1])
		}
	}
	if SameKeystroke("ctrl+k", "ctrl+l") {
		t.Error("two chords should not be one keystroke")
	}
}

// A rewrite changes the lines it has to: a person's comments and every other
// binding stay where they were, and the file is judged before it is written.
func TestRewrite_KeepsTheFilesOwnLines(t *testing.T) {
	fakeCommands(t)
	before := "# my keys\n[reading]\ncopy = \"x\"  # mine\n\n[draft]\n# editor = \"ctrl+g\"  # open the draft in $EDITOR\n"
	path := keymapFile(t, before)
	text, err := Rewrite(path, Edit{Act: "draft.editor"}, Edit{Chord: "ctrl+g", Line: "/diff"})
	if err != nil {
		t.Fatalf("the rewrite was refused: %v", err)
	}
	for _, want := range []string{"# my keys\n", "copy = \"x\"  # mine\n", "# editor = \"ctrl+g\"  # open the draft in $EDITOR\neditor = []\n", "[commands]\n\"ctrl+g\" = \"/diff\"\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("the rewrite lost or misplaced %q:\n%s", want, text)
		}
	}
	if raw, _ := os.ReadFile(path); string(raw) != before {
		t.Error("a rewrite wrote the file")
	}
	if _, ok := CommandAt("ctrl+g"); ok || !Bound(Draft.Editor) {
		t.Error("a rewrite moved a key in this process")
	}

	if _, err := Rewrite(path, Edit{Chord: "ctrl+g", Line: "/diff"}); err == nil ||
		!strings.Contains(err.Error(), `would be both "open the draft in $EDITOR" and "/diff"`) {
		t.Errorf("a rewrite the rules refuse should say why, got %v", err)
	}
}

// A file that is not there is begun from the scaffold, so the first key of
// one's own lands in a file listing every other one.
func TestRewrite_BeginsAMissingFileFromTheScaffold(t *testing.T) {
	fakeCommands(t)
	path := filepath.Join(t.TempDir(), "keybindings.toml")
	text, err := Rewrite(path, Edit{Chord: "f5", Line: "/diff"})
	if err != nil {
		t.Fatalf("the rewrite was refused: %v", err)
	}
	if !strings.HasPrefix(text, Scaffold()) || !strings.HasSuffix(text, "[commands]\n\"f5\" = \"/diff\"\n") {
		t.Errorf("the new file should be the scaffold with the line after it:\n%s", text[max(len(text)-200, 0):])
	}
}

// Adopt writes and then applies; a write that fails applies nothing.
func TestAdopt_AppliesOnlyWhatWasWritten(t *testing.T) {
	fakeCommands(t)
	path := filepath.Join(t.TempDir(), "keybindings.toml")
	text, err := Rewrite(path, Edit{Act: "draft.editor"}, Edit{Chord: "ctrl+g", Line: "/diff"})
	if err != nil {
		t.Fatal(err)
	}
	failed := Adopt(path, text, func(string, string) error { return fmt.Errorf("read-only file system") })
	if failed == nil || !strings.Contains(failed.Error(), "nothing changed") {
		t.Errorf("a failed write should say nothing changed, got %v", failed)
	}
	if _, ok := CommandAt("ctrl+g"); ok || !Bound(Draft.Editor) {
		t.Fatal("a failed write moved a key")
	}
	write := func(p, s string) error { return os.WriteFile(p, []byte(s), 0o600) }
	if err := Adopt(path, text, write); err != nil {
		t.Fatal(err)
	}
	if got, ok := CommandAt("ctrl+g"); !ok || got.Line != "/diff" || Bound(Draft.Editor) {
		t.Errorf("the written file should run: %+v %v, editor %v", got, ok, Draft.Editor.Keys())
	}
	if applied, _ := Applied(); applied != path {
		t.Errorf("the applied file should be the one written, got %q", applied)
	}
	if name, ok := InputName(Draft.Editor); !ok || name != "draft.editor" {
		t.Errorf("a displaced act keeps its name, got %q", name)
	}
}
