package chat

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// paletteDown presses the pointer's down key n times.
func paletteDown(t *testing.T, m Model, n int) Model {
	t.Helper()
	for range n {
		next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
		m = next.(Model)
	}
	return m
}

// scrollingPalette is the palette open on a screen too short for its list, so
// that the last match is not on the first page.
func scrollingPalette(t *testing.T) Model {
	t.Helper()
	return paletteOn(t, frameModel(t, 110, 30), "")
}

// selectableRows is how many rows of the palette a pointer can land on.
func selectableRows(m Model) int {
	n := 0
	for _, r := range m.palette.rows {
		if !r.header {
			n++
		}
	}
	return n
}

// Every match is a row the pointer can reach: it walks from the first row to
// the last, the last row is on the screen when it gets there, and the card's
// markers say what is above it.
func TestPalette_ThePointerWalksToTheLastMatch(t *testing.T) {
	m := scrollingPalette(t)
	lastIdx := len(m.palette.rows) - 1
	if last := m.palette.rows[lastIdx]; last.header || last.label == "" {
		t.Fatalf("the palette hands the card every match, not a count of the rest: %+v", last)
	}
	if budget := m.picker.card.ListBudget(m.contentWidth()); budget >= len(m.palette.rows) {
		t.Fatalf("the fixture has to need scrolling: %d rows in a budget of %d", len(m.palette.rows), budget)
	}
	m = paletteDown(t, m, selectableRows(m)-1)
	row, ok := m.paletteFocus()
	if !ok || m.picker.card.Focus != lastIdx || row.label != m.palette.rows[lastIdx].label {
		t.Fatalf("the pointer should end on the last entry, focus %d of %d: %+v", m.picker.card.Focus, lastIdx, row)
	}
	view := ansi.Strip(strings.Join(m.pickerLines(), "\n"))
	if !strings.Contains(view, "❯ "+row.label) {
		t.Fatalf("the pointer's row should be on the screen:\n%s", view)
	}
	if !strings.Contains(view, "↑") {
		t.Fatalf("the window should say what is above it:\n%s", view)
	}
}

// The row that opens the rest opens it where it stood, and the pointer is on
// the first command it revealed.
func TestPalette_MoreCommandsOpensInPlaceAndPointsAtTheFirst(t *testing.T) {
	m := scrollingPalette(t)
	for range len(m.palette.rows) {
		if row, ok := m.paletteFocus(); ok && row.more > 0 {
			break
		}
		m = paletteDown(t, m, 1)
	}
	at := m.picker.card.Focus
	if row, _ := m.paletteFocus(); row.more == 0 {
		t.Fatal("the pointer should reach the row that opens the rest")
	}
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.palette == nil || !m.palette.opened {
		t.Fatal("the palette should stay open, with the rest opened")
	}
	if m.picker.card.Focus != at {
		t.Fatalf("the pointer should sit where the row was (%d), got %d", at, m.picker.card.Focus)
	}
	row, ok := m.paletteFocus()
	if !ok || row.group != paletteCommands || row.core || row.more > 0 {
		t.Fatalf("the pointer should be on the first revealed command, got %+v", row)
	}
	m = paletteDown(t, m, 1)
	if row, _ := m.paletteFocus(); row.core || row.group != paletteCommands {
		t.Fatalf("down should reach the next advanced command, got %+v", row)
	}
	if view := ansi.Strip(strings.Join(m.pickerLines(), "\n")); !strings.Contains(view, "❯ "+m.palette.rows[m.picker.card.Focus].label) {
		t.Fatalf("the pointer's row should be on the screen:\n%s", view)
	}
}

// A refresh that is not a new query leaves the pointer on its entry, and a
// new query puts it back on the first match.
func TestPalette_ARefreshKeepsThePointerAndAQueryResetsIt(t *testing.T) {
	m := paletteDown(t, scrollingPalette(t), 7)
	want, _ := m.paletteFocus()

	m.refreshPalette()
	if got, _ := m.paletteFocus(); got.label != want.label || got.text != want.text {
		t.Fatalf("a refresh should keep the pointer on %q, got %q", want.label, got.label)
	}

	resized, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 36})
	m = resized.(Model)
	if got, _ := m.paletteFocus(); got.label != want.label {
		t.Fatalf("a resize should keep the pointer on %q, got %q", want.label, got.label)
	}
	if view := ansi.Strip(strings.Join(m.pickerLines(), "\n")); !strings.Contains(view, "❯ "+want.label) {
		t.Fatalf("the pointer's row should still be on the screen after a resize:\n%s", view)
	}

	m = typeChars(t, m, "c")
	if m.picker.card.Focus != m.picker.card.FirstSelectable() {
		t.Fatalf("a new query should start at the first match, focus %d", m.picker.card.Focus)
	}
}
