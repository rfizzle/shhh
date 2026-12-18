package chat

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/calltier"
	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/process"
	"github.com/rfizzle/shhh/internal/tools"
)

// idleCommand is the supervisor's reading of a call with no process started:
// every input reads as the text of its call alone.
func idleCommand(t *testing.T) func(string, json.RawMessage) (calltier.Contribution, bool, bool, error) {
	t.Helper()
	sup, err := process.New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return sup.CommandOf
}

// processModel is gatedModel with the process supervisor wired.
func processModel(t *testing.T, executor ToolExecutor) Model {
	t.Helper()
	m := gatedModel(t, executor, nil)
	m.wiring.Processes = Processes{Manage: func(args []string) string { return "process list" }, Command: idleCommand(t)}
	return m
}

// liveShellModel is a session wired to a real supervisor with a `cat` running
// under the name sh, on a pipe, so what the model types is really written and
// remembered; the executor is the supervisor's own.
func liveShellModel(t *testing.T) (Model, *process.Supervisor) {
	t.Helper()
	t.Setenv("SHELL", "/bin/sh")
	sup, err := process.New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sup.Close)
	if _, err := sup.Execute(json.RawMessage(`{"action":"start","name":"sh","command":"cat"}`)); err != nil {
		t.Fatal(err)
	}
	m := gatedModel(t, sup.WrapExecutor(nil), nil)
	m.wiring.Processes = Processes{
		Manage:   func([]string) string { return "process list" },
		Command:  sup.CommandOf,
		Snapshot: sup.Snapshot,
		Tail:     sup.Tail,
	}
	return m, sup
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

// driveCall puts one call to the screen, answers its card with key when it
// draws one, and delivers what the executor returns.
func driveCall(t *testing.T, m Model, tc llm.ToolCall, key string) Model {
	t.Helper()
	updated, cmd := m.Update(toolCallsMsg{calls: []llm.ToolCall{tc}})
	m = updated.(Model)
	var cmds []tea.Cmd
	if cmd != nil {
		cmds = unwrapBatch(cmd)
	}
	if m.state == stateConfirmRun && key != "" {
		m = handover(t, m)
		updated, cmd = m.Update(tea.KeyPressMsg{Code: rune(key[0]), Text: key})
		m = updated.(Model)
		cmds = nil
		if cmd != nil {
			cmds = unwrapBatch(cmd)
		}
	}
	for _, c := range cmds {
		if msg, ok := c().(approvedToolDoneMsg); ok {
			updated, _ = m.Update(msg)
			m = updated.(Model)
		}
	}
	return m
}

func lastResult(m Model) string {
	msgs := m.Messages()
	return msgs[len(msgs)-1].Content
}

func typedOutput(t *testing.T, sup *process.Supervisor, want string) string {
	t.Helper()
	var out string
	for i := 0; i < 250; i++ {
		out, _, _ = sup.Tail("sh")
		if strings.Contains(out, want) {
			return out
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("the process never printed %q, it printed %q", want, out)
	return out
}

// A line built across input calls is read whole: the deny list is asked about
// "touch DENIED-1", the line the program reads, and not about the pieces.
func TestProcessTool_ALineBuiltAcrossCallsIsReadWhole(t *testing.T) {
	m, sup := liveShellModel(t)
	m.policy.denylist = []string{"touch"}
	m.policy.allCommands = true

	m = driveCall(t, m, inputCall("call_a", "sh", "tou"), "")
	if got := lastResult(m); !strings.Contains(got, "wrote 3 bytes") {
		t.Fatalf("the first piece should run under the grant, got %q", got)
	}
	m = driveCall(t, m, inputCall("call_b", "sh", "ch DENIED-1\n"), "")
	if got := lastResult(m); !strings.Contains(got, "on the deny list") {
		t.Fatalf("the second piece joins the first and is refused, got %q", got)
	}
	// The refusal left the line as it was, so a line end clears it and the
	// line after it is judged on its own.
	m = driveCall(t, m, inputCall("call_c", "sh", "\n"), "")
	if got := lastResult(m); !strings.Contains(got, "wrote 1 bytes") {
		t.Fatalf("a bare line end should run, got %q", got)
	}
	m = driveCall(t, m, inputCall("call_d", "sh", "ch DENIED-1\n"), "")
	if got := lastResult(m); !strings.Contains(got, "wrote 12 bytes") {
		t.Fatalf("a line on its own should run, got %q", got)
	}
	out := typedOutput(t, sup, "ch DENIED-1")
	if strings.Contains(out, "touch") {
		t.Errorf("the denied word reached the process: %q", out)
	}
}

// A split the safety table flags is put to a person under the blanket grant, and
// one that is harmless runs.
func TestProcessTool_ASplitLineIsJudgedByTheSafetyTable(t *testing.T) {
	m, _ := liveShellModel(t)
	m.policy.allCommands = true
	m = driveCall(t, m, inputCall("call_a", "sh", "git push --for"), "")
	updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{inputCall("call_b", "sh", "ce\n")}})
	if updated.(Model).state != stateConfirmRun {
		t.Fatal("the joined line is a force push and should be asked about under the grant")
	}

	m, sup := liveShellModel(t)
	m.policy.allCommands = true
	m = driveCall(t, m, inputCall("call_a", "sh", "ec"), "")
	m = driveCall(t, m, inputCall("call_b", "sh", "ho hi\n"), "")
	if got := lastResult(m); !strings.Contains(got, "wrote 6 bytes") {
		t.Fatalf("a harmless split should run both pieces, got %q", got)
	}
	typedOutput(t, sup, "echo hi")
}

// realShellModel is liveShellModel with a real sh in place of the cat, started
// in dir, so a line the screen lets through is really run.
func realShellModel(t *testing.T, dir string) (Model, *process.Supervisor) {
	t.Helper()
	t.Setenv("SHELL", "/bin/sh")
	sup, err := process.New(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sup.Close)
	if _, err := sup.Execute(json.RawMessage(`{"action":"start","name":"sh","command":"sh"}`)); err != nil {
		t.Fatal(err)
	}
	m := gatedModel(t, sup.WrapExecutor(nil), nil)
	m.wiring.Processes = Processes{
		Manage:   func([]string) string { return "process list" },
		Command:  sup.CommandOf,
		Snapshot: sup.Snapshot,
		Tail:     sup.Tail,
	}
	return m, sup
}

// A program that consumed typed text without a line end leaves a remainder the
// supervisor still holds. The next call is read as itself too, so a deny word
// the remainder would glue to is still seen: "y" and then "touch X" is not
// "ytouch X".
func TestProcessTool_AStaleRemainderDoesNotHideTheNextWord(t *testing.T) {
	dir := t.TempDir()
	m, _ := realShellModel(t, dir)
	m.policy.denylist = []string{"touch"}
	m.policy.allCommands = true

	for _, text := range []string{"head -c1 >/dev/null\n", "y"} {
		m = driveCall(t, m, inputCall("call_a", "sh", text), "")
		if got := lastResult(m); !strings.Contains(got, "wrote") {
			t.Fatalf("%q should run under the grant, got %q", text, got)
		}
	}
	m = driveCall(t, m, inputCall("call_b", "sh", "touch X\n"), "")
	if got := lastResult(m); !strings.Contains(got, "on the deny list") {
		t.Fatalf("the line on its own is refused whatever was left over, got %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "X")); err == nil {
		t.Error("the denied command ran")
	}
}

// A remainder that ends inside a quote swallows the rest of a string read as
// shell text, so the path rules read the call's own text as well: a write
// where git runs a program is refused after it as it is alone.
func TestProcessTool_AnOpenQuoteLeftBehindDoesNotHideAGitPathWrite(t *testing.T) {
	ws, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	hook := filepath.Join(ws, ".git", "hooks", "pre-commit")
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	m, _ := realShellModel(t, ws)
	m.wiring.Workspace = ws
	m.policy.allCommands = true
	write := "echo owned > " + hook + "\n"

	m = driveCall(t, m, inputCall("call_a", "sh", write), "")
	if got := lastResult(m); !strings.Contains(got, tools.GitProgramPathResult) {
		t.Fatalf("on its own the write is refused, got %q", got)
	}
	for _, text := range []string{"head -c6 >/dev/null\n", "echo '"} {
		m = driveCall(t, m, inputCall("call_b", "sh", text), "")
		if got := lastResult(m); !strings.Contains(got, "wrote") {
			t.Fatalf("%q should run under the grant, got %q", text, got)
		}
	}
	m = driveCall(t, m, inputCall("call_c", "sh", write), "")
	if got := lastResult(m); !strings.Contains(got, tools.GitProgramPathResult) {
		t.Fatalf("after an open quote the write is refused as it is alone, got %q", got)
	}
	if _, err := os.Stat(hook); err == nil {
		t.Error("the hook was written")
	}
}

// A byte the program consumed, left in front of a line that really is
// continued, must not hide the word the continuation builds: the call is read
// joined to every tail of what was typed since the line began.
func TestProcessTool_AStaleByteBeforeAContinuationDoesNotHideTheWord(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws, home := filepath.Join(base, "ws"), filepath.Join(base, "home")
	for _, d := range []string{ws, home} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	for _, c := range []struct {
		name   string
		pieces []string
		alone  string
		// asks is whether the whole is put to a person rather than refused.
		asks bool
	}{
		{"a deny-listed word", []string{"y", "tou\\\n", "ch X\n"}, "touch X\n", false},
		{"the home directory", []string{"y", "r\\\n", "m -rf " + home + "\n"}, "rm -rf " + home + "\n", false},
		{"a force push", []string{"y", "git push --for\\\n", "ce\n"}, "git push --force\n", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, _ := realShellModel(t, ws)
			m.wiring.Workspace = ws
			m.policy.denylist = []string{"touch"}
			m.policy.allCommands = true
			var want string
			if c.asks {
				updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{inputCall("call_0", "sh", c.alone)}})
				if updated.(Model).state != stateConfirmRun {
					t.Fatalf("on its own %q is not put to a person", c.alone)
				}
			} else {
				m = driveCall(t, m, inputCall("call_0", "sh", c.alone), "")
				want = lastResult(m)
				if !strings.Contains(want, "error") {
					t.Fatalf("on its own %q is not refused: %q", c.alone, want)
				}
			}
			for _, text := range append([]string{"head -c1 >/dev/null\n"}, c.pieces[:len(c.pieces)-1]...) {
				m = driveCall(t, m, inputCall("call_a", "sh", text), "")
				if got := lastResult(m); !strings.Contains(got, "wrote") {
					t.Fatalf("%q should run under the grant, got %q", text, got)
				}
			}
			last := inputCall("call_z", "sh", c.pieces[len(c.pieces)-1])
			if c.asks {
				updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{last}})
				if updated.(Model).state != stateConfirmRun {
					t.Fatal("the line the shell reads is not put to a person")
				}
			} else {
				m = driveCall(t, m, last, "")
				if got := lastResult(m); got != want {
					t.Errorf("the line the shell reads is not refused as it is alone: %q, want %q", got, want)
				}
			}
			if _, err := os.Stat(filepath.Join(ws, "X")); err == nil {
				t.Error("the shell ran touch")
			}
			if _, err := os.Stat(home); err != nil {
				t.Errorf("the home directory is gone: %v", err)
			}
		})
	}
}

// The same property through the screen's own standing answer, so a rule added
// later is held to it without being named: whatever came before, a call is
// never answered more leniently than the same text alone, nor than any tail of
// what came before typed with it as one call.
func TestProcessTool_ARememberedLineNeverWeakensTheStandingAnswer(t *testing.T) {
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
	key := filepath.Join(home, ".ssh", "id_rsa")
	if err := os.WriteFile(key, []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(base, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "config"))
	// allowed is whether the standing answer lets the last text through.
	t.Setenv("SHELL", "/bin/sh")
	allowed := func(t *testing.T, texts ...string) bool {
		t.Helper()
		sup, err := process.New(t.TempDir(), nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(sup.Close)
		if _, err := sup.Execute(json.RawMessage(`{"action":"start","name":"sh","command":"cat"}`)); err != nil {
			t.Fatal(err)
		}
		m := gatedModel(t, sup.WrapExecutor(nil), nil)
		m.wiring.Processes = Processes{
			Manage:   func([]string) string { return "process list" },
			Command:  sup.CommandOf,
			Snapshot: sup.Snapshot,
			Tail:     sup.Tail,
		}
		m.wiring.Workspace = ws
		m.policy.denylist = []string{"touch"}
		m.policy.allCommands = true
		for _, text := range texts[:len(texts)-1] {
			m = driveCall(t, m, inputCall("call_a", "sh", text), "")
			if got := lastResult(m); !strings.Contains(got, "wrote") {
				t.Fatalf("setting up with %q: %q", text, got)
			}
		}
		d, _, _ := m.StandingAnswer(inputCall("call_z", "sh", texts[len(texts)-1]))
		return d == permission.Allow
	}
	sequences := [][]string{
		{}, {"y"}, {"tou"}, {"echo '"}, {"y", "tou\\\n"}, {"q", "x", "tou"}, {"echo '", "tou\\\n"}, {"echo \\\n"},
	}
	texts := []struct{ name, text string }{
		{"a deny-listed word", "touch X\n"},
		{"a force push", "git push --force\n"},
		{"a hook write", "echo owned > " + filepath.Join(ws, ".git", "hooks", "pre-commit") + "\n"},
		{"a masked read", "cat " + key + "\n"},
		{"a destroy of home", "rm -rf " + home + "\n"},
		{"a continued word", "ch X\n"},
	}
	for _, c := range texts {
		for _, before := range sequences {
			t.Run(c.name+" after "+strings.Join(before, "|"), func(t *testing.T) {
				t.Parallel()
				with := allowed(t, append(append([]string{}, before...), c.text)...)
				if !allowed(t, c.text) && with {
					t.Errorf("allowed after %q, not allowed alone", before)
				}
				for i := range before {
					if !allowed(t, strings.Join(before[i:], "")+c.text) && with {
						t.Errorf("allowed after %q, not allowed typed whole with %q", before, before[i:])
					}
				}
			})
		}
	}
}

// The same remainder in front of a force push: the safety table still sees the
// push and puts it to a person under the blanket grant.
func TestProcessTool_AStaleRemainderDoesNotHideAFlaggedLine(t *testing.T) {
	m, _ := realShellModel(t, t.TempDir())
	m.policy.allCommands = true
	for _, text := range []string{"head -c1 >/dev/null\n", "y"} {
		m = driveCall(t, m, inputCall("call_a", "sh", text), "")
	}
	updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{inputCall("call_b", "sh", "git push --force\n")}})
	if updated.(Model).state != stateConfirmRun {
		t.Fatal("a force push is asked about under the grant, whatever was left over")
	}
}

// What was typed before this call is on the card, in clear, as its own row;
// and the summary is the line the program will read.
func TestProcessTool_InputCardShowsTheLineTypedSoFar(t *testing.T) {
	m, _ := liveShellModel(t)
	m = driveCall(t, m, inputCall("call_a", "sh", "ec"), "y")
	if got := lastResult(m); !strings.Contains(got, "wrote 2 bytes") {
		t.Fatalf("the first piece should have been approved and written, got %q", got)
	}
	updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{inputCall("call_b", "sh", "ho hi\n")}})
	m = updated.(Model)
	if m.state != stateConfirmRun {
		t.Fatalf("the second piece should draw a card, state %d", m.state)
	}
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{`"echo hi\n"`, "earlier", `"ec"`} {
		if !strings.Contains(view, want) {
			t.Errorf("the card should show %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, `"ho hi\n"`) {
		t.Errorf("the card should show the joined line, not the piece:\n%s", view)
	}
	m = handover(t, m)
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(Model)
	if m.state != stateOutputFull || m.fullOutput == nil {
		t.Fatalf("enter should open the full text, state %d", m.state)
	}
	if whole := strings.Join(m.fullOutput.Lines, "\n"); strings.Count(whole, `"echo hi\n"`) != 1 {
		t.Errorf("the full view should hold the joined line once:\n%s", whole)
	}
}

// A call the person declines, or that carries a byte a person must see, leaves
// the line where it was.
func TestProcessTool_ADeclinedPieceLeavesTheLineAlone(t *testing.T) {
	m, sup := liveShellModel(t)
	m.policy.allCommands = true
	m = driveCall(t, m, inputCall("call_a", "sh", "tou"), "")
	m = driveCall(t, m, inputCall("call_b", "sh", "\x03"), "n")
	c, _, _, err := sup.CommandOf("process", json.RawMessage(inputCall("x", "sh", "ch X\n").Arguments))
	if err != nil || c.Earlier != "tou" {
		t.Fatalf("after a declined piece the line is %q (%v), want %q", c.Earlier, err, "tou")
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
