package cli

import (
	"testing"

	"github.com/rfizzle/shhh/internal/structural"
)

// The tree reading counts a call as the session's own writing when the call
// may write anything: a command, a gate run, a git write. A read does not.
func TestWritesTree(t *testing.T) {
	for _, c := range []struct {
		name string
		want bool
	}{
		{"execute_command", true},
		{"quality_gate", true},
		{structural.GitWriteToolName, true},
		{"read_file", false},
		{"search", false},
		{structural.GitToolName, false},
		{"process", false},
		{"", false},
	} {
		if got := writesTree(c.name); got != c.want {
			t.Errorf("writesTree(%q) = %v, want %v", c.name, got, c.want)
		}
	}
}
