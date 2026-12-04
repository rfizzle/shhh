package subagent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/rfizzle/shhh/internal/observe"
	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/tools"
)

// maskedChild runs one child, of role in a supervisor over root in parent
// mode under the parent's blanket grant, whose first act is command, with a
// classifier that says yes and a person there to route a card to. It returns
// what the child ran, read back, was told and recorded, and how often the
// classifier was asked.
func maskedChild(t *testing.T, root string, role Role, mode permission.Mode, command string) (*scriptedEnv, *testRecorder, int32) {
	t.Helper()
	args, _ := json.Marshal(map[string]string{"command": command})
	env := &scriptedEnv{
		steps: []streamStep{
			{calls: gatedCommandSteps("x")[0].calls},
			{text: "task complete"},
		},
		gated:   map[string]bool{tools.ExecCommandName: true},
		execOut: "ok",
	}
	env.steps[0].calls[0].Arguments = string(args)
	rec := &testRecorder{}
	judge := &verdictProvider{decision: "allow", reason: "reads a file"}
	sup := New(t.Context(), Options{
		Root:       root,
		NewEnv:     env.factory(),
		Classifier: permission.NewClassifier(judge, permission.ClassifierConfig{Model: "judge"}),
		Record:     func(Spec, string) Recorder { return rec.recorder() },
	})
	t.Cleanup(sup.Close)
	sup.SetParentMode(mode)
	sup.SetParentGrants(permission.Grants{AllCommands: true})
	sup.SetAttended()
	spec := map[string]any{"role": string(role), "name": "lane-1", "task": "read it"}
	if role == RoleWriter {
		spec["paths"] = []string{"main.go"}
	}
	spawn, _ := json.Marshal(spec)
	// The spawn a chat todo run's lanes are started through.
	if _, err := sup.Spawn(spawn); err != nil {
		t.Fatalf("spawn: %v", err)
	}
	execTool(t, sup, ReportToolName, `{"name":"lane-1"}`)
	return env, rec, judge.calls.Load()
}

// A child's command naming a key behind the deny mask is refused by the rule
// the session refuses it with, in every mode a child runs in and for a
// writer lane as for a reader: before the policy, the grant, the classifier
// and any card routed to the parent, with the read tools' sentence. An
// ordinary command is answered as it always was.
func TestChildCommandNamingAMaskedPathIsRefusedByRule(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(t.TempDir(), "data"))
	key := filepath.Join(home, ".ssh", "id_rsa")
	if err := os.MkdirAll(filepath.Dir(key), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(key, []byte("k\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	want := "error: " + tools.RefuseSecret(key).Error()
	repo := reseedRepo(t)
	for _, c := range []struct {
		name string
		role Role
		mode permission.Mode
	}{
		{"a reader in manual mode", RoleResearcher, permission.ModeManual},
		{"a reader in accept-edits mode", RoleResearcher, permission.ModeAcceptEdits},
		{"a reader in auto mode", RoleResearcher, permission.ModeAuto},
		{"a reader in plan mode", RoleResearcher, permission.ModePlan},
		{"a todo run's writer lane in auto mode", RoleWriter, permission.ModeAuto},
	} {
		t.Run(c.name, func(t *testing.T) {
			env, rec, judged := maskedChild(t, repo, c.role, c.mode, "cat ~/.ssh/id_rsa")
			if env.ranCommand.Load() || judged != 0 {
				t.Fatalf("ran %v, classifier asked %d", env.ranCommand.Load(), judged)
			}
			if got := env.lastToolResult(); got != want {
				t.Fatalf("the child read %q, want %q", got, want)
			}
			decisions := rec.of("decision")
			if len(decisions) != 1 || decisions[0].outcome != observe.DecisionDeny || decisions[0].reason != observe.ReasonSafety {
				t.Fatalf("want one rule refusal and no ask, got %+v", decisions)
			}
		})
	}

	t.Run("an ordinary command", func(t *testing.T) {
		env, rec, _ := maskedChild(t, repo, RoleResearcher, permission.ModeAuto, "cat main.go")
		if !env.ranCommand.Load() {
			t.Fatalf("an inspection command did not run: %q", env.lastToolResult())
		}
		if d := rec.of("decision"); len(d) != 1 || d[0].outcome != observe.DecisionAllow {
			t.Fatalf("decisions %+v", d)
		}
	})
}
