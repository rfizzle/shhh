package components

import (
	"testing"

	"github.com/rfizzle/shhh/internal/ui/golden"
)

// quietWantsYou is the quiet rail when something wants the reader: a reading
// off target, a standing alert, a child waiting on an answer and one that
// failed, a tool source down and a window past its warning.
func quietWantsYou() InspectorRail {
	return InspectorRail{
		Quiet: true,
		Summary: &InspectorSummary{Text: "Rewriting the README.", State: SummaryOffTarget, Round: 14,
			Reason: "rewriting the README's install section; docs were not part of the request"},
		Turn:   &InspectorTurn{Step: 3, Tools: 12, Running: true},
		Alerts: InspectorAlerts{{Label: "go test", Note: "exit 1", Turn: 3, Turns: 1, Runs: 1}},
		Agents: []InspectorAgent{
			{Name: "orchestrator", Self: true, Focused: true, State: FanoutRunning, Spend: "$0.88", Detail: "round 14 · 1m 02s"},
			{Name: "writer-2", State: FanoutBlocked, Detail: "apply patch (+12 −4, 1 file)", Spend: "$0.61", Tools: 6, Depth: 1},
			{Name: "researcher-1", State: FanoutRunning, Detail: "reading the loop", Spend: "$0.40", Tools: 9, Depth: 1},
			{Name: "reviewer-1", State: FanoutFailed, Outcome: "failed", Detail: "cancelled", Spend: "$0.21", Tools: 2, Depth: 1},
		},
		Tools: &InspectorTools{Sources: []InspectorToolSource{
			{Name: "built-in", State: ToolSourceUp}, {Name: "tracker", State: ToolSourceUp},
			{Name: "gopls", State: ToolSourceFailed, Note: "not responding"}}, Up: 2},
		Context: &InspectorContext{Pct: 78, Tokens: 156000, Window: 200000, WarnPct: 60, AlertPct: 80},
		Spend:   &InspectorSpend{Session: "$2.46", Lead: true, Breakdown: "orchestrator $0.88 · agents $1.22 · other $0.36"},
	}
}

// TestGolden_InspectorQuiet captures the quiet rail at the narrowest rail and
// the widest: a healthy session, which is the map and one line of vitals;
// the same session when something wants the reader, where each block that
// has something to say appears; the keyboard in a child, where SUMMARY keeps
// its label; a reading the person asked for; and a session with no agents,
// priced and not.
func TestGolden_InspectorQuiet(t *testing.T) {
	captureGolden(t, "inspector-quiet", "inspector quiet", []int{InspectorWidth, InspectorMaxWidth}, func(width int) []golden.Panel {
		healthy := healthyRail(true)
		healthy.Agents[0].Focused = true
		attached := quietWantsYou()
		attached.Whose = "orchestrator"
		attached.Agents[0].Focused = false
		attached.Agents[2].Focused = true
		asked := healthyRail(true)
		asked.Summary.Asked = true
		enough := healthyRail(true)
		enough.Summary = &InspectorSummary{Text: "Found the leak.", State: SummarySufficient, Round: 9}
		unclear := healthyRail(true)
		unclear.Summary = &InspectorSummary{Text: "Hard to say.", State: SummaryUnclear, Round: 9,
			Reason: "the last three rounds read files the request never named"}
		alone := InspectorRail{Quiet: true,
			Context: &InspectorContext{Pct: 12, Tokens: 24000, Window: 200000, WarnPct: 60, AlertPct: 80},
			Spend:   &InspectorSpend{Session: "$0.09", Lead: true}}
		unpriced := alone
		unpriced.Spend = &InspectorSpend{Turn: "~3.1k tok", Session: "~12.2k tok"}
		return []golden.Panel{
			{Label: "all is well · the map, one row an agent, and one line of vitals", View: healthy.View(width, 0)},
			{Label: "something wants you · SUMMARY, ALERTS and TOOLS appear, a child that needs you or failed says why, the context is marked", View: quietWantsYou().View(width, 0)},
			{Label: "the keyboard in a child · SUMMARY names whose it is; the map and the vitals are the session's", View: attached.View(width, 0)},
			{Label: "a reading you asked for with /status · drawn while it is current, on target or not", View: asked.View(width, 0)},
			{Label: "a reading that has enough · the session could stop", View: enough.View(width, 0)},
			{Label: "a reading that could not tell · and why", View: unclear.View(width, 0)},
			{Label: "no agents · the rail is the vitals line", View: alone.View(width, 0)},
			{Label: "no agents and nothing priced · the vitals line says the tokens", View: unpriced.View(width, 0)},
		}
	})
}
