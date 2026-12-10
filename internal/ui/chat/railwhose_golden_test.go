package chat

import (
	"context"
	"testing"

	"github.com/rfizzle/agentcore/meter"
	"github.com/rfizzle/agentcore/reading"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/llm/effort"
	"github.com/rfizzle/llm/pricing"
	"github.com/rfizzle/shhh/internal/subagent"
	"github.com/rfizzle/shhh/internal/ui/golden"
)

// TestGolden_RailWhose captures what the rail says about whose its numbers
// are: the keyboard in a child, where the summary, the turn and the context
// wear the orchestrator's name and the header names the child and its model,
// the same session with the keyboard in it, where the headings are bare, and a
// bill the pricing table could not price, which keeps the block it had. The
// bill is split three ways in the first two: the orchestrator's own, the
// agents' rows summed, and the classifier's, which no row accounts for.
func TestGolden_RailWhose(t *testing.T) {
	table := pricing.NewTable(map[string]pricing.ModelPricing{
		"claude-opus-5":   {InputCostPerToken: 0.00001, OutputCostPerToken: 0.00001, MaxInputTokens: 200000},
		"claude-sonnet-5": {InputCostPerToken: 0.00001, OutputCostPerToken: 0.00001},
	})
	usage := llm.Usage{PromptTokens: 4200, CompletionTokens: 900}
	newSup := func(prices *pricing.Table) *subagent.Supervisor {
		sup := subagent.New(context.Background(), subagent.Options{Root: t.TempDir(), NewEnv: billedEnv(usage),
			Now: goldenClock, Prices: prices,
			ModelFor: func(subagent.Role, int, string) string { return "claude-sonnet-5" }})
		t.Cleanup(sup.Close)
		spawnChild(t, sup, subagent.RoleResearcher, "researcher-1")
		spawnChild(t, sup, subagent.RoleReviewer, "reviewer-1")
		waitFor(t, func() bool {
			st, ok := sup.Get("reviewer-1")
			return ok && st.Spend.In > 0
		})
		waitFor(t, func() bool {
			st, ok := sup.Get("researcher-1")
			return ok && st.Spend.In > 0
		})
		return sup
	}
	priced, unpriced := newSup(table), newSup(nil)
	captureGolden(t, "rail-whose", "the rail's blocks say whose they are", []int{130, 144}, func(width int) []golden.Panel {
		build := func(sup *subagent.Supervisor, prices *pricing.Table, attach string) string {
			// The labels are the full rail's: the quiet one keeps only
			// SUMMARY's, and draws it only while the reading speaks.
			w := Wiring{Subagents: sup, Title: "shhh code", ModelName: "claude-opus-5", Prices: prices, FullRail: true}
			if prices != nil {
				ledger := meter.New(prices)
				ledger.Record(meter.Origin{Source: meter.SourceAgent}, "claude-opus-5", llm.Usage{PromptTokens: 41200, CompletionTokens: 9800})
				ledger.Record(meter.Origin{Source: meter.SourceSubagent}, "claude-sonnet-5", usage)
				ledger.Record(meter.Origin{Source: meter.SourceSubagent}, "claude-sonnet-5", usage)
				ledger.Record(meter.Origin{Source: meter.SourceSummary}, "claude-opus-5", llm.Usage{PromptTokens: 2000, CompletionTokens: 1000})
				w.Ledger = ledger
			}
			m := frameModelWith(t, width, screenHeight, w)
			m.start = new(startFixture())
			m.effort, m.wiring.SwitchEffort = effort.High, func(effort.Level) {}
			m.transcript = goldenTranscript()
			for range 2 {
				m.agent.BeginToolRound("", nil, nil)
			}
			m.summary.writer = reading.NewSummarizer(&readingProvider{}, reading.SummaryConfig{Model: "fast"})
			m.summary.last = &reading.SummaryVerdict{
				Text:  "Auditing the repo with two agents; both are still reading and nothing has been changed.",
				State: reading.SummaryOnTarget, Round: 2, Model: "fast",
			}
			m.summary.schedule.Read(2)
			m.adoptChildren()
			m.attach(attach)
			m.invalidateRenderCache()
			m.syncViewport()
			m.viewport.SetLines(m.renderHistoryLines())
			m.viewport.GotoBottom()
			return m.View().Content
		}
		return []golden.Panel{
			{Label: "the keyboard in a child · the header names it and its model; the blocks that are the orchestrator's say so; SPEND leads with the total",
				View: build(priced, table, "researcher-1")},
			{Label: "the keyboard in the session · the headings are bare; SPEND is the same",
				View: build(priced, table, "")},
			{Label: "a bill nothing priced · the block it always was, in tokens, with the child's blocks still named",
				View: build(unpriced, nil, "researcher-1")},
		}
	})
}
