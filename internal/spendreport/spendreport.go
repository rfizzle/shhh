// Package spendreport states what a run spent, per model, in the shape the
// headless JSON outputs carry it.
//
// The ledger already knows each request's cost at the rate its own prompt fell
// in, and the session total is one number. A script accounting for a run, or
// deciding whether a cap could see all of it, needs the split: which models
// were billed, and which calls the price table knew nothing about and so
// contributed tokens and no cost.
// See docs/capabilities/headless.md#what-the-run-says-it-spent.
package spendreport

import "github.com/rfizzle/agentcore/meter"

// Why a call has no price.
const (
	// ReasonNoPrice is a model the price table does not know.
	ReasonNoPrice = "no price"
	// ReasonPlan is a request a plan paid for, which no price applies to.
	ReasonPlan = "plan"
)

// Model is one model's part of the run. Cost is absent where no call on the
// model was priced, so a zero is only ever a priced zero.
type Model struct {
	Model            string   `json:"model"`
	Requests         int      `json:"requests"`
	LongContext      int      `json:"long_context,omitempty"`
	PromptTokens     int64    `json:"prompt_tokens"`
	CompletionTokens int64    `json:"completion_tokens"`
	CachedTokens     int64    `json:"cached_tokens"`
	Cost             *float64 `json:"cost,omitempty"`
}

// Unpriced is the calls on one model that no price covered.
type Unpriced struct {
	Model    string `json:"model"`
	Requests int    `json:"requests"`
	Reason   string `json:"reason"`
}

// Report is the run's spend. Cost is in dollars, as the stream's usage cost
// is, and is absent when nothing was priced; the cap is configured in cents
// and compared against this figure divided by a hundred.
type Report struct {
	Cost     *float64   `json:"cost,omitempty"`
	Models   []Model    `json:"models"`
	Unpriced []Unpriced `json:"unpriced,omitempty"`
	// BoundedUnpriced names the models the run's bounded calls (the
	// classifier, the readings, the title) are sent to that have no price,
	// whether or not one of them has run yet: their spend is outside any cap.
	BoundedUnpriced []string `json:"bounded_unpriced,omitempty"`
}

// Of reads the ledger. The models come in first-use order, and so do the
// unpriced ones, which a reader checks first.
func Of(l *meter.Ledger, boundedUnpriced []string) Report {
	r := Report{Models: []Model{}, BoundedUnpriced: boundedUnpriced}
	type key struct {
		model string
		plan  bool
	}
	at := map[string]int{}
	unpriced := map[key]int{}
	for _, e := range l.Entries() {
		i, ok := at[e.Model]
		if !ok {
			i = len(r.Models)
			at[e.Model] = i
			r.Models = append(r.Models, Model{Model: e.Model})
		}
		m := &r.Models[i]
		m.Requests += e.Requests
		m.LongContext += e.LongContext
		m.PromptTokens += e.In
		m.CompletionTokens += e.Out
		m.CachedTokens += e.Cached
		if e.Priced {
			var c float64
			if m.Cost != nil {
				c = *m.Cost
			}
			c += e.Cost
			m.Cost = &c
			continue
		}
		k := key{e.Model, e.Provider == meter.PlanProvider}
		j, ok := unpriced[k]
		if !ok {
			reason := ReasonNoPrice
			if k.plan {
				reason = ReasonPlan
			}
			j = len(r.Unpriced)
			unpriced[k] = j
			r.Unpriced = append(r.Unpriced, Unpriced{Model: e.Model, Reason: reason})
		}
		r.Unpriced[j].Requests += e.Requests
	}
	if t := l.Total(); t.Priced {
		c := t.Cost
		r.Cost = &c
	}
	return r
}
