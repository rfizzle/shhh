package components

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/rfizzle/shhh/internal/ui/golden"
)

// TestRunRow_ARunningRowCarriesItsClockAndNoStateWord holds the rule the
// zone's rows share: a row that is simply running says so with its mark and
// its clock, and a state word appears only when it is not running.
func TestRunRow_ARunningRowCarriesItsClockAndNoStateWord(t *testing.T) {
	row := ansi.Strip(RunRow{State: StateRunning, Kind: RunKindCommand, Subject: "go test ./...", Clock: "42s", Mutates: true}.View(80))
	if strings.Contains(row, "running") {
		t.Errorf("a running row says no state word:\n%s", row)
	}
	if !strings.HasSuffix(row, "42s") {
		t.Errorf("a running row ends on its clock:\n%s", row)
	}
	if !strings.HasPrefix(row, "  ▎▸ run     go test") {
		t.Errorf("the row leads with the gutter, the mark and the kind on the grid:\n%s", row)
	}
}

// TestRunRow_TheStateWordAndTheClockStandInFixedColumns holds the right of
// the row to the grid: the clock ends at the edge, and a state word ends in
// the same column whether a clock is beside it or not.
func TestRunRow_TheStateWordAndTheClockStandInFixedColumns(t *testing.T) {
	const width = 110
	waiting := ansi.Strip(RunRow{State: StateWaiting, Kind: RunKindAgent, Subject: "writer-2", Aside: "Thread the sentinel through the loop",
		Word: "needs you", Clock: "2m 40s", Note: "apply patch (+12 −4, 1 file)"}.View(width))
	failed := ansi.Strip(RunRow{State: StateFailed, Kind: RunKindAgent, Subject: "reviewer-1", Aside: "long survey",
		Word: "failed", Note: "cancelled"}.View(width))
	head := strings.Split(waiting, "\n")[0]
	if got := len([]rune(head)); got != width {
		t.Fatalf("a row with a clock runs to the edge, got %d columns:\n%s", got, head)
	}
	wordEnd := strings.Index(head, "needs you") + len("needs you")
	failedHead := strings.Split(failed, "\n")[0]
	if got := strings.Index(failedHead, "failed") + len("failed"); got != wordEnd {
		t.Errorf("the state word ends at %d without a clock and %d with one:\n%s\n%s", got, wordEnd, head, failedHead)
	}
	for _, view := range []string{waiting, failed} {
		lines := strings.Split(view, "\n")
		if len(lines) != 2 {
			t.Fatalf("the reason is the row's second line:\n%s", view)
		}
		if !strings.HasPrefix(lines[1], strings.Repeat(" ", leadWidth)) || lines[1][leadWidth] == ' ' {
			t.Errorf("the second line starts under the subject:\n%s", view)
		}
	}
}

// TestRunRow_TheSecondLineGoesFirstAndTheWordAndClockNever holds what a
// narrow row gives up: the subject clips, the note goes, and the state word
// and the clock stay whole.
func TestRunRow_TheSecondLineGoesFirstAndTheWordAndClockNever(t *testing.T) {
	row := RunRow{State: StateWaiting, Kind: RunKindAgent, Subject: "writer-2", Aside: "Thread the sentinel through the loop",
		Word: "needs you", Clock: "2m 40s", Note: "apply patch (+12 −4, 1 file)"}
	view := ansi.Strip(row.View(40))
	if strings.Contains(view, "\n") {
		t.Errorf("at 40 columns the second line is the first thing to go:\n%s", view)
	}
	for _, want := range []string{"needs you", "2m 40s"} {
		if !strings.Contains(view, want) {
			t.Errorf("the row keeps %q whole:\n%s", want, view)
		}
	}
	if head := ansi.Strip(row.Head(110)); strings.Contains(head, "\n") {
		t.Errorf("Head is the first line alone:\n%s", head)
	}
}

// TestRunRow_EveryOfferIsDrawnWhole holds a waiting row's offers to the rule
// every row's offers keep: drawn whole at every width the design names.
func TestRunRow_EveryOfferIsDrawnWhole(t *testing.T) {
	row := RunRow{State: StateRetrying, Kind: RunKindRetry, Subject: "anthropic overloaded", Aside: "attempt 2 of 3",
		Word: "in 12s", Clock: "4s", Keys: []KeyOffer{
			{Key: "[m]", Label: "finish this turn on claude-haiku-4-5-20251001"},
			{Key: "[ctrl+c]", Label: "stop and keep the 3 edits"},
		}}
	for _, width := range []int{60, 80, 110, 130} {
		view := ansi.Strip(row.View(width))
		for _, k := range row.Keys {
			if offer := k.Key + " " + k.Label; !strings.Contains(view, offer) {
				t.Errorf("at %d: %q is not drawn whole:\n%s", width, offer, view)
			}
		}
	}
}

// TestGolden_RunRows captures every row the zone under the transcript draws,
// in the one shape they share
// (docs/interface/surfaces.md#the-activity-row).
func TestGolden_RunRows(t *testing.T) {
	captureGolden(t, "run-rows", "the rows under the transcript", goldenWidths, func(width int) []golden.Panel {
		view := func(rows ...RunRow) string {
			var out []string
			for _, r := range rows {
				out = append(out, r.View(width))
			}
			return strings.Join(out, "\n")
		}
		count := RunRow{State: StateRunning, Kind: RunKindAgents, Subject: "4", Aside: "3 working · 1 queued", Clock: "1m 12s"}
		return []golden.Panel{
			{Label: "everything healthy · what holds the turn, then one line for the rest", View: view(
				RunRow{State: StateRunning, Kind: RunKindCommand, Mutates: true, Clock: "42s",
					Subject: "go test ./internal/agent/... ./internal/ui/chat/... -run TestRoundLimitPause -count=1",
					Note:    "--- FAIL: TestRoundLimitPause/the ceiling holds the turn open (0.42s)"},
				count)},
			{Label: "an agent needs you, one failed · each says why, the rest stay a count", View: view(
				RunRow{State: StateWaiting, Kind: RunKindAgent, Subject: "writer-2", Aside: "Thread the sentinel through the loop",
					Word: StateWaiting.Word(), Clock: "2m 40s", Note: "apply patch (+12 −4, 1 file)"},
				RunRow{State: StateFailed, Kind: RunKindAgent, Subject: "reviewer-1", Aside: "long survey",
					Word: StateFailed.Word(), Note: "cancelled"},
				RunRow{State: StateUnreported, Kind: RunKindAgent, Subject: "researcher-3", Aside: "Say where the loop exits.",
					Word: StateUnreported.Word(), Note: "stopped twice on its status note · 6 tools"},
				RunRow{State: StateRunning, Kind: RunKindAgents, Subject: "5", Aside: "2 working · 1 queued", Clock: "3m 05s"})},
			{Label: "one agent alone is named", View: view(
				RunRow{State: StateRunning, Kind: RunKindAgent, Subject: "researcher-1", Aside: "Say where the round counter is read", Clock: "1m 12s"})},
			{Label: "a wait and a retry hold the turn like a command does", View: view(
				RunRow{State: StateQueued, Kind: RunKindWait, Subject: "the quality gate the turn owes", Aside: "vet", Clock: "12s"},
				RunRow{State: StateRetrying, Kind: RunKindRetry, Subject: "anthropic overloaded", Aside: "attempt 2 of 3",
					Word: "in 8s", Clock: "1m 02s", Keys: []KeyOffer{
						{Key: "[m]", Label: "finish this turn on claude-haiku-4-5"}, {Key: "[ctrl+c]", Label: "stop the turn"}}})},
			{Label: "a background process that died", View: view(
				RunRow{State: StateFailed, Kind: RunKindProcess, Subject: "web", Aside: "npm run dev", Word: "exited 1",
					Note: "Error: listen EADDRINUSE: address already in use :::5173"})},
		}
	})
}
