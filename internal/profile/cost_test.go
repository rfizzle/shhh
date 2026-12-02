package profile

import (
	"strings"
	"testing"

	"github.com/rfizzle/llm/pricing"
)

// tieredTable is a built-in table with one model that steps at 200k.
func tieredTable() *pricing.Table {
	return pricing.NewTable(map[string]pricing.ModelPricing{
		"big": {
			InputCostPerToken: 1e-6, OutputCostPerToken: 4e-6,
			LongFrom: 200_000, LongInputCostPerToken: 2e-6, LongOutputCostPerToken: 6e-6,
		},
	})
}

func loadCostProfile(t *testing.T, cost string) (Profile, error) {
	t.Helper()
	body := "base_url = \"http://x/v1\"\n\n[[models]]\nid = \"big\"\n"
	if cost != "" {
		body += "cost = " + cost + "\n"
	}
	ps, err := LoadFile(writeProfile(t, t.TempDir(), "gw.toml", body))
	if err != nil {
		return Profile{}, err
	}
	return ps[0], nil
}

func TestCost_ALongTierReachesThePriceTable(t *testing.T) {
	p, err := loadCostProfile(t, "{ input = 3, output = 15, cache_read = 0.3, long = { from = 100000, input = 6, output = 22.5, cache_read = 0.6, cache_write = 7 } }")
	if err != nil {
		t.Fatal(err)
	}
	table := tieredTable()
	table.Overlay(Pricing([]Profile{p}))

	_, _, tier, _ := table.PriceTokens("big", pricing.Tokens{Input: 99_000, Output: 10})
	if tier != pricing.TierStandard {
		t.Fatalf("below from: tier = %v", tier)
	}
	in, out, tier, _ := table.PriceTokens("big", pricing.Tokens{Input: 40_000, Cached: 60_000, Output: 1_000_000})
	if tier != pricing.TierLong {
		t.Fatalf("at from (cached tokens count): tier = %v", tier)
	}
	wantIn := 40_000*6e-6 + 60_000*0.6e-6
	if diff := in - wantIn; diff > 1e-9 || diff < -1e-9 {
		t.Fatalf("long input cost = %v, want %v", in, wantIn)
	}
	if diff := out - 22.5; diff > 1e-9 || diff < -1e-9 {
		t.Fatalf("long output cost = %v, want 22.5", out)
	}
	e, _ := table.Entry("big")
	if e.LongFrom != 100_000 || e.LongCacheCreationCostPerToken != 7e-6 {
		t.Fatalf("entry = %+v", e)
	}
}

func TestCost_ALongTierIsRefusedWhenItWouldUnderReport(t *testing.T) {
	cases := []struct{ name, cost, want string }{
		{"no from", "{ input = 3, output = 15, long = { input = 6, output = 22 } }", "cost.long.from"},
		{"zero from", "{ input = 3, output = 15, long = { from = 0, input = 6, output = 22 } }", "cost.long.from"},
		{"no long input", "{ input = 3, output = 15, long = { from = 9, output = 22 } }", "cost.long needs input and output"},
		{"no long output", "{ input = 3, output = 15, long = { from = 9, input = 6 } }", "cost.long needs input and output"},
		{"no standard", "{ long = { from = 9, input = 6, output = 22 } }", "standard input and output"},
		{"input below", "{ input = 3, output = 15, long = { from = 9, input = 2, output = 22 } }", "cost.long.input"},
		{"output below", "{ input = 3, output = 15, long = { from = 9, input = 6, output = 14 } }", "cost.long.output"},
		{"cache read below", "{ input = 3, output = 15, cache_read = 0.3, long = { from = 9, input = 6, output = 22, cache_read = 0.1 } }", "cost.long.cache_read"},
		{"cache write below", "{ input = 3, output = 15, cache_write = 4, long = { from = 9, input = 6, output = 22, cache_write = 3 } }", "cost.long.cache_write"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := loadCostProfile(t, c.cost)
			if err == nil {
				t.Fatal("the declaration should be refused")
			}
			if !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), `"big"`) {
				t.Fatalf("want the model and %q named, got %q", c.want, err)
			}
		})
	}
}

func TestCost_AFlatDeclarationClearsABuiltInTier(t *testing.T) {
	flat, err := loadCostProfile(t, "{ input = 3, output = 15 }")
	if err != nil {
		t.Fatal(err)
	}
	cleared := ClearedTiers([]Profile{flat}, tieredTable())
	if len(cleared) != 1 || cleared[0].Model != "big" || cleared[0].From != 200_000 {
		t.Fatalf("cleared = %+v", cleared)
	}
	note := cleared[0].Note()
	for _, want := range []string{"big", "200k tokens", "long = { from = 200000"} {
		if !strings.Contains(note, want) {
			t.Fatalf("note %q lacks %q", note, want)
		}
	}
	table := tieredTable()
	table.Overlay(Pricing([]Profile{flat}))
	if e, _ := table.Entry("big"); e.Tiered() {
		t.Fatal("a flat declaration should clear the tier")
	}
}

func TestCost_ATieredDeclarationOrNoCostProducesNoNote(t *testing.T) {
	for name, cost := range map[string]string{
		"tiered":  "{ input = 3, output = 15, long = { from = 9, input = 6, output = 22 } }",
		"no cost": "",
		"cache":   "{ cache_read = 0.1 }",
	} {
		p, err := loadCostProfile(t, cost)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := ClearedTiers([]Profile{p}, tieredTable()); len(got) != 0 {
			t.Fatalf("%s: note for %+v", name, got)
		}
	}
	// A profile with no cost keeps the built-in tier through the overlay.
	p, _ := loadCostProfile(t, "")
	table := tieredTable()
	table.Overlay(Pricing([]Profile{p}))
	if e, _ := table.Entry("big"); e.LongFrom != 200_000 {
		t.Fatalf("a profile with no cost lost the tier: %+v", e)
	}
}

func TestCost_ALongTierSurvivesTheEncoder(t *testing.T) {
	c := Cost{Input: 3, Output: 15, Long: &LongCost{From: 200000, Input: 6, Output: 22.5, CacheRead: 0.6}}
	want := "{ input = 3, output = 15, long = { from = 200000, input = 6, output = 22.5, cache_read = 0.6 } }"
	if got := encodeCost(c); got != want {
		t.Fatalf("encodeCost = %q, want %q", got, want)
	}
}
