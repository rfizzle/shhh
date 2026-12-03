package cli

import (
	"fmt"
	"os"
	"slices"

	"github.com/rfizzle/agentcore/meter"
	"github.com/rfizzle/llm/pricing"
	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/spendreport"
)

// headlessBoundedFlows are the bounded calls an unattended run makes: the
// classifier that judges a call in auto mode, the readings, the title and the
// account of the slot, and the compaction summary.
var headlessBoundedFlows = []boundedFlow{flowClassifier, flowReading, flowTitle, flowAccount, flowCompaction}

// boundedUnpriced is the models those calls are sent to that the price table
// has no input price for. Their requests are billed and never priced, so the
// spend cap cannot see them.
func boundedUnpriced(cfg config.Config, env *sessionEnv, prices *pricing.Table) []string {
	var out []string
	for _, f := range headlessBoundedFlows {
		model := resolveFlow(cfg, f, env.provName, env.modelName).model
		if e, ok := prices.Entry(model); (!ok || e.InputCostPerToken <= 0) && !slices.Contains(out, model) {
			out = append(out, model)
		}
	}
	return out
}

// noteUnpricedBounded says once, at the start of a capped run, which bounded
// calls the cap cannot count, so that spend outside it is never silent.
// See docs/capabilities/headless.md#what-the-cap-does-not-bound.
func noteUnpricedBounded(cfg config.Config, provider string, models []string) {
	// A plan's requests are never priced, so the cap counts none of them and
	// the note would only repeat that.
	if cfg.Provider.CostCapCents <= 0 || len(models) == 0 || provider == meter.PlanProvider {
		return
	}
	fmt.Fprintf(os.Stderr, "» provider.cost_cap_cents cannot count the bounded calls (classifier, readings, title) on %v: no price for it\n", models)
}

// spendOf is the run's spend as both JSON shapes state it.
func spendOf(l *meter.Ledger, bounded []string) func() *spendreport.Report {
	return func() *spendreport.Report {
		r := spendreport.Of(l, bounded)
		return &r
	}
}
