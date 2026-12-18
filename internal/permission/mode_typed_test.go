package permission

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/logs"
)

// Every reading of typed text is read on its own, so a word only a later
// reading shows is refused, and a risk only a later reading holds flags the
// call; a call no reading of which says anything is let through.
func TestAction_EveryReadingOfTypedTextIsRead(t *testing.T) {
	typed := func(first string, also ...string) Action {
		return Action{Kind: ActionCommand, Command: first, Also: also, Typed: true}
	}
	if got := typed("echo '", "touch X\n").Readings(); len(got) != 2 || got[1] != "touch X\n" {
		t.Fatalf("readings: %q", got)
	}
	if got := (Action{Kind: ActionCommand}).Readings(); got != nil {
		t.Fatalf("an action with no command has readings: %q", got)
	}
	if _, ok := RuleRefusal([]string{"touch"}, typed("echo '", "touch X\n")); !ok {
		t.Error("the deny list did not read the later reading")
	}
	if _, ok := RuleRefusal([]string{"touch"}, typed("echo '", "echo hi\n")); ok {
		t.Error("the deny list refused a call no reading of which names it")
	}
	for _, c := range []struct {
		name string
		text []string
		want bool
	}{
		{"nothing risky", []string{"echo '", "echo hi\n"}, false},
		{"a risk in the later reading", []string{"echo '", "git push --force\n"}, true},
	} {
		if got := UnattendedReadingsSafety(c.text, false); (len(got.Risks) > 0) != c.want {
			t.Errorf("%s: unattended safety %+v, want refused %v", c.name, got, c.want)
		}
	}
}

// Text typed into a running program is read as a line by every rule that
// refuses, and answers to no standing rule that allows: a rule written about a
// program's own command line says nothing about text in whatever language the
// running program speaks. Only the blanket grant, the classifier and a person
// answer it.
func TestModePolicy_ATypedLineTakesNoStandingAllow(t *testing.T) {
	typed := func(line string) Action {
		return Action{Kind: ActionCommand, Command: line, Typed: true}
	}
	tests := []struct {
		name   string
		policy ModePolicy
		action Action
		want   Decision
		reason string
	}{
		{"the deny list reads it", ModePolicy{CommandDenylist: []string{"touch"}, AllowCommands: true}, typed("touch DENIED-1\n"), Deny, DenyReasonDenylist},
		{"the deny list reads the second line", ModePolicy{CommandDenylist: []string{"touch"}}, typed("echo hi\ntouch DENIED-1\n"), Deny, DenyReasonDenylist},
		{"the allowlist does not answer it", ModePolicy{CommandAllowlist: []string{"ls"}}, typed("ls"), Ask, ""},
		{"a turn grant does not answer it", ModePolicy{TurnGrants: Grants{Commands: []string{"ls"}}}, typed("ls"), Ask, ""},
		{"an exact grant does not answer it", ModePolicy{ExactCommands: []string{"ls"}}, typed("ls"), Ask, ""},
		{"a turn exact grant does not answer it", ModePolicy{TurnGrants: Grants{ExactCommands: []string{"ls"}}}, typed("ls"), Ask, ""},
		{"the inspection list does not answer it", ModePolicy{Mode: ModeAuto}, typed("ls"), Ask, ""},
		{"read-only mode denies it", ModePolicy{Mode: ModeReadOnly}, typed("ls"), Deny, "read-only mode"},
		{"plan mode denies it", ModePolicy{Mode: ModePlan}, typed("ls"), Deny, "plan mode"},
		{"the blanket grant answers it", ModePolicy{AllowCommands: true}, typed("ls\n"), Allow, "session policy"},
		{"a flagged line asks", ModePolicy{AllowCommands: true}, Action{Kind: ActionCommand, Command: "rm -rf /", Typed: true, SafetyFlagged: true}, Ask, ""},
		{"the same line as a command is answered", ModePolicy{CommandAllowlist: []string{"make"}}, Action{Kind: ActionCommand, Command: "make"}, Allow, "allowlist"},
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

// The log is shared between sessions and outlives them, and what it keeps of a
// refusal is the program a command names. Typed text names no program: it is
// whatever the model wrote, a passphrase included, so none of it is written.
func TestDecide_ARefusedTypedLineIsNotWrittenToTheLog(t *testing.T) {
	for name, p := range map[string]ModePolicy{
		"read-only mode": {Mode: ModeReadOnly},
		"plan mode":      {Mode: ModePlan},
		"the deny list":  {CommandDenylist: []string{"hunter2"}, AllowCommands: true},
	} {
		path := filepath.Join(t.TempDir(), "shhh.log")
		logs.To(path)
		d, _ := p.Decide(Action{Kind: ActionCommand, Command: "hunter2\n", Typed: true})
		logs.To("")
		written, err := os.ReadFile(path)
		if d != Deny || err != nil {
			t.Fatalf("%s: decision %v, log error %v", name, d, err)
		}
		if !strings.Contains(string(written), "call refused") || strings.Contains(string(written), "hunter2") {
			t.Errorf("%s: the log line carries the typed text or is missing:\n%s", name, written)
		}
	}
}

// The rule a refusal is filed under can carry a path the text named: the
// destroy rule's reason is its name and then the target, and the scope rule's
// ends with why. For typed text the log keeps the rule's name alone.
func TestDecide_ARefusedTypedLineLogsNoPathInItsRule(t *testing.T) {
	for name, a := range map[string]Action{
		"the destroy rule": {Kind: ActionCommand, Typed: true, Command: "x\n", Irreplaceable: "/home/u/secret-dir — your files"},
		"the scope rule":   {Kind: ActionCommand, Typed: true, Command: "x\n", ScopeRefused: true, ScopeReason: "/home/u/secret-dir is a credential store"},
	} {
		path := filepath.Join(t.TempDir(), "shhh.log")
		logs.To(path)
		d, _ := ModePolicy{AllowCommands: true}.Decide(a)
		logs.To("")
		written, _ := os.ReadFile(path)
		if d != Deny || !strings.Contains(string(written), "call refused") {
			t.Fatalf("%s: decision %v, log %s", name, d, written)
		}
		if strings.Contains(string(written), "secret-dir") {
			t.Errorf("%s: the log carries a path taken from the typed text:\n%s", name, written)
		}
	}
}

func TestAction_AllowLineIsEmptyForATypedLine(t *testing.T) {
	if got := (Action{Kind: ActionCommand, Command: "ls"}).AllowLine(); got != "ls" {
		t.Errorf("a command's allow line = %q", got)
	}
	if got := (Action{Kind: ActionCommand, Command: "ls", Typed: true}).AllowLine(); got != "" {
		t.Errorf("a typed line's allow line = %q, want none", got)
	}
}
