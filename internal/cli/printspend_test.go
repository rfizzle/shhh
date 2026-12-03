package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/rfizzle/agentcore/meter"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/llm/pricing"
	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/observe"
	"github.com/rfizzle/shhh/internal/spendlimit"
	"github.com/rfizzle/shhh/internal/spendreport"
)

// A run that stopped on its cap is its own ending: a script that retried it
// as an outage would spend the same money again, so it has a code, an outcome
// and a class of its own, and the provider's classes are untouched.
func TestACostCapEndsTheRunUnderItsOwnCode(t *testing.T) {
	for name, err := range map[string]error{
		"the ledger's refusal":  &meter.CapError{Cap: 5, Spent: 5.1},
		"the floor's refusal":   &spendlimit.Error{Cap: &meter.CapError{Cap: 5, Spent: 4}, Floor: 1.2},
		"wrapped on the way up": fmt.Errorf("stream: %w", &meter.CapError{Cap: 5, Spent: 5}),
	} {
		outcome := headlessTurnOutcome(err)
		if outcome != observe.TurnCostCapped || headlessExitCode(outcome, false, false) != exitCostCapped {
			t.Errorf("%s: outcome %q, exit %d", name, outcome, headlessExitCode(outcome, false, false))
		}
		if got := failureClass(err); got != errorClassCostCap {
			t.Errorf("%s: class %q, want %q", name, got, errorClassCostCap)
		}
	}
	if observe.SessionOutcome(observe.TurnCostCapped) != observe.SessionError {
		t.Error("a capped turn does not close its session as an error")
	}
	if exitCostCapped == exitProvider || exitCostCapped == exitRejected {
		t.Error("the cap shares a code with a provider ending")
	}
}

// Both JSON shapes carry the run's cost per model and name the calls no price
// covered, and the stream's existing cost keeps its meaning.
func TestBothShapesCarryTheSpendPerModel(t *testing.T) {
	prices := pricing.NewTable(map[string]pricing.ModelPricing{"big": {InputCostPerToken: 0.001, OutputCostPerToken: 0.002}})
	ledger := meter.New(prices)
	ledger.Record(meter.Origin{Source: meter.SourceAgent}, "big", llm.Usage{PromptTokens: 100, CompletionTokens: 10})
	ledger.Record(meter.Origin{Source: meter.SourceSummary}, "nameless", llm.Usage{PromptTokens: 7})
	spend := spendOf(ledger, []string{"nameless"})

	var doc strings.Builder
	if err := writeJSONTranscript(&doc, jsonRun{spend: spend()}); err != nil {
		t.Fatal(err)
	}
	var got struct{ Spend spendreport.Report }
	if err := json.Unmarshal([]byte(doc.String()), &got); err != nil {
		t.Fatal(err)
	}
	check := func(shape string, r spendreport.Report) {
		t.Helper()
		if len(r.Models) != 2 || r.Models[0].Model != "big" || r.Models[0].Cost == nil || r.Models[1].Cost != nil {
			t.Errorf("%s: models = %+v", shape, r.Models)
		}
		if r.Cost == nil || *r.Cost != *r.Models[0].Cost {
			t.Errorf("%s: cost = %v", shape, r.Cost)
		}
		if len(r.Unpriced) != 1 || r.Unpriced[0] != (spendreport.Unpriced{Model: "nameless", Requests: 1, Reason: spendreport.ReasonNoPrice}) {
			t.Errorf("%s: unpriced = %+v", shape, r.Unpriced)
		}
		if len(r.BoundedUnpriced) != 1 || r.BoundedUnpriced[0] != "nameless" {
			t.Errorf("%s: bounded = %v", shape, r.BoundedUnpriced)
		}
	}
	check("document", got.Spend)

	var lines strings.Builder
	s := newJSONLStream(&lines)
	s.spend = spend
	s.closed(observe.Pos{Turn: 1}, observe.TurnDone, exitDone, "done", nil, llm.Usage{}, billedCost(ledger.Total()), headlessHandles{}, nil)
	var ev struct {
		Usage struct{ Cost *float64 }
		Spend spendreport.Report
	}
	if err := json.Unmarshal([]byte(lines.String()), &ev); err != nil {
		t.Fatal(err)
	}
	check("close", ev.Spend)
	if ev.Usage.Cost == nil || *ev.Usage.Cost != *ev.Spend.Cost {
		t.Errorf("usage.cost = %v, spend.cost = %v", ev.Usage.Cost, ev.Spend.Cost)
	}
}

// The models a bounded call is sent to that have no price are found before
// the first request, and said once and only when a cap is there to be blind.
func TestBoundedCallsOnAnUnpricedModelAreNamed(t *testing.T) {
	prices := pricing.NewTable(map[string]pricing.ModelPricing{"priced": {InputCostPerToken: 0.001}})
	env := &sessionEnv{provName: "openai", modelName: "priced"}
	cfg := config.Config{}
	cfg.Provider.CheapModel = "unknown-small"
	if got := boundedUnpriced(cfg, env, prices); len(got) != 1 || got[0] != "unknown-small" {
		t.Errorf("unpriced = %v", got)
	}
	cfg.Provider.CheapModel = "priced"
	if got := boundedUnpriced(cfg, env, prices); len(got) != 0 {
		t.Errorf("unpriced = %v, want none", got)
	}
}
