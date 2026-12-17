package chat

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/process"
)

// processModel is gatedModel with the process supervisor wired.
func processModel(t *testing.T, executor ToolExecutor) Model {
	t.Helper()
	m := gatedModel(t, executor, nil)
	m.wiring.Processes = Processes{Manage: func(args []string) string { return "process list" }}
	return m
}

func startCall(id, name, command string) llm.ToolCall {
	args, _ := json.Marshal(map[string]string{"action": "start", "name": name, "command": command})
	return llm.ToolCall{ID: id, Name: "process", Arguments: string(args)}
}

func inputCall(id, name, text string) llm.ToolCall {
	args, _ := json.Marshal(map[string]string{"action": "input", "name": name, "text": text})
	return llm.ToolCall{ID: id, Name: "process", Arguments: string(args)}
}

// shellModel is processModel with a running shell the model may type into.
func shellModel(t *testing.T, executor ToolExecutor) Model {
	t.Helper()
	m := processModel(t, executor)
	m.wiring.Processes.Snapshot = func() []process.Info {
		return []process.Info{{Name: "sh", Command: "sh -i", Running: true}}
	}
	return m
}

func TestProcessTool_StartAndInputRequireApproval(t *testing.T) {
	m := processModel(t, nil)
	if !m.requiresApproval(startCall("c1", "web", "npm run dev")) {
		t.Fatal("a process start must be approval-gated")
	}
	if !m.requiresApproval(inputCall("c2", "web", "ls\n")) {
		t.Fatal("text typed into a process must be approval-gated")
	}
	for _, action := range []string{"status", "read", "stop"} {
		tc := llm.ToolCall{Name: "process", Arguments: `{"action":"` + action + `","name":"web"}`}
		if m.requiresApproval(tc) {
			t.Errorf("process %s must auto-run without approval", action)
		}
	}
	if !m.requiresApproval(llm.ToolCall{Name: "process", Arguments: "not json"}) {
		t.Fatal("unparsable process arguments must fail closed into the approval queue")
	}
	// Without the supervisor wired, the process tool is not specially gated.
	bare := gatedModel(t, nil, nil)
	if bare.requiresApproval(startCall("c1", "web", "npm run dev")) {
		t.Fatal("an unwired process tool must not be gated by the chat model")
	}
}

func TestProcessTool_StartApprovalFlow(t *testing.T) {
	var executed []string
	executor := func(ctx context.Context, name string, args json.RawMessage) (string, error) {
		executed = append(executed, name)
		return "process web: running (pid 1)", nil
	}
	m := processModel(t, executor)

	updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{startCall("call_p", "web", "npm run dev")}})
	m = updated.(Model)

	if m.state != stateConfirmRun {
		t.Fatalf("a process start should enter confirm state, got %d", m.state)
	}
	if len(executed) != 0 {
		t.Fatal("the start must not run before approval")
	}
	view := m.View().Content
	if !strings.Contains(view, "start process web") {
		t.Fatalf("confirm prompt should name the process start, got %q", view)
	}
	if !strings.Contains(view, "npm run dev") {
		t.Fatal("confirm prompt should show the command")
	}

	m = handover(t, m)
	updated, cmd := m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	m = updated.(Model)
	var done approvedToolDoneMsg
	found := false
	for _, c := range unwrapBatch(cmd) {
		if msg, ok := c().(approvedToolDoneMsg); ok {
			done = msg
			found = true
		}
	}
	if !found {
		t.Fatal("expected approvedToolDoneMsg from the approval cmd")
	}
	if len(executed) != 1 || executed[0] != "process" {
		t.Fatalf("executor should have run the process tool once, got %v", executed)
	}
	updated, _ = m.Update(done)
	m = updated.(Model)
	last := m.Messages()[len(m.Messages())-1]
	if last.Role != llm.RoleTool || last.ToolCallID != "call_p" || !strings.Contains(last.Content, "running") {
		t.Fatalf("expected the start result recorded, got %+v", last)
	}
}

func TestProcessTool_StartHonorsCommandAllowlist(t *testing.T) {
	executor := func(ctx context.Context, name string, args json.RawMessage) (string, error) { return "ok", nil }
	m := processModel(t, executor)
	m.policy.allowlist = []string{"npm run dev"}

	updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{startCall("call_p", "web", "npm run dev")}})
	m = updated.(Model)

	if m.state != stateRunningCmd {
		t.Fatalf("an allowlisted start should auto-approve like a command, got state %d", m.state)
	}
	// The start is still running, so its row is not in the transcript yet;
	// what the row will state is on the request it rides.
	if m.approval.request == nil || m.approval.request.autoRule != "allowlist" {
		t.Fatalf("the start's row should be set to say the allowlist let it run, got %+v", m.approval.request)
	}
}

func TestProcessTool_SafetyFlaggedStartAlwaysAsks(t *testing.T) {
	m := processModel(t, nil)
	m.policy.allCommands = true // even a blanket session grant must not skip this

	updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{startCall("call_p", "wipe", "rm -rf /tmp/x")}})
	m = updated.(Model)

	if m.state != stateConfirmRun {
		t.Fatalf("a safety-flagged start must prompt, got state %d", m.state)
	}
	if !strings.Contains(m.View().Content, "⚠") {
		t.Fatal("confirm prompt should show the safety warning")
	}
}

// The deny list refuses what the model types into an approved shell, as it
// refuses the command, and the executor never sees the text.
func TestProcessTool_InputTheDenyListNamesIsRefused(t *testing.T) {
	executed := 0
	m := shellModel(t, func(context.Context, string, json.RawMessage) (string, error) { executed++; return "ok", nil })
	m.policy.denylist = []string{"touch"}
	m.policy.allCommands = true

	updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{inputCall("call_i", "sh", "touch DENIED-1\n")}})
	m = updated.(Model)

	last := m.Messages()[len(m.Messages())-1]
	if last.Role != llm.RoleTool || !strings.Contains(last.Content, "on the deny list") {
		t.Fatalf("the deny list should refuse the typed line, got %+v", last)
	}
	if executed != 0 {
		t.Fatal("a refused input reached the process")
	}
}

// A standing allow written about a command line is not an answer about text in
// whatever language the running program speaks: the card is drawn.
func TestProcessTool_InputIsNotAnsweredByTheAllowlist(t *testing.T) {
	m := shellModel(t, nil)
	m.policy.allowlist = []string{"ls"}

	updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{inputCall("call_i", "sh", "ls")}})
	m = updated.(Model)

	if m.state != stateConfirmRun {
		t.Fatalf("a typed line must ask though the allowlist names ls, got state %d", m.state)
	}
}

// The person who granted every command answered this too.
func TestProcessTool_TheBlanketGrantAnswersInput(t *testing.T) {
	m := shellModel(t, func(context.Context, string, json.RawMessage) (string, error) { return "ok", nil })
	m.policy.allCommands = true

	updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{inputCall("call_i", "sh", "ls\n")}})
	m = updated.(Model)

	if m.state == stateConfirmRun {
		t.Fatal("the blanket command grant should answer typed input")
	}
}

func TestProcessTool_InputCardNamesTheProgramAndTheText(t *testing.T) {
	m := shellModel(t, nil)

	updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{inputCall("call_i", "sh", "echo hi\nls\n")}})
	m = updated.(Model)

	if m.state != stateConfirmRun {
		t.Fatalf("typed input should enter confirm state, got %d", m.state)
	}
	view := m.View().Content
	for _, want := range []string{"type into process sh", `"echo hi\n"`, "sh -i", "2 lines"} {
		if !strings.Contains(view, want) {
			t.Errorf("the card should show %q, got:\n%s", want, view)
		}
	}
	if !strings.Contains(view, "typed input is answered each time") {
		t.Errorf("the card should say why it offers no always key:\n%s", view)
	}
}

// Typing into a process nobody started is the supervisor's own refusal, not a
// card for something that cannot happen.
func TestProcessTool_InputToNoProcessIsSkipped(t *testing.T) {
	m := shellModel(t, nil)

	updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{inputCall("call_i", "ghost", "ls\n")}})
	m = updated.(Model)

	if m.state == stateConfirmRun {
		t.Fatal("no card for a process that does not exist")
	}
	last := m.Messages()[len(m.Messages())-1]
	if last.Role != llm.RoleTool || !strings.Contains(last.Content, `no process named "ghost" this session`) {
		t.Fatalf("expected the supervisor's own sentence, got %+v", last)
	}
}

func TestProcessTool_PlanModeRefusesStart(t *testing.T) {
	m := processModel(t, nil)
	m.policy.mode = permission.ModePlan

	updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{startCall("call_p", "web", "npm run dev")}})
	m = updated.(Model)

	last := m.Messages()[len(m.Messages())-1]
	if last.Role != llm.RoleTool || !strings.Contains(last.Content, "plan mode") {
		t.Fatalf("plan mode should refuse the start with an explanatory result, got %+v", last)
	}
}
