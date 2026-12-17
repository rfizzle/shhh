package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/evidence"
	"github.com/rfizzle/shhh/internal/quality"
	"github.com/rfizzle/shhh/internal/sandbox"
	"github.com/rfizzle/shhh/internal/subagent/worktree"
	"github.com/rfizzle/shhh/internal/trust"
)

// writableAt reports whether argv grants write access to dir itself.
func writableAt(argv []string, dir string) bool {
	// The wrap binds the resolved spelling, which under a linked temp root
	// (macOS's /var) is not the one the test holds; either names the directory.
	spellings := []string{dir}
	if real, err := filepath.EvalSymlinks(dir); err == nil && real != dir {
		spellings = append(spellings, real)
	}
	for i := 0; i+2 < len(argv); i++ {
		if argv[i] == "--bind" && slices.Contains(spellings, argv[i+1]) && argv[i+2] == argv[i+1] {
			return true
		}
	}
	return false
}

// A backlog run's checks run code the run just wrote, so every runner it
// builds is contained like a session's gate: the driver's, each lane's in the
// lane's own copy (never the checkout), and the checkpoint's.
func TestTodoRun_EveryRunnersChecksAreContained(t *testing.T) {
	// The proxy's socket lives under the data directory, and a unix socket's
	// path is capped at 104 bytes on macOS: the package's directory under a
	// long temp root is past it, so the data directory is a short one.
	short, err := os.MkdirTemp("/tmp", "s")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(short) })
	t.Setenv("XDG_DATA_HOME", short)
	root, _ := flakyCheckout(t)
	withProjectTrust(t, trustedAsItStands(root))
	d, err := newTodoDriver(&bytes.Buffer{}, root, config.Config{}, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.close)
	d.checkpointEvery = 1
	wt, err := worktree.NewWorktree(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(wt.Remove)

	// A host with no mechanism runs them as it always did.
	d.hold = nil
	if lane := d.laneDriver(&todoLane{slug: "a-lane", wt: wt}); lane.gate.Wrap != nil || d.checkpointPlan().runner.Wrap != nil {
		t.Fatal("with no mechanism a check runs as it did")
	}

	if err := d.holdChecks(config.Config{}, sandbox.Availability{OK: true, Mechanism: "bwrap"}); err != nil {
		t.Fatal(err)
	}
	lane := d.laneDriver(&todoLane{slug: "a-lane", wt: wt})
	for name, c := range map[string]struct {
		r   *quality.Runner
		dir string
	}{
		"the driver's":     {d.gate, root},
		"a lane's":         {lane.gate, wt.Root()},
		"the checkpoint's": {d.checkpointPlan().runner, root},
	} {
		if c.r.Wrap == nil || c.r.Refusals == nil || c.r.Mechanism != "bwrap" {
			t.Errorf("%s checks are not contained: %+v", name, c.r)
			continue
		}
		argv, err := c.r.Wrap([]string{"true"}, true)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if !writableAt(argv, c.dir) {
			t.Errorf("%s checks are not contained to %s:\n%s", name, c.dir, strings.Join(argv, " "))
		}
		if c.dir != root && writableAt(argv, root) {
			t.Errorf("%s checks can write the checkout:\n%s", name, strings.Join(argv, " "))
		}
		if argv[len(argv)-1] != "true" {
			t.Errorf("%s: the check is not the contained command: %v", name, argv)
		}
	}
}

// A setting the sandbox cannot read, on a host that has a mechanism, is an
// error and never a runner that runs its checks bare.
func TestTodoRun_ABadSandboxSettingIsAnErrorNotABareRunner(t *testing.T) {
	d := &todoDriver{gate: &quality.Runner{}}
	cfg := config.Config{Sandbox: config.SandboxConfig{Profile: "no-such-profile"}}
	if err := d.holdChecks(cfg, sandbox.Availability{OK: true, Mechanism: "bwrap"}); err == nil || d.hold != nil || d.gate.Wrap != nil {
		t.Fatalf("err %v, hold set %v, wrap set %v: want an error and nothing held", err, d.hold != nil, d.gate.Wrap != nil)
	}
}

func TestQualityGate_ABadSandboxSettingOpensNoGate(t *testing.T) {
	if !sandbox.Detect().OK {
		t.Skip("no containment mechanism on this host")
	}
	store, err := evidence.Open(filepath.Join(t.TempDir(), "evidence"), evidence.NewSessionID())
	if err != nil {
		t.Fatal(err)
	}
	withProjectTrust(t, trust.Trust{Root: "/repo", Granted: true})
	cfg := config.Config{Sandbox: config.SandboxConfig{Profile: "no-such-profile"}}
	if gate := openQualityGate(cfg, evidence.NewReducer(store), nil, false); gate != nil {
		t.Fatal("a gate that cannot be contained was opened")
	}
}
