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

func processStartWithEnv(name, command string, env map[string]string) llm.ToolCall {
	args, _ := json.Marshal(map[string]any{"action": "start", "name": name, "command": command, "env": env})
	return llm.ToolCall{ID: "c3", Name: "process", Arguments: string(args)}
}

// An unattended run answers a start that sets an environment as the shell
// would be asked it: an allowlist entry for the command alone does not answer
// it, one that spells the pairs does, and --yes answers it as it answers every
// command. A variable that loads code is refused with its name, and a refusal
// leaves no value in the shared log.
func TestHeadlessApprover_AStartWithAnEnvironment(t *testing.T) {
	sup := newTestProcessSupervisor(t)
	start := func(r headlessApproval, name string, env map[string]string) string {
		r.run, r.procSup = fakeRun(&[]string{}), sup
		return headlessApprover(context.Background(), r)(processStartWithEnv(name, "true", env))
	}
	env := map[string]string{"API_TOKEN": "hunter2"}

	if got := start(headlessApproval{allowlist: []string{"true"}}, "a", env); !strings.HasPrefix(got, "error:") {
		t.Errorf("an entry for the command alone answered a start with an environment: %q", got)
	}
	if got := start(headlessApproval{allowlist: []string{"true"}}, "b", nil); !strings.Contains(got, "process b:") {
		t.Errorf("the entry must still answer the start without one: %q", got)
	}
	if got := start(headlessApproval{allowlist: []string{"API_TOKEN=hunter2 true"}}, "c", env); !strings.Contains(got, "process c:") {
		t.Errorf("an entry spelling the pairs must answer: %q", got)
	}
	if got := start(headlessApproval{opts: printOpts{yes: true}}, "d", env); !strings.Contains(got, "process d:") {
		t.Errorf("--yes answers it as it answers every command: %q", got)
	}
	got := start(headlessApproval{opts: printOpts{yes: true}}, "e", map[string]string{"LD_PRELOAD": "/tmp/x.so"})
	if !strings.HasPrefix(got, "error:") || !strings.Contains(got, "LD_PRELOAD") {
		t.Errorf("a loader variable must be refused by name even under --yes: %q", got)
	}

	for name, r := range map[string]headlessApproval{
		"the deny list": {opts: printOpts{yes: true}, rules: approval.Router{Denylist: []string{"true"}}},
		"no flag":       {},
	} {
		path := filepath.Join(t.TempDir(), "shhh.log")
		logs.To(path)
		out := start(r, "f", env)
		logs.To("")
		written, _ := os.ReadFile(path)
		if !strings.HasPrefix(out, "error:") || !strings.Contains(string(written), "call refused") {
			t.Fatalf("%s: not refused and logged: %q\n%s", name, out, written)
		}
		if strings.Contains(string(written), "hunter2") || strings.Contains(string(written), "API_TOKEN") {
			t.Errorf("%s: the log carries the environment:\n%s", name, written)
		}
	}
}
