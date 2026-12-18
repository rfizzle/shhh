package chat

import (
	"encoding/json"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/calltier"
	"github.com/rfizzle/shhh/internal/process"
	"github.com/rfizzle/shhh/internal/ui/golden"
)

// TestGolden_ProcessInputCardContinued pins the card for text that finishes a
// line begun by an earlier call: the summary is the line the program will
// read, and an earlier row carries, in clear, what was typed before. A card
// for a call that begins its own line has no such row (process-input-card).
func TestGolden_ProcessInputCardContinued(t *testing.T) {
	captureGolden(t, "process-input-card-continued", "the card for text that finishes a line begun by an earlier call", goldenWidths, func(width int) []golden.Panel {
		arm := func(earlier, text string) string {
			read := func(_ string, args json.RawMessage) (calltier.Contribution, bool, bool, error) {
				return calltier.Contribution{Line: process.JudgedLines(earlier + text), Typed: true, Earlier: earlier}, true, true, nil
			}
			m := New([]llm.Message{
				{Role: llm.RoleSystem, Content: "sys"},
				{Role: llm.RoleUser, Content: "drive the shell"},
			}, mockStream, Wiring{Processes: Processes{
				Manage:   func([]string) string { return "" },
				Command:  read,
				Snapshot: func() []process.Info { return []process.Info{{Name: "sh", Command: "sh -i", Running: true}} },
			}})
			updated, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 48})
			m = updated.(Model)
			m.state = stateStreaming
			updated, _ = m.Update(toolCallsMsg{calls: []llm.ToolCall{inputCall("call_i", "sh", text)}})
			m = updated.(Model)
			if m.approval.request == nil {
				t.Fatalf("%q after %q: the input should arm a decision", text, earlier)
			}
			return strings.Join(m.confirmLines(), "\n")
		}
		return []golden.Panel{
			{Label: "the end of a line begun earlier", View: arm("ec", "ho hi\n")},
			{Label: "a line begun and continued earlier", View: arm("tou\\\n", "ch x\n")},
		}
	})
}
