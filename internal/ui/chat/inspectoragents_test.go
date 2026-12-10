package chat

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/subagent"
)

// TestInspectorAgents_CarriesWhatAChildIsAboutToRunOutOf: the three facts the
// map draws that nothing else on the rail can say about a child — how much of
// its budget it has taken in, how many times this turn it has been told it
// left its task, and whether a replacement could pick up where it stopped.
// They are read off the supervisor's own status rather than derived here, so
// the row cannot come to disagree with the manager beside it.
func TestInspectorAgents_CarriesWhatAChildIsAboutToRunOutOf(t *testing.T) {
	sup := subagent.New(context.Background(), subagent.Options{Root: t.TempDir(), NewEnv: blockingEnv()})
	t.Cleanup(sup.Close)
	m := newSubagentModel(t, sup)
	spawnChild(t, sup, subagent.RoleResearcher, "researcher-1")

	agents := m.inspectorAgents()
	if len(agents) != 2 {
		t.Fatalf("the map is the orchestrator and its child: %+v", agents)
	}
	child, st := agents[1], func() subagent.Status {
		st, ok := sup.Get("researcher-1")
		if !ok {
			t.Fatal("the child is in the snapshot")
		}
		return st
	}()
	if child.Budget != st.Budget || child.Fresh != st.Tokens.Fresh {
		t.Fatalf("the budget and the intake are the supervisor's: %+v against %d/%d",
			child, st.Tokens.Fresh, st.Budget)
	}
	if child.Budget <= 0 {
		t.Fatalf("a bounded child has a ceiling to draw against: %d", child.Budget)
	}
	if child.Steers != st.Steers || child.Handoff != (st.Handoff != "") {
		t.Fatalf("the steer count and the handoff are the supervisor's: %+v", child)
	}
	// A child the session started itself is one level down, which is the
	// depth that draws no corner.
	if child.Depth != 1 {
		t.Fatalf("a child the session spawned sits one level under it: %d", child.Depth)
	}
	if agents[0].Depth != 0 {
		t.Fatalf("the orchestrator is the level everything else is under: %d", agents[0].Depth)
	}
}

// A finished child's line in the map is how it ended, the last line of its
// report, where a report puts what it found. The lane and the manager keep the
// first line, so the status carries both and the rail reads the later one.
func TestInspectorAgents_AFinishedChildSaysItsConclusion(t *testing.T) {
	const report = "Checking all five invariants across the codebase.\n\nDetails follow.\n\n5 PASS; one gap in structural\n"
	sup := subagent.New(context.Background(), subagent.Options{Root: t.TempDir(), NewEnv: reportingEnv(report)})
	t.Cleanup(sup.Close)
	m := newSubagentModel(t, sup)
	args := json.RawMessage(`{"role":"researcher","task":"survey"}`)
	if _, err := sup.WrapExecutor("", nil)(context.Background(), subagent.SpawnToolName, args); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		st, ok := sup.Get("researcher-1")
		return ok && st.State == subagent.StateDone
	})
	agents := m.inspectorAgents()
	if len(agents) != 2 {
		t.Fatalf("the map is the orchestrator and its child: %+v", agents)
	}
	if got := agents[1].Detail; got != "5 PASS; one gap in structural" {
		t.Fatalf("a finished child's line = %q, want the last line of its report", got)
	}
	st, _ := sup.Get("researcher-1")
	if got := childNote(st); !strings.HasPrefix(got, "Checking all five invariants") {
		t.Fatalf("the lane's note must keep the first line, got %q", got)
	}
}

// TestInspectorAgents_TheMapFloatsAndTheChordDoesNot is the one rule by which
// the map and the chord may differ. A blocked child is drawn directly under
// the orchestrator because it is the row that wants something; the chord goes
// on walking spawn order, because a key whose destination moved every time a
// child blocked would be a key nobody could aim.
func TestInspectorAgents_TheMapFloatsAndTheChordDoesNot(t *testing.T) {
	sup := subagent.New(context.Background(), subagent.Options{Root: t.TempDir(), NewEnv: blockingEnv()})
	t.Cleanup(sup.Close)
	m := newSubagentModel(t, sup)
	spawnChild(t, sup, subagent.RoleResearcher, "researcher-1")
	spawnChild(t, sup, subagent.RoleReviewer, "reviewer-1")

	if got := m.sessionMap(); len(got) != 3 ||
		got[0] != "" || got[1] != "researcher-1" || got[2] != "reviewer-1" {
		t.Fatalf("the chord walks spawn order: %v", got)
	}
	// Where nothing nests, the rail is handed the children in spawn order,
	// so the two orders are one reading of the supervisor rather than two
	// that have to be kept in step.
	agents := m.inspectorAgents()
	if agents[1].Name != "researcher-1" || agents[2].Name != "reviewer-1" {
		t.Fatalf("the host hands the map spawn order: %+v", agents)
	}
}

// oneToolEnv scripts children that make one read and then block on their
// next request, so a test can observe a child that is working and has a
// tool count to state.
func oneToolEnv() subagent.EnvFactory {
	return func(ctx context.Context, spec subagent.Spec) (subagent.Env, error) {
		calls := 0
		stream := func([]llm.Message, string) (<-chan llm.StreamEvent, context.CancelFunc, error) {
			calls++
			if calls == 1 {
				ch := make(chan llm.StreamEvent, 1)
				ch <- llm.StreamEvent{ToolCalls: []llm.ToolCall{{ID: "c1",
					Name: "read_file", Arguments: `{"path":"docs/loop.md"}`}}}
				close(ch)
				return ch, func() {}, nil
			}
			ch := make(chan llm.StreamEvent)
			go func() {
				<-ctx.Done()
				close(ch)
			}()
			return ch, func() {}, nil
		}
		return subagent.Env{
			SystemPrompt: "sys",
			Stream:       stream,
			Executor:     func(context.Context, string, json.RawMessage) (string, error) { return "", nil },
		}, nil
	}
}

// TestInspectorAgents_AWorkingChildSaysItsToolCountOnce: the supervisor's
// line for a working child counts its tools for the model's roster, and the
// map row counts them in a field of its own; the row is handed the one and
// not the other, so it reads `running · 1 tool` rather than saying the count
// twice.
func TestInspectorAgents_AWorkingChildSaysItsToolCountOnce(t *testing.T) {
	sup := subagent.New(context.Background(), subagent.Options{Root: t.TempDir(), NewEnv: oneToolEnv()})
	t.Cleanup(sup.Close)
	// The full rail's map: the quiet one carries no tool count at all.
	m := New([]llm.Message{{Role: llm.RoleSystem, Content: "sys"}}, mockStream, Wiring{Subagents: sup, FullRail: true})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 144, Height: 40})
	m = updated.(Model)
	spawnChild(t, sup, subagent.RoleResearcher, "researcher-1")
	waitFor(t, func() bool { st, _ := sup.Get("researcher-1"); return st.ToolCalls == 1 })

	child := m.inspectorAgents()[1]
	if child.Detail != "" || child.Tools != 1 {
		t.Fatalf("the row is handed the count and no state word: %+v", child)
	}
	view := stripANSI(m.View().Content)
	// The lane under the transcript counts the tools too; the rail's own
	// line is the one beginning at the rail's edge.
	if n := strings.Count(view, "│    1 tool"); n != 1 {
		t.Fatalf("the map should say the tool count once, said it %d times:\n%s", n, view)
	}
	if strings.Contains(view, "▸ running") {
		t.Fatalf("the line under a working child must not repeat the state:\n%s", view)
	}
}
