package profile

// The long-context tier of a declared price, and the check that a declared
// price did not quietly remove the one the built-in table already knows.

import (
	"fmt"

	"github.com/rfizzle/llm/pricing"
)

// LongCost is the second rate card a provider bills a whole request at once
// its own prompt, cached tokens included, reaches From. The rates are per
// million tokens, as the standard ones are. A cache rate left out is the long
// input rate, the way the pricing table reads it.
type LongCost struct {
	From       int64   `toml:"from"`
	Input      float64 `toml:"input"`
	Output     float64 `toml:"output"`
	CacheRead  float64 `toml:"cache_read"`
	CacheWrite float64 `toml:"cache_write"`
}

// validate refuses a long tier that is incomplete or that would bill below
// the standard rate it steps up from: that would report less than was spent.
func (c Cost) validate(model string) error {
	l := c.Long
	if l == nil {
		return nil
	}
	if l.From <= 0 {
		return fmt.Errorf("model %q: cost.long.from is required and must be a positive prompt size in tokens", model)
	}
	if l.Input <= 0 || l.Output <= 0 {
		return fmt.Errorf("model %q: cost.long needs input and output", model)
	}
	if c.Input <= 0 || c.Output <= 0 {
		return fmt.Errorf("model %q: cost.long needs the standard input and output beside it, to step up from", model)
	}
	for _, r := range []struct {
		key        string
		long, base float64
	}{
		{"input", l.Input, c.Input}, {"output", l.Output, c.Output},
		{"cache_read", l.CacheRead, c.CacheRead}, {"cache_write", l.CacheWrite, c.CacheWrite},
	} {
		if r.long != 0 && r.long < r.base {
			return fmt.Errorf("model %q: cost.long.%s is %s, below the standard %s: a long-context rate that is lower would under-report spend",
				model, r.key, formatFloat(r.long), formatFloat(r.base))
		}
	}
	return nil
}

// fill writes the long tier onto a table entry.
func (c Cost) fill(entry *pricing.ModelPricing) {
	if l := c.Long; l != nil {
		entry.LongFrom = l.From
		entry.LongInputCostPerToken = l.Input / tokensPerMillion
		entry.LongOutputCostPerToken = l.Output / tokensPerMillion
		entry.LongCacheReadCostPerToken = l.CacheRead / tokensPerMillion
		entry.LongCacheCreationCostPerToken = l.CacheWrite / tokensPerMillion
	}
}

// ClearedTier answers whether this model's declared flat price removes a tier
// the built-in table has for it, and from what prompt size that tier started.
// A flat price outranks a tiered entry when it is laid over the table, so the
// comparison has to be against the table as it was before that overlay. A
// model that declares no price, or declares its own tier, clears nothing.
func (m Model) ClearedTier(builtin *pricing.Table) (from int64, cleared bool) {
	if !m.Cost.HasPricing() || m.Cost.Long != nil || builtin == nil {
		return 0, false
	}
	entry, ok := builtin.Entry(m.ID)
	if !ok || !entry.Tiered() {
		return 0, false
	}
	return entry.LongFrom, true
}

// Cleared is one declared flat price that removed a built-in tier.
type Cleared struct {
	Profile, Model string
	From           int64
}

// ClearedTiers lists every declared model whose flat price removes a tier the
// built-in table has, in profile order.
func ClearedTiers(profiles []Profile, builtin *pricing.Table) []Cleared {
	var out []Cleared
	for _, p := range profiles {
		for _, m := range p.declaredModels() {
			if from, ok := m.ClearedTier(builtin); ok {
				out = append(out, Cleared{Profile: p.Name, Model: m.ID, From: from})
			}
		}
	}
	return out
}

// Note is the line `shhh providers` prints for it: the model, where the tier
// started, and the two ways to settle it.
func (c Cleared) Note() string {
	from := fmt.Sprintf("%d tokens", c.From)
	if c.From%1000 == 0 {
		from = fmt.Sprintf("%dk tokens", c.From/1000)
	}
	return fmt.Sprintf("%s (%s): the flat price removes the built-in long-context rate that starts at %s of prompt, "+
		"so a request that large is billed at the standard rate; add `long = { from = %d, ... }` to the cost, or leave it if that is intended",
		c.Model, c.Profile, from, c.From)
}
