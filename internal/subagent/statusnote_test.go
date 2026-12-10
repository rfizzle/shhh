package subagent

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/rfizzle/agentcore/agent"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/observe"
	"github.com/rfizzle/shhh/internal/tools"
)

// silentReads is one round of the default progress interval's worth of
// reads and no prose: the round that earns the loop's request for a status
// note at its tail, so the text-only reply after it answers that request.
func silentReads(prefix string) streamStep {
	calls := make([]llm.ToolCall, agent.DefaultProgressIntervalCalls)
	for i := range calls {
		calls[i] = llm.ToolCall{ID: fmt.Sprintf("%s%d", prefix, i), Name: tools.ReadFileName,
			Arguments: `{"path":"loop.go"}`}
	}
	return streamStep{calls: calls}
}

const (
	firstNote  = "Checking the five invariants. So far: two hold. Next I am checking the third."
	secondNote = "Still on the invariants. So far: four hold. Next I am checking the fifth."
)

// A child whose turn ended on its answer to the loop's request for a status
// note has not reported. It is told once to carry on, and the report it then
// writes is its report; the note stays in its transcript, drawn as the note
// it was, and is never handed to the parent.
func TestAChildThatStopsOnAStatusNoteIsToldToCarryOn(t *testing.T) {
	env := &scriptedEnv{steps: []streamStep{
		silentReads("r"),
		{text: firstNote},
		{text: "the report"},
	}}
	sup := newTestSupervisor(t, env)
	execTool(t, sup, SpawnToolName, `{"role":"researcher","task":"audit the invariants"}`)
	report := execTool(t, sup, ReportToolName, `{"name":"researcher-1"}`)

	if !env.asked(statusNoteDirective) {
		t.Fatal("a child that stopped on a status note was not told to carry on")
	}
	if !strings.Contains(report, reportFence("researcher-1")+"the report") {
		t.Fatalf("the parent should read the report the finish turn wrote:\n%s", report)
	}
	if strings.Contains(report, firstNote) {
		t.Fatalf("the status note reached the parent:\n%s", report)
	}
	st, _ := sup.Get("researcher-1")
	if st.State != StateDone || st.Detail != "done · 12 tools" || st.End != observe.ChildDone {
		t.Fatalf("a child that reported after its finish turn is done: %v %q %q", st.State, st.Detail, st.End)
	}
	var system bool
	var note *TranscriptEntry
	entries := sup.Transcript("researcher-1")
	for i, e := range entries {
		if e.Kind == EntrySystem && strings.Contains(e.Text, "told to carry on") {
			system = true
		}
		if e.Kind == EntryAssistant && e.Text == firstNote {
			note = &entries[i]
		}
	}
	if !system {
		t.Error("the transcript does not say the child was told to carry on")
	}
	if note == nil || !note.Checkpoint {
		t.Errorf("the note the turn ended on is not drawn as a status note: %+v", note)
	}
}

// A child that stops on a status note a second time ends without a report:
// a state of its own, an end of its own, the note handed over as a note and
// never as a finding — and it still takes a follow-up, whose answer is its
// report.
func TestAChildThatStopsTwiceOnAStatusNoteEndsWithoutAReport(t *testing.T) {
	env := &scriptedEnv{steps: []streamStep{
		silentReads("a"),
		{text: firstNote},
		silentReads("b"),
		{text: secondNote},
	}}
	sup := newTestSupervisor(t, env)
	execTool(t, sup, SpawnToolName, `{"role":"researcher","task":"audit the invariants"}`)
	report := execTool(t, sup, ReportToolName, `{"name":"researcher-1"}`)

	st, _ := sup.Get("researcher-1")
	if st.State != StateUnreported || st.End != observe.ChildUnreported {
		t.Fatalf("a child that stopped twice on a note should end without a report: %v %q", st.State, st.End)
	}
	if st.State.String() != "no report" {
		t.Fatalf("the state's word is %q, want %q", st.State, "no report")
	}
	if !st.TakesFollowUp {
		t.Fatal("a child that stopped without reporting must still take a follow-up")
	}
	if st.Summary != "" {
		t.Fatalf("a note is not a summary of a report: %q", st.Summary)
	}
	if n := env.count(statusNoteDirective); n != 1 {
		t.Fatalf("the finish turn was given %d times, want once", n)
	}
	if !strings.Contains(report, "The agent stopped without reporting.") {
		t.Fatalf("the parent is not told the child did not report:\n%s", report)
	}
	if !strings.Contains(report, statusNoteFence("researcher-1")+secondNote) {
		t.Fatalf("the last note should follow under the status-note fence:\n%s", report)
	}
	if strings.Contains(report, reportFence("researcher-1")) {
		t.Fatalf("a note was handed over as the child's report:\n%s", report)
	}
	if !strings.Contains(report, "no report · ended on a status note · 24 tools") {
		t.Fatalf("the head line does not say how it ended:\n%s", report)
	}
	roster := execTool(t, sup, ReportToolName, `{}`)
	if !strings.Contains(roster, "no report · takes a follow-up · ended on a status note · 24 tools") {
		t.Fatalf("the roster does not offer the follow-up:\n%s", roster)
	}

	env.mu.Lock()
	env.steps = append(env.steps, streamStep{text: "final"})
	env.mu.Unlock()
	reply := execTool(t, sup, SteerToolName, `{"name":"researcher-1","message":"finish and report"}`)
	if !strings.Contains(reply, "It had stopped without reporting") {
		t.Fatalf("the steer's reply does not say what the follow-up is for:\n%s", reply)
	}
	again := execTool(t, sup, ReportToolName, `{"name":"researcher-1"}`)
	if !strings.Contains(again, reportFence("researcher-1")+"final") {
		t.Fatalf("the follow-up's answer is not the report:\n%s", again)
	}
	if st, _ := sup.Get("researcher-1"); st.State != StateDone {
		t.Fatalf("a follow-up that reports ends done, got %v", st.State)
	}
	if earlier := sup.EarlierReports("researcher-1"); len(earlier) != 0 {
		t.Fatalf("a note is not an earlier report: %+v", earlier)
	}
}

// A writer that stops twice on a note has an unfinished change nobody has
// reviewed, and the parent is told where it is and what ends it.
func TestAWriterWithNoReportSaysItsChangeIsUnlanded(t *testing.T) {
	env := &scriptedEnv{steps: []streamStep{
		silentReads("a"),
		{text: firstNote},
		silentReads("b"),
		{text: secondNote},
	}}
	sup := New(context.Background(), Options{Root: initTestRepo(t), NewEnv: env.factory()})
	t.Cleanup(sup.Close)
	execTool(t, sup, SpawnToolName, `{"role":"writer","task":"fix the invariants","paths":["inv.go"]}`)
	report := execTool(t, sup, ReportToolName, `{"name":"writer-1"}`)

	if st, _ := sup.Get("writer-1"); st.State != StateUnreported {
		t.Fatalf("state = %v, want no report", st.State)
	}
	if !strings.Contains(report, unreportedUnchangedText) {
		t.Fatalf("the parent is not told the writer has no change held:\n%s", report)
	}
}

// A child that answers in two sentences after a few reads was never asked
// for a status note, and its answer is its report.
func TestAShortAnswerAfterAFewReadsStaysDone(t *testing.T) {
	env := &scriptedEnv{steps: append(toolRounds(5), streamStep{text: "Two sentences. That is all."})}
	sup := newTestSupervisor(t, env)
	execTool(t, sup, SpawnToolName, `{"role":"researcher","task":"find the counter"}`)
	report := execTool(t, sup, ReportToolName, `{"name":"researcher-1"}`)

	if env.asked(statusNoteDirective) {
		t.Fatal("a child that was never asked for a note was told to carry on")
	}
	if st, _ := sup.Get("researcher-1"); st.State != StateDone {
		t.Fatalf("a short answer is an answer, got %v", st.State)
	}
	if !strings.Contains(report, "Two sentences.") {
		t.Fatalf("the answer is not the report:\n%s", report)
	}
}

// A review that stops on a note mid-pass carries on, and its cap still ends
// in its own report directive: the finish turn takes nothing from it.
func TestAResumedReviewStillEndsInItsReportDirective(t *testing.T) {
	read := func(id string) streamStep {
		return streamStep{calls: []llm.ToolCall{{ID: id, Name: "read_file", Arguments: `{"path":"a"}`}}}
	}
	env := &scriptedEnv{steps: []streamStep{
		silentReads("r"),
		{text: firstNote},
		read("x1"),
		read("x2"),
		{text: "no findings\n\nVerdict: approve"},
	}}
	sup := newTestSupervisor(t, env)
	execTool(t, sup, SpawnToolName,
		`{"role":"reviewer","task":"judge it","paths":["a"],"max_rounds":2}`)
	report := execTool(t, sup, ReportToolName, `{"name":"reviewer-1"}`)

	if n := env.count(statusNoteDirective); n != 1 {
		t.Fatalf("the finish turn was given %d times, want once", n)
	}
	if n := env.count(reviewReportDirective); n != 1 {
		t.Fatalf("the report directive was given %d times, want once", n)
	}
	if st, _ := sup.Get("reviewer-1"); st.State != StateDone {
		t.Fatalf("state = %v, want done", st.State)
	}
	if !strings.Contains(report, "no findings") {
		t.Fatalf("the review's report is not what it wrote:\n%s", report)
	}
}

// Each finish turn and each stop without a report is on the child's own
// record, and a child that never reported files no done.
func TestAStatusStopIsOnTheChildsRecord(t *testing.T) {
	env := &scriptedEnv{steps: []streamStep{
		silentReads("a"),
		{text: firstNote},
		silentReads("b"),
		{text: secondNote},
	}}
	rec := &testRecorder{}
	sup := supervisorRecording(t, env, rec)
	execTool(t, sup, SpawnToolName, `{"role":"researcher","task":"audit the invariants"}`)
	execTool(t, sup, ReportToolName, `{"name":"researcher-1"}`)

	var reasons []string
	for _, e := range rec.of("signal") {
		if e.outcome == observe.SignalSubagent {
			reasons = append(reasons, e.reason)
		}
	}
	if want := []string{observe.ChildResumed, observe.ChildUnreported}; fmt.Sprint(reasons) != fmt.Sprint(want) {
		t.Fatalf("the child's signals are %q, want %q", reasons, want)
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if !rec.ended || rec.end.Reason != observe.ChildUnreported {
		t.Fatalf("the child's row closed on %q, want %q", rec.end.Reason, observe.ChildUnreported)
	}
}

// The seam at a child's end is handed the child's report, never the note it
// stopped on before it was told to carry on.
func TestTheStopHookIsHandedTheReportNotTheNote(t *testing.T) {
	env := &scriptedEnv{steps: []streamStep{
		silentReads("r"),
		{text: firstNote},
		{text: "the report"},
	}}
	var mu sync.Mutex
	var finals []string
	base := env.factory()
	factory := func(ctx context.Context, spec Spec) (Env, error) {
		e, err := base(ctx, spec)
		e.Stop = func(_ Life, final string) string {
			mu.Lock()
			defer mu.Unlock()
			finals = append(finals, final)
			return ""
		}
		return e, err
	}
	sup := New(context.Background(), Options{Root: t.TempDir(), NewEnv: factory})
	t.Cleanup(sup.Close)
	execTool(t, sup, SpawnToolName, `{"role":"researcher","task":"audit the invariants"}`)
	execTool(t, sup, ReportToolName, `{"name":"researcher-1"}`)

	mu.Lock()
	defer mu.Unlock()
	if len(finals) != 1 || finals[0] != "the report" {
		t.Fatalf("the end seam should be handed the report alone, got %q", finals)
	}
}
