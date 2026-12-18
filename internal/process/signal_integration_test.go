//go:build integration && !windows

package process

import (
	"strings"
	"testing"
	"time"

	"github.com/rfizzle/shhh/internal/sandbox"
)

// The claim, put to the real mechanism: under bubblewrap an interrupt would
// end the wrapper and the program with it, so it is refused and the program
// is left running, and a terminate still ends it. It skips only where no
// mechanism exists; where one does, a wrong answer fails.
func TestSignal_AnInterruptUnderTheRealWrapIsRefusedAndTheProcessLives(t *testing.T) {
	avail := sandbox.Detect()
	if !avail.OK {
		t.Skipf("no containment mechanism here: %s", avail.Detail)
	}
	s := newTestSupervisor(t, nil)
	s.SetContainment(Containment{
		Mechanism:            avail.Mechanism,
		InterruptEndsWrapper: avail.InterruptEndsWrapper(),
		Wrap: func(dir string, argv, env []string) ([]string, []string, error) {
			p := sandbox.Policy{Workspace: s.root, Cwd: dir}.WithEnv(env)
			wrapped, err := sandbox.WrapArgv(avail, p, argv)
			return wrapped, nil, err
		},
	})
	execute(t, s, startCallJSON("loop", `trap "echo got-int" INT; echo ready; while :; do sleep 0.1; done`, false))
	waitFor(t, "ready", func() bool {
		return strings.Contains(execute(t, s, `{"action":"read","name":"loop"}`), "ready")
	})
	if !avail.InterruptEndsWrapper() {
		// A mechanism that runs the program in place: the interrupt works.
		execute(t, s, signalCall("loop", "interrupt"))
		waitFor(t, "the handler to run", func() bool {
			return strings.Contains(execute(t, s, `{"action":"read","name":"loop"}`), "got-int")
		})
		return
	}
	err := executeErr(t, s, signalCall("loop", "interrupt"))
	if err == nil || !strings.Contains(err.Error(), "interrupt is not available under the bwrap mechanism") {
		t.Fatalf("error = %v", err)
	}
	// Past the wrapper's death and --die-with-parent's reach.
	time.Sleep(3 * time.Second)
	if !running(t, s, "loop") {
		t.Fatal("a refused interrupt must leave the process running")
	}
	execute(t, s, signalCall("loop", "terminate"))
	waitFor(t, "the process to exit", func() bool { return !running(t, s, "loop") })
}
