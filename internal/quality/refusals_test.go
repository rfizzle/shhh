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
	r := &Runner{Refusals: func(argv []string) string {
		asked = argv
		return "shhh: the network refused proxy.golang.org"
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
