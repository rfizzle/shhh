package chat

import (
	"context"
	"testing"
	"time"

	"github.com/rfizzle/agentcore/meter"
	"github.com/rfizzle/agentcore/reading"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/llm/pricing"
	"github.com/rfizzle/shhh/internal/subagent"
	"github.com/rfizzle/shhh/internal/ui/golden"
)

// TestGolden_RailQuiet captures the quiet rail on the whole screen, with the
// frame's line beside it: at 130 columns the rail is on screen and the
// frame's line leaves the context and the bill to the rail's vitals line;
// below that there is no rail and the frame's line carries them. A healthy
// session is the map and one line; with the keyboard in a child the rail's
// line is the session's and the frame's line is the child's own context and
// its share of that same bill; when something wants the reader each block
// with something to say appears; and the setting draws every block.
func TestGolden_RailQuiet(t *testing.T) {
	table := pricing.NewTable(map[string]pricing.ModelPricing{
		"gpt-4o":          {InputCostPerToken: 0.00001, OutputCostPerToken: 0.00001},
		"claude-sonnet-5": {InputCostPerToken: 0.00001, OutputCostPerToken: 0.00001},
	})
	usage := llm.Usage{PromptTokens: 4200, CompletionTokens: 900}
	sup := subagent.New(context.Background(), subagent.Options{Root: t.TempDir(), NewEnv: billedEnv(usage),
		Now: goldenClock, Prices: table,
		ModelFor: func(subagent.Role, int, string) string { return "claude-sonnet-5" }})
	t.Cleanup(sup.Close)
	spawnChild(t, sup, subagent.RoleResearcher, "researcher-1")
	spawnChild(t, sup, subagent.RoleReviewer, "reviewer-1")
	for _, name := range []string{"researcher-1", "reviewer-1"} {
		waitFor(t, func() bool { st, ok := sup.Get(name); return ok && st.Spend.In > 0 })
	}
	waiting := railLadderChild(t)

	captureGolden(t, "rail-quiet", "the quiet rail and the frame's line beside it", goldenWidths, func(width int) []golden.Panel {
		healthy := func(attach string, full bool) string {
			ledger := meter.New(table)
			ledger.Record(meter.Origin{Source: meter.SourceAgent}, "gpt-4o", llm.Usage{PromptTokens: 41200, CompletionTokens: 9800})
			ledger.Record(meter.Origin{Source: meter.SourceSubagent}, "claude-sonnet-5", usage)
			ledger.Record(meter.Origin{Source: meter.SourceSubagent}, "claude-sonnet-5", usage)
			m := frameModelWith(t, width, screenHeight, Wiring{Subagents: sup, Title: "shhh code",
				Prices: table, ModelName: "gpt-4o", Ledger: ledger, FullRail: full})
			m.transcript = []entry{
				{kind: entryUser, text: "audit the round accounting", turn: 1},
				{kind: entryAssistant, text: "Two agents will read the loop and its tests"},
				{kind: entryTool, toolName: "read_file", toolArgs: `{"path":"internal/agent/loop.go"}`,
					toolResult: "a\nb\nc", duration: 400 * time.Millisecond, turn: 1},
			}
			m.turnCount = 1
			for range 2 {
				m.agent.BeginToolRound("", nil, nil)
			}
			m.summary.writer = reading.NewSummarizer(&readingProvider{}, reading.SummaryConfig{Model: "fast"})
			m.summary.last = &reading.SummaryVerdict{Text: "Auditing the loop with two agents; nothing has changed.",
				State: reading.SummaryOnTarget, Round: 2, Model: "fast"}
			m.summary.schedule.Read(2)
			m.adoptChildren()
			m.attach(attach)
			m.invalidateRenderCache()
			m.syncViewport()
			m.viewport.SetLines(m.renderHistoryLines())
			m.viewport.GotoBottom()
			return m.View().Content
		}
		wants := func() string {
			m := railLadderModel(t, waiting, width, screenHeight)
			m.wiring.FullRail = false
			m.summary.writer = reading.NewSummarizer(&readingProvider{}, reading.SummaryConfig{Model: "fast"})
			m.summary.last = &reading.SummaryVerdict{Text: "Rewriting the README.", State: reading.SummaryOffTarget, Round: 1,
				Reason: "rewriting the README's install section; docs were not part of the request", Model: "fast"}
			m.summary.schedule.Read(1)
			m = withTools(m, toolsFixture())
			m.accumulateUsage(&llm.Usage{PromptTokens: 100000, CompletionTokens: 400})
			m.invalidateRenderCache()
			m.syncViewport()
			m.viewport.SetLines(m.renderHistoryLines())
			m.viewport.GotoBottom()
			return m.View().Content
		}
		return []golden.Panel{
			{Label: "all is well · the rail is the map and one line of vitals; the frame's line keeps the mode, the round and the count, and below the rail's rung it carries the context and the bill",
				View: healthy("", false)},
			{Label: "something wants you · SUMMARY, ALERTS and TOOLS appear, the child waiting says why, the context is marked past its warning",
				View: wants()},
			{Label: "the keyboard in a child · the rail's vitals are the session's; the frame's line is the child's context and its share of the same bill",
				View: healthy("researcher-1", false)},
			{Label: "the full rail · appearance.full_rail draws every block, always",
				View: healthy("", true)},
		}
	})
}
