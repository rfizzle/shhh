package chat

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/rfizzle/agentcore/reading"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/subagent"
)

// rosterModel is a summary model that holds a supervisor, with a reading
// already taken at the first-reading round.
func rosterModel(t *testing.T) (Model, *subagent.Supervisor) {
	t.Helper()
	sup := subagent.New(context.Background(), subagent.Options{Root: t.TempDir(), NewEnv: blockingEnv()})
	t.Cleanup(sup.Close)
	m := summaryModel(t, &readingProvider{text: "Reading the loop."})
	m.wiring.Subagents = sup
	for i := 0; i < reading.FirstSummaryRound; i++ {
		m.agent.BeginToolRound("", []llm.ToolCall{{Name: "read_file"}}, nil)
	}
	return applyReading(t, m), sup
}

// The digest says what the session has spawned: names, roles, states and the
// count of tools, and a tally. Nothing a child read or reported is in it.
func TestSummaryRequest_NamesTheChildrenAndTheirStates(t *testing.T) {
	m, sup := rosterModel(t)
	spawnChild(t, sup, subagent.RoleResearcher, "researcher-1")
	spawnChild(t, sup, subagent.RoleReviewer, "reviewer-1")
	killChild(t, sup, "reviewer-1")

	joined := strings.Join(m.summaryRequest().Activity, "\n")
	for _, want := range []string{
		"agents · 2 spawned · 1 running · 1 failed",
		"agent · researcher-1 (researcher) · running · 0 tools",
		"agent · reviewer-1 (reviewer) · failed · 0 tools",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("the digest lacks %q:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "long survey") {
		t.Fatalf("a child's task is not roster evidence:\n%s", joined)
	}
}

// A session with no children says nothing of them, and the roster never costs
// the digest more rows than its bound.
func TestSummaryRequest_RosterIsBounded(t *testing.T) {
	m, sup := rosterModel(t)
	if got := m.summaryRoster(); got != nil {
		t.Fatalf("no children, no roster: %v", got)
	}
	// Past the supervisor's concurrency the rest queue, which is a state the
	// roster names as well.
	exec := sup.WrapExecutor("", nil)
	for i := 1; i <= 10; i++ {
		args := json.RawMessage(`{"role":"researcher","task":"long survey"}`)
		if _, err := exec(context.Background(), subagent.SpawnToolName, args); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 40; i++ {
		m.appendEntry(entry{kind: entryCommand, text: "go test", exitCode: 0})
	}
	req := m.summaryRequest()
	if len(req.Activity) != summaryActivityRows {
		t.Fatalf("the digest's grid is %d rows, got %d", summaryActivityRows, len(req.Activity))
	}
	tail := req.Activity[len(req.Activity)-1]
	if !strings.Contains(tail, "agent · researcher-8 (researcher)") {
		t.Fatalf("the roster ends the grid, and the ninth child is only in the tally: %q", tail)
	}
	if !strings.Contains(strings.Join(req.Activity, "\n"), "10 spawned") {
		t.Fatal("the tally counts every child")
	}
}

// A fan-out after a reading brings the next one on the first-reading span, and
// one reading answers all of it.
func TestSummaryDue_AChildSpawnedOrEndedBringsOneReading(t *testing.T) {
	m, sup := rosterModel(t)
	advanceRounds(m, 1)
	if m.summaryCmd(); m.summaryDue() {
		t.Fatal("nothing has changed: the interval governs")
	}
	spawnChild(t, sup, subagent.RoleResearcher, "researcher-1")
	spawnChild(t, sup, subagent.RoleResearcher, "researcher-2")
	spawnChild(t, sup, subagent.RoleResearcher, "researcher-3")
	m.noteRoster()
	for i := 1; i < reading.FirstSummaryRound; i++ {
		advanceRounds(m, 1)
		if m.noteRoster(); m.summaryDue() {
			t.Fatalf("a reading is not due %d rounds after the fan-out", i)
		}
	}
	advanceRounds(m, 1)
	m.noteRoster()
	if !m.summaryDue() {
		t.Fatal("the fan-out brings a reading well before the interval")
	}
	// One reading, taken once: it answers the three spawns, and a child
	// ending after it is a fresh reason.
	if cmd := m.summaryCmd(); cmd == nil {
		t.Fatal("the reading is taken")
	}
	m.summary.inFlight = false
	m.summary.schedule.Read(m.agent.Rounds())
	advanceRounds(m, reading.FirstSummaryRound)
	if m.noteRoster(); m.summaryDue() {
		t.Fatal("the same children are not a second reason")
	}
	killChild(t, sup, "researcher-2")
	m.noteRoster()
	advanceRounds(m, reading.FirstSummaryRound)
	if !m.summaryDue() {
		t.Fatal("a child ending is a reason")
	}
}

// The wall-clock floor still holds a reading that a child brought due, so a
// fan-out cannot be a burst.
func TestSummaryDue_AChildDoesNotBeatTheWallClockFloor(t *testing.T) {
	m, sup := rosterModel(t)
	m.summary.writer = reading.NewSummarizer(&readingProvider{text: "x"}, reading.SummaryConfig{
		Model: "fast", IntervalRounds: 10, MinGap: time.Hour,
	})
	m.summary.schedule.Read(m.agent.Rounds())
	spawnChild(t, sup, subagent.RoleResearcher, "researcher-1")
	m.noteRoster()
	advanceRounds(m, 2*reading.FirstSummaryRound)
	if cmd := m.summaryCmd(); cmd != nil {
		t.Fatal("the floor holds the reading")
	}
}
