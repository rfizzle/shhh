package chat

// A fold keeps the reader's place: opening or closing a card, a diff row or an
// output body leaves the row that was toggled on the screen line it stood on,
// and a fold above or below the pane leaves the pane's top line where it was.

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Where the body a card opens runs past the bottom, the pane scrolls as far as
// shows it and no further: the header is still on the pane, and the pane is at
// the end of what there is.
func TestFold_AnOpenBodyPastTheBottomScrollsTheMinimum(t *testing.T) {
	for _, width := range []int{80, 110} {
		m := longTranscript(t, width, 14)
		m.viewport.GotoBottom()
		m.atBottom = true
		before := screenRow(m, "Marker 13")
		if before < 0 {
			t.Fatal("the last step should be on the pane at the end")
		}
		x, y := at(t, m, lineOf(t, m, "Marker 13")-1, 0)
		m = click(t, m, x, y)
		if !cardOpenOn(t, m, "Marker 13") {
			t.Fatal("the click did not open the card")
		}
		if got := screenRow(m, "Marker 13"); got < 0 || got > before {
			t.Fatalf("w%d: the step went from row %d to %d; it should stay on the pane and only move up", width, before, got)
		}
		if !m.viewport.AtBottom() {
			t.Fatalf("w%d: the pane scrolled short of the end of the body", width)
		}
	}
}

// A call of an open card does not open in place: its row opens its own view,
// and esc there comes back to the card with the pane where it was.
func TestFold_ACallsViewComesBackToTheSameRow(t *testing.T) {
	for _, width := range []int{80, 110} {
		m := longTranscript(t, width, 14)
		m = scrollTo(t, m, "Marker 03", 8)
		openStepCard(t, &m, "Marker 03")
		m.invalidateRenderCache()
		m.viewport.SetLines(m.renderHistoryLines())
		x, y := at(t, m, lineOf(t, m, " matches"), 0)
		offset := m.viewport.YOffset()
		m = click(t, m, x, y)
		if m.state != stateOutputFull {
			t.Fatalf("w%d: the call's row should open its view, state %d", width, m.state)
		}
		updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		m = updated.(Model)
		if m.viewport.YOffset() != offset || screenRow(m, "Marker 03") != 8 {
			t.Fatalf("w%d: the view came back to offset %d, want %d", width, m.viewport.YOffset(), offset)
		}
	}
}

// longTranscript is n steps, each a line of prose that names it and a card of
// two calls, closed at the rung. Every step is as tall as the others, so a
// test can name a step and ask where it stands.
func longTranscript(t *testing.T, width, n int) Model {
	t.Helper()
	m := activityModel(t)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 30})
	m = updated.(Model)
	m.pointer.mouseOn = true
	m.transcript = []entry{{kind: entryUser, text: "go through the packages"}}
	for i := 0; i < n; i++ {
		m.transcript = append(m.transcript,
			entry{kind: entryAssistant, text: fmt.Sprintf("Marker %02d is where this step starts.", i)},
			readEntry(fmt.Sprintf("pkg/p%02d/a.go", i), 100*time.Millisecond),
			searchEntry(fmt.Sprintf("needle%02d", i), 100*time.Millisecond))
	}
	m.invalidateRenderCache()
	m.viewport.SetLines(m.renderHistoryLines())
	return m
}

// screenRow is the pane row the first line holding s stands on, or -1 where it
// is not on the screen.
func screenRow(m Model, s string) int {
	for i, l := range contentLines(m) {
		if strings.Contains(l, s) {
			row := i - m.viewport.YOffset()
			if row < 0 || row >= m.paneRows() {
				return -1
			}
			return row
		}
	}
	return -1
}

// scrollTo puts the first line holding s on pane row `row`.
func scrollTo(t *testing.T, m Model, s string, row int) Model {
	t.Helper()
	m.viewport.SetYOffset(lineOf(t, m, s) - row)
	m.atBottom = m.viewport.AtBottom()
	return m
}

// cardOpenOn reports whether the card kept on the step named is open.
func cardOpenOn(t *testing.T, m Model, marker string) bool {
	t.Helper()
	es := *m.entries()
	for i, e := range es {
		if strings.Contains(e.text, marker) {
			blk, ok := m.cardBlockAt(es, i)
			if !ok {
				t.Fatalf("no card follows %q", marker)
			}
			return m.cardOpen(blk, es)
		}
	}
	t.Fatalf("no step says %q", marker)
	return false
}

func TestFold_AClickOnACardKeepsItsHeaderOnItsRow(t *testing.T) {
	for _, width := range []int{80, 110} {
		for _, row := range []int{2, 10} {
			m := longTranscript(t, width, 14)
			m = scrollTo(t, m, "Marker 06", row)
			header := lineOf(t, m, "Marker 06") - 1
			for _, wantOpen := range []bool{true, false} {
				x, y := at(t, m, header, 0)
				m = click(t, m, x, y)
				if cardOpenOn(t, m, "Marker 06") != wantOpen {
					t.Fatalf("w%d row %d: the click left the card open=%v", width, row, !wantOpen)
				}
				if got := screenRow(m, "Marker 06"); got != row {
					t.Fatalf("w%d row %d: open=%v put the step on row %d", width, row, wantOpen, got)
				}
			}
		}
	}
}

// A reader pinned to the live end who opens a card higher up the pane keeps
// the card where it was: the body fits, so nothing has to scroll.
func TestFold_AClickWhilePinnedToTheEndStaysPut(t *testing.T) {
	m := longTranscript(t, 80, 14)
	m.viewport.GotoBottom()
	m.atBottom = true
	// The card of the second-last step is two steps above the end.
	row := screenRow(m, "Marker 12")
	if row < 0 {
		t.Fatal("the fixture's last steps should be on screen at the end")
	}
	x, y := at(t, m, lineOf(t, m, "Marker 12")-1, 0)
	m = click(t, m, x, y)
	if !cardOpenOn(t, m, "Marker 12") {
		t.Fatal("the click did not open the card")
	}
	if got := screenRow(m, "Marker 12"); got != row {
		t.Fatalf("opening a card that fits moved its step from row %d to row %d", row, got)
	}
}

// Under reading mode, enter on a card and enter again keep its header where it
// stood too.
func TestFold_EnterInReadingModeKeepsTheHeaderOnItsRow(t *testing.T) {
	for _, width := range []int{80, 110} {
		m := longTranscript(t, width, 14)
		m = scrollTo(t, m, "Marker 06", 10)
		updated, _ := m.Update(readingChord())
		m = updated.(Model)
		es := *m.entries()
		for i, e := range es {
			if strings.Contains(e.text, "Marker 06") {
				m.focusIdx = i
			}
		}
		m.refreshFocusView()
		if m.state != stateFocus {
			t.Fatal("ctrl+o should enter reading mode")
		}
		row := screenRow(m, "Marker 06")
		for _, wantOpen := range []bool{true, false} {
			updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			m = updated.(Model)
			if cardOpenOn(t, m, "Marker 06") != wantOpen {
				t.Fatalf("w%d: enter left the card open=%v", width, !wantOpen)
			}
			if got := screenRow(m, "Marker 06"); got != row {
				t.Fatalf("w%d: open=%v moved the step from row %d to %d", width, wantOpen, row, got)
			}
		}
	}
}

// openStepCard opens the card of the step named by marker, as the reader's own
// enter leaves it.
func openStepCard(t *testing.T, m *Model, marker string) {
	t.Helper()
	es := *m.entries()
	for i, e := range es {
		if strings.Contains(e.text, marker) {
			es[i].stepFold = foldOpen
			return
		}
	}
	t.Fatalf("no step says %q", marker)
}

// Esc folds every row the reader opened at once. The line the reader is
// looking at stays on its pane row whether the cards it folds stand above it,
// are the card it is in, or are below the pane, wherever the pane has room
// above to give back.
func TestFold_EscKeepsTheLineUnderTheEyeOnItsRow(t *testing.T) {
	for _, width := range []int{80, 110} {
		for _, row := range []int{0, 3, 9} {
			for _, open := range [][]string{{"Marker 02"}, {"Marker 07"}, {"Marker 11"}, {"Marker 02", "Marker 07", "Marker 11"}} {
				m := longTranscript(t, width, 14)
				for _, s := range open {
					openStepCard(t, &m, s)
				}
				m.invalidateRenderCache()
				m.viewport.SetLines(m.renderHistoryLines())
				m = scrollTo(t, m, "Marker 07", row)
				updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
				m = updated.(Model)
				if cardOpenOn(t, m, "Marker 07") && len(open) > 0 && open[0] != "Marker 02" && open[0] != "Marker 11" {
					t.Fatalf("w%d row %d %v: esc left the card open", width, row, open)
				}
				if got := screenRow(m, "Marker 07"); got != row {
					t.Fatalf("w%d row %d open %v: esc moved the line from row %d to row %d", width, row, open, row, got)
				}
			}
		}
	}
}
