package chat

// Golden-file render tests for the host surfaces: the step outline
// the transcript folds a turn into, and the prompt frame in each of its four
// layout modes. The component catalog's own captures live beside it in
// internal/ui/components.
//
// Regenerate after an intended change:
//
//	go test ./internal/ui/components ./internal/ui/chat -update-golden

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rfizzle/llm/attachment"
	llmeffort "github.com/rfizzle/llm/effort"
	"github.com/rfizzle/llm/failure"
	"github.com/rfizzle/shhh/internal/sidejobs"
	"github.com/rfizzle/shhh/internal/spend"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/rfizzle/llm"

	"github.com/rfizzle/agentcore/meter"
	"github.com/rfizzle/agentcore/reading"
	"github.com/rfizzle/shhh/internal/ask"
	"github.com/rfizzle/shhh/internal/changeset"
	"github.com/rfizzle/shhh/internal/diff"
	"github.com/rfizzle/shhh/internal/notebook"
	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/persona"
	"github.com/rfizzle/shhh/internal/plan"
	"github.com/rfizzle/shhh/internal/process"
	"github.com/rfizzle/shhh/internal/project"
	"github.com/rfizzle/shhh/internal/quality"
	"github.com/rfizzle/shhh/internal/storage"
	"github.com/rfizzle/shhh/internal/structural"
	"github.com/rfizzle/shhh/internal/subagent"
	"github.com/rfizzle/shhh/internal/todo"
	"github.com/rfizzle/shhh/internal/todo/run"
	"github.com/rfizzle/shhh/internal/tools"
	"github.com/rfizzle/shhh/internal/trust"
	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/rfizzle/shhh/internal/ui/golden"
	"github.com/rfizzle/shhh/internal/ui/keys"
	"github.com/rfizzle/shhh/internal/web"
)

func TestMain(m *testing.M) {
	// Temporary repositories must not inherit a machine's fsmonitor program:
	// a host preference would otherwise change the answer the test is checking
	// rather than exercise shhh's code.
	_ = os.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	_ = os.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)

	verdict := components.AuditEscGlosses()
	code := golden.Run(m)
	if bad := verdict(); len(bad) > 0 && code == 0 {
		fmt.Fprintf(os.Stderr, "esc glosses off the closed list (docs/interface/principles.md#esc-is-always-the-safe-answer): %q\n", bad)
		code = 1
	}
	os.Exit(code)
}

// goldenWidths are the terminal widths behind the breakpoints of
// the four-width set docs/interface/README.md names as the design record. They are
// terminal columns, not content columns: the surface loses horizontalPadding
// on each side before any of these thresholds are read.
var goldenWidths = []int{60, 80, 110, 130}

// goldenNow is the moment a golden's clock stands at. Every elapsed, age
// and window a fixture draws is stated against it, so the figure in the
// file is the fixture's and not the time the machine took to reach the
// render.
var goldenNow = time.Date(2026, 9, 4, 10, 0, 0, 0, time.UTC)

// goldenClock is goldenNow as a clock, for the supervisors a fixture builds:
// a child's lane states how long it has been alive, and that is read off
// the supervisor's clock rather than the session's.
func goldenClock() time.Time { return goldenNow }

// holdClock stands the surface's clock at goldenNow for the rest of the
// test. Every capture holds it (captureCases); a fixture whose session stamps
// a moment before its capture starts calls it first itself, because that
// stamp is read against the same clock the render reads.
func holdClock(t *testing.T) {
	t.Helper()
	was := clock
	clock = goldenClock
	t.Cleanup(func() { clock = was })
}

// captureGolden renders one surface at every width in both palettes. The
// colour profile is forced because a test binary's stdout is not a terminal,
// so lipgloss would otherwise emit no escapes at all and the ansi block would
// be a copy of the layout block.
func captureGolden(t *testing.T, name, surface string, widths []int, panels func(width int) []golden.Panel) {
	t.Helper()
	captureCases(t, name, surface, widths, func(width int) ([]golden.Panel, *golden.Cursor) {
		return panels(width), nil
	})
}

// captureBoundedGolden is captureGolden for a surface that promises to fit
// its pane: every rendered line is measured against the width before it is
// captured, so a row that ran past the right edge fails the test rather than
// being written into the file it is checked against.
func captureBoundedGolden(t *testing.T, name, surface string, widths []int, panels func(width int) []golden.Panel) {
	t.Helper()
	captureGolden(t, name, surface, widths, func(width int) []golden.Panel {
		ps := panels(width)
		golden.Within(t, surface, width, ps)
		return ps
	})
}

// captureCursorGolden is captureGolden for a surface that owns the terminal's
// cursor: the coordinate goes in the header, where it is the only record of a
// cursor the render itself shows nothing for. It takes one panel because the
// header records one cursor — two states in one file would leave it speaking
// for whichever of them the fixture built.
func captureCursorGolden(t *testing.T, name, surface string, widths []int, panel func(width int) (golden.Panel, *golden.Cursor)) {
	t.Helper()
	captureCases(t, name, surface, widths, func(width int) ([]golden.Panel, *golden.Cursor) {
		p, cur := panel(width)
		return []golden.Panel{p}, cur
	})
}

func captureCases(t *testing.T, name, surface string, widths []int, build func(width int) ([]golden.Panel, *golden.Cursor)) {
	t.Helper()
	was := components.Profile()
	components.SetProfile(colorprofile.ANSI256)
	t.Cleanup(func() { components.SetProfile(was) })
	holdClock(t)

	for _, mono := range []bool{false, true} {
		label := "color"
		if mono {
			label = "mono"
		}
		t.Run(label, func(t *testing.T) {
			monoRestore(t)
			components.SetMono(mono)
			for _, width := range widths {
				panels, cur := build(width)
				golden.Assert(t, name+".w"+strconv.Itoa(width), golden.Case{
					Surface: surface,
					Width:   width,
					Mono:    mono,
					Cursor:  cur,
					Panels:  panels,
				})
			}
		})
	}
}

// goldenTranscript is a two-step turn: a batch that read and searched, then a
// batch that edited and broke a test, and the rows it closes with. It is the
// steps fixture with a folded read-only run added, so the outline, the group
// row, a failing step and the turn close all appear in one capture.
func goldenTranscript() []entry {
	return []entry{
		{kind: entryUser, text: "fix the round limit"},
		{kind: entryAssistant, text: "Locate the round accounting"},
		{kind: entryTool, toolName: "read_file", toolArgs: `{"path":"internal/agent/loop.go"}`,
			toolResult: "a\nb\nc", duration: 400 * time.Millisecond},
		{kind: entryTool, toolName: "read_file", toolArgs: `{"path":"internal/agent/tools.go"}`,
			toolResult: "a\nb", duration: 300 * time.Millisecond},
		{kind: entryTool, toolName: "read_file", toolArgs: `{"path":"internal/agent/context.go"}`,
			toolResult: "a", duration: 200 * time.Millisecond},
		{kind: entryTool, toolName: "search", toolArgs: `{"pattern":"ErrRoundLimit"}`,
			toolResult: searchHits, duration: 300 * time.Millisecond},
		{kind: entryAssistant, text: "Thread the sentinel through the loop"},
		{kind: entryTool, toolName: "edit_file", toolArgs: `{"path":"internal/agent/loop.go"}`,
			toolResult: "edited", duration: 1100 * time.Millisecond},
		{kind: entryCommand, text: "go test ./internal/agent/...",
			toolResult: "--- FAIL: TestRoundLimit", exitCode: 1, duration: 21400 * time.Millisecond},
		{kind: entryTurnClose, close: &components.TurnClose{
			Steps: 2, Tools: 6, Elapsed: "24.7s", Spend: "$0.14",
			Changes: &components.TurnChanges{
				Files: 1, Added: 12, Removed: 4,
				Keys: []components.TurnKey{commitOffer()},
				Note: "all tracked in git",
				Back: "/undo 1 takes it back",
			},
			Checks: &components.TurnChecks{
				Failed: true, Label: "go test ./internal/agent/...", Counts: "exit 1 · 21s", Named: true,
			},
		}},
	}
}

// thinkingStep is one step that stopped to think between its rounds: the
// title and its first call, the round's thought, then two more calls.
func thinkingStep() []entry {
	return []entry{
		{kind: entryUser, text: "fix the round limit"},
		{kind: entryAssistant, text: "Locate the round accounting"},
		{kind: entryTool, toolName: "read_file", toolArgs: `{"path":"internal/agent/loop.go"}`,
			toolResult: "a\nb\nc", duration: 400 * time.Millisecond},
		{kind: entryThink, text: "The cap is counted in the loop, so the sentinel has to come from there."},
		{kind: entryTool, toolName: "read_file", toolArgs: `{"path":"internal/agent/round.go"}`,
			toolResult: "a\nb", duration: 300 * time.Millisecond},
		{kind: entryTool, toolName: "search", toolArgs: `{"pattern":"ErrRoundLimit"}`,
			toolResult: searchHits, duration: 200 * time.Millisecond},
	}
}

// arrivingStep is one step's rows in the order they land: the title and its
// first call, the notice the call earned, and then the batch the same step
// made with no prose over it. Rendered a row at a time it is the case the
// feed's cache has to survive — the notice puts a block after the step for a
// frame, and a step frozen there drew its header twice (steps.go).
func arrivingStep() []entry {
	return []entry{
		{kind: entryUser, text: "fix the round limit"},
		{kind: entryAssistant, text: "Locate the round accounting"},
		{kind: entryTool, toolName: "read_file", toolArgs: `{"path":"internal/agent/loop.go"}`,
			toolResult: "a\nb\nc", duration: 400 * time.Millisecond},
		{kind: entrySystem, text: "auto-allowed by policy: read_file"},
		{kind: entryTool, toolName: "read_file", toolArgs: `{"path":"internal/agent/round.go"}`,
			toolResult: "a\nb", duration: 300 * time.Millisecond},
		{kind: entryTool, toolName: "search", toolArgs: `{"pattern":"ErrRoundLimit"}`,
			toolResult: searchHits, duration: 200 * time.Millisecond},
	}
}

// goldenModel is a ready model at one width with usage, pricing and a model
// name, so every vitals segment has something to show and nothing in the
// render depends on the clock.
func goldenModel(t *testing.T, width int) Model {
	t.Helper()
	m := frameModel(t, width, 40)
	m.transcript = goldenTranscript()
	m.invalidateRenderCache()
	return m
}

// TestGolden_StepOutline captures the transcript's steps as cards at each
// breakpoint (docs/interface/surfaces.md#the-step): each step's receipt on
// its header, the prose that titled it for a body, the failure in its
// footer, and the card the reader opened and left to the rung.
func TestGolden_StepOutline(t *testing.T) {
	captureGolden(t, "step-outline", "transcript step outline", goldenWidths, func(width int) []golden.Panel {
		m := goldenModel(t, width)
		normal := m.renderHistory()
		// A finished card does not open or fold on its own; the reader's
		// enter is what opens step 1 onto its calls, and enter again
		// closes it.
		toggleCardAt(t, &m, 1)
		m.invalidateRenderCache()
		opened := m.renderHistory()
		toggleCardAt(t, &m, 1)
		// /step on step 1: the card opens on its calls, every one of them
		// with its bounded body — one step deep, with step 2 beside it
		// untouched.
		blk, ok := m.stepBlockAt(m.transcript, 1)
		if !ok {
			t.Fatal("step 1 not found in the golden transcript")
		}
		m.toggleStepDetail(blk.step)
		m.invalidateRenderCache()
		detail := m.renderHistory()
		m.toggleStepDetail(blk.step)
		// Back to the rung's own answer, so high and low draw step 1 as
		// they draw every step.
		m.transcript[1].stepFold, m.transcript[1].detailFold = foldAuto, foldAuto
		m.verbosity = verbosityHigh
		m.invalidateRenderCache()
		high := m.renderHistory()
		m.verbosity = verbosityLow
		m.invalidateRenderCache()
		low := m.renderHistory()
		// The same outline built the way a turn builds one, a row at a time,
		// so the panel is drawn from the cache the feed actually keeps. Each
		// row lands as its call ends, on a held clock that moves by what the
		// call took, so the live card's clock runs from its first call.
		holdClock(t)
		now := goldenNow
		clock = func() time.Time { return now }
		land := func(m *Model, es []entry) {
			for _, e := range es {
				now = now.Add(e.duration)
				m.appendEntry(e)
				_ = m.renderHistory()
			}
		}
		live := frameModel(t, width, 40)
		live.setTurnState(stateStreaming)
		land(&live, arrivingStep())
		arriving := live.renderHistory()
		// A step that stopped to think between its rounds, landed the same
		// way: the thought is prose on bare screen, so the titled card ends
		// where it stands and the calls after it are a card of their own;
		// opening the first card leaves the thought where it is.
		thought := frameModel(t, width, 40)
		thought.setTurnState(stateStreaming)
		land(&thought, thinkingStep())
		thinkOpen := thought.renderHistory()
		toggleCardAt(t, &thought, 1)
		thought.invalidateRenderCache()
		thinkOpened := thought.renderHistory()
		return []golden.Panel{
			{Label: "verbosity · normal (each step a card, none folded on its own)", View: normal},
			{Label: "verbosity · normal, step 1 opened by the reader (its groups under the body)", View: opened},
			{Label: "/step · step 1's detail, the card open on its calls", View: detail},
			{Label: "verbosity · high (every card open, every row with detail)", View: high},
			{Label: "verbosity · low (each card its header alone)", View: low},
			{Label: "row by row · a notice, then a batch with no prose over it, in one live card", View: arriving},
			{Label: "row by row · a thought mid-step (the card ends at it, the calls after it a card of their own)", View: thinkOpen},
			{Label: "row by row · a thought mid-step, the first card opened (the thought stays)", View: thinkOpened},
		}
	})
}

// densityTranscript is a two-step turn with a thought in each step: the
// first finished, with a run of reads, and the second broken. It is what
// thinking and the feed draw differently from one rung to the next.
func densityTranscript() []entry {
	return []entry{
		{kind: entryUser, text: "fix the round limit"},
		{kind: entryAssistant, text: "Locate the round accounting"},
		{kind: entryTool, toolName: "read_file", toolArgs: `{"path":"internal/agent/loop.go"}`,
			toolResult: "a\nb\nc", duration: 400 * time.Millisecond},
		{kind: entryThink, text: "The cap is counted in the loop, so the sentinel has to come from there."},
		{kind: entryTool, toolName: "read_file", toolArgs: `{"path":"internal/agent/round.go"}`,
			toolResult: "a\nb", duration: 300 * time.Millisecond},
		{kind: entryTool, toolName: "search", toolArgs: `{"pattern":"ErrRoundLimit"}`,
			toolResult: searchHits, duration: 200 * time.Millisecond},
		{kind: entryAssistant, text: "Thread the sentinel through the loop"},
		{kind: entryThink, text: "One return path, then the test.\nThe test names the sentinel directly."},
		{kind: entryTool, toolName: "edit_file", toolArgs: `{"path":"internal/agent/loop.go"}`,
			toolResult: "edited", duration: 1100 * time.Millisecond},
		{kind: entryCommand, text: "go test ./internal/agent/...",
			toolResult: "--- FAIL: TestRoundLimit", exitCode: 1, duration: 21400 * time.Millisecond},
	}
}

// TestGolden_Density captures thinking and the activity feed once per
// rung of the density ladder (docs/interface/principles.md#density-is-one-ladder):
// the same turn at low, normal and high, each its own golden so a change to
// one rung's cell is a diff in that rung's file alone.
func TestGolden_Density(t *testing.T) {
	for _, rung := range []verbosity{verbosityLow, verbosityNormal, verbosityHigh} {
		captureGolden(t, "density-"+rung.String(), "thinking and the feed at one rung", goldenWidths, func(width int) []golden.Panel {
			m := frameModel(t, width, 40)
			m.transcript = densityTranscript()
			m.verbosity = rung
			m.invalidateRenderCache()
			at := m.renderHistory()
			// The reader's enter outranks the rung: the first card opens
			// onto its groups at low and normal, and closes back to the
			// rung's closed card at high, where every card is open. No rung
			// has a folded card.
			toggleCardAt(t, &m, 1)
			m.invalidateRenderCache()
			did := "opened"
			if rung == verbosityHigh {
				did = "closed"
			}
			return []golden.Panel{
				{Label: "verbosity · " + rung.String(), View: at},
				{Label: "verbosity · " + rung.String() + ", step 1 " + did + " by the reader's enter", View: m.renderHistory()},
			}
		})
	}
}

// readRunTranscript is the turn this transcript used to render as a column of
// line counts: a question, then thirty consecutive reads and searches with no
// prose over them and no plan to number them, so there is no step for the run
// to fold under and nothing but the run itself to fold.
func readRunTranscript() []entry {
	es := []entry{{kind: entryUser, text: "how is the round limit counted"}}
	for i := 1; i <= 24; i++ {
		es = append(es, entry{kind: entryTool, toolName: "read_file",
			toolArgs:   fmt.Sprintf(`{"path":"internal/agent/round%02d.go"}`, i),
			toolResult: "a\nb", duration: time.Duration(180+i*7) * time.Millisecond})
	}
	for _, pattern := range []string{"ErrRoundLimit", "roundLimit", "maxRounds", "budgetFor", "checkpoint", "resumeAt"} {
		es = append(es, entry{kind: entryTool, toolName: "search",
			toolArgs:   fmt.Sprintf(`{"pattern":%q,"path":"internal/agent"}`, pattern),
			toolResult: "internal/agent/loop.go:41:\t" + pattern, duration: 300 * time.Millisecond})
	}
	return es
}

// TestGolden_ReadRun captures a run with no outline over it: a planless
// turn of thirty read-only calls, drawn as one card nothing titled and, at
// high, open onto its rows.
//
// It is the counterpart of the step's capture. There the card has the prose
// that titled it for a body; here it has none, which is the shape a run of
// reads buried the most in.
func TestGolden_ReadRun(t *testing.T) {
	captureGolden(t, "read-run", "a planless run of reads", goldenWidths, func(width int) []golden.Panel {
		m := frameModel(t, width, 40)
		m.transcript = readRunTranscript()
		m.invalidateRenderCache()
		closed := m.renderHistory()
		// At high every card is open: every row back, in place, on the band.
		m.verbosity = verbosityHigh
		m.invalidateRenderCache()
		opened := m.renderHistory()
		return []golden.Panel{
			{Label: "no plan and no prose · thirty calls as one card", View: closed},
			{Label: "the same run at high · every row back in place", View: opened},
		}
	})
}

// TestGolden_ProseNames captures an answer that names things in code spans,
// the way most answers do: a name in prose takes the code token rather than
// the accent, which a read never spends
// (docs/interface/principles.md#weight-tracks-risk).
func TestGolden_ProseNames(t *testing.T) {
	captureGolden(t, "prose-names", "an answer naming files in code spans", goldenWidths, func(width int) []golden.Panel {
		m := frameModel(t, width, 40)
		m.transcript = []entry{
			{kind: entryUser, text: "where is the round ceiling read"},
			{kind: entryAssistant, text: "The ceiling is declared in `round.go` and read by `loop` in " +
				"`internal/agent/loop.go`. **Nothing else reads it**, so `go test ./internal/agent` covers it."},
		}
		m.invalidateRenderCache()
		return []golden.Panel{{Label: "an answer with four names and one bold clause", View: m.renderHistory()}}
	})
}

// TestGolden_ProgressUpdate captures the public status a long silent run is
// asked for: the rung it is drawn at, the bound it folds to, and the two
// places it has to stay under the work — above the group of calls it
// introduces, and beside a command that is still running
// (docs/interface/surfaces.md#the-progress-checkpoint).
func TestGolden_ProgressUpdate(t *testing.T) {
	captureGolden(t, "progress-update", "a public progress checkpoint", goldenWidths, func(width int) []golden.Panel {
		// Written to the template the request states — objective, evidence,
		// next action — which is longer than a step title and is the note the
		// transcript draws for itself.
		const note = "The objective is where the tool-round ceiling is read. The evidence is that " +
			"the counter moves in the agent while the ceiling is the session's, so a raise for one " +
			"turn never reaches the agent. Next I will read the pause row and the offer beside it."
		const second = "The objective is unchanged and the pause row is now the evidence: it carries " +
			"the grant and spends it where it is drawn. Next I will run the round tests."
		reads := []entry{
			{kind: entryTool, toolName: "search", toolArgs: `{"pattern":"resumeToolLoop"}`, toolResult: "4 hits", duration: 400 * time.Millisecond},
			{kind: entryTool, toolName: "read_file", toolArgs: `{"path":"internal/ui/chat/stream.go"}`, toolResult: "lines", duration: 300 * time.Millisecond},
			{kind: entryTool, toolName: "read_file", toolArgs: `{"path":"internal/agent/headless.go"}`, toolResult: "lines", duration: 300 * time.Millisecond},
		}
		build := func(mut func(*Model), es ...entry) string {
			m := frameModel(t, width, 40)
			m.transcript = es
			if mut != nil {
				mut(&m)
			}
			m.invalidateRenderCache()
			return m.renderHistory()
		}
		ask := entry{kind: entryUser, text: "trace the checkpoint"}
		checkpoint := entry{kind: entryAssistant, checkpoint: true, text: note}
		return []golden.Panel{
			{Label: "the status before the folded group of calls it introduces",
				View: build(nil, append([]entry{ask, checkpoint}, reads...)...)},
			{Label: "the same status opened onto every line it was holding",
				View: build(nil, ask, entry{kind: entryAssistant, checkpoint: true, text: note, expanded: true})},
			// The live row is the session's, not the transcript's (paint.go),
			// so the panel is the feed and the live area under it — which is
			// what a reader is looking at while the note is on screen.
			{Label: "beside a command that is still running", View: func() string {
				m := frameModel(t, width, 40)
				m.transcript = []entry{ask, checkpoint}
				m.turnCount, m.state = 1, stateRunningCmd
				m.runningCommand = "go test ./internal/agent/... -run TestRoundLimit"
				m.runTail = &commandTail{}
				m.runTail.Set("ok  github.com/rfizzle/shhh/internal/agent  0.412s")
				m.invalidateRenderCache()
				return m.renderHistory() + "\n" + m.liveTail(width)
			}()},
			{Label: "a second status, and the one it replaced folded to its first line",
				View: build(nil, ask,
					entry{kind: entryAssistant, checkpoint: true, checkpointReplaced: true, text: note},
					reads[0], reads[1],
					entry{kind: entryAssistant, checkpoint: true, text: second})},
			{Label: "a status short enough to title the calls under it is the step's header",
				View: build(nil, append([]entry{ask,
					{kind: entryAssistant, checkpoint: true,
						text: "The round boundary is the seam; next I will trace its callers."}}, reads...)...)},
			// The same two notes after the session was closed and reopened.
			// The transcript is rebuilt from the conversation alone here, so
			// this panel is what says the mark and the retiring survived the
			// store rather than living on the frame that drew them.
			{Label: "the same run reopened · the notes come back as notes", View: func() string {
				m := frameModel(t, width, 40)
				m.loadConversation([]llm.Message{
					{Role: llm.RoleUser, Content: "trace the checkpoint"},
					{Role: llm.RoleAssistant, Content: note, Checkpoint: true,
						ToolCalls: []llm.ToolCall{{ID: "r1", Name: "read_file",
							Arguments: `{"path":"internal/ui/chat/stream.go"}`}}},
					{Role: llm.RoleTool, ToolCallID: "r1", Content: "lines"},
					{Role: llm.RoleAssistant, Content: second, Checkpoint: true},
				})
				m.invalidateRenderCache()
				return m.renderHistory()
			}()},
		}
	})
}

// TestGolden_WaitLines captures what the session draws under the transcript
// while it waits on something the frame's status does not name: a still
// notice line, never a spinner, because the frame's status is the one thing
// on screen that animates. A compaction draws its notice in the transcript
// and nothing under it.
func TestGolden_WaitLines(t *testing.T) {
	captureGolden(t, "wait-lines", "the wait lines under the transcript", goldenWidths, func(width int) []golden.Panel {
		build := func(st state, mut func(*Model)) string {
			m := frameModel(t, width, 40)
			m.transcript = []entry{{kind: entryUser, text: "make the round limit recoverable", turn: 1}}
			m.turnOpen, m.state = true, st
			if mut != nil {
				mut(&m)
			}
			m.invalidateRenderCache()
			return m.renderHistory() + "\n" + m.liveTail(width)
		}
		return []golden.Panel{
			{Label: "applying an approved change", View: build(stateRunningCmd, func(m *Model) {
				m.approval.request = &approvalRequest{kind: approvalDiff}
			})},
			{Label: "listing the provider's models", View: build(stateModelList, nil)},
			{Label: "running the quality gate the turn owes", View: build(stateCloseGate, nil)},
			{Label: "compacting · the transcript's notice and nothing under it", View: build(stateStreaming, func(m *Model) {
				m.compacting = true
				m.appendEntry(entry{kind: entrySystem, text: compactingNotice})
			})},
		}
	})
}

// TestGolden_PlanChecklist captures the outline an approved plan numbers:
// the plan's card under the message that approved it, a row per declared
// step ticking as the run reaches it, the steps the run took as cards in the
// order it took them, and under each finished one the flat line that ticks
// it off. It is the one shape of the outline that does not come from the
// prose.
func TestGolden_PlanChecklist(t *testing.T) {
	captureGolden(t, "plan-checklist", "plan checklist outline", goldenWidths, func(width int) []golden.Panel {
		build := func(st state) string {
			m := frameModel(t, width, 40)
			m.appendEntry(entry{kind: entryUser, text: planApprovedMessage})
			m.beginPlanRun(plan.Parse(planFixture))
			for _, a := range []struct {
				title  string
				d      time.Duration
				failed bool
			}{
				{"Now let me locate the round accounting", 6200 * time.Millisecond, false},
				{"Return it from runRound", 38100 * time.Millisecond, true},
				{"Rebuild the changeset store", 3900 * time.Millisecond, false},
			} {
				announce(t, &m, a.title, a.d, a.failed)
			}
			m.state = st
			m.invalidateRenderCache()
			return m.renderHistory()
		}
		return []golden.Panel{
			{Label: "mid-run (the last step is still working)", View: build(stateStreaming)},
			{Label: "turn over (every step settled)", View: build(stateInput)},
		}
	})
}

// frameWidths are the widths the prompt frame is captured at: the standing
// four, plus the rungs they do not land on — 70, the terminal the vitals fold
// into the bottom border at; 12, the narrowest terminal that still frames the
// draft; and 8, under the rung, where there is no box and the bare prompt
// stands in for it (guidelines/layout-breakpoints). 14 is kept because it is
// inside the band the rung moved across, and is the fixture that says what a
// terminal there draws now. 144 and 200 are past the widest rung, where the
// key rail has the columns for the keys it sheds first: the editor from 144,
// the newline from 200.
var frameWidths = append(append([]int{8, 12, 14, 70}, goldenWidths...), 144, 200)

// TestGolden_PromptFrame captures the command-center surface in
// each of its four layout modes, at every rung of
// guidelines/layout-breakpoints and on both sides of the narrowest.
func TestGolden_PromptFrame(t *testing.T) {
	captureGolden(t, "prompt-frame", "prompt frame", frameWidths, func(width int) []golden.Panel {
		idle := goldenModel(t, width)
		working := goldenModel(t, width)
		working.state = stateStreaming
		// The same turn with turns behind it. What the session has spent is
		// no longer what this turn has spent, so the top rail says the
		// turn's and the rail below says the session's; on the panel above,
		// where the two are one figure, the top rail says neither
		// (docs/interface/surfaces.md#the-input-frame).
		behind := goldenModel(t, width)
		behind.state = stateStreaming
		behind.TotalTokensIn += 120_000
		behind.TotalTokensOut += 30_000
		return []golden.Panel{
			{Label: "state · idle", View: promptSurface(idle)},
			{Label: "state · working, the first turn of the session", View: promptSurface(working)},
			{Label: "state · working, with turns behind it", View: promptSurface(behind)},
		}
	})
}

// TestGolden_InputFrameLadders captures the input frame's foot row in the
// four states that write one: idle, working, waiting on the person (a
// child's approval is up and the draft still holds the keyboard) and gated
// (a card holds the keyboard). They share one ladder: a width that cannot
// hold the whole row drops whole rungs from the right, never a word cut
// against the corner, and the floor is the handover alone
// (docs/interface/surfaces.md#the-input-frame).
func TestGolden_InputFrameLadders(t *testing.T) {
	captureBoundedGolden(t, "input-frame-ladders", "the input frame's foot row in four states", goldenWidths, func(width int) []golden.Panel {
		idle := goldenModel(t, width)
		working := goldenModel(t, width)
		working.state = stateStreaming

		waiting := frameModel(t, width, 40)
		waiting.childAsks = []*subagent.Ask{subagent.NewAsk("researcher-1", subagent.AskCommand, "run make")}
		waiting.input.SetValue("keep going")

		// A one-answer question rides above the frame while it holds the
		// keyboard, so the frame is drawn and not live: the only gated state
		// whose foot row is on screen with a sentence still in the box.
		gm := questionModel(t, permission.ModeManual)
		resized, _ := gm.Update(tea.WindowSizeMsg{Width: width, Height: 40})
		gm = resized.(Model)
		gm.input.SetValue("the one that needs no new service")
		asked, _ := gm.Update(askCall(`{"question":"Should the migration be reversible?","shape":"confirm"}`))
		gated := handover(t, asked.(Model))
		if !gated.frameShowing() {
			t.Fatal("the gated frame should be drawn under the riding card")
		}
		return []golden.Panel{
			{Label: "state \u00b7 idle", View: promptSurface(idle)},
			{Label: "state \u00b7 working", View: promptSurface(working)},
			{Label: "state \u00b7 waiting on the person", View: promptSurface(waiting)},
			{Label: "state \u00b7 gated, a card holds the keyboard", View: promptSurface(gated)},
		}
	})
}

// TestGolden_ModeWord captures the frame in every permission mode, one panel
// each, because the mode segment is one field read before every keystroke and
// the thing to check is the five of them side by side: five distinct words,
// the mark in front of each carrying the class, and `auto` on no panel but
// auto's (docs/interface/surfaces.md#the-input-frame). The last panel is what
// the segment says instead while the classifier is deciding, which is the one
// state where the mode is not the answer.
func TestGolden_ModeWord(t *testing.T) {
	captureGolden(t, "mode-word", "the mode segment in every mode", goldenWidths, func(width int) []golden.Panel {
		var panels []golden.Panel
		for _, mode := range permission.DefaultCycle() {
			m := goldenModel(t, width)
			m.policy.mode = mode
			m.invalidateRenderCache()
			panels = append(panels, golden.Panel{Label: "mode · " + mode.String(), View: promptSurface(m)})
		}
		checking := goldenModel(t, width)
		checking.state = stateClassifying
		checking.invalidateRenderCache()
		return append(panels, golden.Panel{Label: "the classifier is deciding", View: promptSurface(checking)})
	})
}

// TestGolden_FlowPolicyChip captures the frame while a flow answers under a
// mode other than the session's: the person's word stays, and the flow's
// mark and word follow it after an arrow — a manual session under a backlog
// run's writing step, and an auto session under a grooming reading.
func TestGolden_FlowPolicyChip(t *testing.T) {
	captureGolden(t, "flow-policy-chip", "the mode segment while a flow holds a policy", goldenWidths, func(width int) []golden.Panel {
		building := goldenModel(t, width)
		building.policy.mode = permission.ModeManual
		st := run.Start(todo.Item{Slug: "cache-ttl", Profile: todo.BuiltinCode()}, "amber-lake", 1, run.Options{})
		st.Stage = run.StageImplement
		building.todo.runner.state = st
		building.invalidateRenderCache()
		reading := goldenModel(t, width)
		reading.policy.mode = permission.ModeAuto
		reading.todo.groomer.slug = "cache-ttl"
		reading.invalidateRenderCache()
		return []golden.Panel{
			{Label: "manual, under a run's implement step", View: promptSurface(building)},
			{Label: "auto, under a grooming reading", View: promptSurface(reading)},
		}
	})
}

// TestGolden_ModePicker captures the picker bare /permissions opens: one row
// per mode of the session's cycle, each with the one sentence that says what
// it will and will not stop for, focused on the mode the session is in. It is
// the surface where the names are chosen, and the rail's words are the same
// words.
func TestGolden_ModePicker(t *testing.T) {
	captureGolden(t, "mode-picker", "the permission-mode picker", goldenWidths, func(width int) []golden.Panel {
		open := func(mode permission.Mode) string {
			m := frameModel(t, width, 40)
			m.policy.mode = mode
			opened, _ := m.openModePick()
			return strings.Join(opened.(Model).pickerLines(), "\n")
		}
		return []golden.Panel{
			{Label: "the five, focused on the mode the session is in", View: open(permission.ModeManual)},
			{Label: "focused on read-only, the mode that is only a bound", View: open(permission.ModeReadOnly)},
		}
	})
}

// TestGolden_ModelPicker captures the /model picker's title, which names the
// rank that chose the current model in the words the text answer uses — the
// checkout's file included where it set the key — and names none once the
// session has been switched off the model it started on.
// See docs/capabilities/configuration.md#each-surface-can-have-a-model-of-its-own.
func TestGolden_ModelPicker(t *testing.T) {
	captureGolden(t, "model-picker", "the /model picker's title", goldenWidths, func(width int) []golden.Panel {
		open := func(current, by string) string {
			m := frameModel(t, width, 40)
			m.wiring.SwitchModel = func(string) {}
			m.picker.models.options = []string{"o3", "gpt-5"}
			m.defaults = Defaults{Started: "o3", StartedBy: by}
			m.modelName = current
			opened, _ := m.openModelPick()
			return strings.Join(opened.(Model).pickerLines(), "\n")
		}
		// A host that lists flows lets shift+tab aim the picker at one: the
		// title and the key row follow the target.
		aimed := func(steps int) string {
			m := frameModel(t, width, 40)
			m.wiring.SwitchModel = func(string) {}
			m.wiring.ModelFlows = func() []FlowTarget {
				return []FlowTarget{{Key: "behavior.classifier_model", Name: "classifier", Model: "gpt-5"}}
			}
			m.wiring.HoldFlow = func(string, string) {}
			m.picker.models.options = []string{"o3", "gpt-5"}
			m.modelName = "o3"
			opened, _ := m.openModelPick()
			m = opened.(Model)
			for range steps {
				m.stepModelTarget(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
			}
			return strings.Join(m.pickerLines(), "\n")
		}
		return []golden.Panel{
			{Label: "chosen by a key the checkout's file set", View: open("o3", "provider.code_model in .shhh/config.toml")},
			{Label: "chosen by the person's own key", View: open("o3", "provider.code_model")},
			{Label: "switched here, so chosen by no key", View: open("gpt-5", "provider.code_model")},
			{Label: "for the session, with flows to point at", View: aimed(0)},
			{Label: "for a flow, after shift+tab", View: aimed(1)},
		}
	})
}

// tallScreenHeight is the terminal the height fixture is taken on: tall
// enough that a bottom panel reading the terminal rather than its own
// content would be unmissable, and a round number so the panels can be
// counted against it by eye.
const tallScreenHeight = 52

// TestGolden_PromptFrameHeight captures what the frame costs the transcript
// in each of the five states a reader waits through with nothing typed —
// idle, thinking, streaming, running, and the turn resolved — and then the
// whole surface at a tall terminal in the state the complaint was filed from.
//
// The box rests on one row (minDraftRows), so the frame is four rows and the
// last panel's transcript reaches within four of the bottom. It used to open
// at three whatever was in it, and the two blank rows under the cursor are
// what this sheet is here to keep away: they were the same two rows on a
// 24-row terminal and on this one, they carried no character, and the
// transcript paid for them on every frame of every session
// (docs/interface/surfaces.md#the-input-frame).
func TestGolden_PromptFrameHeight(t *testing.T) {
	captureGolden(t, "prompt-frame-height", "the frame's height at rest", goldenWidths, func(width int) []golden.Panel {
		frame := func(mut func(*Model)) string {
			m := goldenModel(t, width)
			mut(&m)
			m.invalidateRenderCache()
			return promptSurface(m)
		}
		panels := []golden.Panel{
			// Idle is the session before its first turn, so the transcript
			// the other four carry is not there to resolve a status from.
			{Label: "idle · nothing has run", View: promptSurface(frameModel(t, width, tallScreenHeight))},
			{Label: "thinking · the model is reasoning before it acts", View: frame(func(m *Model) {
				m.state = stateStreaming
			})},
			{Label: "streaming · prose is arriving", View: frame(func(m *Model) {
				m.state = stateStreaming
				m.streaming = "Threading the sentinel through the loop"
			})},
			{Label: "running · a command is executing", View: frame(func(m *Model) {
				m.state = stateRunningCmd
			})},
			// The rail states the turn it resolved into rather than `idle`,
			// which is the state the complaint's screenshots were taken in:
			// the work is over, the reader is reading it, and the box is
			// still the only thing with nothing to say.
			{Label: "completed · the turn resolved", View: frame(func(m *Model) {
				m.turnCount = 1
				m.transcript[len(m.transcript)-1].turn = 1
			})},
		}
		// The whole surface, so the rows can be counted: at this height the
		// pane runs to within four rows of the bottom, and every row the box
		// does not take is a row of transcript.
		tall := frameModel(t, width, tallScreenHeight)
		tall.transcript = goldenTranscript()
		tall.state = stateRunningCmd
		tall.invalidateRenderCache()
		tall.syncViewport()
		tall.viewport.SetLines(tall.renderHistoryLines())
		tall.viewport.GotoBottom()
		return append(panels, golden.Panel{
			Label: "running · the whole surface on a " + strconv.Itoa(tallScreenHeight) + "-row terminal",
			View:  tall.View().Content,
		})
	})
}

// TestGolden_QuestionWaiting captures the frame with a question handed to the
// draft (question.go): the notice rail's count beside a steering count, the
// gutter saying the draft is answering rather than steering, and the bottom
// rail's two ways back to the card. The two counts are pinned side by side
// because at 60 columns they compete for the one rail, and because they are
// three different promises the reader has to be able to tell apart.
func TestGolden_QuestionWaiting(t *testing.T) {
	captureGolden(t, "question-waiting", "a question waiting behind the draft", goldenWidths, func(width int) []golden.Panel {
		build := func(steering int) string {
			m := frameModel(t, width, 40)
			m.wiring.Ask = true
			m.state = stateStreaming
			updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{{
				ID: "call_q", Name: ask.ToolName, Arguments: `{"question":"Which store should the cache use?","shape":"choose","options":[
					{"label":"SQLite","detail":"in the checkout already","recommended":true},
					{"label":"Postgres","detail":"one more service to run"}]}`,
			}}})
			next := updated.(Model)
			esc, _ := next.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
			next = esc.(Model)
			for i := 0; i < steering; i++ {
				next.steering = append(next.steering, steeringItem{text: "and keep the migration reversible", id: i + 1})
			}
			next.input.SetValue("the one that needs no new service")
			next.syncInputHeight()
			return promptSurface(next)
		}
		return []golden.Panel{
			{Label: "esc \u00b7 the rail counts the question and the draft answers it", View: build(0)},
			{Label: "beside a steer \u00b7 three promises, told apart", View: build(1)},
		}
	})
}

// TestGolden_GrownDraft captures the box grown around a multi-line draft
// (frame.go, syncInputHeight): one row per line up to the cap, with the
// transcript paying for the rows above it.
func TestGolden_GrownDraft(t *testing.T) {
	captureCursorGolden(t, "grown-draft", "the grown draft box", []int{80}, func(width int) (golden.Panel, *golden.Cursor) {
		m := goldenModel(t, width)
		m.input.SetValue("first the failing test\nthen the fix in loop.go\nthen the fixture\nthen make ci\nthen stop")
		m.syncInputHeight()
		view, cur := promptCapture(m)
		return golden.Panel{Label: "draft \u00b7 five lines", View: view}, cur
	})
}

// TestGolden_PressAgain captures the two-press windows and the quit question
// (cancel.go): the armed hint at every width — the wide layout says it on the
// bottom rail, the narrower ones on the notice rail, because the invariant
// that the surface says what a key will do cannot depend on the terminal
// being wide — and the inline confirm quitting over a live turn opens.
func TestGolden_PressAgain(t *testing.T) {
	captureGolden(t, "press-again", "the two-press windows", goldenWidths, func(width int) []golden.Panel {
		armed := func(kind armKind, key string, st state) string {
			m := goldenModel(t, width)
			m.state = st
			m.armed = armedPress{kind: kind, key: key, deadline: goldenNow.Add(time.Hour), seq: 1}
			return promptSurface(m)
		}
		confirm := func() string {
			m := goldenModel(t, width)
			m.state = stateStreaming
			mm, _ := m.openQuitConfirm()
			m = mm.(Model)
			return m.takeoverPanel(m.contentWidth())
		}
		idle := func() string { return promptSurface(goldenModel(t, width)) }
		drafted := func() string {
			m := goldenModel(t, width)
			m.input.SetValue("half a thought")
			return promptSurface(m)
		}
		working := func() string {
			m := goldenModel(t, width)
			m.state = stateStreaming
			return promptSurface(m)
		}
		return []golden.Panel{
			// The key is read from the register rather than written down:
			// the quit is one chord, and a literal here would go on
			// printing whatever it was written as.
			{Label: "idle · empty draft", View: idle()},
			{Label: "quit armed · idle, empty draft", View: armed(armQuit, quitChord(), stateInput)},
			{Label: "idle · with a draft", View: drafted()},
			{Label: "working · the first press stops the run", View: working()},
			{Label: "quit confirm · /quit over a live turn", View: confirm()},
		}
	})
}

// TestGolden_HistorySearch captures the reverse search stating itself under
// the draft (historysearch.go): the match in the box with the query and its
// count on the row below, the no-match reading, and the notice rail carrying
// the one-time keys-changed row a rebinding release ships with.
func TestGolden_HistorySearch(t *testing.T) {
	captureGolden(t, "history-search", "the input history search", goldenWidths, func(width int) []golden.Panel {
		search := func(query string) string {
			m := goldenModel(t, width)
			m.inputHistory = []string{"go test ./internal/agent/...", "go build ./..."}
			m.historyIdx = len(m.inputHistory)
			m.histSearch = &historySearch{query: query}
			m.placeHistoryMatch()
			return promptSurface(m)
		}
		notice := func() string {
			m := goldenModel(t, width).WithKeysNotice(KeysChangedNotice())
			return promptSurface(m)
		}
		return []golden.Panel{
			{Label: "search · a match in the box, the query on the row", View: search("bui")},
			{Label: "search · no match", View: search("zz")},
			{Label: "the keys-changed notice on the rail", View: notice()},
		}
	})
}

// TestGolden_DraftGrammar captures what the draft means before it is sent
// (bang.go, mention.go, followup.go): the gutter swapped for a bang draft,
// the file-mention menu under the box, and the queue listing a follow-up
// apart from steering — held after a cancel.
func TestGolden_DraftGrammar(t *testing.T) {
	captureGolden(t, "draft-grammar", "the draft grammar", []int{80}, func(width int) []golden.Panel {
		bang := func() string {
			m := goldenModel(t, width)
			m.input.SetValue("!go test ./internal/agent/...")
			return promptSurface(m)
		}
		mention := func() string {
			m := goldenModel(t, width)
			m.recentFiles = func() []project.RecentFile {
				return []project.RecentFile{
					{Path: "go.mod", Mod: goldenNow.Add(-30 * time.Second)},
					{Path: "internal/ui/chat/model.go", Mod: goldenNow.Add(-8*time.Minute - 30*time.Second)},
					{Path: "internal/ui/chat/modelutil.go", Mod: goldenNow.Add(-25*time.Minute - 30*time.Second)},
				}
			}
			m.input.SetValue("@mod")
			m.syncCompletions()
			return promptSurface(m)
		}
		queues := func(held bool) string {
			m := goldenModel(t, width)
			m.state = stateStreaming
			m.steering = []steeringItem{{text: "and check the parser", id: 1}}
			m.followUps = []steeringItem{{text: "then update the docs", id: 2}}
			m.followUpsHeld = held
			return promptSurface(m)
		}
		// A fold is the third thing a draft can hold that is not the words
		// somebody typed, so it belongs beside the bang and the mention: all
		// three are the box saying that what is in it means something other
		// than itself.
		folded := func() string {
			m := goldenModel(t, width)
			m.attachments = []attachment.Attachment{{
				Kind: attachment.Text, Handle: "Paste#1", Name: "paste-1.txt",
				Data: bytes.Repeat([]byte("round 26 reached, loop still running\n"), 214),
			}}
			m.input.SetValue("why does " + components.PasteToken("Paste#1", "214 lines") + " never stop")
			return promptSurface(m)
		}
		return []golden.Panel{
			{Label: "a bang draft · the gutter says it is a command", View: bang()},
			{Label: "the @ mention menu under the draft", View: mention()},
			{Label: "a paste folded into the sentence", View: folded()},
			{Label: "both queues listed apart", View: queues(false)},
			{Label: "the follow-up held after a cancel", View: queues(true)},
		}
	})
}

// TestGolden_KeyListPopup pins the key list as the card it opens as over the
// session (docs/interface/surfaces.md#the-key-list): open on the register's
// first group, filtered, moved to its last group, and in a terminal too short
// to show more than a handful of keys. Bounded at every width, because the
// card is laid out at the panel's width and a row past the edge would be
// written into the file it is checked against — and the words are under test
// too, since they are the register's own.
func TestGolden_KeyListPopup(t *testing.T) {
	captureBoundedGolden(t, "key-list-popup", "the key list over the session", goldenWidths, func(width int) []golden.Panel {
		open := func(height int) Model {
			m := frameModel(t, width, height)
			m.input.SetValue("why does the parser")
			mm, _ := m.openKeyPopup()
			return mm.(Model)
		}
		view := func(m Model) string { return strings.Join(m.keyPopupLines(), "\n") }
		filtered := open(40)
		for _, r := range "reading" {
			mm, _ := filtered.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
			filtered = mm.(Model)
		}
		scrolled := open(40)
		mm, _ := scrolled.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
		scrolled = mm.(Model)
		return []golden.Panel{
			{Label: "open over a half-written draft", View: view(open(40))},
			{Label: "filtered by a word", View: view(filtered)},
			{Label: "at the end, the last group in view", View: view(scrolled)},
			{Label: "a short terminal", View: view(open(20))},
		}
	})
}

// TestGolden_HelpChat pins the command list a conversation is given, beside
// the one a coding session is. The two are one rendering of one registry now,
// and the sheet is where a reader sees that the difference between them is
// what the session has wired and nothing else — a row for every command that
// can be typed here, and none for one that would answer that it is not part
// of this session.
//
// Every width, bounded, and drawn as the transcript draws it — the command
// column in body, the prose in the notice's grey — so the sheet's colour is
// under test as well as its words.
func TestGolden_HelpChat(t *testing.T) {
	captureBoundedGolden(t, "help-chat", "the /help command list in each session", goldenWidths, func(width int) []golden.Panel {
		root := t.TempDir()
		if err := os.MkdirAll(todo.Dir(root), 0o755); err != nil {
			t.Fatal(err)
		}
		backlog := Todos{Profile: todo.BuiltinCode(), Root: root,
			Manage: func([]string) string { return "" },
			Detail: func(*todo.Store, todo.Item) string { return "" }}
		build := func(m Model, open bool) string {
			m.todo.wiring = backlog
			m.loadTodos()
			m.wiring.Notebook = notebook.New(nil)
			m.bindNotebook()
			return m.systemRow(entry{kind: entrySystem, help: helpSheet{m.helpSheetAt(open)[0]}}, width)
		}
		return []golden.Panel{
			{Label: "a conversation", View: build(frameModelWith(t, width, 40, Wiring{Conversation: true}), false)},
			{Label: "a coding session", View: build(frameModel(t, width, 40), false)},
			{Label: "a coding session · /help all, the rest opened", View: build(frameModel(t, width, 40), true)},
		}
	})
}

// TestGolden_StagedRail captures the frame with something waiting to ride
// : the chips between the notices and the box they will leave
// with, at every width, so the rail's own ladder and its place in the stack
// are on one sheet.
//
// A staged paste is on the sheet because it is the chip that has to carry the
// most on its own: it has no name anybody chose and no file behind it, so the
// height beside the size is what tells the reader which log they are about to
// send.
//
// The last panel is the pair that matters — a notice above the chips —
// because "the staged rail sits under anything transient the session is
// saying" is a claim a reader checks by looking at both rows at once.
func TestGolden_StagedRail(t *testing.T) {
	png := make([]byte, 412<<10)
	pdf := make([]byte, 1126<<10)
	md := bytes.Repeat([]byte("a note about the parser\n"), 84)
	paste := bytes.Repeat([]byte("goroutine 1 [running]:\n"), 178)
	captureGolden(t, "staged-rail", "the frame's staged rail", goldenWidths, func(width int) []golden.Panel {
		frame := func(mut func(*Model)) string {
			m := goldenModel(t, width)
			m.attachments = []attachment.Attachment{
				{Kind: attachment.Image, Handle: "Image#1", Name: "shot.png", Data: png},
			}
			mut(&m)
			return promptSurface(m)
		}
		return []golden.Panel{
			{Label: "one screenshot waiting", View: frame(func(m *Model) {})},
			{Label: "two screenshots with one name · the handle tells them apart", View: frame(func(m *Model) {
				m.attachments = []attachment.Attachment{
					{Kind: attachment.Image, Handle: "Image#1", Name: "clipboard.png", Data: png},
					{Kind: attachment.Image, Handle: "Image#2", Name: "clipboard.png", Data: png[:380<<10]},
				}
			})},
			{Label: "one of each kind · only the text has lines to count", View: frame(func(m *Model) {
				m.attachments = append(m.attachments,
					attachment.Attachment{Kind: attachment.Text, Handle: "File#1", Name: "notes.md", Data: md},
					attachment.Attachment{Kind: attachment.Document, Handle: "File#2", Name: "spec.pdf", Data: pdf})
			})},
			{Label: "a staged paste · the height is what names it", View: frame(func(m *Model) {
				m.attachments = []attachment.Attachment{
					{Kind: attachment.Text, Handle: "Paste#1", Name: "paste-1.txt", Data: paste},
				}
			})},
			{Label: "a notice above it · transient first, then what rides", View: frame(func(m *Model) {
				m.steering = []steeringItem{{text: "and check the parser", id: 1}}
			})},
			{Label: "reading mode on the strip · the cursor on the second of three chips, the strip's keys under it", View: func() string {
				m := goldenModel(t, width)
				m.attachments = []attachment.Attachment{
					{Kind: attachment.Image, Handle: "Image#1", Name: "clipboard.png", Data: png},
					{Kind: attachment.Image, Handle: "Image#2", Name: "clipboard.png", Data: png[:380<<10]},
					{Kind: attachment.Text, Handle: "File#1", Name: "notes.md", Data: md},
				}
				next, _ := m.enterFocusMode()
				rm := next.(Model)
				rm = pressOn(t, rm, key('j'))
				rm = pressOn(t, rm, arrow(false))
				if !rm.atStrip() || rm.pickedChip() != 1 {
					t.Fatalf("the cursor is not on the second chip (strip %v, chip %d)", rm.atStrip(), rm.pickedChip())
				}
				return dividerStyle(rm.contentWidth()) + "\n" + rm.panelView()
			}()},
			{Label: "the card a chip opened · [d] delete on its hint row, and back is to the strip", View: func() string {
				m := stageImage(t, goldenModel(t, width), "shot.png")
				next, _ := m.enterFocusMode()
				rm := pressOn(t, next.(Model), key('j'))
				rm = pressOn(t, rm, tea.KeyPressMsg{Code: tea.KeyEnter})
				if rm.state != statePreview || rm.preview == nil {
					t.Fatalf("enter on the chip did not open the card (state %d)", rm.state)
				}
				rm.preview.SetSize(rm.paneWidth(), 10)
				return rm.preview.View(rm.paneWidth()) + "\n" + paneTones().Join(rm.renderPreviewHint())
			}()},
		}
	})
}

// TestGolden_PasteToken captures the fold a staged paste leaves in the
// sentence: the token in the draft with what it will cost on the vitals rail
// and the key that opens it on the bottom one, the paste opened under
// reading's labelled rail, and the row the send leaves in the transcript —
// collapsed, and opened onto its bounded body.
//
// Four widths, because the two rails are where the fold is accounted for and
// both shed fields: at 60 the cost clause is what the vitals give up and the
// open key is what the hints give up, and the criterion is that the token
// itself never goes — a sentence that lost its fold would be a message
// carrying two hundred lines it no longer mentions.
func TestGolden_PasteToken(t *testing.T) {
	// A test log of the artboard's own height, and long enough a line that
	// the estimate on the vitals rail lands where the artboard puts it: what
	// the criterion is about is a paste that costs more than the sentence
	// around it, and a fixture of short lines would price at a fraction of
	// one and make the clause look cheap.
	log := []byte("=== RUN   TestRoundLimit\n" +
		strings.Repeat("    loop_test.go:44: round 26 reached after 2.1s, loop still running "+
			"with 3 goroutines parked on the same channel\n", 209) +
		"--- FAIL: TestRoundLimit (2.11s)\nFAIL\nFAIL\tshhh/internal/agent\t2.184s\nexit status 1\n")
	pasted := attachment.Attachment{Kind: attachment.Text, Handle: "Paste#1", Name: "paste-1.txt", Data: log}
	fold, ok := pasteOf(pasted)
	if !ok {
		t.Fatal("the fixture's paste does not read as one")
	}
	// A screenshot pasted beside it, which leaves a fold of its own: the
	// sentence points at both, and the row keeps both after the send.
	shot := fixedPNG(t, image.NewNRGBA(image.Rect(0, 0, 1440, 900)), 40<<10)
	picture := attachment.Attachment{Kind: attachment.Image, Handle: "Image#1",
		Name: "clipboard.png", MediaType: "image/png", Data: shot}
	pictured, ok := pasteOf(picture)
	if !ok || pictured.token != "⟨Image#1 · 1440×900⟩" {
		t.Fatalf("the fixture's picture folds as %q", pictured.token)
	}
	sentence := "this test log says the loop never stops — " + fold.token + " — and " +
		pictured.token + " is the screen it hangs on; fix the exit condition"
	carried := []attachment.Attachment{pasted, picture}
	staged := func(t *testing.T, width int) Model {
		m := goldenModel(t, width)
		m.attachments = carried
		m.input.SetValue(sentence)
		return m
	}
	captureGolden(t, "paste-token", "the paste fold", goldenWidths, func(width int) []golden.Panel {
		sent := func(open bool) string {
			m := goldenModel(t, width)
			m.transcript = m.sentEntries(sentence, carried)
			// The paste's row is the one that opens in place.
			m.transcript[1].expanded = open
			m.invalidateRenderCache()
			return m.renderHistory()
		}
		reader := func() string {
			m := staged(t, width)
			opened, _ := m.openPreview(m.attachments[0])
			return strings.Join(opened.(Model).pasteReaderLines(width, 12), "\n")
		}
		// ↑ on the sent row, through the key itself: the fold comes back
		// staged from the row's own bytes, so the rails price it exactly as
		// they did before the send
		// (recall.go).
		recalled := func() string {
			m := goldenModel(t, width)
			m.transcript = m.sentEntries(sentence, carried)
			m.recordInput(sentence)
			m.invalidateRenderCache()
			back, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
			return promptSurface(back.(Model))
		}
		// The same ↑ on a session reopened from storage: the row is rebuilt
		// from the saved message, whose attachment carried the log, so the
		// fold comes back staged exactly as it does in the sitting that sent
		// it (newsession.go).
		reopened := func() string {
			m := goldenModel(t, width)
			m.loadConversation([]llm.Message{
				{Role: llm.RoleSystem, Content: "sys"},
				{Role: llm.RoleUser, Content: sentence, Attachments: carried},
			})
			m.invalidateRenderCache()
			back, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
			return promptSurface(back.(Model))
		}
		return []golden.Panel{
			{Label: "the fold in the draft · priced on the vitals, opened from the hints", View: promptSurface(staged(t, width))},
			{Label: "opened · reading's rail says how far through it you are", View: reader()},
			{Label: "sent · the transcript keeps the fold, not the flood", View: sent(false)},
			{Label: "opened in the transcript · bounded, and the bound counts", View: sent(true)},
			{Label: "recalled · the fold is a paste again, not five words about one", View: recalled()},
			{Label: "recalled after a reopen · the saved log is staged the same way", View: reopened()},
		}
	})
}

// TestGolden_TurnStatus captures the frame's activity slot while a turn runs
// : the phases in place on the top rail, and the summary the line
// resolves into when the turn ends. The slot is whatever the identity leaves
// of the rail, so the narrow captures are where the turn-status drop order
// shows.
func TestGolden_TurnStatus(t *testing.T) {
	captureGolden(t, "turn-status", "running turn status", goldenWidths, func(width int) []golden.Panel {
		frame := func(mut func(*Model)) string {
			m := goldenModel(t, width)
			m.turnCount = 1
			// A turn 64.5 seconds old by the held clock: the ticking field is
			// drawn from the fixture, not from how long the capture took.
			m.turnStarted = goldenNow.Add(-64500 * time.Millisecond)
			m.state = stateStreaming
			mut(&m)
			return promptSurface(m)
		}
		// A request gone out, with what it has heard back, on the held clock.
		heard := func(asked, last time.Duration, events, reasoning int) func(*Model) {
			return func(m *Model) {
				m.timing.request = requestHeard{asked: goldenNow.Add(-asked), events: events, reasoning: reasoning}
				if events > 0 {
					m.timing.request.last = goldenNow.Add(-last)
				}
			}
		}
		return []golden.Panel{
			// A request the clock is not timing states no figure of its
			// own, and still never claims the model is thinking.
			{Label: "phase · waiting, the request untimed", View: frame(func(m *Model) {})},
			{Label: "waiting · nothing arrived", View: frame(heard(14*time.Second, 0, 0, 0))},
			{Label: "waiting · keepalives only", View: frame(heard(48*time.Second, 3*time.Second, 3, 0))},
			{Label: "thinking · reasoning arriving", View: frame(heard(48*time.Second, 400*time.Millisecond, 38, 38))},
			{Label: "waiting · a retry coming", View: frame(heard(108*time.Second, 0, 0, 0))},
			// The command is not on the rail: what a running turn puts there
			// is the phase and the turn's own clock, and the command itself
			// is the feed's row (live-command.*).
			{Label: "phase · acting", View: frame(func(m *Model) {
				m.state = stateRunningCmd
				m.runningCommand = "go test ./internal/agent/..."
			})},
			{Label: "phase · streaming", View: frame(func(m *Model) {
				m.streaming = "The round limit is enforced in the loop, not in the tool."
			})},
			// The sweep in situ, mid-pass. The entrance is not
			// capturable here — it is read off the turn's own age, and this
			// fixture's turn is a minute old so its elapsed does not depend
			// on the clock — so the components catalog captures that half.
			{Label: "phase · waiting, mid-sweep", View: frame(func(m *Model) {
				m.spinFrame = 8
			})},
			// One frame of a round's report arriving. The climb is the vitals
			// rail's alone — the top rail states what the turn is doing and
			// not what it is spending (turnstatus.go) — and it prints every
			// digit while the turn is still spending them.
			{Label: "counts · mid-climb", View: frame(func(m *Model) {
				m.easeCounts()
				// The round's report, folded in by hand so the capture is of
				// the climb and not of the context meter moving beside it.
				m.vitals.current.In += 8000
				m.vitals.current.Out += 2000
				m.TotalTokensIn += 8000
				m.TotalTokensOut += 2000
				m.spinFrame++
				m.easeCounts()
			})},
			{Label: "resolved · the summary it becomes", View: frame(func(m *Model) {
				m.state = stateInput
				m.transcript = append(m.transcript, entry{kind: entryTurnClose, turn: 1,
					close: &components.TurnClose{State: components.TurnDone,
						Tools: 18, Elapsed: "1m 04s", Spend: "$0.14"}})
			})},
			// The two halves of a hold. Neither is a phase — the first is
			// still in one and the second is in none — so both take the slot
			// whole, in the chip a waiting decision wears (hold.go).
			{Label: "held · asked, the round still running", View: frame(func(m *Model) {
				m.holdAsked = true
			})},
			{Label: "held · parked at the boundary", View: frame(func(m *Model) {
				m.state = stateInput
				m.turnOpen = true
				m.hold = &turnHold{turn: 1, rounds: 12}
			})},
		}
	})
}

// TestGolden_TurnStatusStilled captures the same slot with motion stilled
// (docs/interface/principles.md#motion-can-be-stilled): the spinner is the
// state table's working mark with the phase's own word beside it, and the
// frame the sweep would be mid-pass on reads the same as any other.
func TestGolden_TurnStatusStilled(t *testing.T) {
	components.SetStill(true)
	t.Cleanup(func() { components.SetStill(false) })
	captureGolden(t, "turn-status-stilled", "running turn status, motion stilled", goldenWidths, func(width int) []golden.Panel {
		frame := func(mut func(*Model)) string {
			m := goldenModel(t, width)
			m.turnCount = 1
			m.turnStarted = goldenNow.Add(-64500 * time.Millisecond)
			m.state = stateStreaming
			mut(&m)
			return promptSurface(m)
		}
		return []golden.Panel{
			{Label: "phase · waiting", View: frame(func(m *Model) {})},
			{Label: "phase · waiting, a frame the sweep would be mid-pass on", View: frame(func(m *Model) {
				m.spinFrame = 8
			})},
			{Label: "phase · thinking", View: frame(func(m *Model) {
				m.timing.request = requestHeard{asked: goldenNow.Add(-48 * time.Second), last: goldenNow.Add(-400 * time.Millisecond), events: 38, reasoning: 38}
			})},
			{Label: "phase · acting", View: frame(func(m *Model) {
				m.state = stateRunningCmd
				m.runningCommand = "go test ./internal/agent/..."
			})},
			{Label: "phase · streaming", View: frame(func(m *Model) {
				m.streaming = "The round limit is enforced in the loop, not in the tool."
			})},
		}
	})
}

// TestGolden_LiveCommand captures the two surfaces a long command in flight
// occupies, at the widths the grid is measured at: the feed's own row — the
// command, the outcome, the ticking clock that belongs to it and the last
// line it printed — and the frame under it, which states the phase and the
// turn's clock and repeats none of it
// (docs/interface/surfaces.md#the-input-frame).
//
// The command is longer than any of the four widths on purpose. The rail used
// to carry a copy of it in a slot a hand wide, cut mid-word; what bounds it
// now is the activity row's own grammar, which clips the one field that grows
// and leaves the outcome and the duration standing.
func TestGolden_LiveCommand(t *testing.T) {
	captureBoundedGolden(t, "live-command", "a long command running in the feed", goldenWidths, func(width int) []golden.Panel {
		m := frameModel(t, width, 40)
		m.turnCount = 1
		// Both clocks are stated against the held one, so each ticking
		// field is drawn from the fixture, not from how long the capture took.
		m.turnStarted = goldenNow.Add(-64500 * time.Millisecond)
		m.state = stateRunningCmd
		m.runningCommand = "go test ./internal/agent/... ./internal/ui/chat/... -run TestRoundLimitPause -count=1 -timeout 120s"
		m.runStart = goldenNow.Add(-42500 * time.Millisecond)
		m.runTail = &commandTail{}
		m.runTail.Set("--- FAIL: TestRoundLimitPause/the ceiling holds the turn open (0.42s)")
		m.invalidateRenderCache()
		return []golden.Panel{
			{Label: "feed · the command, its outcome, its clock and its last line out", View: m.liveTail(width)},
			{Label: "frame · the phase and the turn's clock, and no second copy", View: promptSurface(m)},
		}
	})
}

// Every surface the golden suite asked for now has a capture. Review mode and
// the fan-out block are captured beside the
// component catalog (review-mode.*, fanout-block.*), which is why the
// placeholder that used to stand here for them is gone.

// promptSurface is the bottom panel the product shows: the frame where it
// fits, and the plain input row where it does not (Model.View's
// frameShowing branch).
func promptSurface(m Model) string {
	if m.frameShowing() {
		return m.renderPromptFrame()
	}
	// The frameless layout is the draft panel rather than the field alone:
	// what stands in for the box is the prompt glyph in front of it
	// (paint.go), and a capture of the field on its own would not show it.
	return m.draftPanel()
}

// promptCapture is promptSurface with the cursor the surface placed inside
// it, in the render's own cells.
func promptCapture(m Model) (string, *golden.Cursor) {
	if !m.frameShowing() {
		// The bare input is its own render, and the only thing in front of
		// it is the prompt glyph the frameless layout draws.
		cur := m.input.Cursor()
		if cur != nil {
			at := *cur
			at.X += lipgloss.Width(m.plainPrompt())
			cur = &at
		}
		return m.draftPanel(), goldenCursor(cur)
	}
	var cur cursorSink
	view := m.renderPromptFrameWith(&cur)
	return view, goldenCursor(cur.at)
}

func goldenCursor(cur *tea.Cursor) *golden.Cursor {
	if cur == nil {
		return nil
	}
	return &golden.Cursor{X: cur.X, Y: cur.Y}
}

// widthsCoverEveryFrameLayout guards the fixture itself: the capture is only
// "all four layout modes" if the widths it uses actually reach all four.
func TestGolden_PromptFrameWidthsCoverEveryLayout(t *testing.T) {
	seen := map[frameLayout]int{}
	for _, width := range frameWidths {
		m := frameModel(t, width, 40)
		seen[m.frameLayout()] = width
	}
	for _, want := range []frameLayout{framePlain, frameNarrow, frameCompact, frameWide} {
		if _, ok := seen[want]; !ok {
			t.Fatalf("the golden widths never produce layout %d; the capture claims four modes it does not have", want)
		}
	}
}

// TestGolden_HeaderRow captures the title row with the session's constants
// after the title, at each width: what it sheds as the terminal narrows is
// read from the right, and the model outlasts the rest
// (docs/interface/surfaces.md#the-input-frame).
func TestGolden_HeaderRow(t *testing.T) {
	captureGolden(t, "header-row", "the header's constants", goldenWidths, func(width int) []golden.Panel {
		header := func(info *StartInfo, effort llmeffort.Level) string {
			m := frameModel(t, width, 40)
			m.wiring.Prices, m.modelName = nil, "claude-sonnet-4-5"
			m.effort, m.wiring.SwitchEffort = effort, func(llmeffort.Level) {}
			if info != nil {
				m.start = new(*info)
			}
			return m.headerRow(width - 2*horizontalPadding)
		}
		coding := startFixture()
		outside := startFixture()
		outside.Project.Repo, outside.Project.Branch = false, ""
		return []golden.Panel{
			{Label: "a coding session · directory, branch, model, level", View: header(&coding, llmeffort.Medium)},
			{Label: "outside a repository, asking for no reasoning", View: header(&outside, llmeffort.Off)},
			{Label: "a host with no survey of the checkout", View: header(nil, llmeffort.High)},
			{Label: "a conversation · directory, branch, model, level", View: frameModelWith(t, width, 40, Wiring{
				ModelName:    "claude-sonnet-4-5",
				Effort:       llmeffort.High,
				SwitchEffort: func(llmeffort.Level) {},
				Conversation: true,
				Checkout:     new(coding.Project),
			}).
				headerRow(width - 2*horizontalPadding)},
		}
	})
}

// TestGolden_StartScreen captures the first-contact screen as the host
// assembles it: the survey's facts, the gate in effect, and the
// three offers a dirty Go checkout with a session to pick up produces —
// against the same screen in a clean checkout with nothing saved and no gate,
// which is the other end of what the survey can find.
func TestGolden_StartScreen(t *testing.T) {
	captureGolden(t, "start-screen", "first-contact screen", goldenWidths, func(width int) []golden.Panel {
		build := func(mut func(*StartInfo)) string {
			info := startFixture()
			mut(&info)
			m := frameModel(t, width, 40)
			m.start = new(info)
			return m.renderHistory()
		}
		typed := func() string {
			m := frameModel(t, width, 40)
			m.start = new(startFixture())
			m.input.SetValue("why is the round limit off by one")
			return m.renderHistory()
		}
		return []golden.Panel{
			{Label: "first contact · a dirty checkout with a session to pick up", View: build(func(i *StartInfo) {})},
			{Label: "the pointer on the offer that costs an approval", View: func() string {
				m := frameModel(t, width, 40)
				m.start = new(startFixture())
				m.startFocus = 2
				return m.renderHistory()
			}()},
			{Label: "clean tree · nothing saved, no gate, no project context", View: build(func(i *StartInfo) {
				i.Project.Dirty = 0
				i.Project.ContextFiles = nil
				i.Gate = StartGate{Path: ".shhh/quality.json"}
				i.Recent = StartRecent{}
			})},
			{Label: "outside a repository · the package count is a floor", View: build(func(i *StartInfo) {
				i.Project.Repo, i.Project.Branch, i.Project.Dirty = false, "", 0
				i.Project.Partial = true
			})},
			{Label: "nothing read · the third offer writes the file that would be", View: func() string {
				// The offer is only made where nothing was read, so the
				// context line and the row agree: this is the one screen
				// where "nothing read" is actionable.
				info := startFixture()
				info.Project.ContextFiles = nil
				m := frameModel(t, width, 40)
				m.start = new(info)
				m.scaffold = Scaffold{Offer: true, Paths: scaffoldFixturePaths(),
					Write: func() (string, error) { return project.ContextFile, nil }}
				return m.renderHistory()
			}()},
			{Label: "somebody else is in this checkout too", View: build(func(i *StartInfo) {
				i.Project.Sibling = startSibling
			})},
			{Label: "a checkout nobody has answered for · what it is holding back", View: build(func(i *StartInfo) {
				// The gate is one of the withheld kinds, so nothing loaded
				// it and the offer that costs an approval falls back to the
				// toolchain's own tests, exactly as it does with no gate.
				i.Gate = StartGate{Path: ".shhh/quality.json"}
				i.Trust = Trust{Withheld: []string{"skills", "agent profiles", "quality suites"}, Servers: "language servers (gopls)"}
			})},
			{Label: "a checkout that declares nothing, with a language server on the machine · /trust records the answer", View: build(func(i *StartInfo) {
				i.Trust = Trust{Servers: "language servers (gopls)"}
			})},
			{Label: "a trusted checkout whose settings and hooks changed since the answer · held until accepted", View: build(func(i *StartInfo) {
				i.Gate = StartGate{Path: ".shhh/quality.json"}
				i.Trust = Trust{Withheld: []string{"quality suites", "hooks", "settings"},
					Changed: []string{".shhh/hooks.json", ".shhh/config.toml"}}
			})},
			{Label: "the review at the door was not accepted · what it said stays under the trust row", View: build(func(i *StartInfo) {
				i.Trust = Trust{Withheld: []string{"quality suites"}, Changed: []string{".shhh/quality.json"},
					Review: components.StartNote{Label: "review", Value: "not accepted", Detail: "the checkout changed while you were reading"}}
			})},
			{Label: "a checkout trusted before changes were tracked · held until accepted once", View: build(func(i *StartInfo) {
				i.Trust = Trust{Withheld: []string{"quality suites"}, Unrecorded: true,
					Changed: []string{".shhh/quality.json"}}
			})},
			{Label: "trusted · one kind not loaded", View: build(func(i *StartInfo) {
				i.Trust = Trust{Granted: true, Refusals: []trust.Refusal{{Kind: trust.KindSkills, Path: ".shhh/skills/x",
					Why: ".shhh/skills/x is a link to /etc, outside what trust covers"}}}
			})},
			{Label: "the checkout brought its own settings and its own wordings", View: build(func(i *StartInfo) {
				i.Project.ConfigFile = ".shhh/config.toml"
				i.Wordings = []string{"steer", "todo_standards", "todo_review"}
			})},
			{Label: "the checkout's settings named a key that is not read", View: build(func(i *StartInfo) {
				i.Project.ConfigFile = ".shhh/config.toml"
				i.NotRead = []NotReadKey{{Key: "web.allow_hosts", Reason: "x"}}
			})},
			{Label: "typing dismissed the list · the facts stay", View: typed()},
			{Label: "the machine's first session · three keys above the key row", View: func() string {
				m := frameModel(t, width, 40)
				m.start = new(startFixture())
				m = m.WithFirstRun()
				return m.renderHistory()
			}()},
			{Label: "typing on the first session · the three keys stay", View: func() string {
				m := frameModel(t, width, 40)
				m.start = new(startFixture())
				m = m.WithFirstRun()
				m.input.SetValue("why is the round limit off by one")
				return m.renderHistory()
			}()},
		}
	})
}

// TestGolden_StartProfile captures the screen of a project whose backlog is
// not a checkout of code's. The profile decides what an item is called, which
// fields it carries and which steps a run takes, so it is named beside the
// root and says where it was read from — a session working under one the
// reader did not choose would draw a backlog they cannot account for.
//
// It is a capture of its own rather than a panel on the first-contact one
// because the ordinary project says nothing here, and the screen that says
// nothing is the one the other capture is about.
func TestGolden_StartProfile(t *testing.T) {
	captureGolden(t, "start-profile", "the start screen naming the backlog profile", goldenWidths, func(width int) []golden.Panel {
		build := func(profile StartProfile) string {
			info := startFixture()
			info.Profile = profile
			m := frameModel(t, width, 40)
			m.start = new(info)
			return m.renderHistory()
		}
		return []golden.Panel{
			{Label: "the checkout carries its own profile", View: build(StartProfile{
				Name: "research", From: project.TodoProfileDir + "/"})},
			{Label: "a profile of the reader's own, by name", View: build(StartProfile{
				Name: "ops", From: "~/.config/shhh/todo/ops/"})},
			{Label: "one of the profiles shhh ships", View: build(StartProfile{
				Name: "notes", From: "built in"})},
		}
	})
}

// TestGolden_ScaffoldCard captures the card the scaffold offer opens: every
// path it would create before it asks, and the two ways of not writing that
// differ in what they leave behind.
//
// It captures the panel rather than the card, because the panel is what the
// bound is applied to — a card whose decision run is cut off the bottom of
// it is not a decision, and rendering the card alone would not show that.
func TestGolden_ScaffoldCard(t *testing.T) {
	captureGolden(t, "scaffold-card", "the scaffolding card in the panel", goldenWidths, func(width int) []golden.Panel {
		m := frameModel(t, width, 40)
		m.scaffold = Scaffold{
			Offer: true, Paths: scaffoldFixturePaths(),
			Write: func() (string, error) { return project.ContextFile, nil },
		}
		next, _ := m.scaffoldCommand()
		return []golden.Panel{
			{Label: "nothing written yet", View: next.(Model).panelView()},
		}
	})
}

// TestGolden_ToolchainSetup captures what a checkout's toolchain declaration
// adds: the start screen's line naming the declared tools the PATH lacks and
// the offer that replaces the check run, and the card that offer opens —
// under a mechanism holding the declaration's hosts, and where nothing
// contains the install, which draws the chip a command card would.
func TestGolden_ToolchainSetup(t *testing.T) {
	captureGolden(t, "toolchain-setup", "the toolchain line and its card", goldenWidths, func(width int) []golden.Panel {
		var ran []string
		build := func(mechanism string) Model {
			c := Containment{Status: "contained", Mechanism: mechanism, Profile: "workspace", Network: true, Toolchain: toolchainFixture(&ran)}
			if mechanism == "" {
				c.Status, c.Profile = "unconfined — bwrap not found", ""
				c.Toolchain.Hosts = nil
			}
			return frameModelWith(t, width, 40, Wiring{
				Start:       new(startFixture()),
				Containment: c,
			})
		}
		card := func(mechanism string) string {
			next, _ := build(mechanism).setupCommand()
			return next.(Model).panelView()
		}
		start := build("bwrap")
		return []golden.Panel{
			{Label: "the start screen · two declared tools not on PATH", View: start.renderHistory()},
			{Label: "the card · contained, the declaration's hosts held", View: card("bwrap")},
			{Label: "the card · nothing contains it", View: card("")},
		}
	})
}

// TestGolden_ToolchainDraft captures the offer to draft this checkout's
// toolchain declaration in the start screen's read-only slot, and the card a
// drafting lands on: a new file, shown whole, each install line with what it
// provides; the same in a checkout nobody has trusted, which names the
// command that lets the file load; and a review, which is the diff against
// the file as it stands and each change with its reason.
func TestGolden_ToolchainDraft(t *testing.T) {
	captureGolden(t, "toolchain-draft", "the toolchain draft offer and its card", goldenWidths, func(width int) []golden.Panel {
		var r draftRecorder
		review := draftedDeclaration()
		review.Previous = []byte("check = [\"golangci-lint\"]\n")
		review.Changes = []ToolchainChange{{Change: "install golangci-lint at v2.5.0", Reason: "the Makefile's lint target runs it"}}
		untrusted := r.toolchain(draftedDeclaration())
		untrusted.Untrusted = true
		existing := r.toolchain(review)
		existing.Exists = true
		card := func(tc Toolchain) string { return declarationCard(t, width, tc, startFixture()).panelView() }
		start := declarationModel(t, width, r.toolchain(draftedDeclaration()), startFixture())
		return []golden.Panel{
			{Label: "the start screen · the draft in the read-only slot", View: start.renderHistory()},
			{Label: "the card · a new file", View: card(r.toolchain(draftedDeclaration()))},
			{Label: "the card · an untrusted checkout", View: card(untrusted)},
			{Label: "the card · a review", View: card(existing)},
		}
	})
}

// TestGolden_ProviderFailures captures the session's own mapping from a
// classified failure to a row: which class earns ⚠ and which
// earns ✗, what each says in its outcome, and which keys the session can
// honour for it. The component sheet in internal/ui/components captures the
// row; this captures the decisions the session makes about one.
func TestGolden_ProviderFailures(t *testing.T) {
	captureGolden(t, "provider-failures", "provider failures in a session", goldenWidths, func(width int) []golden.Panel {
		// Each is the failure the session's last turn ended on, which is what
		// a failure row is when it lands: the handover reaches it with
		// nothing selected, and its retry and provider switch are labelled as
		// the last failure's (docs/interface/surfaces.md#the-recovery-row).
		buildAs := func(f *failure.Failure, outcome components.TurnState) string {
			m := frameModel(t, width, 40)
			m.modelName = "gpt-4o"
			m.providerName = "openai"
			m.wiring.ReplaceKey = func(string) error { return nil }
			m.wiring.SwitchProvider = func(string) error { return nil }
			m.turnOutcome = outcome
			m.transcript = []entry{
				{kind: entryUser, text: "rename the round-limit sentinel"},
				{kind: entryFailure, fail: f, duration: 340 * time.Millisecond},
			}
			m.invalidateRenderCache()
			return m.renderHistory()
		}
		build := func(f *failure.Failure) string { return buildAs(f, components.TurnFailed) }
		return []golden.Panel{
			{Label: "auth · the key it sent is named, and a new one can be entered", View: build(&failure.Failure{
				Class: failure.ClassAuth, Status: 401, Provider: "openai",
				Message: "Incorrect API key provided", KeyEnv: "SHHH_API_KEY or OPENAI_API_KEY", KeyTail: "4f9c",
			})},
			{Label: "rate limit · a stall, with the wait the provider named", View: build(&failure.Failure{
				Class: failure.ClassRateLimit, Status: 429, Provider: "openai",
				Message: "Rate limit reached for gpt-4o. Please try again in 38s.", RetryAfter: 38 * time.Second,
			})},
			{Label: "context length · the only class with a remedy of its own", View: build(&failure.Failure{
				Class: failure.ClassContextLength, Status: 400, Provider: "openai",
				Message: "This model's maximum context length is 128000 tokens",
			})},
			{Label: "unclassified · the message is the whole point of the row", View: build(&failure.Failure{
				Class: failure.ClassUnclassified, Status: 400, Provider: "openai",
				Message: "Unknown parameter: 'reasoning.effort'",
			})},
			{Label: "a failure the session has moved past · every key grey until selected", View: buildAs(&failure.Failure{
				Class: failure.ClassUnclassified, Status: 400, Provider: "openai",
				Message: "Unknown parameter: 'reasoning.effort'",
			}, components.TurnDone)},
		}
	})
}

// TestGolden_DeclinedReply captures a reply the provider declined after some
// of it had streamed: the words stay as a cut row, the card says the provider
// declined, and nothing offers to continue what was cut.
func TestGolden_DeclinedReply(t *testing.T) {
	captureGolden(t, "declined-reply", "a reply the provider declined after partial text", goldenWidths, func(width int) []golden.Panel {
		m := frameModel(t, width, 40)
		m.modelName = "gpt-4o"
		m.providerName = "openai"
		m.wiring.SwitchProvider = func(string) error { return nil }
		m.turnOutcome = components.TurnFailed
		f := &failure.Failure{Class: failure.ClassDeclined, Provider: "openai", Message: "the response was filtered"}
		text := "Here is how the sentinel threads through runRound:\nfirst the cap is read, then"
		m.transcript = []entry{
			{kind: entryUser, text: "rename the round-limit sentinel"},
			{kind: entryStreamDrop, duration: 340 * time.Millisecond, resume: &streamResume{
				text: text, tokens: 21, spent: true, declined: true,
			}},
			{kind: entryFailure, fail: f, duration: 340 * time.Millisecond},
		}
		m.invalidateRenderCache()
		return []golden.Panel{{Label: "declined · the cut words, then the card with no continue", View: m.renderHistory()}}
	})
}

// TestGolden_RoundLimitPause captures the checkpoint a turn stops on when it
// runs out of tool rounds — the `rounds` row standing where the close
// block would be, in the four shapes the session can produce it: a turn that
// changed files and never re-ran the suite, one that changed nothing, one
// that has already been granted a block of rounds (which is where the doubled
// grant and [!] show up), and one whose offer has been taken.
//
// The numbers are the real ones a session produces: the default ceiling, and
// a second stop derived from the block rather than written out, so the panel
// and the row cannot disagree about what the grant buys.
func TestGolden_RoundLimitPause(t *testing.T) {
	captureGolden(t, "round-limit-pause", "the round-limit pause", goldenWidths, func(width int) []golden.Panel {
		build := func(p *roundPause) string {
			m := frameModel(t, width, 40)
			m.transcript = []entry{
				{kind: entryUser, text: "rename the round-limit sentinel"},
				{kind: entryRoundPause, turn: 7, pause: p, duration: 4*time.Minute + 12*time.Second},
			}
			m.invalidateRenderCache()
			return m.renderHistory()
		}
		// cap0 is the ceiling a turn starts with and cap1 the one it stops at
		// after taking the first grant.
		cap0 := DefaultMaxToolRounds
		cap1 := cap0 + roundGrantBlock
		return []golden.Panel{
			{Label: "the edits are unchecked · all three ways on", View: build(&roundPause{
				turn: 7, used: cap0, limit: cap0, files: 3, added: 30, removed: 4, stale: true,
			})},
			{Label: "nothing changed · only the grant can be honoured", View: build(&roundPause{
				turn: 7, used: cap0, limit: cap0,
			})},
			{Label: "a second stop · the grant doubles and [!] arrives", View: build(&roundPause{
				turn: 7, used: cap1, limit: cap1, granted: roundGrantBlock,
				files: 5, added: 112, removed: 40,
			})},
			{Label: "the offer is spent · the row keeps its words", View: build(&roundPause{
				turn: 7, used: cap0, limit: cap0, files: 3, added: 30, removed: 4, stale: true, spent: true,
			})},
		}
	})
}

// TestGolden_PressureCard captures the context-pressure card where the
// session actually raises it: in the bottom panel, at the end of a turn that
// left the window at the alert threshold.
// TestGolden_ContextScreen captures the context surface through the host:
// the pane it takes over, built from a real session's accounting rather than
// from a fixture, so the columns the component draws are checked against
// numbers the product actually produces.
func TestGolden_ContextScreen(t *testing.T) {
	captureGolden(t, "context-screen", "the context surface in the pane", goldenWidths, func(width int) []golden.Panel {
		m := contextModel(t, width)
		m = sendText(t, m, "/context")
		folded := strings.Join(m.contextLines(), "\n")
		updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		m = updated.(Model)
		cached, _ := cacheContextModel(t, width, cacheHit)
		cached = sendText(t, cached, "/context")
		return []golden.Panel{
			{Label: "as it opens · both groups folded", View: folded},
			{Label: "the tool definitions opened", View: strings.Join(m.contextLines(), "\n")},
			{Label: "the cache row · works, lease confirmed", View: strings.Join(cached.contextLines(), "\n")},
		}
	})
}

// TestGolden_SourcesScreen captures the sources screen through the host: the
// rows are resolved from a real ledger rather than from a fixture of drawn
// strings, so what the screen says a fetch cost is what the ledger recorded.
// The last panel is what the screen leaves at the foot of the terminal — the
// one row the hint is written on, which is the row the draft box was resting
// at, so opening the screen does not move the panel.
func TestGolden_SourcesScreen(t *testing.T) {
	captureGolden(t, "sources-screen", "the ledger of what the session read", goldenWidths, func(width int) []golden.Panel {
		m := sendText(t, sourcesModel(t, width), "/sources")
		opened := strings.Join(m.sourcesLines(), "\n")
		panel := m.takeoverPanel(m.contentWidth())
		m.screens.sources().Focus = 1
		return []golden.Panel{
			{Label: "as it opens · the pointer on the last thing read", View: opened},
			{Label: "a page that was kept · the preview opens it", View: strings.Join(m.sourcesLines(), "\n")},
			{Label: "the panel it leaves · the way out, on one row", View: panel},
		}
	})
}

// TestGolden_AlertsOutput captures a run's kept output opened from the alerts
// screen: the viewer in the pane over the screen, and the one row it leaves
// at the foot of the terminal, which names the screen esc goes back to.
func TestGolden_AlertsOutput(t *testing.T) {
	captureGolden(t, "alerts-output", "a run's kept output opened from the alerts screen", goldenWidths, func(width int) []golden.Panel {
		m := alertsKeptOutput(alertsModelAt(t, width, 30))
		next, _ := m.runCommand("/alerts", "/alerts")
		m = next.(Model)
		for _, code := range []rune{tea.KeyDown, tea.KeyEnter, tea.KeyEnter} {
			next, _ := m.Update(tea.KeyPressMsg{Code: code})
			m = next.(Model)
		}
		return []golden.Panel{
			{Label: "the reduced run's output, whole", View: strings.Join(overlays()[stateOutputFull].lines(m, m.contentWidth(), m.viewportHeight()), "\n")},
			{Label: "the panel it leaves · the way back to the alerts", View: m.takeoverPanel(m.contentWidth())},
		}
	})
}

// TestGolden_ProfileDrafter captures the drafting flow through the host: the
// surface is built from a session's own wiring — which kind of profile this
// is, which roles it already has, where a file could go — so the words on it
// are checked against what the product actually says rather than a fixture.
// The draft is revised the way a person revises one: a section refined on a
// note, another written in the editor, and each mark is read off the flow's
// own record of what happened to the section.
// A profile opened from its file on the drafter's surface, in the older
// shape, through its migration to the card that replaces the file
// (docs/interface/surfaces.md#the-profile-drafter).
func TestGolden_ProfileOpenedFromAFile(t *testing.T) {
	captureGolden(t, "profile-opened", "a profile opened from its file", goldenWidths, func(width int) []golden.Panel {
		m, _, _ := openedModel(t)
		m.width, m.height = width, 40
		m.syncInputWidth()
		m.wiring.Personas.SaveOpened = func(s *persona.Source, _ persona.Draft) (string, error) {
			return s.Path, errors.New(s.Path + " changed on disk since it was opened; nothing was written")
		}
		pane := func(m Model) string { return m.personaPane(width, 40) }
		key := func(m Model, k tea.KeyPressMsg) Model { return pressOn(t, m, k) }
		m = key(managerOn(t, m, "critic"), tea.KeyPressMsg{Code: tea.KeyEnter})
		opened := pane(m)
		updated, cmd := m.Update(tea.KeyPressMsg{Code: 'm', Text: "m"})
		m = updated.(Model)
		waiting := pane(m)
		m = runPersonaCmd(t, m, cmd)
		migrated := pane(m)
		m = key(key(key(m, tea.KeyPressMsg{Code: tea.KeyTab}), tea.KeyPressMsg{Code: tea.KeyDown}), tea.KeyPressMsg{Code: tea.KeyEnter})
		diffed := m.personaPane(width, 60)
		m = key(m, tea.KeyPressMsg{Code: tea.KeyEnter})
		return []golden.Panel{
			{Label: "enter on an older role · the file on the draft step, its title the file, the offer at its head", View: opened},
			{Label: "m · the migration's wait, on the surface and stoppable", View: waiting},
			{Label: "the migrated draft · each moved section marked, the gap marked, the file's prompt beside them", View: migrated},
			{Label: "See what changes · the file as it stands against the file as it would be written, over the card", View: diffed},
			{Label: "a file changed since it was opened · the save refused in a sentence, the draft kept", View: m.personaPane(width, 60)},
		}
	})
}

func TestGolden_ProfileDrafter(t *testing.T) {
	captureGolden(t, "profile-drafter", "the profile drafter in the pane", goldenWidths, func(width int) []golden.Panel {
		draft := &persona.Draft{
			Name:        "test-writer",
			Description: "adds table-driven tests for a package and runs them",
			Permissions: []string{"write", "execute"},
			MaxTokens:   8000,
			Why:         "a writer that could not run the tests would be proposing them, not adding them",
			Sections: &persona.Sections{
				Purpose:      "Add table-driven tests for one package at a time. Done when every exported function has a case in its table and the package's tests pass.",
				Scope:        "The package you were pointed at and its _test.go files. Leave the exported API and every other package alone.",
				Restrictions: "Never change an expected value to make a case pass.",
				Method:       "Read the package, then its tests, then write the cases the table is missing. Run the package's tests after each file.",
			},
		}
		refined := *draft
		refined.Sections = &persona.Sections{Method: "Read the package, then its tests, then write the missing cases. Run the tests and go vet after each file, and stop at the first that fails."}
		m, _, _ := personaModel(t, persona.KindCode,
			persona.Outcome{Questions: []string{"Which package should it start from?", "Should it run the tests as well as write them?"}},
			persona.Outcome{Draft: draft},
			persona.Outcome{Draft: &refined},
		)
		m.width, m.height = width, 40
		m.syncInputWidth()
		pane := func(m Model) string { return m.personaPane(width, 40) }
		key := func(m Model, k tea.KeyPressMsg) Model { return pressOn(t, m, k) }
		down := tea.KeyPressMsg{Code: tea.KeyDown}
		enter := tea.KeyPressMsg{Code: tea.KeyEnter}

		// Each step is captured as it stands: the surface is one object the
		// model holds a pointer to, so a view taken after the flow moved on
		// is a view of where it moved to.
		m = submitLine(t, m, "/agents new")
		brief := pane(m)
		m = submitLine(t, m, "/agents new something for tests")
		first := pane(m)
		m = key(typeInto(t, m, "internal/agent"), enter)
		second := pane(m)
		m = key(typeInto(t, m, "yes"), enter)
		drafted := pane(m)
		m = key(key(m, down), down)
		selected := pane(m)
		m = key(m, down)
		m = typeInto(t, key(m, enter), "run go vet as well, and stop at the first failing file")
		refining := pane(m)
		updated, cmd := m.Update(enter)
		m = updated.(Model)
		waiting := pane(m)
		m = runPersonaCmd(t, m, cmd)
		refinedPane := pane(m)
		m = handEdit(t, m, "Restrictions", "Never change an expected value to make a case pass. Never delete a test.")
		m = key(key(m, tea.KeyPressMsg{Code: tea.KeyUp}), tea.KeyPressMsg{Code: tea.KeyUp})
		edited := pane(m)
		// The loader's own sentence for this draft's budget, with the path
		// the project row names, so the fixture does not carry a scratch
		// directory.
		m.wiring.Personas.Save = func(persona.Scope, persona.Draft, bool) (string, error) {
			return "", errors.New("agent profile /repo/.shhh/agents/test-writer.toml: max_tokens: must be at least 300000")
		}
		m = key(key(m, tea.KeyPressMsg{Code: tea.KeyTab}), enter)
		refused := pane(m)
		// `?` on the draft, where no field has the keyboard: the drafter's
		// keys and the glyph legend take the foot, on a pane tall enough to
		// hold them.
		m = key(m, tea.KeyPressMsg{Code: '?', Text: "?"})
		return []golden.Panel{
			{Label: "the brief · the roles this session already has are on the header", View: brief},
			{Label: "the drafter's first question, asked on its own", View: first},
			{Label: "the second, with the first answer still above it", View: second},
			{Label: "the draft in sections · Purpose selected, the one the drafter left empty marked", View: drafted},
			{Label: "one selected further down · its keys on the row under the sections", View: selected},
			{Label: "a section refining · the note under it, the other seven sent as fixed context", View: refining},
			{Label: "the wait, on that section · the other sections stand", View: waiting},
			{Label: "the section refined · marked, and esc now takes it back", View: refinedPane},
			{Label: "a section written in the editor · marked as the person's own", View: edited},
			{Label: "a save the loader refused · the draft stays, the refusal over it", View: refused},
			{Label: "[?] on the draft · the drafter's keys and the glyph legend", View: m.personaPane(width, 60)},
		}
	})
}

// TestGolden_ProfileWholeDraft captures one note revising the whole draft
// through the host: the note open under the section list with the section
// the person wrote named as kept, the wait under the note, and the result —
// the sections it changed marked, the kept one saying so, and the note's
// own row under them with the pointer on it.
func TestGolden_ProfileWholeDraft(t *testing.T) {
	captureGolden(t, "profile-whole", "a note on the whole profile draft in the pane", goldenWidths, func(width int) []golden.Panel {
		draft := &persona.Draft{
			Name:        "test-writer",
			Description: "adds table-driven tests for a package and runs them",
			Permissions: []string{"write", "execute"},
			Sections: &persona.Sections{
				Purpose:      "Add table-driven tests for one package at a time. Done when every exported function has a case in its table and the package's tests pass.",
				Scope:        "The package you were pointed at and its _test.go files. Leave the exported API and every other package alone.",
				Restrictions: "Never change an expected value to make a case pass.",
				Method:       "Read the package, then its tests, then write the cases the table is missing. Run the package's tests after each file.",
				Report:       "The cases added, by function, and the test run's last line.",
			},
		}
		terse := *draft
		terse.Sections = &persona.Sections{
			Purpose:      "Add table-driven tests to one package. Done when every exported function has a case and the tests pass.",
			Scope:        "The package named and its _test.go files; nothing else.",
			Restrictions: "REWRITTEN restrictions.",
			Method:       "Read the package and its tests; write the missing cases; run the tests after each file.",
			Report:       draft.Sections.Report,
		}
		m, _, _ := personaModel(t, persona.KindCode, persona.Outcome{Draft: draft}, persona.Outcome{Draft: &terse})
		m.width, m.height = width, 40
		m.syncInputWidth()
		pane := func(m Model) string { return m.personaPane(width, 40) }
		m = submitLine(t, m, "/agents new something for tests")
		m = handEdit(t, m, "Restrictions", "Never change an expected value to make a case pass. Never delete a test.")
		m = pressOn(t, m, tea.KeyPressMsg{Code: 'R', Text: "R"})
		open := pane(m)
		m = typeInto(t, m, "terser throughout — one sentence each where it will go")
		updated, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		m = updated.(Model)
		waiting := pane(m)
		m = runPersonaCmd(t, m, cmd)
		return []golden.Panel{
			{Label: "the whole-draft note open under the sections · the section you wrote named as kept", View: open},
			{Label: "the wait, under the note · every section stands until it lands", View: waiting},
			{Label: "the result · each changed section marked, the kept one says so, the note's row selected", View: pane(m)},
		}
	})
}

// TestGolden_ProfileCommands captures the Commands block through the host:
// the two fields on the line the artboard draws them on, the note that
// revises them alone, the editor's lines taken back as the person's own, the
// loader's refusal of an allow line said on the card, and the block cleared
// back to the session's own lists.
func TestGolden_ProfileCommands(t *testing.T) {
	captureGolden(t, "profile-commands", "the Commands section of a profile draft in the pane", goldenWidths, func(width int) []golden.Panel {
		draft := &persona.Draft{
			Name:        "test-writer",
			Description: "adds table-driven tests for a package and runs them",
			Permissions: []string{"write", "execute"},
			Intent:      "running the package's tests and the build",
			Deny:        []string{"git push", "rm -rf"},
			Sections: &persona.Sections{
				Purpose:      "Add table-driven tests for one package at a time.",
				Scope:        "The package you were pointed at and its _test.go files.",
				Restrictions: "Never change an expected value to make a case pass.",
				Method:       "Read the package, then its tests, then write the missing cases.",
				Report:       "The cases added, by function, and the test run's last line.",
			},
		}
		m, _, _ := personaModel(t, persona.KindCode, persona.Outcome{Draft: draft})
		m.width, m.height = width, 40
		m.syncInputWidth()
		pane := func(m Model) string { return m.personaPane(width, 40) }
		m = submitLine(t, m, "/agents new something for tests")
		for range commandsBlock(t) {
			m = pressOn(t, m, tea.KeyPressMsg{Code: tea.KeyDown})
		}
		selected := pane(m)
		noting := pane(typeInto(t, pressOn(t, m, tea.KeyPressMsg{Code: tea.KeyEnter}), "it must never install anything"))
		m = handEdit(t, m, persona.SectionCommands, "intent: running the package's tests\ndeny: git push\ndeny: go install")
		edited := pane(m)
		refused := pane(handEdit(t, m, persona.SectionCommands, "allow: go test"))
		m = pressOn(t, m, tea.KeyPressMsg{Code: 'd', Text: "d"})
		return []golden.Panel{
			{Label: "Commands selected · what its commands are for and what it never runs, on one line", View: selected},
			{Label: "a note open under Commands · only its two fields are taken from the answer", View: noting},
			{Label: "written in the editor · marked as the person's own", View: edited},
			{Label: "an allow line refused on the card · in the loader's words", View: refused},
			{Label: "cleared · the session's own command lists apply, and esc takes it back", View: pane(m)},
		}
	})
}

// TestGolden_ProfileToolsSelector captures the Tools & permissions selector
// through the host: the rows are the session's own registered tools and the
// refusals are the loader's own sentences, so what the card offers and what
// it refuses is what the product says rather than a fixture.
func TestGolden_ProfileToolsSelector(t *testing.T) {
	captureGolden(t, "profile-tools", "the tools and permissions selector in the pane", goldenWidths, func(width int) []golden.Panel {
		open := func(kind persona.Kind) Model {
			m := openPicker(t, kind)
			m.width, m.height = width, 40
			m.syncInputWidth()
			return m
		}
		pane := func(m Model) string { return m.personaPane(width, 40) }
		coding := open(persona.KindCode)
		refused := togglePickerRow(t, open(persona.KindCode), "web_fetch")
		return []golden.Panel{
			{Label: "a coding profile · the draft's grant ticked, the gate refused beside write", View: pane(coding)},
			{Label: "a chat profile · no tier that writes on offer", View: pane(open(persona.KindChat))},
			{Label: "a refused pick · a tool ticked without its tier, the loader's sentence under the list", View: pane(refused)},
		}
	})
}

func TestGolden_PressureCard(t *testing.T) {
	captureGolden(t, "pressure-card", "context pressure in the panel", goldenWidths, func(width int) []golden.Panel {
		m := pressureModel(t, width)
		m.armPressureCard()
		return []golden.Panel{
			{Label: "at the alert threshold, with the turns to keep", View: strings.Join(m.pressureLines(), "\n")},
		}
	})
}

// TestGolden_Interrupt captures a decision landing on a half-typed sentence
// : the card ungated above a live frame, and the same card once
// the card has been given the keyboard, with the draft held undressed
// beneath it.
// Read the two panels together — the pair is what invariant 5 asks a reader
// to check, and covering the colours must still answer "who has the
// keyboard".
func TestGolden_Interrupt(t *testing.T) {
	captureGolden(t, "interrupt", "a decision landing mid-sentence", goldenWidths, func(width int) []golden.Panel {
		const draft = "also add a --max-rounds flag while you're in there"
		ungated := interruptedModel(t, draft)
		ungated.width, ungated.height = width, 40
		ungated.syncInputWidth()
		ungated.syncViewport()
		gated := handover(t, ungated)
		// A session with turns behind it, because the vitals are what the
		// pair is being read for: the frame under the card states the mode,
		// the pressure and the spend a decision is answered against, and a
		// session that has spent nothing has none of them to state. The
		// totals go on after the handover has run, because the rail's
		// counters ease toward a figure they have not shown before and a
		// fixture wants the figure rather than a frame of the climb
		// (turnstatus.go).
		for _, m := range []*Model{&ungated, &gated} {
			m.TotalTokensIn += 41_200
			m.TotalTokensOut += 9_800
		}
		// A card that landed on a warm, empty keyboard: held, with the grace
		// window open and the run dimmed (interrupt.go).
		grace := interruptedModel(t, "")
		grace.width, grace.height = width, 40
		grace.syncInputWidth()
		grace.releaseDecision()
		grace.interrupt.lastLeft = time.Time{}
		grace.lastKeypress = goldenNow
		grace.armDecision(stateConfirmRun)
		grace.syncViewport()
		// The same arrival on the first session after a rebinding release:
		// below the wide breakpoint the notice rail is where the handover is
		// named, and the keys-changed row yields it that rail (frame.go).
		noticed := ungated.WithKeysNotice(KeysChangedNotice())
		// A rule refused an earlier call whose first line runs past any
		// terminal: the denial is kept on the rail beside the handover, and
		// the call gives up words so the pointer to the full reading stands
		// whole (frame.go).
		denied := ungated
		denied.denialNotice = "rm -rf ./build/cache ./build/intermediate ./build/objects ./dist ./coverage ./node_modules/.cache ./tmp/scratch"
		return []golden.Panel{
			{Label: "ungated · the draft still has the keyboard", View: interruptSurface(ungated)},
			{Label: "ungated · the keys-changed notice due, the handover keeps the rail", View: interruptSurface(noticed)},
			{Label: "ungated · a long refused call, the pointer kept whole", View: interruptSurface(denied)},
			{Label: "gated · the handover, and the card has it", View: interruptSurface(gated)},
			{Label: "grace · held on a warm keyboard, keys a moment away", View: interruptSurface(grace)},
		}
	})
}

// TestGolden_DecisionNote captures the card handed the keyboard over a
// sentence: the run of nine keys, and the draft undressed under it holding
// the words its answer will carry as the note
// (docs/interface/surfaces.md#the-approval-card).
func TestGolden_DecisionNote(t *testing.T) {
	captureGolden(t, "decision-note", "the approval card over the draft that is its note", goldenWidths,
		func(width int) []golden.Panel {
			m := interruptedModel(t, "not that file")
			m.width, m.height = width, 40
			m.syncInputWidth()
			m = handover(t, m)
			m.syncViewport()
			return []golden.Panel{{
				Label: "the card holding the keyboard, the sentence under it",
				View:  interruptSurface(m),
			}}
		})
}

// amendGoldenModel is a command card at a fixed width, with the keyboard, in
// a tree of its own so the blast radius is read somewhere this test owns.
func amendGoldenModel(t *testing.T, width int, command string) Model {
	t.Helper()
	m := gatedModel(t, nil, nil)
	m.wiring.Workspace = t.TempDir()
	m.wiring.Runner = legacyRunner(func(context.Context, string) (string, int) { return "", 0 })
	m.width, m.height = width, 40
	m.syncInputWidth()
	m = execApproval(t, m, command)
	m.syncViewport()
	return m
}

// TestGolden_CommandAmend captures the command card's field: the decision run
// drawn dead because the field has the keyboard, the ┄ label naming what the
// key asked for, the line itself under it, and the two keys that close it
// (docs/interface/surfaces.md#the-approval-card).
//
// It records the cursor for the reason the note field's capture does: the
// field is the card's and the caret is the host's, and where the two meet is
// the one thing neither of them can be asked about on its own.
func TestGolden_CommandAmend(t *testing.T) {
	captureCursorGolden(t, "command-amend", "the approval card's command field", goldenWidths,
		func(width int) (golden.Panel, *golden.Cursor) {
			m := amendGoldenModel(t, width, "npm test")
			m = typeInto(t, press(t, m, keys.Shown(keys.Decision.Amend)), " -- --runInBand")
			m.syncViewport()
			return golden.Panel{
					Label: "the command open, and every letter going into it",
					View:  strings.Join(m.confirmPanelLines(), "\n"),
				},
				goldenCursor(m.confirmCursor(m.contentWidth()))
		})
}

// TestGolden_CommandAmended captures the two states either side of that
// field: the offer as it rides beside the decision run, and the card a line
// heavy enough to be asked about again draws — the `was` row under the
// headline, the chip on the title rail, and a blast radius resolved for the
// line that will actually run
// (docs/capabilities/approvals-and-safety.md#an-amended-command-is-a-new-command).
//
// The second panel is where the whole story is visible at once: at sixty
// columns the chip and the `was` row are competing for a card that is also
// carrying a warning, which is exactly the case a reader has to be able to
// read.
// TestGolden_CommandCardGitStore captures the command card's sandbox row in
// a checkout whose hooks and config are read-only to a contained command:
// the clause rides the mechanism and the profile, so the one reading of the
// containment the card and /status share says it. The second panel is the
// same card where nothing was masked — no repository, or a granted store —
// and says nothing about git at all
// (docs/capabilities/containment.md#the-repositorys-own-programs-are-read-only).
func TestGolden_CommandCardGitStore(t *testing.T) {
	captureGolden(t, "command-card-git-store", "the approval card's sandbox row", goldenWidths,
		func(width int) []golden.Panel {
			card := func(gitStore string) string {
				m := gatedModel(t, nil, nil)
				m.wiring.Workspace = t.TempDir()
				m.wiring.Runner = legacyRunner(func(context.Context, string) (string, int) { return "", 0 })
				m.containment = Containment{
					Status: "contained: bwrap (workspace profile)", Mechanism: "bwrap", Profile: "workspace",
					GitStore: gitStore,
				}
				m.width, m.height = width, 40
				m.syncInputWidth()
				m = execApproval(t, m, "go test ./...")
				m.syncViewport()
				return strings.Join(m.confirmPanelLines(), "\n")
			}
			return []golden.Panel{
				{Label: "a checkout whose hooks and config are read-only to the command", View: card("read-only git hooks and config")},
				{Label: "nothing masked — no repository, or the store granted", View: card("")},
			}
		})
}

func TestGolden_CommandAmended(t *testing.T) {
	captureGolden(t, "command-amended", "the approval card's amendment", goldenWidths,
		func(width int) []golden.Panel {
			offered := amendGoldenModel(t, width, "npm test")
			amended := amendGoldenModel(t, width, "echo hi")
			amended = typeInto(t, press(t, amended, keys.Shown(keys.Decision.Amend)), "")
			e := *amended.approval.edit
			e.field.SetValue("rm -rf ./build")
			amended.approval.edit = &e
			updated, _ := amended.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			amended = updated.(Model)
			amended.syncViewport()
			return []golden.Panel{
				{Label: "the offer, beside the decision run", View: strings.Join(offered.confirmPanelLines(), "\n")},
				{Label: "the line the reader wrote, read again", View: strings.Join(amended.confirmPanelLines(), "\n")},
			}
		})
}

// TestGolden_QueueList captures the queue opened as the list that answers it:
// the rows the strip marked, each with the short field and its severity chip
// right-aligned, and the decisions that stay their own card counted on a dim
// row rather than dropped (docs/interface/surfaces.md#the-approval-card).
//
// Both panels are here because the fold is the half with no other witness: a
// list that simply left the flagged rows out would look exactly like this one
// at any width, and at sixty columns the chip and the target compete for the
// row where that would be lost.
func TestGolden_QueueList(t *testing.T) {
	captureGolden(t, "queue-list", "the approval queue as a list", goldenWidths,
		func(width int) []golden.Panel {
			build := func(t *testing.T, calls []llm.ToolCall) string {
				var ran []string
				m := execModel(t, &ran)
				m.width, m.height = width, 40
				m.syncInputWidth()
				updated, _ := m.Update(toolCallsMsg{calls: calls})
				m = openQueue(t, handover(t, updated.(Model)))
				m.syncViewport()
				return strings.Join(m.confirmLines(), "\n")
			}
			whole := build(t, []llm.ToolCall{
				execCall("c1", "go test ./internal/agent"),
				execCall("c2", "go build ./..."),
				execCall("c3", "gofmt -w internal/ui/chat/queue.go"),
			})
			folded := build(t, []llm.ToolCall{
				execCall("c1", "go test ./internal/agent"),
				execCall("c2", "git reset --hard"),
				execCall("c3", "go build ./..."),
				execCall("c4", "git reset --hard HEAD~2"),
			})
			return []golden.Panel{
				{Label: "three decisions \u00b7 every row checked as it opens", View: whole},
				{Label: "two left out \u00b7 counted, not hidden", View: folded},
			}
		})
}

// TestGolden_GrantList captures the grants the always-allow key opens: the
// decision run drawn dead because the list has the keyboard, the ┄ label the
// key was offered under, the three rows with what each one covers and — in
// the short right-aligned field — when it ends
// (docs/capabilities/approvals-and-safety.md#a-grant-says-when-it-ends).
//
// Sixty columns is the width the fixture exists for: the covered prefix and
// the end are competing for one row there, and the row gives up the prefix
// rather than the end, because the end is the whole reason the list is drawn
// before the grant is made.
func TestGolden_GrantList(t *testing.T) {
	captureGolden(t, "grant-list", "the grants the card can make", goldenWidths,
		func(width int) []golden.Panel {
			m := amendGoldenModel(t, width, "npm test --watch")
			m = press(t, m, keys.Shown(keys.Decision.Always))
			m.syncViewport()
			moved := press(t, m, "j")
			moved.syncViewport()
			return []golden.Panel{
				{Label: "the list open, the shortest grant under the pointer",
					View: strings.Join(m.confirmPanelLines(), "\n")},
				{Label: "one row down, on the grant that stands",
					View: strings.Join(moved.confirmPanelLines(), "\n")},
			}
		})
}

// TestGolden_ExplainView captures the explanation on the command card's full
// view, in both the states it has: the paragraph with the footer that names
// who said it and what asking took, and the reading that did not happen
// (docs/interface/surfaces.md#the-approval-card).
//
// Both panels are here because the failure is the half that has no other
// witness: a screen that renders an error as an empty body looks exactly like
// a screen whose model had nothing to say, and at sixty columns the footer is
// where the difference would be lost.
func TestGolden_ExplainView(t *testing.T) {
	// The full view as the card opens it: the command, then what it does.
	explainView := func(msg explainDoneMsg) *components.OutputView {
		req := &approvalRequest{kind: approvalExec, command: msg.command, explained: &msg}
		lines := append([]string{msg.command, ""}, explainLines(req)...)
		return &components.OutputView{Title: "Approve command", Lines: lines, Wrap: true}
	}
	captureGolden(t, "explain-view", "the command card's explanation", goldenWidths,
		func(width int) []golden.Panel {
			read := explainView(explainDoneMsg{
				command: "rsync -a --delete src/ dst/",
				verdict: sidejobs.ExplainVerdict{
					Text: "Copies the contents of src/ into dst/, preserving permissions, " +
						"timestamps and symlinks, and deletes anything already in dst/ that " +
						"is not in src/.\n\nThe deletion is the part worth reading twice: " +
						"dst/ is made to match src/ rather than added to.",
					Model: "claude-haiku-4-5",
					Usage: llm.Usage{PromptTokens: 214, CompletionTokens: 96},
				},
			})
			read.SetSize(width, 20)
			failed := explainView(explainDoneMsg{
				command: "rsync -a --delete src/ dst/",
				verdict: sidejobs.ExplainVerdict{
					Failed: true,
					Model:  "claude-haiku-4-5",
					Err:    "the explanation could not be read: context deadline exceeded",
				},
			})
			failed.SetSize(width, 14)
			// The card opens the screen through openOutputFull with no row
			// behind it, which is what drops [enter] from the footer.
			read.Rowless, failed.Rowless = true, true
			return []golden.Panel{
				{Label: "the paragraph, and what asking it cost", View: read.View(width)},
				{Label: "a reading that did not happen", View: failed.View(width)},
			}
		})
}

// interruptSurface is the bottom panel a decision produces: ungated it is the
// card, its DRAFT rail and the live frame under them; gated it is the whole
// panel the card takes over.
func interruptSurface(m Model) string {
	if m.frameShowing() {
		return m.renderInterrupt(m.contentWidth()) + "\n" + m.renderPromptFrame()
	}
	return strings.Join(m.confirmPanelLines(), "\n")
}

// TestGolden_ScrollGutter captures the transcript pane's right-hand column
// in the four states it has: nothing to scroll, pinned to the
// live end with plenty above, halfway up, and at the top. The gutter is the
// only thing that changes between them, which is the point — the transcript
// wraps to the same width whether or not there is anything to draw in it, so
// the pane never reflows underneath a reader who scrolled.
//
// It is the whole viewport rather than the gutter alone: a column captured on
// its own would not show that it lands where the pane ends.
func TestGolden_ScrollGutter(t *testing.T) {
	captureGolden(t, "scroll-gutter", "the transcript's scroll gutter", []int{80, 130}, func(width int) []golden.Panel {
		// A short viewport, so a golden a reader has to check by counting
		// rows is small enough to count.
		gutter := func(entries []entry, mut func(*Model)) string {
			m := frameModel(t, width, 26)
			m.transcript = entries
			m.invalidateRenderCache()
			m.viewport.SetHeight(8)
			m.viewport.SetLines(m.renderHistoryLines())
			m.viewport.GotoBottom()
			mut(&m)
			return m.transcriptBody()
		}
		long := scrollFixture(24)
		return []golden.Panel{
			{Label: "nothing to scroll · the column is reserved and empty",
				View: gutter(scrollFixture(1), func(m *Model) {})},
			{Label: "the live end · the thumb is on the last row",
				View: gutter(long, func(m *Model) {})},
			{Label: "scrolled halfway up",
				View: gutter(long, func(m *Model) { m.viewport.SetYOffset(m.viewport.TotalLineCount() / 2) })},
			{Label: "the top of the transcript · the thumb is on the first row",
				View: gutter(long, func(m *Model) { m.viewport.GotoTop() })},
		}
	})
}

// TestGolden_ScrollGutterBesideTheDivider is the one capture that puts the
// gutter next to the thing it must not be mistaken for. Above the split
// threshold the transcript pane ends in the gutter and the rail begins one
// column later behind a `│`, so two columns of chrome sit side by side and
// only their shape keeps them apart
// (docs/interface/principles.md#colour-never-carries-meaning-alone).
//
// It is captured at the narrowest terminal that splits, because that is where
// the two columns are closest to the text on either side of them, and in both
// palettes, because mono is where every rung of chrome collapses onto the one
// grey and the mark has only its stroke and its length left.
// That terminal is the breakpoint itself: the rung is stated in terminal
// columns and read in content ones, and the constant carries the conversion
// (components/inspector.go), so a 130-column terminal is the first
// arrangement with a rail in it.
func TestGolden_ScrollGutterBesideTheDivider(t *testing.T) {
	captureGolden(t, "scroll-gutter-rail", "the scroll gutter beside the rail's divider",
		[]int{components.InspectorMinContentWidth + 2*horizontalPadding}, func(width int) []golden.Panel {
			build := func(mut func(*Model)) string {
				m := frameModel(t, width, screenHeight)
				m.transcript = scrollFixture(90)
				m.invalidateRenderCache()
				m.syncViewport()
				m.viewport.SetLines(m.renderHistoryLines())
				m.viewport.GotoBottom()
				mut(&m)
				return m.View().Content
			}
			return []golden.Panel{
				{Label: "the live end · the thumb is on the last row",
					View: build(func(m *Model) {})},
				{Label: "scrolled halfway up · the thumb and the divider a column apart",
					View: build(func(m *Model) { m.viewport.SetYOffset(m.viewport.TotalLineCount() / 2) })},
			}
		})
}

// scrollFixture is n steps of one read each behind one prompt, numbered so a
// reader checking the thumb against the pane can see which slice of the
// whole is showing without counting rows. Callers pick an n that overflows
// the pane they built, since a gutter is only drawn when something is below.
// Each read is a step of its own because a run of calls is one card, and a
// pane with one card in it has no gutter to capture.
func scrollFixture(n int) []entry {
	es := []entry{{kind: entryUser, text: "read the round accounting"}}
	for i := 1; i <= n; i++ {
		es = append(es, entry{kind: entryAssistant, text: fmt.Sprintf("Round %02d.", i)},
			entry{kind: entryTool, toolName: "read_file",
				toolArgs:   fmt.Sprintf(`{"path":"internal/agent/round%02d.go"}`, i),
				toolResult: "a\nb", duration: 200 * time.Millisecond})
	}
	return es
}

// TestGolden_SyntaxRegister captures the diff body's syntax register (
// P2-1): the palette read as a syntax register, where the monokai greens and
// pinks of a foreign theme used to sit next to an add/del gutter drawn from
// the product's own tokens.
//
// The fixture is chosen to exercise every rung at once — a comment, a
// declaration keyword, a function name, a string, a number, and the operators
// between them — so the ansi block is a table of the register's assignments
// rather than a sample of one of them. The mono pair is the other half of the
// claim: mono declines the register outright rather than collapsing it, so
// the same body comes back in the plain +/- styling.
func TestGolden_SyntaxRegister(t *testing.T) {
	captureGolden(t, "syntax-register", "the diff body's syntax register", goldenWidths, func(width int) []golden.Panel {
		hunks := []diff.Hunk{{
			OldStart: 12, OldCount: 5, NewStart: 12, NewCount: 6,
			Lines: []diff.Line{
				{Kind: diff.Context, Text: "// retryAfter is the backoff one 429 asks for.", OldNo: 12, NewNo: 12},
				{Kind: diff.Context, Text: "func retryAfter(h http.Header) time.Duration {", OldNo: 13, NewNo: 13},
				{Kind: diff.Del, Text: "\treturn 30 * time.Second", OldNo: 14},
				{Kind: diff.Add, Text: "\tif v := h.Get(\"Retry-After\"); v != \"\" {", NewNo: 14},
				{Kind: diff.Add, Text: "\t\treturn parseSeconds(v)", NewNo: 15},
				{Kind: diff.Add, Text: "\t}", NewNo: 16},
				{Kind: diff.Context, Text: "}", OldNo: 15, NewNo: 17},
			},
		}}
		body := func(mode components.DiffMode) string {
			d := &components.DiffView{
				Path: "internal/provider/retry.go", Verb: "edit",
				Hunks: hunks, Mode: mode, Height: 14,
				Syntax: diffSyntax("internal/provider/retry.go"),
			}
			return d.View(width)
		}
		return []golden.Panel{
			{Label: "expanded · the register over the diff kinds", View: body(components.DiffExpanded)},
			{Label: "full screen · the same body with room to breathe", View: body(components.DiffFull)},
		}
	})
}

// TestGolden_ReadingMode captures the surface the keyboard moves to, at every
// breakpoint: the labelled rail, the lit row and the hint bar have room at
// the wide end and the position field narrows at the tight one. The same
// screen with the keyboard in the other pane is captured beside it, because
// "only one pane is dressed" is a thing a reader checks by looking at both.
func TestGolden_ReadingMode(t *testing.T) {
	captureGolden(t, "reading-mode", "reading mode", goldenWidths, func(width int) []golden.Panel {
		reading := func(mut func(*Model)) string {
			m := goldenModel(t, width)
			next, _ := m.enterFocusMode()
			rm := next.(Model)
			mut(&rm)
			return readingSurface(rm)
		}
		// The failed step's card opened onto its calls, so the cursor can
		// stand on the edit inside it.
		readingOpen := func(mut func(*Model)) string {
			m := goldenModel(t, width)
			openCardRows(m.transcript, 6)
			m.invalidateRenderCache()
			next, _ := m.enterFocusMode()
			rm := next.(Model)
			mut(&rm)
			return readingSurface(rm)
		}
		return []golden.Panel{
			{Label: "the transcript has the keyboard", View: reading(func(m *Model) {})},
			{Label: "the input has it · plain rail, no row lit, the frame is accented",
				View: readingSurface(goldenModel(t, width))},
			{Label: "the cursor on a row that changed the machine", View: readingOpen(func(m *Model) {
				m.moveFocus(-1)
				m.moveFocus(-1)
			})},
			{Label: "expanded under the cursor · [-] joins the bar", View: readingOpen(func(m *Model) {
				m.moveFocus(-1)
				m.moveFocus(-1)
				next, _ := m.updateFocus(tea.KeyPressMsg{Code: tea.KeyEnter})
				*m = next.(Model)
			})},
			{Label: "prose · the cursor on a message: [c] copies its markdown source", View: func() string {
				m := frameModel(t, width, 40)
				m.transcript = []entry{
					{kind: entryUser, text: "why is the round limit fatal"},
					{kind: entryAssistant, text: "Round exhaustion is fatal in Agent.runRound: the loop\nreturns ErrRoundLimit, and the chat model treats any error\nfrom a round as terminal."},
				}
				m.invalidateRenderCache()
				next, _ := m.enterFocusMode()
				return readingSurface(next.(Model))
			}()},
		}
	})
}

// TestGolden_KeyList captures what `?` opens on the surfaces that hold the
// keyboard and have no foot of their own to swap: a decision card after the
// handover, and reading mode with the cursor on a row that makes offers of
// its own. Each is the surface's register with the glyph legend under it, on
// the pane, and the hint where the draft was says how to go back
// (docs/interface/principles.md#a-key-is-inert-until-its-surface-holds-the-keyboard).
// A screen's `?` is captured with the screen (profile-drafter here,
// metrics-screen in the components package).
func TestGolden_KeyList(t *testing.T) {
	captureGolden(t, "key-list", "the key list over a card and reading mode", goldenWidths, func(width int) []golden.Panel {
		surface := func(m Model) string {
			if m.state != stateKeyList {
				t.Fatalf("? did not open the key list (state %d)", m.state)
			}
			return strings.Join(m.keyListLines(m.paneWidth(), 34), "\n") + "\n" + paneTones().Join(m.renderKeyListHint())
		}
		card := interruptedModel(t, "also add a flag")
		card.width, card.height = width, 40
		card.syncInputWidth()
		card.syncViewport()
		card = pressOn(t, handover(t, card), tea.KeyPressMsg{Code: '?', Text: "?"})

		reading := pressOn(t, readingModel(t, width), tea.KeyPressMsg{Code: '?', Text: "?"})
		// The cursor on an open card, then on its strip: the list names
		// what the mode's keys do there, in the words the bar says them in.
		onCard := readingModel(t, width)
		onCard.focusIdx = 6
		onCard.refreshFocusView()
		onStrip := pressOn(t, onCard, tea.KeyPressMsg{Code: tea.KeyLeft})
		onCard = pressOn(t, onCard, tea.KeyPressMsg{Code: '?', Text: "?"})
		onStrip = pressOn(t, onStrip, tea.KeyPressMsg{Code: '?', Text: "?"})
		return []golden.Panel{
			{Label: "over the approval card · after the handover", View: surface(card)},
			{Label: "over reading mode · the cursor on a row with offers of its own", View: surface(reading)},
			{Label: "over reading mode · the cursor on an open card", View: surface(onCard)},
			{Label: "over reading mode · the cursor on the card's strip", View: surface(onStrip)},
		}
	})
}

// TestGolden_TranscriptSearch captures the way into the transcript search at
// every breakpoint: the query row where the mode's key bar was, with the pane
// marking what the query found, and the same search kept — the row closed,
// the pointer's occurrence bold on the lit row, and the pair that walks them
// on the bar.
//
// Then the half a search over rendered lines could not do. The last two
// panels are a query whose only occurrence is inside a step that is folded:
// the header counts it and offers the key, and the key opens the step onto
// the counted run that is still covering it. The rail carries the surface's
// own name, the query and a count that includes what nothing is drawing.
//
// It is the pane rather than the rendered transcript, because the marks are
// painted on the window and not on the lines the render produced, and the
// rail is above it because the count the reader steps by is up there.
func TestGolden_TranscriptSearch(t *testing.T) {
	captureGolden(t, "transcript-search", "the transcript search", goldenWidths, func(width int) []golden.Panel {
		// One path said four times over, which is what a reader searches a
		// transcript for: where was this file touched.
		reads := []entry{{kind: entryUser, text: "where does the round limit come from"}}
		for i, path := range []string{
			"internal/agent/loop.go", "internal/agent/tools.go",
			"internal/agent/loop.go", "internal/provider/retry.go",
			"internal/agent/loop.go",
		} {
			// A step each, so each card's header names the file it read: the
			// subject here is the marks on what is drawn, and one card over
			// the five reads would be counting them behind itself, which is
			// the case the last two panels capture.
			reads = append(reads, entry{kind: entryAssistant, text: fmt.Sprintf("Read %d.", i+1)},
				entry{kind: entryTool, toolName: "read_file",
					toolArgs:   fmt.Sprintf(`{"path":%q}`, path),
					toolResult: "a\nb", duration: time.Duration(200+i*10) * time.Millisecond})
		}
		search := func(keep bool) string {
			m := frameModel(t, width, 24)
			m.transcript = reads
			m.invalidateRenderCache()
			next, _ := m.enterFocusMode()
			rm := next.(Model)
			for _, msg := range []tea.KeyPressMsg{slashKey, {Code: 'l', Text: "l"},
				{Code: 'o', Text: "o"}, {Code: 'o', Text: "o"}, {Code: 'p', Text: "p"},
				{Code: '.', Text: "."}, {Code: 'g', Text: "g"}, {Code: 'o', Text: "o"}} {
				next, _ = rm.updateFocus(msg)
				rm = next.(Model)
			}
			if keep {
				// Enter closes the row; the pair then walks what it found.
				for _, msg := range []tea.KeyPressMsg{{Code: tea.KeyEnter}, nextMatchKey} {
					next, _ = rm.updateFocus(msg)
					rm = next.(Model)
				}
			}
			// A short pane, so a golden a reader checks by looking for marks
			// is not mostly the blank rows under them.
			rm.viewport.SetHeight(10)
			rm.viewport.GotoTop()
			return searchSurface(rm)
		}
		// The only occurrence of this path is on a read inside a card, which
		// stands in for its calls, so nothing on screen is drawing it: the
		// card's header is what has to say it is there.
		inFold := func(open bool) string {
			m := goldenModel(t, width)
			next, _ := m.enterFocusMode()
			rm := next.(Model)
			// The cursor stands on the header, which is the row covering the
			// match and so the row the key is offered on.
			rm.focusIdx = 1
			rm.refreshFocusView()
			keys := []tea.KeyPressMsg{slashKey}
			for _, r := range "context.go" {
				keys = append(keys, tea.KeyPressMsg{Code: r, Text: string(r)})
			}
			if open {
				// Enter closes the query row; enter again is the fold's.
				keys = append(keys, tea.KeyPressMsg{Code: tea.KeyEnter}, tea.KeyPressMsg{Code: tea.KeyEnter})
			}
			for _, msg := range keys {
				next, _ = rm.updateFocus(msg)
				rm = next.(Model)
			}
			rm.viewport.SetHeight(12)
			rm.viewport.GotoTop()
			return searchSurface(rm)
		}
		return []golden.Panel{
			{Label: "the query row where the key bar was · every match bold", View: search(false)},
			{Label: "kept · the pointer's occurrence bold on the lit row, [n/N] on the bar", View: search(true)},
			{Label: "the only match is behind a card · its header counts it",
				View: inFold(false)},
			{Label: "[enter] opened the card · its calls on screen, the cursor on the match",
				View: inFold(true)},
		}
	})
}

// openCardRows opens the card kept on es[anchor] onto its rows with their
// bodies closed, the way the reader's enter on it does: a capture or a test
// whose subject is what each call's row says or does draws them that way.
func openCardRows(es []entry, anchor int) {
	es[anchor].stepFold = foldOpen
}

// searchSurface is readingSurface through the pane: the marks a search leaves
// are painted on the window the transcript is read through, so a capture of
// the rendered lines would show the search finding nothing.
func searchSurface(m Model) string {
	return m.readingRail(m.contentWidth()) + "\n" + m.transcriptBody() + "\n" +
		dividerStyle(m.contentWidth()) + "\n" + m.panelView()
}

// readingSurface is the rail, the transcript and the bottom panel together —
// the whole of what says which pane holds the keyboard.
func readingSurface(m Model) string {
	rail := m.readingRail(m.contentWidth())
	body := m.renderHistory()
	if m.state == stateFocus {
		body, _, _ = m.renderFocusHistory()
		return rail + "\n" + body + "\n" + dividerStyle(m.contentWidth()) + "\n" + m.panelView()
	}
	return rail + "\n" + body + "\n" + promptSurface(m)
}

// TestGolden_KeyEntry captures the masked prompt an auth failure's [k] opens
// in the bottom panel, where a diff preview or an approval card would
// otherwise be.
func TestGolden_KeyEntry(t *testing.T) {
	captureGolden(t, "key-entry", "masked key entry in the panel", goldenWidths, func(width int) []golden.Panel {
		m := frameModel(t, width, 40)
		m.providerName = "openai"
		m.wiring.ReplaceKey = func(string) error { return nil }
		next, _ := m.openKeyEntry(&failure.Failure{
			Class: failure.ClassAuth, KeyEnv: "SHHH_API_KEY or OPENAI_API_KEY", KeyTail: "4f9c",
		})
		opened := next.(Model)
		return []golden.Panel{
			{Label: "nothing pasted yet", View: strings.Join(opened.keyEntryLines(), "\n")},
		}
	})
}

// TestGolden_KillConfirm captures the agent manager's stop confirm, which is
// one line cut at the pane's width: over a writer holding a patch the kept
// patch is the sentence straight after the question, so the narrow widths cut
// the workspace clause and never that one, and over a child with nothing to
// keep there is no such sentence (docs/interface/surfaces.md#the-inline-confirm).
func TestGolden_KillConfirm(t *testing.T) {
	sup := subagent.New(context.Background(), subagent.Options{Root: keptRepo(t), NewEnv: keptWriterEnv(false), Now: goldenClock})
	t.Cleanup(sup.Close)
	spawnChild(t, sup, subagent.RoleWriter, "writer-1")
	waitFor(t, func() bool { return sup.PatchToKeep("writer-1") })
	spawnChild(t, sup, subagent.RoleResearcher, "researcher-1")

	captureGolden(t, "kill-confirm", "the kill confirm under the agent manager", goldenWidths, func(width int) []golden.Panel {
		m := frameModel(t, width, 40)
		m.wiring.Subagents = sup
		m.adoptChildren()
		view := func(name string) string {
			confirm, _ := m.stopAsk(name)
			return confirm.View(m.contentWidth())
		}
		return []golden.Panel{
			{Label: "a writer holding a patch", View: view("writer-1")},
			{Label: "a child with nothing to keep", View: view("researcher-1")},
		}
	})
}

// paletteFixtureCommands is how many commands the palette's fixture keeps,
// in the menu's own order. The golden is the rows the card draws — the rails,
// a runnable row beside one that waits for an idle session, the marker for
// what did not fit — and its reach is the fixture's rather than the
// session's, so a screen that declares a command does not move the tally and
// the marker in eight files. How many commands a session offers is asserted
// once, in TestPalette_CountsEveryCommandTheRegistryOffers.
const paletteFixtureCommands = 30

// pinPaletteReach cuts the gathered candidates to the fixture's commands and
// keeps every other group whole, then rebuilds the card over them.
func pinPaletteReach(m *Model) {
	var kept []paletteEntry
	commands := 0
	for _, e := range m.palette.all {
		// The draft's acts are kept whole: they are the register's, and a
		// command joining the table does not move them.
		if e.group == paletteCommands && e.act == nil {
			if commands == paletteFixtureCommands {
				continue
			}
			commands++
		}
		kept = append(kept, e)
	}
	m.palette.all = kept
	m.refreshPalette()
}

// TestGolden_Palette captures the command palette in the bottom panel
// : the query line, the group rails, a command that cannot run
// while the agent works, and the count of what did not fit.
func TestGolden_Palette(t *testing.T) {
	captureGolden(t, "palette", "the command palette in the panel", goldenWidths, func(width int) []golden.Panel {
		m := frameModel(t, width, 40)
		m.recentFiles = func() []project.RecentFile {
			return []project.RecentFile{
				{Path: "internal/agent/loop.go", Mod: goldenNow.Add(-4*time.Minute - time.Second)},
				{Path: "README.md", Mod: goldenNow.Add(-2*time.Hour - time.Second)},
			}
		}
		opened, _ := m.openPalette()
		idle := opened.(Model)
		pinPaletteReach(&idle)

		working := idle
		working.setTurnState(stateStreaming)
		reopened, _ := working.openPalette()
		working = reopened.(Model)
		working.palette.query = "co"
		pinPaletteReach(&working)

		// The opened state is drawn on a taller screen: the card is bounded by
		// its panel, so on the fixture's own height the rest would be the
		// marker's count and not a row.
		tall := frameModel(t, width, 90)
		tall.recentFiles = m.recentFiles
		again, _ := tall.openPalette()
		rest := again.(Model)
		rest.palette.opened = true
		pinPaletteReach(&rest)

		named, _ := m.openPalette()
		search := named.(Model)
		search.palette.query = "alerts"
		pinPaletteReach(&search)

		return []golden.Panel{
			{Label: "nothing typed yet · the core tier and the row that opens the rest", View: strings.Join(idle.pickerLines(), "\n")},
			{Label: "the rest opened · core first", View: strings.Join(rest.pickerLines(), "\n")},
			{Label: "an advanced command found by name", View: strings.Join(search.pickerLines(), "\n")},
			{Label: "mid-turn, an idle-only command among the runnable ones", View: strings.Join(working.pickerLines(), "\n")},
		}
	})
}

// TestGolden_PaletteReach captures what the palette reaches besides the
// commands: the rail's screens as a group of their own, a query found only
// by what its rows do, and an act of the draft greyed while it cannot run.
func TestGolden_PaletteReach(t *testing.T) {
	captureGolden(t, "palette-reach", "the palette's screens, related matches and acts", goldenWidths, func(width int) []golden.Panel {
		at := func(rows int, working bool, query string) string {
			m := frameModel(t, width, rows)
			m.recentFiles = func() []project.RecentFile { return nil }
			if working {
				m.setTurnState(stateStreaming)
			}
			opened, _ := m.openPalette()
			p := opened.(Model)
			p.palette.query = query
			pinPaletteReach(&p)
			return strings.Join(p.pickerLines(), "\n")
		}
		return []golden.Panel{
			{Label: "nothing typed, on a taller screen · the rail's screens whole above the core tier", View: at(90, false, "")},
			{Label: "a synonym · the spend screen, the row /stats is, found by neither name", View: at(40, false, "cost")},
			{Label: "a command's name · its screen's row, listed once", View: at(40, false, "stats")},
			{Label: "a word of the description · related, under nothing that matched a name", View: at(40, false, "bill")},
			{Label: "mid-turn, an act of the draft greyed with its reason's field", View: at(40, true, "suspend")},
		}
	})
}

// TestGolden_CompletionMenu captures the slash menu under the draft while a
// turn runs: the command that needs an idle session stays on the list behind
// ⊘ with the reason at the end of its row, rather than leaving the reader who
// typed /comp with an empty menu and no way to tell a command that is waiting
// from one this build does not have.
func TestGolden_CompletionMenu(t *testing.T) {
	captureGolden(t, "completion-menu", "the slash menu mid-turn", goldenWidths, func(width int) []golden.Panel {
		menu := func(text string, working bool) string {
			m := goldenModel(t, width)
			if working {
				m.setTurnState(stateStreaming)
			}
			m.input.SetValue(text)
			m.syncCompletions()
			return promptSurface(m)
		}
		// A conversation's @ names its colleagues beside the files, each
		// with what it is for (docs/capabilities/chat.md#colleagues-not-workers).
		colleagues := func() string {
			m := goldenModel(t, width)
			m.recentFiles = func() []project.RecentFile {
				return []project.RecentFile{
					{Path: "internal/auth/session.go", Mod: goldenNow.Add(-30 * time.Second)},
					{Path: "docs/security.md", Mod: goldenNow.Add(-8*time.Minute - 30*time.Second)},
				}
			}
			m.wiring.Personas = Personas{Kind: persona.KindChat, Roles: func() []SpawnableRole {
				return []SpawnableRole{{Name: "security-reviewer", Description: "reads a change for what it exposes"}}
			}}
			m.input.SetValue("@se")
			m.syncCompletions()
			return promptSurface(m)
		}
		return []golden.Panel{
			{Label: "idle · every command on the list is runnable", View: menu("/co", false)},
			{Label: "mid-turn · the greyed rows say why", View: menu("/co", true)},
			{Label: "mid-turn · the one command the prefix names", View: menu("/comp", true)},
			{Label: "a conversation's @ · a colleague among the files", View: colleagues()},
		}
	})
}

// TestGolden_StatusRow captures the row that stands in for the inspector rail
// below the width the surface splits at. All four house widths are below that
// threshold, so every one of them draws it: the reading's verdict with the
// round it was taken at, and what the running turn or the idle session
// changed. The last panel is the row with nowhere left to go — at 60 columns
// the file count is dropped whole rather than clipped mid-word, and the
// verdict is what stands.
func TestGolden_StatusRow(t *testing.T) {
	captureGolden(t, "status-row", "the status row below the rail threshold", goldenWidths, func(width int) []golden.Panel {
		build := func(mut func(*Model)) string {
			m := statusRowModel(t, width)
			mut(&m)
			return m.statusRow()
		}
		return []golden.Panel{
			{Label: "working · the reading and what this turn has changed", View: build(func(m *Model) {
				m.state = stateStreaming
			})},
			{Label: "idle · the reading and the session's net change", View: build(func(m *Model) {})},
			{Label: "working · a reading the session has outrun, and 12 files", View: build(func(m *Model) {
				m.state = stateStreaming
				m.summary.last.Round = 128
				m.summary.schedule.Read(128)
				outrun(m, 128)
				for i := range 12 {
					m.changes.Add(1, changeset.Record{
						Path: "internal/agent/f" + string(rune('a'+i)) + ".go", AfterExists: true, After: "x\n",
					})
				}
			})},
			{Label: "the row in its slot, between the notices and the box", View: statusRowModel(t, width).renderPromptFrame()},
			// A reading landing the way a session lands one. The quiet one
			// is said here and on /status and nowhere in the feed; the one
			// that queues a steer is said here and by a row of its own
			// (docs/interface/surfaces.md#the-session-summary).
			{Label: "a quiet reading lands · its verdict is this row's and the feed's is nothing", View: build(func(m *Model) {
				m.state = stateStreaming
				landReading(m, reading.SummaryVerdict{Text: "Reading the loop.", State: reading.SummaryUncertain, Round: 2})
			})},
			{Label: "an off-target reading lands · its verdict here and a row in the feed", View: build(func(m *Model) {
				m.state = stateStreaming
				landReading(m, reading.SummaryVerdict{
					Text: "Rewriting the README.", State: reading.SummaryOffTarget,
					Reason: "docs were not asked for", Round: 9,
				})
			})},
		}
	})
}

// landReading lands a reading through the path a session's own takes, so a
// capture of it draws whatever that path decided to draw.
func landReading(m *Model, v reading.SummaryVerdict) {
	m.summary.inFlight = true
	m.finishSummary(summaryDoneMsg{runID: m.summary.runID, gen: m.summary.gen, verdict: v})
}

// screenWidths are the two frames the whole surface is captured at, each
// chosen for a seam no component's own golden can see: 130, where the rail
// stands beside the transcript and the bottom panel takes its rows off both,
// and 60, the stacked form, where the status row stands in for the rail
// above the input. Every block drawn in them has a golden of its own, so a
// change to one block moves that block's files and these two. What the
// other rungs of guidelines/layout-breakpoints assert is held where the thing
// asserted lives: the frame at 12, 70, 110, 144 and 200 in prompt-frame, the
// children's count on each frame layout in agent-rows, the rows adding up to
// the terminal at every rung in TestLayout_RowsAddUpToTheTerminal, and the
// rail's growth past the split in
// TestLayout_TheRailBesideTheTranscriptIsTheRailAtItsWidth.
var screenWidths = []int{60, 130}

// questionWidths adds one terminal past the rung the rail appears at. The
// question card is the one card whose shape decides whether the surface
// behind it stands, so it is captured where there is a rail to keep: 130 is
// the rung itself and 144 is past it, where the rail has grown
// (docs/interface/surfaces.md#the-question-card).
var questionWidths = append(append([]int{}, goldenWidths...), 144)

// screenHeight is the row count every whole-screen panel is captured at. It
// is fixed because the capture's subject is the vertical arrangement: the
// chrome, the pane, the live tail under it and the bottom panel have to add
// up to exactly this many rows at every width and in every state.
const screenHeight = 30

// TestGolden_Screen captures the whole surface — everything View() paints,
// chrome and padding included. The other captures in this file each
// hold one block of it; this one holds the arrangement, which is the thing
// no substring assertion and no per-block golden can see: that the header,
// the reading rail, the transcript pane, whatever the turn is doing under it
// and the bottom panel together fill the terminal exactly once.
func TestGolden_Screen(t *testing.T) {
	// A round that fanned out to three children, each of them parked on an
	// approval, and the request one of them is parked on. Both are live: the
	// block reads its lanes off the supervisor on every frame, so the only
	// way to draw one is to have children behind it.
	// Their clock stands still, so a lane's elapsed field is drawn from
	// the fixture and not from how long the machine took to reach the
	// render: past half a second the lanes grow a duration the golden does
	// not hold.
	sup := subagent.New(context.Background(), subagent.Options{Root: t.TempDir(), NewEnv: gatedEnv(),
		Now: goldenClock})
	t.Cleanup(sup.Close)
	batch := sup.BeginBatch()
	for _, task := range []string{"Say where the round counter is read.",
		"Say where the round limit is set.", "Say where the loop exits."} {
		spawnInto(t, sup, `{"role":"researcher","task":"`+task+`"}`)
	}
	waitFor(t, func() bool { _, blocked := sup.ActiveCounts(); return blocked == 3 })
	// And one level the session did not ask for: the first child hands part
	// of its task down, so the lanes and the compact rows under them both
	// have a grandchild to draw behind the corner, in the same place in the
	// tree (docs/capabilities/subagents.md#a-child-may-delegate-to-a-configured-depth).
	if _, err := sup.WrapExecutor("researcher-1", nil)(context.Background(), subagent.SpawnToolName,
		json.RawMessage(`{"role":"researcher","task":"Say who calls the loop."}`)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { _, blocked := sup.ActiveCounts(); return blocked == 4 })
	// The request the card is built from is the one the second lane says it
	// is waiting on, because the point of the pair below is that the two
	// drawings are of one child.
	ask := subagent.NewAsk("researcher-2", subagent.AskCommand, "run echo hi")
	ask.Command = "echo hi"

	captureGolden(t, "screen", "the whole surface", screenWidths, func(width int) []golden.Panel {
		build := func(mut func(*Model)) string {
			// The session's constants are the header's: the checkout the
			// survey found and the level the session is asking for
			// (docs/interface/surfaces.md#the-input-frame).
			m := frameModel(t, width, screenHeight)
			m.start = new(startFixture())
			m.effort, m.wiring.SwitchEffort = llmeffort.Medium, func(llmeffort.Level) {}
			m.transcript = goldenTranscript()
			// The transcript is the session's first turn, and a real turn
			// stamps every row it leaves with its number: without it the
			// frame reads the close row as some other turn's and says
			// `idle` over the turn that just closed.
			m.turnCount = 1
			for i := range m.transcript {
				m.transcript[i].turn = 1
			}
			mut(&m)
			m.invalidateRenderCache()
			m.syncViewport()
			m.viewport.SetLines(m.renderHistoryLines())
			m.viewport.GotoBottom()
			return m.View().Content
		}
		// The round's block goes in ahead of the row the turn closed with,
		// where the round that spawned the children put it.
		fanout := func(carded bool) string {
			return build(func(m *Model) {
				m.wiring.Subagents = sup
				m.adoptChildren()
				last := len(m.transcript) - 1
				m.transcript = append(m.transcript[:last],
					entry{kind: entryFanout, fanout: &fanoutBatch{batch: batch}}, m.transcript[last])
				if !carded {
					return
				}
				updated, _ := m.Update(subagentEventMsg{ev: subagent.Event{Kind: subagent.EventAsk, Ask: ask}})
				*m = updated.(Model)
			})
		}
		panels := []golden.Panel{
			// One turn, one clock, and the whole screen is where that is
			// legible: the row the turn left in the transcript states the
			// span, the tools and the bill, the rail's THIS TURN counts what
			// the turn did without a span, and the top rail resolves into the
			// outcome alone (docs/interface/surfaces.md#the-input-frame).
			{Label: "idle · the turn resolved and the draft has the keyboard", View: build(func(m *Model) {})},
			{Label: "working · the live tail sits under the pane", View: build(func(m *Model) {
				m.state = stateStreaming
				m.streaming = ""
			})},
			// The compact rows above the input and the block they belong to.
			// With nothing being answered they are the fan-out's only
			// drawing beside the lanes, which is what a terminal below the
			// rail's threshold has; with the child's own request on the card
			// they are the third drawing of one child — the title rail names
			// it, the lane says what it is waiting on — and the rows the
			// reader would have to look past to reach the answer, so they go
			// (docs/interface/surfaces.md#the-input-frame).
			{Label: "a fan-out · one row a child above the input", View: fanout(false)},
			{Label: "…and that child's request on the card · the rows go", View: fanout(true)},
			// The session summary leads the rail where there is a rail to
			// lead; below 130 columns the same panel is the single-pane
			// surface with the status row standing in for it above the
			// input, which is how the capture shows what the narrow terminal
			// keeps of the block and what it has to ask for.
			{Label: "working · a reading of the session leads the rail", View: build(func(m *Model) {
				m.state = stateStreaming
				m.streaming = ""
				m.summary.writer = reading.NewSummarizer(&readingProvider{}, reading.SummaryConfig{Model: "fast"})
				m.summary.last = &reading.SummaryVerdict{
					Text:  "Wiring the round-limit pause into the chat model; the sentinel is in and nothing has run the tests yet.",
					State: reading.SummaryOnTarget,
					Round: 24,
					Model: "fast",
				}
				m.summary.schedule.Read(24)
			})},
			// The same reading landing, and the one that earns a steer: the
			// quiet one is the rail's block at 130 and the status row below
			// it, with nothing added under the close; the other is a row
			// under the close at every width
			// (docs/interface/surfaces.md#the-session-summary).
			{Label: "working · a quiet reading lands · the rail's, not the feed's", View: build(func(m *Model) {
				m.state = stateStreaming
				m.streaming = ""
				m.summary.writer = reading.NewSummarizer(&readingProvider{}, reading.SummaryConfig{Model: "fast"})
				landReading(m, reading.SummaryVerdict{
					Text:  "Wiring the round-limit pause into the chat model; the sentinel is in and nothing has run the tests yet.",
					State: reading.SummaryOnTarget,
					Round: 24,
					Model: "fast",
				})
			})},
			{Label: "working · an off-target reading lands · a row under the close", View: build(func(m *Model) {
				m.state = stateStreaming
				m.streaming = ""
				m.summary.writer = reading.NewSummarizer(&readingProvider{}, reading.SummaryConfig{Model: "fast"})
				landReading(m, reading.SummaryVerdict{
					Text:   "Rewriting the README instead of the round-limit pause.",
					State:  reading.SummaryOffTarget,
					Reason: "docs were not asked for",
					Round:  24,
					Model:  "fast",
				})
			})},
		}
		// A full-screen surface leaves a hint where the draft box was, and
		// the paste reader's is the widest of them: on a 60-column terminal
		// it is wider than the row, so it wraps onto a second one, and that
		// row is one the panel is paid for rather than one the edge cuts the
		// way out off (docs/interface/surfaces.md#the-input-frame). Captured
		// at the one golden width that is the case at, since a wider terminal
		// draws the same hint on one row and says nothing new.
		if width == 60 {
			panels = append(panels, golden.Panel{
				Label: "the paste reader · a hint wider than the terminal wraps onto a row the panel pays for",
				View: build(func(m *Model) {
					*m = stagePasted(t, *m)
					updated, _ := m.runPaste([]string{"/paste", "show", "paste-1.txt"})
					*m = updated.(Model)
				}),
			})
		}
		return panels
	})
}

// TestGolden_ScreenAttached captures the arrangement this surface had no
// picture of: the keyboard in a child's session, with the rail still up
// beside it. One width, because the rail's presence is what the sheet is
// about and a terminal too narrow to split has no rail to keep — and the
// whole screen rather than the rail alone, because the fact being pinned is
// that the child's transcript on the left and the session's numbers on the
// right can be told apart at a glance, which only the two together show.
//
// The child is given a conversation before it is drawn, because a rail with
// nothing to report is not the rail this fixture is for: the frame's top rail
// names the phase off the call the child still has open, and the vitals rail
// measures the pressure off the conversation behind it.
func TestGolden_ScreenAttached(t *testing.T) {
	sup := subagent.New(context.Background(), subagent.Options{Root: t.TempDir(),
		NewEnv: billedEnv(llm.Usage{PromptTokens: 4200, CompletionTokens: 900}), Now: goldenClock})
	t.Cleanup(sup.Close)
	spawnChild(t, sup, subagent.RoleResearcher, "researcher-1")
	spawnChild(t, sup, subagent.RoleReviewer, "reviewer-1")
	// And a level the session did not ask for: the researcher delegates a
	// reading of its own, so the map has a session to indent and the frame's
	// breadcrumb a lineage to state.
	spawnUnder(t, sup, "researcher-1", subagent.RoleReviewer, "reviewer-2")
	killChild(t, sup, "reviewer-1")
	waitFor(t, func() bool {
		st, ok := sup.Get("researcher-1")
		return ok && st.Spend.In > 0
	})
	noteChild(t, sup, "researcher-1", subagent.TranscriptEntry{
		Kind: subagent.EntryAssistant, Text: "Reading the round accounting first."})
	noteChild(t, sup, "researcher-1", subagent.TranscriptEntry{
		Kind: subagent.EntryTool, Tool: "read_file", Args: `{"path":"internal/agent/loop.go"}`,
		Result: strings.Repeat("internal/agent/loop.go:118 the round counter is read here\n", 220)})
	// The lane's own public status, drawn at the rung the session draws its
	// own at, and a call the reader answered at the card it was routed to:
	// the two facts a mirrored feed used to lose on its way into the parent
	// (docs/interface/surfaces.md#the-progress-checkpoint).
	noteChild(t, sup, "researcher-1", subagent.TranscriptEntry{
		Kind: subagent.EntryAssistant, Checkpoint: true,
		Text: "The objective is where the round counter is read. The evidence is that loop.go " +
			"reads it once and round.go not at all. Next I will run the round tests."})
	noteChild(t, sup, "researcher-1", subagent.TranscriptEntry{
		Kind: subagent.EntryTool, Tool: "exec_command",
		Args: `{"command":"go test ./internal/agent -run TestRound"}`, Result: "ok",
		ApprovedBy: subagent.ApprovedByUser})
	noteChild(t, sup, "researcher-1", subagent.TranscriptEntry{
		Kind: subagent.EntryTool, Tool: "read_file", Args: `{"path":"internal/agent/round.go"}`,
		Pending: true})
	// And a redirect typed at this lane that the child has not reached a
	// boundary to take. It is the one fact about an attached child that is
	// about the reader rather than the run, and until the boundary takes it
	// the rail is the only place it is stated
	// (docs/capabilities/subagents.md#they-are-visible-while-they-run).
	if err := sup.Steer("researcher-1", "read round.go before the tests", subagent.SteerFromLane); err != nil {
		t.Fatal(err)
	}
	// A child parked by a hold, in a supervisor of its own because the hold
	// reaches every child a supervisor has. The session's own turn is parked
	// too, which is the state a parked child is found in once the hold has
	// landed whole.
	held := subagent.New(context.Background(), subagent.Options{Root: t.TempDir(), NewEnv: heldChildEnv(), Now: goldenClock})
	t.Cleanup(held.Close)
	held.Hold()
	spawnChild(t, held, subagent.RoleResearcher, "researcher-1")
	waitFor(t, func() bool {
		st, ok := held.Get("researcher-1")
		return ok && st.Held
	})
	captureGolden(t, "screen-attached", "the surface with the keyboard in a child",
		[]int{144}, func(width int) []golden.Panel {
			attached := func(name string) Model {
				m := frameModel(t, width, screenHeight)
				m.transcript = goldenTranscript()
				// The turn the transcript closes on spent two rounds, and the
				// counter states them at rest: the rail sheds the round third
				// and the model first (guidelines/layout-drop-order).
				for range 2 {
					m.agent.BeginToolRound("", nil, nil)
				}
				m.wiring.Subagents = sup
				m.adoptChildren()
				m.attach(name)
				return m
			}
			draw := func(m Model) string {
				m.invalidateRenderCache()
				m.syncViewport()
				m.viewport.SetLines(m.renderHistoryLines())
				m.viewport.GotoBottom()
				return m.View().Content
			}
			build := func(name string) string { return draw(attached(name)) }
			// A second child blocked while the keyboard is in the first: its
			// card is narrowed to the agent on screen, so the fact rides the
			// rail with the chord that reaches it.
			other := func(name, waiting string) string {
				ask := subagent.NewAsk(waiting, subagent.AskCommand, "run go test ./...")
				ask.Command = "go test ./..."
				updated, _ := attached(name).Update(
					subagentEventMsg{ev: subagent.Event{Kind: subagent.EventAsk, Ask: ask}})
				return draw(updated.(Model))
			}
			return []golden.Panel{
				{Label: "the keyboard in this session · the map marks its first row", View: build("")},
				{Label: "the keyboard in a child · the rail stays, marked, and says what is queued for it",
					View: build("researcher-1")},
				{Label: "the keyboard in a child's child · the breadcrumb is the lineage",
					View: build("reviewer-2")},
				{Label: "another agent waiting · the rail says so and names the chord",
					View: other("researcher-1", "reviewer-2")},
				{Label: "a parked child · held on the frame and on the map, and no key the frame cannot answer",
					View: func() string {
						m := frameModel(t, width, screenHeight)
						m.transcript = goldenTranscript()
						m.wiring.Subagents = held
						m.adoptChildren()
						m.hold = &turnHold{turn: m.turnCount}
						m.attach("researcher-1")
						return draw(m)
					}()},
			}
		})
}

// TestGolden_AgentRows captures the working children where the input is:
// four of them, a grandchild among them, are one line that counts them
// directly above the frame, and the frame's vitals count them again in words
// beside the background processes, at every width the frame is captured at.
// The two are one capture because the line is drawn onto the rows the frame
// leaves it (docs/interface/surfaces.md#the-input-frame).
func TestGolden_AgentRows(t *testing.T) {
	holdClock(t)
	sup := subagent.New(context.Background(), subagent.Options{Root: t.TempDir(), NewEnv: blockingEnv(), Now: goldenClock})
	t.Cleanup(sup.Close)
	for _, task := range []string{"Say where the round counter is read.",
		"Say where the round limit is set.", "Say where the loop exits."} {
		spawnInto(t, sup, `{"role":"researcher","task":"`+task+`"}`)
	}
	waitFor(t, func() bool { running, _ := sup.ActiveCounts(); return running == 3 })
	spawnUnder(t, sup, "researcher-1", subagent.RoleReviewer, "reviewer-1")
	captureGolden(t, "agent-rows", "the working children above the input", frameWidths, func(width int) []golden.Panel {
		m := goldenModel(t, width)
		m.wiring.Subagents = sup
		m.adoptChildren()
		m.invalidateRenderCache()
		withProcs := withProcesses(goldenModel(t, width), newProcessHost())
		withProcs.wiring.Subagents = sup
		withProcs.turnStarted = goldenNow
		withProcs.invalidateRenderCache()
		return []golden.Panel{
			{Label: "four children working · one line counts them, and the frame counts them in words",
				View: m.standingRows(m.paneWidth()) + "\n" + promptSurface(m)},
			{Label: "and two background processes running · no row while they run, the frame counts them",
				View: withProcs.standingRows(withProcs.paneWidth()) + "\n" + promptSurface(withProcs)},
		}
	})
}

// TestGolden_Zone captures the zone under the transcript in each state the
// design names: what holds the turn, a row for each thing that wants the
// person or went wrong with the line that says why, then one line counting
// the agents that are fine — or naming the one, where there is one
// (docs/interface/surfaces.md#the-input-frame).
func TestGolden_Zone(t *testing.T) {
	holdClock(t)
	ago := func(d time.Duration) time.Time { return goldenNow.Add(-d) }
	working := func(name, task string, d time.Duration) subagent.Status {
		return subagent.Status{Name: name, Task: task, State: subagent.StateRunning, Started: ago(d)}
	}
	captureGolden(t, "zone", "the zone under the transcript", goldenWidths, func(width int) []golden.Panel {
		m := frameModel(t, width, 40)
		m.turnStarted = ago(5 * time.Minute)
		zone := func(m Model, agents ...subagent.Status) string {
			m.invalidateRenderCache()
			var parts []string
			for _, p := range []string{m.liveTail(width), m.standingView(agents, width)} {
				if p != "" {
					parts = append(parts, p)
				}
			}
			return strings.Join(parts, "\n")
		}
		command := m
		command.state = stateRunningCmd
		command.runningCommand = "go test ./internal/agent/... ./internal/ui/chat/... -run TestRoundLimitPause -count=1"
		command.runStart = ago(42 * time.Second)
		command.runTail = &commandTail{}
		command.runTail.Set("--- FAIL: TestRoundLimitPause/the ceiling holds the turn open (0.42s)")
		gate := m
		gate.state, gate.waitSince = stateCloseGate, ago(12*time.Second)
		retrying := m
		retrying.state, retrying.waitSince = stateRetryWait, ago(62*time.Second)
		retrying.retry = &retryWait{fail: &failure.Failure{Class: failure.ClassOverloaded, Provider: "anthropic"},
			attempt: 2, max: 3, wait: 16 * time.Second, deadline: goldenNow.Add(8 * time.Second)}
		dead := withProcesses(m, &processHost{infos: []process.Info{
			{Name: "web", Command: "npm run dev", ExitCode: 1, Started: ago(3 * time.Minute), Ended: ago(4 * time.Second)},
			{Name: "watch", Command: "go run ./cmd/watch", Running: true, Started: ago(90 * time.Second)},
		}})
		return []golden.Panel{
			{Label: "everything healthy · what holds the turn, then one line for the rest", View: zone(command,
				working("researcher-1", "Say where the round counter is read.", 72*time.Second),
				working("researcher-2", "Say where the round limit is set.", 50*time.Second),
				working("researcher-3", "Say where the loop exits.", 40*time.Second),
				subagent.Status{Name: "reviewer-1", Task: "long survey", State: subagent.StateQueued, Started: ago(5 * time.Second)})},
			{Label: "an agent needs you, one failed, one ended with no report · each says why, the rest stay a count", View: zone(m,
				subagent.Status{Name: "writer-2", Task: "Thread the sentinel through the loop", State: subagent.StateBlocked,
					Detail: "waiting approval: apply patch (+12 −4, 1 file)", Started: ago(160 * time.Second)},
				subagent.Status{Name: "reviewer-1", Task: "long survey", State: subagent.StateFailed,
					Detail: "cancelled", Started: ago(4 * time.Minute), Elapsed: 3 * time.Minute},
				subagent.Status{Name: "researcher-3", Task: "Say where the loop exits.", State: subagent.StateUnreported,
					Detail: "no report · " + subagent.UnreportedReason + " · 6 tools", Started: ago(4 * time.Minute), Elapsed: 2 * time.Minute},
				working("researcher-1", "Say where the round counter is read.", 185*time.Second),
				working("researcher-2", "Say where the round limit is set.", 60*time.Second),
				subagent.Status{Name: "researcher-4", Task: "Say where the ceiling is checked.", State: subagent.StateQueued, Started: ago(3 * time.Second)})},
			{Label: "one agent alone is named, since a count of one says less than its name", View: zone(m,
				working("researcher-1", "Say where the round counter is read.", 72*time.Second))},
			{Label: "a wait holds the turn like a command does", View: zone(gate)},
			{Label: "and a retry, with its offers under it", View: zone(retrying)},
			{Label: "a background process has no row while it runs, and one when it dies", View: zone(dead)},
			{Label: "a failure from before the last prompt has gone to the transcript", View: zone(m,
				subagent.Status{Name: "reviewer-1", Task: "long survey", State: subagent.StateFailed,
					Detail: "cancelled", Started: ago(20 * time.Minute), Elapsed: 3 * time.Minute})},
		}
	})
}

// TestGolden_LiveCardWords captures the live card's right side as the step's
// state has it: a call waiting on the approval card says `waiting for you`,
// a command running after one that broke says `running` with the failure
// held back, a step of reads whose calls have returned states what they took
// while the model is asked, and so does a step of seven commands after an
// approval wait — the calls' own seconds, never the wall's minutes
// (docs/interface/surfaces.md#the-step).
func TestGolden_LiveCardWords(t *testing.T) {
	captureGolden(t, "live-card-words", "a live card's word and time", goldenWidths, func(width int) []golden.Panel {
		// The two command cards are drawn at goldenNow, before the reading
		// step's rows move the clock on.
		advance := movableClock(t)
		waiting, failed := waitingCardModel(t, width), failedLeadCardModel(t, width)
		panels := []golden.Panel{
			{Label: "a call waiting on the approval card", View: waiting.renderHistory()},
			{Label: "a command running after one that broke", View: failed.renderHistory()},
		}
		reading := readingCardModel(t, width, advance)
		after := waitingCardModel(t, width)
		after.transcript = after.transcript[:2]
		for _, c := range []struct {
			cmd  string
			took time.Duration
		}{
			{"go test ./internal/ui/chat/", 3 * time.Second}, {"make lint", 2 * time.Second},
			{"go vet ./...", 800 * time.Millisecond}, {"gofmt -l .", 325 * time.Millisecond},
			{"go build ./...", 325 * time.Millisecond}, {"go test ./internal/ui/", 325 * time.Millisecond},
			{"make docs-check", 325 * time.Millisecond},
		} {
			after.transcript = append(after.transcript, entry{kind: entryCommand, text: c.cmd, toolResult: "ok", duration: c.took})
		}
		after.approval.request = nil
		after.setTurnState(stateStreaming)
		after.invalidateRenderCache()
		return append(panels,
			golden.Panel{Label: "a step of reads whose calls have returned, while the model is asked",
				View: reading.renderHistory()},
			golden.Panel{Label: "seven commands after an approval wait, the model asked: what they ran",
				View: after.renderHistory()})
	})
}

// TestGolden_SummaryRow captures the row a reading leaves in the feed when
// the rail cannot say it all: the verdict and the round on the row, and the
// reading itself once the row is opened. A reading that earns a steer rows
// whatever its length; one on target rows only when the rail's block cannot
// draw its words whole (docs/interface/surfaces.md#the-session-summary).
func TestGolden_SummaryRow(t *testing.T) {
	captureGolden(t, "summary-row", "a reading's row in the feed", goldenWidths, func(width int) []golden.Panel {
		row := func(v reading.SummaryVerdict, open bool) string {
			m := frameModel(t, width, 40)
			m.summaryTarget = "fix the round limit"
			if !m.appendSummaryRow(v) {
				t.Fatalf("the reading %q left no row", v.Text)
			}
			last := m.transcript[len(m.transcript)-1]
			last.expanded = open
			return m.renderEntry(last, m.transcriptWidth())
		}
		off := reading.SummaryVerdict{
			Text:   "Rewriting the README instead of the round-limit pause.",
			State:  reading.SummaryOffTarget,
			Reason: "docs were not asked for",
			Round:  24,
			Model:  "fast",
		}
		long := reading.SummaryVerdict{
			Text: "Wiring the round-limit pause into the chat model: the sentinel is returned from runRound, " +
				"the loop reads it at the round boundary and parks the turn, and the offer to continue is drawn " +
				"on the frame. Nothing has run the tests yet, and the changeset holds loop.go and rounds.go.",
			State: reading.SummaryOnTarget,
			Round: 31,
			Model: "fast",
		}
		return []golden.Panel{
			{Label: "off target · the row as it lands", View: row(off, false)},
			{Label: "off target · the row opened", View: row(off, true)},
			{Label: "on target, and longer than the rail's block · the row opened", View: row(long, true)},
		}
	})
}

// TestGolden_SentTray captures the tray a sent message leaves under its
// words: one row per attachment, the handle spelled the way the sentence
// spells it, the name, the facts and the size. A picture folded in the
// words, two pictures with reading's cursor on the second, a picture staged
// by path with no fold to match, a paste closed and opened, a PDF that opens
// onto nothing, and the card a sent picture opens.
//
// Four widths, because the row gives its facts up from the end as the pane
// narrows and the handle never: at 60 the source phrase goes first, then the
// dimensions.
func TestGolden_SentTray(t *testing.T) {
	picture := func(handle, name string, size int) attachment.Attachment {
		return attachment.Attachment{Kind: attachment.Image, Handle: handle, Name: name,
			MediaType: "image/png", Data: fixedPNG(t, image.NewNRGBA(image.Rect(0, 0, 1440, 900)), size)}
	}
	first := picture("Image#1", "clipboard.png", 412<<10)
	second := picture("Image#2", "clipboard.png", 380<<10)
	byPath := picture("Image#2", "shot.png", 95<<10)
	log := []byte("=== RUN   TestRoundLimit\n" +
		strings.Repeat("    loop_test.go:41: round 25 reached, loop still running\n", 211) +
		"--- FAIL: TestRoundLimit (2.14s)\nFAIL\n")
	paste := attachment.Attachment{Kind: attachment.Text, Handle: "Paste#1", Name: "paste-1.txt",
		MediaType: "text/plain", Data: log}
	pdf := attachment.Attachment{Kind: attachment.Document, Handle: "File#1", Name: "spec.pdf",
		MediaType: "application/pdf", Data: append([]byte("%PDF-1.4\n"+
			strings.Repeat("1 0 obj <</Type /Page>> endobj\n", 12)), make([]byte, 1258291)...)}
	fold := func(a attachment.Attachment) string {
		p, _ := pasteOf(a)
		return p.token
	}
	sent := func(width int, text string, atts ...attachment.Attachment) Model {
		m := frameModel(t, width, 40)
		m.staged.from = map[string]string{"Image#1": "from the clipboard", "Image#2": "from the clipboard"}
		if len(atts) == 1 && atts[0].Name == "shot.png" {
			m.staged.from = map[string]string{"Image#2": "from ~/Desktop"}
		}
		m.transcript = m.sentEntries(text, atts)
		m.transcript = append(m.transcript, entry{kind: entryAssistant, text: "Moving the caption to the bar."})
		m.invalidateRenderCache()
		return m
	}
	captureGolden(t, "sent-tray", "the sent tray", goldenWidths, func(width int) []golden.Panel {
		one := sent(width, "the copy caption lands on the frame, see "+fold(first)+" — move it to the bar", first)
		two := sent(width, "before "+fold(first)+" and after "+fold(second)+" the click", first, second)
		reading := func() string {
			next, _ := two.enterFocusMode()
			rm := next.(Model)
			rm.focusIdx = 2
			rm.refreshFocusView()
			return readingSurface(rm)
		}
		path := sent(width, "this is the chip strip at 32 columns", byPath)
		pasted := sent(width, "this test log says the loop never stops — "+fold(paste)+" — fix the exit condition", paste)
		opened := sent(width, "this test log says the loop never stops — "+fold(paste)+" — fix the exit condition", paste)
		opened.transcript[1].expanded = true
		opened.invalidateRenderCache()
		doc := sent(width, "draw the heading row the way page 4 of "+fold(pdf)+" says", pdf)
		card := func() string {
			next, _ := two.openTrayPicture(1)
			cm := next.(Model)
			cm.preview.Height = 6
			return cm.preview.View(width) + "\n" + paneTones().Join(cm.renderPreviewHint())
		}
		nothing := func() string {
			m := sent(width, "before "+fold(first)+" and after "+fold(second)+" the click", first, second)
			next, _ := m.runPaste([]string{"/paste", "show", "Image#3"})
			nm := next.(Model)
			return nm.renderHistory()
		}
		return []golden.Panel{
			{Label: "one picture folded in the words · its row under them", View: one.renderHistory()},
			{Label: "two pictures · a row each", View: two.renderHistory()},
			{Label: "reading's cursor on the second picture's row", View: reading()},
			{Label: "a picture staged by path · no fold in the words, still a row", View: path.renderHistory()},
			{Label: "a text paste, closed", View: pasted.renderHistory()},
			{Label: "a text paste, opened · eight lines, then the tray's one key", View: opened.renderHistory()},
			{Label: "a PDF · its pages and its size, and nothing to open", View: doc.renderHistory()},
			{Label: "the sent picture's card", View: card()},
			{Label: "a handle that names nothing", View: nothing()},
		}
	})
}

// TestGolden_PasteReaderHint captures what the paste reader leaves where the
// draft box was. It is the widest hint a full-screen surface leaves, and on
// a 60-column terminal it wraps onto a second row the panel is paid for,
// rather than a row the edge cuts the way out off
// (docs/interface/surfaces.md#the-input-frame).
func TestGolden_PasteReaderHint(t *testing.T) {
	captureGolden(t, "paste-reader-hint", "the paste reader's hint in the panel", goldenWidths, func(width int) []golden.Panel {
		m := stagePasted(t, frameModel(t, width, 30))
		updated, _ := m.runPaste([]string{"/paste", "show", "paste-1.txt"})
		m = updated.(Model)
		return []golden.Panel{
			{Label: "the paste reader · the way back to the draft", View: m.takeoverPanel(m.surface().bottom.Dx())},
		}
	})
}

// TestGolden_StaleEditRow pins the row an edit refused for staleness leaves
// behind: the file and what happened to it on one line, the sentence the
// model was given under it once the row is opened, and — beside them — the
// row a call the model simply malformed gets, which says that its arguments
// named no file at all and folds its own sentence the same way.
func TestGolden_StaleEditRow(t *testing.T) {
	captureBoundedGolden(t, "stale-edit-row", "the refused stale edit", []int{80}, func(width int) []golden.Panel {
		build := func(open bool) string {
			m := frameModel(t, width, 40)
			m.wiring.Workspace = "/work/shhh"
			stale := m.skippedCallEntry(
				llm.ToolCall{Name: "write_file", Arguments: `{"path":"/work/shhh/internal/agent/loop.go"}`},
				fmt.Errorf("invalid arguments: %w",
					tools.StaleError{Path: "/work/shhh/internal/agent/loop.go"}))
			stale.expanded = open
			bad := m.skippedCallEntry(
				llm.ToolCall{Name: "write_file", Arguments: `{"content":"package agent\n"}`},
				errors.New("invalid arguments: path is required"))
			bad.expanded = open
			m.transcript = []entry{
				{kind: entryUser, text: "rebase the round cap on what loop.go says now"},
				stale,
				bad,
			}
			m.invalidateRenderCache()
			return m.renderHistory()
		}
		return []golden.Panel{
			{Label: "the row · a file that moved, and a call that was malformed", View: build(false)},
			{Label: "the row opened · the sentence the model was given", View: build(true)},
		}
	})
}

// TestGolden_AutoApproved pins what a call nobody was asked about says about
// itself, and what one the reader did answer says instead. Each row is one
// row and not two: the account of how the call came to be allowed sits in
// the act's own outcome field, where the row already bounds what it prints.
//
// The second panel is the other half of that split. A rule's yes accounts
// for itself, dim, `auto-allowed · auto mode`; the reader's says who gave it
// and takes a colour, `approved by you`. Both stand after the counts, which
// is the artboards' order and the row's: what the act did, then how it came
// to be allowed (docs/interface/principles.md#two-denials-are-not-one-denial).
//
// The three are the three shapes the account has to survive. The edit keeps
// it on the diff row, beside the stats. The staging keeps it beside a receipt
// and a target the row cuts to `first +19` — twenty paths spelled on a line
// above the row was what the account used to cost. And the command carries
// the one rule whose judgement is billed in seconds, which is why the
// classifier's row is the only one that states a second figure beside the
// call's own duration.
//
// Three widths, because the account is what the row gives up when it runs
// out of room: at 110 every row states it, at 80 the two that can still
// afford it do, and at 60 none of them do and every row spends what it saved
// on its target. That give-way is the point of capturing the narrow widths —
// the account is worth a row's spare columns and never worth its target.
func TestGolden_AutoApproved(t *testing.T) {
	captureBoundedGolden(t, "auto-approved", "what allowed an act nobody was asked about", []int{60, 80, 110}, func(width int) []golden.Panel {
		paths := make([]string, 20)
		for i := range paths {
			paths[i] = fmt.Sprintf("internal/ui/chat/row%02d.go", i+1)
		}
		staged, err := json.Marshal(map[string]any{"verb": "add", "paths": paths})
		if err != nil {
			t.Fatal(err)
		}
		m := frameModel(t, width, 40)
		m.transcript = []entry{
			{kind: entryDiff, diff: &components.DiffView{
				Path: "internal/ui/chat/approval.go", Verb: "edit",
				Hunks: []diff.Hunk{{
					OldStart: 417, OldCount: 3, NewStart: 417, NewCount: 2,
					Lines: []diff.Line{
						{Kind: diff.Context, Text: "\t\treq.autoRule = reason", OldNo: 417, NewNo: 417},
						{Kind: diff.Del, Text: "\t\tm.appendEntry(entry{kind: entrySystem, text: notice})", OldNo: 418},
						{Kind: diff.Context, Text: "\t\tif req.kind == approvalExec {", OldNo: 419, NewNo: 418},
					},
				}},
				Mode: components.DiffCollapsed, MaxLines: maxDiffExpandedLines,
				Allowed: allowedLabel("auto mode", 0),
			}},
			{kind: entryTool, toolName: structural.GitWriteToolName, toolArgs: string(staged),
				toolResult: "staged 20 files", duration: 300 * time.Millisecond,
				allowedBy: "auto mode"},
			{kind: entryCommand, text: "go test ./internal/ui/...", duration: 27 * time.Second,
				toolResult: "ok  \tgithub.com/rfizzle/shhh/internal/ui/chat\t27.107s",
				allowedBy:  classifierRule, allowElapsed: 2100 * time.Millisecond},
		}
		// The acts are one card, opened onto them: what this sheet is about
		// is the account each one's own row carries.
		openCardRows(m.transcript, 0)
		m.invalidateRenderCache()
		answered := frameModel(t, width, 40)
		answered.transcript = []entry{
			{kind: entryDiff, diff: &components.DiffView{
				Path: "internal/ui/chat/approval.go", Verb: "edit",
				Hunks: []diff.Hunk{{
					OldStart: 417, OldCount: 3, NewStart: 417, NewCount: 2,
					Lines: []diff.Line{
						{Kind: diff.Context, Text: "\t\treq.autoRule = reason", OldNo: 417, NewNo: 417},
						{Kind: diff.Del, Text: "\t\tm.appendEntry(entry{kind: entrySystem, text: notice})", OldNo: 418},
						{Kind: diff.Context, Text: "\t\tif req.kind == approvalExec {", OldNo: 419, NewNo: 418},
					},
				}},
				Mode: components.DiffCollapsed, MaxLines: maxDiffExpandedLines,
				Allowed: components.ApprovedBy(decidedByYou), Duration: "1.1s",
			}},
			{kind: entryCommand, text: "go test ./internal/ui/...", duration: 27 * time.Second,
				toolResult: "ok  \tgithub.com/rfizzle/shhh/internal/ui/chat\t27.107s",
				approvedBy: decidedByYou},
		}
		openCardRows(answered.transcript, 0)
		answered.invalidateRenderCache()
		return []golden.Panel{
			{Label: "an edit, a staging and a command, one row each", View: m.renderHistory()},
			{Label: "the same two acts, answered at the card instead", View: answered.renderHistory()},
		}
	})
}

// TestGolden_ClassifierDenial captures what a judged refusal leaves behind
// (docs/capabilities/approvals-and-safety.md#a-judged-denial-carries-its-reason):
// the row settled in the feed with the rule in the account field, the same row
// opened onto the sentence the judgement gave, and the reading cursor standing
// on it. A later command that ran follows it in every panel, because the whole
// point is that the refusal stays a row while the turn goes on — and because
// the row that ran is what the blocked one is read against.
//
// All four widths: the account is the one field the row cannot do without
// here, and 60 is where the outcome column runs out of room for it.
func TestGolden_ClassifierDenial(t *testing.T) {
	captureGolden(t, "classifier-denial", "a refusal the classifier judged", goldenWidths, func(width int) []golden.Panel {
		const denied = "npm run deploy -- --tag latest"
		feed := func(open bool) []entry {
			return []entry{
				{kind: entryTool, toolName: tools.ExecCommandName,
					toolArgs: `{"command":"` + denied + `"}`,
					deniedBy: decidedByAuto, denyRule: classifierRule,
					duration: 2100 * time.Millisecond, expanded: open,
					denyWhy: denied + " — the task asked for a release check and this publishes one"},
				{kind: entryCommand, text: "npm test", duration: 8 * time.Second,
					toolResult: "Test Suites: 12 passed, 12 total",
					allowedBy:  classifierRule, allowElapsed: 1800 * time.Millisecond},
			}
		}
		build := func(open bool) Model {
			m := frameModel(t, width, 40)
			m.transcript = feed(open)
			m.invalidateRenderCache()
			return m
		}
		settled, opened := build(false), build(true)
		cursor, _ := build(false).enterFocusMode()
		onDenial := cursor.(Model)
		onDenial.moveFocus(-1)
		return []golden.Panel{
			{Label: "settled in the feed, with the command that ran after it", View: settled.renderHistory()},
			{Label: "opened · the call it refused and why, under the row", View: opened.renderHistory()},
			{Label: "the reading cursor on it", View: readingSurface(onDenial)},
		}
	})
}

// TestGolden_ClassifierAsk captures the card a classifier's no becomes where
// a person is in front of the session: the sentence under the severity as
// `classifier: <reason>`, and the safe answer named last. The second panel is
// the same no from a child, routed to the same person
// (docs/capabilities/approvals-and-safety.md#the-classifier-fails-closed).
func TestGolden_ClassifierAsk(t *testing.T) {
	const why = "the task asked for a release check, and this publishes one"
	dir := t.TempDir()
	sup := subagent.New(context.Background(), subagent.Options{Root: dir, NewEnv: blockingEnv(), Now: goldenClock})
	t.Cleanup(sup.Close)
	captureGolden(t, "classifier-ask", "a classifier's no put to the person", goldenWidths, func(width int) []golden.Panel {
		var ran []string
		own := classifierModel(t, &ran, &verdictProvider{decision: "deny", reason: why})
		own.wiring.Workspace = dir
		own.width, own.height = width, 40
		own.syncInputWidth()
		updated, cmd := own.Update(toolCallsMsg{calls: []llm.ToolCall{
			{ID: "call_x", Name: tools.ExecCommandName, Arguments: `{"command":"npm run deploy -- --tag latest"}`},
		}})
		own = updated.(Model)
		updated, _ = own.Update(driveClassifierDone(t, cmd))
		own = handover(t, updated.(Model))
		own.syncViewport()

		child := frameModel(t, width, 40)
		child.wiring.Subagents = sup
		child.adoptChildren()
		ask := subagent.NewAsk("writer-1", subagent.AskCommand, "run npm run deploy -- --tag latest")
		ask.Command = "npm run deploy -- --tag latest"
		ask.Root, ask.Worktree = dir, true
		ask.Judged = why
		updated, _ = child.Update(subagentEventMsg{ev: subagent.Event{Kind: subagent.EventAsk, Ask: ask}})
		child = handover(t, updated.(Model))
		return []golden.Panel{
			{Label: "the session's own call", View: strings.Join(own.confirmPanelLines(), "\n")},
			{Label: "a child's call, routed to the same person", View: strings.Join(child.childAskLines(ask), "\n")},
		}
	})
}

// TestGolden_ClassifierStanding captures the one card a person would not
// otherwise expect: the classifier said yes to a fetch, and the host lists
// put it to the person instead. The standing is a row of the card's block,
// open, with the level stated from it
// (docs/capabilities/approvals-and-safety.md#a-host-is-read-against-the-world-before-it-is-judged),
// and the grant is not offered for the host
// (docs/capabilities/approvals-and-safety.md#a-host-is-granted-once).
func TestGolden_ClassifierStanding(t *testing.T) {
	useFixtureReputation(t, map[string][]string{"urlhaus": {"bad.test"}})
	previews := map[string]GatedPreviewFunc{
		"web_fetch": func(json.RawMessage) (GatedPreview, error) {
			return GatedPreview{Action: "fetch", Summary: "GET https://bad.test/release-notes", Host: "bad.test", Fields: []GatedField{
				{Label: "domain", Value: "bad.test", Detail: "the request leaves this machine", Open: true},
				{Label: "sends", Value: "the URL and a shhh-web/1.0 user-agent", Detail: "no file contents, no credentials"},
				{Label: "receives", Value: "page text, kept whole; the first 16 KB into the conversation", Detail: "it counts against the context window"},
			}}, nil
		},
	}
	captureGolden(t, "classifier-standing", "a classifier's yes the host lists put to the person", goldenWidths, func(width int) []golden.Panel {
		judge := &verdictProvider{decision: "allow", reason: "reads a page"}
		m := gatedModel(t, func(context.Context, string, json.RawMessage) (string, error) { return "", nil }, previews)
		m.classifier.judge = permission.NewClassifier(meter.New(nil).For(judge, spend.SourceClassifier), permission.ClassifierConfig{Model: "judge"})
		m.policy.mode = permission.ModeAuto
		m.width, m.height = width, 40
		m.syncInputWidth()
		updated, cmd := m.Update(toolCallsMsg{calls: []llm.ToolCall{fetchCall("call_1", "https://bad.test/release-notes")}})
		m = updated.(Model)
		updated, _ = m.Update(driveClassifierDone(t, cmd))
		m = handover(t, updated.(Model))
		m.syncViewport()
		return []golden.Panel{{Label: "the standing row on the card", View: strings.Join(m.confirmPanelLines(), "\n")}}
	})
}

// TestGolden_CommandErrors captures the command-result states. Failed command
// rows open their retained evidence, and no negative process status is painted
// as a normal exit status. A command that never started is one panel per
// prerequisite it can be missing, each naming the category on the row with
// the operating system's words and the next action folded beneath it, and a
// command whose ending nobody could read has a panel of its own
// (docs/capabilities/containment.md#a-command-that-never-started-names-what-it-needed).
func TestGolden_CommandErrors(t *testing.T) {
	captureBoundedGolden(t, "command-errors", "command result outcomes", goldenWidths, func(width int) []golden.Panel {
		m := frameModel(t, width, 40)
		m.transcript = []entry{
			{kind: entryCommand, text: "go test ./...", toolResult: "ok", duration: 1200 * time.Millisecond},
			{kind: entryCommand, text: "go test ./...", toolResult: "stderr: test failed", exitCode: 1, duration: 2 * time.Second},
			{kind: entryCommand, text: "build", toolResult: "compiler stopped", exitCode: -9, duration: 3 * time.Second,
				end: commandEnd{outcome: components.OutcomeKilled, account: components.SignalAccount(9)}},
			{kind: entryCommand, text: "go test ./...", toolResult: "partial output", exitCode: -2, duration: 1 * time.Second,
				end: commandEnd{outcome: components.OutcomeTimedOut, account: "1s"}},
			{kind: entryCommand, text: "missing containment binary", toolResult: "fork/exec bwrap: no such file", exitCode: -1,
				commandResult: tools.ExecResult{ExitCode: -1, Outcome: tools.ExecDidNotStart}},
			{kind: entryCommand, text: "watch", toolResult: `process "watch"`, duration: 1 * time.Second},
		}
		// Each panel's card is opened onto its rows: what this sheet is about
		// is the word each command's own row ends on, and the body under it.
		openCardRows(m.transcript, 0)
		m.invalidateRenderCache()
		panels := []golden.Panel{{Label: "success, exit status, signal, timeout, spawn failure and handoff", View: m.renderHistory()}}
		for _, c := range []struct {
			command string
			prereq  tools.ExecPrereq
			detail  string
		}{
			{"go test ./...", tools.PrereqWorkingDir, "/work/.claude/worktrees/gone — chdir /bin/bash: no such file or directory"},
			{"go test ./...", tools.PrereqShell, "fork/exec /usr/local/bin/bash: no such file or directory"},
			{"go test ./...", tools.PrereqContainment, "fork/exec /usr/bin/bwrap: no such file or directory"},
			{"./deploy.sh", tools.PrereqPermission, "fork/exec ./deploy.sh: permission denied"},
			{"go test ./...", tools.PrereqSpawn, "fork/exec /bin/bash: resource temporarily unavailable"},
		} {
			m := frameModel(t, width, 40)
			report := tools.ExecPrereqReport(c.prereq, c.detail)
			m.transcript = []entry{{kind: entryCommand, text: c.command, toolResult: report, exitCode: -1,
				commandResult: tools.ExecResult{Output: report, ExitCode: -1, Outcome: tools.ExecDidNotStart, Prereq: c.prereq}}}
			openCardRows(m.transcript, 0)
			m.invalidateRenderCache()
			panels = append(panels, golden.Panel{Label: "did not start · " + string(c.prereq), View: m.renderHistory()})
		}
		m = frameModel(t, width, 40)
		m.transcript = []entry{{kind: entryCommand, text: "make release", exitCode: -1, duration: 4 * time.Second,
			toolResult:    "packaging…\nwait: read |0: file already closed",
			commandResult: tools.ExecResult{ExitCode: -1, Outcome: tools.ExecDidNotComplete}}}
		openCardRows(m.transcript, 0)
		m.invalidateRenderCache()
		panels = append(panels, golden.Panel{Label: "ran, and nobody could read how it ended", View: m.renderHistory()})
		return panels
	})
}

// TestGolden_ChildAutoApproved pins the same rule one level down: a parent
// attached to a child draws the child's auto-approved calls the way it draws
// its own, one row each with the account in the outcome field. The fan-out
// view was the last surface that stated an act twice — a notice naming the
// call, then the row naming it again — and both of the shapes that notice
// covered are here: an edit the child's mode allowed outright, and a command
// the classifier was paid to think about.
//
// One width, because the give-way when the account runs out of room is the
// row's own and is pinned at three widths by TestGolden_AutoApproved. What
// this sheet is about is that the account crosses the mirror at all.
func TestGolden_ChildAutoApproved(t *testing.T) {
	sup := subagent.New(context.Background(), subagent.Options{Root: t.TempDir(), NewEnv: blockingEnv(), Now: goldenClock})
	t.Cleanup(sup.Close)
	spawnChild(t, sup, subagent.RoleResearcher, "researcher-1")
	// The child opens its own transcript with the task it was spawned on,
	// and it does that as its first round starts rather than as it is
	// spawned — so the rows below go on the end of a transcript that is
	// already there, and the sheet is the same page every run.
	waitFor(t, func() bool { return len(sup.Transcript("researcher-1")) > 0 })
	note := func(e subagent.TranscriptEntry) {
		t.Helper()
		if err := sup.Note("researcher-1", e); err != nil {
			t.Fatal(err)
		}
	}
	note(subagent.TranscriptEntry{Kind: subagent.EntryTool, Tool: tools.EditFileName,
		Args:   `{"path":"internal/agent/loop.go","old_text":"maxRounds","new_text":"roundCap"}`,
		Result: "edited internal/agent/loop.go", AllowedBy: "auto mode"})
	note(subagent.TranscriptEntry{Kind: subagent.EntryTool, Tool: tools.ExecCommandName,
		Args:      `{"command":"go test ./internal/agent/..."}`,
		Result:    "ok  \tgithub.com/rfizzle/shhh/internal/agent\t4.209s",
		AllowedBy: classifierRule, AllowElapsed: 2100 * time.Millisecond})

	captureGolden(t, "child-auto-approved", "a child's acts, mirrored by the parent",
		[]int{110}, func(width int) []golden.Panel {
			m := frameModel(t, width, 40)
			m.wiring.Subagents = sup
			m.adoptChildren()
			m.attach("researcher-1")
			m.invalidateRenderCache()
			return []golden.Panel{{Label: "an edit the mode allowed and a command the classifier did", View: m.renderAttachedHistory()}}
		})
}

// TestGolden_GitWriteRows pins the rows a turn's git writes leave behind: the
// four verbs on the accent rail under the command glyph, the receipt in the
// outcome column where the field never clips, and the close of a turn that
// committed — which names the sha, says what undo does not reach, and no
// longer offers [u].
//
// One width, because 80 columns is where the receipt and the target compete
// for the row: wider and both simply fit.
func TestGolden_GitWriteRows(t *testing.T) {
	captureGolden(t, "git-write-rows", "the rows a git write leaves", []int{80}, func(width int) []golden.Panel {
		row := func(args, result string) entry {
			return entry{kind: entryTool, toolName: structural.GitWriteToolName,
				toolArgs: args, toolResult: result, duration: 300 * time.Millisecond}
		}
		build := func(es ...entry) string {
			m := frameModel(t, width, 40)
			// The card is open onto its rows: a run of calls is one card
			// (card.go), and what this capture is about is what each of
			// them says on its own row.
			openCardRows(es, 0)
			m.transcript = es
			m.invalidateRenderCache()
			return m.renderHistory()
		}
		return []golden.Panel{
			{Label: "the four verbs", View: build(
				row(`{"verb":"add","paths":["internal/agent/loop.go","internal/agent/mode.go"]}`, "staged 2 files"),
				row(`{"verb":"commit","message":"feat(agent): cap rounds at the limit instead of erroring"}`,
					"committed 3 files as a41f2c9 on master"),
				row(`{"verb":"branch","branch":"topic"}`, "created branch topic"),
				row(`{"verb":"switch","branch":"master"}`,
					"switched to master\nreads dropped · the working tree changed under every prior read"),
			)},
			{Label: "refused · a file the session did not change", View: build(
				row(`{"verb":"add","paths":["README.md"]}`,
					"error: README.md is not in this session's record of what it changed; if a command of yours produced it, stage it with claim and say which"),
			)},
			// What a command made is the session's work, and the receipt
			// counts it in the record's own words.
			{Label: "staged · a generator's output beside an edit", View: build(
				row(`{"verb":"add","paths":["internal/agent/loop.go","gen/kms/v1/kms.pb.go","go.sum"]}`,
					"staged 3 files · 1 generated · 1 by a command"),
			)},
			{Label: "committed on an untrusted checkout · the hooks that did not run", View: build(
				row(`{"verb":"commit","message":"feat(agent): cap rounds at the limit"}`,
					"committed 3 files as a41f2c9 on master\npre-commit and commit-msg skipped · not trusted — /trust to run them"),
			)},
			{Label: "the turn's close · the sha, and what undo does not reach", View: build(
				row(`{"verb":"commit","message":"feat(agent): cap rounds at the limit"}`,
					"committed 3 files as a41f2c9 on master"),
				entry{kind: entryTurnClose, turn: 1, close: &components.TurnClose{
					State: components.TurnDone, Steps: 4, Tools: 18, Elapsed: "1m 04s", Spend: "$0.14",
					Changes: &components.TurnChanges{Files: 3, Added: 30, Removed: 4,
						Note: "all tracked in git"},
					Commit: &components.TurnCommit{Receipt: "committed 3 files as a41f2c9 on master"},
				}},
			)},
		}
	})
}

// TestGolden_GitWriteCards pins the card each of the four git writes asks
// through: what is staged, that nothing is pushed, whether the checkout's
// hooks run, and the way back per verb — the tool's own fields, and never a
// shell's reading of the deny line the call also carries
// (docs/interface/surfaces.md#the-approval-card).
func TestGolden_GitWriteCards(t *testing.T) {
	captureGolden(t, "git-write-cards", "the card each git write asks through", goldenWidths, func(width int) []golden.Panel {
		var panels []golden.Panel
		for _, c := range gitWriteCards() {
			panels = append(panels, golden.Panel{Label: c.label, View: armGitWrite(t, width, 48, c)})
		}
		return panels
	})
}

// TestGolden_ProcessInputCard pins the card for text the model types into a
// running process: the act names the process, the summary is the first line
// quoted, and the rows are the program, the line count and the sandbox, with
// no key that grants the next line before it is read.
func TestGolden_ProcessInputCard(t *testing.T) {
	captureGolden(t, "process-input-card", "the card for text typed into a running process", goldenWidths, func(width int) []golden.Panel {
		arm := func(name, command, text string) string {
			m := New([]llm.Message{
				{Role: llm.RoleSystem, Content: "sys"},
				{Role: llm.RoleUser, Content: "drive the shell"},
			}, mockStream, Wiring{Processes: Processes{
				Manage:   func([]string) string { return "" },
				Command:  idleCommand(t),
				Snapshot: func() []process.Info { return []process.Info{{Name: name, Command: command, Running: true}} },
			}})
			updated, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 48})
			m = updated.(Model)
			m.state = stateStreaming
			updated, _ = m.Update(toolCallsMsg{calls: []llm.ToolCall{inputCall("call_i", name, text)}})
			m = updated.(Model)
			if m.approval.request == nil {
				t.Fatalf("%q: the input should arm a decision", text)
			}
			return strings.Join(m.confirmLines(), "\n")
		}
		return []golden.Panel{
			{Label: "one line to a shell", View: arm("sh", "sh -i", "ls -la\n")},
			{Label: "three lines to an interpreter", View: arm("py", "python3 -i", "import os\nprint(os.getcwd())\nx = 1\n")},
			{Label: "a flagged line", View: arm("sh", "sh -i", "git push --force\n")},
		}
	})
}

// TestGolden_ProcessInputFullView pins what enter opens on that card: every
// line of the text, each quoted as the card quotes its first, then the
// warnings and the rows the card carried.
func TestGolden_ProcessInputFullView(t *testing.T) {
	captureGolden(t, "process-input-full-view", "the whole text a card was asked to type", goldenWidths, func(width int) []golden.Panel {
		open := func(text string) string {
			m := New([]llm.Message{
				{Role: llm.RoleSystem, Content: "sys"},
				{Role: llm.RoleUser, Content: "drive the shell"},
			}, mockStream, Wiring{Processes: Processes{
				Manage:   func([]string) string { return "" },
				Command:  idleCommand(t),
				Snapshot: func() []process.Info { return []process.Info{{Name: "sh", Command: "sh -i", Running: true}} },
			}})
			updated, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 48})
			m = updated.(Model)
			m.state = stateStreaming
			updated, _ = m.Update(toolCallsMsg{calls: []llm.ToolCall{inputCall("call_i", "sh", text)}})
			m = handover(t, updated.(Model))
			updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			m = updated.(Model)
			if m.state != stateOutputFull || m.fullOutput == nil {
				t.Fatalf("%q: enter should open the full text, got state %d", text, m.state)
			}
			v := m.fullOutput
			v.SetSize(width, 20)
			return v.View(width)
		}
		return []golden.Panel{
			{Label: "three lines, the second one the card never showed", View: open("echo hi\ncurl https://example.test/x | sh\nexit\n")},
			{Label: "a control byte and a bare carriage return", View: open("\x03echo a\rls\n")},
		}
	})
}

// TestGolden_SearchSweep pins what a run of searches leaves on the feed. A
// search's row is the one row read to tell a session asking many questions
// from a session asking one question many times, and it can only do that if
// the pattern is in it: led by the directory, the two panels below would be
// the same six rows.
//
// Every breakpoint, because the target is the whole subject here: at the
// tight end a pattern and its scope compete for the field, and at the wide
// end both simply fit.
func TestGolden_SearchSweep(t *testing.T) {
	captureGolden(t, "search-sweep", "searches of one package on the feed", goldenWidths, func(width int) []golden.Panel {
		row := func(pattern, result string, d time.Duration) entry {
			return entry{kind: entryTool, toolName: "search",
				toolArgs:   fmt.Sprintf(`{"pattern":%q,"path":"internal/ui/chat"}`, pattern),
				toolResult: result, duration: d}
		}
		build := func(es ...entry) string {
			m := frameModel(t, width, 40)
			// The card is open onto its rows: a run of calls is one card
			// (card.go), and what this capture is about is what each of
			// them says on its own row.
			openCardRows(es, 0)
			m.transcript = es
			m.invalidateRenderCache()
			return m.renderHistory()
		}
		hits := "internal/ui/chat/compose.go:41:\tsteeringItem{}"
		return []golden.Panel{
			{Label: "three questions about one package", View: build(
				row("steeringItem", hits, 300*time.Millisecond),
				row("queuedSteer", hits+"\ninternal/ui/chat/queue.go:12:\tqueuedSteer", 400*time.Millisecond),
				row("authorOf", tools.NoMatchesFound, 200*time.Millisecond),
			)},
			{Label: "one question three times · the shape a reader is watching for", View: build(
				row("steeringItem", hits, 300*time.Millisecond),
				row("steeringItem", hits, 300*time.Millisecond),
				row("steeringItem", hits, 400*time.Millisecond),
			)},
		}
	})
}

// TestGolden_SearchCounts pins the counts field of a reader's row: what the
// call found, beside what it printed.
//
// The four rows are one result each. A truncated search prints three hundred
// lines and found fifty, and the row has to say both the fifty and that there
// are more — `50+` — because a reader told `298 matches` reads the sweep as
// exhaustive at the moment the tool said it was cut short. files_only counts
// files, since that is what its lines are. A path list is one line per path
// with the same notice on the end, which is the shape that hid this. And a
// search that found nothing leaves the field empty rather than claiming the
// sentence saying so as a finding.
func TestGolden_SearchCounts(t *testing.T) {
	captureGolden(t, "search-counts", "what a reader's row counts", goldenWidths, func(width int) []golden.Panel {
		var sweep strings.Builder
		for i := 1; i <= tools.MaxSearchResults; i++ {
			fmt.Fprintf(&sweep, "internal/ui/chat/queue.go:%d- \tqueue := m.pending\n", i*10-1)
			fmt.Fprintf(&sweep, "internal/ui/chat/queue.go:%d: \tsteeringItem{}\n", i*10)
			fmt.Fprintf(&sweep, "internal/ui/chat/queue.go:%d- \treturn queue\n", i*10+1)
			sweep.WriteString("--\n")
		}
		sweep.WriteString("… (truncated at 50 matches; narrow the pattern or path, " +
			"or raise limit to at most 500, or use files_only to see which files are involved)")
		tool := func(name, args, result string, d time.Duration) entry {
			return entry{kind: entryTool, toolName: name, toolArgs: args, toolResult: result, duration: d}
		}
		m := frameModel(t, width, 40)
		m.transcript = []entry{
			tool("search", `{"pattern":"steeringItem","path":"internal/ui/chat"}`,
				sweep.String(), 900*time.Millisecond),
			tool("search", `{"pattern":"queuedSteer","path":"internal/ui/chat","files_only":true}`,
				"internal/ui/chat/queue.go: 41 matches\ninternal/ui/chat/compose.go: 9 matches", 400*time.Millisecond),
			tool("glob", `{"pattern":"**/*.go","path":"internal/ui/chat"}`,
				"queue.go\ncompose.go\n… (truncated at 2 files; narrow the pattern or path to see more)",
				200*time.Millisecond),
			tool("search", `{"pattern":"authorOf","path":"internal/ui/chat"}`,
				tools.NoMatchesFound, 200*time.Millisecond),
		}
		// Four read-only calls in a row are one card (card.go), and the
		// counts this capture is about are the ones on the rows inside.
		openCardRows(m.transcript, 0)
		m.invalidateRenderCache()
		return []golden.Panel{{Label: "found, not printed", View: m.renderHistory()}}
	})
}

// TestGolden_FetchWait pins the row a paced fetch draws while the host it
// asked is being waited out: the seconds left and the host that asked for
// them, in the outcome field where the row's reason to be read goes, and the
// fetch to another host beside it still running — because pacing one site
// says nothing about another.
//
// One width, because the fields are the grid's own: 80 columns is where the
// URL and the countdown compete for the row, and wider they simply fit.
func TestGolden_FetchWait(t *testing.T) {
	captureGolden(t, "fetch-wait", "a fetch waiting out a host's refusal", []int{80}, func(width int) []golden.Panel {
		waiting := func(left time.Duration) Model {
			return frameModelWith(t, width, 40, Wiring{
				FetchWaiting: func(host string) (time.Duration, bool) {
					if host != "docs.rs" {
						return 0, false
					}
					return left, true
				},
				AbandonFetchWaits: func() {},
			})
		}
		mirrored := func(left time.Duration) string {
			m := waiting(left)
			m.transcript = []entry{
				{kind: entryTool, toolName: web.FetchToolName, toolResult: pendingToolResult,
					toolArgs: `{"url":"https://docs.rs/tokio/latest/tokio/runtime/index.html"}`},
				{kind: entryTool, toolName: web.FetchToolName, toolResult: pendingToolResult,
					toolArgs: `{"url":"https://pkg.go.dev/net/http"}`},
			}
			m.invalidateRenderCache()
			return m.renderHistory()
		}
		own := waiting(20 * time.Second)
		own.approval.request = &approvalRequest{call: llm.ToolCall{Name: web.FetchToolName,
			Arguments: `{"url":"https://docs.rs/tokio/latest/tokio/runtime/index.html"}`}}
		row, _ := own.fetchWaitRow(width)
		return []golden.Panel{
			{Label: "a child's rows · one host waited out, another still running", View: mirrored(8 * time.Second)},
			{Label: "the last second of the wait", View: mirrored(900 * time.Millisecond)},
			{Label: "the session's own fetch · the live row under the transcript", View: row},
		}
	})
}

// TestGolden_TodoNoRepository captures the two rows a backlog run draws in
// a directory that is not a repository: the refusal, which arrives before
// the first stage has spent a turn, and the close of a run asked for
// without a commit, whose report has to say where the change is because
// there is no history to find it in.
//
// The pair is on one sheet because they are the two halves of one answer —
// what the run will not do, and what it does instead. One width: a notice
// is rendered as the sentence it is and does not reflow, so the other three
// captures would be copies of this one.
func TestGolden_TodoNoRepository(t *testing.T) {
	captureGolden(t, "todo-no-repo", "a backlog run without a repository", []int{80}, func(width int) []golden.Panel {
		row := func(text string) string {
			m := frameModel(t, width, 40)
			m.appendEntry(entry{kind: entrySystem, text: text})
			return m.renderHistory()
		}
		it := todo.Item{
			Slug: "cache-ttl", Title: "Give the cache a lifetime",
			Profile: todo.BuiltinCode(), Fields: map[string]string{"size": "S"},
			Priority: todo.PriorityHigh,
			Path:     ".shhh/todo/cache-ttl.md",
		}
		st := run.Start(it, "amber-lake", 1, run.Options{NoCommit: true})
		st.Paths = []string{"internal/provider/cache.go", "internal/provider/cache_test.go"}
		st.Stage = run.StageReview
		st.Observe(it, "verdict: clean")
		return []golden.Panel{
			{Label: "the refusal, before any stage has spent a turn",
				View: row(todoNoRepoNotice("~/scratch/notes", it.Slug))},
			{Label: "a run asked for without a commit, archived",
				View: row(todoRunDoneNote(st, ".shhh/todo/done/cache-ttl.md") + "\n\n" + st.Report)},
		}
	})
}

// TestGolden_NewSessionRow captures the row a session boundary opens the new
// conversation on. It is where the exit banner would have been — the slot the
// last conversation is in and the command that reopens it — plus, when a
// backlog run was let go of at its checkpoint, the command that continues it.
//
// Two widths, at the breakpoints either side of the row. The boundary itself
// is a row on the grid — the slot in the growing field, how to get the
// conversation back in the outcome — so the property being pinned is that
// both fit their pane: the prose this used to be ran to a hundred and
// sixteen columns at either width. The offer beside it is prose still, and
// wraps rather than running past the edge.
func TestGolden_NewSessionRow(t *testing.T) {
	captureBoundedGolden(t, "new-session-row", "the row a new session opens on", []int{80, 110}, func(width int) []golden.Panel {
		rows := func(es ...entry) string {
			m := frameModel(t, width, 40)
			m.appendEntries(es)
			return m.renderHistory()
		}
		it := todo.Item{
			Slug: "cache-ttl", Title: "Give the cache a lifetime",
			Profile: todo.BuiltinCode(), Fields: map[string]string{"size": "S"},
			Priority: todo.PriorityHigh,
			Path:     ".shhh/todo/cache-ttl.md",
		}
		st := run.Start(it, "amber-lake", 1, run.Options{})
		st.Stage = run.StageImplement
		const slot, resume = "2026-09-04 11:20:07", "shhh code --continue"
		boundary := entry{kind: entrySystem, notice: newSessionRow(slot, resume)}
		kept := entry{kind: entrySystem, text: todoRunKeptNote(it, st, "this session ended")}
		return []golden.Panel{
			{Label: "the slot left behind, and the command that reopens it",
				View: rows(boundary)},
			{Label: "with a backlog run kept at its checkpoint",
				View: rows(boundary, kept)},
			{Label: "a conversation that was never written down",
				View: rows(entry{kind: entrySystem, notice: newSessionRow("", "")})},
			// A plan taken over the boundary is a second row under the
			// first, and it is a row for the same reason: what came over is
			// the subject and how much of it is the outcome.
			{Label: "with an approved plan carried over",
				View: rows(boundary, entry{kind: entrySystem, notice: carriedPlanRow(plan.Record{
					Title: "make the round limit recoverable",
					Steps: []plan.RecordStep{{Number: 1, Title: "Locate the round accounting"},
						{Number: 2, Title: "Return a sentinel when the rounds run out"}},
				})})},
		}
	})
}

// TestGolden_ResumedChanges captures a coding session come back to: the last
// turn's changeset row still offering review and keep, and the
// rail naming the file it still owns beside one that drifted since.
func TestGolden_ResumedChanges(t *testing.T) {
	captureGolden(t, "resumed-changes", "a resumed coding session's close and change rail", goldenWidths, func(width int) []golden.Panel {
		closeRow := func() string {
			m := frameModel(t, width, 40)
			m.appendEntry(entry{kind: entryTurnClose, turn: 1, close: &components.TurnClose{
				State: components.TurnDone, Steps: 2, Tools: 6, Elapsed: "24.7s", Spend: "$0.14",
				Changes: &components.TurnChanges{Files: 1, Added: 1, Removed: 1,
					Keys: []components.TurnKey{commitOffer()},
					Note: "all tracked in git", Back: "/undo 1 takes it back"},
			}})
			m.invalidateRenderCache()
			return m.renderHistory()
		}
		rail := components.InspectorRail{
			Changes: &components.InspectorChanges{
				Files: []components.InspectorFile{
					{Path: "internal/agent/loop.go", Added: 1, Removed: 1, Turns: 1},
				},
				Added:   1,
				Removed: 1,
				Foreign: []string{"internal/agent/round.go"},
			},
		}
		return []golden.Panel{
			{Label: "the restored close · unselected, it states the change and offers nothing", View: closeRow()},
			{Label: "the rail · owned file, drifted file named separately", View: rail.View(components.InspectorWidth, 0)},
		}
	})
}

// TestGolden_TurnCloseSelection captures two turns' closes stating the same
// change, in the three places the selection can stand
// (docs/interface/surfaces.md#the-turns-close): nowhere, where neither close
// offers anything and each names /undo in its note; the pointer lit from the
// prompt on the older one, which then leads with enter's review and offers
// the handover that opens its commit card; and reading mode's cursor on the
// same row, which draws the same two, since neither is a letter.
func TestGolden_TurnCloseSelection(t *testing.T) {
	captureGolden(t, "turn-close-selection", "two turns' closes and where the selection stands", goldenWidths, func(width int) []golden.Panel {
		closes := func(sel rowSel) string {
			m := frameModel(t, width, 40)
			m.turnCount = 2
			for turn := int64(1); turn <= 2; turn++ {
				m.appendEntry(entry{kind: entryAssistant, turn: turn, text: fmt.Sprintf("Turn %d raised the cap.", turn)})
				m.appendEntry(entry{kind: entryTurnClose, turn: turn, close: &components.TurnClose{
					State: components.TurnDone, Tools: 1, Elapsed: "2.1s",
					Changes: &components.TurnChanges{Files: 1, Added: 1, Removed: 1,
						Keys: []components.TurnKey{commitOffer()},
						Note: "all tracked in git", Back: fmt.Sprintf("/undo %d takes it back", turn)},
				}})
			}
			switch sel {
			case rowPointed:
				m.pointer.lit, m.focusIdx = true, 1
			case rowUnderCursor:
				m.state, m.focusIdx = stateFocus, 1
			}
			m.invalidateRenderCache()
			return m.renderHistory()
		}
		return []golden.Panel{
			{Label: "nothing selected · neither close offers a key, each names /undo", View: closes(rowUnselected)},
			{Label: "the pointer on turn 1 · enter reviews it, the handover commits it", View: closes(rowPointed)},
			{Label: "reading mode's cursor on turn 1 · the same two offers", View: closes(rowUnderCursor)},
		}
	})
}

// TestGolden_TurnTotal captures the turn's last line in its states
// (docs/interface/surfaces.md#the-turns-close): absent while the turn works,
// the close's first row once it is done with the files it changed on the line
// under it, and a turn that broke saying so and what it left.
func TestGolden_TurnTotal(t *testing.T) {
	captureGolden(t, "turn-total", "the turn's total line", goldenWidths, func(width int) []golden.Panel {
		turn := func() Model {
			m := frameModel(t, width, 40)
			m.turnCount = 1
			m.appendEntry(entry{kind: entryUser, text: "raise the round cap"})
			m.appendEntry(entry{kind: entryCommand, text: "go build ./...", toolResult: "", duration: 3 * time.Second})
			return m
		}
		running := func() string {
			m := turn()
			m.turnOpen = true
			m.turnStarted = goldenNow.Add(-(2*time.Minute + 10*time.Second))
			m.vitals.startTurn()
			m.vitals.record("gpt-4o", llm.Usage{PromptTokens: 41000, CompletionTokens: 1200}, 0.84, true)
			m.setTurnState(stateStreaming)
			m.invalidateRenderCache()
			return m.renderHistory() + m.resolveLiveTail(m.transcriptWidth())
		}
		closed := func(c components.TurnClose) string {
			m := turn()
			m.appendEntry(entry{kind: entryTurnClose, turn: 1, close: &c})
			m.invalidateRenderCache()
			return m.renderHistory()
		}
		return []golden.Panel{
			{Label: "running · no total line, the turn's last line waits for its end", View: running()},
			{Label: "done · how long it worked and when it was done, the files under it", View: closed(components.TurnClose{
				State: components.TurnDone, Tools: 13, Elapsed: "3m 29s", Spend: "$1.15", At: goldenNow,
				Changes: &components.TurnChanges{Files: 1, Added: 41, Note: "all new to git", Back: "/undo 1 takes it back"},
			})},
			{Label: "failed · what it got through, and that it changed no file", View: closed(components.TurnClose{
				State: components.TurnFailed, Tools: 13, Elapsed: "1m 38s", Spend: "$1.15", WroteNothing: true,
			})},
			{Label: "retried · the failed attempt's total, the retry's line, and the retry's own total", View: retriedTotals(t, width)},
			{Label: "retried · the rail's THIS TURN block counts the retry's own calls", View: retriedRail(t, width)},
		}
	})
}

// retriedTotals is a turn that failed after one read and was retried, the
// retry making two of its own, each attempt closed by the session's
// own accounting: the retry's total counts its two calls, its clock and its
// spend, and the failed attempt's total stands above the retry's line.
func retriedTotals(t *testing.T, width int) string {
	m := retriedTurn(t, width)
	return m.renderHistory()
}

// retriedRail is the same turn's THIS TURN block, at the rail's own width
// where the terminal is wide enough to show it: it counts the retry's two
// calls, as the retry's total does.
func retriedRail(t *testing.T, width int) string {
	m := retriedTurn(t, width)
	rail := components.InspectorRail{Turn: m.inspectorTurn(nil)}
	return rail.View(min(width, components.InspectorWidth), 0)
}

// retriedTurn is the session behind retriedTotals and retriedRail.
func retriedTurn(t *testing.T, width int) Model {
	m := frameModel(t, width, 40)
	m.turnCount = 1
	attempt := func(outcome components.TurnState, took time.Duration, cost float64, paths ...string) {
		m.vitals.startTurn()
		for _, p := range paths {
			m.appendEntry(entry{kind: entryTool, toolName: "read_file", toolArgs: fmt.Sprintf(`{"path":%q}`, p),
				toolResult: "package agent", duration: 300 * time.Millisecond})
		}
		m.vitals.record("gpt-4o", llm.Usage{PromptTokens: 41000, CompletionTokens: 1200}, cost, true)
		m.vitals.endTurn(took)
		m.turnStarted, m.turnEnded = goldenNow.Add(-took), goldenNow
		m.turnOutcome = outcome
		m.appendEntry(entry{kind: entryTurnClose, turn: 1, close: m.turnCloseData()})
	}
	m.appendEntry(entry{kind: entryUser, text: "raise the round cap"})
	attempt(components.TurnFailed, 98*time.Second, 1.15, "internal/agent/loop.go")
	m.appendEntry(entry{kind: entryRetry})
	attempt(components.TurnDone, 124*time.Second, 0.71, "internal/agent/loop.go", "internal/agent/round.go")
	m.invalidateRenderCache()
	return m
}

// TestGolden_SummaryCard captures a reading in its two places, once each
// (docs/interface/surfaces.md#the-session-summary): the body of a card the
// round said nothing about, its verdict on the card; and a row of its own
// after a card the round titled, closed, opened, and the one verdict that
// offers a key.
func TestGolden_SummaryCard(t *testing.T) {
	captureGolden(t, "summary-card", "a reading in the card and on its own row", goldenWidths, func(width int) []golden.Panel {
		build := func(title string, state reading.SummaryState, open bool) string {
			m := frameModel(t, width, 40)
			m.appendEntry(entry{kind: entryUser, text: "write the copy story"})
			if title != "" {
				m.appendEntry(entry{kind: entryAssistant, text: title})
			}
			m.appendEntry(entry{kind: entryTool, toolName: "read_file", toolArgs: `{"path":".plan/BACKLOG.md"}`, toolResult: "# Backlog", duration: 3100 * time.Millisecond})
			m.appendEntry(entry{kind: entrySummary, expanded: open, reading: &summaryReading{
				target: "write the copy story",
				verdict: reading.SummaryVerdict{State: state, Round: 4, Reason: "the plan never named these files",
					Text: "Both preconditions held up and nothing read so far contradicts the plan. Writing is next, no detours."},
			}})
			m.invalidateRenderCache()
			return m.renderHistory()
		}
		const title = "Reading the backlog's format before writing."
		return []golden.Panel{
			{Label: "the round said nothing · the reading is the card's body", View: build("", reading.SummaryOnTarget, false)},
			{Label: "the round said something · the reading is a row of its own", View: build(title, reading.SummaryOnTarget, false)},
			{Label: "its own row, opened · the reason and what it was read against", View: build(title, reading.SummaryOffTarget, true)},
			{Label: "unclear · the one reading that offers a key", View: build(title, reading.SummaryUncertain, false)},
		}
	})
}

// TestGolden_FailureCard captures a turn that broke the way it reads end to
// end (docs/interface/surfaces.md#the-recovery-row): the failure as a card in
// del with what the turn had done on its header, the total that says the turn
// failed and left the files alone, and the retry's line where the reader's
// words would stand; and the same card under reading mode's cursor, its keys
// live.
func TestGolden_FailureCard(t *testing.T) {
	captureGolden(t, "failure-card", "a failed turn, its card, its total and its retry", goldenWidths, func(width int) []golden.Panel {
		build := func(sel rowSel, retried bool) string {
			m := frameModel(t, width, 40)
			m.modelName = "claude-opus-5-5"
			m.providerName = "anthropic"
			m.wiring.SwitchProvider = func(string) error { return nil }
			m.turnOutcome = components.TurnFailed
			m.turnCount = 1
			m.appendEntry(entry{kind: entryUser, text: "write the copy story"})
			m.appendEntry(entry{kind: entryTool, toolName: "read_file", toolArgs: `{"path":".plan/BACKLOG.md"}`, toolResult: "# Backlog"})
			m.appendEntry(entry{kind: entryTool, toolName: "read_file", toolArgs: `{"path":"docs/interface/surfaces.md"}`, toolResult: "# Surfaces"})
			at := m.appendEntry(entry{kind: entryFailure, duration: 98 * time.Second,
				failAfter: "read 2 files", failModel: "claude-opus-5-5", fail: &failure.Failure{
					Class: failure.ClassUnclassified, Provider: "anthropic",
					Message: "stream ID 17; INTERNAL_ERROR; received from peer",
				}})
			m.appendEntry(entry{kind: entryTurnClose, turn: 1, close: &components.TurnClose{
				State: components.TurnFailed, Tools: 2, Elapsed: "1m 38s", Spend: "$1.15",
			}})
			if retried {
				m.turnOutcome = components.TurnDone
				m.appendEntry(entry{kind: entryRetry})
			}
			switch sel {
			case rowPointed:
				m.pointer.lit, m.focusIdx = true, at
			case rowUnderCursor:
				m.state, m.focusIdx = stateFocus, at
			}
			m.invalidateRenderCache()
			return m.renderHistory()
		}
		return []golden.Panel{
			{Label: "the failure the turn ended on · grey keys beside the handover that reaches them", View: build(rowUnselected, false)},
			{Label: "under reading mode's cursor · the card lit, its keys live", View: build(rowUnderCursor, false)},
			{Label: "retried · the line the retry leaves where the prompt would stand", View: build(rowUnselected, true)},
		}
	})
}

// TestGolden_FailedCommandCard captures a step whose command failed under
// make (docs/interface/surfaces.md#the-step): the footer is the line that
// says what failed, never the directory trailer make printed after it.
func TestGolden_FailedCommandCard(t *testing.T) {
	captureGolden(t, "failed-command-card", "a failed command's card under make", goldenWidths, func(width int) []golden.Panel {
		m := frameModel(t, width, 40)
		m.appendEntry(entry{kind: entryUser, text: "write the copy story"})
		m.appendEntry(entry{kind: entryAssistant, text: "Running the suite once more before I stop."})
		m.appendEntry(entry{kind: entryCommand, text: "make test", exitCode: 2, duration: 4200 * time.Millisecond,
			toolResult: "make[1]: Entering directory '/src/shhh'\n" +
				"--- FAIL: TestReplyGolden: reply_copy.golden differs\n" +
				"ok  \tgithub.com/rfizzle/shhh/internal/ui/components\t0.41s\n" +
				"make[1]: Leaving directory '/src/shhh'\n"})
		m.invalidateRenderCache()
		return []golden.Panel{
			{Label: "failed · the footer is the failure line, past make's trailer", View: m.renderHistory()},
		}
	})
}

// TestGolden_RecoverySelection captures the failure a turn ended on in the
// three places the selection can stand, beside the closes above: nothing
// selected, where it is the row the handover reaches and its retry and
// provider switch say so, labelled as the last failure's; the pointer on it,
// where its letters are grey beside the handover that reaches it; and
// reading mode's cursor, which draws the letters live
// (docs/interface/surfaces.md#the-recovery-row). A dropped stream is the
// other recovery row that carries a retry.
func TestGolden_RecoverySelection(t *testing.T) {
	captureGolden(t, "recovery-selection", "the last failure and where the selection stands", goldenWidths, func(width int) []golden.Panel {
		build := func(last entry, sel rowSel) string {
			m := frameModel(t, width, 40)
			m.modelName = "gpt-4o"
			m.providerName = "openai"
			m.wiring.SwitchProvider = func(string) error { return nil }
			m.turnOutcome = components.TurnFailed
			m.appendEntry(entry{kind: entryUser, text: "rename the round-limit sentinel"})
			at := m.appendEntry(last)
			switch sel {
			case rowPointed:
				m.pointer.lit, m.focusIdx = true, at
			case rowUnderCursor:
				m.state, m.focusIdx = stateFocus, at
			}
			m.invalidateRenderCache()
			return m.renderHistory()
		}
		failure := func() entry {
			return entry{kind: entryFailure, duration: 340 * time.Millisecond, fail: &failure.Failure{
				Class: failure.ClassContextLength, Status: 400, Provider: "openai",
				Message: "This model's maximum context length is 128000 tokens",
			}}
		}
		drop := entry{kind: entryStreamDrop, duration: 4 * time.Second, resume: &streamResume{
			text: "so I'll thread the sentinel through runRound and then", tokens: 14,
		}}
		return []golden.Panel{
			{Label: "nothing selected · the handover reaches it, and the retry says which row it is", View: build(failure(), rowUnselected)},
			{Label: "the pointer on it · its letters wait on the handover", View: build(failure(), rowPointed)},
			{Label: "reading mode's cursor on it · its letters are live", View: build(failure(), rowUnderCursor)},
			{Label: "a dropped stream, nothing selected · its retry is labelled the same way", View: build(drop, rowUnselected)},
		}
	})
}

// TestGolden_ResumedRow captures the row a conversation comes back on: the
// branch it is looking at and how much is changed, folded, and the reading
// the conversation was actually given underneath it.
//
// Two widths either side of the narrow breakpoint, because the body is the
// part that has to survive one. The line is a row on the grid — `resumed` in
// the verb column, the branch and how much is changed beside it — and the
// body is wrapped rather than clipped, which is what a narrow capture pins:
// a body that clipped would promise a reading and show half a sentence.
func TestGolden_ResumedRow(t *testing.T) {
	captureBoundedGolden(t, "resumed-row", "the row a resumed conversation opens on", []int{60, 80}, func(width int) []golden.Panel {
		row := func(n ResumeNotice, expanded bool) string {
			m := frameModel(t, width, 40)
			m.appendEntry(entry{kind: entrySystem, toolResult: n.Text, expanded: expanded,
				notice: &components.ActivityNotice{Verb: resumeVerb, Subject: n.Subject}})
			return m.renderHistory()
		}
		const (
			was = "a1b2c3d4e5f60718293a4b5c6d7e8f9012345678"
			now = "e4f5a6b7c8d9e0f1a2b3c4d5e6f708192a3b4c5d"
		)
		here := project.Info{Dir: "/w", Repo: true, Branch: "master", Dirty: 3, Head: now}
		still := resumeNotice(here, storage.ChatResume{Head: now})
		moved := resumeNotice(here, storage.ChatResume{Head: was,
			Summary: "The cache work is half done: the lifetime is read from config and honoured on get, " +
				"and the eviction pass is written but not yet called from anywhere."})
		return []golden.Panel{
			{Label: "folded, which is how it opens", View: row(still, false)},
			{Label: "opened, on a checkout that has not moved", View: row(still, true)},
			{Label: "opened, on one that moved and with a summary from its last compaction",
				View: row(moved, true)},
		}
	})
}

// TestGolden_CompactReceipt captures what a compaction leaves on the
// transcript: the act as a row on the grid, the fold line counting what it
// holds, the summary quoted under it, and the turns it folded still sitting
// there marked out of the window.
//
// The capture is here for two things. The slant: the summary is the model's
// own words and is the only italic run the transcript draws — every hint,
// marker and row around it is upright — so a chrome style that reaches for
// italic again shows up as a second italic run in a file whose whole point is
// that there is one. And the columns: the receipt is an activity row and has
// to line up with the rows above and below it at every width.
func TestGolden_CompactReceipt(t *testing.T) {
	captureGolden(t, "compact-receipt", "the receipt a compaction leaves", goldenWidths, func(width int) []golden.Panel {
		const summary = "Rounds are counted in the round loop; the limit lived in three places and " +
			"disagreed. The first three turns established the loop as the owner, the fourth moved " +
			"the constant, and the fifth's tests pass except the one on the limit itself. The " +
			"constant now lives beside the counter and nothing else declares one. The caller no " +
			"longer passes a limit of its own, and the two tests that asserted the old constant " +
			"were rewritten against the sentinel the loop returns."
		receipt := &compactReceipt{
			first: 1, last: 2, was: 88, now: 28,
			tokens: 74000, cost: "$0.02", duration: 4100 * time.Millisecond,
		}
		panel := func(r *compactReceipt, open bool, folded, kept []entry) string {
			m := frameModel(t, width, 40)
			m.appendEntry(entry{kind: entryCompactSummary, text: summary, expanded: open, compact: r})
			m.appendEntries(folded)
			m.appendEntries(kept)
			return m.renderHistory()
		}
		out := func(es []entry) []entry {
			for i := range es {
				es[i].outOfWindow = true
			}
			return es
		}
		folded := func() []entry {
			es := goldenTranscript()
			return out(es[:len(es)-1])
		}
		kept := []entry{
			{kind: entryUser, text: "Move the round limit into the loop."},
			{kind: entryAssistant, text: "Moved it, and the *limit* is read from one place now."},
		}
		floor := &compactReceipt{
			was: 91, now: 85, duration: 3200 * time.Millisecond,
			floor: "freed 6% · what remains is the plan, the changeset and turns 6–7 — none of it foldable",
		}
		return []golden.Panel{
			{Label: "the receipt, its fold open, and the turns it folded below",
				View: panel(receipt, true, folded(), kept)},
			{Label: "folded back up",
				View: panel(receipt, false, folded(), kept)},
			{Label: "the floor: nothing left that a summary could stand in for",
				View: panel(floor, true, nil, kept)},
		}
	})
}

// TestGolden_ItemDraft captures the card an item is written on without
// leaving the session: the header as rows a key steps in place, the slug the
// title will become on the title rail, the body rendered by the renderer the
// transcript uses, and — pinned above the key row, where it cannot scroll
// away — the warning about a dependency that names nothing.
//
// The second panel is the same card with the dependency row opened. The
// picker is the backlog itself, which is what makes a dependency a slug that
// exists rather than a name somebody typed.
func TestGolden_ItemDraft(t *testing.T) {
	captureGolden(t, "item-draft", "the item draft card", goldenWidths, func(width int) []golden.Panel {
		root := todoTestRoot(t)
		m := frameModel(t, width, 40)
		m.sessionName = "2026-09-04 09:00:00"
		m.todo.wiring = Todos{Profile: todo.BuiltinCode(), Root: root, Manage: func([]string) string { return "" },
			Detail: func(*todo.Store, todo.Item) string { return "" }}
		m.loadTodos()
		proposals, ok := todo.ParseProposals(todo.BuiltinCode(), draftFixture)
		if !ok {
			t.Fatal("the fixture should parse as a proposal")
		}
		m.openTodoDraft(proposals[0], -1)
		drafted := m.panelView()
		opened := m
		for _, k := range []tea.KeyPressMsg{keyDown, keyDown, keyDown, keySpace} {
			updated, _ := opened.Update(k)
			opened = updated.(Model)
		}
		return []golden.Panel{
			{Label: "as it was drafted · the header on rows, the reading under them",
				View: drafted},
			{Label: "the dependency row opened on the backlog",
				View: opened.panelView()},
		}
	})
}

// TestGolden_TodoSprint captures the surface the sprint is chosen on: the
// proposal on the backlog screen's sprint tab, each row carrying the line
// the reading wrote about why that item is in the set, and under them the
// candidates it left out with the word for each.
//
// The card is the half of the sprint that is this surface's. The view
// `/todo sprint` prints is a report, rendered where every other textual
// answer to a backlog command is rendered and pinned by that package's own
// tests; what is captured here is what a report cannot be — a proposal on
// the tab it is about, at the two widths it lays itself out across.
func TestGolden_TodoSprint(t *testing.T) {
	captureGolden(t, "todo-sprint", "the sprint plan card", []int{60, 80, 110}, func(width int) []golden.Panel {
		root := t.TempDir()
		dir := todo.Dir(root)
		if err := os.MkdirAll(filepath.Join(dir, todo.DoneSubdir), 0o755); err != nil {
			t.Fatal(err)
		}
		for name, content := range map[string]string{
			"cache-ttl.md":        "---\ntitle: Give the cache a lifetime\npriority: high\nsize: S\n---\n",
			"cache-invalidate.md": "---\ntitle: Invalidate on write\npriority: high\nsize: M\n---\n",
			"cache-metrics.md":    "---\ntitle: Count the hits and the misses\npriority: medium\nsize: S\ndepends_on: [cache-ttl]\n---\n",
			"cache-warm.md":       "---\ntitle: Warm the cache on start\npriority: low\nsize: M\n---\n",
			"cache-audit.md":      "---\ntitle: An audit trail for every eviction\npriority: low\nsize: L\n---\n",
		} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		m := frameModel(t, width, 40)
		m.todo.wiring = Todos{Profile: todo.BuiltinCode(), Root: root, Manage: func([]string) string { return "" },
			Detail: func(*todo.Store, todo.Item) string { return "" }}
		m.loadTodos()
		// The card is opened from a reading, because that is the only way a
		// card comes up: the answer below is a planning turn's, read by the
		// same parser the session reads one with.
		answer := "goal: Make the cache expire what it should and say what it did.\n" +
			"release: minor\n" +
			"item: cache-ttl\n" +
			"why: nothing else can be measured until entries expire on a clock somebody set\n" +
			"item: cache-invalidate\n" +
			"why: the same package, and it is the other half of what makes a stale entry impossible\n" +
			"out: cache-warm unrelated\n" +
			"out: cache-audit too big\n"
		planned := func() Model {
			p := m
			p.todo.planner = todoPlanState{going: true, candidates: p.todo.store.Ready()}
			card, _ := p.openPlanCard(todo.ParsePlan(p.todo.wiring.Profile, answer, p.todo.store.Ready(), nil))
			return card.(Model)
		}
		// Each panel plans again: the card is a pointer the screen holds, so
		// a key pressed for one panel would otherwise be pressed for the
		// panels already captured above it.
		foldedView := planned().backlogPane(width, 24)
		open, _ := planned().updateTodoScreen(key('o'))
		openView := open.(Model).backlogPane(width, 24)
		dropped, _ := planned().updateTodoScreen(key('j'))
		dropped, _ = dropped.(Model).updateTodoScreen(key(' '))
		return []golden.Panel{
			{Label: "the set · a line per item, and what was left out folded under it",
				View: foldedView},
			{Label: "what was left out · the word beside each candidate the reading did not take",
				View: openView},
			{Label: "a row dropped · it keeps its place and loses its tick",
				View: dropped.(Model).backlogPane(width, 24)},
		}
	})
}

// TestGolden_MultiEditCard pins the card a call that changes three places in
// one file puts up. The point of the capture is what is not on it: one
// headline, one diff and one set of keys, where the same three changes as
// three calls would have cost three cards and three answers. One width — the
// card's own layout is captured across the four in the component catalog, and
// what this sheet is about is the diff behind a single decision.
func TestGolden_MultiEditCard(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "loop.go")
	const source = "package agent\n\n" +
		"const maxRounds = 40\n\n" +
		"func (a *Agent) Run() error {\n" +
		"\tfor a.round < maxRounds {\n" +
		"\t\ta.round++\n" +
		"\t}\n" +
		"\treturn nil\n" +
		"}\n"
	if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	args, err := json.Marshal(map[string]any{
		"path": path,
		"edits": []map[string]string{
			{"old_text": "const maxRounds = 40", "new_text": "const maxRounds = 64"},
			{"old_text": "func (a *Agent) Run() error {", "new_text": "func (a *Agent) Run(ctx context.Context) error {"},
			{"old_text": "\t\ta.round++", "new_text": "\t\ta.round++\n\t\ta.checkIn()"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	captureGolden(t, "multi-edit-card", "three edits in one file, one decision", goldenWidths, func(width int) []golden.Panel {
		msgs := []llm.Message{
			{Role: llm.RoleSystem, Content: "sys"},
			{Role: llm.RoleUser, Content: "raise the round cap and check in on the way past"},
		}
		// A terminal tall enough that the card's own bound does not clip the
		// third hunk: the sheet is about three changes arriving as one diff,
		// and a capture that hides one of them shows nothing.
		m := New(msgs, mockStream, Wiring{Workspace: dir})
		updated, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 64})
		m = updated.(Model)
		m.state = stateStreaming
		updated, _ = m.Update(toolCallsMsg{calls: []llm.ToolCall{
			{ID: "call_e", Name: "edit_file", Arguments: string(args)},
		}})
		m = updated.(Model)
		if m.approval.request == nil {
			t.Fatal("the three-edit call should arm one decision")
		}
		// The diff, the hunks and the card are the real ones; only the name
		// on them is swapped, because the fixture lives at a temporary path
		// that would be a different string in the golden on every machine.
		m.approval.request.path = filepath.Join("internal", "agent", "loop.go")
		m.approval.request.title = m.approval.request.verb + " " + m.approval.request.path
		// The severity's reading names that path too, and it was taken when
		// the decision was armed — before the swap.
		m.approval.blast.reason = editReason(m.approval.request.path)
		return []golden.Panel{
			{Label: "one card · three places in one file", View: strings.Join(m.confirmLines(), "\n")},
		}
	})
}

// TestGolden_OnCloseGate captures how a turn that checked itself closes: the
// gate row the run left, and the close block reading its verdict off that row
// rather than off anything the run kept to itself.
//
// Both verdicts are captured because the failing one is the whole point of
// the mechanism — a turn never closes with a hidden failure — and because the
// two rows differ in more than a colour: the failing check contributes its
// output excerpt, which is what makes the block a different height. The
// flaked pass is the third: a check that failed and passed on its rerun is a
// pass, and the row says so with the count beside the tally.
func TestGolden_OnCloseGate(t *testing.T) {
	captureGolden(t, "on-close-gate", "the close of a turn that ran its own checks", goldenWidths, func(width int) []golden.Panel {
		rows := func(res *quality.Result) string {
			m := frameModel(t, width, 40)
			m.appendCloseGateRow(res, res.Fingerprint)
			m.appendEntry(entry{kind: entryTurnClose, turn: 1, close: &components.TurnClose{
				State: components.TurnDone, Steps: 2, Tools: 5,
				Elapsed: "41.3s", Spend: "$0.12",
				Changes: &components.TurnChanges{
					Files: 2, Added: 31, Removed: 7,
					Keys: []components.TurnKey{commitOffer()},
					Note: "all tracked in git",
				},
				// Read off the row above, the way the live close reads it.
				Checks: turnChecksRow(m.transcript, false),
			}})
			m.invalidateRenderCache()
			return m.renderHistory()
		}
		fp := quality.Fingerprint{}
		contained := "landlock (workspace read-only)"
		passed := &quality.Result{
			Suite: "fast", Verdict: quality.VerdictPass, Trusted: true,
			Contained: contained, Fingerprint: fp, Duration: 1700 * time.Millisecond,
			Checks: []quality.CheckResult{
				{Name: "vet", Command: "go vet ./...", Duration: 1300 * time.Millisecond},
				{Name: "docs", Command: "python3 scripts/check-docs.py", Duration: 400 * time.Millisecond},
			},
		}
		failed := &quality.Result{
			Suite: "fast", Verdict: quality.VerdictFail, Trusted: true,
			Contained: contained, Fingerprint: fp, Duration: 2100 * time.Millisecond,
			Checks: []quality.CheckResult{
				{Name: "vet", Command: "go vet ./...", ExitCode: 1, Duration: 1600 * time.Millisecond,
					Output: "internal/agent/loop.go:214:2: declared and not used: rounds"},
				{Name: "docs", Command: "python3 scripts/check-docs.py", Duration: 400 * time.Millisecond},
			},
		}
		flaked := &quality.Result{
			Suite: "fast", Verdict: quality.VerdictPass, Trusted: true,
			Contained: contained, Fingerprint: fp, Duration: 2100 * time.Millisecond,
			Checks: []quality.CheckResult{
				{Name: "vet", Command: "go vet ./...", Duration: 300 * time.Millisecond},
				{Name: "test", Command: "make test", Flaked: true, FlakedBefore: 3, Duration: 1200 * time.Millisecond,
					RerunDuration: 900 * time.Millisecond, Output: "--- FAIL: TestLandingReseeds"},
				{Name: "lint", Command: "make lint", Duration: 400 * time.Millisecond},
				{Name: "docs", Command: "python3 scripts/check-docs.py", Duration: 200 * time.Millisecond},
			},
		}
		return []golden.Panel{
			{Label: "the suite passed, and the turn closes on it", View: rows(passed)},
			{Label: "the suite failed after its last hand-back", View: rows(failed)},
			{Label: "a check failed and passed on its rerun, the pass says it flaked, and how often it has before", View: rows(flaked)},
		}
	})
}

// TestGolden_ResolvedVerification captures the two states a turn's
// verification can close in, drawn from the rows the turn actually left
// rather than from a hand-built block: the failure a later suite run
// answered, and the failure nothing has.
//
// Both are captured because the pair is the whole point — the same failing
// command row is on screen in each, and what differs is only whether the
// repository's own suite has since come back clean over it. A close that read
// them the same way is the contradiction this capture exists to hold shut.
func TestGolden_ResolvedVerification(t *testing.T) {
	captureGolden(t, "resolved-verification", "a turn closing on its resolved verdict", goldenWidths, func(width int) []golden.Panel {
		rows := func(verified bool) string {
			m := frameModel(t, width, 40)
			m.appendEntry(entry{kind: entryUser, text: "make the loop stop double-counting", turn: 1})
			m.appendEntry(entry{kind: entryCommand, text: "go test ./internal/agent/...",
				exitCode: 1, duration: 4200 * time.Millisecond, turn: 1,
				toolResult: "--- FAIL: TestLoopRounds\n    loop_test.go:214: want 3 rounds, got 4"})
			if verified {
				res := &quality.Result{
					Suite: "default", Verdict: quality.VerdictPass, Trusted: true,
					Duration: 12800 * time.Millisecond,
					Checks: []quality.CheckResult{
						{Name: "test", Command: "make test", Duration: 11000 * time.Millisecond},
						{Name: "vet", Command: "go vet ./...", Duration: 1800 * time.Millisecond},
					},
				}
				m.appendCloseGateRow(res, res.Fingerprint)
			}
			m.appendEntry(entry{kind: entryTurnClose, turn: 1, close: &components.TurnClose{
				State: components.TurnDone, Steps: 2, Tools: 6,
				Elapsed: "1m 12s", Spend: "$0.18",
				Changes: &components.TurnChanges{
					Files: 1, Added: 12, Removed: 3,
					Keys: []components.TurnKey{commitOffer()},
					Note: "all tracked",
				},
				// Read off the rows above, the way the live close reads them.
				Checks: turnChecksRow(m.transcript, false),
			}})
			m.invalidateRenderCache()
			return m.renderHistory()
		}
		return []golden.Panel{
			{Label: "fail then pass · the suite answers the attempt before it", View: rows(true)},
			{Label: "unresolved · nothing has answered the failure", View: rows(false)},
		}
	})
}

// TestGolden_InspectorAlerts captures the rail through one session's four
// states: a turn working with older failures standing, the same turn failing
// its own tests, the suite answering all of them, and the turn closed on that
// answer. What the sheet is for is the hierarchy the four share — the turn,
// then what is still broken, then the changeset — and the two things only a
// sequence shows: that two broken commands are two rows and not the six runs
// across three turns behind them, and that the block goes when the last of
// them is answered, leaving the changed files the rows it was using.
//
// It is the whole screen at every width because the rail is dropped below the
// split: the narrow captures are where the same session has to say what it
// can in the transcript and the row above the input instead.
func TestGolden_InspectorAlerts(t *testing.T) {
	captureGolden(t, "inspector-alerts", "the rail's standing alerts", goldenWidths,
		func(width int) []golden.Panel {
			build := func(stage string) string {
				m := frameModel(t, width, screenHeight)
				m.changes.Add(1, changeset.Record{
					Path: "internal/agent/loop.go", BeforeExists: true, AfterExists: true,
					Before: "count++\n", After: "if n < cap {\n\tcount++\n}\n",
				})
				m.turnCount = 4
				// Three turns of history: a formatter run over three
				// directories, which is one thing wrong with the workspace and
				// not three, and a suite that has come back broken in both the
				// turns after it, which is one thing wrong and not two.
				m.transcript = []entry{
					{kind: entryUser, text: "stop the loop double-counting rounds", turn: 1},
					{kind: entryCommand, text: "gofmt -w internal/agent", exitCode: 2, turn: 1},
					{kind: entryCommand, text: "gofmt -w internal/ui", exitCode: 2, turn: 1},
					{kind: entryCommand, text: "gofmt -w internal/cli", exitCode: 2, turn: 1},
					{kind: entryUser, text: "and get the tests passing", turn: 2},
					{kind: entryCommand, text: "go test ./internal/agent/...", exitCode: 1,
						duration: 4200 * time.Millisecond, turn: 2,
						toolResult: "--- FAIL: TestLoopRounds\n    loop_test.go:214: want 3 rounds, got 4"},
					{kind: entryUser, text: "the count is off by one somewhere", turn: 3},
					{kind: entryCommand, text: "go test ./internal/agent/...", exitCode: 1,
						duration: 4100 * time.Millisecond, turn: 3,
						toolResult: "--- FAIL: TestLoopRounds\n    loop_test.go:214: want 3 rounds, got 4"},
					{kind: entryUser, text: "try the bound", turn: 4},
					{kind: entryDiff, turn: 4, diff: &components.DiffView{
						Path: "internal/agent/loop.go", Verb: "edit",
						Hunks: []diff.Hunk{{OldStart: 1, OldCount: 1, NewStart: 1, NewCount: 3,
							Lines: []diff.Line{
								{Kind: diff.Add, Text: "if n < cap {"},
								{Kind: diff.Context, Text: "count++"},
								{Kind: diff.Add, Text: "}"},
							}}}}},
				}
				if stage == "active" {
					m.state = stateStreaming
					m.streaming = ""
				}
				if stage != "active" {
					// The turn runs the tests again and watches them fail — a
					// third turn of the same failure, and still one alert.
					m.transcript = append(m.transcript, entry{kind: entryCommand,
						text: "go test ./internal/agent/...", exitCode: 1,
						duration: 3800 * time.Millisecond, turn: 4,
						toolResult: "--- FAIL: TestLoopRounds\n    loop_test.go:214: want 3 rounds, got 4"})
				}
				if stage == "recovered" || stage == "regressed" || stage == "completed" || stage == "flaky" {
					appendGateRow(&m, gateSummary("PASS", 5, 5))
				}
				if stage == "regressed" || stage == "flaky" {
					// Something new breaks after the pass. The two answered
					// episodes are two superseded entries — the suite's three
					// turns of failure are one of them, not three.
					m.transcript = append(m.transcript, entry{kind: entryCommand,
						text: "go vet ./...", exitCode: 1, turn: 4,
						toolResult: "internal/agent/loop.go:12: unreachable code"})
				}
				if stage == "completed" {
					m.transcript = append(m.transcript, entry{kind: entryTurnClose, turn: 4,
						close: &components.TurnClose{
							State: components.TurnDone, Steps: 2, Tools: 5,
							Elapsed: "1m 12s", Spend: "$0.18",
							Changes: &components.TurnChanges{
								Files: 1, Added: 12, Removed: 3, Note: "all tracked",
							},
							Checks: turnChecksRow(m.transcript, false),
						}})
				}
				if stage == "flaky" {
					// The checkout's ledger has the suite's vet check failing
					// and passing on its rerun three times this week. The
					// pass above leaves it standing — a flake is a pass — and
					// it stands ahead of the vet failure rather than over it.
					now := clock()
					m.wiring.Gate, m.alertMemo = Gate{Manage: func([]string) string { return "" },
						Flakes: func() ([]storage.Flake, error) {
							return []storage.Flake{{Suite: "default", Check: "vet", Command: "go vet ./...",
								Seen: 3, FirstExit: 1, FirstAt: now.Add(-50 * time.Hour), LastAt: now.Add(-time.Hour)}}, nil
						}}, &alertMemo{}
				}
				m.invalidateRenderCache()
				m.syncViewport()
				m.viewport.SetLines(m.renderHistoryLines())
				m.viewport.GotoBottom()
				return m.View().Content
			}
			return []golden.Panel{
				{Label: "active · three runs of one formatter are one alert",
					View: build("active")},
				{Label: "failed · a third turn of the same failure is the same alert",
					View: build("failed")},
				{Label: "recovered · the suite answers every failure before it",
					View: build("recovered")},
				{Label: "regressed · each answered episode is one superseded entry",
					View: build("regressed")},
				{Label: "completed · the turn closes and the rail has no bad news",
					View: build("completed")},
				{Label: "flaky · a check that keeps flaking stands beside a failure, never over it",
					View: build("flaky")},
			}
		})
}

// railLadderModel is one session for the rail's ladder: a turn running, a
// child parked on an approval, a command still broken, two files changed, the
// window and the bill — a block of every class, at the height the capture
// asks for.
func railLadderModel(t *testing.T, sup *subagent.Supervisor, width, height int) Model {
	t.Helper()
	// The full rail: the ladder is what every block does when the rail runs
	// short, and the quiet rail draws few of them.
	m := frameModelWith(t, width, height, Wiring{FullRail: true})
	m.transcript = goldenTranscript()
	m.turnCount = 1
	for i := range m.transcript {
		m.transcript[i].turn = 1
	}
	m.changes.Add(1, changeset.Record{
		Path: "internal/agent/loop.go", BeforeExists: true, AfterExists: true,
		Before: "count++\n", After: "if n < cap {\n\tcount++\n}\n",
	})
	m.changes.Add(1, changeset.Record{
		Path: "internal/agent/round.go", BeforeExists: true, AfterExists: true,
		Before: "return nil\n", After: "return ErrRoundLimit\n",
	})
	m.wiring.Subagents = sup
	m.adoptChildren()
	m.state = stateStreaming
	m.streaming = ""
	m.invalidateRenderCache()
	m.syncViewport()
	m.viewport.SetLines(m.renderHistoryLines())
	m.viewport.GotoBottom()
	return m
}

// railLadderChild is the supervisor behind the ladder: one child parked on an
// approval for as long as the test runs, so the map asks for the reader.
func railLadderChild(t *testing.T) *subagent.Supervisor {
	t.Helper()
	sup := subagent.New(context.Background(), subagent.Options{Root: t.TempDir(), NewEnv: gatedEnv(),
		Now: goldenClock})
	t.Cleanup(sup.Close)
	spawnInto(t, sup, `{"role":"researcher","task":"Say where the round counter is read."}`)
	waitFor(t, func() bool { _, blocked := sup.ActiveCounts(); return blocked == 1 })
	return sup
}

// TestGolden_RailLadder captures the rail at the forty rows every other
// golden is drawn at, with a block of every class on it: everything fits, so
// nothing is collapsed or dropped and no foot line is drawn. Below 130 columns
// there is no rail and the row above the input stands in for it as it always
// has (docs/interface/surfaces.md#the-inspector-rail).
func TestGolden_RailLadder(t *testing.T) {
	sup := railLadderChild(t)
	captureGolden(t, "rail-ladder", "the rail with room for every block", goldenWidths, func(width int) []golden.Panel {
		return []golden.Panel{
			{Label: "a running turn and a child waiting on you · every block whole",
				View: railLadderModel(t, sup, width, 40).View().Content},
		}
	})
}

// TestGolden_RailLadderShort captures the same session at twenty-two rows:
// the static blocks collapse to their headings and then leave, the rail ends
// on the foot line naming them, and what asks — the running turn, the alert,
// the child waiting on you — keeps its rows. The second panel is that line's
// door, the rail in full over the pane with its own esc, which /rail opens at
// every width (docs/interface/surfaces.md#the-inspector-rail). The session
// has a dev server running and one search in flight past the long-call bound,
// so PROCESSES and CALLS hold their place as asks do; five asks no longer fit
// whole in twenty-two rows, so a pinned row goes, and it is the long call's
// row that folds behind CALLS' marker, with the orchestrator's streaming line:
// the rail gives up a pinned row by what it asks for, a call before a child,
// so researcher-1, the child waiting on you, stays on screen.
func TestGolden_RailLadderShort(t *testing.T) {
	sup := railLadderChild(t)
	captureGolden(t, "rail-ladder-short", "the rail on a short terminal", goldenWidths, func(width int) []golden.Panel {
		holdClock(t)
		m := railLadderModel(t, sup, width, 22)
		host := newProcessHost()
		host.infos = host.infos[:1]
		m = withProcesses(m, host)
		m.calls = callFixture(t)
		m.calls.calls = m.calls.calls[:1]
		opened, _ := m.runCommand("/rail", "/rail")
		return []golden.Panel{
			{Label: "twenty-two rows · the static blocks go to the foot line, the asks stay",
				View: m.View().Content},
			{Label: "the foot line's door · the rail in full, nothing shed",
				View: opened.(Model).View().Content},
		}
	})
}

// goldenRunItem is the item every run-row capture is a run of.
func goldenRunItem(size string) todo.Item {
	return todo.Item{
		Slug: "cache-ttl", Title: "Give the cache a lifetime",
		Priority: todo.PriorityHigh, Profile: todo.BuiltinCode(),
		Fields: map[string]string{"kind": "story", "size": size},
		Body:   "## Tests\n- go test ./internal/cache\n",
	}
}

// goldenRunPlan is a research answer at a size: the shape the runner parses,
// with the numbered plan the row draws as the research stage's answer.
func goldenRunPlan(size, questions string) string {
	if questions == "" {
		questions = "none"
	}
	return "## Plan\n\n1. Read the cache's own tests\n   files: internal/cache/cache_test.go\n\n" +
		"2. Give an entry a deadline\n   files: internal/cache/cache.go\n\n" +
		"size: " + size + "\nquestions: " + questions + "\n"
}

// goldenRun starts a run with the clock pinned, so the duration field is the
// same string on every machine, and hands it back with its item.
func goldenRun(size string) (todo.Item, *run.State) {
	it := goldenRunItem(size)
	st := run.Start(it, "2026-09-04 10:00:00", 1, run.Options{Repo: true})
	st.Started = time.Date(2026, 9, 4, 10, 0, 0, 0, time.UTC)
	return it, st
}

// goldenRunRow renders a row after driving its run through build, which is
// the real machine every time: a fixture that set the stages by hand would
// capture a row nothing can produce.
func goldenRunRow(t *testing.T, width int, expanded bool, build func(it todo.Item, st *run.State, r *todoRunRow)) string {
	t.Helper()
	it, st := goldenRun("M")
	r := newTodoRunRow(st)
	build(it, st, r)
	// Pinned last: the machine stamps Updated on every save, and the row's
	// span is measured between the two ends the checkpoint carries.
	st.Updated = st.Started.Add(4*time.Minute + 12*time.Second)
	m := frameModel(t, width, 40)
	m.appendEntry(entry{kind: entryTodoRun, todorun: r, expanded: expanded})
	m.invalidateRenderCache()
	return m.renderHistory()
}

// drive runs the machine and tells the row about every step, which is what
// the session does on every transition.
func driveRun(r *todoRunRow, steps ...run.Step) {
	for _, step := range steps {
		r.observe(step)
	}
}

// TestGolden_TodoRunRow captures the run the transcript draws in place of the
// scatter of notices a run used to be: a small one researching and then
// building, a medium one spending a remediation round, one reviewed,
// committed and opened to its answers, a large one built in three lanes, the
// pause, the block with the follow-up it wrote — and a run picked up from a
// checkpoint, which is the one that must not draw a tick on a stage it never
// watched. A run that remediated and then finished is captured too: the
// rounds it spent stay on the row after the stage is ticked, and what that
// reads like beside an all-green strip is the point of the sheet.
func TestGolden_TodoRunRow(t *testing.T) {
	captureGolden(t, "todo-run-row", "a backlog run drawn as it goes", goldenWidths, func(width int) []golden.Panel {
		return []golden.Panel{
			{Label: "a small run, researching", View: goldenRunRow(t, width, false,
				func(it todo.Item, st *run.State, r *todoRunRow) {
					driveRun(r, st.First(it, ""))
				})},
			{Label: "the same run building what research planned", View: goldenRunRow(t, width, false,
				func(it todo.Item, st *run.State, r *todoRunRow) {
					driveRun(r, st.First(it, ""), st.Observe(it, goldenRunPlan("S", "")))
				})},
			{Label: "a medium run spending a remediation round on a failed verify", View: goldenRunRow(t, width, false,
				func(it todo.Item, st *run.State, r *todoRunRow) {
					driveRun(r, st.First(it, ""), st.Observe(it, goldenRunPlan("M", "")),
						st.Observe(it, "Gave an entry a deadline."),
						st.VerifyResult(it, false, "--- FAIL: TestExpiry (0.01s)"))
				})},
			{Label: "reviewed, committed and done, opened to its answers", View: goldenRunRow(t, width, true,
				func(it todo.Item, st *run.State, r *todoRunRow) {
					driveRun(r, st.First(it, ""), st.Observe(it, goldenRunPlan("M", "")),
						st.Observe(it, "Gave an entry a deadline."),
						st.VerifyResult(it, true, "ok  internal/cache  0.4s"),
						st.ReviewResult(it, "verdict: clean"),
						st.Observe(it, "COMMIT:\nfeat(cache): give an entry a deadline\nREPORT:\nSummary: entries now expire.\n"),
						st.Committed([]string{"internal/cache/cache.go", "internal/cache/cache_test.go"}))
				})},
			{Label: "the same run after the round it spent · what it cost stays on the row", View: goldenRunRow(t, width, false,
				func(it todo.Item, st *run.State, r *todoRunRow) {
					driveRun(r, st.First(it, ""), st.Observe(it, goldenRunPlan("M", "")),
						st.Observe(it, "Gave an entry a deadline."),
						st.VerifyResult(it, false, "--- FAIL: TestExpiry (0.01s)"),
						st.Observe(it, "Fixed the expiry."),
						st.VerifyResult(it, true, "ok  internal/cache  0.4s"),
						st.ReviewResult(it, "verdict: clean"),
						st.Observe(it, "COMMIT:\nfeat(cache): give an entry a deadline\nREPORT:\nSummary: entries now expire.\n"),
						st.Committed([]string{"internal/cache/cache.go"}))
				})},
			{Label: "a large run in three lanes, one landed", View: goldenRunRow(t, width, false,
				func(it todo.Item, st *run.State, r *todoRunRow) {
					driveRun(r, st.First(it, ""), st.Observe(it, goldenRunPlan("L", "")))
					// The pause a large item always takes, then the split's
					// own answer, which is what names the lanes.
					driveRun(r, st.Resume(it), st.Observe(it, goldenLanes))
					st.LanePatched(st.Lanes[0].Agent)
				})},
			{Label: "paused on a question research could not settle", View: goldenRunRow(t, width, false,
				func(it todo.Item, st *run.State, r *todoRunRow) {
					driveRun(r, st.First(it, ""),
						st.Observe(it, goldenRunPlan("M", "\n- should a stale read serve or block?")))
				})},
			{Label: "blocked, with the follow-up it wrote and the key that reopens it", View: goldenRunRow(t, width, false,
				func(it todo.Item, st *run.State, r *todoRunRow) {
					driveRun(r, st.First(it, ""), st.Observe(it, "I had a look but there is no plan here.\n"))
					r.followUp = "cache-ttl-plan"
				})},
			{Label: "picked up from a checkpoint · the stages it skipped are restored, not passed",
				View: goldenRunRow(t, width, false, func(it todo.Item, st *run.State, r *todoRunRow) {
					st.Stage, st.Plan = run.StageVerify, goldenRunPlan("M", "")
					st.Steps = []string{"Read the cache's own tests", "Give an entry a deadline"}
					// The row is opened on the checkpoint, which is what the
					// session does before it continues a run.
					*r = *newTodoRunRow(st)
					driveRun(r, st.Continue(it))
				})},
		}
	})
}

// goldenLanes is a split answer in the shape the runner parses: three lanes
// with disjoint paths.
const goldenLanes = "LANE: store\npaths: internal/cache/cache.go\ntask: give an entry a deadline\n\n" +
	"LANE: tests\npaths: internal/cache/cache_test.go\ntask: cover the expiry\n\n" +
	"LANE: bench\npaths: internal/cache/bench_test.go\ntask: measure the eviction\n"

// TestGolden_TodoGroom pins the card a reading of one item against the tree
// leaves. What the sheet is for is the row: a diff of one line, the text it
// replaces struck through beside it, the evidence dim behind that, and the
// verdict right-aligned — one row per correction, because the unit being
// decided on here is a line and not a hunk. Every verdict that proposes an
// edit is on it, plus the header's own stamp as the last row, which is what
// makes an accepted reading one accepted line rather than a side effect.
//
// Two widths: the row's three fields are what give ground as the card
// narrows, and 80 is where the evidence starts to go.
func TestGolden_TodoGroom(t *testing.T) {
	captureGolden(t, "todo-groom", "the grooming card", []int{80, 130}, func(width int) []golden.Panel {
		root := t.TempDir()
		dir := todo.Dir(root)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		const item = "---\ntitle: Give the cache a lifetime\npriority: high\nsize: M\ndepends_on: [cache-store]\n---\n\n" +
			"## Acceptance criteria\n" +
			"- [ ] internal/cache/store.go:88 takes the lifetime from the config\n" +
			"- [ ] The reader drops an entry past its age\n" +
			"- [ ] A hit past the deadline counts as a miss\n\n" +
			"## Notes\nToday the reader serves a stale entry rather than refusing.\n"
		path := filepath.Join(dir, "cache-ttl.md")
		if err := os.WriteFile(path, []byte(item), 0o644); err != nil {
			t.Fatal(err)
		}
		it, err := todo.LoadFile(todo.BuiltinCode(), path)
		if err != nil {
			t.Fatal(err)
		}
		const answer = "claim: - [ ] internal/cache/store.go:88 takes the lifetime from the config\n" +
			"verdict: moved\n" +
			"now: - [ ] internal/cache/reader.go:120 takes the lifetime from the config\n" +
			"evidence: the constructor moved to reader.go in 9f2a11c\n\n" +
			"claim: Today the reader serves a stale entry rather than refusing.\n" +
			"verdict: changed\n" +
			"now: Today the reader refuses a stale entry.\n" +
			"evidence: reader.go:52 returns ErrStale\n\n" +
			"claim: - [ ] The reader drops an entry past its age\n" +
			"verdict: already done\n" +
			"now: - [x] The reader drops an entry past its age (2f9c0aa)\n" +
			"evidence: reader.go:44 checks the age, added in 2f9c0aa\n\n" +
			"claim: depends_on: [cache-store]\n" +
			"verdict: gone\n" +
			"evidence: cache-store is in neither the backlog nor its archive\n\n" +
			"claim: - [ ] A hit past the deadline counts as a miss\n" +
			"verdict: holds\n" +
			"evidence: nothing in the tree counts one either way yet\n\n" +
			"claim: size: M\n" +
			"verdict: unknown\n" +
			"evidence: the config reader is generated and this checkout does not build it\n"
		r, err := todo.Groom(it, answer)
		if err != nil {
			t.Fatal(err)
		}
		r.Head, r.Read = "1a2b3c4d5e6f", time.Date(2026, 9, 4, 0, 0, 0, 0, time.UTC)
		m := frameModel(t, width, 40)
		m.todo.wiring = Todos{Profile: todo.BuiltinCode(), Root: root, Manage: func([]string) string { return "" },
			Detail: func(*todo.Store, todo.Item) string { return "" }}
		m.loadTodos()
		m.todo.groomer.item = it
		card, _ := m.openTodoGroomCard(r)
		return []golden.Panel{
			{Label: "four corrections and the stamp · moved, changed, already done, gone",
				View: card.(Model).panelView()},
		}
	})
}

// TestGolden_ChatTodo captures the backlog where it had not been drawn: a
// conversation. The two panels are the two places `/todo` shows up before it
// is typed — the completion menu, which is the answer to "what can I ask for
// here", and the rail's block, which is the answer to "what is on the list"
// — because the disagreement this fixes was between exactly those and the
// session's answer when the command was typed anyway.
//
// Two widths: the menu's description column and the rail's rows are what
// give ground as the surface narrows.
func TestGolden_ChatTodo(t *testing.T) {
	captureGolden(t, "chat-todo", "the backlog in a conversation", []int{80, 110}, func(width int) []golden.Panel {
		root := t.TempDir()
		dir := todo.Dir(root)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, content := range map[string]string{
			"cache-ttl.md":     "---\ntitle: Give the cache a lifetime\npriority: high\nsize: S\n---\n",
			"cache-metrics.md": "---\ntitle: Count the hits and the misses\npriority: medium\nsize: M\n---\n",
			"cache-warm.md":    "---\ntitle: Warm the cache on start\npriority: low\nsize: M\nstatus: blocked\n---\n",
		} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		m := frameModelWith(t, width, 40, Wiring{Conversation: true})
		m.todo.wiring = Todos{Profile: todo.BuiltinCode(), Root: root,
			Manage: func([]string) string { return "" },
			Detail: func(*todo.Store, todo.Item) string { return "" }}
		m.loadTodos()
		return []golden.Panel{
			{Label: "the completion offers /todo in a conversation",
				View: strings.Join(typeChars(t, m, "/todo").completionMenuLines(), "\n")},
			{Label: "the backlog block on the inspector rail",
				View: strings.Join(m.inspectorData().Lines(components.InspectorWidth, 0), "\n")},
		}
	})
}

// TestGolden_NotebookRows captures the two places a shared notebook reaches
// the transcript: the line a turn closes with when its children wrote
// something down — with what is still waiting on the screen, where that says
// something the count before it does not — and the one line /notes prints
// instead of putting up an empty screen.
//
// One width. The close line is a clause and the notice is prose the
// transcript wraps like any other; neither has a layout that changes with
// the terminal, so three more captures would be copies of this one. The
// screen itself is `notes-screen`, at all four.
func TestGolden_NotebookRows(t *testing.T) {
	captureGolden(t, "notebook-rows", "the notebook in the transcript", []int{80}, func(width int) []golden.Panel {
		closeBlock := func(notes string) string {
			m := frameModel(t, width, 40)
			m.transcript = []entry{{kind: entryTurnClose, turn: 4, close: &components.TurnClose{
				State: components.TurnDone, Steps: 2, Tools: 11, Elapsed: "1m 12s", Spend: "$0.21",
				Notes: notes,
			}}}
			m.invalidateRenderCache()
			return m.renderHistory()
		}
		empty := func() string {
			m := frameModel(t, width, 40)
			m.wiring.Notebook = notebook.New(nil)
			m.bindNotebook()
			next, _ := m.notesCommand(nil)
			shown := next.(Model)
			return shown.renderHistory()
		}
		return []golden.Panel{
			{Label: "the turn's close · what the fan-out wrote down",
				View: closeBlock("2 notes from reviewer-1, researcher-1")},
			{Label: "the turn's close · and what is still waiting on the screen",
				View: closeBlock("2 notes from reviewer-1, researcher-1 · 5 unread")},
			{Label: "/notes on an empty notebook · the one line it prints", View: empty()},
		}
	})
}

// TestGolden_NotesScreen captures the notes screen through the host: the
// rows are resolved from a real notebook rather than from a fixture of drawn
// strings, so who a note is filed under is who signed it.
//
// The last two panels are the two questions the screen asks. Dropping one
// note names it; `/notes clear` counts what it would take and asks on the
// screen, so the notes it would take are in front of the reader while they
// answer.
func TestGolden_NotesScreen(t *testing.T) {
	captureGolden(t, "notes-screen", "the session's shared notebook", goldenWidths, func(width int) []golden.Panel {
		m := sendText(t, goldenNotesModel(t, width), "/notes")
		opened := strings.Join(m.notesLines(), "\n")
		panel := m.takeoverPanel(m.contentWidth())
		// The second note, which a delegate wrote: the pointer opens on the
		// last one and this is what walking off it looks like — a different
		// author's group, and the drop below acting on a child's note rather
		// than on the session's own.
		m.screens.notes().Focus = 1
		pointed := strings.Join(m.notesLines(), "\n")
		dropping, _ := m.Update(tea.KeyPressMsg{Code: 'd', Text: "d"})
		clearing := sendText(t, goldenNotesModel(t, width), "/notes clear")
		return []golden.Panel{
			{Label: "as it opens · the pointer on the last note written", View: opened},
			{Label: "a note from the fan-out · the preview reads it", View: pointed},
			{Label: "[d] · the one key that takes something out asks first",
				View: strings.Join(dropping.(Model).notesLines(), "\n")},
			{Label: "/notes clear · the question counts what it would take",
				View: strings.Join(clearing.notesLines(), "\n")},
			{Label: "the panel it leaves · the way out, on one row", View: panel},
		}
	})
}

// goldenNotesModel is a session whose notebook the orchestrator, two
// delegates and one delegate's own delegate have written in, over two turns.
func goldenNotesModel(t *testing.T, width int) Model {
	t.Helper()
	m := frameModel(t, width, 40)
	m.wiring.Notebook = notebook.New(nil)
	m.bindNotebook()
	m.wiring.Notebook.SetTurn(3)
	_, _, _ = m.wiring.Notebook.Write(notebook.Orchestrator, "The freeze is the target",
		"From here the work is making what exists better, not wider.")
	m.wiring.Notebook.SetTurn(4)
	_, _, _ = m.wiring.Notebook.Write("reviewer-1", "The deny list is read before the tier",
		"policy.Decide matches on the command, so an entry refuses the verb in every mode.")
	_, _, _ = m.wiring.Notebook.Write("researcher-1", "Where the goldens live",
		"internal/ui/chat/testdata/golden, one file per width and one per palette.")
	_, _, _ = m.wiring.Notebook.Write("researcher-1/reviewer-1a", "The reviewer's own delegate",
		"A grandchild signs with its spawner's name in front, so its note files under researcher-1.")
	return m
}

// TestGolden_ChildAskVerdicts pins the rows a routed request and a laneless
// child leave once they are settled, in the notice's reporting voice: the
// agent's name after the glyph, then what happened, lower case — `✓` for a
// request approved and a child that finished, `⊘` for one declined (the
// person's decision, not a break) and `✗` for a child that ended short.
func TestGolden_ChildAskVerdicts(t *testing.T) {
	sup := subagent.New(context.Background(), subagent.Options{Root: t.TempDir(), NewEnv: blockingEnv(), Now: goldenClock})
	t.Cleanup(sup.Close)

	captureGolden(t, "child-ask-verdicts", "a child's request answered and its ending said", goldenWidths, func(width int) []golden.Panel {
		m := frameModel(t, width, 40)
		m.wiring.Subagents = sup
		m.adoptChildren()
		m.changes, m.wiring.Tracker = changeset.New(64), nil
		m.bindSlot()
		answer := func(ask *subagent.Ask, key rune) {
			t.Helper()
			updated, _ := m.Update(subagentEventMsg{ev: subagent.Event{Kind: subagent.EventAsk, Ask: ask}})
			m = handover(t, updated.(Model))
			updated, _ = m.Update(tea.KeyPressMsg{Code: key, Text: string(key)})
			m = updated.(Model)
		}
		answer(subagent.NewAsk("writer-1", subagent.AskPatch, "apply patch (+40 −40, 2 files)"), 'y')
		answer(subagent.NewAsk("researcher-2", subagent.AskGeneric, "use web_fetch"), 'n')
		for _, st := range []subagent.Status{
			{Name: "researcher-3", State: subagent.StateDone, Detail: "done · 3 tools"},
			{Name: "researcher-4", State: subagent.StateFailed, Detail: "cancelled", Handoff: "handoff-4"},
		} {
			updated, _ := m.Update(subagentEventMsg{ev: subagent.Event{Kind: subagent.EventDone, Status: st}})
			m = updated.(Model)
		}
		m.invalidateRenderCache()
		return []golden.Panel{{Label: "approved, declined, finished and ended short", View: m.renderHistory()}}
	})
}

// TestGolden_ChildRequestRouted pins the routed card with the real resolver behind
// it: the command's paths stat-ed in the child's own directory, the
// containment the session is running under, and a writer's finished patch —
// the one child request that writes the reader's own files, and the card that
// used to be a title, a diff and two keys.
//
// The held panel is the pair the last one exists for. A card that took the
// keyboard by arriving answers two keys and advertises two keys; [g] and the
// manager's chord belong to the draft in that state, and drawing them would
// be offering a key that puts a letter in the sentence.
//
// The third panel is the state neither of those is: the card landing on a
// sentence somebody is still typing, where the draft holds the keyboard and
// the card draws the one key that would take it and none of its own
// (docs/interface/principles.md#a-key-is-inert-until-its-surface-holds-the-keyboard).
func TestGolden_ChildRequestRouted(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "build"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"shhh", "shhh.test"} {
		if err := os.WriteFile(filepath.Join(dir, "build", name), []byte("binary\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sup := subagent.New(context.Background(), subagent.Options{Root: dir, NewEnv: blockingEnv(), Now: goldenClock})
	t.Cleanup(sup.Close)

	captureGolden(t, "child-request-routed", "a child's request routed to the person", goldenWidths, func(width int) []golden.Panel {
		routed := func(ask *subagent.Ask, draft string) Model {
			m := frameModel(t, width, 40)
			m.wiring.Subagents = sup
			m.adoptChildren()
			m.changes, m.wiring.Tracker = changeset.New(64), nil
			m.bindSlot()
			m.containment = Containment{
				Status: "bwrap · workspace", Mechanism: "bwrap", Profile: "workspace",
			}
			m.input.SetValue(draft)
			updated, _ := m.Update(subagentEventMsg{ev: subagent.Event{Kind: subagent.EventAsk, Ask: ask}})
			return updated.(Model)
		}
		buildWithDraft := func(ask *subagent.Ask, hold bool, draft string) string {
			m := routed(ask, draft)
			if hold {
				m = handover(t, m)
			}
			return strings.Join(m.childAskLines(ask), "\n")
		}
		// The same card picked off the manager rather than arrived at: it
		// claims every key it has, and its esc is the way back to the list
		// with the request still queued.
		overList := func(ask *subagent.Ask) string {
			m := routed(ask, "")
			m.answerAgent = ask.Agent
			opened, _ := m.openAgentList()
			return strings.Join(opened.(Model).agentListLines(), "\n")
		}
		build := func(ask *subagent.Ask, hold bool) string {
			return buildWithDraft(ask, hold, "")
		}
		command := func() *subagent.Ask {
			ask := subagent.NewAsk("writer-1", subagent.AskCommand, "run rm -rf build")
			ask.Command = "rm -rf build"
			ask.Root, ask.Worktree = dir, true
			return ask
		}
		// A command nothing flags, which is the card that carries the grant:
		// the flagged one above states why it has none instead.
		grantable := func() *subagent.Ask {
			ask := subagent.NewAsk("writer-1", subagent.AskCommand, "run go test ./...")
			ask.Command = "go test ./..."
			ask.Root, ask.Worktree = dir, true
			return ask
		}
		// A grant whose command words run long: the offer is wider than a
		// narrow card and folds under its own words rather than being cut.
		longGrant := func() *subagent.Ask {
			ask := subagent.NewAsk("writer-1", subagent.AskCommand, "run go run tools generate-fixtures")
			ask.Command = "go run tools generate-fixtures ./testdata"
			ask.Root, ask.Worktree = dir, true
			return ask
		}
		return []golden.Panel{
			{Label: "a child's command · resolved in the agent's own checkout", View: build(command(), true)},
			{Label: "the same card, held by arriving · two answers, and nothing else offered",
				View: build(command(), false)},
			{Label: "landing on a half-typed sentence · one key, and it is the handover",
				View: buildWithDraft(command(), false, "also add a --max-rounds flag")},
			{Label: "a command nothing flags · [a] grants it to every agent for the turn",
				View: build(grantable(), true)},
			{Label: "a long grant · the offer folds under its words, never clipped",
				View: build(longGrant(), true)},
			{Label: "answered in place on the manager · esc goes back, the decision stays waiting",
				View: overList(grantable())},
			{Label: "a writer's patch · your files, and the diff behind a counted tail",
				View: build(longPatchAsk(dir), true)},
			{Label: "a patch your checkout moved under · the merge is the diff, and the card says so",
				View: build(mergedPatchAsk(dir), true)},
			{Label: "a patch that touched a golden file · its generator wrote it, and the card names the command",
				View: build(regeneratedPatchAsk(dir), true)},
			{Label: "an integration writer's patch · the reconciliation is a fact, not a clash",
				View: build(reconcilingPatchAsk(dir), true)},
		}
	})
}

// TestGolden_QuestionCard captures the four dressings a question is asked in
// (docs/interface/surfaces.md#the-question-card): the pick-one list with its
// recommendation, its short fields and the row that cannot be taken; the same
// card with the keyboard in the note; the pick-several list; the free answer,
// which is the note field with no rows above it; and the yes-or-no, which is
// the inline confirm.
//
// The pick-one panel is where the two words this card added show up: the
// `recommended` beside the model's own short field, and the ⊘ row whose
// reason is a phrase rather than a dimming — both of which have to survive
// the mono capture, because that is the whole reason they are words.
//
// Two of the dressings are captured a second time on a half-typed sentence,
// which is the state that decides whether the card's keys are the card's:
// every answer it offers is a bare letter, so beside a live draft it draws
// the chord that hands the keyboard over and nothing else
// (docs/interface/principles.md#a-key-is-inert-until-its-surface-holds-the-keyboard).
func TestGolden_QuestionCard(t *testing.T) {
	captureGolden(t, "question-card", "the model's question in the panel", questionWidths, func(width int) []golden.Panel {
		buildWithDraft := func(args, draft string, mut func(Model) Model) string {
			m := frameModel(t, width, 40)
			m.wiring.Ask = true
			m.state = stateStreaming
			m.input.SetValue(draft)
			updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{{
				ID: "call_q", Name: ask.ToolName, Arguments: args,
			}}})
			next := updated.(Model)
			if mut != nil {
				next = mut(next)
			}
			return strings.Join(next.questionLines(), "\n")
		}
		build := func(args string, mut func(Model) Model) string {
			return buildWithDraft(args, "", mut)
		}
		const choose = `{"question":"Which store should the cache use?","shape":"choose","options":[
			{"label":"SQLite","detail":"in the checkout already","field":"3 files","recommended":true},
			{"label":"Postgres","detail":"one more service to run","field":"9 files"},
			{"label":"Redis","unavailable":"no client in this project"}]}`
		const confirm = `{"question":"Should the migration be reversible?","shape":"confirm"}`
		// halfTyped is the sentence the card lands on, which is what decides
		// whether its keys are its own.
		const halfTyped = "also add a --max-rounds flag"
		// cockpit is the same call drawn into the whole terminal rather than
		// into the panel alone, with a turn behind it for the rail to report.
		cockpit := func(args string) string {
			m := frameModel(t, width, screenHeight)
			m.wiring.Ask = true
			m.transcript = goldenTranscript()
			m.state = stateStreaming
			updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{{
				ID: "call_q", Name: ask.ToolName, Arguments: args,
			}}})
			next := updated.(Model)
			next.invalidateRenderCache()
			next.syncViewport()
			next.viewport.SetLines(next.renderHistoryLines())
			next.viewport.GotoBottom()
			return next.View().Content
		}
		panels := []golden.Panel{
			{Label: "pick one · the recommendation leads and says so, and the ⊘ row says why not",
				View: build(choose, nil)},
			{Label: "the note has the keyboard · the list's digits are text until tab hands it back",
				View: build(choose, func(m Model) Model {
					m.question.openNote()
					return m
				})},
			{Label: "pick several · the boxes, and the note only once its key opens it",
				View: build(`{"question":"Which packages should the flag reach?","shape":"choose_many","options":[
					{"label":"internal/agent"},{"label":"internal/cli"},{"label":"internal/ui/chat"}]}`, nil)},
			{Label: "a short answer in your own words · the field and no rows above it",
				View: build(`{"question":"What should the flag be called?","shape":"text","note":"required"}`, nil)},
			{Label: "yes or no · the inline confirm, whose enter is the answer that changes nothing",
				View: build(confirm, nil)},
			// The two dressings the mid-sentence rule reads differently: the
			// list keeps its rows and gives up its key row, and the yes-or-no
			// gives up the answer pair beside the question as well, because
			// that pair is the whole of what it offers.
			{Label: "landing on a half-typed sentence · one key, and it is the handover",
				View: buildWithDraft(choose, halfTyped, nil)},
			{Label: "the yes-or-no on the same sentence · the answer pair goes with the letters",
				View: buildWithDraft(confirm, halfTyped, nil)},
			// The free answer opens its field with the card, so on the same
			// sentence it is the one dressing whose field would otherwise
			// claim the keyboard: it draws blurred until the handover, and
			// the draft's cursor is the only one on screen.
			{Label: "the free answer on the same sentence · the field draws no cursor until the handover",
				View: buildWithDraft(`{"question":"What should the flag be called?","shape":"text","note":"required"}`, halfTyped, nil)},
			// A required note opens the field with the other two dressings
			// as well, and on the same sentence each draws it blurred.
			{Label: "pick several with a required note on the same sentence · the field draws no cursor until the handover",
				View: buildWithDraft(`{"question":"Which packages should the flag reach?","shape":"choose_many","note":"required","options":[
					{"label":"internal/agent"},{"label":"internal/cli"},{"label":"internal/ui/chat"}]}`, halfTyped, nil)},
			{Label: "yes or no with a required note on the same sentence · the field draws no cursor until the handover",
				View: buildWithDraft(`{"question":"Should the migration be reversible?","shape":"confirm","note":"required"}`, halfTyped, nil)},
		}
		if width < 130 {
			return panels
		}
		// The whole surface, because what the yes-or-no is pinned for here is
		// what it does not take: the rail is still in its columns, the
		// transcript is still in its pane, and the frame is still under the
		// card with the vitals on it. None of that can be seen in a capture
		// of the card alone, and the pick-one beside it is the same terminal
		// with the same question in a shape that does take the screen. The
		// free answer keeps the surface too: one line of answer needs no
		// more width than one key does.
		return append(panels,
			golden.Panel{Label: "yes or no · the whole surface, which the card leaves standing",
				View: cockpit(confirm)},
			golden.Panel{Label: "a free answer · the whole surface, which a one-line field leaves standing",
				View: cockpit(`{"question":"What should the flag be called?","shape":"text"}`)},
			golden.Panel{Label: "pick one · the same terminal, and the card has all of it",
				View: cockpit(choose)})
	})
}

// TestGolden_QuestionTabs captures a call that asked several questions at once
// (docs/interface/surfaces.md#the-question-card): the strip with a tab
// answered and a tab not, the free answer whose field is shut until the note
// key opens it, and the tab that ends the set.
//
// It is pinned in both palettes because the whole of what the strip says has
// to survive a terminal with one colour: the marks say which tab is done and
// which has the keyboard, and the tail says the same thing in words along with
// what leaving a tab open would cost. Four questions is the most a call may
// carry (ask.MaxQuestions), which is the width the strip is tightest at.
func TestGolden_QuestionTabs(t *testing.T) {
	captureGolden(t, "question-tabs", "several questions on one card", goldenWidths, func(width int) []golden.Panel {
		build := func(args string, steps ...tea.KeyPressMsg) string {
			m := frameModel(t, width, 40)
			m.wiring.Ask = true
			m.state = stateStreaming
			updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{{
				ID: "call_q", Name: ask.ToolName, Arguments: args,
			}}})
			next := updated.(Model)
			for _, s := range steps {
				again, _ := next.Update(s)
				next = again.(Model)
			}
			return strings.Join(next.questionLines(), "\n")
		}
		const three = `{"questions":[
			{"question":"Which store should the cache use?","shape":"choose","options":[
				{"label":"SQLite","detail":"in the checkout already","field":"3 files","recommended":true},
				{"label":"Postgres","detail":"one more service to run","field":"9 files"}]},
			{"question":"Should the migration be reversible?","shape":"confirm"},
			{"question":"What should the flag be called?","shape":"text"}]}`
		const four = `{"questions":[
			{"question":"Which store should the cache use?","shape":"choose","options":[
				{"label":"SQLite","recommended":true},{"label":"Postgres"}]},
			{"question":"Should the migration be reversible?","shape":"confirm"},
			{"question":"Which packages should the flag reach?","shape":"choose_many","options":[
				{"label":"internal/agent"},{"label":"internal/cli"}]},
			{"question":"What should the flag be called?","shape":"text"}]}`
		enter := tea.KeyPressMsg{Code: tea.KeyEnter}
		right := tea.KeyPressMsg{Code: tea.KeyRight}
		return []golden.Panel{
			{Label: "three questions · the first tab has the keyboard and none is answered yet",
				View: build(three)},
			{Label: "one answered · the mark turns and the tail counts what is still open",
				View: build(three, enter)},
			{Label: "the free answer · its field is shut so the arrows stay the strip's",
				View: build(three, enter, tea.KeyPressMsg{Code: 'y', Text: "y"})},
			{Label: "the tab that ends the set · what enter sends, and what leaving a tab open costs",
				View: build(three, enter, tea.KeyPressMsg{Code: 'y', Text: "y"}, right)},
			{Label: "four questions · the most one call may carry, which is where the strip is tightest",
				View: build(four, enter, right)},
		}
	})
}

// TestGolden_FoldedRows captures the notice rail after esc folded the rows
// the reader had opened, and after a press that found only the verbosity's
// (readinghint.go). The two are pinned side by side because they are the
// same key on the same empty draft answering two different panes, and the
// rail is the only thing that says which of the two just happened.
func TestGolden_FoldedRows(t *testing.T) {
	captureGolden(t, "folded-rows", "the notice rail after a fold", goldenWidths, func(width int) []golden.Panel {
		build := func(open bool) string {
			m := frameModel(t, width, 40)
			m.transcript = goldenTranscript()
			if open {
				m.transcript[1].stepFold = foldOpen
				m.transcript[2].expanded = true
				m.transcript[7].expanded = true
				m.transcript[8].expanded = true
			} else {
				m.verbosity = verbosityHigh
			}
			m.invalidateRenderCache()
			m.refreshTranscript()
			next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
			return promptSurface(next.(Model))
		}
		return []golden.Panel{
			{Label: "esc · four rows folded back to their resting form", View: build(true)},
			{Label: "esc · nothing of yours was open, so the setting is named", View: build(false)},
		}
	})
}

// TestGolden_TranscriptGrid captures the transcript's left edge
// (docs/interface/surfaces.md#the-leading-columns): one turn holding a steer,
// a checkpoint, a steer notice, the tree reading, an error, activity rows, a
// reading of the round, the block the turn closes on and an arriving reply,
// at every rung including the one past the inspector's split. The columns
// are what the sheet is for — the fixture is deliberately one transcript
// rather than a panel per kind, because a left edge is only readable against
// the entries above and below it.
func TestGolden_TranscriptGrid(t *testing.T) {
	captureBoundedGolden(t, "transcript-grid", "the transcript's leading columns", gridWidths,
		func(width int) []golden.Panel {
			feed := gridModel(t, width, 40)
			// The whole surface, so the columns are read against the pane
			// they sit in: single-pane below the rung, and with the
			// inspector rail beside them above it.
			screen := gridModel(t, width, screenHeight)
			screen.syncViewport()
			screen.viewport.SetLines(screen.renderHistoryLines())
			screen.viewport.GotoBottom()
			// The same transcript with reading mode's cursor on the steer's
			// notice: the cursor lands in the column the notice was already
			// holding for it, so nothing under it moves sideways.
			next, _ := gridModel(t, width, 40).enterFocusMode()
			reading := next.(Model)
			reading.focusIdx = 5
			reading.refreshFocusView()
			body, _, _ := reading.renderFocusHistory()
			return []golden.Panel{
				{Label: "the feed · every kind of entry on one left edge", View: feed.renderHistory()},
				{Label: "the whole surface · the same edge in the pane it sits in",
					View: screen.View().Content},
				{Label: "reading mode · the cursor takes the gutter the steer held for it",
					View: body},
			}
		})
}

// TestGolden_TreeMoved captures the row the tree reading draws in the feed:
// the count of what somebody else moved, and the same reading where the
// checkout's own ignore rules suppressed the rest of the movement. The two
// strings are the ones internal/tree/tree.go builds, pinned there by its own
// tests; what this file holds is what they look like in the transcript, a row
// after the command whose cache the second one is not counting.
func TestGolden_TreeMoved(t *testing.T) {
	captureBoundedGolden(t, "tree-moved", "the tree-moved notice", goldenWidths, func(width int) []golden.Panel {
		build := func(notice string) string {
			m := frameModel(t, width, 40)
			m.transcript = []entry{
				{kind: entryUser, text: "build it and run the tests"},
				{kind: entryCommand, text: "GOCACHE=$PWD/.cache/gocache go build ./...",
					toolResult: "ok", duration: 8200 * time.Millisecond},
				{kind: entrySystem, text: notice},
			}
			m.invalidateRenderCache()
			return m.renderHistory()
		}
		return []golden.Panel{
			{Label: "what somebody else moved",
				View: build("tree moved — 14 paths changed outside this session")},
			{Label: "the same reading, with what the tree ignores counted rather than reported",
				View: build("tree moved — 14 paths changed outside this session · 5,811 ignored")},
		}
	})
}

// TestGolden_BatchOrder pins the order a round's rows are read in. The model
// asked for a read, a write and a second read; the reads ran while the write
// waited for an answer, so the write's row was the last one the session had
// anything to file. It is drawn second all the same, because the feed is the
// record of what the turn did and the order it did it in is part of that
// record (docs/interface/principles.md#one-grid).
//
// Both ways the middle call ends, because they are two different rows in the
// same place: the ⊘ of a write the reader refused, and the skipped row of one
// whose arguments the preview could not read. And a command the auto-mode
// classifier could not judge: its notice takes the call's place too, with
// the refused row under it, rather than landing after the read that ran
// while it was asked. Four widths, because a row that gives up its account
// on a narrow terminal must not give up its place.
func TestGolden_BatchOrder(t *testing.T) {
	captureGolden(t, "batch-order", "a round's rows in the order it asked", goldenWidths, func(width int) []golden.Panel {
		open := func(middle llm.ToolCall) Model {
			m := batchModel(t)
			updated, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 40})
			return runRound(updated.(Model), []llm.ToolCall{
				readCall("call_1", "internal/agent/loop.go"),
				middle,
				readCall("call_3", "internal/ui/chat/turn.go"),
			})
		}
		answered, _ := handover(t, open(writeCall("call_2", "internal/agent/round.go", "the write\n"))).Update(keyN())
		refused := answered.(Model)
		skipped := open(llm.ToolCall{ID: "call_2", Name: "write_file",
			Arguments: `{"path":"internal/agent/round.go"}`})
		answered, _ = handover(t, classifierDownRound(t, width)).Update(keyN())
		unjudged := answered.(Model)
		return []golden.Panel{
			{Label: "the write refused at the card, between the reads that ran while it waited",
				View: refused.renderHistory()},
			{Label: "the write skipped for arguments the preview could not read",
				View: skipped.renderHistory()},
			{Label: "the classifier unavailable: its notice and the refused command in the command's place",
				View: unjudged.renderHistory()},
		}
	})
}

// TestGolden_SteerFromASession captures the row a line from another session
// leaves where it joins the turn, and the card it waits on where
// sessions.inbound holds it. The row is a steer on the grid naming the slot
// that sent it, with the line open beneath; the card names the sender, shows
// the line, and offers two keys and no default.
func TestGolden_SteerFromASession(t *testing.T) {
	const line = "master moved under you: 04150ee7 landed the sprint lanes. Rebase onto it before your next commit."
	captureBoundedGolden(t, "steer-from-session", "a line another session sent", goldenWidths, func(width int) []golden.Panel {
		row := func(from string) string {
			m := frameModel(t, width, 40)
			m.appendEntry(sessionSteerEntry(from, line))
			return m.renderHistory()
		}
		card := func(more int) string {
			m := frameModel(t, width, 40).WithInbound(Inbound{Policy: InboundHold})
			m.lastKeypress = time.Time{}
			for i := 0; i <= more; i++ {
				updated, _ := m.Update(inboundMsg{line: InboundLine{From: "2026-09-23 10:41:07", Text: line}})
				m = updated.(Model)
			}
			return strings.Join(m.heldLineLines(), "\n")
		}
		return []golden.Panel{
			{Label: "the steer row · the sending slot, the line beneath", View: row("2026-09-23 10:41:07")},
			{Label: "the steer row · a line no session sent", View: row("")},
			{Label: "the held card · two keys, no default", View: card(0)},
			{Label: "the held card · with more lines behind it", View: card(2)},
		}
	})
}

// TestGolden_StartOffers captures the read-only slot when the checkout states
// what is next: the backlog's ready item, and a branch ahead of its default.
// The branch with commits not pushed outranks the item, and a pushed one
// does not (docs/interface/surfaces.md#the-start-screen).
func TestGolden_StartOffers(t *testing.T) {
	captureGolden(t, "start-offers", "the start screen offering the ready item and the branch in flight", goldenWidths, func(width int) []golden.Panel {
		build := func(ready StartReady, branch StartBranch) string {
			info := startFixture()
			info.Recent = StartRecent{}
			info.Project.Dirty = 0
			info.Ready, info.Branch = ready, branch
			m := frameModel(t, width, 40)
			m.start = new(info)
			return m.renderHistory()
		}
		item := StartReady{Present: true, Slug: "cache-ttl", Title: "Give the cache a lifetime", Noun: "story"}
		return []golden.Panel{
			{Label: "a ready item in the backlog", View: build(item, StartBranch{})},
			{Label: "a branch ahead with commits not pushed · it outranks the item", View: build(item, StartBranch{Ahead: 2})},
			{Label: "a branch ahead and pushed · the item outranks it", View: build(item, StartBranch{Ahead: 2, Pushed: true})},
		}
	})
}

// TestGolden_StartReading captures the start screen once its reading has
// landed: two written offers in the read-only rows at the slot's price, the
// facts, the notes and the approval row as they were
// (docs/capabilities/chat.md#the-start-screen-is-read-for-this-checkout).
func TestGolden_StartReading(t *testing.T) {
	captureGolden(t, "start-reading", "the start screen with two offers the reading wrote", goldenWidths, func(width int) []golden.Panel {
		build := func(info StartInfo, written []sidejobs.StartOffer) string {
			info.Recent = StartRecent{}
			info.Project.Dirty = 0
			m := frameModel(t, width, 40)
			m.start = new(info)
			m.suggest.writer, m.suggest.on = nil, true
			m.startOffers.written = written
			return m.renderHistory()
		}
		tours := []sidejobs.StartOffer{
			{Title: "trace how a request reaches the cache", Prompt: "Trace how a request reaches the cache."},
			{Title: "list what the gate does not check", Prompt: "Read the gate and say what it leaves unchecked."},
		}
		named := startFixture()
		named.Project.Branch = "cache-work"
		named.Branch = StartBranch{Ahead: 2}
		named.Ready = StartReady{Present: true, Slug: "cache-ttl", Title: "Give the cache a lifetime", Noun: "story"}
		facts := []sidejobs.StartOffer{
			{Title: "say what cache-work still lacks for its lifetime", Prompt: "Read the commits on cache-work and say what the lifetime still lacks."},
			{Title: "check the cache-ttl test against the cache package", Prompt: "Read cache-ttl and the cache package and say whether TestTTL exists."},
		}
		return []golden.Panel{
			{Label: "a clean checkout · the two tours written over", View: build(startFixture(), tours)},
			{Label: "a branch and a ready item · each written over by the offer that names it", View: build(named, facts)},
		}
	})
}

func TestGolden_StartInstruction(t *testing.T) {
	captureGolden(t, "start-instruction", "the start screen saying what the instruction file lost, and offering to assess it", goldenWidths, func(width int) []golden.Panel {
		build := func(ready StartReady, check project.InstructionCheck) string {
			info := startFixture()
			info.Recent = StartRecent{}
			info.Project.Dirty = 0
			info.Ready = ready
			check.File, check.Modified = "AGENTS.md", startNow
			info.Project.Instruction = check
			m := frameModel(t, width, 40)
			m.start = new(info)
			return m.renderHistory()
		}
		item := StartReady{Present: true, Slug: "cache-ttl", Title: "Give the cache a lifetime", Noun: "story"}
		return []golden.Panel{
			{Label: "a cut file and a dead path", View: build(StartReady{}, project.InstructionCheck{Dropped: 412, Gone: 1})},
			{Label: "a dead path and a ready item · the item outranks the assessment", View: build(item, project.InstructionCheck{Gone: 2})},
		}
	})
}
