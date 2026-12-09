package chat

import (
	"context"
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/subagent"
	"github.com/rfizzle/shhh/internal/ui/golden"
)

// restModel is a model with the keyboard in the named child of sup.
func restModel(t *testing.T, sup *subagent.Supervisor, name string) Model {
	t.Helper()
	m := frameModel(t, 144, screenHeight)
	m.wiring.Subagents = sup
	m.adoptChildren()
	m.attach(name)
	return m
}

// Attached to a child that is not running, the frame's label is the child's
// own state word, the one the vitals rail below it draws, and `idle` is kept
// for the child whose turn was cancelled and waits to be steered
// (docs/interface/surfaces.md#the-input-frame).
func TestFrameActivity_AChildAtRestSaysItsOwnState(t *testing.T) {
	t.Run("done", func(t *testing.T) {
		sup := subagent.New(context.Background(), subagent.Options{Root: t.TempDir(), NewEnv: answeringEnv("the report")})
		t.Cleanup(sup.Close)
		spawnInto(t, sup, `{"role":"researcher","task":"survey"}`)
		waitFor(t, func() bool {
			st, ok := sup.Get("researcher-1")
			return ok && st.State == subagent.StateDone
		})
		got := stripANSI(restModel(t, sup, "researcher-1").frameActivity(60))
		if got != "done" {
			t.Fatalf("a finished child's frame should read done, got %q", got)
		}
	})
	t.Run("failed", func(t *testing.T) {
		sup := subagent.New(context.Background(), subagent.Options{Root: t.TempDir(), NewEnv: blockingEnv()})
		t.Cleanup(sup.Close)
		spawnChild(t, sup, subagent.RoleResearcher, "researcher-1")
		killChild(t, sup, "researcher-1")
		got := stripANSI(restModel(t, sup, "researcher-1").frameActivity(60))
		if got != "failed" {
			t.Fatalf("a failed child's frame should read failed, got %q", got)
		}
	})
	t.Run("held", func(t *testing.T) {
		sup := subagent.New(context.Background(), subagent.Options{Root: t.TempDir(), NewEnv: heldChildEnv()})
		t.Cleanup(sup.Close)
		sup.Hold()
		spawnChild(t, sup, subagent.RoleResearcher, "researcher-1")
		waitFor(t, func() bool {
			st, ok := sup.Get("researcher-1")
			return ok && st.Held
		})
		got := stripANSI(restModel(t, sup, "researcher-1").frameActivity(60))
		if got != "held" {
			t.Fatalf("a parked child's frame should read held, got %q", got)
		}
	})
}

// Work elsewhere is a count and never another agent's phase: the parent's
// turn and every other child that is running or blocked.
func TestFrameActivity_AChildAtRestCountsWorkElsewhere(t *testing.T) {
	sup := subagent.New(context.Background(), subagent.Options{Root: t.TempDir(), NewEnv: answeringEnv("the report")})
	t.Cleanup(sup.Close)
	spawnInto(t, sup, `{"role":"researcher","task":"survey"}`)
	waitFor(t, func() bool {
		st, ok := sup.Get("researcher-1")
		return ok && st.State == subagent.StateDone
	})
	spawnChild(t, sup, subagent.RoleReviewer, "reviewer-1")

	m := restModel(t, sup, "researcher-1")
	if got := stripANSI(m.frameActivity(60)); got != "done · 1 working elsewhere" {
		t.Fatalf("a running sibling is work elsewhere, got %q", got)
	}
	m.state = stateStreaming
	got := stripANSI(m.frameActivity(60))
	if got != "done · 2 working elsewhere" {
		t.Fatalf("the parent's turn counts too, got %q", got)
	}
	for _, phase := range []string{"acting", "thinking", "streaming"} {
		if strings.Contains(got, phase) {
			t.Fatalf("another agent's phase must not appear: %q", got)
		}
	}
}

// TestGolden_AttachedFrameAtRest captures the frame over a child that has
// stopped: the state word where `idle` used to be, and the count when the
// session works elsewhere
// (docs/interface/surfaces.md#the-input-frame).
func TestGolden_AttachedFrameAtRest(t *testing.T) {
	newSup := func(env subagent.EnvFactory) *subagent.Supervisor {
		sup := subagent.New(context.Background(), subagent.Options{Root: t.TempDir(), NewEnv: env, Now: goldenClock})
		t.Cleanup(sup.Close)
		return sup
	}
	finish := func(sup *subagent.Supervisor) {
		spawnInto(t, sup, `{"role":"researcher","task":"survey"}`)
		waitFor(t, func() bool {
			st, ok := sup.Get("researcher-1")
			return ok && st.State == subagent.StateDone
		})
	}
	done := newSup(answeringEnv("the report"))
	finish(done)
	failed := newSup(blockingEnv())
	spawnChild(t, failed, subagent.RoleResearcher, "researcher-1")
	killChild(t, failed, "researcher-1")
	held := newSup(heldChildEnv())
	held.Hold()
	spawnChild(t, held, subagent.RoleResearcher, "researcher-1")
	waitFor(t, func() bool {
		st, ok := held.Get("researcher-1")
		return ok && st.Held
	})
	busy := newSup(answeringEnv("the report"))
	finish(busy)
	spawnChild(t, busy, subagent.RoleReviewer, "reviewer-1")

	captureGolden(t, "attached-frame-at-rest", "the frame over a child that has stopped", goldenWidths,
		func(width int) []golden.Panel {
			at := func(sup *subagent.Supervisor, parentWorks bool) string {
				m := frameModel(t, width, screenHeight)
				m.wiring.Subagents = sup
				m.adoptChildren()
				m.attach("researcher-1")
				if parentWorks {
					m.state = stateStreaming
				}
				m.invalidateRenderCache()
				return promptSurface(m)
			}
			return []golden.Panel{
				{Label: "a done child, nothing else working", View: at(done, false)},
				{Label: "a failed child", View: at(failed, false)},
				{Label: "a held child", View: at(held, false)},
				{Label: "a done child while the session works elsewhere", View: at(busy, true)},
			}
		})
}
