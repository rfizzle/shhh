package components

import (
	"testing"

	"github.com/rfizzle/shhh/internal/ui/golden"
)

// TestGolden_InspectorWhose captures the headings of the blocks that are one
// agent's while the rail names it, at the narrowest rail and the widest: the
// label is the tail of the left field, so when the right-hand figure needs
// the room the label is what is clipped, and the figure never is.
func TestGolden_InspectorWhose(t *testing.T) {
	captureGolden(t, "inspector-whose", "inspector whose", []int{InspectorWidth, InspectorMaxWidth}, func(width int) []golden.Panel {
		session := whoseRail("")
		attached := whoseRail("orchestrator")
		behind := whoseRail("orchestrator")
		behind.Summary = &InspectorSummary{
			Text:  "The session is doing a quick assessment of the repo.",
			State: SummaryOnTarget, Round: 3, Age: 25, Stale: true,
		}
		return []golden.Panel{
			{Label: "the keyboard in the session · the headings as they were, SPEND leading with the total", View: session.View(width, 0)},
			{Label: "the keyboard in a child · the blocks that are one agent's name it", View: attached.View(width, 0)},
			{Label: "…and a long right-hand field · the label gives way, the field does not", View: behind.View(width, 0)},
		}
	})
}
