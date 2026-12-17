package permission

import "testing"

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

func TestAction_AllowLineIsEmptyForATypedLine(t *testing.T) {
	if got := (Action{Kind: ActionCommand, Command: "ls"}).AllowLine(); got != "ls" {
		t.Errorf("a command's allow line = %q", got)
	}
	if got := (Action{Kind: ActionCommand, Command: "ls", Typed: true}).AllowLine(); got != "" {
		t.Errorf("a typed line's allow line = %q, want none", got)
	}
}
