package quality

import (
	"context"
	"strings"
	"testing"
	"time"
)

// A check the containment refused a host says so under its own output, so a
// red gate is explained rather than a bare failure.
func TestACheckSaysWhatContainmentRefusedIt(t *testing.T) {
	var asked []string
	r := &Runner{Refusals: func(argv []string) (string, []string) {
		asked = argv
		return "shhh: the network refused proxy.golang.org", []string{"proxy.golang.org"}
	}}
	argv := []string{"sh", "-c", "echo 'go: 403 Forbidden'; exit 1"}
	cr := r.runCheck(context.Background(), t.TempDir(), "default", Check{Name: "test", Exe: "sh"}, argv, time.Minute)
	if cr.ExitCode != 1 || !strings.Contains(cr.Output, "go: 403 Forbidden\nshhh: the network refused proxy.golang.org") {
		t.Fatalf("the refusal must follow the check's output: %+v", cr)
	}
	if len(asked) != len(argv) || asked[2] != argv[2] {
		t.Fatalf("the refusal is asked of the argv that ran: %v", asked)
	}
}

// refusingRunner is a runner whose containment refuses proxy.golang.org to
// any check whose argv mentions "fetch".
func refusingRunner(t *testing.T, checks string) *Runner {
	t.Helper()
	ws := t.TempDir()
	writeConfig(t, ws, `{"suites": {"default": {"checks": [`+checks+`]}}}`)
	return &Runner{Workspace: ws, Refusals: func(argv []string) (string, []string) {
		if strings.Contains(strings.Join(argv, " "), "fetch") {
			return "shhh: the network refused proxy.golang.org", []string{"proxy.golang.org"}
		}
		return "", nil
	}}
}

const (
	fetchFails  = `{"name": "fetch", "exe": "sh", "args": ["-c", "echo fetch; exit 1"]}`
	fetchPasses = `{"name": "fetch", "exe": "sh", "args": ["-c", "echo fetch"]}`
	treeFails   = `{"name": "tree", "exe": "sh", "args": ["-c", "exit 1"]}`
)

// A check that was refused a host and failed is a gate that could not run,
// not a failing tree: the verdict is blocked and the result names the host.
func TestACheckRefusedAHostBlocksTheGateInsteadOfFailingIt(t *testing.T) {
	res := mustRun(t, refusingRunner(t, fetchFails), "default")
	if res.Verdict != VerdictBlocked {
		t.Fatalf("verdict = %s, want blocked: %+v", res.Verdict, res)
	}
	for _, want := range []string{"proxy.golang.org", `"fetch"`, "go mod download", "network"} {
		if !strings.Contains(res.Reason, want) {
			t.Errorf("reason %q lacks %q", res.Reason, want)
		}
	}
	if got := res.Format(res.Fingerprint); !strings.Contains(got, "the gate could not run: check") || !strings.Contains(got, "Blocked is never a pass.") {
		t.Errorf("the model reads:\n%s", got)
	}
}

// A check that failed on the tree in the same run keeps the verdict fail.
func TestARefusalBesideARealFailureStaysAFailure(t *testing.T) {
	res := mustRun(t, refusingRunner(t, fetchFails+","+treeFails), "default")
	if res.Verdict != VerdictFail {
		t.Fatalf("verdict = %s, want fail", res.Verdict)
	}
}

// A refusal that did not stop the check from passing changes nothing.
func TestARefusalThatDidNotStopTheCheckChangesNothing(t *testing.T) {
	res := mustRun(t, refusingRunner(t, fetchPasses), "default")
	if res.Verdict != VerdictPass {
		t.Fatalf("verdict = %s, want pass", res.Verdict)
	}
}
