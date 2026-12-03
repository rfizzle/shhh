package spendlimit

import (
	"context"
	"strings"
	"testing"

	"github.com/rfizzle/agentcore/meter"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/llm/pricing"
)

// 1000 characters estimate to 250 tokens.
func prompt(chars int) []llm.Message {
	return []llm.Message{{Role: llm.RoleUser, Content: strings.Repeat("x", chars)}}
}

func table() *pricing.Table {
	return pricing.NewTable(map[string]pricing.ModelPricing{
		"plain": {InputCostPerToken: 0.001, OutputCostPerToken: 0.01},
		"tiered": {InputCostPerToken: 0.001, OutputCostPerToken: 0.01,
			LongFrom: 200, LongInputCostPerToken: 0.002, LongOutputCostPerToken: 0.02},
	})
}

func TestTheFloorIsThePromptAtTheInputRate(t *testing.T) {
	for _, c := range []struct {
		name   string
		model  string
		prompt int64
		want   float64
		ok     bool
	}{
		{"the standard rate", "plain", 100, 0.1, true},
		{"one below the threshold", "tiered", 199, 0.199, true},
		{"at the threshold the long rate applies", "tiered", 200, 0.4, true},
		{"above it", "tiered", 300, 0.6, true},
		{"a model the table does not know", "nameless", 100, 0, false},
	} {
		got, ok := Floor(table(), c.model, c.prompt)
		if ok != c.ok || (ok && (got < c.want-1e-9 || got > c.want+1e-9)) {
			t.Errorf("%s: floor = %v, %v; want %v, %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

func TestARequestWhosePromptPassesTheCapIsNotSent(t *testing.T) {
	l := meter.New(table())
	l.Record(meter.Origin{Source: meter.SourceAgent}, "plain", llm.Usage{PromptTokens: 400}) // $0.40
	// Cap $1: 250 tokens of prompt is $0.25 more, so $0.65 stays under it.
	if err := Check(l, table(), 100, "p", "plain", prompt(1000)); err != nil {
		t.Fatalf("under the cap: %v", err)
	}
	// 2400 characters is 600 tokens, $0.60 more, which reaches $1.00 exactly.
	err := Check(l, table(), 100, "p", "plain", prompt(2400))
	if err == nil {
		t.Fatal("a request reaching the cap was sent")
	}
	// It is the cap's own refusal to everything that already knows one, with
	// the ledger's figures, and its text still parses as one.
	c, ok := meter.AsCap(err)
	if !ok || c.Cap != 1 || c.Spent < 0.39 || c.Spent > 0.41 {
		t.Fatalf("cap = %+v, %v", c, ok)
	}
	if r, ok := meter.ReadCap(err.Error()); !ok || r.Cap != 1 {
		t.Fatalf("text %q does not read back as a cap", err.Error())
	}
}

func TestTheFloorUsesTheLongRateWhereThePromptReachesTheThreshold(t *testing.T) {
	l := meter.New(table())
	// 800 characters is 200 tokens: $0.20 standard, $0.40 long.
	if err := Check(l, table(), 30, "p", "tiered", prompt(796)); err != nil {
		t.Fatalf("199 tokens: %v", err)
	}
	if err := Check(l, table(), 30, "p", "tiered", prompt(800)); err == nil {
		t.Fatal("200 tokens priced at the standard rate")
	}
}

func TestWhatTheFloorCannotKnowPasses(t *testing.T) {
	l := meter.New(table())
	big := prompt(40000)
	for name, err := range map[string]error{
		"no cap":            Check(l, table(), 0, "p", "plain", big),
		"a plan":            Check(l, table(), 1, meter.PlanProvider, "plain", big),
		"a model no price":  Check(l, table(), 1, "p", "nameless", big),
		"a nil price table": Check(l, nil, 1, "p", "plain", big),
	} {
		if err != nil {
			t.Errorf("%s: refused: %v", name, err)
		}
	}
}

// The request that starts under the cap and ends over it still finishes: what
// the floor cannot know is the answer.
func TestTheAnswerCanStillCrossTheCap(t *testing.T) {
	l := meter.New(table())
	l.SetBudget(meter.Budget{CapCents: 100})
	if err := Check(l, table(), 100, "p", "plain", prompt(400)); err != nil {
		t.Fatalf("refused: %v", err)
	}
	p := l.For(fake{llm.Usage{PromptTokens: 100, CompletionTokens: 1000}}, meter.SourceAgent)
	ev, err := p.StreamCompletion(context.Background(), prompt(400), llm.CompletionOpts{Model: "plain"})
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	for range ev {
	}
	if l.Total().Cost < 10 {
		t.Fatalf("spent %v, want the whole answer billed", l.Total().Cost)
	}
	if err := l.AllowRequest(); err == nil {
		t.Fatal("the next request was allowed")
	}
}

type fake struct{ usage llm.Usage }

func (fake) Name() string { return "fake" }
func (f fake) StreamCompletion(context.Context, []llm.Message, llm.CompletionOpts) (<-chan llm.StreamEvent, error) {
	ch := make(chan llm.StreamEvent, 2)
	u := f.usage
	ch <- llm.StreamEvent{Usage: &u}
	ch <- llm.StreamEvent{Done: true}
	close(ch)
	return ch, nil
}
