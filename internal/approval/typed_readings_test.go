package approval

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/process"
	"github.com/rfizzle/shhh/internal/scope"
)

// refusedBy is whether anything the standing rules and the safety table read
// refuses this classified call: the deny list and what a line destroys, the
// path rules, and a flag that puts the call to a person or refuses it where
// there is none. The two doors' own decisions are held to the same property in
// the cli and chat packages, where no rule needs to be named.
func refusedBy(r Router, c permission.Classified) bool {
	call := CallOf(process.ToolName, c)
	if _, ok := r.Rule(call); ok {
		return true
	}
	if _, ok := r.Masked(call); ok {
		return true
	}
	if _, ok := r.NamedProgram(call); ok {
		return true
	}
	if _, ok := r.Disposable(call); ok {
		return true
	}
	return c.Action.SafetyFlagged
}

func typedInto(t *testing.T, s *process.Supervisor, text string) {
	t.Helper()
	if _, err := s.Execute(inputRaw(text)); err != nil {
		t.Fatalf("typing %q: %v", text, err)
	}
}

func inputRaw(text string) json.RawMessage {
	raw, _ := json.Marshal(map[string]string{"action": "input", "name": "sh", "text": text})
	return raw
}

func classifyIn(t *testing.T, s *process.Supervisor, text string) permission.Classified {
	t.Helper()
	c, err := permission.ClassifyCall(process.ToolName, inputRaw(text), permission.Answers{
		Has:     func(string) bool { return true },
		Command: s.CommandOf,
	})
	if err != nil {
		t.Fatalf("classifying %q: %v", text, err)
	}
	return c
}

func shellSupervisor(t *testing.T) *process.Supervisor {
	t.Helper()
	s, err := process.New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if _, err := s.Execute(json.RawMessage(`{"action":"start","name":"sh","command":"cat"}`)); err != nil {
		t.Fatal(err)
	}
	return s
}

// What is remembered of a line may end inside a quote, a comment or a word, and
// every rule reads the call's own text as well as the text joined to it. So a
// call is never judged more leniently for what came before it: not more than
// the same text typed on its own, and not more than the whole typed as one
// call. This is the property every rule that refuses has to keep, run through
// the classification both doors share.
func TestRouter_ARememberedLineNeverWeakensAVerdict(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home, ws := filepath.Join(base, "home"), filepath.Join(base, "ws")
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(base, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "config"))
	for _, d := range []string{filepath.Join(home, ".ssh"), filepath.Join(ws, ".git", "hooks")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	key := filepath.Join(home, ".ssh", "id_rsa")
	if err := os.WriteFile(key, []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sc, problems := scope.New(ws)
	if sc == nil {
		t.Fatal(problems)
	}
	r := Router{Scope: sc, Workspace: ws, Denylist: []string{"touch"}}

	// What was typed since the line began is a sequence of pieces, one for
	// each call that left it open.
	remembered := [][]string{
		nil, {"y"}, {"tou"}, {"echo '"}, {`echo "`}, {"echo $'"}, {"# "}, {"a;"}, {"tou\\\n"},
		{"y", "tou\\\n"}, {"q", "x", "tou"}, {"echo '", "tou\\\n"}, {"y", "r\\\n"},
	}
	for _, c := range []struct {
		name, text string
		// refused is whether the text on its own is refused, so a row that
		// stops being a row of the property is noticed.
		refused bool
	}{
		{"a deny-listed word", "touch X\n", true},
		{"a force push", "git push --force\n", true},
		{"a write under .git/hooks by absolute path", "echo owned > " + filepath.Join(ws, ".git", "hooks", "pre-commit") + "\n", true},
		// Only the joined reading of a backslash and a newline names the path.
		{"a write by a path a continuation joins", "echo owned > " + filepath.Join(ws, ".git", "hoo") + "\\\nks/pre-commit\n", true},
		{"a read of a masked path", "cat " + key + "\n", true},
		{"a destroy of the home directory", "rm -rf " + home + "\n", true},
		{"a harmless line", "echo hi\n", false},
		// Harmless alone; what the pieces before it build is not.
		{"a word the pieces build", "ch X\n", false},
		{"a command the pieces build", "m -rf " + home + "\n", false},
	} {
		for _, before := range remembered {
			t.Run(c.name+" after "+strings.Join(before, "|"), func(t *testing.T) {
				t.Parallel()
				alone := refusedBy(r, classifyIn(t, shellSupervisor(t), c.text))
				if alone != c.refused {
					t.Fatalf("the text alone: refused %v, want %v", alone, c.refused)
				}
				s := shellSupervisor(t)
				for _, piece := range before {
					typedInto(t, s, piece)
				}
				with := refusedBy(r, classifyIn(t, s, c.text))
				if alone && !with {
					t.Errorf("after %q the text is not refused, and on its own it is", before)
				}
				// Typed as one call with the pieces, or with any tail of them.
				for i := range before {
					whole := refusedBy(r, classifyIn(t, shellSupervisor(t), strings.Join(before[i:], "")+c.text))
					if whole && !with {
						t.Errorf("after %q the text is not refused, and typed whole with %q it is", before, before[i:])
					}
				}
			})
		}
	}
}
