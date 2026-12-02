package cli

import (
	"strings"
	"testing"

	"github.com/rfizzle/llm/pricing"
	"github.com/rfizzle/shhh/internal/storage"
)

// tieredPrices is a table whose one model bills a request of 100k prompt
// tokens or more at double the standard rate.
func tieredPrices() *pricing.Table {
	return pricing.NewTable(map[string]pricing.ModelPricing{
		"tiered": {
			InputCostPerToken: 0.000001, OutputCostPerToken: 0.00001,
			LongFrom: 100_000, LongInputCostPerToken: 0.000002, LongOutputCostPerToken: 0.00002,
		},
	})
}

// billedOf is what the session charged two requests of the tiered model, one
// over the threshold, each with a thousand tokens out.
func billedOf(t *testing.T) float64 {
	t.Helper()
	var billed float64
	for _, prompt := range []int64{150_000, 1_000} {
		in, out, _, ok := tieredPrices().PriceTokens("tiered", pricing.Tokens{Input: prompt, Output: 1_000})
		if !ok {
			t.Fatal("the model is unpriced")
		}
		billed += in + out
	}
	return billed
}

// A total of the tokens cannot know which request was long, so a re-price of
// it reads below what was billed. That is the reading the store used to give.
func TestMetricsCost_ATotalCannotKnowWhichRequestWasLong(t *testing.T) {
	in, out := int64(151_000), int64(2_000)
	flat, ok := metricsCost(tieredPrices(), "tiered", &in, &out)
	if !ok || flat >= billedOf(t) {
		t.Fatalf("flat re-price %v should be below the billed %v", flat, billedOf(t))
	}
}

// Rows that carry what they were billed are summed as billed.
func TestMetricsBilled_SumsWhatWasBilled(t *testing.T) {
	in, out := int64(151_000), int64(2_000)
	billed := billedOf(t)
	cost, priced, standard := metricsBilled(tieredPrices(), "tiered", 2, &in, &out,
		storage.Billed{Cost: billed, Costed: 2, CostedIn: in, CostedOut: out})
	if !priced || cost != billed || standard != 0 {
		t.Fatalf("billed rows read %v priced=%v standard=%d, want %v", cost, priced, standard, billed)
	}
}

// A row recorded before the cost was kept is costed at the standard rate, as
// it always was, and counted so the report can say so; the rows beside it
// keep their bill.
func TestMetricsBilled_ARowFromBeforeIsStandardAndCounted(t *testing.T) {
	prices := tieredPrices()
	in, out := int64(151_000+20_000), int64(2_000+1_000)
	billed := billedOf(t)
	cost, priced, standard := metricsBilled(prices, "tiered", 3, &in, &out,
		storage.Billed{Cost: billed, Costed: 2, CostedIn: 151_000, CostedOut: 2_000})
	old, _ := metricsCost(prices, "tiered", ptrInt64(20_000), ptrInt64(1_000))
	if !priced || standard != 1 || cost != billed+old {
		t.Fatalf("mixed group reads %v standard=%d, want %v and 1", cost, standard, billed+old)
	}
}

// A model nothing can price stays unpriced, with or without a bill recorded.
func TestMetricsBilled_AnUnpricedModelStaysUnpriced(t *testing.T) {
	in, out := int64(1_000), int64(100)
	if _, priced, standard := metricsBilled(tieredPrices(), "unknown", 1, &in, &out, storage.Billed{}); priced || standard != 0 {
		t.Fatalf("an unpriced model reads priced=%v standard=%d", priced, standard)
	}
}

// The report states how many requests were costed at standard rates, and says
// nothing where every row was billed.
func TestMetricsReport_MarksRowsCostedAtStandardRates(t *testing.T) {
	in, out := int64(10_000), int64(1_000)
	old := metricsData{Prices: tieredPrices(), Window: "all time", Summary: []storage.ProviderMetrics{
		{Provider: "p", Model: "tiered", Count: 2, TotalTokensIn: &in, TotalTokensOut: &out},
	}}
	if got := metricsReport(old).String(); !strings.Contains(got, "2 requests costed at standard rates: recorded before per-request pricing") {
		t.Fatalf("the report does not mark the old rows:\n%s", got)
	}
	billedRows := old
	billedRows.Summary = []storage.ProviderMetrics{{Provider: "p", Model: "tiered", Count: 2,
		TotalTokensIn: &in, TotalTokensOut: &out,
		Billed: storage.Billed{Cost: 0.05, Costed: 2, CostedIn: in, CostedOut: out}}}
	if got := metricsReport(billedRows).String(); strings.Contains(got, "standard rates") {
		t.Fatalf("a billed report carries the mark:\n%s", got)
	}
}
