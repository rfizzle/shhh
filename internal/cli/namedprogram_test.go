package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/rfizzle/shhh/internal/observe"
	"github.com/rfizzle/shhh/internal/permission"
)

// A git that would start a diff driver the untrusted checkout's own
// configuration names is refused at every door — before the mode, the flags,
// the allowlist and the classifier — with the sentence that tells the model
// the spelling that starts nothing; that spelling is answered as it always
// was.
// See docs/capabilities/approvals-and-safety.md#the-inspection-list-is-read-only-invocations.
func TestNamedProgram_ADriverAnUntrustedCheckoutNamesIsRefusedAtEveryDoor(t *testing.T) {
	f := newMaskedFixture(t)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	if out, err := exec.Command("git", "init", "-q", f.ws).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	config, err := os.OpenFile(filepath.Join(f.ws, ".git", "config"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := config.WriteString("[diff \"t\"]\n\ttextconv = /nonexistent/mk\n"); err != nil {
		t.Fatal(err)
	}
	if err := config.Close(); err != nil {
		t.Fatal(err)
	}
	want := permission.NamedProgramResult("diff.t.textconv")
	for door, answer := range maskedDoors(t, f) {
		t.Run(door, func(t *testing.T) {
			for _, line := range []string{"git diff", "git log -p", "git blame a"} {
				got := answer(execCall(line))
				if got.ran || !got.refused || got.code != observe.ReasonSafety || got.result != want {
					t.Errorf("%q: ran=%v refused=%v code=%q, told %q", line, got.ran, got.refused, got.code, got.result)
				}
			}
			if got := answer(execCall("git diff --no-textconv --no-ext-diff")); got.result == want {
				t.Errorf("the spelling that starts nothing was refused by the rule")
			}
		})
	}
}
