package components

import (
	"testing"

	"github.com/rfizzle/shhh/internal/ui/golden"
)

// TestGolden_InspectorSummaryAge captures the SUMMARY block as a reading ages:
// taken this round, at the bound, behind it with the verdict no longer drawn
// as current, behind and also marked stale, and a departure that has since
// been outrun, which asks nothing.
func TestGolden_InspectorSummaryAge(t *testing.T) {
	captureGolden(t, "inspector-summary-age", "inspector summary age", []int{InspectorWidth, InspectorMaxWidth}, func(width int) []golden.Panel {
		fresh := InspectorRail{Summary: &InspectorSummary{
			Text:  "The session is auditing the repo with three agents: two have reported, one is still working.",
			State: SummaryOnTarget, Round: 8,
		}}
		atBound := InspectorRail{Summary: &InspectorSummary{
			Text:  "The session is auditing the repo with three agents.",
			State: SummaryOnTarget, Round: 5, Age: SummaryBehindRounds,
		}}
		behind := InspectorRail{Summary: &InspectorSummary{
			Text:  "The session is doing a quick assessment of the repo: it has checked git status and log, counted lines in internal/, and read the layout.",
			State: SummaryOnTarget, Round: 3, Age: 5,
		}}
		behindStale := InspectorRail{Summary: &InspectorSummary{
			Text:  "The session is doing a quick assessment of the repo: it has checked git status and log.",
			State: SummarySufficient, Round: 3, Age: 25, Stale: true,
		}}
		departure := InspectorRail{Summary: &InspectorSummary{
			Text:   "Rewriting the README's install section.",
			State:  SummaryOffTarget,
			Reason: "docs were not part of the request",
			Round:  3, Age: 6,
		}}
		return []golden.Panel{
			{Label: "taken this round", View: fresh.View(width, 0)},
			{Label: "three rounds ago, the last that reads as current", View: atBound.View(width, 0)},
			{Label: "behind: the stamp says how far, the mark is not current", View: behind.View(width, 0)},
			{Label: "behind and stale: both said", View: behindStale.View(width, 0)},
			{Label: "an off-target reading that is behind", View: departure.View(width, 0)},
		}
	})
}
