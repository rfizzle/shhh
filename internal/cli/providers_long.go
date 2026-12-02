package cli

import (
	"fmt"

	"github.com/rfizzle/llm/pricing"

	"github.com/rfizzle/shhh/internal/profile"
)

// longRates is a model's second rate card: the rates, per million tokens, that
// bill a whole request once its prompt reaches from tokens. A declared
// standard price stands alone, so the built-in tier is read only for a model
// that declares no price — a flat declaration over a tiered model has removed
// the tier, and the listing already says so.
func longRates(m profile.Model, prices *pricing.Table) (from int64, in, out float64, ok bool) {
	if l := m.Cost.Long; l != nil {
		return l.From, l.Input, l.Output, true
	}
	if m.Cost.HasPricing() || prices == nil {
		return 0, 0, 0, false
	}
	e, found := prices.Entry(m.ID)
	if !found || !e.Tiered() {
		return 0, 0, 0, false
	}
	return e.LongFrom, e.LongInputCostPerToken * 1_000_000, e.LongOutputCostPerToken * 1_000_000, true
}

// longCell is the second price pair and where it starts, in the form the
// standard pair is written in: `$4 / $15 from 272k`. A threshold that is not a
// whole number of thousands is written out, so it is never rounded below what
// bills.
func longCell(from int64, in, out float64) string {
	at := fmt.Sprint(from)
	if from >= 1_000 && from%1_000 == 0 {
		at = fmt.Sprintf("%dk", from/1_000)
	}
	return fmt.Sprintf("$%s / $%s from %s", modelPrice(in), modelPrice(out), at)
}
