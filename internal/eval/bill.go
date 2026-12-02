package eval

import "github.com/rfizzle/llm"

// bill adds up what an attempt's own requests cost, each priced by the tier it
// fell in: the attempt's totals cannot say which request crossed a threshold.
// It stays unpriced when there is no price function or when any request is one
// the table has no price for, because a sum with a hole in it is not a cost.
type bill struct {
	price  func(string, llm.Usage) (float64, bool)
	model  string
	cost   float64
	missed bool
}

func newBill(opts Options) *bill { return &bill{price: opts.Price, model: opts.Model} }

// add prices one request.
func (b *bill) add(u llm.Usage) {
	if b.price == nil {
		return
	}
	c, ok := b.price(b.model, u)
	if !ok {
		b.missed = true
		return
	}
	b.cost += c
}

// total is the sum, and whether it means anything.
func (b *bill) total() (float64, bool) {
	if b.price == nil || b.missed {
		return 0, false
	}
	return b.cost, true
}
