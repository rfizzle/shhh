package subagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/plan"
)

// hangingEnv builds children whose stream blocks until the child's context is
// cancelled, so a test can hold several of them in one batch and look at the
// batch rather than at a race to finish.
func hangingEnv() EnvFactory {
	return func(ctx context.Context, spec Spec) (Env, error) {
		stream := func(msgs []llm.Message, _ string) (<-chan llm.StreamEvent, context.CancelFunc, error) {
			ch := make(chan llm.StreamEvent)
			go func() {
				<-ctx.Done()
				close(ch)
			}()
			return ch, func() {}, nil
		}
		return Env{
			SystemPrompt: "sys",
			Stream:       stream,
			Executor:     func(context.Context, string, json.RawMessage) (string, error) { return "", errors.New("unused") },
		}, nil
	}
}

// TestSpawnBatchGroupsOneRound covers what a fan-out block is built on
// : children spawned between two BeginBatch calls share a batch, and
// the batch a round opened is the one BatchSize counts.
func TestSpawnBatchGroupsOneRound(t *testing.T) {
	sup := New(context.Background(), Options{Root: t.TempDir(), NewEnv: hangingEnv()})
	t.Cleanup(sup.Close)

	first := sup.BeginBatch()
	if _, err := spawnRaw(sup, `{"role":"researcher","task":"survey one"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := spawnRaw(sup, `{"role":"researcher","task":"survey two"}`); err != nil {
		t.Fatal(err)
	}
	second := sup.BeginBatch()
	if _, err := spawnRaw(sup, `{"role":"researcher","task":"survey three"}`); err != nil {
		t.Fatal(err)
	}

	if first == second {
		t.Fatalf("BeginBatch handed out the same number twice: %d", first)
	}
	if got := sup.BatchSize(first); got != 2 {
		t.Fatalf("BatchSize(first) = %d, want 2", got)
	}
	if got := sup.BatchSize(second); got != 1 {
		t.Fatalf("BatchSize(second) = %d, want 1", got)
	}
	if got := sup.Batch(); got != second {
		t.Fatalf("Batch() = %d, want the open batch %d", got, second)
	}
	for _, st := range sup.Snapshot() {
		want := first
		if st.Task == "survey three" {
			want = second
		}
		if st.Batch != want {
			t.Fatalf("%s is in batch %d, want %d", st.Name, st.Batch, want)
		}
	}
}

// TestSpawnBatchWithoutBeginBatch keeps hosts that never open a batch — the
// headless runner, a bare test — working: everything they spawn shares batch
// zero rather than failing.
func TestSpawnBatchWithoutBeginBatch(t *testing.T) {
	sup := New(context.Background(), Options{Root: t.TempDir(), NewEnv: hangingEnv()})
	t.Cleanup(sup.Close)

	if _, err := spawnRaw(sup, `{"role":"researcher","task":"survey"}`); err != nil {
		t.Fatal(err)
	}
	st := sup.Snapshot()
	if len(st) != 1 || st[0].Batch != 0 {
		t.Fatalf("unbatched spawn got batch %v, want 0", st)
	}
	if sup.BatchSize(0) != 1 {
		t.Fatal("BatchSize(0) should count the unbatched child")
	}
}

// TestSpawnDeclaredSteps covers the denominator a lane's progress bar needs
// : a spawn may declare one, and a count nobody could mean is dropped
// rather than clamped into an invented ratio.
func TestSpawnDeclaredSteps(t *testing.T) {
	for _, tc := range []struct {
		name string
		args string
		want int
	}{
		{"declared", `{"role":"researcher","task":"t","steps":5}`, 5},
		{"undeclared", `{"role":"researcher","task":"t"}`, 0},
		{"zero", `{"role":"researcher","task":"t","steps":0}`, 0},
		{"negative", `{"role":"researcher","task":"t","steps":-3}`, 0},
		{"over the ceiling", `{"role":"researcher","task":"t","steps":100}`, 0},
		{"at the ceiling", `{"role":"researcher","task":"t","steps":20}`, 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args, err := parseSpawnArgs(nil, json.RawMessage(tc.args))
			if err != nil {
				t.Fatal(err)
			}
			if args.steps != tc.want {
				t.Fatalf("steps = %d, want %d", args.steps, tc.want)
			}
		})
	}
}

// TestStatusStepsAndElapsed covers the rest of what a lane reads off a
// status: the declared step count comes back on it, progress never runs past
// that denominator, and elapsed keeps moving until the child settles.
func TestStatusStepsAndElapsed(t *testing.T) {
	// The child reads a clock the test holds, so "elapsed stops moving" is
	// a fact about the clock having moved and not a guess about a sleep.
	now := time.Now()
	c := &child{name: "writer-1", steps: 3, started: now.Add(-2 * time.Second), now: func() time.Time { return now }}

	st := c.status()
	if st.Steps.Total != 3 || st.Steps.Done != 0 {
		t.Fatalf("fresh child = %d/%d, want 0/3", st.Steps.Done, st.Steps.Total)
	}
	if st.Elapsed < time.Second {
		t.Fatalf("elapsed = %v, want the time since it was spawned", st.Elapsed)
	}

	// Two announcements, each followed by a call: two steps entered.
	c.streaming = "look at the loop"
	c.beginToolEntry("t1", "read_file", `{"path":"loop.go"}`)
	c.streaming = "now the tests"
	c.beginToolEntry("t2", "read_file", `{"path":"loop_test.go"}`)
	if st := c.status(); st.Steps.Done != 2 {
		t.Fatalf("step = %d, want 2", st.Steps.Done)
	}

	// A child that announces more than the spawn declared reports the
	// denominator it was given, never a ratio over one.
	for i := range 5 {
		c.streaming = "another"
		c.beginToolEntry(fmt.Sprintf("t%d", i+3), "read_file", `{"path":"x.go"}`)
	}
	if st := c.status(); st.Steps.Done != 3 {
		t.Fatalf("step = %d, want it clamped to the declared 3", st.Steps.Done)
	}

	c.set(StateDone, "done · 7 tools")
	settled := c.status().Elapsed
	now = now.Add(time.Minute)
	if again := c.status().Elapsed; again != settled {
		t.Fatalf("a finished child's elapsed moved: %v then %v", settled, again)
	}
}

// TestStatusSummary covers the one line a finished lane keeps: the first line
// of the child's report, and nothing at all before it has one.
func TestStatusSummary(t *testing.T) {
	c := &child{name: "researcher-1", started: time.Now()}
	c.report = "found three callers\nand here is the long version"

	c.set(StateRunning, "running")
	if s := c.status().Summary; s != "" {
		t.Fatalf("a running child reported a summary: %q", s)
	}
	c.set(StateDone, "done · 4 tools")
	// firstLine marks a report it truncated, so the lane never implies the
	// child said only that.
	if s := c.status().Summary; s != "found three callers …" {
		t.Fatalf("summary = %q, want the report's first line", s)
	}
}

// A child's last word on the stream is its end. An update read while the
// child was still queued is on the stream before the child can end, so it
// never arrives after the event saying it did, where a reader would take it
// for the child starting again. The end is started while the update holds
// the child's lock mid-read, so it waits on that lock, and it looks at the
// stream as it sets the child's end.
func TestAChildsStatusNeverFollowsItsEnd(t *testing.T) {
	sup := New(t.Context(), Options{Root: t.TempDir()})
	t.Cleanup(sup.Close)

	// The child's clock is read under its lock: once by the update's read,
	// then by the end as it stamps when the child ended.
	start := time.Now()
	var reads, onStream int
	ended := make(chan struct{})
	end := func(c *child) {
		// The end as run makes it: the state is set, and the event saying
		// so is sent after.
		c.set(StateDone, "done")
		sup.emit(Event{Kind: EventDone, Status: c.status()})
		close(ended)
	}
	c := &child{name: "researcher-1", state: StateQueued, detail: "queued", started: start}
	c.now = func() time.Time {
		reads++
		switch reads {
		case 1:
			go end(c)
		case 2:
			onStream = len(sup.Events())
		}
		return start
	}

	sup.emitUpdate(c)
	<-ended

	if onStream != 1 {
		t.Errorf("the child ended with %d events on the stream, want the update read before it already there", onStream)
	}
	var got []Event
	for len(sup.Events()) > 0 {
		got = append(got, <-sup.Events())
	}
	if len(got) != 2 {
		t.Fatalf("the stream carried %d events, want the update and the end: %+v", len(got), got)
	}
	if got[0].Kind != EventUpdate || got[0].Status.State != StateQueued {
		t.Errorf("the first event is %v reading %v, want the update read while queued", got[0].Kind, got[0].Status.State)
	}
	if got[1].Kind != EventDone || got[1].Status.State != StateDone {
		t.Errorf("the last event is %v reading %v, want the child's end", got[1].Kind, got[1].Status.State)
	}
}

// A queued lane is a task waiting, not a checkout waiting. Four lanes over
// three slots leaves one writer in the queue, and a writer given its copy of
// the repository at spawn would hold a whole checkout on disk for as long as
// it waited there — sixteen spawned writers is sixteen copies for three
// running children — seeded from a tree the session has since moved past.
// The copy is taken when the lane starts.
func TestQueuedWriterHasNoWorktreeUntilItRuns(t *testing.T) {
	repo := initTestRepo(t)
	sup := New(context.Background(), Options{Root: repo, NewEnv: hangingEnv(), MaxConcurrent: 1})
	t.Cleanup(sup.Close)

	// The first lane is given the one slot before the second is spawned, so
	// which of the two queues is the test's to decide rather than the
	// scheduler's.
	if _, err := spawnRaw(sup, `{"role":"writer","task":"lane one"}`); err != nil {
		t.Fatalf("the first writer should spawn: %v", err)
	}
	waitState(t, sup, "writer-1", StateRunning)
	if _, err := spawnRaw(sup, `{"role":"writer","task":"lane two"}`); err != nil {
		t.Fatalf("the second writer should spawn: %v", err)
	}

	st, ok := sup.Get("writer-2")
	if !ok || st.State != StateQueued {
		t.Fatalf("the second writer should be queued behind the one slot, got %+v", st)
	}
	if st.Seeded != 0 {
		t.Fatalf("a queued writer reports %d seeded paths, want none — it has no copy yet", st.Seeded)
	}
	// The running lane has a copy and the queued one does not. Counted in
	// the checkout rather than asked of the supervisor, because the point is
	// what is on disk.
	if n := linkedWorktrees(t, repo); n != 1 {
		t.Fatalf("%d worktrees beside the checkout, want the running lane's alone", n)
	}
	if _, err := sup.WorktreeDiff("writer-2"); err == nil {
		t.Fatal("a queued writer answered with a patch against a worktree it does not have")
	}

	// The slot comes free and the queued lane takes its copy then.
	if err := sup.Kill("writer-1"); err != nil {
		t.Fatalf("kill: %v", err)
	}
	waitState(t, sup, "writer-2", StateRunning)
	if _, err := sup.WorktreeDiff("writer-2"); err != nil {
		t.Fatalf("a started writer has no worktree to diff: %v", err)
	}
}

// A child's steps call names its whole list: what the call leaves is what
// the lane counts, a later call replaces it whole, and a refused call leaves
// the list alone and says why.
// See docs/capabilities/subagents.md#how-far-along-is-three-numbers-not-one.
func TestAChildsStepsCallIsTheListItsLaneCounts(t *testing.T) {
	c := &child{name: "writer-1"}
	exec := c.stepsExecutor(func(_ context.Context, name string, _ json.RawMessage) (string, error) { return "ran " + name, nil })
	if got, _ := exec(context.Background(), "read_file", nil); got != "ran read_file" {
		t.Fatalf("another tool should pass through, got %q", got)
	}
	out, err := exec(context.Background(), plan.StepsToolName, json.RawMessage(`{"steps":[{"title":"Read","done":true},{"title":"Patch"}]}`))
	if err != nil || !strings.Contains(out, "1 of 2 done") {
		t.Fatalf("steps = %q, %v", out, err)
	}
	if sc := c.stepCount(); !sc.Own || sc.Done != 1 || sc.Total != 2 || sc.Current != "Patch" {
		t.Fatalf("the lane's count = %+v, want 1 of 2 on the patch", sc)
	}
	if _, err := exec(context.Background(), plan.StepsToolName, json.RawMessage(`{"steps":[{"title":""}]}`)); err == nil {
		t.Fatal("a step with no title should be refused")
	}
	if sc := c.stepCount(); sc.Total != 2 {
		t.Fatalf("a refused call moved the list: %+v", sc)
	}
	if _, err := exec(context.Background(), plan.StepsToolName, json.RawMessage(`{"steps":[{"title":"Docs"},{"title":"Changelog"},{"title":"Release note"}]}`)); err != nil {
		t.Fatal(err)
	}
	if sc := c.stepCount(); sc.Done != 0 || sc.Total != 3 || sc.Current != "Docs" {
		t.Fatalf("a later call should replace the list whole, got %+v", sc)
	}
}

// A retry that claims a child between the end's state change and the event
// saying it ended must be read as a restart. The claim is made in that gap
// itself, after the child has ended and before its end is announced; the
// stream must carry the end, and the claim after it, never the claim ahead of
// an end that still reads failed.
func TestARetryAfterTheEndIsReadAsARestart(t *testing.T) {
	sup := New(t.Context(), Options{Root: t.TempDir()})
	t.Cleanup(sup.Close)

	c := &child{name: "researcher-1", state: StateRunning, detail: "running", done: make(chan struct{})}
	ended := sup.endAttempt(c, false, StateFailed, "failed", "failed · boom")
	if ended.State != StateFailed {
		t.Fatalf("the attempt ended %v, want failed", ended.State)
	}

	// What Retry does with a child it finds failed: claims it and says so.
	c.mu.Lock()
	c.state, c.detail = StateQueued, retryWaitDetail
	c.mu.Unlock()
	sup.emitUpdate(c)
	if n := len(sup.Events()); n != 0 {
		t.Fatalf("the claim put %d events on the stream ahead of the end", n)
	}

	sup.announceEnd(c, c.done, ended)

	var got []Event
	for len(sup.Events()) > 0 {
		got = append(got, <-sup.Events())
	}
	if len(got) != 2 {
		t.Fatalf("the stream carried %d events, want the end and the restart: %+v", len(got), got)
	}
	if got[0].Kind != EventDone || got[0].Status.State != StateFailed {
		t.Errorf("the first event is %v reading %v, want the end reading failed", got[0].Kind, got[0].Status.State)
	}
	if got[1].Kind != EventUpdate || got[1].Status.State != StateQueued {
		t.Errorf("the last event is %v reading %v, want the restart reading queued", got[1].Kind, got[1].Status.State)
	}
}

// TestStatusConclusion covers the line a finished child's row in the rail keeps:
// the last line of the report, where its conclusion is, with the blank lines
// and the closing fence a report ends on skipped over.
func TestStatusConclusion(t *testing.T) {
	for _, tc := range []struct {
		name, report, want string
	}{
		{"one line", "found three callers", "found three callers"},
		{"the last of several", "Checking the invariants\nmore detail\n5 PASS; one gap", "5 PASS; one gap"},
		{"trailing blank lines", "start\nthe verdict\n\n  \n", "the verdict"},
		{"a closing fence", "start\nthe verdict\n```go\nx := 1\n```\n", "x := 1"},
		{"a fence with trailing space", "start\nthe verdict\n```  \n", "the verdict"},
		{"nothing but blanks", "\n \n", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &child{name: "r", started: time.Now(), report: tc.report}
			c.set(StateRunning, "running")
			if s := c.status().Conclusion; s != "" {
				t.Fatalf("a running child has a conclusion: %q", s)
			}
			c.set(StateDone, "done")
			if got := c.status().Conclusion; got != tc.want {
				t.Fatalf("conclusion = %q, want %q", got, tc.want)
			}
		})
	}
}
