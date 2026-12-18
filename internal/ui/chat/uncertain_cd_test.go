package chat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/permission"
)

// A path after a cd that may not have run, or that moved a shell of its own,
// is read from every directory the line could be in, so a relative path that
// is protected in one of them is refused in every mode, in the foreground and
// as a process start. A cd the line surely ran, and a line naming nothing that
// differs between the directories, are decided as they were.
func TestUncertainCd_AProtectedPathAfterItIsRefused(t *testing.T) {
	m, ws, home := continuedWorld(t, processModel(t, nil))
	// out holds no store: a relative hook path there is nobody's.
	out := filepath.Join(filepath.Dir(ws), "out")
	for _, d := range []string{filepath.Join(ws, "sub"), out} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	m.policy.allCommands = true
	// CD is the cd and X the path the line names after it.
	shapes := []struct{ name, line string }{
		{"a subshell", "(CD); X"},
		{"a subshell that runs a command", "(CD && make); X"},
		{"a pipeline", "CD | cat; X"},
		{"the background", "CD & wait; X"},
		{"behind a command that may fail", "make && CD; X"},
		{"behind ||", "a || CD; X"},
		{"behind || and &&", "a || b && CD; X"},
		{"an if", "if a; then CD; fi; X"},
		{"a while", "while a; do CD; done; X"},
		{"a function", "f() { CD; }; f; X"},
		{"a brace group", "{ CD; }; X"},
		{"a list with a new line", "make && CD\nX"},
	}
	kinds := []struct{ name, cd, path string }{
		{"a git hook", "cd " + out, "cp x .git/hooks/pre-commit"},
		{"a masked key", "cd " + home, "cat .ssh/id_rsa"},
	}
	for _, s := range shapes {
		for _, k := range kinds {
			line := strings.NewReplacer("CD", k.cd, "X", k.path).Replace(s.line)
			for way, call := range both(line) {
				t.Run(k.name+" after a cd in "+s.name+" by "+way, func(t *testing.T) {
					if d, res, _ := m.StandingAnswer(call); d != permission.Deny {
						t.Errorf("%q: got %v %q, want a refusal", line, d, res)
					}
				})
			}
		}
	}
	for _, line := range []string{"(cd sub && make); echo done", "make && cd sub; echo done", "cd sub && make"} {
		for way, call := range both(line) {
			if d, res, _ := m.StandingAnswer(call); d != permission.Allow {
				t.Errorf("%s %q: got %v %q, want it allowed as it was", way, line, d, res)
			}
		}
	}
}
