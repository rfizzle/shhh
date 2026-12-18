package permission

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/logs"
	"github.com/rfizzle/shhh/internal/process"
)

// A start that sets an environment is a different act from the same command
// without one, so a standing rule written about the command alone does not
// answer it: an entry matches only where it spells the pairs, as the person
// would type them at a shell. The rules that refuse read the bare command, and
// the blanket grant answers as it answers every command.
func TestModePolicy_AStartWithAnEnvironmentIsNotAnsweredByARuleWrittenWithoutIt(t *testing.T) {
	start := func(command string, env ...string) Action {
		return Action{Kind: ActionCommand, Command: command, Env: env}
	}
	tests := []struct {
		name   string
		policy ModePolicy
		action Action
		want   Decision
		reason string
	}{
		{"an allowlist entry for the command does not answer it", ModePolicy{CommandAllowlist: []string{"npm run dev"}}, start("npm run dev", "PORT=3001"), Ask, ""},
		{"an entry that spells the pairs answers it", ModePolicy{CommandAllowlist: []string{"PORT=3001 npm run dev"}}, start("npm run dev", "PORT=3001"), Allow, "allowlist"},
		{"an entry that spells other pairs does not", ModePolicy{CommandAllowlist: []string{"PORT=3002 npm run dev"}}, start("npm run dev", "PORT=3001"), Ask, ""},
		{"an entry for the command still answers a start without pairs", ModePolicy{CommandAllowlist: []string{"npm run dev"}}, start("npm run dev"), Allow, "allowlist"},
		{"an exact grant for the command does not answer it", ModePolicy{ExactCommands: []string{"npm run dev"}}, start("npm run dev", "PORT=3001"), Ask, ""},
		{"a turn grant for the command does not answer it", ModePolicy{TurnGrants: Grants{Commands: []string{"npm"}}}, start("npm run dev", "PORT=3001"), Ask, ""},
		{"the inspection list does not answer it", ModePolicy{Mode: ModeAuto}, start("ls", "PORT=3001"), Ask, ""},
		{"the blanket grant answers it", ModePolicy{AllowCommands: true}, start("npm run dev", "PORT=3001"), Allow, "session policy"},
		{"the deny list reads the bare command", ModePolicy{CommandDenylist: []string{"npm"}, AllowCommands: true}, start("npm run dev", "PORT=3001"), Deny, DenyReasonDenylist},
		{"a value that needs quotes is spelled quoted", ModePolicy{CommandAllowlist: []string{"MSG='a b' echo"}}, start("echo", "MSG=a b"), Allow, "allowlist"},
		{"a value with a plain space still matches its entry", ModePolicy{CommandAllowlist: []string{"MSG='a b' echo"}}, start("echo", "MSG=a b"), Allow, "allowlist"},
		{"a tab is not the space the entry spelled", ModePolicy{CommandAllowlist: []string{"MSG='a b' echo"}}, start("echo", "MSG=a\tb"), Ask, ""},
		{"a carriage return is not the space the entry spelled", ModePolicy{CommandAllowlist: []string{"MSG='a b' echo"}}, start("echo", "MSG=a\rb"), Ask, ""},
		{"a no-break space is not the space the entry spelled", ModePolicy{CommandAllowlist: []string{"MSG='a b' echo"}}, start("echo", "MSG=a\u00a0b"), Ask, ""},
		{"a control character is never an allowlist match", ModePolicy{CommandAllowlist: []string{"MSG='a b' echo"}}, start("echo", "MSG=a\x1bb"), Ask, ""},
		{"a value with a newline is never an allowlist match", ModePolicy{CommandAllowlist: []string{"MSG='a\nb' echo"}}, start("echo", "MSG=a\nb"), Ask, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, reason := tt.policy.Decide(tt.action)
			if got != tt.want || reason != tt.reason {
				t.Errorf("Decide = %v %q, want %v %q", got, reason, tt.want, tt.reason)
			}
		})
	}
}

func TestAllowLine_QuotesTheShellsWay(t *testing.T) {
	tests := []struct {
		env  []string
		want string
	}{
		{nil, "npm run dev"},
		{[]string{"PORT=3001"}, "PORT=3001 npm run dev"},
		{[]string{"A=1", "B=2"}, "A=1 B=2 npm run dev"},
		{[]string{"MSG=a b"}, "MSG='a b' npm run dev"},
		{[]string{"MSG=it's"}, `MSG='it'\''s' npm run dev`},
		{[]string{"E="}, "E='' npm run dev"},
		{[]string{"P=/a/b:c@d%e+f-g.h,"}, "P='/a/b:c@d%e+f-g.h,' npm run dev"},
		{[]string{"P=/a/b:c@d%e+f-g.h"}, "P=/a/b:c@d%e+f-g.h npm run dev"},
		{[]string{"V=$(id)"}, "V='$(id)' npm run dev"},
	}
	for _, tt := range tests {
		if got := (Action{Kind: ActionCommand, Command: "npm run dev", Env: tt.env}).AllowLine(); got != tt.want {
			t.Errorf("AllowLine(%v) = %q, want %q", tt.env, got, tt.want)
		}
	}
	// Typed text has no environment and no allow line.
	if got := (Action{Kind: ActionCommand, Command: "ls", Typed: true, Env: []string{"A=1"}}).AllowLine(); got != "" {
		t.Errorf("a typed line's allow line = %q", got)
	}
}

// The log keeps the program a refusal names and never a value: a token passed
// to a dev server is a secret, and the log is shared and outlives the session.
func TestDecide_ARefusedStartLogsNoEnvironment(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shhh.log")
	logs.To(path)
	d, _ := ModePolicy{CommandDenylist: []string{"npm"}}.Decide(Action{Kind: ActionCommand, Command: "npm run dev", Env: []string{"API_TOKEN=hunter2", "PORT=1"}})
	logs.To("")
	written, _ := os.ReadFile(path)
	if d != Deny || !strings.Contains(string(written), "call refused") || !strings.Contains(string(written), "npm") {
		t.Fatalf("decision %v, log %s", d, written)
	}
	for _, leak := range []string{"hunter2", "API_TOKEN", "PORT"} {
		if strings.Contains(string(written), leak) {
			t.Errorf("the log carries %q:\n%s", leak, written)
		}
	}
}

// A start's pairs ride the classification, and its command stays bare for the
// rules that refuse. What reads an inline assignment in the command itself is
// today the shell alone: the safety table has no row for it, which this pins.
func TestClassifyCall_AStartCarriesItsPairs(t *testing.T) {
	got, err := ClassifyCall(process.ToolName, json.RawMessage(`{"action":"start","name":"web","command":"npm run dev","env":{"PORT":"3001","NODE_ENV":"test"}}`), answersEvery)
	if err != nil {
		t.Fatal(err)
	}
	if got.Action.Command != "npm run dev" || strings.Join(got.Action.Env, "|") != "NODE_ENV=test|PORT=3001" || got.Action.Typed {
		t.Errorf("action = %+v", got.Action)
	}
	for _, command := range []string{"LD_PRELOAD=/tmp/x.so true", "env LD_PRELOAD=/tmp/x.so true", "NODE_OPTIONS=--require=/tmp/x.js node app.js"} {
		raw, _ := json.Marshal(map[string]any{"action": "start", "name": "x", "command": command})
		got, err := ClassifyCall(process.ToolName, raw, answersEvery)
		if err != nil || got.Action.SafetyFlagged || got.Action.Command != command || len(got.Action.Env) != 0 {
			t.Errorf("inline %q: err %v, action %+v; today nothing reads it", command, err, got.Action)
		}
	}
	if _, err := ClassifyCall(process.ToolName, json.RawMessage(`{"action":"start","name":"x","command":"true","env":{"LD_PRELOAD":"/x"}}`), answersEvery); err == nil || !strings.Contains(err.Error(), "LD_PRELOAD") {
		t.Errorf("a refused name is the call's error, got %v", err)
	}
}
