package chat

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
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

// A terminal ends a line at a carriage return, so the rules and the card read
// one: a deny-listed word after a bare CR is refused, and the card shows each
// as its own line.
func TestProcessTool_InputWithACarriageReturnIsReadAsLines(t *testing.T) {
	for _, text := range []string{"echo hi\rtouch DENIED-2\n", "echo hi\r\ntouch DENIED-2\n", "\rtouch DENIED-2\n", "touch DENIED-2\r"} {
		executed := 0
		m := shellModel(t, func(context.Context, string, json.RawMessage) (string, error) { executed++; return "ok", nil })
		m.policy.denylist = []string{"touch"}
		m.policy.allCommands = true
		updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{inputCall("call_i", "sh", text)}})
		m = updated.(Model)
		last := m.Messages()[len(m.Messages())-1]
		if !strings.Contains(last.Content, "on the deny list") || executed != 0 {
			t.Errorf("%q: not refused by the deny list (ran %d): %+v", text, executed, last)
		}
	}
	m := shellModel(t, nil)
	updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{inputCall("call_i", "sh", "echo hi\rls\r")}})
	m = updated.(Model)
	if view := m.View().Content; !strings.Contains(view, "2 lines") || !strings.Contains(view, `"echo hi\n"`) {
		t.Errorf("the card should read the CR as a line end:\n%s", view)
	}
}

// Bytes the terminal's line editing or the shell acts on are not read: DEL,
// backspace, kill-line, literal-next and NUL each rewrite the line before the
// program sees it. Such text is never answered without a person, whatever
// grant the session holds.
var controlTexts = []string{
	"toux\x7fch X\n", "toux\x08ch X\n", "zzz\x15touch X\n", "\x16touch X\n",
	"to\x00uch X\n", "\x00touch X\n", "\x03", "tou\tX\n", "ls\tfoo\n",
}

func TestProcessTool_InputWithControlBytesIsAlwaysAsked(t *testing.T) {
	for _, text := range controlTexts {
		for name, grant := range map[string]func(*Model){
			"the blanket grant": func(m *Model) { m.policy.allCommands = true },
			"the turn grant":    func(m *Model) { m.policy.turn.AllCommands = true },
		} {
			m := shellModel(t, nil)
			grant(&m)
			updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{inputCall("call_i", "sh", text)}})
			m = updated.(Model)
			if m.state != stateConfirmRun {
				t.Errorf("%q under %s: not asked, state %d", text, name, m.state)
			}
		}
	}
	for _, text := range []string{"plain text\n", "echo a \\\nb\n"} {
		m := shellModel(t, func(context.Context, string, json.RawMessage) (string, error) { return "ok", nil })
		m.policy.allCommands = true
		updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{inputCall("call_i", "sh", text)}})
		if updated.(Model).state == stateConfirmRun {
			t.Errorf("%q: asked under the blanket grant", text)
		}
	}
}

// A backslash and a newline are one line to the shell, so a deny-listed word
// split by one is refused.
func TestProcessTool_InputJoinedByABackslashIsReadAsOneLine(t *testing.T) {
	executed := 0
	m := shellModel(t, func(context.Context, string, json.RawMessage) (string, error) { executed++; return "ok", nil })
	m.policy.denylist = []string{"touch"}
	m.policy.allCommands = true
	updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{inputCall("call_i", "sh", "tou\\\nch X\n")}})
	m = updated.(Model)
	last := m.Messages()[len(m.Messages())-1]
	if !strings.Contains(last.Content, "on the deny list") || executed != 0 {
		t.Fatalf("not refused (ran %d): %+v", executed, last)
	}
}

// Joining a backslash and a newline is right for a shell command and wrong
// inside a comment, which a shell does not continue, so the rules read the
// lines as typed and joined both: a word either reading shows is judged.
func TestProcessTool_InputReadsBothTheJoinedAndTheUnjoinedLines(t *testing.T) {
	for _, text := range []string{"# c\\\ntouch X\n", "tou\\\nch X\n", "echo 'a\\\n' ; touch X\n"} {
		executed := 0
		m := shellModel(t, func(context.Context, string, json.RawMessage) (string, error) { executed++; return "ok", nil })
		m.policy.denylist = []string{"touch"}
		m.policy.allCommands = true
		updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{inputCall("call_i", "sh", text)}})
		m = updated.(Model)
		last := m.Messages()[len(m.Messages())-1]
		if !strings.Contains(last.Content, "on the deny list") || executed != 0 {
			t.Errorf("%q: not refused (ran %d): %+v", text, executed, last)
		}
	}
	// The card shows the text as typed, once.
	m := shellModel(t, nil)
	updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{inputCall("call_i", "sh", "echo a \\\nb\n")}})
	m = handover(t, updated.(Model))
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, `"echo a \\\n"`) || !strings.Contains(view, "2 lines") || strings.Contains(view, "echo a b") {
		t.Errorf("the card should show the typed lines once:\n%s", view)
	}
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(Model)
	if whole := strings.Join(m.fullOutput.Lines, "\n"); strings.Count(whole, `"echo a \\\n"`) != 1 || strings.Contains(whole, "echo a b") {
		t.Errorf("the full view should show the typed lines once:\n%s", whole)
	}
}

// The full view shows an escape sequence as the bytes it is, not as the
// terminal command it would be.
func TestProcessTool_FullViewEscapesControlSequences(t *testing.T) {
	m := shellModel(t, nil)
	updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{inputCall("call_i", "sh", "echo \x1b[2J\n")}})
	m = handover(t, updated.(Model))
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(Model)
	if m.fullOutput == nil {
		t.Fatal("enter should open the full text")
	}
	whole := strings.Join(m.fullOutput.Lines, "\n")
	if !strings.Contains(whole, `\x1b[2J`) || strings.ContainsRune(whole, 0x1b) {
		t.Errorf("the escape sequence should read as \\x1b[2J, with no raw escape:\n%q", whole)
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
	var typed []string
	m := shellModel(t, func(_ context.Context, _ string, args json.RawMessage) (string, error) {
		typed = append(typed, string(args))
		return "ok", nil
	})
	m.policy.allCommands = true

	updated, cmd := m.Update(toolCallsMsg{calls: []llm.ToolCall{inputCall("call_i", "sh", "ls\n")}})
	m = updated.(Model)

	if m.state == stateConfirmRun {
		t.Fatal("the blanket command grant should answer typed input")
	}
	// The grant is what answered it, on a row that says so, and the text
	// reached the process: a call that only skipped the card would pass the
	// check above.
	if m.approval.request == nil || m.approval.request.autoRule != "session policy" {
		t.Fatalf("the row should say the session policy let it run, got %+v", m.approval.request)
	}
	for _, c := range unwrapBatch(cmd) {
		c()
	}
	if len(typed) != 1 || !strings.Contains(typed[0], `"text":"ls\n"`) {
		t.Fatalf("the executor should have been handed the typed text once, got %v", typed)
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

// The card shows the first line and a count, so a key opens the rest: a person
// answers for the text they were shown, and lines two to N are the part a
// shell would run unread.
func TestProcessTool_InputCardOpensTheWholeText(t *testing.T) {
	m := shellModel(t, nil)
	updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{inputCall("call_i", "sh", "echo hi\nls -la\ntail -f log\n")}})
	m = handover(t, updated.(Model))
	if !strings.Contains(ansi.Strip(m.View().Content), "[enter] full text") {
		t.Fatalf("the card should offer the whole text:\n%s", ansi.Strip(m.View().Content))
	}
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(Model)
	if m.state != stateOutputFull || m.fullOutput == nil {
		t.Fatalf("enter should open the typed text full screen, got state %d", m.state)
	}
	whole := strings.Join(m.fullOutput.Lines, "\n")
	for _, want := range []string{`"echo hi\n"`, `"ls -la\n"`, `"tail -f log\n"`} {
		if !strings.Contains(whole, want) {
			t.Errorf("the full view should hold %s:\n%s", want, whole)
		}
	}
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = updated.(Model)
	if m.state != stateConfirmRun || m.approval.request == nil {
		t.Fatalf("esc should return to the card with the decision pending, got state %d", m.state)
	}
}

// A line built across two input calls is read by nobody: each call is judged
// alone, so the deny list is asked about "tou" and then about "ch DENIED-1".
// This is pinned so that the day the supervisor joins them the test fails on
// purpose and is rewritten to expect a refusal, rather than the gap closing
// unremarked or being believed closed before it is.
func TestProcessTool_ALineBuiltAcrossCallsIsNotYetJoined(t *testing.T) {
	executed := 0
	m := shellModel(t, func(context.Context, string, json.RawMessage) (string, error) { executed++; return "ok", nil })
	m.policy.denylist = []string{"touch"}
	m.policy.allCommands = true
	for i, part := range []string{"tou", "ch DENIED-1\n"} {
		updated, cmd := m.Update(toolCallsMsg{calls: []llm.ToolCall{inputCall("call_"+string(rune('a'+i)), "sh", part)}})
		m = updated.(Model)
		for _, c := range unwrapBatch(cmd) {
			if msg, ok := c().(approvedToolDoneMsg); ok {
				updated, _ = m.Update(msg)
				m = updated.(Model)
			}
		}
	}
	if executed != 2 {
		t.Fatalf("each fragment is judged alone and allowed under the blanket grant; %d reached the process, want 2", executed)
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
