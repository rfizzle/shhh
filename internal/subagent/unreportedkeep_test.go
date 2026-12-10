package subagent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// stalledWriters is a scripted child that stops twice on a status note, with
// a copy of the checkout it has or has not written in.
type stalledWriters struct {
	*scriptedEnv
	writes bool

	mu       sync.Mutex
	archived []string
}

func (w *stalledWriters) stored() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.archived...)
}

func (w *stalledWriters) factory() EnvFactory {
	inner := w.scriptedEnv.factory()
	return func(ctx context.Context, spec Spec) (Env, error) {
		env, err := inner(ctx, spec)
		if err != nil {
			return env, err
		}
		env.Executor = func(context.Context, string, json.RawMessage) (string, error) {
			if w.writes {
				return "written", os.WriteFile(filepath.Join(spec.Root, "inv.go"), []byte("package inv\n"), 0o644)
			}
			return "read", nil
		}
		env.Archive = func(tool, content string) (string, bool) {
			w.mu.Lock()
			defer w.mu.Unlock()
			if tool != keptPatchTool {
				return "", false
			}
			w.archived = append(w.archived, content)
			return fmt.Sprintf("ev-%016x", len(w.archived)), true
		}
		return env, nil
	}
}

func stalledSteps() []streamStep {
	return []streamStep{silentReads("a"), {text: firstNote}, silentReads("b"), {text: secondNote}}
}

// A writer that stops twice on a status note has changes nobody has judged.
// They are kept the way a failed writer's are: in the evidence store, named
// by a handoff, reached from the writer's row, and not applied. They are
// still there when the session ends and the writer's copy is gone.
func TestAWriterWithNoReportKeepsItsChangeAfterTheSessionEnds(t *testing.T) {
	repo := initTestRepo(t)
	w := &stalledWriters{scriptedEnv: &scriptedEnv{steps: stalledSteps()}, writes: true}
	sup := New(context.Background(), Options{Root: repo, NewEnv: w.factory()})
	t.Cleanup(sup.Close)
	execTool(t, sup, SpawnToolName, `{"role":"writer","task":"fix the invariants","paths":["inv.go"]}`)
	report := execTool(t, sup, ReportToolName, `{"name":"writer-1"}`)

	st := statusOf(t, sup, "writer-1")
	if st.State != StateUnreported || !st.PatchKept {
		t.Fatalf("a writer with no report and a change should hold a kept patch: %v kept=%v", st.State, st.PatchKept)
	}
	if !strings.Contains(report, "kept as ev-0000000000000001") || strings.Contains(report, "lost if the session ends") {
		t.Fatalf("the parent should be told where the change is, not that it is lost:\n%s", report)
	}
	c, err := sup.lookup("writer-1")
	if err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	h := c.handoff
	c.mu.Unlock()
	if h.PatchEvidence != "ev-0000000000000001" || h.Failure.Category != "unreported" {
		t.Fatalf("the handoff should name the kept patch and how it ended: %+v", h)
	}
	if _, err := os.Stat(filepath.Join(repo, "inv.go")); err == nil {
		t.Fatal("a writer with no report had its change applied")
	}
	// Reviewed from its row, as a failed writer's is; not before.
	ask, err := sup.ReviewKept("writer-1")
	if err != nil || ask.Kind != AskPatch {
		t.Fatalf("the kept patch should be put to review from the row: %v %+v", err, ask)
	}

	sup.Close()
	if stored := w.stored(); len(stored) != 1 || !strings.Contains(stored[0], "inv.go") {
		t.Fatalf("the change should outlive the session in the evidence store, got %q", stored)
	}
	if !eventually(func() bool { return linkedWorktrees(t, repo) == 0 }) {
		t.Fatal("the writer's copy of the checkout outlived the session")
	}
}

// A reader has no copy of the workspace, and a writer that wrote nothing has
// nothing in it: neither keeps anything.
func TestAChildWithNoReportAndNoChangeKeepsNothing(t *testing.T) {
	for _, tc := range []struct{ name, spawn, agent string }{
		{"reader", `{"role":"researcher","task":"audit the invariants"}`, "researcher-1"},
		{"writer without a change", `{"role":"writer","task":"fix the invariants","paths":["inv.go"]}`, "writer-1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := &stalledWriters{scriptedEnv: &scriptedEnv{steps: stalledSteps()}}
			sup := New(context.Background(), Options{Root: initTestRepo(t), NewEnv: w.factory()})
			t.Cleanup(sup.Close)
			execTool(t, sup, SpawnToolName, tc.spawn)
			report := execTool(t, sup, ReportToolName, `{"name":"`+tc.agent+`"}`)
			for _, st := range sup.Snapshot() {
				if st.State != StateUnreported || st.PatchKept {
					t.Fatalf("nothing should be kept: %v kept=%v", st.State, st.PatchKept)
				}
			}
			if st, _ := sup.Get(tc.agent); st.Handoff != "" {
				t.Fatalf("a handoff was written for nothing: %q", st.Handoff)
			}
			if len(w.stored()) != 0 || strings.Contains(report, "is kept") {
				t.Fatalf("a patch was kept where there was no change: %q\n%s", w.stored(), report)
			}
		})
	}
}

// A follow-up that finishes and reports puts the live copy to review, and
// the copy kept when it first stopped is dropped rather than offered beside
// it.
func TestAFollowUpThatReportsOffersOnePatchNotTwo(t *testing.T) {
	repo := initTestRepo(t)
	w := &stalledWriters{scriptedEnv: &scriptedEnv{steps: stalledSteps()}, writes: true}
	ctx, cancel := context.WithCancel(context.Background())
	sup := New(ctx, Options{Root: repo, NewEnv: w.factory()})
	t.Cleanup(sup.Close)
	t.Cleanup(cancel)
	asks := make(chan *Ask, 4)
	go func() {
		for {
			select {
			case ev := <-sup.Events():
				if ev.Kind == EventAsk {
					asks <- ev.Ask
					ev.Ask.Respond(true)
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	execTool(t, sup, SpawnToolName, `{"role":"writer","task":"fix the invariants","paths":["inv.go"]}`)
	execTool(t, sup, ReportToolName, `{"name":"writer-1"}`)
	if !statusOf(t, sup, "writer-1").PatchKept {
		t.Fatal("the change was not kept when the writer stopped")
	}

	w.scriptedEnv.mu.Lock()
	w.steps = append(w.steps, streamStep{text: "final"})
	w.scriptedEnv.mu.Unlock()
	execTool(t, sup, SteerToolName, `{"name":"writer-1","message":"finish and report"}`)
	if statusOf(t, sup, "writer-1").PatchKept {
		t.Fatal("a writer working on its follow-up still offers the copy kept before it")
	}
	execTool(t, sup, ReportToolName, `{"name":"writer-1"}`)
	waitState(t, sup, "writer-1", StateDone)

	select {
	case ask := <-asks:
		if ask.Kind != AskPatch {
			t.Fatalf("the card is not the patch review: %+v", ask)
		}
	case <-time.After(factBound):
		t.Fatal("the reported change was never put to review")
	}
	if !eventually(func() bool { _, err := os.Stat(filepath.Join(repo, "inv.go")); return err == nil }) {
		t.Fatal("the approved patch did not land")
	}
	select {
	case second := <-asks:
		t.Fatalf("a second patch card was offered: %+v", second)
	case <-time.After(100 * time.Millisecond):
	}
	if statusOf(t, sup, "writer-1").PatchKept {
		t.Fatal("a landed change is still offered as kept")
	}
	if _, err := sup.ReviewKept("writer-1"); err == nil {
		t.Fatal("the superseded copy can still be put to review")
	}
}
