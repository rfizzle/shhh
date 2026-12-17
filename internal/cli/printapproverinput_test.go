package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/approval"
)

func processInputCall(name, text string) llm.ToolCall {
	args, _ := json.Marshal(map[string]string{"action": "input", "name": name, "text": text})
	return llm.ToolCall{ID: "c2", Name: "process", Arguments: string(args)}
}

// An unattended run refuses what it cannot prove: text typed into a running
// process is refused by default and by the allowlist's silence, refused by
// the deny list under --yes, and written only where the blanket flag says so.
func TestHeadlessApprover_InputIsRefusedByDefaultAndByTheDenyList(t *testing.T) {
	sup := newTestProcessSupervisor(t)
	started := headlessApprover(context.Background(), headlessApproval{opts: printOpts{yes: true}, run: fakeRun(&[]string{}), procSup: sup})
	if got := started(processStartCall("sh", "cat")); !strings.Contains(got, "process sh:") {
		t.Fatalf("the process did not start: %q", got)
	}

	input := func(r headlessApproval, text string) string {
		r.run, r.procSup = fakeRun(&[]string{}), sup
		return headlessApprover(context.Background(), r)(processInputCall("sh", text))
	}

	const refusal = "error: process input not approved: headless mode denies input to a running process by default (run with --yes)"
	if got := input(headlessApproval{}, "hello\n"); got != refusal {
		t.Errorf("by default: %q, want %q", got, refusal)
	}
	if got := input(headlessApproval{allowlist: []string{"hello", "cat"}}, "hello"); got != refusal {
		t.Errorf("an allowlist must not answer typed input: %q", got)
	}
	if got := input(headlessApproval{opts: printOpts{yes: true}}, "hello\n"); !strings.Contains(got, "wrote 6 bytes to sh stdin") {
		t.Errorf("--yes answers typed input as it answers every command: %q", got)
	}
	denied := headlessApproval{opts: printOpts{yes: true}, rules: approval.Router{Denylist: []string{"touch"}}}
	if got := input(denied, "touch DENIED-1\n"); !strings.Contains(got, "on the deny list") {
		t.Errorf("the deny list must refuse typed input under --yes: %q", got)
	}
	if got := input(headlessApproval{opts: printOpts{yes: true}}, "rm -rf /tmp/x\n"); !strings.HasPrefix(got, "error: process input denied (") {
		t.Errorf("a flagged typed line is refused in the input admission's words: %q", got)
	}
}
