package ui

import (
	"slices"
	"testing"
)

// A shell joins a line a backslash ends, so the surface rates a continued
// command as it rates the joined one: the same level, the same warnings, and
// the safe default moves with them.
func TestGenerate_AContinuedCommandIsRatedAsTheShellReadsIt(t *testing.T) {
	reach := func(command string) GenerateModel {
		return drainStream(NewGenerateModel(makeEvents(command), noopCancel, nil, nil, nil, ""), 2)
	}
	for _, c := range []struct{ written, joined string }{
		{"git push --for\\\nce", "git push --force"},
		{"r\\\nm -rf /tmp/scratch-dir", "rm -rf /tmp/scratch-dir"},
	} {
		got, want := reach(c.written), reach(c.joined)
		if got.Reach().Level != want.Reach().Level || !slices.Equal(got.Reach().Risks, want.Reach().Risks) {
			t.Errorf("%q: level %v risks %v, want %v %v", c.written, got.Reach().Level, got.Reach().Risks, want.Reach().Level, want.Reach().Risks)
		}
		if got.danger != want.danger {
			t.Errorf("%q: the safe default is not the joined line's", c.written)
		}
	}
	for _, command := range []string{"echo a \\\nb", "echo 'a\\\nb'"} {
		if m := reach(command); m.danger || len(m.Reach().Risks) != 0 {
			t.Errorf("%q is rated dangerous: %v", command, m.Reach().Risks)
		}
	}
}
