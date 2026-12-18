package chat

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/permission"
)

func startWithEnvCall(name, command string, env map[string]string) llm.ToolCall {
	args, _ := json.Marshal(map[string]any{"action": "start", "name": name, "command": command, "env": env})
	return llm.ToolCall{ID: "call_e", Name: "process", Arguments: string(args)}
}

func envStartModel(t *testing.T) Model {
	t.Helper()
	m := radiusModel(t, t.TempDir(), Containment{})
	m.wiring.Processes = Processes{Manage: func([]string) string { return "" }, Command: idleCommand(t)}
	return m
}

// A start's card shows every pair it carries, one row each, and none for a
// start that carries none.
func TestBlastRadius_ProcessStartCardShowsEveryPair(t *testing.T) {
	m := envStartModel(t)
	updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{
		startWithEnvCall("web", "npm run dev", map[string]string{"PORT": "3001", "NODE_ENV": "test"}),
	}})
	card := ansi.Strip(strings.Join(updated.(Model).confirmLines(), "\n"))
	for _, want := range []string{"env       NODE_ENV=test", "env       PORT=3001"} {
		if !strings.Contains(card, want) {
			t.Errorf("the card lacks %q:\n%s", want, card)
		}
	}
	if strings.Index(card, "NODE_ENV=test") > strings.Index(card, "PORT=3001") {
		t.Errorf("the pairs are not in the order the rules read them:\n%s", card)
	}

	updated, _ = m.Update(toolCallsMsg{calls: []llm.ToolCall{startWithEnvCall("web", "npm run dev", nil)}})
	if card := ansi.Strip(strings.Join(updated.(Model).confirmLines(), "\n")); strings.Contains(card, "env ") {
		t.Errorf("a start with no environment has an env row:\n%s", card)
	}
}

// A value is the model's text, so a newline or another control character in it
// is shown escaped and never as a second row or a moved cursor.
func TestBlastRadius_ProcessStartCardEscapesAValue(t *testing.T) {
	m := envStartModel(t)
	updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{
		startWithEnvCall("web", "npm run dev", map[string]string{"MSG": "a\nb\x1b[2Jc", "BIDI": "x\u202ey", "PLAIN": "héllo wörld"}),
	}})
	card := strings.Join(updated.(Model).confirmLines(), "\n")
	if strings.ContainsAny(ansi.Strip(card), "\x1b\r\u202e") {
		t.Fatalf("a control character reached the card raw:\n%q", card)
	}
	plain := ansi.Strip(card)
	for _, want := range []string{`MSG="a\nb\x1b[2Jc"`, `BIDI="x\u202ey"`, "PLAIN=héllo wörld"} {
		if !strings.Contains(plain, want) {
			t.Errorf("the card lacks %q:\n%s", want, plain)
		}
	}
	if strings.Count(plain, "env ") != 3 {
		t.Errorf("a newline in a value made a row of its own:\n%s", plain)
	}
}

// A row clips a long value behind an ellipsis, so a start with an environment
// offers enter, and the full view carries every pair whole.
func TestBlastRadius_ProcessStartFullViewHoldsEveryValueWhole(t *testing.T) {
	long := "https://staging.internal.example.com/v2/services/dev-server?region=eu-west-1&token-mode=short-lived&trace=on"
	m := envStartModel(t)
	updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{startWithEnvCall("web", "npm run dev", map[string]string{"API_URL": long})}})
	m = updated.(Model)
	if !m.buildApprovalCard().FullDiff {
		t.Fatal("a start with an environment must offer enter")
	}
	if full := strings.Join(m.commandCardView().Lines, "\n"); !strings.Contains(full, "API_URL="+long) || !strings.Contains(full, "npm run dev") {
		t.Errorf("the full view lacks the whole pair:\n%s", full)
	}
	updated, _ = envStartModel(t).Update(toolCallsMsg{calls: []llm.ToolCall{startWithEnvCall("web", "npm run dev", nil)}})
	if updated.(Model).buildApprovalCard().FullDiff {
		t.Error("a start with none has nothing more to open")
	}
}

// The screen's policy reads the pairs: an allowlist entry for the command
// alone does not answer a start that sets an environment, and one that spells
// the pairs does. The action is rebuilt from the request, so this is the test
// that the field is copied back.
func TestApprovalAction_AStartsPairsReachThePolicy(t *testing.T) {
	m := envStartModel(t)
	req, err := m.buildApprovalRequest(startWithEnvCall("web", "npm run dev", map[string]string{"PORT": "3001"}))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(m.approvalAction(req).Env, "|"); got != "PORT=3001" {
		t.Fatalf("the action's pairs = %q", got)
	}
	m.policy.allowlist = []string{"npm run dev"}
	if d, reason := m.policyDecision(req); d != permission.Ask {
		t.Errorf("an entry for the command alone answered: %v %q", d, reason)
	}
	m.policy.allowlist = []string{"PORT=3001 npm run dev"}
	if d, reason := m.policyDecision(req); d != permission.Allow || reason != "allowlist" {
		t.Errorf("an entry that spells the pairs did not answer: %v %q", d, reason)
	}
	m.policy.allowlist = nil
	m.policy.commands = nil
	bare, _ := m.buildApprovalRequest(startWithEnvCall("web", "npm run dev", nil))
	m.policy.allowlist = []string{"npm run dev"}
	if d, _ := m.policyDecision(bare); d != permission.Allow {
		t.Errorf("a start with no environment lost its allowlist answer: %v", d)
	}
}

// The classifier is handed the call as the model wrote it, pairs included, so
// its evidence has every name.
func TestClassifierRequest_CarriesAStartsPairs(t *testing.T) {
	m := envStartModel(t)
	tc := startWithEnvCall("web", "npm run dev", map[string]string{"PORT": "3001"})
	req, err := m.buildApprovalRequest(tc)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(req.call.Arguments, `"PORT":"3001"`) {
		t.Errorf("the request's arguments lack the pair: %s", req.call.Arguments)
	}
}

// A refused name is no card at all: the call is answered with the refusal.
func TestBuildApprovalRequest_ALoaderVariableBuildsNoCard(t *testing.T) {
	m := envStartModel(t)
	_, err := m.buildApprovalRequest(startWithEnvCall("web", "npm run dev", map[string]string{"LD_PRELOAD": "/tmp/x.so"}))
	if err == nil || !strings.Contains(err.Error(), "LD_PRELOAD") {
		t.Fatalf("error = %v, want the refusal naming LD_PRELOAD", err)
	}
	updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{startWithEnvCall("web", "npm run dev", map[string]string{"LD_PRELOAD": "/tmp/x.so"})}})
	if got := updated.(Model); got.approval.request != nil {
		t.Errorf("a card was armed for a refused start")
	}
}
