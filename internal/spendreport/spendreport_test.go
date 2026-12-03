package spendreport

import (
	"testing"

	"github.com/rfizzle/agentcore/meter"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/llm/pricing"
)

func TestTheReportSplitsTheRunPerModelAndNamesWhatNoPriceCovered(t *testing.T) {
	l := meter.New(pricing.NewTable(map[string]pricing.ModelPricing{
		"a": {InputCostPerToken: 0.001, OutputCostPerToken: 0.002},
		"b": {InputCostPerToken: 0.01},
	}))
	agent, side := meter.Origin{Source: meter.SourceAgent}, meter.Origin{Source: meter.SourceSummary}
	l.Record(agent, "a", llm.Usage{PromptTokens: 100, CompletionTokens: 10})
	l.Record(side, "a", llm.Usage{PromptTokens: 100})
	l.Record(side, "b", llm.Usage{PromptTokens: 10})
	l.Record(side, "nameless", llm.Usage{PromptTokens: 5})
	l.Record(side, "nameless", llm.Usage{PromptTokens: 5})
	l.RecordOn(meter.PlanProvider, agent, "planned", llm.Usage{PromptTokens: 9})

	r := Of(l, nil)
	if len(r.Models) != 4 || r.Models[0].Model != "a" || r.Models[0].Requests != 2 || r.Models[0].PromptTokens != 200 {
		t.Fatalf("models = %+v", r.Models)
	}
	if c := r.Models[0].Cost; c == nil || *c < 0.2199 || *c > 0.2201 {
		t.Errorf("a cost = %v, want 0.22", c)
	}
	if r.Models[2].Cost != nil || r.Models[3].Cost != nil {
		t.Errorf("an unpriced model stated a cost: %+v", r.Models[2:])
	}
	want := []Unpriced{{"nameless", 2, ReasonNoPrice}, {"planned", 1, ReasonPlan}}
	if len(r.Unpriced) != 2 || r.Unpriced[0] != want[0] || r.Unpriced[1] != want[1] {
		t.Errorf("unpriced = %+v, want %+v", r.Unpriced, want)
	}
	if r.Cost == nil || *r.Cost != l.Total().Cost {
		t.Errorf("cost = %v, want the ledger's %v", r.Cost, l.Total().Cost)
	}
}

func TestARunNothingPricedStatesNoCost(t *testing.T) {
	l := meter.New(nil)
	l.Record(meter.Origin{Source: meter.SourceAgent}, "x", llm.Usage{PromptTokens: 3})
	if r := Of(l, nil); r.Cost != nil || r.Models[0].Cost != nil || len(r.Unpriced) != 1 {
		t.Errorf("report = %+v", r)
	}
	if r := Of(meter.New(nil), nil); r.Models == nil || len(r.Models) != 0 {
		t.Errorf("an empty run's models = %#v, want an empty list", r.Models)
	}
}
