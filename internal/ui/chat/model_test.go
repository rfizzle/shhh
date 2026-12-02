package chat

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/rfizzle/agentcore/reading"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/rfizzle/agentcore/meter"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/llm/pricing"
	"github.com/rfizzle/shhh/internal/changeset"
	"github.com/rfizzle/shhh/internal/clipboard"
	"github.com/rfizzle/shhh/internal/notebook"
	"github.com/rfizzle/shhh/internal/observe"
	"github.com/rfizzle/shhh/internal/storage"
	"github.com/rfizzle/shhh/internal/ui/caps"
	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/rfizzle/shhh/internal/ui/keys"
	"github.com/rfizzle/shhh/internal/ui/trustreview"
	"github.com/rfizzle/shhh/internal/web"
)

// modelFields is how many fields Model is allowed to have.
//
// The number is not a claim that this is the right size. It is the current
// size, written down, because Model is one value type copied on every
// message Bubble Tea delivers and it has grown by accretion: every mode
// added since has put its state here, since here is where the update loop
// can reach it. Nobody was counting, so nothing ever cost anything.
//
// Raising it is allowed and will happen. Raising it without noticing is what
// this stops — a mode with more than a field or two of its own has two
// alternatives the surfaces here already use: a struct of its own held by one
// pointer that is nil while the mode is not up (pressure, review, the
// overlays), or a value sub-struct gathering the fields, held by value and
// cleared where its fields were cleared (approvalstate.go, todostate.go), and
// embedded where its fields are read across the package (planstate.go).
// A screen built once per opening has a third: its register row
// holds it (overlay.go's heldScreens), so it is no field here at all and the
// session boundary resets it with the rest in one call. This is the same
// guard overlay_test.go puts on the placement table: a table nobody reads is
// a table that drifts.
const modelFields = 74

// TestModelGroupsCopyWithTheModel holds the embedded state groups to the
// copy semantics their fields had as the Model's own: every group is a
// value, so writing one of its value fields on a copy of the Model leaves the
// original as it was. A group held by a pointer would fail here.
func TestModelGroupsCopyWithTheModel(t *testing.T) {
	orig := New(nil, mockStream, Wiring{})
	for _, c := range []struct {
		group string
		set   func(*Model)
		moved func(Model) bool
	}{
		{"planState", func(m *Model) { m.planChoice = 2 }, func(m Model) bool { return m.planChoice != 0 }},
		{"childState", func(m *Model) { m.attachedTo = "a" }, func(m Model) bool { return m.attachedTo != "" }},
		{"firstContact", func(m *Model) { m.startFocus = 3 }, func(m Model) bool { return m.startFocus != 0 }},
		{"terminalState", func(m *Model) { m.width = 120 }, func(m Model) bool { return m.width != 0 }},
		{"runningTurn", func(m *Model) { m.turnCount = 4 }, func(m Model) bool { return m.turnCount != 0 }},
		{"contextBook", func(m *Model) { m.contextTokens = 9 }, func(m Model) bool { return m.contextTokens != 0 }},
		{"sessionState", func(m *Model) { m.notesSeen = 5 }, func(m Model) bool { return m.notesSeen != 0 }},
		{"streamState", func(m *Model) { m.streaming = "x" }, func(m Model) bool { return m.streaming != "" }},
		{"draftState", func(m *Model) { m.historyIdx = 2 }, func(m Model) bool { return m.historyIdx != 0 }},
		{"openViews", func(m *Model) { m.outputIdx = 7 }, func(m Model) bool { return m.outputIdx != 0 }},
	} {
		cp := orig
		c.set(&cp)
		if !c.moved(cp) || c.moved(orig) {
			t.Errorf("%s: a write to a copy of the Model reached the original", c.group)
		}
	}
}

func TestModelHasAStatedBound(t *testing.T) {
	got := reflect.TypeOf(Model{}).NumField()
	if got == modelFields {
		return
	}
	verb := "grown to"
	if got < modelFields {
		verb = "fallen to"
	}
	t.Errorf("Model has %s %d fields and the stated bound is %d.\n"+
		"State on the Model is reachable from every mode and copied on every message: if this belongs here, raise modelFields on purpose and say in the commit what was added; if it is one mode's, give the mode a struct of its own held by a pointer that is nil while it is down, or gather its fields into a value sub-struct the way approvalstate.go and todostate.go do, held by value and cleared where its fields were.",
		verb, got, modelFields)
}

func mockStream(msgs []llm.Message, _ string) (<-chan llm.StreamEvent, context.CancelFunc, error) {
	ch := make(chan llm.StreamEvent, 1)
	ch <- llm.StreamEvent{Token: "hello", Done: false}
	close(ch)
	_, cancel := context.WithCancel(context.Background())
	return ch, cancel, nil
}

func multiTokenStream(tokens ...string) StreamFunc {
	return func(msgs []llm.Message, _ string) (<-chan llm.StreamEvent, context.CancelFunc, error) {
		ch := make(chan llm.StreamEvent, len(tokens)+1)
		for _, t := range tokens {
			ch <- llm.StreamEvent{Token: t}
		}
		ch <- llm.StreamEvent{Done: true}
		close(ch)
		_, cancel := context.WithCancel(context.Background())
		return ch, cancel, nil
	}
}

func TestNew_InitialState(t *testing.T) {
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, mockStream, Wiring{})

	if m.state != stateInput {
		t.Fatalf("expected stateInput, got %d", m.state)
	}
	if m.ready {
		t.Fatal("model should not be ready before first WindowSizeMsg")
	}
}

func TestWindowResize_SetsReady(t *testing.T) {
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, mockStream, Wiring{})

	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	model := updated.(Model)

	if !model.ready {
		t.Fatal("model should be ready after WindowSizeMsg")
	}
	if model.width != 100 || model.height != 40 {
		t.Fatalf("unexpected dimensions: %dx%d", model.width, model.height)
	}
	// The viewport is the transcript, not the pane: the last column is the
	// scroll gutter's.
	if want := 100 - horizontalPadding*2 - components.ScrollGutterWidth; model.viewport.Width() != want {
		t.Fatalf("viewport width should be %d, got %d", want, model.viewport.Width())
	}
	// The vitals have a rail of their own at every framed width, so the row
	// they used to share with the keys is one the transcript gives up.
	expectedVPHeight := 40 - minDraftRows - (headerHeight + dividerHeight + bottomChromeHeight) - 1
	if model.viewport.Height() != expectedVPHeight {
		t.Fatalf("viewport height should be %d, got %d", expectedVPHeight, model.viewport.Height())
	}
}

func TestWindowResize_Subsequent(t *testing.T) {
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, mockStream, Wiring{})

	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	model := updated.(Model)

	updated2, _ := model.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
	model2 := updated2.(Model)

	if want := 60 - horizontalPadding*2 - components.ScrollGutterWidth; model2.viewport.Width() != want {
		t.Fatalf("viewport width should update to %d, got %d", want, model2.viewport.Width())
	}
	expectedH := 20 - minDraftRows - (headerHeight + dividerHeight + bottomChromeHeight) - 1
	if model2.viewport.Height() != expectedH {
		t.Fatalf("viewport height should be %d, got %d", expectedH, model2.viewport.Height())
	}
}

func TestViewBeforeReady(t *testing.T) {
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, mockStream, Wiring{})

	view := m.View().Content
	if !strings.Contains(view, "Initializing") {
		t.Fatalf("expected initializing text, got: %s", view)
	}
}

func TestWordWrap(t *testing.T) {
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, mockStream, Wiring{})

	input := "one two three four five six seven eight nine ten"
	wrapped := m.wordWrap(input, 20)

	for _, line := range strings.Split(wrapped, "\n") {
		if len(line) > 20 && !strings.Contains(line, " ") {
			continue
		}
		if len(line) > 25 {
			t.Fatalf("line too long: %q (%d chars)", line, len(line))
		}
	}
}

func TestWordWrap_PreservesNewlines(t *testing.T) {
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, mockStream, Wiring{})

	input := "line one\nline two\nline three"
	wrapped := m.wordWrap(input, 80)

	if !strings.Contains(wrapped, "line one\n") {
		t.Fatal("should preserve existing newlines")
	}
	if !strings.Contains(wrapped, "line two\n") {
		t.Fatal("should preserve existing newlines")
	}
}

// TestMarginProse_AWrappedNoticeKeepsTheGapAfterItsHead holds the grid's gap
// after a notice's act when the notice has to wrap: the head is kept whole,
// and only the detail after it is re-flowed.
func TestMarginProse_AWrappedNoticeKeepsTheGapAfterItsHead(t *testing.T) {
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, mockStream, Wiring{})
	for _, tc := range []struct{ text, head string }{
		{"✓ writer-1  approved · apply patch (+40 −40, 2 files)", "✓ writer-1  approved"},
		{failed("fetch", "the host refused the connection after three attempts"), "✗ fetch  the"},
	} {
		for _, width := range []int{24, 40, 53} {
			lines := strings.Split(ansi.Strip(m.marginProse(plainStyle, tc.text, width)), "\n")
			if len(lines) < 2 {
				t.Fatalf("%q at %d: want it wrapped, got %q", tc.text, width, lines)
			}
			if !strings.HasPrefix(lines[0], "  "+tc.head) {
				t.Errorf("%q at %d: first line %q does not keep the head %q whole", tc.text, width, lines[0], tc.head)
			}
			if got, want := strings.Join(strings.Fields(strings.Join(lines, " ")), " "),
				strings.Join(strings.Fields(tc.text), " "); got != want {
				t.Errorf("%q at %d: words %q, want %q", tc.text, width, got, want)
			}
			for _, l := range lines {
				if w := ansi.StringWidth(l); w > width {
					t.Errorf("%q at %d: line %q is %d wide", tc.text, width, l, w)
				}
			}
		}
	}
	if got := ansi.Strip(m.marginProse(plainStyle, "✓ writer-1  done", 60)); got != "  ✓ writer-1  done" {
		t.Errorf("a notice that fits: %q", got)
	}
}

func TestEmptyHistory_ShowsWelcome(t *testing.T) {
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, mockStream, Wiring{})
	m.width = 80

	content := m.renderHistory()
	if !strings.Contains(content, "ask for anything") {
		t.Fatalf("expected welcome message, got: %s", content)
	}
}

func TestMultiTurn_MessageAccumulation(t *testing.T) {
	stream := multiTokenStream("world")
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, stream, Wiring{})

	// Initialize with window size
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)

	// Simulate user typing "hello" and pressing enter
	m.input.SetValue("hello")
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(Model)

	if m.state != stateStreaming {
		t.Fatalf("expected stateStreaming, got %d", m.state)
	}
	if len(m.Messages()) != 2 {
		t.Fatalf("expected 2 messages (system+user), got %d", len(m.Messages()))
	}
	if m.Messages()[1].Content != "hello" {
		t.Fatalf("expected user message 'hello', got %q", m.Messages()[1].Content)
	}

	// Simulate stream started
	events, cancel, _ := stream(m.Messages(), llm.ToolChoiceAuto)
	updated, _ = m.Update(streamStartedMsg{events: events, cancel: cancel})
	m = updated.(Model)

	// Simulate token arrival
	updated, _ = m.Update(tokenMsg{text: "world"})
	m = updated.(Model)

	if m.streaming != "world" {
		t.Fatalf("expected streaming 'world', got %q", m.streaming)
	}

	// Simulate done
	updated, _ = m.Update(doneMsg{})
	m = updated.(Model)

	if m.state != stateInput {
		t.Fatalf("expected stateInput after done, got %d", m.state)
	}
	if len(m.Messages()) != 3 {
		t.Fatalf("expected 3 messages (system+user+assistant), got %d", len(m.Messages()))
	}
	if m.Messages()[2].Role != llm.RoleAssistant {
		t.Fatalf("expected assistant role, got %s", m.Messages()[2].Role)
	}
	if m.Messages()[2].Content != "world" {
		t.Fatalf("expected assistant content 'world', got %q", m.Messages()[2].Content)
	}
}

func TestMultiTurn_SecondExchange(t *testing.T) {
	callCount := 0
	stream := func(msgs []llm.Message, _ string) (<-chan llm.StreamEvent, context.CancelFunc, error) {
		callCount++
		var token string
		if callCount == 1 {
			token = "first response"
		} else {
			token = "second response"
		}
		ch := make(chan llm.StreamEvent, 2)
		ch <- llm.StreamEvent{Token: token}
		ch <- llm.StreamEvent{Done: true}
		close(ch)
		_, cancel := context.WithCancel(context.Background())
		return ch, cancel, nil
	}

	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, stream, Wiring{})

	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)

	// First turn
	m.input.SetValue("question one")
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(Model)

	events, cancel, _ := stream(m.Messages(), llm.ToolChoiceAuto)
	updated, _ = m.Update(streamStartedMsg{events: events, cancel: cancel})
	m = updated.(Model)

	updated, _ = m.Update(tokenMsg{text: "first response"})
	m = updated.(Model)
	updated, _ = m.Update(doneMsg{})
	m = updated.(Model)

	// Second turn
	m.input.SetValue("question two")
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(Model)

	if len(m.Messages()) != 4 {
		t.Fatalf("expected 4 messages before second stream, got %d", len(m.Messages()))
	}

	events, cancel, _ = stream(m.Messages(), llm.ToolChoiceAuto)
	updated, _ = m.Update(streamStartedMsg{events: events, cancel: cancel})
	m = updated.(Model)

	updated, _ = m.Update(tokenMsg{text: "second response"})
	m = updated.(Model)
	updated, _ = m.Update(doneMsg{})
	m = updated.(Model)

	if len(m.Messages()) != 5 {
		t.Fatalf("expected 5 messages after second turn, got %d", len(m.Messages()))
	}

	// Verify message order
	expected := []llm.Role{
		llm.RoleSystem,
		llm.RoleUser,
		llm.RoleAssistant,
		llm.RoleUser,
		llm.RoleAssistant,
	}
	for i, msg := range m.Messages() {
		if msg.Role != expected[i] {
			t.Fatalf("message %d: expected role %s, got %s", i, expected[i], msg.Role)
		}
	}
	if m.Messages()[4].Content != "second response" {
		t.Fatalf("expected 'second response', got %q", m.Messages()[4].Content)
	}
}

func TestStreaming_TokenByToken(t *testing.T) {
	stream := multiTokenStream("one", " two", " three")
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, stream, Wiring{})

	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)

	m.input.SetValue("go")
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(Model)

	events, cancel, _ := stream(m.Messages(), llm.ToolChoiceAuto)
	updated, _ = m.Update(streamStartedMsg{events: events, cancel: cancel})
	m = updated.(Model)

	// Token by token
	updated, _ = m.Update(tokenMsg{text: "one"})
	m = updated.(Model)
	if m.streaming != "one" {
		t.Fatalf("after first token, expected 'one', got %q", m.streaming)
	}

	updated, _ = m.Update(tokenMsg{text: " two"})
	m = updated.(Model)
	if m.streaming != "one two" {
		t.Fatalf("after second token, expected 'one two', got %q", m.streaming)
	}

	updated, _ = m.Update(tokenMsg{text: " three"})
	m = updated.(Model)
	if m.streaming != "one two three" {
		t.Fatalf("after third token, expected 'one two three', got %q", m.streaming)
	}

	updated, _ = m.Update(doneMsg{})
	m = updated.(Model)

	if m.Messages()[2].Content != "one two three" {
		t.Fatalf("final message content should be 'one two three', got %q", m.Messages()[2].Content)
	}
}

func TestStreaming_CancelPreservesPartial(t *testing.T) {
	stream := multiTokenStream("partial", " content")
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, stream, Wiring{})

	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)

	m.input.SetValue("go")
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(Model)

	events, cancel, _ := stream(m.Messages(), llm.ToolChoiceAuto)
	updated, _ = m.Update(streamStartedMsg{events: events, cancel: cancel})
	m = updated.(Model)

	// Receive one token, then cancel: the first press arms, the second acts.
	updated, _ = m.Update(tokenMsg{text: "partial"})
	m = updated.(Model)

	updated, _ = m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m = updated.(Model)

	if m.state != stateInput {
		t.Fatal("should return to input state after cancel")
	}
	// Partial content should be preserved in messages
	if len(m.Messages()) != 3 {
		t.Fatalf("expected 3 messages (partial response preserved), got %d", len(m.Messages()))
	}
	if m.Messages()[2].Content != "partial" {
		t.Fatalf("expected partial content preserved, got %q", m.Messages()[2].Content)
	}
}

func TestStreamError_ReturnsToInput(t *testing.T) {
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, mockStream, Wiring{})

	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)

	m.input.SetValue("go")
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(Model)

	updated, _ = m.Update(streamErrMsg{err: context.DeadlineExceeded})
	m = updated.(Model)

	if m.state != stateInput {
		t.Fatal("should return to input state after error")
	}
	// Error should not add a broken assistant message
	if len(m.Messages()) != 2 {
		t.Fatalf("expected 2 messages (no assistant added on error), got %d", len(m.Messages()))
	}
}

func TestExit_CtrlD(t *testing.T) {
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, mockStream, Wiring{})

	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)

	// The first press arms the quit window; the second quits.
	updated, _ = m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m = updated.(Model)
	if m.quitting {
		t.Fatal("a single Ctrl+C should arm, not quit")
	}
	updated, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m = updated.(Model)

	if !m.quitting {
		t.Fatal("Ctrl+C twice should set quitting")
	}
	if cmd == nil {
		t.Fatal("Ctrl+C twice should return a quit cmd")
	}
}

func TestExit_SlashCommands(t *testing.T) {
	for _, command := range []string{"/quit", "/exit", "/q"} {
		t.Run(command, func(t *testing.T) {
			msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
			m := New(msgs, mockStream, Wiring{})

			updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
			m = updated.(Model)

			m.input.SetValue(command)
			updated, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			m = updated.(Model)

			if !m.quitting {
				t.Fatalf("%s should set quitting", command)
			}
			if cmd == nil {
				t.Fatalf("%s should return a quit cmd", command)
			}
		})
	}
}

func TestExit_CtrlC_DuringStreaming_DoesNotQuit(t *testing.T) {
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, mockStream, Wiring{})

	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)

	m.input.SetValue("test")
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(Model)

	events, cancel, _ := mockStream(m.Messages(), llm.ToolChoiceAuto)
	updated, _ = m.Update(streamStartedMsg{events: events, cancel: cancel})
	m = updated.(Model)

	updated, _ = m.Update(tokenMsg{text: "partial"})
	m = updated.(Model)

	// Ctrl+C twice during streaming cancels but does not quit
	updated, _ = m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m = updated.(Model)

	if m.quitting {
		t.Fatal("Ctrl+C during streaming should cancel, not quit")
	}
	if m.state != stateInput {
		t.Fatal("should return to input after cancel")
	}
}

func TestExit_CtrlC_DuringInput_Quits(t *testing.T) {
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, mockStream, Wiring{})

	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)

	// Two presses: the first arms the quit window, the second quits.
	updated, _ = m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m = updated.(Model)
	updated, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m = updated.(Model)

	if !m.quitting {
		t.Fatal("Ctrl+C twice during input should quit")
	}
	if cmd == nil {
		t.Fatal("Ctrl+C twice during input should return quit cmd")
	}
}

func TestExit_SlashQuit_DuringStreaming_CancelsAndQuits(t *testing.T) {
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	cancelled := false
	stream := func(msgs []llm.Message, _ string) (<-chan llm.StreamEvent, context.CancelFunc, error) {
		ch := make(chan llm.StreamEvent, 2)
		ch <- llm.StreamEvent{Token: "data"}
		ch <- llm.StreamEvent{Done: true}
		close(ch)
		_, cancel := context.WithCancel(context.Background())
		wrappedCancel := func() {
			cancelled = true
			cancel()
		}
		return ch, wrappedCancel, nil
	}

	m := New(msgs, stream, Wiring{})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)

	m.input.SetValue("go")
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(Model)

	events, cancel, _ := stream(m.Messages(), llm.ToolChoiceAuto)
	updated, _ = m.Update(streamStartedMsg{events: events, cancel: cancel})
	m = updated.(Model)

	// Now type /quit — this won't work mid-stream since input is disabled,
	// but verify the slash command logic works from input state
	// First cancel streaming (two presses) to get back to input
	updated, _ = m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m = updated.(Model)

	// Now /quit from input state
	m.input.SetValue("/quit")
	updated, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(Model)

	if !m.quitting {
		t.Fatal("/quit should set quitting")
	}
	if cmd == nil {
		t.Fatal("/quit should return quit cmd")
	}
	_ = cancelled
}

func TestRequestStream_SendsFullConversation(t *testing.T) {
	var receivedMsgs []llm.Message
	stream := func(msgs []llm.Message, _ string) (<-chan llm.StreamEvent, context.CancelFunc, error) {
		receivedMsgs = make([]llm.Message, len(msgs))
		copy(receivedMsgs, msgs)
		ch := make(chan llm.StreamEvent, 1)
		ch <- llm.StreamEvent{Done: true}
		close(ch)
		_, cancel := context.WithCancel(context.Background())
		return ch, cancel, nil
	}

	msgs := []llm.Message{
		{Role: llm.RoleSystem, Content: "sys"},
		{Role: llm.RoleUser, Content: "first"},
		{Role: llm.RoleAssistant, Content: "reply"},
	}
	m := New(msgs, stream, Wiring{})

	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)

	m.input.SetValue("second")
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(Model)

	// Execute the cmd returned by requestStream
	cmd := m.requestStream()
	cmdMsg := cmd()
	if run, ok := cmdMsg.(streamMsg); ok {
		cmdMsg = run.msg
	}

	// The streamStartedMsg means it called our stream func
	if _, ok := cmdMsg.(streamStartedMsg); !ok {
		if _, ok := cmdMsg.(doneMsg); !ok {
			t.Fatalf("unexpected msg type: %T", cmdMsg)
		}
	}

	// Verify the stream received the full conversation
	if len(receivedMsgs) != 4 {
		t.Fatalf("stream should receive full conversation (4 msgs), got %d", len(receivedMsgs))
	}
	if receivedMsgs[3].Content != "second" {
		t.Fatalf("last message should be 'second', got %q", receivedMsgs[3].Content)
	}
}

// execToolLoop feeds a toolCallsMsg through the async tool-execution flow:
// Update returns a cmd that runs the tools, whose toolResultsMsg is fed back.
func execToolLoop(t *testing.T, m Model, msg toolCallsMsg) (Model, tea.Cmd) {
	t.Helper()
	updated, cmd := m.Update(msg)
	m = updated.(Model)
	if cmd == nil {
		t.Fatal("expected tool execution cmd")
	}
	res := cmdMsg(t, cmd)
	if _, ok := res.(toolResultsMsg); !ok {
		t.Fatalf("expected toolResultsMsg, got %T", res)
	}
	updated, cmd = m.Update(res)
	return updated.(Model), cmd
}

func TestToolCallLoop_SingleToolCall(t *testing.T) {
	callCount := 0
	stream := func(msgs []llm.Message, _ string) (<-chan llm.StreamEvent, context.CancelFunc, error) {
		callCount++
		ch := make(chan llm.StreamEvent, 2)
		if callCount == 1 {
			ch <- llm.StreamEvent{
				ToolCalls: []llm.ToolCall{
					{ID: "call_1", Name: "read_file", Arguments: `{"path":"test.go"}`},
				},
				Done: true,
			}
		} else {
			ch <- llm.StreamEvent{Token: "file contents are good"}
			ch <- llm.StreamEvent{Done: true}
		}
		close(ch)
		_, cancel := context.WithCancel(context.Background())
		return ch, cancel, nil
	}

	executor := func(ctx context.Context, name string, args json.RawMessage) (string, error) {
		if name != "read_file" {
			t.Fatalf("unexpected tool name: %s", name)
		}
		return "package main", nil
	}

	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, stream, Wiring{Executor: executor})

	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)

	m.input.SetValue("read test.go")
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(Model)

	// Stream starts, returns tool call
	events, cancel, _ := stream(m.Messages(), llm.ToolChoiceAuto)
	_ = cancel
	updated, _ = m.Update(streamStartedMsg{events: events, cancel: cancel})
	m = updated.(Model)

	// waitForEvent yields toolCallsMsg
	var cmd tea.Cmd
	m, cmd = execToolLoop(t, m, toolCallsMsg{calls: []llm.ToolCall{
		{ID: "call_1", Name: "read_file", Arguments: `{"path":"test.go"}`},
	}})

	// Should have: system, user, assistant(tool calls), tool result
	if len(m.Messages()) != 4 {
		t.Fatalf("expected 4 messages after tool execution, got %d", len(m.Messages()))
	}
	if m.Messages()[2].Role != llm.RoleAssistant {
		t.Fatalf("expected assistant message, got %s", m.Messages()[2].Role)
	}
	if len(m.Messages()[2].ToolCalls) != 1 {
		t.Fatalf("expected 1 tool call on assistant msg, got %d", len(m.Messages()[2].ToolCalls))
	}
	if m.Messages()[3].Role != llm.RoleTool {
		t.Fatalf("expected tool message, got %s", m.Messages()[3].Role)
	}
	if m.Messages()[3].Content != "package main" {
		t.Fatalf("expected tool result 'package main', got %q", m.Messages()[3].Content)
	}
	if m.Messages()[3].ToolCallID != "call_1" {
		t.Fatalf("expected tool call ID 'call_1', got %q", m.Messages()[3].ToolCallID)
	}

	// The cmd should be a requestStream (re-stream)
	if cmd == nil {
		t.Fatal("expected non-nil cmd to re-stream after tool execution")
	}
}

func TestToolCallLoop_MultipleToolCalls(t *testing.T) {
	executor := func(ctx context.Context, name string, args json.RawMessage) (string, error) {
		switch name {
		case "read_file":
			return "file content", nil
		case "list_directory":
			return "dir: src\nfile: main.go", nil
		default:
			return "", nil
		}
	}

	msgs := []llm.Message{
		{Role: llm.RoleSystem, Content: "sys"},
		{Role: llm.RoleUser, Content: "check stuff"},
	}
	m := New(msgs, mockStream, Wiring{Executor: executor})

	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)
	m.state = stateStreaming

	m, _ = execToolLoop(t, m, toolCallsMsg{calls: []llm.ToolCall{
		{ID: "call_1", Name: "read_file", Arguments: `{"path":"a.go"}`},
		{ID: "call_2", Name: "list_directory", Arguments: `{"path":"."}`},
	}})

	// system, user, assistant(2 tool calls), tool_result_1, tool_result_2
	if len(m.Messages()) != 5 {
		t.Fatalf("expected 5 messages, got %d", len(m.Messages()))
	}
	if m.Messages()[3].Content != "file content" {
		t.Errorf("expected first tool result 'file content', got %q", m.Messages()[3].Content)
	}
	if m.Messages()[3].ToolCallID != "call_1" {
		t.Errorf("expected tool call ID 'call_1', got %q", m.Messages()[3].ToolCallID)
	}
	if m.Messages()[4].Content != "dir: src\nfile: main.go" {
		t.Errorf("expected second tool result, got %q", m.Messages()[4].Content)
	}
	if m.Messages()[4].ToolCallID != "call_2" {
		t.Errorf("expected tool call ID 'call_2', got %q", m.Messages()[4].ToolCallID)
	}
}

func TestToolCallLoop_TextBeforeToolCall(t *testing.T) {
	executor := func(ctx context.Context, name string, args json.RawMessage) (string, error) {
		return "result", nil
	}

	msgs := []llm.Message{
		{Role: llm.RoleSystem, Content: "sys"},
		{Role: llm.RoleUser, Content: "hi"},
	}
	m := New(msgs, mockStream, Wiring{Executor: executor})

	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)
	m.state = stateStreaming
	m.streaming = "Let me check that."

	m, _ = execToolLoop(t, m, toolCallsMsg{calls: []llm.ToolCall{
		{ID: "call_1", Name: "read_file", Arguments: `{"path":"x.go"}`},
	}})

	// The assistant message should contain both text and tool calls
	assistant := m.Messages()[2]
	if assistant.Content != "Let me check that." {
		t.Errorf("expected assistant text preserved, got %q", assistant.Content)
	}
	if len(assistant.ToolCalls) != 1 {
		t.Fatalf("expected 1 tool call, got %d", len(assistant.ToolCalls))
	}
}

func TestToolCallLoop_ExecutorError(t *testing.T) {
	executor := func(ctx context.Context, name string, args json.RawMessage) (string, error) {
		return "", errors.New("executor failed")
	}

	msgs := []llm.Message{
		{Role: llm.RoleSystem, Content: "sys"},
		{Role: llm.RoleUser, Content: "hi"},
	}
	m := New(msgs, mockStream, Wiring{Executor: executor})

	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)
	m.state = stateStreaming

	m, _ = execToolLoop(t, m, toolCallsMsg{calls: []llm.ToolCall{
		{ID: "call_1", Name: "bad_tool", Arguments: `{}`},
	}})

	// Tool result should contain error prefix
	toolResult := m.Messages()[3]
	if !strings.HasPrefix(toolResult.Content, "error:") {
		t.Errorf("expected error in tool result, got %q", toolResult.Content)
	}
}

func TestToolCallLoop_NoExecutor(t *testing.T) {
	msgs := []llm.Message{
		{Role: llm.RoleSystem, Content: "sys"},
		{Role: llm.RoleUser, Content: "hi"},
	}
	m := New(msgs, mockStream, Wiring{})

	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)
	m.state = stateStreaming

	m, _ = execToolLoop(t, m, toolCallsMsg{calls: []llm.ToolCall{
		{ID: "call_1", Name: "read_file", Arguments: `{"path":"x"}`},
	}})

	toolResult := m.Messages()[3]
	if !strings.Contains(toolResult.Content, "no tool executor") {
		t.Errorf("expected 'no tool executor' error, got %q", toolResult.Content)
	}
}

func TestWaitForEvent_ToolCalls(t *testing.T) {
	ch := make(chan llm.StreamEvent, 1)
	ch <- llm.StreamEvent{
		ToolCalls: []llm.ToolCall{
			{ID: "call_1", Name: "search", Arguments: `{"pattern":"TODO"}`},
		},
		Done: true,
	}
	close(ch)

	cmd := waitForEvent(ch)
	msg := cmd()

	tcMsg, ok := msg.(toolCallsMsg)
	if !ok {
		t.Fatalf("expected toolCallsMsg, got %T", msg)
	}
	if len(tcMsg.calls) != 1 {
		t.Fatalf("expected 1 tool call, got %d", len(tcMsg.calls))
	}
	if tcMsg.calls[0].Name != "search" {
		t.Errorf("expected name 'search', got %q", tcMsg.calls[0].Name)
	}
}

func TestResize_RewrapsHistory(t *testing.T) {
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, mockStream, Wiring{})

	updated, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m = updated.(Model)

	long := strings.Repeat("word ", 30) // ~150 chars, wraps differently at each width
	m.appendEntry(entry{kind: entryUser, text: strings.TrimSpace(long)})

	wide := m.renderHistory()
	updated, _ = m.Update(tea.WindowSizeMsg{Width: 40, Height: 30})
	m = updated.(Model)
	narrow := m.renderHistory()

	if wide == narrow {
		t.Fatal("history should re-wrap after resize")
	}
	for _, line := range strings.Split(narrow, "\n") {
		if lipglossWidth(line) > 40 {
			t.Fatalf("line exceeds narrow width after resize: %q", line)
		}
	}
}

// lipglossWidth is the widest visible line of s.
//
// It counts cells, not runes. Counting runes agreed with the answer only
// while the rows it measured were unstyled: once a row carries escapes —
// which every rendered row does — a thirty-column line of prose measures
// seventy and the check fails on the colour rather than on the width.
func lipglossWidth(s string) int {
	w := 0
	for _, line := range strings.Split(s, "\n") {
		if l := ansi.StringWidth(line); l > w {
			w = l
		}
	}
	return w
}

func TestWaitForEvent_BatchesBufferedTokens(t *testing.T) {
	ch := make(chan llm.StreamEvent, 4)
	ch <- llm.StreamEvent{Token: "a"}
	ch <- llm.StreamEvent{Token: "b"}
	ch <- llm.StreamEvent{Token: "c"}
	ch <- llm.StreamEvent{Done: true}
	close(ch)

	msg := waitForEvent(ch)()
	tm, ok := msg.(tokenMsg)
	if !ok {
		t.Fatalf("expected tokenMsg, got %T", msg)
	}
	if tm.text != "abc" {
		t.Fatalf("expected batched 'abc', got %q", tm.text)
	}
	if _, ok := tm.final.(doneMsg); !ok {
		t.Fatalf("expected final doneMsg carried with batch, got %T", tm.final)
	}
}

func TestWaitForEvent_BatchDeliveredThroughUpdate(t *testing.T) {
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, mockStream, Wiring{})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)
	m.state = stateStreaming

	updated, _ = m.Update(tokenMsg{text: "abc", final: doneMsg{}})
	m = updated.(Model)

	if m.state != stateInput {
		t.Fatal("carried doneMsg should finish streaming")
	}
	if got := m.Messages()[len(m.Messages())-1].Content; got != "abc" {
		t.Fatalf("expected assistant content 'abc', got %q", got)
	}
}

func TestSlashCommand_NoDB_StillHandled(t *testing.T) {
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, mockStream, Wiring{})

	for _, cmd := range []string{"/save x", "/load x", "/chats"} {
		handled, result := m.handleSlashCommand(cmd)
		if !handled {
			t.Fatalf("%s should be handled even without a DB (not sent to the LLM)", cmd)
		}
		if !strings.Contains(result, "unavailable") {
			t.Fatalf("%s should report persistence unavailable, got %q", cmd, result)
		}
	}
}

func TestCancelDuringToolRun_IgnoresStaleResults(t *testing.T) {
	executor := func(ctx context.Context, name string, args json.RawMessage) (string, error) {
		return "slow result", nil
	}
	msgs := []llm.Message{
		{Role: llm.RoleSystem, Content: "sys"},
		{Role: llm.RoleUser, Content: "hi"},
	}
	m := New(msgs, mockStream, Wiring{Executor: executor})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)
	m.state = stateStreaming

	updated, cmd := m.Update(toolCallsMsg{calls: []llm.ToolCall{
		{ID: "call_1", Name: "read_file", Arguments: `{"path":"x"}`},
	}})
	m = updated.(Model)

	// User cancels while the tool is still running: arm, then act.
	updated, _ = m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m = updated.(Model)

	if m.state != stateInput {
		t.Fatal("cancel during tool run should return to input")
	}
	// Pending call must have a synthetic result so the conversation stays valid.
	last := m.Messages()[len(m.Messages())-1]
	if last.Role != llm.RoleTool || last.ToolCallID != "call_1" {
		t.Fatalf("expected synthetic tool result for pending call, got role=%s id=%s", last.Role, last.ToolCallID)
	}
	before := len(m.Messages())

	// The stale result arrives after cancel and must be ignored.
	updated, restream := m.Update(cmd())
	m = updated.(Model)
	if len(m.Messages()) != before {
		t.Fatal("stale tool results should be ignored after cancel")
	}
	if restream != nil {
		t.Fatal("stale tool results should not trigger a re-stream")
	}
}

// /help lists what this session can do and not what shhh can do. A session
// with nowhere to save has no /save row, and the reader is not sent to a
// command that would answer that it is unavailable.
func TestSlashHelp_ListsWhatThisSessionCanDo(t *testing.T) {
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, mockStream, Wiring{})

	handled, result := m.handleSlashCommand("/help")
	if !handled {
		t.Fatal("/help should be handled")
	}
	for _, want := range []string{"/clear", "/exit"} {
		if !strings.Contains(result, want) {
			t.Errorf("help should mention %s", want)
		}
	}
	for _, gone := range []string{"\n  /save", "\n  /load", "\n  /chats"} {
		if strings.Contains(result, gone) {
			t.Errorf("a session with no store should not offer %s", strings.TrimSpace(gone))
		}
	}

	db, err := storage.OpenPath(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	saved := New(msgs, mockStream, Wiring{DB: db})
	_, stored := saved.handleSlashCommand("/help")
	for _, want := range []string{"\n  /save", "\n  /load", "\n  /chats"} {
		if !strings.Contains(stored, want) {
			t.Errorf("a session with a store should offer %s", strings.TrimSpace(want))
		}
	}
}

func TestSlashClear_ResetsConversation(t *testing.T) {
	msgs := []llm.Message{
		{Role: llm.RoleSystem, Content: "sys"},
		{Role: llm.RoleUser, Content: "hi"},
		{Role: llm.RoleAssistant, Content: "hello"},
	}
	m := New(msgs, mockStream, Wiring{})
	m.appendEntry(entry{kind: entryUser, text: "hi"})
	m.appendEntry(entry{kind: entryAssistant, text: "hello"})
	m.contextTokens = 500
	m.turnCount = 4

	m = sendText(t, m, "/clear")

	if len(m.Messages()) != 1 || m.Messages()[0].Role != llm.RoleSystem {
		t.Fatalf("expected only system message to survive /clear, got %d messages", len(m.Messages()))
	}
	// The row the new session opens on, and nothing of the conversation it
	// left behind.
	if len(m.transcript) != 1 || m.transcript[0].kind != entrySystem {
		t.Fatalf("the new session opens on its own row, got %+v", m.transcript)
	}
	if m.contextTokens != 0 {
		t.Fatal("context estimate should reset after /clear")
	}
	if m.turnCount != 0 {
		t.Fatalf("turns are numbered from one again, got %d", m.turnCount)
	}
}

// The session boundary. /new is not the old session with an emptied
// transcript: the conversation is left whole in the slot it was written to,
// the host closes one record and opens another, and everything the session
// had counted starts from nothing.
func TestNewSession_LeavesTheOldConversationWholeAndStartsAnother(t *testing.T) {
	db, err := storage.OpenPath(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var linked []string
	hostCalls := 0
	m := New([]llm.Message{{Role: llm.RoleSystem, Content: "sys"}}, mockStream, Wiring{
		DB:       db,
		Observer: observe.Observer{Session: func(name string) { linked = append(linked, name) }},
		NewSession: func() SessionStart {
			hostCalls++
			return SessionStart{Prompt: "rebuilt", Resume: "shhh code --continue", ProjectTokens: 120}
		},
	})
	m = sendText(t, m, "first session")
	updated, _ := m.Update(tokenMsg{text: "one"})
	m = updated.(Model)
	m = finishTurn(t, m)
	m.changes.Add(m.turnCount, changeset.Record{
		Path: "a.go", Before: "one\n", After: "two\n", BeforeExists: true, AfterExists: true,
	})
	left := m.sessionName

	notes, save := m.startNewSession()
	if save == nil {
		t.Fatal("the conversation being left behind should be written down")
	}
	save()

	kept, err := db.LoadChat(left)
	if err != nil || len(kept) != 3 {
		t.Fatalf("the old slot should hold the whole conversation, got %d messages, err=%v", len(kept), err)
	}
	if m.sessionName == left {
		t.Fatal("the new conversation needs a slot of its own")
	}
	if hostCalls != 1 {
		t.Fatalf("the host's half of the boundary should run once, ran %d times", hostCalls)
	}
	msgs := m.Messages()
	if len(msgs) != 1 || msgs[0].Content != "rebuilt" {
		t.Fatalf("the new session starts on the prompt the host built, got %+v", msgs)
	}
	// What the instruction files in that prompt cost is a measurement of it,
	// so it arrives with it rather than standing from the last build.
	if m.projectTokens != 120 {
		t.Fatalf("the occupancy breakdown should describe the prompt just built, got %d", m.projectTokens)
	}
	if m.turnCount != 0 {
		t.Fatalf("turns start from one again, got %d", m.turnCount)
	}
	if files, _, _ := m.changes.Totals(); files != 0 {
		t.Fatalf("the changeset belongs to the conversation that made it, got %d files", files)
	}
	if got := m.sessionSpend(); got.In != 0 || got.Out != 0 {
		t.Fatalf("the rail's spend starts over, got %+v", got)
	}
	// The row where the exit banner would have been: what was left, and how
	// to get back to it, in the grid's own two fields.
	if len(notes) != 1 || notes[0].notice == nil {
		t.Fatalf("the boundary leaves one row behind, got %+v", notes)
	}
	row := *notes[0].notice
	if row.Subject != left || !strings.Contains(row.Outcome, "shhh code --continue") {
		t.Fatalf("the row should name the slot and the command that reopens it, got %+v", row)
	}
	// And the new row in the record is linked to the new slot, so neither
	// conversation is counted under the other's.
	if len(linked) == 0 || linked[len(linked)-1] != m.sessionName {
		t.Fatalf("the new slot should be reported to the record, got %v", linked)
	}
}

// The slot being left is not given back while a save is on its way to it. A
// claim is given back by deleting the row nothing has written to, and for a
// session whose first save is the boundary's own that row is the one the save
// is about to write into — the store would have to put it back, without the
// claim that settles a collision, for the length of the write.
func TestNewSession_KeepsTheSlotItIsStillSavingInto(t *testing.T) {
	db, err := storage.OpenPath(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	m := New([]llm.Message{{Role: llm.RoleSystem, Content: "sys"}}, mockStream, Wiring{DB: db})
	m = sendText(t, m, "first session")
	updated, _ := m.Update(tokenMsg{text: "one"})
	m = updated.(Model)
	// Nothing has been written to the slot yet: this session's first save is
	// the one the boundary makes.
	left := m.sessionName

	_, save := m.startNewSession()
	if save == nil {
		t.Fatal("there is a conversation to save")
	}
	// Asking for the same name again is how the store reports the claim: a
	// name that is taken comes back counted.
	if again, err := db.ClaimChatSlot(left); err != nil || again == left {
		t.Fatalf("the slot being saved into should still be claimed, got %q (err=%v)", again, err)
	}
	save()
	// The system prompt and the turn that was asked: what the session had
	// said by the time the boundary took it.
	if kept, err := db.LoadChat(left); err != nil || len(kept) != 2 {
		t.Fatalf("the save should land in the slot it named, got %d messages, err=%v", len(kept), err)
	}
}

// heldScreensModel is a coding session every screen a register row holds can
// open on: a backlog, a notebook with a note in it, the ledger of what it
// read, a settings opener, a reading taken, a working list declared and a
// turn run.
func heldScreensModel(t *testing.T) Model {
	t.Helper()
	h := newFakeConfigHost()
	m := todoModel(t, todoTestRoot(t))
	m.wiring.Notebook = notebook.New(nil)
	m.bindNotebook()
	m.wiring.Sources = web.NewLedger(nil)
	m.bindSources()
	m.wiring.ConfigScreen = func([]string) (ConfigSession, error) { return h.session(), nil }
	m.summary.writer = reading.NewSummarizer(&readingProvider{text: "Reading."}, reading.SummaryConfig{
		Model: "fast", IntervalRounds: 10, MinGap: -1,
	})
	_, _, _ = m.wiring.Notebook.Write(notebook.Orchestrator, "The freeze is the target", "better, not wider")
	m.wiring.Gate, m.alertMemo = Gate{Manage: func([]string) string { return "" }, Flakes: func() ([]storage.Flake, error) {
		return []storage.Flake{{Suite: "default", Check: "test", Command: "make test", Seen: 2}}, nil
	}}, &alertMemo{}
	m.patterns.cfg, m.patterns.wording = new(proposalRecorder).patterns(t), -1
	m.start = &StartInfo{Trust: Trust{ReviewPane: func() TrustReview {
		return TrustReview{Screen: trustreview.New(trustreview.Reading{Root: "~/src/webapp"})}
	}}}
	landReading(&m, reading.SummaryVerdict{Text: "Reading the loop.", State: reading.SummaryOnTarget, Round: 3})
	m.workSteps = stepsCalled(t, `{"steps":[{"title":"Locate the round accounting."},{"title":"Patch the limit"}]}`)
	m.transcript = append(m.transcript,
		entry{kind: entryUser, text: "raise the cap", turn: 1},
		entry{kind: entryTurnClose, turn: 1, close: &components.TurnClose{State: components.TurnDone, Elapsed: "9.0s"}})
	m.turnCount = 1
	return m
}

// heldStates is every state whose register row holds its screen, in order.
func heldStates() []state {
	var held []state
	for s, o := range overlays() {
		if o.holds {
			held = append(held, s)
		}
	}
	slices.Sort(held)
	return held
}

// The screens a register row holds are what the Model's field count no longer
// sees, so the boundary is what stands in for it: every one of them is opened
// through the command the row declares, left standing behind the next, and
// the session boundary has to take them all. A screen that stored its state
// under a row that does not say it holds one fails here too, since nothing
// else would know to look for it.
func TestNewSession_TakesEveryHeldScreenWithIt(t *testing.T) {
	m := heldScreensModel(t)
	held := heldStates()
	if len(held) == 0 {
		t.Fatal("no register row holds a screen")
	}
	for _, s := range held {
		name := overlays()[s].command
		if s == stateReading {
			// The reading has a command per tab; any of them puts it up.
			name = readingTabs()[tabTurns].command
		}
		c, ok := commands()[name]
		if !ok || c.open == nil {
			t.Fatalf("state %d holds a screen and no command opens it", s)
		}
		args := overlays()[s].commandArgs
		if s == stateEditor {
			// The pane opens a file, so its command is given one.
			args = []string{editFixture(t)}
		}
		next, _ := c.open(m, append([]string{name}, args...))
		m = next.(Model)
		if m.state != s || m.screens[s] == nil {
			t.Fatalf("%s did not put its own screen up: state=%d, held=%v", name, m.state, m.screens[s])
		}
	}
	for s := range m.screens {
		if !overlays()[s].holds {
			t.Errorf("state %d keeps a screen and its register row does not say it holds one", s)
		}
	}
	if len(m.screens) != len(held) {
		t.Fatalf("opening every held screen left %d standing, want %d", len(m.screens), len(held))
	}
	m.leaveSurface()

	m.startNewSession()
	for s := range m.screens {
		t.Errorf("the session boundary left state %d's screen standing", s)
	}
}

// The one screen that has the reader in front of it is not pulled out from
// under them: a sprint crosses the boundary between two items while the board
// may be up, and a surface with its state gone would draw nothing.
func TestNewSession_KeepsTheScreenInFrontOfTheReader(t *testing.T) {
	m := heldScreensModel(t)
	next, _ := m.openTodoScreen()
	m = next.(Model)
	next, _ = m.openReadingTab(tabSteps)
	m = next.(Model)

	m.startNewSession()
	if !onTab(m, tabSteps) || m.screens.steps() == nil {
		t.Fatalf("the screen on show should survive the boundary, state=%d", m.state)
	}
	if m.screens.backlog() != nil || len(m.screens) != 1 {
		t.Fatalf("only the screen on show survives the boundary, held %d", len(m.screens))
	}
}

// A Model is a value and every copy of one shares a map, so the held screens
// are written copy-on-write: what one copy opens or closes is its own.
func TestHeldScreensAreEachModelsOwn(t *testing.T) {
	backlog := &components.BacklogScreen{}
	a := heldScreens(nil).with(stateBacklog, backlog)
	b := a.without(stateBacklog)
	c := a.with(stateReading, &readingScreen{held: map[readingTab]any{tabTurns: &components.TurnsScreen{}}})
	if a.backlog() != backlog || a.turns() != nil {
		t.Fatalf("the original moved under its copies: %v", a)
	}
	if b.backlog() != nil || c.backlog() != backlog || c.turns() == nil {
		t.Fatalf("a copy did not get its own change: without=%v with=%v", b, c)
	}
}

// A boundary is never crossed mid-turn. Both states in which a turn is not
// over — streaming, and parked at a round boundary — answer with the question
// quitting asks, because what a yes costs is the same in both.
func TestNewSession_OverATurnThatIsNotOverAsksFirst(t *testing.T) {
	for _, tc := range []struct {
		name  string
		build func(*testing.T) Model
	}{
		{"streaming", func(t *testing.T) Model { return workingModel(t) }},
		{"held", heldModel},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := tc.build(t)
			before := len(m.Messages())
			slot := m.sessionName

			m = sendText(t, m, "/new")

			if m.state != stateQuitConfirm || m.quitAsk == nil {
				t.Fatalf("the boundary should ask before it is crossed, state=%d", m.state)
			}
			if !strings.Contains(m.quitAsk.Prompt, "new session") {
				t.Fatalf("the question should name what it would do, got %q", m.quitAsk.Prompt)
			}
			if len(m.Messages()) != before || m.sessionName != slot {
				t.Fatal("nothing may change while the question is up")
			}

			// No changes nothing: the turn underneath never stopped.
			declined, _ := m.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
			m = declined.(Model)
			if m.sessionName != slot || len(m.Messages()) != before {
				t.Fatal("declining should leave the session exactly as it was")
			}
		})
	}
}

// And yes crosses it: the turn is cancelled the way the cancel chord cancels
// one, and the session comes out the other side new.
// isSessionBoundary reports whether an entry is the row a session boundary
// opens the new conversation on. It is asked by name because the row is a
// row on the grid and not a sentence: there is no prose to match a substring
// against, and every test that used to look for one would otherwise look for
// it a different way.
func isSessionBoundary(e entry) bool {
	return e.kind == entrySystem && e.notice != nil && e.notice.Verb == newSessionVerb
}

func TestNewSession_ConfirmedMidTurnCancelsAndCrosses(t *testing.T) {
	m := workingModel(t)
	m = sendText(t, m, "/new")

	updated, _ := m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	m = updated.(Model)

	if m.state == stateQuitConfirm {
		t.Fatal("the question should be answered")
	}
	if m.turnState() != stateInput {
		t.Fatalf("the running turn should have been cancelled, state %d", m.turnState())
	}
	if len(m.Messages()) != 1 {
		t.Fatalf("the new conversation is the system prompt and nothing else, got %d", len(m.Messages()))
	}
	if last := m.transcript[len(m.transcript)-1]; !isSessionBoundary(last) {
		t.Fatalf("the new session opens on its own row, got %+v", last)
	}
}

func TestSlashUnknown_Handled(t *testing.T) {
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, mockStream, Wiring{})

	handled, result := m.handleSlashCommand("/bogus")
	if !handled {
		t.Fatal("unknown slash command should be intercepted")
	}
	// The doors are the palette for commands and the key list for keys, the
	// two surfaces that answer now; /help's sheet is a row neither opens.
	for _, door := range []string{keys.Bracket(keys.Draft.Palette) + " lists the commands", keys.Bracket(keys.Draft.KeyList) + " the keys"} {
		if !strings.Contains(result, door) {
			t.Fatalf("unknown-command message should name %q, got %q", door, result)
		}
	}
	if strings.Contains(result, "/help") {
		t.Fatalf("unknown-command message still points at /help: %q", result)
	}

	// A path is not a command.
	if handled, _ := m.handleSlashCommand("/etc/hosts is weird"); handled {
		t.Fatal("a path should fall through to the LLM")
	}
}

func TestStatusBar_ShowsModelAndContext(t *testing.T) {
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, mockStream, Wiring{ModelName: "gpt-4o"})
	m.accumulateUsage(&llm.Usage{PromptTokens: 1500, CompletionTokens: 300})

	bar := m.renderStatusBar(120)
	if strings.Contains(bar, "gpt-4o") {
		t.Error("the model is the header's, not the status bar's")
	}
	// No pricing table here, so the window comes from the model family
	//: 1500 of gpt-4o's 128k ≈ 1% on the context meter.
	if !strings.Contains(bar, "ctx ") || !strings.Contains(bar, "1%") {
		t.Errorf("status bar should show the context meter, got %q", bar)
	}
	if !strings.Contains(bar, "↑1.5k ↓300") {
		t.Errorf("status bar should show the usage segment, got %q", bar)
	}

	// The header names the model even before any usage arrives.
	empty := New(msgs, mockStream, Wiring{ModelName: "gpt-4o"})
	if !strings.Contains(empty.headerRow(80), "gpt-4o") {
		t.Error("the header should name the model before the first response")
	}
}

func sendText(t *testing.T, m Model, text string) Model {
	t.Helper()
	m.input.SetValue(text)
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	return updated.(Model)
}

func TestInputHistory_RecallWithArrows(t *testing.T) {
	stream := multiTokenStream("ok")
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, stream, Wiring{})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)

	m = sendText(t, m, "first question")
	updated, _ = m.Update(doneMsg{})
	m = updated.(Model)
	m = sendText(t, m, "second question")
	updated, _ = m.Update(doneMsg{})
	m = updated.(Model)

	// Up recalls most recent first.
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	m = updated.(Model)
	if m.input.Value() != "second question" {
		t.Fatalf("expected 'second question', got %q", m.input.Value())
	}
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	m = updated.(Model)
	if m.input.Value() != "first question" {
		t.Fatalf("expected 'first question', got %q", m.input.Value())
	}

	// Down walks forward and clears past the newest entry.
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = updated.(Model)
	if m.input.Value() != "second question" {
		t.Fatalf("expected 'second question' going down, got %q", m.input.Value())
	}
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = updated.(Model)
	if m.input.Value() != "" {
		t.Fatalf("expected empty input past newest entry, got %q", m.input.Value())
	}
}

func TestInputHistory_UpIgnoredWhenDraftPresent(t *testing.T) {
	stream := multiTokenStream("ok")
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, stream, Wiring{})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)

	m = sendText(t, m, "earlier input")
	updated, _ = m.Update(doneMsg{})
	m = updated.(Model)

	m.input.SetValue("my draft")
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	m = updated.(Model)
	if m.input.Value() != "my draft" {
		t.Fatalf("up with a non-empty draft should not clobber it, got %q", m.input.Value())
	}
}

func TestEsc_KeepsInput(t *testing.T) {
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, mockStream, Wiring{})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)

	m.input.SetValue("half-typed thought")
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = updated.(Model)
	if m.input.Value() != "half-typed thought" {
		t.Fatalf("Esc should keep input, got %q", m.input.Value())
	}
}

func TestCtrlC_ClearsNonEmptyInputBeforeQuitting(t *testing.T) {
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, mockStream, Wiring{})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)

	m.input.SetValue("oops")
	updated, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m = updated.(Model)
	if m.quitting {
		t.Fatal("Ctrl+C with a draft should clear it, not quit")
	}
	if m.input.Value() != "" {
		t.Fatalf("Ctrl+C should clear the draft, got %q", m.input.Value())
	}
	_ = cmd

	// The second press arms the quit window; the third quits.
	updated, _ = m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m = updated.(Model)
	if m.quitting {
		t.Fatal("Ctrl+C on empty input should arm, not quit")
	}
	updated, cmd = m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m = updated.(Model)
	if !m.quitting || cmd == nil {
		t.Fatal("Ctrl+C twice on empty input should quit")
	}
}

func runCapableModel(response string) Model {
	msgs := []llm.Message{
		{Role: llm.RoleSystem, Content: "sys"},
		{Role: llm.RoleUser, Content: "how?"},
		{Role: llm.RoleAssistant, Content: response},
	}
	m := New(msgs, mockStream, Wiring{
		Runner: legacyRunner(func(ctx context.Context, cmd string) (string, int) {
			return "ran: " + cmd, 0
		}),
	})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	return updated.(Model)
}

func TestRun_SingleBlock_ConfirmAndExecute(t *testing.T) {
	m := runCapableModel("Do this:\n```bash\necho hi\n```")

	m = sendText(t, m, "/run")
	if m.state != stateConfirmRun {
		t.Fatalf("expected confirm state, got %d", m.state)
	}
	if m.pendingRun != "echo hi" {
		t.Fatalf("expected pending 'echo hi', got %q", m.pendingRun)
	}
	view := m.View().Content
	if !strings.Contains(view, "echo hi") || !strings.Contains(ansi.Strip(view), "[y] run it once") {
		t.Fatal("confirm prompt should show the command and the key that runs it")
	}

	m = handover(t, m)
	updated, cmd := m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	m = updated.(Model)
	if m.state != stateRunningCmd {
		t.Fatalf("expected running state, got %d", m.state)
	}
	if cmd == nil {
		t.Fatal("expected run cmd")
	}

	var done cmdDoneMsg
	// tea.Batch wraps cmds; find the cmdDoneMsg among them.
	found := false
	for _, c := range unwrapBatch(cmd) {
		if msg, ok := c().(cmdDoneMsg); ok {
			done = msg
			found = true
		}
	}
	if !found {
		t.Fatal("expected cmdDoneMsg from run cmd")
	}
	if done.output != "ran: echo hi" || done.exitCode != 0 {
		t.Fatalf("unexpected run result: %+v", done)
	}

	updated, _ = m.Update(done)
	m = updated.(Model)
	if m.state != stateInput {
		t.Fatal("should return to input after command completes")
	}
	last := m.Messages()[len(m.Messages())-1]
	if last.Role != llm.RoleUser || !strings.Contains(last.Content, "ran: echo hi") {
		t.Fatalf("command output should be recorded in conversation, got %+v", last)
	}
	if !strings.Contains(last.Content, "Exit code: 0") {
		t.Fatal("conversation record should include the exit code")
	}
}

// cmdMsg runs cmd and returns the one message the test is about. Update
// batches the spinner's tick alongside whatever a transition into a working
// state produced (spin.go), so a caller that wants the work has to
// look past the tick — which is never what a test is asserting.
func cmdMsg(t *testing.T, cmd tea.Cmd) tea.Msg {
	t.Helper()
	var found []tea.Msg
	var walk func(tea.Cmd)
	walk = func(c tea.Cmd) {
		if c == nil {
			return
		}
		switch msg := c().(type) {
		case tea.BatchMsg:
			for _, sub := range msg {
				walk(sub)
			}
		case spinner.TickMsg:
		case nil:
		default:
			found = append(found, msg)
		}
	}
	walk(cmd)
	if len(found) != 1 {
		t.Fatalf("expected one message from the cmd, got %d", len(found))
	}
	return found[0]
}

func unwrapBatch(cmd tea.Cmd) []tea.Cmd {
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		return batch
	}
	return []tea.Cmd{func() tea.Msg { return msg }}
}

func TestRun_Declined(t *testing.T) {
	m := runCapableModel("```bash\nrm -rf /tmp/x\n```")
	m = sendText(t, m, "/run")
	m = handover(t, m)
	updated, _ := m.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	m = updated.(Model)

	if m.state != stateInput {
		t.Fatal("declining should return to input")
	}
	if m.pendingRun != "" {
		t.Fatal("pending command should be cleared")
	}
	// Nothing was appended to the conversation.
	if len(m.Messages()) != 3 {
		t.Fatalf("declined run should not touch messages, got %d", len(m.Messages()))
	}
}

func TestRun_ConfirmShowsSafetyWarning(t *testing.T) {
	// A flagged command pointed inside the test's own scratch directory. The
	// card measures what a command writes, so a fixture naming the machine's
	// root would walk the real filesystem — twenty thousand entries, and a
	// different set of them every run.
	m := runCapableModel("```bash\nrm -rf ./build\n```")
	m.wiring.Workspace = t.TempDir()
	m = sendText(t, m, "/run")
	if m.state != stateConfirmRun {
		t.Fatalf("expected confirm state, got %d", m.state)
	}
	if !strings.Contains(m.View().Content, "⚠") {
		t.Fatal("dangerous command should show a safety warning in the confirm prompt")
	}
}

func TestRun_MultipleBlocks_NumberedFormIsDirect(t *testing.T) {
	m := runCapableModel("First:\n```bash\necho one\n```\nSecond:\n```bash\necho two\n```")

	m = sendText(t, m, "/run 2")
	if m.state != stateConfirmRun || m.pendingRun != "echo two" {
		t.Fatalf("expected confirm of 'echo two', got state=%d pending=%q", m.state, m.pendingRun)
	}
}

func TestRun_NoBlocks(t *testing.T) {
	m := runCapableModel("no code here, sorry")
	m = sendText(t, m, "/run")
	if m.state != stateInput {
		t.Fatal("should stay in input state")
	}
	if len(m.transcript) == 0 || !strings.Contains(m.transcript[len(m.transcript)-1].text, "no code blocks") {
		t.Fatal("expected 'No code blocks' message")
	}
}

func TestRun_NoRunner(t *testing.T) {
	msgs := []llm.Message{
		{Role: llm.RoleSystem, Content: "sys"},
		{Role: llm.RoleAssistant, Content: "```bash\nls\n```"},
	}
	m := New(msgs, mockStream, Wiring{})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)

	m = sendText(t, m, "/run")
	if m.state != stateInput {
		t.Fatal("should stay in input state without a runner")
	}
	if len(m.transcript) == 0 || !strings.Contains(m.transcript[len(m.transcript)-1].text, "not available") {
		t.Fatal("expected 'not available' message")
	}
}

func TestExecTool_ApprovalFlow(t *testing.T) {
	msgs := []llm.Message{
		{Role: llm.RoleSystem, Content: "sys"},
		{Role: llm.RoleUser, Content: "create a file"},
	}
	m := New(msgs, mockStream, Wiring{
		Runner: legacyRunner(func(ctx context.Context, cmd string) (string, int) {
			return "done: " + cmd, 0
		}),
	})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)
	m.state = stateStreaming

	updated, _ = m.Update(toolCallsMsg{calls: []llm.ToolCall{
		{ID: "call_1", Name: "execute_command", Arguments: `{"command":"touch /tmp/x"}`},
	}})
	m = updated.(Model)

	if m.state != stateConfirmRun {
		t.Fatalf("exec tool call should enter confirm state, got %d", m.state)
	}
	if !strings.Contains(m.View().Content, "touch /tmp/x") {
		t.Fatal("the confirm prompt should state the command it is asking about")
	}

	// Approve.
	m = handover(t, m)
	updated, cmd := m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	m = updated.(Model)
	if m.state != stateRunningCmd {
		t.Fatalf("expected running state, got %d", m.state)
	}
	var done cmdDoneMsg
	for _, c := range unwrapBatch(cmd) {
		if msg, ok := c().(cmdDoneMsg); ok {
			done = msg
		}
	}
	updated, restream := m.Update(done)
	m = updated.(Model)

	// Result recorded as a tool message, then the stream resumes.
	var toolMsg *llm.Message
	for i := range m.Messages() {
		if m.Messages()[i].Role == llm.RoleTool {
			toolMsg = &m.Messages()[i]
		}
	}
	if toolMsg == nil || toolMsg.ToolCallID != "call_1" {
		t.Fatal("expected tool result message for call_1")
	}
	if !strings.Contains(toolMsg.Content, "done: touch /tmp/x") || !strings.Contains(toolMsg.Content, "exit code: 0") {
		t.Fatalf("tool result should carry output and exit code, got %q", toolMsg.Content)
	}
	if m.state != stateStreaming {
		t.Fatalf("expected stream to resume after tool result, got state %d", m.state)
	}
	if restream == nil {
		t.Fatal("expected re-stream cmd after exec tool completes")
	}
}

func TestExecTool_Declined(t *testing.T) {
	msgs := []llm.Message{
		{Role: llm.RoleSystem, Content: "sys"},
		{Role: llm.RoleUser, Content: "wipe it"},
	}
	m := New(msgs, mockStream, Wiring{
		Workspace: t.TempDir(),
		Runner: legacyRunner(func(ctx context.Context, cmd string) (string, int) {
			t.Fatal("runner must not be called on decline")
			return "", 0
		}),
	})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)
	m.state = stateStreaming

	updated, _ = m.Update(toolCallsMsg{calls: []llm.ToolCall{
		{ID: "call_1", Name: "execute_command", Arguments: `{"command":"rm -rf ./build"}`},
	}})
	m = updated.(Model)

	m = handover(t, m)
	updated, restream := m.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	m = updated.(Model)

	last := m.Messages()[len(m.Messages())-1]
	if last.Role != llm.RoleTool || !strings.Contains(last.Content, "declined") {
		t.Fatalf("declined call should produce an error tool result, got %+v", last)
	}
	if m.state != stateStreaming || restream == nil {
		t.Fatal("stream should resume after decline so the model can react")
	}
}

func TestExecTool_MixedWithReadOnly(t *testing.T) {
	executor := func(ctx context.Context, name string, args json.RawMessage) (string, error) {
		return "read result", nil
	}
	msgs := []llm.Message{
		{Role: llm.RoleSystem, Content: "sys"},
		{Role: llm.RoleUser, Content: "check then fix"},
	}
	m := New(msgs, mockStream, Wiring{
		Executor: executor,
		Runner:   legacyRunner(func(ctx context.Context, cmd string) (string, int) { return "ok", 0 }),
	})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)
	m.state = stateStreaming

	updated, cmd := m.Update(toolCallsMsg{calls: []llm.ToolCall{
		{ID: "call_r", Name: "read_file", Arguments: `{"path":"a.go"}`},
		{ID: "call_x", Name: "execute_command", Arguments: `{"command":"echo hi"}`},
	}})
	m = updated.(Model)

	// Read-only tools run first, asynchronously.
	if !m.agent.Executing() {
		t.Fatal("read-only calls should run first")
	}
	res := cmdMsg(t, cmd)
	updated, _ = m.Update(res)
	m = updated.(Model)

	// Then the exec call asks for approval.
	if m.state != stateConfirmRun || m.pendingRun != "echo hi" {
		t.Fatalf("expected confirm for exec call after read-only results, got state=%d pending=%q", m.state, m.pendingRun)
	}
	// The read-only result must already be recorded for call_r.
	foundRead := false
	for _, msg := range m.Messages() {
		if msg.Role == llm.RoleTool && msg.ToolCallID == "call_r" && msg.Content == "read result" {
			foundRead = true
		}
	}
	if !foundRead {
		t.Fatal("read-only tool result should be recorded before approval prompt")
	}
}

func TestExecTool_InvalidArgsSkipped(t *testing.T) {
	msgs := []llm.Message{
		{Role: llm.RoleSystem, Content: "sys"},
		{Role: llm.RoleUser, Content: "go"},
	}
	m := New(msgs, mockStream, Wiring{
		Runner: legacyRunner(func(ctx context.Context, cmd string) (string, int) { return "", 0 }),
	})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)
	m.state = stateStreaming

	updated, restream := m.Update(toolCallsMsg{calls: []llm.ToolCall{
		{ID: "call_1", Name: "execute_command", Arguments: `not json`},
	}})
	m = updated.(Model)

	last := m.Messages()[len(m.Messages())-1]
	if last.Role != llm.RoleTool || !strings.Contains(last.Content, "invalid") {
		t.Fatalf("invalid args should produce an error tool result, got %+v", last)
	}
	if m.state != stateStreaming || restream == nil {
		t.Fatal("stream should resume after skipping the invalid call")
	}
}

func TestAutosave_AfterExchange(t *testing.T) {
	db, err := storage.OpenPath(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, multiTokenStream("hi there"), Wiring{DB: db})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)

	m = sendText(t, m, "hello")
	updated, _ = m.Update(tokenMsg{text: "hi there"})
	m = updated.(Model)
	updated, save := m.Update(doneMsg{})
	m = updated.(Model)

	if save == nil {
		t.Fatal("doneMsg should return an autosave cmd")
	}
	save() // run the autosave

	saved, err := db.LoadChat(m.sessionName)
	if err != nil {
		t.Fatalf("expected autosave slot to exist: %v", err)
	}
	if len(saved) != 3 || saved[2].Content != "hi there" {
		t.Fatalf("autosave should contain the full exchange, got %d messages", len(saved))
	}
}

// Two sessions must not share a slot: the autosave used to write every
// session to one reserved name, so starting a second session erased the
// first and --resume only ever listed one.
func TestAutosave_EachSessionKeepsItsOwnSlot(t *testing.T) {
	db, err := storage.OpenPath(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	sys := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	run := func(m Model, user, reply string) Model {
		m = sendText(t, m, user)
		updated, _ := m.Update(tokenMsg{text: reply})
		updated, save := updated.(Model).Update(doneMsg{})
		if save == nil {
			t.Fatal("doneMsg should return an autosave cmd")
		}
		save()
		return updated.(Model)
	}
	first := run(New(sys, mockStream, Wiring{DB: db}), "first session", "one")
	second := run(New(sys, mockStream, Wiring{DB: db}), "second session", "two")

	if first.sessionName == second.sessionName {
		t.Fatalf("two sessions were given the same slot %q", first.sessionName)
	}
	entries, err := db.ListChats()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("both sessions should be saved, got %d", len(entries))
	}
	recent, ok, err := db.MostRecentChat()
	if err != nil || !ok || recent.Name != second.sessionName {
		t.Fatalf("--continue should find the newest session %q, got %q (ok=%v, err=%v)",
			second.sessionName, recent.Name, ok, err)
	}
	if kept, err := db.LoadChat(first.sessionName); err != nil || len(kept) != 3 {
		t.Fatalf("the first session should still be whole, got %d messages, err=%v", len(kept), err)
	}

	// A resumed session keeps growing in the slot it came from, not a copy.
	resumed := New(sys, mockStream, Wiring{DB: db}).WithResumedMessages(first.sessionName, first.Messages())
	if resumed.sessionName != first.sessionName {
		t.Fatalf("resume should keep the slot %q, got %q", first.sessionName, resumed.sessionName)
	}

	// The session boundary moves to a fresh slot rather than overwriting the
	// one just left.
	cleared := second
	cleared.startNewSession()
	if cleared.sessionName == second.sessionName {
		t.Fatal("a new session should start a new slot")
	}
}

// A slot the session did not write into is not one it may empty: the
// conversation in there belongs to whichever session got the name first, so
// this one takes a slot of its own and says so rather than going unsaved.
func TestAutosave_RefusedSlotMovesTheSessionRatherThanClobbering(t *testing.T) {
	path := t.TempDir() + "/test.db"
	db, err := storage.OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	other, err := storage.OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()

	sys := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := sendText(t, New(sys, mockStream, Wiring{DB: db}), "first question")
	updated, _ := m.Update(tokenMsg{text: "an answer"})
	updated, save := updated.(Model).Update(doneMsg{})
	if save == nil {
		t.Fatal("doneMsg should return an autosave cmd")
	}
	save()
	m = updated.(Model)
	taken := m.sessionName

	// Another session takes the slot over and grows it past where this one
	// left off.
	if _, err := other.LoadChat(taken); err != nil {
		t.Fatalf("load: %v", err)
	}
	theirs := []llm.Message{
		{Role: llm.RoleSystem, Content: "sys"},
		{Role: llm.RoleUser, Content: "theirs"},
		{Role: llm.RoleAssistant, Content: "answered"},
		{Role: llm.RoleUser, Content: "and more"},
	}
	if err := other.SaveChat(taken, theirs); err != nil {
		t.Fatalf("save: %v", err)
	}

	refusal := m.autosaveCmd()()
	move, ok := refusal.(autosaveMovedMsg)
	if !ok {
		t.Fatalf("the autosave should have moved the conversation, got %T", refusal)
	}
	if move.from != taken || move.to == taken {
		t.Fatalf("the move should leave %q for a slot of its own, got %+v", taken, move)
	}
	moved, _ := m.Update(refusal)
	m = moved.(Model)
	if m.sessionName != move.to {
		t.Fatalf("the session should have followed the conversation to %q, got %q", move.to, m.sessionName)
	}

	// The session is in its own slot now, so the saves that follow are
	// ordinary ones.
	if second, isMove := m.autosaveCmd()().(autosaveMovedMsg); isMove {
		t.Fatalf("a save from the new slot should not move again, got %+v", second)
	}

	var notice string
	for _, e := range m.transcript {
		if e.kind == entrySystem && strings.Contains(e.text, taken) {
			notice = e.text
		}
	}
	if notice == "" {
		t.Fatal("the move should leave one row naming the slot it left")
	}
	if !strings.Contains(notice, move.to) {
		t.Fatalf("the row should name the slot the conversation moved to: %q", notice)
	}

	kept, err := other.LoadChat(taken)
	if err != nil || len(kept) != len(theirs) {
		t.Fatalf("the other session's conversation should be intact, got %d messages (err=%v)", len(kept), err)
	}
	mine, err := db.LoadChat(m.sessionName)
	if err != nil || len(mine) != 3 {
		t.Fatalf("this conversation should be in its new slot, got %d messages (err=%v)", len(mine), err)
	}
}

// A save that fails outright is the failure a session cannot see for itself:
// the conversation is on screen, the slot is empty, and nothing said so until
// the person came back for it.
func TestAutosave_AFailedSaveSaysSo(t *testing.T) {
	db, err := storage.OpenPath(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}

	sys := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := sendText(t, New(sys, mockStream, Wiring{DB: db}), "a question")
	slot := m.sessionName

	// The store going away under the session is the shape every write
	// failure has here: the save is refused and there is nowhere to put the
	// turn.
	db.Close()

	failure := m.autosaveCmd()()
	failed, ok := failure.(autosaveFailedMsg)
	if !ok {
		t.Fatalf("the autosave should have reported the failure, got %T", failure)
	}
	if failed.slot != slot || failed.err == nil {
		t.Fatalf("the failure should name the slot and carry the error, got %+v", failed)
	}

	next, _ := m.Update(failure)
	m = next.(Model)
	var notice string
	for _, e := range m.transcript {
		if e.kind == entrySystem && strings.Contains(e.text, slot) {
			notice = e.text
		}
	}
	if notice == "" {
		t.Fatalf("a failed save should leave a row naming the slot %q", slot)
	}
	if !strings.Contains(notice, "could not be saved") {
		t.Fatalf("the row should say the conversation was not saved: %q", notice)
	}
}

func TestAutosave_NilWithoutDBOrContent(t *testing.T) {
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, mockStream, Wiring{})
	if m.autosaveCmd() != nil {
		t.Fatal("no DB → no autosave cmd")
	}

	db, err := storage.OpenPath(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m.wiring.DB = db
	m.bindStores()
	if m.autosaveCmd() != nil {
		t.Fatal("system-prompt-only conversation should not autosave")
	}
}

func TestWithResumedMessages_RebuildsTranscript(t *testing.T) {
	saved := []llm.Message{
		{Role: llm.RoleSystem, Content: "sys"},
		{Role: llm.RoleUser, Content: "old question"},
		{Role: llm.RoleAssistant, Content: "old answer"},
	}
	m := New([]llm.Message{{Role: llm.RoleSystem, Content: "sys"}}, mockStream, Wiring{}).WithResumedMessages("", saved)

	// The three saved messages, plus the reading of the checkout that goes in
	// front of every restored transcript.
	if len(m.Messages()) != 4 {
		t.Fatalf("expected 4 resumed messages, got %d", len(m.Messages()))
	}
	if !strings.HasPrefix(m.Messages()[1].Content, resumeMessagePrefix) {
		t.Fatalf("the reading belongs after the system prompt, got %q", m.Messages()[1].Content)
	}
	if len(m.transcript) != 3 {
		t.Fatalf("expected 3 transcript entries (user, assistant, resumed row), got %d", len(m.transcript))
	}
	m.width = 100
	history := stripANSI(m.renderHistory())
	if !strings.Contains(history, "old question") || !strings.Contains(history, "old answer") {
		t.Fatal("resumed conversation should render in history")
	}
}

func TestSlashLoad_NoArg_ListsChats(t *testing.T) {
	db, err := storage.OpenPath(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.SaveChat("my-session", []llm.Message{{Role: llm.RoleUser, Content: "x"}}); err != nil {
		t.Fatal(err)
	}

	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, mockStream, Wiring{DB: db})

	handled, result := m.handleSlashCommand("/load")
	if !handled {
		t.Fatal("/load should be handled")
	}
	if !strings.Contains(result, "my-session") || !strings.Contains(result, "usage: /load <name>") {
		t.Fatalf("bare /load should list chats with usage hint, got %q", result)
	}
}

func TestSlashModel_ShowsCurrentModel(t *testing.T) {
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, mockStream, Wiring{ModelName: "gpt-4o"})

	handled, result := m.handleSlashCommand("/model")
	if !handled {
		t.Fatal("/model should be handled")
	}
	if !strings.Contains(result, "gpt-4o") || !strings.Contains(result, "usage: /model <name>") {
		t.Fatalf("bare /model should show current model and usage, got %q", result)
	}
}

func TestSlashModel_Switches(t *testing.T) {
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	var switched string
	m := New(msgs, mockStream, Wiring{
		ModelName:   "gpt-4o",
		SwitchModel: func(name string) { switched = name },
	})

	handled, result := m.handleSlashCommand("/model claude-opus-5")
	if !handled || !strings.Contains(result, "switched model to claude-opus-5") {
		t.Fatalf("expected switch confirmation, got handled=%v result=%q", handled, result)
	}
	if switched != "claude-opus-5" {
		t.Fatalf("switch callback should receive the new model, got %q", switched)
	}
	if m.modelName != "claude-opus-5" {
		t.Fatalf("status-bar model name should update, got %q", m.modelName)
	}
	if !strings.Contains(m.headerRow(80), "claude-opus-5") {
		t.Fatal("the header should name the new model")
	}
}

func TestSlashModel_EdgeCases(t *testing.T) {
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}

	// No switcher configured.
	m := New(msgs, mockStream, Wiring{ModelName: "gpt-4o"})
	if handled, result := m.handleSlashCommand("/model gpt-5"); !handled || !strings.Contains(result, "not available") {
		t.Fatalf("expected 'not available' without a switcher, got %q", result)
	}
	if m.modelName != "gpt-4o" {
		t.Fatal("model name must not change without a switcher")
	}

	calls := 0
	m.wiring.SwitchModel = func(string) { calls++ }

	// Same model is a no-op.
	if _, result := m.handleSlashCommand("/model gpt-4o"); !strings.Contains(result, "already using") {
		t.Fatalf("expected 'Already using', got %q", result)
	}
	if calls != 0 {
		t.Fatal("switching to the current model should not invoke the callback")
	}

	// Spaces are rejected.
	if _, result := m.handleSlashCommand("/model two words"); !strings.Contains(result, "cannot contain spaces") {
		t.Fatalf("expected spaces rejection, got %q", result)
	}
	if calls != 0 {
		t.Fatal("invalid input should not invoke the callback")
	}
}

func TestMaxToolRounds_Default(t *testing.T) {
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, mockStream, Wiring{})
	if got := m.agent.Ceiling(); got != DefaultMaxToolRounds {
		t.Fatalf("default cap should be %d, got %d", DefaultMaxToolRounds, got)
	}
	m.agent.SetMaxRounds(0)
	if got := m.agent.Ceiling(); got != DefaultMaxToolRounds {
		t.Fatalf("zero should keep the default cap, got %d", got)
	}
	m.agent.SetMaxRounds(5)
	if got := m.agent.Ceiling(); got != 5 {
		t.Fatalf("configured cap should win, got %d", got)
	}
}

func TestToolLoop_StopsAtRoundCap(t *testing.T) {
	executor := func(ctx context.Context, name string, args json.RawMessage) (string, error) {
		return "result", nil
	}
	msgs := []llm.Message{
		{Role: llm.RoleSystem, Content: "sys"},
		{Role: llm.RoleUser, Content: "go"},
	}
	m := New(msgs, mockStream, Wiring{
		Executor:      executor,
		MaxToolRounds: 2,
	})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)
	m.state = stateStreaming

	// Round 1: under the cap, the loop re-streams.
	var cmd tea.Cmd
	m, cmd = execToolLoop(t, m, toolCallsMsg{calls: []llm.ToolCall{
		{ID: "call_1", Name: "read_file", Arguments: `{"path":"a.go"}`},
	}})
	if m.state != stateStreaming {
		t.Fatalf("round 1 should stay streaming, got state %d", m.state)
	}
	if cmd == nil {
		t.Fatal("round 1 should return a re-stream cmd")
	}

	// Round 2 hits the cap: the loop pauses and control returns to the user.
	m, cmd = execToolLoop(t, m, toolCallsMsg{calls: []llm.ToolCall{
		{ID: "call_2", Name: "read_file", Arguments: `{"path":"b.go"}`},
	}})
	if m.state != stateInput {
		t.Fatalf("cap should return control to the user, got state %d", m.state)
	}
	if cmd != nil {
		t.Fatal("no re-stream cmd at the cap (autosave is nil without a DB)")
	}
	last := m.Messages()[len(m.Messages())-1]
	if last.Role != llm.RoleTool || last.ToolCallID != "call_2" {
		t.Fatalf("conversation must stay well-formed at the cap, last message: %+v", last)
	}
	// The cap is a checkpoint, not a notice: the turn closes on the `rounds`
	// row that says what it managed and offers the ways on.
	pause := m.transcript[len(m.transcript)-1]
	if pause.kind != entryRoundPause || pause.pause == nil {
		t.Fatalf("expected a round-limit pause row, got %+v", pause)
	}
	if pause.pause.used != 2 || pause.pause.limit != 2 {
		t.Fatalf("pause should report 2 of 2 used, got %d of %d", pause.pause.used, pause.pause.limit)
	}

	// A fresh user message resets the counter and streams again.
	m = sendText(t, m, "continue")
	if m.agent.Rounds() != 0 {
		t.Fatalf("fresh input should reset the round counter, got %d", m.agent.Rounds())
	}
	if m.state != stateStreaming {
		t.Fatalf("fresh input should resume streaming, got state %d", m.state)
	}
}

func TestToolLoop_RoundCapAfterApprovedCommand(t *testing.T) {
	msgs := []llm.Message{
		{Role: llm.RoleSystem, Content: "sys"},
		{Role: llm.RoleUser, Content: "list files"},
	}
	m := New(msgs, mockStream, Wiring{
		Runner:        legacyRunner(func(ctx context.Context, cmd string) (string, int) { return "ok", 0 }),
		MaxToolRounds: 1,
	})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)
	m.state = stateStreaming

	updated, _ = m.Update(toolCallsMsg{calls: []llm.ToolCall{
		{ID: "call_1", Name: "execute_command", Arguments: `{"command":"go build ./..."}`},
	}})
	m = updated.(Model)
	if m.state != stateConfirmRun {
		t.Fatalf("expected confirm state, got %d", m.state)
	}

	m = handover(t, m)
	updated, cmd := m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	m = updated.(Model)
	var done cmdDoneMsg
	for _, c := range unwrapBatch(cmd) {
		if msg, ok := c().(cmdDoneMsg); ok {
			done = msg
		}
	}
	updated, restream := m.Update(done)
	m = updated.(Model)

	if m.state != stateInput {
		t.Fatalf("cap should pause the loop after the approved command, got state %d", m.state)
	}
	if restream != nil {
		t.Fatal("no re-stream cmd at the cap (autosave is nil without a DB)")
	}
	last := m.Messages()[len(m.Messages())-1]
	if last.Role != llm.RoleTool || last.ToolCallID != "call_1" {
		t.Fatalf("expected the command's tool result last, got %+v", last)
	}
}

// The counter stands whether or not a turn is running. It is the third field
// the rail sheds and the model is the first, so a rail that hid it at rest
// while keeping the model was dropping fields in the wrong order; and what it
// says at rest — how much of the ceiling the last turn spent — is what the
// reader about to send the next one is asking (guidelines/layout-drop-order).
func TestStatusBar_StatesTheRoundCounterRunningAndAtRest(t *testing.T) {
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, mockStream, Wiring{})
	if strings.Contains(m.renderStatusBar(80), "round") {
		t.Fatal("a session that has run no round has no counter to state")
	}
	for i := 0; i < 7; i++ {
		m.agent.BeginToolRound("", nil, nil)
	}
	for _, state := range []state{stateStreaming, stateInput} {
		m.state = state
		if !strings.Contains(m.renderStatusBar(80), "round 7") {
			t.Fatalf("state %d: the rail should state the round counter", state)
		}
	}
}

// steeringModel is a streaming-state model ready to receive steering input.
func steeringModel(t *testing.T, stream StreamFunc) Model {
	t.Helper()
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, stream, Wiring{})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)
	return sendText(t, m, "do the task")
}

func TestSteering_EnterQueuesWhileStreaming(t *testing.T) {
	m := steeringModel(t, mockStream)
	if m.state != stateStreaming {
		t.Fatalf("expected stateStreaming, got %d", m.state)
	}

	before := len(m.Messages())
	m = sendText(t, m, "also update the docs")

	if len(m.steering) != 1 || m.steering[0].text != "also update the docs" {
		t.Fatalf("expected one queued steering message, got %v", m.steering)
	}
	if m.input.Value() != "" {
		t.Fatal("queueing should clear the input")
	}
	if len(m.Messages()) != before {
		t.Fatal("queued steering must not join the conversation until the round completes")
	}
	if !strings.Contains(m.renderStatusBar(80), "1 queued for this turn") {
		t.Fatal("status bar should show the queued steering count")
	}
}

func TestSteering_InputStaysLiveWhileStreaming(t *testing.T) {
	m := steeringModel(t, mockStream)

	updated, _ := m.Update(tea.KeyPressMsg{Code: 'h', Text: "hi"})
	m = updated.(Model)

	if m.input.Value() != "hi" {
		t.Fatalf("input should accept typing while streaming, got %q", m.input.Value())
	}
}

func TestSteering_InjectedBeforeNextStreamRequest(t *testing.T) {
	executor := func(ctx context.Context, name string, args json.RawMessage) (string, error) {
		return "result", nil
	}
	msgs := []llm.Message{
		{Role: llm.RoleSystem, Content: "sys"},
		{Role: llm.RoleUser, Content: "go"},
	}
	m := New(msgs, mockStream, Wiring{Executor: executor})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)
	m.state = stateStreaming
	m.steering = []steeringItem{{text: "focus on the tests"}}

	var cmd tea.Cmd
	m, cmd = execToolLoop(t, m, toolCallsMsg{calls: []llm.ToolCall{
		{ID: "call_1", Name: "read_file", Arguments: `{"path":"a.go"}`},
	}})

	// system, user, assistant(tool call), tool result, steering user message
	last := m.Messages()[len(m.Messages())-1]
	if last.Role != llm.RoleUser || last.Content != "focus on the tests" {
		t.Fatalf("steering should be injected as a user message after the tool round, got %+v", last)
	}
	if m.Messages()[len(m.Messages())-2].Role != llm.RoleTool {
		t.Fatal("steering must come after the round's tool results")
	}
	if len(m.steering) != 0 {
		t.Fatal("queue should be empty after injection")
	}
	if m.agent.Rounds() != 0 {
		t.Fatalf("steering is fresh user input and should reset the round counter, got %d", m.agent.Rounds())
	}
	if m.state != stateStreaming || cmd == nil {
		t.Fatal("the loop should continue streaming with the steering message in context")
	}
	if m.transcript[len(m.transcript)-1].kind != entryUser {
		t.Fatal("the injected steering message should appear in the transcript")
	}
}

func TestSteering_LiftsRoundCap(t *testing.T) {
	executor := func(ctx context.Context, name string, args json.RawMessage) (string, error) {
		return "result", nil
	}
	msgs := []llm.Message{
		{Role: llm.RoleSystem, Content: "sys"},
		{Role: llm.RoleUser, Content: "go"},
	}
	m := New(msgs, mockStream, Wiring{
		Executor:      executor,
		MaxToolRounds: 1,
	})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = updated.(Model)
	m.state = stateStreaming
	m.steering = []steeringItem{{text: "keep going"}}

	var cmd tea.Cmd
	m, cmd = execToolLoop(t, m, toolCallsMsg{calls: []llm.ToolCall{
		{ID: "call_1", Name: "read_file", Arguments: `{"path":"a.go"}`},
	}})

	if m.state != stateStreaming || cmd == nil {
		t.Fatalf("steering should lift the round cap and keep the loop going, got state %d", m.state)
	}
}

func TestSteering_SentAfterDone(t *testing.T) {
	m := steeringModel(t, multiTokenStream("ok"))
	m = sendText(t, m, "one more thing")

	updated, cmd := m.Update(doneMsg{})
	m = updated.(Model)

	if m.state != stateStreaming {
		t.Fatalf("queued steering should start the next turn after done, got state %d", m.state)
	}
	if cmd == nil {
		t.Fatal("expected a stream request cmd for the steering turn")
	}
	last := m.Messages()[len(m.Messages())-1]
	if last.Role != llm.RoleUser || last.Content != "one more thing" {
		t.Fatalf("expected the steering message as the new user turn, got %+v", last)
	}
}

func TestSteering_CtrlCRestoresQueueToInput(t *testing.T) {
	m := steeringModel(t, mockStream)
	m = sendText(t, m, "queued while working")

	updated, _ := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m = updated.(Model)

	if m.state != stateInput {
		t.Fatal("Ctrl+C must stop the run on the first press")
	}
	if len(m.steering) != 0 {
		t.Fatal("cancel should drain the steering queue")
	}
	if m.input.Value() != "queued while working" {
		t.Fatalf("cancel should return the queued text to the input, got %q", m.input.Value())
	}
}

func TestSteering_StreamErrorRestoresQueueToInput(t *testing.T) {
	m := steeringModel(t, mockStream)
	m = sendText(t, m, "queued while working")

	updated, _ := m.Update(streamErrMsg{err: errors.New("boom")})
	m = updated.(Model)

	if m.state != stateInput {
		t.Fatal("stream error should return to input")
	}
	if m.input.Value() != "queued while working" {
		t.Fatalf("stream error should return the queued text to the input, got %q", m.input.Value())
	}
}

func TestSteering_SlashCommandNotQueued(t *testing.T) {
	m := steeringModel(t, mockStream)
	m = sendText(t, m, "/compact")

	if len(m.steering) != 0 {
		t.Fatalf("slash commands must not queue as steering, got %v", m.steering)
	}
	notice := m.transcript[len(m.transcript)-1]
	if notice.kind != entrySystem || !strings.Contains(notice.text, "/compact") {
		t.Fatalf("expected a system notice about the rejected command, got %+v", notice)
	}
}

func TestSteering_QuitCommandStillQuits(t *testing.T) {
	m := steeringModel(t, mockStream)
	m = sendText(t, m, "/exit")

	// The agent is working, so /exit asks before throwing the turn away.
	if m.quitting {
		t.Fatal("/exit over a live turn should ask, not quit")
	}
	if m.state != stateQuitConfirm {
		t.Fatalf("/exit over a live turn should open the quit confirm, got state %d", m.state)
	}
	updated, cmd := m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	m = updated.(Model)
	if !m.quitting || cmd == nil {
		t.Fatal("[y] on the quit confirm should quit")
	}
}

// The exit banner names the slot the autosave actually wrote, counts
// the whole conversation, and offers the front-end's own resume command.
func TestExitBanner_NamesTheSlotTheAutosaveWrote(t *testing.T) {
	db, err := storage.OpenPath(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	msgs := []llm.Message{
		{Role: llm.RoleSystem, Content: "sys"},
		{Role: llm.RoleUser, Content: "one"},
		{Role: llm.RoleAssistant, Content: "ok"},
		{Role: llm.RoleUser, Content: "two"},
		{Role: llm.RoleAssistant, Content: "ok"},
	}
	m := New(msgs, mockStream, Wiring{DB: db})

	b := m.ExitBanner("shhh code --continue")
	if b.Session != m.sessionName {
		t.Fatalf("banner should name the session's own slot, got %q", b.Session)
	}
	if b.Turns != 2 {
		t.Fatalf("banner should count both user turns, got %d", b.Turns)
	}
	if b.Resume != "shhh code --continue" {
		t.Fatalf("banner should carry the front-end's resume command, got %q", b.Resume)
	}
	if b.Unsaved {
		t.Fatal("a session with a store behind it is not unsaved")
	}
}

// Without a store there is nothing to reopen, and the banner says so rather
// than pointing at a slot holding somebody else's conversation. The condition
// is autosaveCmd's, so the two can never disagree.
func TestExitBanner_NoStoreIsUnsaved(t *testing.T) {
	msgs := []llm.Message{
		{Role: llm.RoleSystem, Content: "sys"},
		{Role: llm.RoleUser, Content: "one"},
	}
	m := New(msgs, mockStream, Wiring{PersistenceError: errors.New("migrate: database is locked")})

	b := m.ExitBanner("shhh chat --continue")
	if !b.Unsaved {
		t.Fatal("no store → nothing was saved")
	}
	if b.Session != "" || b.Resume != "" {
		t.Fatalf("an unsaved session names no slot and no command, got %q / %q", b.Session, b.Resume)
	}
	if b.PersistenceError != "migrate: database is locked" {
		t.Fatalf("the banner should retain the startup error, got %q", b.PersistenceError)
	}
	if m.autosaveCmd() != nil {
		t.Fatal("the banner and the autosave must agree about there being nothing to write")
	}
}

// The banner reports the bill, not a re-pricing of it. A coding session
// re-sends its prompt prefix every round, so nearly all of its input is
// served from the provider's cache at a fraction of the fresh rate; charging
// that input fresh is how a banner closes a session at several times what it
// cost. It is the whole sitting's bill too — the children spent it as much as
// the agent's own turns did.
func TestExitBanner_PricesCacheReadsAtTheCacheRate(t *testing.T) {
	table := pricing.NewTable(map[string]pricing.ModelPricing{
		"gpt-4o": {
			InputCostPerToken:     0.00001,
			CacheReadCostPerToken: 0.000001,
			OutputCostPerToken:    0.00002,
		},
	})
	ledger := meter.New(table)
	m := New([]llm.Message{
		{Role: llm.RoleSystem, Content: "sys"},
		{Role: llm.RoleUser, Content: "one"},
		{Role: llm.RoleAssistant, Content: "ok"},
	}, mockStream, Wiring{
		Prices:    table,
		ModelName: "gpt-4o",
		Ledger:    ledger,
	})

	// A round of the shape this defect was reported on: a million tokens of
	// input, nine tenths of it a cache read, and a child that spent as well.
	usage := llm.Usage{PromptTokens: 1_000_000, CachedTokens: 900_000, CompletionTokens: 1_000}
	ledger.Record(meter.Origin{Source: meter.SourceAgent}, "gpt-4o", usage)
	ledger.Record(meter.Origin{Source: meter.SourceSubagent, Label: "researcher-1"}, "gpt-4o",
		llm.Usage{PromptTokens: 100_000, CachedTokens: 90_000, CompletionTokens: 500})
	m.accumulateUsage(&usage)

	b := m.ExitBanner("shhh code --continue")
	if want := formatCost(ledger.Total().Cost); b.Spend != want {
		t.Fatalf("the banner should report what the ledger billed: got %q, want %q", b.Spend, want)
	}
	// The fresh-rate reading of the same tokens, which is what the banner
	// used to print. Naming it here is the whole point of the case: the two
	// figures are the same session, and they are wildly apart.
	if fresh := m.freshRateLabel(m.TotalTokensIn, m.TotalTokensOut); b.Spend == fresh {
		t.Fatalf("a cache read billed at the fresh input rate: banner and fresh-rate label both %q", fresh)
	}
	if child := ledger.SourceTotal(meter.SourceSubagent).Cost; child <= 0 ||
		ledger.Total().Cost <= ledger.SourceTotal(meter.SourceAgent).Cost {
		t.Fatal("the sitting's bill includes what its children spent")
	}
	// And the row says which population the figure is, because the count
	// beside it is the conversation's and this is the sitting's.
	if view := ansi.Strip(b.View(80)); !strings.Contains(view, b.Spend+" this sitting") {
		t.Fatalf("the spend row should name the sitting, got %q", view)
	}
}

// A session that never said anything renders nothing at all.
func TestExitBanner_NothingSaidHasNoTurns(t *testing.T) {
	m := New([]llm.Message{{Role: llm.RoleSystem, Content: "sys"}}, mockStream, Wiring{})
	if b := m.ExitBanner("shhh chat --continue"); b.Turns != 0 || b.View(80) != "" {
		t.Fatalf("an empty session should render no banner, got %q", b.View(80))
	}
}

// The order a copy is offered in (copyText), from the end nobody had before:
// a terminal that never said it takes a clipboard write, on a machine with
// no program to copy with. That is the reader over ssh on a terminal shhh
// has not heard of — the case OSC 52 was added for — and the mechanism used
// to refuse it, because the terminal was not on the list.
func TestCopyText_TheTerminalIsTheLastResort(t *testing.T) {
	m := readyModel(t)
	m.caps = caps.Terminal{Asked: true}
	m.copyFn = func(string) clipboard.Result {
		return clipboard.Result{NoTool: true, Warning: "no clipboard tool found"}
	}
	res, cmd := m.copyText("over ssh")

	if !res.OK || res.Tool != clipboard.Terminal {
		t.Errorf("the copy went out as %+v, want the terminal's", res)
	}
	// It is the one copy that is OK and warns at the same time: the write
	// draws no reply, so the reader is told it may not have landed rather
	// than promised a paste that might not be there.
	if res.Warning != clipboard.Unconfirmed {
		t.Errorf("note = %q, want the unconfirmed one", res.Warning)
	}
	want, ok := clipboard.OSC52("over ssh")
	if !ok {
		t.Fatal("a short text fits one clipboard write")
	}
	if got := notifyRaw(t, cmd); got != want {
		t.Errorf("wrote %q, want %q", got, want)
	}
}

// And never ahead of a tool that works: an unconfirmable copy is worth less
// than one that is known to have landed, so the last resort is only reached
// where the tools have nothing to offer.
func TestCopyText_NeverStepsOverAWorkingTool(t *testing.T) {
	m := readyModel(t)
	m.caps = caps.Terminal{Asked: true}
	m.copyFn = func(string) clipboard.Result {
		return clipboard.Result{OK: true, Tool: "xclip"}
	}
	res, cmd := m.copyText("to this machine")
	if res.Tool != "xclip" || res.Warning != "" {
		t.Errorf("the tool's copy came back as %+v", res)
	}
	if cmd != nil {
		t.Error("nothing goes to the terminal when a tool took the copy")
	}
}

// A tool that is installed and fails is not the no-tool case. Something on
// this machine answered for the clipboard and could not do it, which is a
// fact the reader has to act on rather than a hole for the terminal to fill.
func TestCopyText_AFailedToolIsStillTheToolsAnswer(t *testing.T) {
	m := readyModel(t)
	m.caps = caps.Terminal{Asked: true}
	m.copyFn = func(string) clipboard.Result {
		return clipboard.Result{Warning: "xclip failed: exit status 1"}
	}
	res, cmd := m.copyText("anything")
	if res.OK || !strings.Contains(res.Warning, "xclip failed") {
		t.Errorf("the failure came back as %+v", res)
	}
	if cmd != nil {
		t.Error("a tool that ran and failed is not answered by writing to the terminal")
	}
}

// TERM=dumb is not silence. It is a terminal saying in advance that a
// sequence sent to it is text on its screen, so the last resort would paste
// the copy into the transcript instead of onto a clipboard.
func TestCopyText_ADumbTerminalIsNotAskedAnyway(t *testing.T) {
	m := readyModel(t)
	m.caps = caps.Terminal{Asked: true, Dumb: true}
	m.copyFn = func(string) clipboard.Result {
		return clipboard.Result{NoTool: true, Warning: "no clipboard tool found"}
	}
	res, cmd := m.copyText("anything")
	if cmd != nil {
		t.Error("a dumb terminal must not be written to")
	}
	if res.Warning == clipboard.Unconfirmed {
		t.Error("nothing was attempted, so nothing is unconfirmed")
	}
}
