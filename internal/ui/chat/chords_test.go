package chat

// The four chords the shipped keyboard gave up to the palette
// (docs/interface/surfaces.md#the-palette). A test about what the manager, the
// backlog, the mouse toggle or the key list does once something presses its
// chord puts the chords back the way a person would, with a keymap file, and
// the register is as it shipped when the test is over.

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rfizzle/shhh/internal/ui/keys"
)

// withOldChords binds the four acts to the chords they shipped with, from a
// keymap file as a person would, and puts the register back afterwards.
func withOldChords(t *testing.T) {
	t.Helper()
	// The command table is built once and carries the chords as they stand
	// when it is built; build it on the shipped keyboard so no later test
	// reads a table made under this one.
	_ = slashCommands()
	was := keys.Draft
	t.Cleanup(func() { keys.Draft = was; _ = keys.Load() })
	path := filepath.Join(t.TempDir(), "keybindings.toml")
	body := "[draft]\nagents = \"f12\"\nbacklog = \"ctrl+f\"\nmouse = \"ctrl+x\"\nkey_list = \"ctrl+]\"\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := keys.Load(path); err != nil {
		t.Fatalf("the keymap putting the four chords back was refused: %v", err)
	}
}
