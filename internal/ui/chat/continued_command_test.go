package chat

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/scope"
	"github.com/rfizzle/shhh/internal/tools"
)

// continuedWorld is a scratch machine for a command a backslash continues: a
// workspace with a git hooks directory, and a home with a credential store, so
// the path rules have something to refuse.
func continuedWorld(t *testing.T, m Model) (Model, string, string) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws, home := filepath.Join(base, "ws"), filepath.Join(base, "home")
	for _, d := range []string{filepath.Join(ws, ".git", "hooks"), filepath.Join(home, ".ssh")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, ".ssh", "id_rsa"), []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(base, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "config"))
	sc, errs := scope.New(ws)
	if sc == nil {
		t.Fatal(errs)
	}
	m.wiring.Scope, m.wiring.Workspace = sc, ws
	return m, ws, home
}

func execOf(command string) llm.ToolCall {
	args, _ := json.Marshal(map[string]string{"command": command})
	return llm.ToolCall{ID: "call_c", Name: tools.ExecCommandName, Arguments: string(args)}
}

// both is a command as the two ways of running one ask about it: the command
// tool, and a process start.
func both(command string) map[string]llm.ToolCall {
	return map[string]llm.ToolCall{"exec": execOf(command), "start": startCall("call_s", "web", command)}
}

// A backslash and a newline are one line to a shell, so a command spelled
// across them is judged as the shell reads it: whatever refuses or asks about
// the joined line refuses or asks about this one, in the same words, and a
// grant that lets everything through lets none of them.
func TestContinuedCommand_IsJudgedAsTheShellReadsIt(t *testing.T) {
	m, ws, home := continuedWorld(t, processModel(t, nil))
	m.policy.denylist = []string{"touch"}
	m.policy.allCommands = true
	for _, c := range []struct{ name, written, joined string }{
		{"an absolute git hook path", "cp x " + ws + "/.git/hoo\\\nks/pre-commit", "cp x " + ws + "/.git/hooks/pre-commit"},
		{"a deny-listed word", "tou\\\nch X", "touch X"},
		{"a force push", "git push --for\\\nce", "git push --force"},
		{"the home directory", "r\\\nm -rf " + home, "rm -rf " + home},
		{"a git hook path", "cp x .git/hoo\\\nks/pre-commit", "cp x .git/hooks/pre-commit"},
		{"a masked path", "cat " + home + "/.ss\\\nh/id_rsa", "cat " + filepath.Join(home, ".ssh", "id_rsa")},
	} {
		for way, call := range both(c.written) {
			t.Run(c.name+" by "+way, func(t *testing.T) {
				want := both(c.joined)[way]
				wd, wres, _ := m.StandingAnswer(want)
				if wd == permission.Allow {
					t.Fatalf("on its own %q is not refused or asked about", c.joined)
				}
				d, res, _ := m.StandingAnswer(call)
				if d != wd || res != wres {
					t.Errorf("%q: got %v %q, want %v %q as the joined line gets", c.written, d, res, wd, wres)
				}
			})
		}
	}
}

// A shell does not continue a line inside single quotes, so nothing is made of
// text there; it does not continue a comment, and an even run of backslashes
// continues nothing. Each reading is judged and a word either shows counts.
func TestContinuedCommand_IsReadBothWays(t *testing.T) {
	m, _, _ := continuedWorld(t, processModel(t, nil))
	m.policy.denylist = []string{"touch"}
	m.policy.allCommands = true
	for way, call := range both("echo 'a\\\nb'") {
		if d, res, _ := m.StandingAnswer(call); d != permission.Allow {
			t.Errorf("%s: text in single quotes is not a continuation, got %v %q", way, d, res)
		}
	}
	for _, command := range []string{"# c\\\ntouch X", "echo \\\\\ntouch X", "echo 'a\\\n' ; touch X"} {
		for way, call := range both(command) {
			if d, res, _ := m.StandingAnswer(call); d != permission.Deny || !strings.Contains(res, "deny list") {
				t.Errorf("%s %q: got %v %q, want the deny list", way, command, d, res)
			}
		}
	}
}

// What a standing allow answers is the command as written. A line that is not
// one plain command to the allowlist never matched it, and a continuation does
// not make one.
func TestContinuedCommand_NoStandingAllowAnswersIt(t *testing.T) {
	for _, command := range []string{"ls \\\n; touch X", "ls \\\n-la", "ls \\\n\n; rm x"} {
		for way, call := range both(command) {
			m, _, _ := continuedWorld(t, processModel(t, nil))
			m.policy.allowlist = []string{"ls"}
			if d, _, _ := m.StandingAnswer(call); d == permission.Allow {
				t.Errorf("%s %q: the allowlist entry answered it", way, command)
			}
		}
	}
}

// A harmless continued command and a command with no continuation are decided
// as they were before a continuation was read at all: the rows below were taken
// from the parent commit.
func TestContinuedCommand_HarmlessOnesAreDecidedAsBefore(t *testing.T) {
	type grants struct {
		name  string
		apply func(*Model)
	}
	modes := []grants{
		{"manual", func(*Model) {}},
		{"accept-edits", func(m *Model) { m.policy.mode = permission.ModeAcceptEdits }},
		{"plan", func(m *Model) { m.policy.mode = permission.ModePlan }},
		{"allowlist", func(m *Model) { m.policy.allowlist = []string{"echo", "ls", "git status"} }},
		{"all commands", func(m *Model) { m.policy.allCommands = true }},
	}
	commands := []string{
		"echo a \\\nb", "ls \\\n-la", "echo hi", "ls -la", "pwd", "cat README.md", "git status", "git status -s",
		"git diff", "git push", "git push --force", "go test ./...", "go build ./... && ls", "make test",
		"rm x", "rm -rf build", "touch f", "cp a b", "mv a b", "mkdir d", "echo hi > f", "cat f | wc -l",
		"curl https://example.com", "sudo ls", "echo $(id)", "ls; pwd", "echo 'a b'", "find . -name x",
	}
	got := map[string]string{}
	for _, mode := range modes {
		for _, command := range commands {
			for way, call := range both(command) {
				m, _, _ := continuedWorld(t, processModel(t, nil))
				mode.apply(&m)
				d, _, _ := m.StandingAnswer(call)
				got[mode.name+"|"+way+"|"+command] = map[permission.Decision]string{
					permission.Allow: "A", permission.Ask: "?", permission.Deny: "D",
				}[d]
			}
		}
	}
	var lines []string
	for _, mode := range modes {
		for _, command := range commands {
			for _, way := range []string{"exec", "start"} {
				lines = append(lines, got[mode.name+"|"+way+"|"+command])
			}
		}
	}
	if sum := strings.Join(lines, ","); sum != parentDecisions {
		t.Errorf("decisions moved:\n got %s\nwant %s", sum, parentDecisions)
	}
}

// parentDecisions is the decision of every row above, in order, as the parent
// commit made them.
const parentDecisions = "?,?,?,?,?,?,A,A,A,A,A,A,A,A,A,A,A,A,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,D,?,?,?,?,?,?,?,?,?,?,?,?,?,A,A,?,?,?,?,?,?,A,A,A,A,A,A,A,A,A,A,A,A,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,D,?,?,?,?,?,?,?,?,?,?,?,?,?,A,A,D,D,D,D,D,D,A,A,A,A,A,A,A,A,A,A,A,A,D,D,D,D,D,D,D,D,D,D,D,D,D,D,D,D,D,D,D,D,D,D,D,D,D,D,D,D,D,D,D,D,D,D,D,D,A,A,?,?,?,?,A,A,A,A,A,A,A,A,A,A,A,A,A,A,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,D,?,?,?,?,?,?,?,?,?,?,?,A,A,A,A,A,A,A,A,A,A,A,A,A,A,A,A,A,A,A,A,A,A,A,A,?,?,A,A,A,A,A,A,?,?,?,?,?,?,?,?,?,?,?,?,D,?,A,A,A,A,A,A,A,A,A,A,A,A,A,A"

// cardOf is what the card and the strip say of a call: its severity, its
// warnings and each row it draws.
func cardOf(t *testing.T, m Model, call llm.ToolCall) []string {
	t.Helper()
	req, err := m.buildApprovalRequest(call)
	if err != nil {
		t.Fatal(err)
	}
	b := m.resolveRadius(req)
	rows := []string{fmt.Sprintf("severity %d", b.severity), fmt.Sprintf("strip %d", queueSeverity(req)), "reason " + b.reason, "risks " + strings.Join(b.risks, "|")}
	for _, f := range b.fields {
		rows = append(rows, f.Label+" = "+f.Value+" / "+f.Detail)
	}
	return rows
}

// The card and the strip say of a continued command what they say of the line
// a shell makes of it: the same severity, the same warning once, the same rows.
// A harmless continued command is drawn as it was.
func TestContinuedCommand_TheCardSaysWhatTheRulesRead(t *testing.T) {
	m, _, home := continuedWorld(t, processModel(t, nil))
	for _, c := range []struct{ name, written, joined string }{
		{"a force push", "git push --for\\\nce", "git push --force"},
		{"the home directory", "r\\\nm -rf " + home, "rm -rf " + home},
	} {
		for way := range both(c.written) {
			t.Run(c.name+" by "+way, func(t *testing.T) {
				got, want := cardOf(t, m, both(c.written)[way]), cardOf(t, m, both(c.joined)[way])
				// Severity, strip, reason and warnings are the joined line's. The
				// rows beneath may say more, since what either reading cannot
				// resolve is part of what the card admits.
				if !slices.Equal(got[:4], want[:4]) || len(got) != len(want) {
					t.Errorf("the card for %q reads\n%s\nwant, as for the joined line\n%s", c.written, strings.Join(got, "\n"), strings.Join(want, "\n"))
				}
				if !strings.Contains(strings.Join(got, "\n"), "severity 3") {
					t.Errorf("not rated high:\n%s", strings.Join(got, "\n"))
				}
			})
		}
	}
	for _, command := range []string{"echo a \\\nb", "ls \\\n-la"} {
		for way, call := range both(command) {
			got := cardOf(t, m, call)
			req, _ := m.buildApprovalRequest(call)
			was := m.commandRadius(req.command, cardContainment{assistant: true, mechanism: m.containment.Mechanism})
			if !strings.Contains(strings.Join(got, "\n"), fmt.Sprintf("severity %d", was.severity)) {
				t.Errorf("%s %q: severity moved from %d:\n%s", way, command, was.severity, strings.Join(got, "\n"))
			}
		}
	}
}
