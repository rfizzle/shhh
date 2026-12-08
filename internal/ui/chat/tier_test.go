package chat

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// coreTierLimit is how many commands a first week is allowed to need. The tier
// is one field on each command's row (slashCommand.core), so amending the set
// is a one-line change per command; this is the size it may not outgrow.
const coreTierLimit = 12

func coreNames() []string {
	var names []string
	for _, c := range slashCommands() {
		if c.core {
			names = append(names, c.name)
		}
	}
	return names
}

func TestTheCoreTierIsADozenAtMost(t *testing.T) {
	names := coreNames()
	if len(names) > coreTierLimit {
		t.Fatalf("the core tier holds %d commands and may hold %d: %s. Take one out of the core tier by deleting its `core: true` before adding another",
			len(names), coreTierLimit, strings.Join(names, " "))
	}
	if len(names) == 0 {
		t.Fatal("no command is core: /help and the palette would open on nothing")
	}
}

// The reading is one entry in the core tier, and every deep link into it is
// advanced.
func TestTheReadingIsOneCoreEntry(t *testing.T) {
	links := []string{"/sources", "/steps", "/plan", "/readings", "/turns", "/alerts", "/stats", "/safety"}
	for _, c := range slashCommands() {
		if slices.Contains(links, c.name) && c.core {
			t.Errorf("%s is a deep link into the reading and should be advanced", c.name)
		}
	}
	if !slices.Contains(coreNames(), "/context") {
		t.Errorf("the reading's one core entry is /context, core is %v", coreNames())
	}
}

func TestHelpOpensOnTheCoreTierAndOneRowForTheRest(t *testing.T) {
	m := frameModel(t, 110, 40)
	core := m.helpSheetAt(false)[0]
	all := m.helpSheetAt(true)[0]

	var heads []string
	for _, r := range core.rows {
		heads = append(heads, r.head[0])
	}
	if last := heads[len(heads)-1]; last != "/help "+helpAll {
		t.Fatalf("the last row should be the one that opens the rest, got %q", last)
	}
	if len(core.rows) > coreTierLimit+1 {
		t.Fatalf("the core view has %d rows, want at most %d", len(core.rows), coreTierLimit+1)
	}
	if len(all.rows) <= len(core.rows) {
		t.Fatalf("the opened view should hold more rows than the core one: %d against %d", len(all.rows), len(core.rows))
	}
	for _, r := range all.rows {
		if strings.HasPrefix(r.head[0], "/help "+helpAll) {
			t.Fatal("the opened view has nothing left to open")
		}
	}
	// Core first in the opened view.
	if got := all.rows[0].head[0]; got != core.rows[0].head[0] {
		t.Fatalf("the opened view should begin with the core tier, got %q first", got)
	}
}

func TestHelpAllWritesEveryCommand(t *testing.T) {
	m := frameModel(t, 110, 40)
	next, _ := m.runCommand("/help all", "/help")
	got := next.(Model)
	last := got.transcript[len(got.transcript)-1].text
	const alerts, opener = "every alert the session has had", "commands, each with its paragraph. Every one"
	if !strings.Contains(last, alerts) || strings.Contains(last, opener) {
		t.Fatalf("/help all should write every command and no row to open more:\n%s", last)
	}
	next, _ = m.runCommand("/help keys", "/help")
	last = next.(Model).transcript[len(next.(Model).transcript)-1].text
	if strings.Contains(last, alerts) || !strings.Contains(last, opener) {
		t.Fatalf("/help with other words should write the core tier and the row that opens the rest:\n%s", last)
	}
}

func TestPaletteOpensOnTheCoreTierAndTheRowOpensTheRest(t *testing.T) {
	m := openPaletteWith(t, paletteModel(t), "")
	labels := paletteLabels(m)
	if slices.Contains(labels, "/alerts") || !slices.Contains(labels, "more commands") {
		t.Fatalf("the palette should open on the core tier and one row for the rest, got %v", labels)
	}
	// Enter on the row opens the rest in place.
	for i, r := range m.palette.rows {
		if r.more > 0 {
			m.picker.card.Focus = i
		}
	}
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(Model)
	if m.palette == nil {
		t.Fatal("the row that opens the rest should leave the palette open")
	}
	// The card's rows are bounded by the panel, so the opened state is read
	// off the palette's own rows: no row to open more, and the advanced
	// commands among what it matched.
	if !m.palette.opened || slices.Contains(paletteLabels(m), "more commands") {
		t.Fatalf("the opened palette should have no row to open more, got %v", paletteLabels(m))
	}
	if folded := paletteMatches(m.palette.all, ""); !slices.ContainsFunc(folded, func(e paletteEntry) bool { return e.text == "/alerts" }) {
		t.Fatal("the opened palette should reach the advanced commands")
	}
}

// Typing filters over every command whichever tier it is in. A command that
// opens one of the rail's screens is found as that screen's row, first.
func TestPaletteSearchFindsEveryCommandWhateverItsTier(t *testing.T) {
	base := paletteModel(t)
	for _, c := range slashCommands() {
		if c.enabled != nil && !c.enabled(&base) {
			continue
		}
		m := openPaletteWith(t, base, strings.TrimPrefix(c.name, "/"))
		if row, ok := m.paletteFocus(); ok && row.door != "" && row.text == c.name {
			continue
		}
		if !slices.Contains(paletteLabels(m), c.name) {
			t.Errorf("typing %s into the palette should find it (core %v), got %v", c.name, c.core, paletteLabels(m))
		}
	}
}
