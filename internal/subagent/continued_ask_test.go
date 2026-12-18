package subagent

import (
	"slices"
	"testing"

	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/tools"
)

// The warnings a child's command ask carries to a client are those of the line
// a shell makes of it, as the gate that asked read it.
func TestAskFor_AContinuedCommandCarriesTheJoinedLinesWarnings(t *testing.T) {
	warningsOf := func(command string) []string {
		call, err := permission.ClassifyCall(tools.ExecCommandName, []byte(`{"command":`+quote(command)+`}`), permission.Answers{})
		if err != nil {
			t.Fatal(err)
		}
		ask, err := askFor(&child{name: "w"}, tools.ExecCommandName, nil, call.Action)
		if err != nil {
			t.Fatal(err)
		}
		return ask.Warnings
	}
	want := warningsOf("git push --force")
	if len(want) == 0 {
		t.Fatal("the plain form carries no warning")
	}
	if got := warningsOf("git push --for\\\nce"); !slices.Equal(got, want) {
		t.Errorf("warnings %q, want %q", got, want)
	}
	// A risk two lines of the joined reading both show is said once.
	if got := warningsOf("git push --for\\\nce\ngit push --for\\\nce"); !slices.Equal(got, slices.Compact(slices.Clone(want))) || len(got) != 1 {
		t.Errorf("warnings %q, want %q once", got, want)
	}
	for _, command := range []string{"echo a \\\nb", "echo 'a\\\nb'"} {
		if got := warningsOf(command); len(got) != 0 {
			t.Errorf("%q carries %q", command, got)
		}
	}
}

func quote(s string) string {
	out := []byte{'"'}
	for _, r := range s {
		switch r {
		case '"', '\\':
			out = append(out, '\\', byte(r))
		case '\n':
			out = append(out, '\\', 'n')
		default:
			out = append(out, string(r)...)
		}
	}
	return string(append(out, '"'))
}
