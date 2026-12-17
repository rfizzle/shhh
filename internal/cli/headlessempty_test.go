package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/rfizzle/agentcore/agent"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/observe"
)

// runWithEmptyGuard drives one scripted unattended turn through the guard and
// reports what the run would have: the answer, the error the turn ends on, the
// nudges the model was sent, and how many times the checks behind it ran.
func runWithEmptyGuard(t *testing.T, rounds ...[]llm.StreamEvent) (final string, a *agent.Agent, checks int, err error) {
	t.Helper()
	a = agent.New([]llm.Message{{Role: llm.RoleSystem, Content: "sys"}}, scriptedStream(rounds...))
	h := &agent.Headless{Agent: a, Gate: func(llm.ToolCall) bool { return false }}
	guard := &emptyTurnGuard{next: func(string) string { checks++; return "" }}
	h.OnClose = guard.close
	final, err = h.Run("do the work")
	return final, a, checks, guard.ending(err)
}

var (
	emptyStop      = []llm.StreamEvent{{Done: true}}
	reasoningOnly  = []llm.StreamEvent{{Thinking: "let me see", Reasoning: []llm.ReasoningBlock{{Text: "let me see"}}, Done: true}}
	whitespaceOnly = []llm.StreamEvent{{Token: " \n\t"}, {Done: true}}
	anAnswer       = []llm.StreamEvent{{Token: "all done"}, {Done: true}}
)

func TestAnEmptyTurnIsNudgedOnceAndThenAnswers(t *testing.T) {
	for name, empty := range map[string][]llm.StreamEvent{
		"no text and no call (a first turn that did no work)": emptyStop,
		"a turn that is only reasoning":                       reasoningOnly,
		"whitespace only":                                     whitespaceOnly,
	} {
		final, a, checks, err := runWithEmptyGuard(t, empty, anAnswer)
		if err != nil || final != "all done" {
			t.Errorf("%s: final %q, err %v; want the answer that follows the nudge", name, final, err)
		}
		backs := handBacks(a)
		if len(backs) != 1 || backs[0] != emptyTurnNudge {
			t.Errorf("%s: hand-backs = %q, want the one nudge", name, backs)
		}
		if checks != 1 {
			t.Errorf("%s: checks ran %d times, want once, on the answer and not on the empty turn", name, checks)
		}
	}
}

func TestASecondEmptyTurnEndsTheRunOnItsOwnOutcome(t *testing.T) {
	_, a, checks, err := runWithEmptyGuard(t, emptyStop, reasoningOnly, anAnswer)
	if !errors.Is(err, errEmptyAnswer) {
		t.Fatalf("err = %v, want the empty-answer ending", err)
	}
	if n := len(handBacks(a)); n != 1 {
		t.Fatalf("%d nudges, want exactly one", n)
	}
	if checks != 0 {
		t.Fatalf("the on-close checks ran %d times for a run that ended empty", checks)
	}
	outcome := headlessTurnOutcome(err)
	if outcome != observe.TurnEmpty || headlessExitCode(outcome, false, false) != exitEmpty {
		t.Fatalf("outcome %q exits %d, want %q and %d", outcome, headlessExitCode(outcome, false, false), observe.TurnEmpty, exitEmpty)
	}
	if exitEmpty != 10 {
		t.Fatalf("exitEmpty = %d, want the next free code, 10", exitEmpty)
	}
	if observe.SessionOutcome(observe.TurnEmpty) != observe.SessionError {
		t.Fatalf("a run that ended empty is not a completed session")
	}
}

func TestAnAnswerAfterAnEmptyTurnEarnsTheNextEmptyTurnItsOwnNudge(t *testing.T) {
	// A checked answer handed back for a retry, then silence: the nudge is
	// per empty event, not per run.
	a := agent.New([]llm.Message{{Role: llm.RoleSystem, Content: "sys"}},
		scriptedStream(emptyStop, anAnswer, emptyStop, anAnswer))
	h := &agent.Headless{Agent: a, Gate: func(llm.ToolCall) bool { return false }}
	handed := false
	guard := &emptyTurnGuard{next: func(string) string {
		if !handed {
			handed = true
			return "the suite failed"
		}
		return ""
	}}
	h.OnClose = guard.close
	final, err := h.Run("do the work")
	if err = guard.ending(err); err != nil || final != "all done" {
		t.Fatalf("final %q, err %v; want the last answer", final, err)
	}
	nudges := 0
	for _, b := range handBacks(a) {
		if b == emptyTurnNudge {
			nudges++
		}
	}
	if nudges != 2 {
		t.Fatalf("%d nudges, want one for each empty turn", nudges)
	}
}

func TestAnEmptyEndingKeepsTheLoopsOwnErrorAndAnEmptyAnswerIsNotACap(t *testing.T) {
	g := &emptyTurnGuard{}
	if err := g.ending(agent.ErrInterrupted); !errors.Is(err, agent.ErrInterrupted) {
		t.Fatalf("an interrupt must keep its own ending, got %v", err)
	}
	if err := g.ending(nil); err != nil {
		t.Fatalf("a run that never went empty has no empty ending, got %v", err)
	}
}

func TestTheNudgeIsPlainWords(t *testing.T) {
	if strings.Count(emptyTurnNudge, ".") > 2 || !strings.Contains(emptyTurnNudge, "without an answer") {
		t.Fatalf("nudge = %q", emptyTurnNudge)
	}
}
