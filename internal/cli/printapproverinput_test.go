package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/approval"
	"github.com/rfizzle/shhh/internal/logs"
)

func processInputCall(name, text string) llm.ToolCall {
	args, _ := json.Marshal(map[string]string{"action": "input", "name": name, "text": text})
	return llm.ToolCall{ID: "c2", Name: "process", Arguments: string(args)}
}

// A refusal of typed text leaves nothing of the text in the shared log: not
// when the run has no flag for it, not when the deny list names it, not when
// the safety table does.
func TestHeadlessApprover_ARefusedInputIsNotWrittenToTheLog(t *testing.T) {
	sup := newTestProcessSupervisor(t)
	started := headlessApprover(context.Background(), headlessApproval{opts: printOpts{yes: true}, run: fakeRun(&[]string{}), procSup: sup})
	started(processStartCall("sh", "cat"))
	for name, r := range map[string]headlessApproval{
		"no flag":        {},
		"the deny list":  {opts: printOpts{yes: true}, rules: approval.Router{Denylist: []string{"hunter2"}}},
		"a flagged line": {opts: printOpts{yes: true}},
	} {
		text := "hunter2\n"
		if name == "a flagged line" {
			text = "hunter2; git push --force\n"
		}
		path := filepath.Join(t.TempDir(), "shhh.log")
		logs.To(path)
		r.run, r.procSup = fakeRun(&[]string{}), sup
		got := headlessApprover(context.Background(), r)(processInputCall("sh", text))
		logs.To("")
		written, _ := os.ReadFile(path)
		if !strings.HasPrefix(got, "error:") || !strings.Contains(string(written), "call refused") {
			t.Fatalf("%s: not refused and logged: %q\n%s", name, got, written)
		}
		if strings.Contains(string(written), "hunter2") {
			t.Errorf("%s: the log line carries the typed text:\n%s", name, written)
		}
	}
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
	for _, text := range []string{"echo hi\rtouch DENIED-2\n", "echo hi\r\ntouch DENIED-2\n", "\rtouch DENIED-2\n"} {
		if got := input(denied, text); !strings.Contains(got, "on the deny list") {
			t.Errorf("a carriage return ends a line to a terminal, so the deny list reads %q: %q", text, got)
		}
	}
	for _, text := range []string{"toux\x7fch X\n", "toux\x08ch X\n", "zzz\x15touch X\n", "\x16touch X\n", "to\x00uch X\n", "\x00touch X\n", "\x03", "tou\tX\n", "ls\tfoo\n"} {
		for _, r := range []headlessApproval{{opts: printOpts{yes: true}}, {opts: printOpts{yes: true, disposable: true}}} {
			if got := input(r, text); !strings.HasPrefix(got, "error: process input denied (") || !strings.Contains(got, "control characters") {
				t.Errorf("%q under --yes (disposable %v): %q", text, r.opts.disposable, got)
			}
		}
	}
	if got := input(denied, "tou\\\nch X\n"); !strings.Contains(got, "on the deny list") {
		t.Errorf("a backslash and a newline join, so the deny list reads touch: %q", got)
	}
	for _, text := range []string{"# c\\\ntouch X\n", "echo 'a\\\n' ; touch X\n"} {
		if got := input(denied, text); !strings.Contains(got, "on the deny list") {
			t.Errorf("the rules read the lines as typed and joined: %q: %q", text, got)
		}
	}
	if got := input(headlessApproval{opts: printOpts{yes: true}}, "echo a \\\nb\n"); !strings.Contains(got, "wrote") {
		t.Errorf("a harmless continued line is written: %q", got)
	}
	if got := input(headlessApproval{opts: printOpts{yes: true}}, "rm -rf /tmp/x\n"); !strings.HasPrefix(got, "error: process input denied (") {
		t.Errorf("a flagged typed line is refused in the input admission's words: %q", got)
	}
}
