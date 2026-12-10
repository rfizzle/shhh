package chat

import (
	"context"
	"strings"
	"testing"

	"github.com/rfizzle/agentcore/meter"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/llm/pricing"
	"github.com/rfizzle/shhh/internal/observe"
	"github.com/rfizzle/shhh/internal/spend"
	"github.com/rfizzle/shhh/internal/ui/components"
)

// spendModel is a session wired the way the CLI wires one: a ledger behind
// the provider gate, and a pricing table that knows the session's model and a
// cheaper one for the background to run on.
func spendModel(t *testing.T) (Model, *meter.Ledger) {
	t.Helper()
	table := pricing.NewTable(map[string]pricing.ModelPricing{
		"gpt-4o": {InputCostPerToken: 0.00001, OutputCostPerToken: 0.00002, MaxInputTokens: 200000},
		"cheap":  {InputCostPerToken: 0.0000001, OutputCostPerToken: 0.0000002},
	})
	ledger := meter.New(table)
	m := New([]llm.Message{{Role: llm.RoleSystem, Content: "sys"}}, mockStream, Wiring{
		Prices:    table,
		ModelName: "gpt-4o",
		Ledger:    ledger,
	})
	return m, ledger
}

// Background spend used to be added straight to the session totals, which the
// next agent round then overwrote from its own accounting. Billing at the
// gate means there is only one place the number comes from, so a round cannot
// erase what the classifier and the summary spent before it.
func TestSpend_BackgroundSpendSurvivesTheNextRound(t *testing.T) {
	m, ledger := spendModel(t)
	m.vitals.startTurn()

	ledger.Record(meter.Origin{Source: meter.SourceSummary}, "cheap", llm.Usage{PromptTokens: 800, CompletionTokens: 30})
	ledger.Record(meter.Origin{Source: spend.SourceClassifier}, "cheap", llm.Usage{PromptTokens: 500, CompletionTokens: 20})
	ledger.Record(meter.Origin{Source: meter.SourceAgent}, "gpt-4o", llm.Usage{PromptTokens: 1000, CompletionTokens: 100})
	m.accumulateUsage(&llm.Usage{PromptTokens: 1000, CompletionTokens: 100})

	if got := m.sessionSpend(); got.In != 2300 || got.Out != 150 {
		t.Fatalf("the session keeps every request it paid for: want ↑2300 ↓150, got ↑%d ↓%d", got.In, got.Out)
	}
	// The agent's own figure stays the agent's own — the rail distinguishes
	// "what this turn is costing" from "what this session is costing".
	if m.TotalTokensIn != 1000 || m.TotalTokensOut != 100 {
		t.Fatalf("the agent's own spend is its turns alone, got ↑%d ↓%d", m.TotalTokensIn, m.TotalTokensOut)
	}
}

func TestSpend_CockpitNamesTheConfiguredWarning(t *testing.T) {
	m, ledger := spendModel(t)
	ledger.SetBudget(meter.Budget{WarningCents: 1})
	ledger.Record(meter.Origin{Source: meter.SourceAgent}, "gpt-4o", llm.Usage{PromptTokens: 1_000})

	if extra := strings.Join(m.cockpitData(true).Extra, " "); !strings.Contains(extra, "spend warning") {
		t.Fatalf("cockpit extras = %q, want spend warning", extra)
	}
}

// A session says so once a request was billed at a model's higher rate, on
// the rail and on /stats, from the ledger's own count; before that, and for a
// model with one rate, neither says anything.
func TestSpend_LongContextRequestsAreNamedOnTheRailAndOnStats(t *testing.T) {
	table := pricing.NewTable(map[string]pricing.ModelPricing{
		"tiered": {InputCostPerToken: 1e-6, OutputCostPerToken: 2e-6, LongFrom: 1_000,
			LongInputCostPerToken: 2e-6, LongOutputCostPerToken: 4e-6},
	})
	ledger := meter.New(table)
	m := New([]llm.Message{{Role: llm.RoleSystem, Content: "sys"}}, mockStream, Wiring{
		Prices: table, ModelName: "tiered", Ledger: ledger,
	})
	say := func() (string, string) {
		rows := m.spendScreenData().Rows
		return strings.Join(m.cockpitData(true).Extra, " "), rows[0].LongContext + "|" + rows[1].LongContext
	}
	ledger.Record(meter.Origin{Source: meter.SourceAgent}, "tiered", llm.Usage{PromptTokens: 400, CompletionTokens: 10})
	if rail, stats := say(); strings.Contains(rail, components.LongContextWord) || stats != "|" {
		t.Fatalf("under the threshold: rail %q, stats %q", rail, stats)
	}
	ledger.Record(meter.Origin{Source: meter.SourceAgent}, "tiered", llm.Usage{PromptTokens: 1_500, CompletionTokens: 10})
	// The session's own figure for the request is the ledger's: a request over
	// the threshold is one request at the higher rate on both.
	u := llm.Usage{PromptTokens: 1_500, CompletionTokens: 10}
	if got, _ := m.usageCost(u); got != 1_500*2e-6+10*4e-6 {
		t.Fatalf("the turn's figure for a request over the threshold = %v, want the higher rate", got)
	}
	want := "1 of 2 requests at the long-context rate"
	if rail, stats := say(); !strings.Contains(rail, components.LongContextWord) || stats != want+"|"+want {
		t.Fatalf("over the threshold: rail %q, stats %q", rail, stats)
	}
}

// The route through the program: a reply whose reported prompt is past the
// model's threshold is billed at the higher rate by the ledger, the rail says
// so beside the spend, and /stats counts it.
func TestProgram_ALongPromptIsNamedOnTheRailAndOnStats(t *testing.T) {
	table := pricing.NewTable(map[string]pricing.ModelPricing{
		"tiered": {InputCostPerToken: 1e-6, OutputCostPerToken: 2e-6, LongFrom: 1_000,
			LongInputCostPerToken: 2e-6, LongOutputCostPerToken: 4e-6},
	})
	ledger := meter.New(table)
	p := &programProvider{turns: []programTurn{{text: "a long prompt answered",
		usage: &llm.Usage{PromptTokens: 1_500, CompletionTokens: 10}}}}
	// The gate the CLI puts around the provider bills each request as it
	// closes; here the stream func stands in for it.
	stream := func(msgs []llm.Message, choice string) (<-chan llm.StreamEvent, context.CancelFunc, error) {
		events, cancel, err := streamOf(p)(msgs, choice)
		if err != nil {
			return nil, nil, err
		}
		out := make(chan llm.StreamEvent, 2)
		go func() {
			defer close(out)
			for ev := range events {
				if ev.Usage != nil {
					ledger.Record(meter.Origin{Source: meter.SourceAgent}, "tiered", *ev.Usage)
				}
				out <- ev
			}
		}()
		return out, cancel, nil
	}
	m := New([]llm.Message{{Role: llm.RoleSystem, Content: "sys"}}, stream, Wiring{
		Prices: table, ModelName: "tiered", Ledger: ledger,
	})
	tm := runProgram(t, m)

	tm.Type("how is this billed")
	tm.Send(programEnter)
	waitForText(t, tm, "long-context rate")
	tm.Type("/stats")
	tm.Send(programEnter)
	waitForText(t, tm, "1 of 1 request at the")
}

// Background work runs on a cheaper model, and pricing it at the session's
// rate is how a session overstates what it cost.
func TestSpend_EachSourceIsPricedAtItsOwnModel(t *testing.T) {
	_, ledger := spendModel(t)
	ledger.Record(meter.Origin{Source: meter.SourceAgent}, "gpt-4o", llm.Usage{PromptTokens: 1000, CompletionTokens: 0})
	ledger.Record(meter.Origin{Source: meter.SourceSummary}, "cheap", llm.Usage{PromptTokens: 1000, CompletionTokens: 0})

	agentCost := ledger.SourceTotal(meter.SourceAgent).Cost
	summaryCost := ledger.SourceTotal(meter.SourceSummary).Cost
	if agentCost <= summaryCost*10 {
		t.Fatalf("the same tokens on a cheaper model cost less: agent %v, summary %v", agentCost, summaryCost)
	}
}

// The rail's session line is the whole bill; the share's own line is the agent's.
func TestSpend_InspectorSeparatesTheAgentFromTheSession(t *testing.T) {
	m, ledger := spendModel(t)
	m.vitals.startTurn()
	ledger.Record(meter.Origin{Source: meter.SourceAgent}, "gpt-4o", llm.Usage{PromptTokens: 1000, CompletionTokens: 100})
	m.accumulateUsage(&llm.Usage{PromptTokens: 1000, CompletionTokens: 100})
	ledger.Record(meter.Origin{Source: meter.SourceSubagent, Label: "writer-1"}, "gpt-4o", llm.Usage{PromptTokens: 5000, CompletionTokens: 500})

	s := m.inspectorSpend()
	if s == nil {
		t.Fatal("a session that has spent something has a spend block")
	}
	shares := m.spendShares()
	if len(shares) != 1 {
		t.Fatalf("everything ran on one model, so there is one share: %+v", shares)
	}
	if row := shares[0]; shareLabel(row.own) == s.Session || shareLabel(row.children) == "" {
		t.Fatalf("children are part of the session and not part of the agent, and say what they cost: share %+v, session %q", row, s.Session)
	}
}

// The model shares are of one bill: every model's share, its own requests
// and its children's, adds up to the session total the rail states, all of it
// the figure priced as it went (docs/interface/surfaces.md#the-inspector-rail).
func TestInspectorRail_SpendSharesSumToTheSessionTotal(t *testing.T) {
	m, ledger := spendModel(t)
	ledger.Record(meter.Origin{Source: meter.SourceAgent}, "gpt-4o", llm.Usage{PromptTokens: 12_000, CompletionTokens: 900, CachedTokens: 8_000})
	ledger.Record(meter.Origin{Source: spend.SourceClassifier}, "cheap", llm.Usage{PromptTokens: 3_000, CompletionTokens: 40})
	ledger.Record(meter.Origin{Source: meter.SourceSummary}, "cheap", llm.Usage{PromptTokens: 2_000, CompletionTokens: 120})
	ledger.Record(meter.Origin{Source: meter.SourceAgent}, "gpt-4o", llm.Usage{PromptTokens: 14_000, CompletionTokens: 600})

	shares := m.spendShares()
	if len(shares) != 2 {
		t.Fatalf("three sources on two models are two rows: %+v", shares)
	}
	var sum float64
	for _, s := range shares {
		sum += s.own.Cost + s.children.Cost
	}
	total := ledger.Total().Cost
	if diff := sum - total; diff > 1e-12 || diff < -1e-12 {
		t.Fatalf("the rows cost %v and the session %v", sum, total)
	}

	rail := m.inspectorSpend()
	main, aux := shares[0], shares[1]
	if main.model != "gpt-4o" || spendWords(main) != "main" {
		t.Fatalf("the session's own model is the first share, its turns called main: %+v", main)
	}
	if aux.model != "cheap" || spendWords(aux) != "classifier · summary" {
		t.Fatalf("the small model's share names both kinds of request it answered: %+v", aux)
	}
	if rail.Session != formatCost(total) {
		t.Fatalf("the rail states the whole bill: session %q, want %q", rail.Session, formatCost(total))
	}
}

// A child that ran on a model nothing else did has a share of its own, and a
// source that spent nothing is not named.
func TestSpendShares_AFanOutOnAnotherModelIsAShareOfItsOwn(t *testing.T) {
	m, ledger := spendModel(t)
	ledger.Record(meter.Origin{Source: meter.SourceAgent}, "gpt-4o", llm.Usage{PromptTokens: 1_000, CompletionTokens: 100})
	ledger.Record(meter.Origin{Source: spend.SourceClassifier}, "gpt-4o", llm.Usage{})
	ledger.Record(meter.Origin{Source: meter.SourceSubagent, Label: "writer-1"}, "cheap", llm.Usage{PromptTokens: 5_000, CompletionTokens: 500})

	shares := m.spendShares()
	if len(shares) != 2 {
		t.Fatalf("two models billed: %+v", shares)
	}
	if got := shares[0].sources; len(got) != 1 || got[0] != meter.SourceAgent {
		t.Fatalf("a classifier that spent nothing is not named: %v", got)
	}
	if child := shares[1]; child.model != "cheap" || shareLabel(child.own) != "" || shareLabel(child.children) == "" {
		t.Fatalf("the child's model carries the child's share and nothing else: %+v", child)
	}
}

// The observer is what persists a session's cost, so it has to be told what
// the whole session spent — and at what price, since the session is a mixture
// of models the recorder cannot price for itself.
func TestSpend_ObserverReportsThePricedSessionTotal(t *testing.T) {
	var gotIn, gotOut int64
	var gotCost float64
	var gotPriced bool
	m, ledger := spendModel(t)
	m.wiring.Observer = observe.Observer{Usage: func(_, in, out int64, cost float64, priced bool) {
		gotIn, gotOut, gotCost, gotPriced = in, out, cost, priced
	}}
	m.vitals.startTurn()

	ledger.Record(meter.Origin{Source: meter.SourceSubagent, Label: "writer-1"}, "cheap", llm.Usage{PromptTokens: 2000, CompletionTokens: 200})
	ledger.Record(meter.Origin{Source: meter.SourceAgent}, "gpt-4o", llm.Usage{PromptTokens: 1000, CompletionTokens: 100})
	m.accumulateUsage(&llm.Usage{PromptTokens: 1000, CompletionTokens: 100})

	if gotIn != 3000 || gotOut != 300 {
		t.Fatalf("the recorded session is every request it made, got ↑%d ↓%d", gotIn, gotOut)
	}
	if !gotPriced || gotCost <= 0 {
		t.Fatalf("the cost travels with the tokens, got %v priced=%v", gotCost, gotPriced)
	}
	if want := ledger.Total().Cost; gotCost != want {
		t.Fatalf("the recorded cost is the ledger's: want %v, got %v", want, gotCost)
	}
}

// /clear starts the accounting over, spend included.
func TestSpend_ClearResetsTheLedger(t *testing.T) {
	m, ledger := spendModel(t)
	ledger.Record(meter.Origin{Source: meter.SourceAgent}, "gpt-4o", llm.Usage{PromptTokens: 1000, CompletionTokens: 100})
	m.startNewSession()

	if got := m.sessionSpend(); got.In != 0 || got.Out != 0 || got.Cost != 0 {
		t.Fatalf("a cleared session has spent nothing, got %+v", got)
	}
}

// A session assembled without a ledger still reports what the agent spent,
// rather than reporting nothing.
func TestSpend_NoLedgerFallsBackToTheAgentsOwnAccounting(t *testing.T) {
	m := vitalsModel(t)
	m.vitals.startTurn()
	m.accumulateUsage(&llm.Usage{PromptTokens: 1000, CompletionTokens: 100})

	if got := m.sessionSpend(); got.In != 1000 || got.Out != 100 || !got.Priced {
		t.Fatalf("without a ledger the agent's own accounting answers, got %+v", got)
	}
}

// A summary reading is spend, and it is the summary's spend — not a mystery
// increase in what the agent's turns cost.
func TestSpend_SummaryIsAttributedToTheSummary(t *testing.T) {
	m := summaryModel(t, &readingProvider{text: "Reading the loop."})
	m = applyReading(t, m)

	if got := m.wiring.Ledger.SourceTotal(meter.SourceSummary); got.In != 800 || got.Out != 30 {
		t.Fatalf("the reading is billed to the summary, got %+v", got)
	}
	if got := m.wiring.Ledger.SourceTotal(meter.SourceAgent); got.In != 0 {
		t.Fatalf("and not to the agent, got %+v", got)
	}
}

// The heading's turn figure is the turn's cost, and a turn that has closed
// still cost what its close row says: the heading keeps that figure until
// the next turn opens, rather than going blank the moment the turn's books
// are closed into the history (docs/interface/surfaces.md#the-inspector-rail).
func TestSpend_TheTurnFigureSurvivesTheClose(t *testing.T) {
	m := turnModel(t)
	m = sendText(t, m, "raise the cap")
	m.accumulateUsage(&llm.Usage{PromptTokens: 1200, CompletionTokens: 80})
	running := m.inspectorSpend()
	if running == nil || running.Turn == "" {
		t.Fatalf("a running turn that has spent states it on the heading: %+v", running)
	}

	m = finishTurn(t, m)
	if m.turnOpen || m.vitals.open {
		t.Fatalf("the turn should have closed: open %v, books open %v", m.turnOpen, m.vitals.open)
	}
	closed := m.inspectorSpend()
	if closed == nil || closed.Turn != running.Turn {
		t.Fatalf("the closed turn's figure went from the heading: running %q, closed %+v", running.Turn, closed)
	}
	if c := lastClose(t, m); c.Spend != closed.Turn {
		t.Fatalf("the heading and the close row state the turn two ways: heading %q, close %q", closed.Turn, c.Spend)
	}

	// The next turn opening is what retires it: the heading is that turn's
	// own from there, and it has spent nothing yet.
	m.vitals.startTurn()
	if next := m.inspectorSpend(); next == nil || next.Turn != "" {
		t.Fatalf("the next turn's heading carried the last turn's figure: %+v", next)
	}
}

// spendWords is the kinds of request a share names, as the screen words them.
func spendWords(sh spendShare) string {
	var words []string
	for _, src := range sh.sources {
		words = append(words, spendWord(src))
	}
	return strings.Join(words, " · ")
}

// TestInspectorSpend_SharesAreTheScreens: the rail's SPEND block is its
// heading and the session total; the per-model shares it once drew are the
// /stats screen's, and the screen still carries every one of them.
func TestInspectorSpend_SharesAreTheScreens(t *testing.T) {
	m, ledger := spendModel(t)
	m.wiring.FullRail = true // SPEND is the full rail's block
	ledger.Record(meter.Origin{Source: meter.SourceAgent}, "gpt-4o", llm.Usage{PromptTokens: 12_000, CompletionTokens: 900})
	ledger.Record(meter.Origin{Source: spend.SourceClassifier}, "cheap", llm.Usage{PromptTokens: 3_000, CompletionTokens: 40})

	rail := stripANSI(strings.Join(m.inspectorData().Lines(components.InspectorWidth, 0), "\n"))
	// The heading leads with the session total; with no agent there is nothing
	// to divide it between, so no line under it.
	heading := ""
	for _, line := range strings.Split(rail, "\n") {
		if strings.Contains(line, "SPEND") {
			heading = line
		}
	}
	if !strings.HasSuffix(strings.TrimRight(heading, " "), formatCost(ledger.Total().Cost)) {
		t.Fatalf("the rail leads with the session total:\n%s", rail)
	}
	if strings.Contains(rail, "session total") || strings.Contains(rail, "agents $") {
		t.Fatalf("a session with no agents has no line to break the total down:\n%s", rail)
	}
	for _, name := range []string{"gpt-4o", "cheap", "classifier"} {
		if strings.Contains(rail, name) {
			t.Fatalf("the rail draws no per-model share, found %q:\n%s", name, rail)
		}
	}
	models := 0
	for _, r := range m.spendScreenData().Rows {
		if r.Kind == components.SpendModel {
			models++
		}
	}
	if models != 2 {
		t.Fatalf("/stats carries both models' shares, got %d", models)
	}
}
