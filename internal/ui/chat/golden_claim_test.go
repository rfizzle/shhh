package chat

import (
	"context"
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/changeset"
	"github.com/rfizzle/shhh/internal/subagent"
	"github.com/rfizzle/shhh/internal/ui/golden"
)

// TestGolden_ChildPatchOutsideItsClaim pins the patch card of a writer whose
// patch changes a file outside the paths it claimed: the warning names the
// file, in the place a clash or a failed regeneration is named.
func TestGolden_ChildPatchOutsideItsClaim(t *testing.T) {
	dir := t.TempDir()
	sup := subagent.New(context.Background(), subagent.Options{Root: dir, NewEnv: blockingEnv(), Now: goldenClock})
	t.Cleanup(sup.Close)

	captureGolden(t, "child-patch-outside-claim", "a writer's patch that leaves its claim", goldenWidths, func(width int) []golden.Panel {
		ask := longPatchAsk(dir)
		ask.Warnings = []string{"changes internal/agent/mode.go, outside the paths it claimed"}
		m := frameModel(t, width, 40)
		m.wiring.Subagents = sup
		m.adoptChildren()
		m.changes, m.wiring.Tracker = changeset.New(64), nil
		m.bindSlot()
		updated, _ := m.Update(subagentEventMsg{ev: subagent.Event{Kind: subagent.EventAsk, Ask: ask}})
		m = handover(t, updated.(Model))
		return []golden.Panel{{Label: "the warning names the file the claim did not reach",
			View: strings.Join(m.childAskLines(ask), "\n")}}
	})
}
