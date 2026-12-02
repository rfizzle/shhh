package chat

// Tests for the surface's rectangle model (layout.go). The claim they
// stand behind is the one the arithmetic could never make: whatever the turn
// is doing, the rows add up to the terminal exactly once, and nothing a
// renderer hands over can reach past the rectangle it was given.

import (
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/rfizzle/llm/failure"
	"github.com/rfizzle/shhh/internal/ui/components"
)

// layoutStates is one model per shape of the pane the layout has to budget
// for: nothing under the transcript, and each of the live tails that can sit
// beneath it. The working children's rows are the fourth shape and are
// covered where the supervisor that produces them already is
// (subagents_test.go).
func layoutStates(t *testing.T, width, height int) map[string]Model {
	t.Helper()
	base := func() Model {
		m := frameModel(t, width, height)
		m.transcript = goldenTranscript()
		m.invalidateRenderCache()
		m.syncViewport()
		return m
	}
	out := map[string]Model{}

	out["idle"] = base()

	thinking := base()
	thinking.state = stateStreaming
	thinking.streaming = ""
	out["thinking"] = thinking

	classifying := base()
	classifying.state = stateClassifying
	out["classifying"] = classifying

	running := base()
	running.state = stateRunningCmd
	running.runningCommand = "go test ./internal/agent/..."
	running.runStart = time.Now()
	out["running a command"] = running

	// The two-row one: a countdown meter and the offers under it.
	waiting := base()
	waiting.state = stateRetryWait
	waiting.retry = &retryWait{
		fail:     &failure.Failure{Class: failure.ClassRateLimit, Message: "slow down"},
		attempt:  2,
		max:      5,
		wait:     30 * time.Second,
		deadline: time.Now().Add(18 * time.Second),
		fallback: "gpt-4o-mini",
	}
	out["waiting to retry"] = waiting

	return out
}

// TestLayout_RowsAddUpToTheTerminal is the defect that motivated the model
// : the live tail under the transcript was drawn on a row nothing had
// budgeted for, so the surface ran one row past the bottom of the terminal
// and the frame's closing rail went with it.
//
// The sizes walk every rung the arrangement changes at, from the narrowest
// terminal the draft is framed in to one past the rail's growth.
func TestLayout_RowsAddUpToTheTerminal(t *testing.T) {
	for _, size := range [][2]int{{12, 30}, {60, 20}, {70, 30}, {80, 30}, {110, 24}, {130, 40}, {144, 30}, {200, 30}} {
		for name, m := range layoutStates(t, size[0], size[1]) {
			view := m.View().Content
			lines := strings.Split(view, "\n")
			if len(lines) != m.height {
				t.Errorf("%dx%d %s: surface is %d rows, terminal is %d",
					size[0], size[1], name, len(lines), m.height)
			}
			for i, line := range lines {
				if w := lipgloss.Width(line); w != m.width {
					t.Errorf("%dx%d %s: row %d is %d columns, terminal is %d",
						size[0], size[1], name, i, w, m.width)
				}
			}
		}
	}
}

// TestLayout_VerticalSplitIsOneDivision says the same thing about the
// rectangles rather than the render: the four segments of the terminal's rows
// are a partition of it, and the pane's three are a partition of the body.
func TestLayout_VerticalSplitIsOneDivision(t *testing.T) {
	for name, m := range layoutStates(t, 110, 30) {
		s := m.surface()
		rows := s.header.Dy() + s.rail.Dy() + s.body.Dy() + s.bottom.Dy()
		if rows != m.height {
			t.Errorf("%s: header+rail+body+bottom = %d rows, terminal is %d", name, rows, m.height)
		}
		if inner := s.view.Dy() + s.tail.Dy() + s.agents.Dy(); inner != s.body.Dy() {
			t.Errorf("%s: view+tail+agents = %d rows, body is %d", name, inner, s.body.Dy())
		}
		if s.tail.Dy() != m.liveTailHeight() {
			t.Errorf("%s: the tail's rows (%d) are not what it asked for (%d)",
				name, s.tail.Dy(), m.liveTailHeight())
		}
	}
}

// TestLayout_RetryWaitIsPaidForByTheRowsItTakes is the specific rung that was
// wrong: the countdown is a meter *and* the offers under it, and a constant
// saying it was one row is how the surface came to overrun the terminal.
func TestLayout_RetryWaitIsPaidForByTheRowsItTakes(t *testing.T) {
	m := layoutStates(t, 110, 30)["waiting to retry"]
	tail := m.liveTail(m.paneWidth())
	if drawn := lipgloss.Height(tail); drawn != 2 {
		t.Fatalf("the retry countdown draws %d rows, expected 2:\n%s", drawn, tail)
	}
	if m.liveTailHeight() != lipgloss.Height(tail) {
		t.Fatalf("the layout budgeted %d rows for a block that draws %d",
			m.liveTailHeight(), lipgloss.Height(tail))
	}
}

// TestLayout_AWrappingHintIsPaidForByTheRowsItTakes is the same defect in the
// bottom panel: a full-screen surface's hint wider than the terminal wrapped
// onto a row the split had not given it, and the frame was only held to the
// terminal by the edge cutting the way out off. The paste reader's hint is
// wider than a 40-column terminal, so it wraps there: the split has to pay
// for the row, the panel has to be exactly the rows it was paid, and the
// whole hint has to be on the screen.
func TestLayout_AWrappingHintIsPaidForByTheRowsItTakes(t *testing.T) {
	m := stagePasted(t, frameModel(t, 40, 30))
	updated, _ := m.runPaste([]string{"/paste", "show", "paste-1.txt"})
	m = updated.(Model)
	if m.state != statePasteView {
		t.Fatalf("state = %v, want the paste reader", m.state)
	}
	hint := m.draftPanel()
	if rows := lipgloss.Height(hint); rows < 2 {
		t.Fatalf("the hint should wrap at 40 columns, it is %d row:\n%s", rows, hint)
	}
	s := m.surface()
	if got, want := lipgloss.Height(m.takeoverPanel(s.bottom.Dx())), s.bottom.Dy(); got != want {
		t.Fatalf("the takeover panel is %d rows, the split gave it %d", got, want)
	}
	view := m.View().Content
	lines := strings.Split(view, "\n")
	if len(lines) != m.height {
		t.Fatalf("surface is %d rows, terminal is %d", len(lines), m.height)
	}
	for i, line := range lines {
		if w := lipgloss.Width(line); w != m.width {
			t.Errorf("row %d is %d columns, terminal is %d", i, w, m.width)
		}
	}
	if screen := stripANSI(view); !strings.Contains(screen, "[esc] back") {
		t.Fatalf("the hint's last words were cut off the screen:\n%s", screen)
	}
}

// TestLayout_ColumnsMatchTheWidthLadder walks the rung the inspector rail
// hangs on: below it the pane is the whole content, at or above
// it the rail and its divider take their columns off the right, and the
// scroll gutter's column comes off the pane either way. The widths straddle
// the rung — 129 and 130 — because the rung is stated in terminal columns
// and compared in content ones, and a walk on one side of it says nothing
// about where the conversion put it.
func TestLayout_ColumnsMatchTheWidthLadder(t *testing.T) {
	for _, width := range []int{60, 80, 110, 129, 130, 144} {
		m := frameModel(t, width, 30)
		c := m.columns()
		if want := width - horizontalPadding*2; c.content.Dx() != want {
			t.Errorf("width %d: content is %d columns, want %d", width, c.content.Dx(), want)
		}
		split := c.content.Dx() >= components.InspectorMinContentWidth
		if m.twoPane() != split {
			t.Errorf("width %d: twoPane = %v, want %v", width, m.twoPane(), split)
		}
		wantPane := c.content.Dx()
		if split {
			rail := m.railWidth(c.content.Dx())
			wantPane -= rail + paneDividerWidth
			if c.inspector.Dx() != rail || c.divider.Dx() != paneDividerWidth {
				t.Errorf("width %d: rail %d + divider %d columns", width, c.inspector.Dx(), c.divider.Dx())
			}
		}
		if c.pane.Dx() != wantPane {
			t.Errorf("width %d: pane is %d columns, want %d", width, c.pane.Dx(), wantPane)
		}
		if c.feed.Dx()+c.gutter.Dx() != c.pane.Dx() {
			t.Errorf("width %d: feed %d + gutter %d is not the pane's %d",
				width, c.feed.Dx(), c.gutter.Dx(), c.pane.Dx())
		}
		if c.gutter.Dx() != components.ScrollGutterWidth {
			t.Errorf("width %d: the gutter is %d columns, want %d",
				width, c.gutter.Dx(), components.ScrollGutterWidth)
		}
	}
}

// TestLayout_TinyTerminalHasNoNegativeColumns: the arithmetic this replaced
// could hand a renderer a negative width, and the first strings.Repeat past
// it would have panicked. A rectangle cannot be smaller than nothing.
func TestLayout_TinyTerminalHasNoNegativeColumns(t *testing.T) {
	for width := 0; width < 8; width++ {
		m := frameModel(t, width, 6)
		c := m.columns()
		for label, r := range map[string]uv.Rectangle{
			"content": c.content, "pane": c.pane, "feed": c.feed, "gutter": c.gutter,
		} {
			if r.Dx() < 0 {
				t.Errorf("width %d: %s is %d columns", width, label, r.Dx())
			}
		}
		if m.contentWidth() < 0 {
			t.Errorf("width %d: contentWidth is %d", width, m.contentWidth())
		}
		// It must also still render rather than panicking on its own chrome.
		_ = m.View().Content
	}
}

// TestLayout_DrawInClipsToItsRectangle is the property the string
// concatenation never had: a block that does not fit is cut at the edge it
// was drawn against, in both directions, and one that is smaller leaves the
// rest of the rectangle alone.
func TestLayout_DrawInClipsToItsRectangle(t *testing.T) {
	scr := uv.NewScreenBuffer(6, 3)
	drawIn(scr, "..........\n..........\n..........\n..........", uv.Rect(1, 1, 3, 1))
	got := strings.Split(renderScreen(scr), "\n")
	want := []string{"      ", " ...  ", "      "}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("row %d = %q, want %q (whole screen: %q)", i, got[i], want[i], got)
		}
	}
}

// TestLayout_TranscriptOriginIsThePanesCorner: the pointer and the render
// read the same rectangle, so a click can never name a row the transcript is
// not drawn on.
func TestLayout_TranscriptOriginIsThePanesCorner(t *testing.T) {
	for _, width := range []int{80, 144} {
		m := frameModel(t, width, 30)
		s := m.surface()
		at := m.transcriptOrigin()
		if at.X != s.pane.Min.X || at.Y != s.view.Min.Y {
			t.Errorf("width %d: origin %v, pane starts at x=%d and the view at y=%d",
				width, at, s.pane.Min.X, s.view.Min.Y)
		}
	}
}

// TestLayout_RailWidensWithTheContent walks the ladder the rail's own width
// hangs on. The numbers are the rule, not a rendering: 46 at the rung, one
// column for every four the content has above it, and a ceiling the rail
// stops at because its blocks have nothing left to do with the room.
func TestLayout_RailWidensWithTheContent(t *testing.T) {
	for _, c := range []struct{ content, rail int }{
		{126, 46},
		{144, 50},
		{160, 54},
		{200, 64},
		{260, 72},
	} {
		var m Model
		if got := m.railWidth(c.content); got != c.rail {
			t.Errorf("content %d: rail is %d columns, want %d", c.content, got, c.rail)
		}
		if c.rail >= c.content-c.rail {
			t.Errorf("content %d: a %d-column rail leaves the transcript the smaller share", c.content, c.rail)
		}
	}
}

// TestLayout_TheRailBesideTheTranscriptIsTheRailAtItsWidth holds the seam
// between the rail's own golden and the frame: past the rung, what the
// terminal gains goes to the rail's blocks rather than to a gap beside a rail
// of the floor's width. The rail painted into the frame is the rail component
// drawn at the ladder's width, cell for cell, at the rung and past it
// (docs/interface/surfaces.md#the-inspector-rail).
func TestLayout_TheRailBesideTheTranscriptIsTheRailAtItsWidth(t *testing.T) {
	for _, width := range []int{130, 144, 200} {
		m := inspectorModel(t, width, 30)
		s := m.surface()
		if got, want := s.inspector.Dx(), components.InspectorWidthFor(m.contentWidth()); got != want {
			t.Fatalf("w%d: the rail is %d columns, the ladder gives %d", width, got, want)
		}
		rail := m.inspectorData().Lines(s.inspector.Dx(), s.body.Dy())
		if len(rail) == 0 {
			t.Fatalf("w%d: the fixture draws no rail", width)
		}
		rows := strings.Split(ansi.Strip(m.View().Content), "\n")
		for i, line := range rail {
			painted := ansi.Cut(rows[s.body.Min.Y+i], s.inspector.Min.X, s.inspector.Max.X)
			if got, want := strings.TrimRight(painted, " "), strings.TrimRight(ansi.Strip(line), " "); got != want {
				t.Errorf("w%d rail row %d is painted %q, the rail at its width draws %q", width, i, got, want)
			}
		}
	}
}

// TestLayout_RailSettingIsHeldToTheLadder: a number is a request, and the
// two limits on it are the rail's own floor and what the terminal has room
// for. Neither is an error — a person who typed 40 gets the narrowest rail
// there is, and one who typed 72 on a terminal that cannot seat it gets the
// widest that fits, because a refused number leaves them with no rail change
// and no idea which of the two they hit.
func TestLayout_RailSettingIsHeldToTheLadder(t *testing.T) {
	for _, c := range []struct{ set, content, want int }{
		{40, 200, 46},  // under the floor
		{60, 200, 60},  // inside the range the ladder allows here
		{72, 144, 50},  // past what this terminal allows
		{100, 400, 72}, // past the ceiling
		{0, 200, 64},   // auto is the ladder
		{-5, 200, 64},  // so is a number that is not one
	} {
		m := Model{terminalState: terminalState{railCols: c.set}}
		if got := m.railWidth(c.content); got != c.want {
			t.Errorf("set %d at content %d: rail is %d columns, want %d",
				c.set, c.content, got, c.want)
		}
	}
}

func TestPadPanel(t *testing.T) {
	for _, c := range []struct {
		name  string
		lines []string
		h     int
		want  string
	}{
		{"short pads to the rows it was given", []string{"a"}, 3, "a\n\n"},
		{"exact is left alone", []string{"a", "b"}, 2, "a\nb"},
		{"overflow is cut at the last row", []string{"a", "b", "c"}, 2, "a\nb"},
		{"no rows draws nothing", []string{"a"}, 0, ""},
		{"no lines still fills the rows", nil, 2, "\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := padPanel(c.lines, c.h); got != c.want {
				t.Errorf("padPanel(%q, %d) = %q, want %q", c.lines, c.h, got, c.want)
			}
		})
	}
}

// padPanel must not write into the caller's slice: the panel's rows are the
// same slice the surface that drew them still holds, and a pad that reached
// into its spare capacity would leave blank rows in it.
func TestPadPanelLeavesTheCallersLinesAlone(t *testing.T) {
	spare := []string{"a", "still here", "and here", "and here"}
	lines := spare[:1]
	if got := padPanel(lines, 3); got != "a\n\n" {
		t.Fatalf("padPanel padded to %q", got)
	}
	if spare[1] != "still here" || spare[2] != "and here" {
		t.Errorf("padPanel wrote through the caller's slice: %q", spare)
	}
}

// One paint renders the bottom panel once. The surface that owns the panel
// decides how many rows the vertical split takes off the transcript, so the
// split renders it — and the draw used to render it a second time to paint
// the same rows.
func TestFrameRendersTheBottomPanelOnce(t *testing.T) {
	for _, c := range []struct {
		name  string
		model func(testing.TB) Model
	}{
		{"the draft box holds the panel", func(t testing.TB) Model { return frameModel(t, 110, 34) }},
		{"a picker holds the panel", pickerModel},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := c.model(t)
			renders := 0
			testHookRenderPanel = func() { renders++ }
			t.Cleanup(func() { testHookRenderPanel = nil })

			if _ = m.View(); renders != 1 {
				t.Fatalf("a frame rendered the bottom panel %d times, want 1", renders)
			}
			renders = 0
			if _ = m.View(); renders != 1 {
				t.Fatalf("the next frame rendered it %d times, want 1", renders)
			}
		})
	}
}

// And the frame is one paint's, not the model's: a model that painted once
// resolves the panel again for the next paint rather than showing the rows it
// drew last time.
func TestFrameIsNotHeldPastThePaint(t *testing.T) {
	m := frameModel(t, 110, 34)
	if m.framed != nil {
		t.Fatal("a model that has not painted holds no frame")
	}
	_ = m.View()
	if m.framed != nil {
		t.Fatal("the frame outlived the paint it was built for")
	}
}

// span is a rectangle from its corners; uv.Rect takes a size.
func span(x0, y0, x1, y1 int) uv.Rectangle {
	return uv.Rectangle{Min: uv.Position{X: x0, Y: y0}, Max: uv.Position{X: x1, Y: y1}}
}

// referenceColumns is the split as it was written before the chat size
// declared it, with the numbers the declaration now holds spelled out: two
// columns of padding, the rail from a content width of 126, a divider column,
// the ladder's 46 columns growing one in four to 72, and a two-column gutter.
func referenceColumns(m Model) paneColumns {
	w, h := max(m.width, 0), max(m.height, 0)
	var cols paneColumns
	cols.content = span(min(2, w), 0, max(w-2, min(2, w)), h)
	cols.pane = cols.content
	if c := cols.content.Dx(); c >= 126 && !m.inspectorHidden() {
		rail := min(46+(c-126)/4, 72)
		if m.railCols > 0 {
			rail = min(max(m.railCols, 46), rail)
		}
		cols.pane = span(cols.content.Min.X, 0, cols.content.Max.X-1-rail, h)
		cols.divider = span(cols.pane.Max.X, 0, cols.pane.Max.X+1, h)
		cols.inspector = span(cols.divider.Max.X, 0, cols.content.Max.X, h)
	}
	cols.feed = span(cols.pane.Min.X, 0, cols.pane.Max.X-2, h)
	cols.gutter = span(cols.feed.Max.X, 0, cols.pane.Max.X, h)
	return cols
}

// TestLayout_ChatDeclarationMatchesToday holds the move: the rectangles the
// resolvers compute from the chat size's declaration are the ones the
// arithmetic they replaced computed, at every width the goldens use, on both
// sides of the rail's rung, and under a given rail width.
func TestLayout_ChatDeclarationMatchesToday(t *testing.T) {
	widths := append([]int{20, 125, 129, 130, 131, 160, 200, 300}, goldenWidths...)
	for _, width := range widths {
		for _, railCols := range []int{0, 60, 200} {
			m := frameModel(t, width, 40)
			m.railCols = railCols
			want := referenceColumns(m)
			if got := m.resolveColumns(); got != want {
				t.Errorf("width %d rail %d: columns = %+v, want %+v", width, railCols, got, want)
			}

			s := m.resolveSurface()
			if s.paneColumns != want {
				t.Errorf("width %d rail %d: the surface's columns drifted from the split", width, railCols)
			}
			c := want.content
			bottom := m.bottomRows()
			wantRows := []uv.Rectangle{
				span(c.Min.X, 0, c.Max.X, 1),
				span(c.Min.X, 1, c.Max.X, 2),
				span(c.Min.X, 2, c.Max.X, 40-bottom),
				span(c.Min.X, 40-bottom, c.Max.X, 40),
			}
			gotRows := []uv.Rectangle{s.header, s.rail, s.body, s.bottom}
			for i := range wantRows {
				if c.Empty() {
					break
				}
				if gotRows[i] != wantRows[i] {
					t.Errorf("width %d rail %d: row region %d = %v, want %v", width, railCols, i, gotRows[i], wantRows[i])
				}
			}
		}
	}
}

// TestLayout_RailFoldAndFloorAreTheDeclarations pins the two numbers the rail
// is stated by to the component's own, so a rung moved there is moved here.
func TestLayout_RailFoldAndFloorAreTheDeclarations(t *testing.T) {
	rail := chatLayout.Rail
	if rail.fold != components.InspectorMinContentWidth || rail.n != components.InspectorWidth {
		t.Errorf("rail fold %d floor %d, want %d and %d", rail.fold, rail.n,
			components.InspectorMinContentWidth, components.InspectorWidth)
	}
}
