package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/rfizzle/agentcore/meter"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/observe"
)

// The stream states what the session billed, request by request, so a reader
// of it never has to price the totals, which cannot know which request crossed
// a tier. A run nothing priced states no cost rather than a zero.
func TestTheStreamCarriesTheCostTheSessionBilled(t *testing.T) {
	cost := func(line string) *float64 {
		t.Helper()
		var ev struct {
			Usage struct {
				Cost *float64 `json:"cost"`
			} `json:"usage"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatal(err)
		}
		return ev.Usage.Cost
	}

	var lines strings.Builder
	s := newJSONLStream(&lines)
	s.usage(observe.Pos{Turn: 1}, llm.Usage{PromptTokens: 10}, billedCost(meter.Totals{Cost: 0.25, Priced: true}))
	s.closed(observe.Pos{Turn: 1}, observe.TurnDone, exitDone, "done", nil, llm.Usage{PromptTokens: 10}, billedCost(meter.Totals{Cost: 0.5, Priced: true}), headlessHandles{}, nil)
	s.usage(observe.Pos{Turn: 2}, llm.Usage{PromptTokens: 10}, billedCost(meter.Totals{Cost: 9}))

	got := strings.Split(strings.TrimSpace(lines.String()), "\n")
	if len(got) != 3 {
		t.Fatalf("lines = %d, want 3: %s", len(got), lines.String())
	}
	if c := cost(got[0]); c == nil || *c != 0.25 {
		t.Errorf("usage line cost = %v, want 0.25", c)
	}
	if c := cost(got[1]); c == nil || *c != 0.5 {
		t.Errorf("close line cost = %v, want 0.5", c)
	}
	if c := cost(got[2]); c != nil {
		t.Errorf("an unpriced run stated a cost of %v", *c)
	}
}
