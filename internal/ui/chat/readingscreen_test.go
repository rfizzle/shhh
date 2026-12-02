package chat

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/rfizzle/shhh/internal/ui/golden"
	"github.com/rfizzle/shhh/internal/ui/keys"
)

// onTab reports that the reading is up with tab t in front.
func onTab(m Model, t readingTab) bool {
	r := m.screens.reading()
	return m.state == stateReading && r != nil && r.at == t
}

// readingPress answers one key on the reading through the key ladder.
func readingPress(t *testing.T, m Model, msg tea.KeyPressMsg) Model {
	t.Helper()
	next, _, handled := m.updateKey(msg)
	if !handled {
		t.Fatalf("the reading did not take %q", msg.String())
	}
	return next.(Model)
}

var (
	tabKey      = tea.KeyPressMsg{Code: tea.KeyTab}
	shiftTabKey = tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	escKey      = tea.KeyPressMsg{Code: tea.KeyEscape}
	listKey     = tea.KeyPressMsg{Code: '?', Text: "?"}
)

// Every reading command is a deep link: it opens the one reading, over the
// rail, with its own tab in front, and the strip names that tab.
func TestReading_EachCommandOpensItsTab(t *testing.T) {
	specs := readingTabs()
	for tab := range readingTabCount {
		m := turnsModel(t)
		if offered := specs[tab].offered; offered != nil && !offered(m) {
			continue
		}
		screen, notice := specs[tab].build(m)
		if notice != "" {
			continue
		}
		next, _ := m.openReadingOn(tab, screen)
		m = next.(Model)
		if !onTab(m, tab) || !m.inspectorHidden() {
			t.Errorf("%s: the reading is not up on its tab over the rail", specs[tab].label)
		}
		strip := stripANSI(m.readingLines(130, 40)[0])
		if !strings.Contains(strip, "❯ "+specs[tab].label) {
			t.Errorf("%s: the strip does not stand on the tab: %q", specs[tab].label, strip)
		}
	}
	m := sendText(t, turnsModel(t), "/turns")
	if !onTab(m, tabTurns) {
		t.Fatalf("/turns did not open the reading on its tab, state %d", m.state)
	}
}

// The tab key walks the strip both ways and comes round, and esc leaves the
// reading from whichever tab is in front in one press, with the draft as it
// was.
func TestReading_TheTabKeyWalksTheStripAndEscLeavesFromAnyTab(t *testing.T) {
	m := turnsModel(t)
	m.input.SetValue("half a sentence")
	m = sendText(t, m, "/turns")
	m.input.SetValue("half a sentence")
	r := m.screens.reading()
	for range r.tabs {
		m = readingPress(t, m, tabKey)
	}
	if !onTab(m, tabTurns) {
		t.Fatalf("the strip did not come round to where it started, on %d", m.screens.reading().at)
	}
	m = readingPress(t, m, shiftTabKey)
	want := r.tabs[len(r.tabs)-1]
	for i, tab := range r.tabs {
		if tab == tabTurns && i > 0 {
			want = r.tabs[i-1]
		}
	}
	if !onTab(m, want) {
		t.Fatalf("shift+tab did not walk the strip back, on %d", m.screens.reading().at)
	}
	m = readingPress(t, m, escKey)
	if m.state == stateReading || m.screens.reading() != nil {
		t.Fatalf("esc did not leave the reading, state %d", m.state)
	}
	if got := m.input.Value(); got != "half a sentence" {
		t.Fatalf("leaving the reading changed the draft: %q", got)
	}
}

// TestGolden_ReadingTabs captures the reading on every tab, walked with the
// tab key from /turns, and the line it leaves where the draft was.
func TestGolden_ReadingTabs(t *testing.T) {
	captureBoundedGolden(t, "reading-tabs", "the reading on each of its tabs", goldenWidths, func(width int) []golden.Panel {
		m := sendText(t, heldScreensModel(t), "/turns")
		var panels []golden.Panel
		for range m.screens.reading().tabs {
			name := m.readingTabName(m.screens.reading().at)
			panels = append(panels, golden.Panel{Label: "the " + name + " tab", View: strings.Join(m.readingLines(width, 30), "\n")})
			m = readingPress(t, m, tabKey)
		}
		return append(panels, golden.Panel{Label: "the line it leaves where the draft was", View: m.takeoverPanel(width)})
	})
}

// `?` on a tab answers with the tab's own keys and the reading's beside them,
// and the line left where the draft was offers the next tab.
func TestReading_KeysListTheTabsAndTheReadings(t *testing.T) {
	m := sendText(t, turnsModel(t), "/turns")
	m = readingPress(t, m, listKey)
	view := stripANSI(strings.Join(m.readingLines(130, 40), "\n"))
	for _, want := range []string{keys.Words(keys.Tabs.Next), keys.Words(keys.Tabs.Prev), keys.Words(keys.Screen.Move)} {
		if !strings.Contains(view, want) {
			t.Errorf("the register under `?` lacks %q:\n%s", want, view)
		}
	}
	if hint := stripANSI(joinSegs(m.renderReadingHint())); !strings.Contains(hint, keys.Words(keys.Tabs.Next)) {
		t.Errorf("the hint does not offer the next tab: %q", hint)
	}
}
