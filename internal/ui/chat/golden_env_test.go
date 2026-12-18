package chat

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/ui/golden"
)

// TestGolden_ProcessStartCard pins the card for a process start: with an
// environment each pair is a row between the command's own rows and the
// sandbox's, a value that is not plain text is shown quoted, and a start that
// sets none has no env row.
func TestGolden_ProcessStartCard(t *testing.T) {
	captureGolden(t, "process-start-card", "the card for a process start and its environment", goldenWidths, func(width int) []golden.Panel {
		arm := func(env map[string]string) string {
			m := New([]llm.Message{
				{Role: llm.RoleSystem, Content: "sys"},
				{Role: llm.RoleUser, Content: "start the dev server"},
			}, mockStream, Wiring{
				Workspace: t.TempDir(),
				Containment: Containment{
					Status: "contained: bwrap (workspace profile)", Mechanism: "bwrap", Profile: "workspace", Network: true,
				},
				Processes: Processes{
					Manage:    func([]string) string { return "" },
					Command:   idleCommand(t),
					Contained: func() string { return "bwrap" },
				},
			})
			updated, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 48})
			m = updated.(Model)
			m.state = stateStreaming
			updated, _ = m.Update(toolCallsMsg{calls: []llm.ToolCall{startWithEnvCall("web", "npm run dev", env)}})
			m = updated.(Model)
			if m.approval.request == nil {
				t.Fatal("the start should arm a decision")
			}
			return strings.Join(m.confirmLines(), "\n")
		}
		return []golden.Panel{
			{Label: "no environment", View: arm(nil)},
			{Label: "two pairs", View: arm(map[string]string{"PORT": "3001", "NODE_ENV": "test"})},
			{Label: "a value that is not plain text", View: arm(map[string]string{"MSG": "line one\nline two\x1b[2J", "PORT": "3001"})},
			{Label: "a long value", View: arm(map[string]string{"API_URL": "https://staging.internal.example.com/v2/services/dev-server?region=eu-west-1&token-mode=short-lived&trace=on"})},
		}
	})
}
