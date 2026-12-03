// Package spendlimit is the check shhh makes before it sends a request, one
// step ahead of the cap the spend ledger enforces after one has been billed.
//
// The ledger refuses a request only once the recorded spend has reached the
// cap, so the request that crosses it is always allowed to finish and a run
// can pass the cap by a whole request. This package closes the part of that
// gap which can be known before the request leaves: its prompt is going to be
// billed at no less than the input rate, so a request whose prompt alone would
// carry the spend past the cap is not sent. What it cannot know is the
// answer, so a request that starts under the cap may still end over it by its
// own output.
// See docs/capabilities/headless.md#what-the-cap-does-not-bound.
package spendlimit

import (
	"fmt"

	"github.com/rfizzle/agentcore/meter"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/llm/pricing"
)

// bytesPerToken is the same rough reading the context estimate uses.
const bytesPerToken = 4

// Estimate is the prompt's size in tokens, read off the text the request
// carries: message bodies and the tool calls the assistant made. The request's
// tool definitions are left out, so the figure only ever errs low, which is
// the side a floor may err on.
func Estimate(msgs []llm.Message) int64 {
	var n int
	for _, m := range msgs {
		n += len(m.Content)
		for _, c := range m.ToolCalls {
			n += len(c.Name) + len(c.Arguments)
		}
	}
	return int64(n / bytesPerToken)
}

// Floor is the least a request of this many prompt tokens can cost on the
// model: every token at the input rate, and at the long-context input rate
// where the prompt reaches the model's threshold. It reports false for a model
// the table has no input price for, because a floor nobody can compute is not
// a floor of zero.
func Floor(prices *pricing.Table, model string, prompt int64) (float64, bool) {
	e, ok := prices.Entry(model)
	if !ok {
		return 0, false
	}
	rate := e.InputCostPerToken
	if e.TierFor(prompt) == pricing.TierLong && e.LongInputCostPerToken > 0 {
		rate = e.LongInputCostPerToken
	}
	if rate <= 0 {
		return 0, false
	}
	return float64(prompt) * rate, true
}

// Error is a request refused before it was sent. It wraps the ledger's own
// refusal, so everything that already recognises a cap (AsCap, ReadCap on its
// text) recognises this one, and it adds the floor that made the difference.
type Error struct {
	Cap   *meter.CapError
	Floor float64
}

// Error keeps the ledger's sentence as its opening, up to the closing bracket
// ReadCap parses, and says after it what is new.
func (e *Error) Error() string {
	return fmt.Sprintf("%s before sending: this request's prompt alone costs at least $%.2f more", e.Cap.Error(), e.Floor)
}

// Unwrap is the ledger's refusal.
func (e *Error) Unwrap() error { return e.Cap }

// Check refuses a request that spend so far plus its floor already carries to
// the cap. A zero cap, a provider the plan pays for, a model with no price and
// a run with nothing recorded against a cap all pass: the ledger's own gate
// keeps what it has always kept.
func Check(l *meter.Ledger, prices *pricing.Table, capCents int64, provider, model string, msgs []llm.Message) error {
	if capCents <= 0 || provider == meter.PlanProvider {
		return nil
	}
	floor, ok := Floor(prices, model, Estimate(msgs))
	if !ok {
		return nil
	}
	limit := float64(capCents) / 100
	spent := l.Total().Cost
	if spent+floor < limit {
		return nil
	}
	return &Error{Cap: &meter.CapError{Cap: limit, Spent: spent}, Floor: floor}
}
