package chat

import (
	"context"
	"strings"
	"testing"

	"github.com/rfizzle/agentcore/meter"
	"github.com/rfizzle/llm/effort"
	"github.com/rfizzle/shhh/internal/subagent"
)

func whoseModel(t *testing.T) (Model, *subagent.Supervisor) {
	t.Helper()
	sup := subagent.New(context.Background(), subagent.Options{Root: t.TempDir(), NewEnv: blockingEnv(),
		ModelFor: func(subagent.Role, int, string) string { return "claude-sonnet-5" }})
	t.Cleanup(sup.Close)
	m := frameModelWith(t, 144, 40, Wiring{Subagents: sup, ModelName: "claude-opus-5"})
	m.start = new(startFixture())
	m.effort, m.wiring.SwitchEffort = effort.High, func(effort.Level) {}
	spawnChild(t, sup, subagent.RoleResearcher, "researcher-1")
	return m, sup
}

// The header names the agent whose transcript is on screen, and the model that
// agent runs on; its status carries no reasoning level, so none is stated.
func TestHeader_NamesTheChildOnScreenAndItsModel(t *testing.T) {
	m, _ := whoseModel(t)
	if got, want := stripANSI(m.headerRow(200)), " shhh chat · ~/src/shhh · main · claude-opus-5 · think high"; got != want {
		t.Fatalf("session header = %q, want %q", got, want)
	}
	m.attach("researcher-1")
	got := stripANSI(m.headerRow(200))
	if want := " shhh chat · ~/src/shhh · main · researcher-1 · claude-sonnet-5"; got != want {
		t.Fatalf("attached header = %q, want %q", got, want)
	}
	if strings.Contains(got, "opus") || strings.Contains(got, "think") {
		t.Fatalf("the session's model and level are not the child's: %q", got)
	}
	// Narrow, the name goes before the model does.
	if got := stripANSI(m.headerRow(37)); got != " shhh chat · claude-sonnet-5" {
		t.Fatalf("narrow attached header = %q", got)
	}
}

// The rail names the orchestrator on its own blocks while a child holds the
// keyboard, with the word the map's first row uses.
func TestRail_NamesTheSessionWhileAChildHoldsTheKeyboard(t *testing.T) {
	m, _ := whoseModel(t)
	if got := m.inspectorData().Whose; got != "" {
		t.Fatalf("the rail names nobody in the session: %q", got)
	}
	m.attach("researcher-1")
	rail := m.inspectorData()
	if rail.Whose != m.orchestratorRow().Name {
		t.Fatalf("the label is the map's name for the session: %q vs %q", rail.Whose, m.orchestratorRow().Name)
	}
}

// The breakdown is the orchestrator's own, the agents' rows summed, and what is
// left, which is left out when it is nothing.
func TestSpendBreakdown_PartsAddUpAndOtherIsLeftOutAtZero(t *testing.T) {
	m, sup := whoseModel(t)
	_ = sup
	m.vitals.totalCost, m.vitals.priced = 0.29, true
	total := meter.Totals{In: 1, Cost: 0.29, Priced: true}
	// A child with no bill, and a bill that is the orchestrator's alone: the
	// heading already says it.
	if got := m.spendBreakdown(total); got != "" {
		t.Fatalf("a total that is all the orchestrator's has no line: %q", got)
	}
	total.Cost = 0.32
	if got := m.spendBreakdown(total); got != "orchestrator $0.29 · other $0.03" {
		t.Fatalf("breakdown with a remainder = %q", got)
	}
	m.wiring.Subagents = nil
	if got := m.spendBreakdown(total); got != "" {
		t.Fatalf("no agents, nothing to divide: %q", got)
	}
}
