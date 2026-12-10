package components

import (
	"strings"
	"testing"
)

// healthyRail is a session where all is well: a reading on target, a turn
// with figures, three children at work and one queued, every tool source up,
// a window under its warning and a priced bill. It is every block the full
// rail draws while nothing wants the reader.
func healthyRail(quiet bool) InspectorRail {
	return InspectorRail{
		Quiet:   quiet,
		Summary: &InspectorSummary{Text: "Auditing the repo with three agents.", State: SummaryOnTarget, Round: 8},
		Turn:    &InspectorTurn{Step: 2, Tools: 10},
		Agents: []InspectorAgent{
			{Name: "orchestrator", Self: true, Focused: true, State: FanoutRunning, Spend: "$0.29", Detail: "round 8 · 12.0s"},
			{Name: "researcher-1", State: FanoutRunning, Spend: "$0.12", Tools: 4, Detail: "reading the loop", Depth: 1},
			{Name: "researcher-2", State: FanoutRunning, Spend: "$0.11", Tools: 3, Detail: "reading the tests", Depth: 1},
			{Name: "researcher-3", State: FanoutQueued, Depth: 1},
		},
		Calls:   []InspectorCall{{Name: "run", Summary: "go test ./..."}},
		Tools:   &InspectorTools{Sources: []InspectorToolSource{{Name: "built-in", State: ToolSourceUp}, {Name: "gopls", State: ToolSourceUp}}, Up: 2},
		Context: &InspectorContext{Pct: 32, Tokens: 64000, Window: 200000, WarnPct: 60, AlertPct: 80},
		Spend:   &InspectorSpend{Session: "$0.64", Lead: true, Breakdown: "orchestrator $0.29 · agents $0.23 · other $0.12"},
	}
}

// railHeadings is the block headings a rendered rail draws, by name.
func railHeadings(view string) map[string]bool {
	got := map[string]bool{}
	for _, line := range strings.Split(stripANSI(view), "\n") {
		for _, h := range []string{RailSummary, RailTurn, RailAlerts, RailAgents, RailProcesses, RailCalls, RailTools, RailContext, RailSpend} {
			if strings.HasPrefix(strings.TrimSpace(line), h) {
				got[h] = true
			}
		}
	}
	return got
}

// While all is well the quiet rail is the map and one line of vitals: no
// SUMMARY, THIS TURN, CALLS, TOOLS, CONTEXT or SPEND block.
func TestQuietRail_AHealthySessionIsTheMapAndOneLine(t *testing.T) {
	view := stripANSI(healthyRail(true).View(InspectorWidth, 0))
	heads := railHeadings(view)
	if !heads[RailAgents] {
		t.Fatalf("the map is drawn:\n%s", view)
	}
	for _, h := range []string{RailSummary, RailTurn, RailCalls, RailTools, RailContext, RailSpend} {
		if heads[h] {
			t.Errorf("%s is not a standing block in the quiet rail:\n%s", h, view)
		}
	}
	lines := strings.Split(view, "\n")
	if got := strings.TrimSpace(lines[len(lines)-1]); got != "context 32% · $0.64" {
		t.Fatalf("the rail ends on its vitals line, got %q:\n%s", got, view)
	}
	// One row an agent, and the heading: five rows, a blank, the vitals.
	if len(lines) != 7 {
		t.Fatalf("the map is one row an agent: %d rows\n%s", len(lines), view)
	}
}

// A row of the quiet map is the glyph, the name and the state word: no spend,
// no tool count and no line under it while the agent is fine.
func TestQuietRail_AnAgentRowCarriesNoSpendOrTools(t *testing.T) {
	view := stripANSI(healthyRail(true).View(InspectorMaxWidth, 0))
	for _, gone := range []string{"$0.29", "$0.12", "4 tools", "reading the loop", "round 8"} {
		if strings.Contains(view, gone) {
			t.Errorf("the quiet map does not say %q:\n%s", gone, view)
		}
	}
	for _, row := range strings.Split(view, "\n") {
		if strings.Contains(row, "researcher-1") && !strings.HasSuffix(strings.TrimRight(row, " "), "running") {
			t.Errorf("the row ends on its state word: %q", row)
		}
	}
}

// An agent that needs the person, failed or ended with no report takes a
// second row saying why; nothing else does.
func TestQuietRail_ASecondRowOnlyForAnAgentThatSpeaks(t *testing.T) {
	r := InspectorRail{Quiet: true, Agents: []InspectorAgent{
		{Name: "orchestrator", Self: true, Focused: true, State: FanoutRunning, Detail: "round 14 · 1m 02s"},
		{Name: "writer-2", State: FanoutBlocked, Detail: "apply patch (+12 −4, 1 file)", Tools: 6, Spend: "$0.40", Depth: 1},
		{Name: "researcher-1", State: FanoutRunning, Detail: "reading", Tools: 3, Depth: 1},
		{Name: "reviewer-1", State: FanoutFailed, Outcome: "failed", Detail: "cancelled", Tools: 2, Depth: 1},
		{Name: "writer-3", State: FanoutUnreported, Outcome: StateUnreported.Word(), Detail: "stopped at its round limit", Depth: 1},
		{Name: "researcher-2", State: FanoutDone, Outcome: "done", Detail: "found the leak in loop.go", Depth: 1},
	}}
	view := stripANSI(r.View(InspectorMaxWidth, 0))
	for _, want := range []string{"apply patch (+12 −4, 1 file)", "cancelled", "stopped at its round limit"} {
		if !strings.Contains(view, want) {
			t.Errorf("the second row says %q:\n%s", want, view)
		}
	}
	for _, gone := range []string{"reading", "found the leak", "round 14", "tools", "$0.40"} {
		if strings.Contains(view, gone) {
			t.Errorf("the quiet map does not say %q:\n%s", gone, view)
		}
	}
}

// SUMMARY appears when the reading is not on target, and while a reading the
// person asked for is fresh; an on-target reading nobody asked for is not
// drawn.
func TestQuietRail_AnOffTargetReadingDrawsSummaryAndAnOnTargetOneDoesNot(t *testing.T) {
	for _, tc := range []struct {
		name string
		s    InspectorSummary
		want bool
	}{
		{"on target", InspectorSummary{Text: "Fine.", State: SummaryOnTarget, Round: 8}, false},
		{"off target", InspectorSummary{Text: "Rewriting docs.", State: SummaryOffTarget, Round: 14,
			Reason: "rewriting the README's install section; docs were not part of the request"}, true},
		{"unclear", InspectorSummary{Text: "Hard to say.", State: SummaryUnclear, Round: 4}, true},
		{"has enough", InspectorSummary{Text: "Found it.", State: SummarySufficient, Round: 6}, true},
		{"on target, asked for", InspectorSummary{Text: "Fine.", State: SummaryOnTarget, Round: 8, Asked: true}, true},
		{"on target, asked for long ago", InspectorSummary{Text: "Fine.", State: SummaryOnTarget, Round: 8, Asked: true, Age: SummaryBehindRounds + 1}, false},
	} {
		r := InspectorRail{Quiet: true, Summary: &tc.s, Context: &InspectorContext{Pct: 10, Tokens: 1, Window: 10}}
		view := r.View(InspectorWidth, 0)
		if got := railHeadings(view)[RailSummary]; got != tc.want {
			t.Errorf("%s: SUMMARY drawn = %v, want %v:\n%s", tc.name, got, tc.want, stripANSI(view))
		}
	}
	off := InspectorRail{Quiet: true, Summary: &InspectorSummary{Text: "Rewriting docs.", State: SummaryOffTarget, Round: 14,
		Reason: "rewriting the README's install section; docs were not part of the request"}}
	view := stripANSI(off.View(InspectorWidth, 0))
	lines := strings.Split(view, "\n")
	if !strings.HasSuffix(strings.TrimRight(lines[0], " "), "round 14") {
		t.Errorf("the heading carries the round: %q", lines[0])
	}
	if !strings.HasPrefix(strings.TrimSpace(lines[1]), SummaryGlyph(SummaryOffTarget)+" off target · rewriting") {
		t.Errorf("the verdict line carries the reason: %q", lines[1])
	}
	if strings.Contains(view, "Rewriting docs.") {
		t.Errorf("the reading's prose is /status's:\n%s", view)
	}
}

// TOOLS appears only while a source is down, and says which.
func TestQuietRail_ToolsDrawOnlyWhenOneIsDown(t *testing.T) {
	up := InspectorRail{Quiet: true, Tools: &InspectorTools{Sources: []InspectorToolSource{
		{Name: "built-in", State: ToolSourceUp}, {Name: "gopls", State: ToolSourceUp}}, Up: 2}}
	if railHeadings(up.View(InspectorWidth, 0))[RailTools] {
		t.Fatalf("every source up draws no TOOLS:\n%s", stripANSI(up.View(InspectorWidth, 0)))
	}
	down := InspectorRail{Quiet: true, Tools: &InspectorTools{Sources: []InspectorToolSource{
		{Name: "built-in", State: ToolSourceUp}, {Name: "tracker", State: ToolSourceUp},
		{Name: "gopls", State: ToolSourceFailed, Note: "not responding"}}, Up: 2}}
	view := stripANSI(down.View(InspectorWidth, 0))
	if !strings.Contains(view, "2 of 3 up") || !strings.Contains(view, "gopls") {
		t.Fatalf("a source down draws TOOLS naming it:\n%s", view)
	}
}

// Past the context warning the vitals line marks the figure; under it, it
// does not.
func TestQuietRail_TheContextLineIsMarkedPastTheWarning(t *testing.T) {
	r := InspectorRail{Quiet: true,
		Context: &InspectorContext{Pct: 78, Tokens: 156000, Window: 200000, WarnPct: 60, AlertPct: 80},
		Spend:   &InspectorSpend{Session: "$2.46", Lead: true}}
	if got := strings.TrimSpace(stripANSI(r.View(InspectorWidth, 0))); got != "context 78% ▲ · $2.46" {
		t.Fatalf("past the warning = %q", got)
	}
	r.Context.Pct = 59
	if got := strings.TrimSpace(stripANSI(r.View(InspectorWidth, 0))); got != "context 59% · $2.46" {
		t.Fatalf("under the warning = %q", got)
	}
}

// A rail too short for its headings keeps the vitals line: it is the one home
// of the context and the bill while the rail is up.
func TestQuietRail_AShortRailKeepsTheVitalsLine(t *testing.T) {
	for _, h := range []int{4, 6, 8, 10, 12} {
		view := stripANSI(quietWantsYou().View(InspectorWidth, h))
		if !strings.Contains(view, "context 78% ▲ · $2.46") {
			t.Errorf("height %d drops the vitals line:\n%s", h, view)
		}
	}
}

// With no agents the rail is the vitals line alone, and an unpriced bill says
// its tokens.
func TestQuietRail_WithNoAgentsIsTheVitalsLine(t *testing.T) {
	r := InspectorRail{Quiet: true,
		Turn:    &InspectorTurn{Step: 1, Tools: 3},
		Context: &InspectorContext{Pct: 12, Tokens: 24000, Window: 200000, WarnPct: 60, AlertPct: 80},
		Spend:   &InspectorSpend{Turn: "~3.1k tok", Session: "~12.2k tok"}}
	if got := strings.TrimSpace(stripANSI(r.View(InspectorWidth, 0))); got != "context 12% · ~12.2k tok" {
		t.Fatalf("no agents = %q", got)
	}
}

// The full rail is every block, always: what the setting restores.
func TestFullRail_DrawsEveryBlock(t *testing.T) {
	heads := railHeadings(healthyRail(false).View(InspectorWidth, 0))
	for _, h := range []string{RailSummary, RailTurn, RailAgents, RailCalls, RailTools, RailContext, RailSpend} {
		if !heads[h] {
			t.Errorf("the full rail draws %s", h)
		}
	}
}
