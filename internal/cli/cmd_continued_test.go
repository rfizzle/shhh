package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/observe"
	"github.com/rfizzle/shhh/internal/ui"
)

// stdinOf replaces standard input with text for the length of the test.
func stdinOf(t *testing.T, text string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(text); err != nil {
		t.Fatal(err)
	}
	w.Close()
	was := os.Stdin
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = was; r.Close() })
}

// The command a one-shot run hands a shell is joined by the shell where a
// backslash ends a line, so the deny list, the destroy rule and the safety
// prompt judge it as joined as well as as written.
func TestOneShot_AContinuedCommandIsJudgedAsTheShellReadsIt(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	run := func(command string) *oneShotRun {
		return &oneShotRun{
			cfg:     config.Config{Behavior: config.BehaviorConfig{CommandDenylist: []string{"touch"}}},
			outcome: observe.TurnDone,
		}
	}
	for _, c := range []struct{ name, written, joined string }{
		{"a deny-listed word", "tou\\\nch X", "touch X"},
		{"the home directory", "r\\\nm -rf " + home, "rm -rf " + home},
	} {
		result := ui.GenerateResult{Action: ui.ActionRun, Command: c.written}
		if !run(c.joined).refused(ui.GenerateResult{Action: ui.ActionRun, Command: c.joined}) {
			t.Fatalf("on its own %q is not refused", c.joined)
		}
		if !run(c.written).refused(result) {
			t.Errorf("%s: %q is not refused", c.name, c.written)
		}
	}
	// A force push is prompted as the plain form is; the prompt is answered no,
	// so a command that is asked about does not go ahead.
	for _, command := range []string{"git push --force", "git push --for\\\nce"} {
		stdinOf(t, "n\n")
		if run(command).confirmed(ui.GenerateResult{Action: ui.ActionRun, Command: command}) {
			t.Errorf("%q was not asked about", command)
		}
	}
	// A harmless command, continued or not, is neither refused nor asked about.
	for _, command := range []string{"echo 'a\\\nb'", "echo a \\\nb", "ls"} {
		stdinOf(t, "n\n")
		r := run(command)
		if r.refused(ui.GenerateResult{Action: ui.ActionRun, Command: command}) ||
			!r.confirmed(ui.GenerateResult{Action: ui.ActionRun, Command: command}) {
			t.Errorf("%q was refused or asked about", command)
		}
	}
}
