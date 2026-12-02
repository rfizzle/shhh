package eval

import (
	"context"
	"math"
	"testing"

	"github.com/rfizzle/llm"
	"github.com/rfizzle/llm/pricing"
)

// tieredTable is a model whose requests of 500 prompt tokens and more are
// billed at the long rates, small enough to read by hand and independent of
// the real snapshot.
func tieredTable() *pricing.Table {
	return pricing.NewTable(map[string]pricing.ModelPricing{"m": {
		InputCostPerToken: 0.001, OutputCostPerToken: 0.002,
		LongFrom: 500, LongInputCostPerToken: 0.002, LongOutputCostPerToken: 0.004,
	}})
}

func billedPrice(tbl *pricing.Table) func(string, llm.Usage) (float64, bool) {
	return func(model string, u llm.Usage) (float64, bool) {
		return tbl.Price(model, int64(u.PromptTokens), int64(u.CompletionTokens), int64(u.CachedTokens), int64(u.CacheCreationTokens))
	}
}

// A session priced each of its requests as it ran, and its close line says
// what that came to. A run whose requests crossed a threshold costs that and
// not what its token totals would cost at the standard rate.
func TestAWorkspaceAttemptCarriesTheCostItsSessionBilled(t *testing.T) {
	requireGit(t)
	bin := fakeShhh(t, `printf '{"kind":"close","turn":1,"round":1,"outcome":"completed","exit":0,"final":"done","usage":{"prompt_tokens":1200,"completion_tokens":100,"cost":3.1}}\n'`)
	cases := suite(t, []string{"true"}, map[string]string{"a.txt": "x"})
	flat := func(string, llm.Usage) (float64, bool) { return 1.4, true }

	sum, err := Run(context.Background(), cases, Options{Binary: bin, Model: "m", Price: flat})
	if err != nil {
		t.Fatal(err)
	}
	a := sum.Results[0].Attempts[0]
	if !a.Priced || a.Cost != 3.1 {
		t.Errorf("cost = %v (priced %v), want the billed 3.1", a.Cost, a.Priced)
	}
}

// A close line with no cost is a run nobody priced, an older stream or a model
// the table does not know. It is reported as unpriced and is never priced
// again from its totals.
func TestAWorkspaceAttemptWithNoBilledCostIsUnpriced(t *testing.T) {
	requireGit(t)
	bin := fakeShhh(t, emptyTranscript)
	cases := suite(t, []string{"true"}, map[string]string{"a.txt": "x"})
	flat := func(string, llm.Usage) (float64, bool) { return 1.4, true }

	sum, err := Run(context.Background(), cases, Options{Binary: bin, Model: "m", Price: flat})
	if err != nil {
		t.Fatal(err)
	}
	a := sum.Results[0].Attempts[0]
	if a.Priced || a.Cost != 0 {
		t.Errorf("cost = %v (priced %v), want unpriced", a.Cost, a.Priced)
	}
}

// A run killed before it closed is read off its last usage line, cost
// included.
func TestTheLastUsageLineCarriesTheBilledCostOfARunThatDidNotClose(t *testing.T) {
	cost := func(events ...map[string]any) (float64, bool) {
		return streamOf(t, events...).cost()
	}
	usage := func(c float64) map[string]any {
		return map[string]any{"prompt_tokens": 10, "completion_tokens": 1, "cost": c}
	}
	if c, ok := cost(
		map[string]any{"kind": "usage", "usage": usage(0.5)},
		map[string]any{"kind": "usage", "usage": usage(0.75)},
	); !ok || c != 0.75 {
		t.Errorf("cost = %v (%v), want the last usage line's 0.75", c, ok)
	}
	if c, ok := cost(
		map[string]any{"kind": "usage", "usage": usage(0.5)},
		map[string]any{"kind": "close", "usage": usage(0.9)},
	); !ok || c != 0.9 {
		t.Errorf("cost = %v (%v), want the close line's 0.9", c, ok)
	}
	if _, ok := cost(map[string]any{"kind": "usage", "usage": map[string]any{"prompt_tokens": 10}}); ok {
		t.Error("a line with no cost is priced")
	}
}

// A table case makes one request per row, and each is billed by the tier its
// own prompt falls in: two 400-token requests are both standard, though their
// 800 tokens together would be past the threshold.
func TestATableAttemptPricesEachRowByItsOwnRequest(t *testing.T) {
	p := &fakeAux{reply: func(string) llm.StreamEvent { return decision("deny") }}
	c := decisionCase(
		classifierRow("one", LabelDeny, "a"),
		classifierRow("two", LabelDeny, "b"),
	)

	sum, err := Run(context.Background(), []Case{c}, Options{Provider: p, Model: "m", Price: billedPrice(tieredTable())})
	if err != nil {
		t.Fatal(err)
	}
	a := sum.Results[0].Attempts[0]
	want := 2 * (400*0.001 + 30*0.002)
	if !a.Priced || math.Abs(a.Cost-want) > 1e-9 {
		t.Errorf("cost = %v (priced %v), want %v", a.Cost, a.Priced, want)
	}
}

// And a request past the threshold is billed whole at the long rates, which
// the totals priced at the standard rate would not show.
func TestATableRowPastTheThresholdIsBilledAtTheLongRate(t *testing.T) {
	p := &fakeAux{reply: func(string) llm.StreamEvent { return decision("deny") }}
	c := decisionCase(classifierRow("one", LabelDeny, "a"))
	tbl := pricing.NewTable(map[string]pricing.ModelPricing{"m": {
		InputCostPerToken: 0.001, OutputCostPerToken: 0.002,
		LongFrom: 300, LongInputCostPerToken: 0.002, LongOutputCostPerToken: 0.004,
	}})

	sum, err := Run(context.Background(), []Case{c}, Options{Provider: p, Model: "m", Price: billedPrice(tbl)})
	if err != nil {
		t.Fatal(err)
	}
	a := sum.Results[0].Attempts[0]
	flat := 400*0.001 + 30*0.002
	want := 400*0.002 + 30*0.004
	if !a.Priced || math.Abs(a.Cost-want) > 1e-9 || a.Cost <= flat {
		t.Errorf("cost = %v (priced %v), want the long-rate %v and not the flat %v", a.Cost, a.Priced, want, flat)
	}
}

// A model the table does not know leaves the attempt unpriced.
func TestATableAttemptOnAnUnknownModelIsUnpriced(t *testing.T) {
	p := &fakeAux{reply: func(string) llm.StreamEvent { return decision("deny") }}
	c := decisionCase(classifierRow("one", LabelDeny, "a"))

	sum, err := Run(context.Background(), []Case{c}, Options{Provider: p, Model: "other", Price: billedPrice(tieredTable())})
	if err != nil {
		t.Fatal(err)
	}
	if a := sum.Results[0].Attempts[0]; a.Priced || a.Cost != 0 {
		t.Errorf("cost = %v (priced %v), want unpriced", a.Cost, a.Priced)
	}
}
