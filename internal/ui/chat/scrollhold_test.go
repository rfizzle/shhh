package chat

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/rfizzle/agentcore/agent"
	"github.com/rfizzle/llm"

	"github.com/rfizzle/shhh/internal/subagent"
)

// A transcript the reader scrolled away from stays where it was put when an
// agent's event repaints it (docs/interface/surfaces.md#the-transcript-keeps-the-place-it-was-left).
// The session's round landing is the event used here: it repaints whichever
// transcript is on screen, which is the child's while the reader is attached.

// roundLandsInto runs the session's round to its result landing on m.
func roundLandsInto(t *testing.T, m Model) Model {
	t.Helper()
	next, _ := m.sendUserMessage("survey the round accounting")
	m = next.(Model)
	m.state = stateStreaming
	call := llm.ToolCall{ID: "c1", Name: "read_file", Arguments: `{"path":"main.go"}`}
	m.agent.BeginToolRound("reading", []llm.ToolCall{call}, nil)
	return m
}

func landRound(t *testing.T, m Model) Model {
	t.Helper()
	call := llm.ToolCall{ID: "c1", Name: "read_file", Arguments: `{"path":"main.go"}`}
	next, _ := m.Update(toolResultsMsg{runID: m.agent.RunID(), results: []agent.ToolResult{
		{Call: call, Result: "package main", Duration: time.Millisecond},
	}})
	return next.(Model)
}

func TestARoundLandingKeepsAScrolledChildViewWhereItWas(t *testing.T) {
	sup := subagent.New(context.Background(), subagent.Options{Root: t.TempDir(), NewEnv: blockingEnv()})
	t.Cleanup(sup.Close)
	m := newSubagentModel(t, sup)
	spawnChild(t, sup, subagent.RoleResearcher, "researcher-1")
	for i := range 80 {
		noteChild(t, sup, "researcher-1", subagent.TranscriptEntry{Kind: subagent.EntrySystem, Text: fmt.Sprintf("report row %d", i)})
	}
	m = roundLandsInto(t, m)
	m.attach("researcher-1")
	m.viewport.SetYOffset(5)
	m.atBottom = m.viewport.AtBottom()
	if m.atBottom {
		t.Fatal("precondition: the child's view is scrolled up")
	}

	m = landRound(t, m)
	if m.attachedTo != "researcher-1" {
		t.Fatalf("the reader is still in the child, got %q", m.attachedTo)
	}
	if got := m.viewport.YOffset(); got != 5 {
		t.Fatalf("the session's round moved the child's view from line 5 to %d", got)
	}
	if !strings.Contains(m.noticeLine(), "below") {
		t.Fatalf("a child's view off its live end says so, got %q", m.noticeLine())
	}
}

func TestARoundLandingKeepsAScrolledSessionViewWhereItWas(t *testing.T) {
	m := proseModel(t)
	m = roundLandsInto(t, m)
	m.viewport.SetYOffset(5)
	m.atBottom = false

	m = landRound(t, m)
	if got := m.viewport.YOffset(); got != 5 {
		t.Fatalf("the round moved the scrolled transcript from line 5 to %d", got)
	}
}

func TestARoundLandingStillFollowsAViewAtTheEnd(t *testing.T) {
	m := proseModel(t)
	m = roundLandsInto(t, m)
	m = landRound(t, m)
	if !m.viewport.AtBottom() {
		t.Fatal("a view at the live end follows the round")
	}
}

func TestARowAppearingAboveTheFrameKeepsAScrolledViewWhereItWas(t *testing.T) {
	m := proseModel(t)
	m.viewport.SetYOffset(5)
	m.atBottom = false
	was := m.viewport.Height()

	m.input.SetValue("one\ntwo\nthree\nfour\nfive")
	m.syncViewport()
	if m.viewport.Height() == was {
		t.Fatal("precondition: the box growing takes rows from the pane")
	}
	if got := m.viewport.YOffset(); got != 5 {
		t.Fatalf("a row above the frame moved the scrolled view from line 5 to %d", got)
	}

	m.input.SetValue("")
	m.syncViewport()
	if got := m.viewport.YOffset(); got != 5 {
		t.Fatalf("a row leaving moved the scrolled view from line 5 to %d", got)
	}
}
