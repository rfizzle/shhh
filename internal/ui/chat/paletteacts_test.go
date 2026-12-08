package chat

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/rfizzle/shhh/internal/ui/keys"
)

// paletteLeftOut are the draft's keys the palette lists no row for, each with
// why: what they do is done where the keyboard already is.
var paletteLeftOut = map[string]string{
	keys.Words(keys.Draft.Send):        "sending is the draft's own enter",
	keys.Words(keys.Draft.Newline):     "typing",
	keys.Words(keys.Draft.Complete):    "typing: it completes what is in the draft",
	keys.Words(keys.Draft.Palette):     "the palette itself",
	keys.Words(keys.Draft.HistoryPrev): "moving through the history",
	keys.Words(keys.Draft.HistoryNext): "moving through the history",
	keys.Words(keys.Draft.PointUp):     "moving the pointer",
	keys.Words(keys.Draft.PointDown):   "moving the pointer",
	keys.Words(keys.Draft.PageUp):      "paging",
	keys.Words(keys.Draft.PageDown):    "paging",
	keys.Words(keys.Draft.Clear):       "esc is the palette's own way out, and the draft's after it",
}

// unboundCommand is the command that reaches each act the shipped keyboard
// gives no key and the palette lists as a command's row. The mouse is the one
// that is a row of its own, since /ui mouse takes an argument.
var unboundCommand = map[string]string{
	keys.Words(keys.Draft.Agents):    "/agents",
	keys.Words(keys.Draft.Backlog):   "/todo",
	keys.Words(keys.Draft.KeyList):   "/help",
	keys.Words(keys.Draft.Reasoning): "/reasoning",
}

// Every key the draft answers is a palette act, a command's chord drawn on
// that command's row, or a key the palette leaves out for a reason — never
// none of them, and never two.
func TestPaletteActs_EveryDraftKeyIsReachedOrLeftOutOnPurpose(t *testing.T) {
	commandKeys := map[string]string{}
	for _, c := range slashCommands() {
		if c.chord() != "" {
			commandKeys[c.chord()] = c.name
		}
	}
	for _, o := range keys.InputOffers() {
		for i, b := range o.Binds {
			act := i < len(o.Acts) && o.Acts[i].Name != ""
			command, onCommand := commandKeys[keys.Shown(b)]
			if !keys.Bound(b) {
				// An act the keyboard gives no key is reached by its command.
				command = unboundCommand[keys.Words(b)]
				onCommand = false
				for _, c := range slashCommands() {
					onCommand = onCommand || (command != "" && c.name == command)
				}
			}
			_, left := paletteLeftOut[keys.Words(b)]
			n := 0
			for _, yes := range []bool{act, onCommand, left} {
				if yes {
					n++
				}
			}
			if n != 1 {
				t.Errorf("%s (%s): act %v, on %q %v, left out %v — want exactly one", keys.Shown(b), keys.Words(b), act, command, onCommand, left)
			}
			if act {
				if _, ok := chordPress(b); !ok && !runsWithoutKey(b) {
					t.Errorf("the act %q has no press the runtime spells as %v", o.Acts[i].Name, b.Keys())
				}
			}
		}
	}
}

// Each spelling the register ships round-trips to a press, so a palette row
// presses exactly the key it draws.
func TestPaletteActs_ChordPressSpellsTheKeyItDraws(t *testing.T) {
	for _, spelled := range []string{"ctrl+o", "ctrl+p", "shift+f8", "shift+f7", "f2", "right", "shift+right", "ctrl+space", "ctrl+]", "ctrl+l"} {
		press, ok := spellPress(spelled)
		if !ok || press.String() != spelled {
			t.Errorf("%q pressed as %q (%v)", spelled, press.String(), ok)
		}
	}
	if _, ok := spellPress("hyper+q"); ok {
		t.Error("a modifier the runtime does not have should be no press")
	}
}

// A row does what its chord does: the palette closes, and the session is the
// one the chord typed at the draft would have left.
func TestPaletteActs_ARowDoesWhatItsChordDoes(t *testing.T) {
	for _, c := range []struct {
		name string
		bind keys.Binding
		same func(a, b Model) bool
	}{
		{"reading mode", keys.Draft.Reading, func(a, b Model) bool { return a.state == b.state && a.state == stateFocus }},
		{"mouse", keys.Draft.Mouse, func(a, b Model) bool { return a.pointer.mouseOn == b.pointer.mouseOn }},
		{"redraw", keys.Draft.Redraw, func(a, b Model) bool { return a.state == b.state }},
		{"search the input history", keys.Draft.HistorySearch, func(a, b Model) bool {
			return (a.histSearch != nil) == (b.histSearch != nil) && a.histSearch != nil
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			base := paletteModel(t)
			base.inputHistory = []string{"run the tests"}
			base.appendEntry(entry{kind: entryTool, text: "go test ./..."})
			var pressed tea.Model
			if press, ok := chordPress(c.bind); ok {
				pressed, _ = base.Update(press)
			} else if runsWithoutKey(c.bind) {
				// The mouse ships with no key: its row runs the toggle itself.
				pressed, _ = base.toggleMouse()
			} else {
				t.Fatal("no press for the chord")
			}

			m := openPaletteWith(t, base, c.name)
			row, ok := m.paletteFocus()
			if !ok || row.act == nil || row.label != c.name {
				t.Fatalf("typing %q should put its act under the pointer, got %+v", c.name, row)
			}
			if row.meta != keys.Shown(c.bind) {
				t.Errorf("the row should be drawn with its chord, got %q", row.meta)
			}
			ran, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			got := ran.(Model)
			if got.palette != nil {
				t.Fatal("running an act should close the palette")
			}
			if !c.same(got, pressed.(Model)) {
				t.Errorf("the row and the chord left different sessions: state %d against %d", got.state, pressed.(Model).state)
			}
		})
	}
}

// The four acts the shipped keyboard gives no key: the mouse is a palette row
// with no chord drawn that still flips reporting, the manager, the backlog and
// the key list are their commands' rows with no chord drawn, and the retired
// chords do nothing at the draft.
func TestPaletteActs_ActsWithNoKeyRunFromTheirRowsAndDrawNoChord(t *testing.T) {
	base := paletteModel(t)
	m := openPaletteWith(t, base, "mouse")
	row, ok := m.paletteFocus()
	if !ok || row.act == nil || row.label != "mouse" {
		t.Fatalf("typing mouse should put its act under the pointer, got %+v", row)
	}
	if row.meta != "" {
		t.Errorf("the mouse row has no key to draw, got %q", row.meta)
	}
	was := base.pointer.mouseOn
	ran, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := ran.(Model); got.palette != nil || got.pointer.mouseOn == was {
		t.Errorf("the row should close the palette and flip the mouse: palette %v, on %v -> %v", got.palette != nil, was, got.pointer.mouseOn)
	}

	for _, name := range []string{"/agents", "/todo", "/help"} {
		for _, c := range slashCommands() {
			if c.name == name && c.chord() != "" {
				t.Errorf("%s still draws the chord %q on its palette row", name, c.chord())
			}
		}
	}

	for _, press := range []tea.KeyPressMsg{{Code: tea.KeyF12}, {Code: 'f', Mod: tea.ModCtrl}, {Code: 'x', Mod: tea.ModCtrl}, {Code: ']', Mod: tea.ModCtrl}} {
		next, _ := base.Update(press)
		if got := next.(Model); got.state != base.state || got.pointer.mouseOn != base.pointer.mouseOn {
			t.Errorf("%s should do nothing now, state %d -> %d", press.String(), base.state, got.state)
		}
	}
}

// The offered next step survives the palette chord, so its row takes it into
// the draft the way the arrow does.
func TestPaletteActs_TheSuggestionRowTakesTheOffer(t *testing.T) {
	m := paletteModel(t)
	m.suggest.text = "run the tests"
	if !m.suggestionShown() {
		t.Fatal("fixture: the offer should be drawn")
	}
	m = openPaletteWith(t, m, "take the suggestion")
	row, ok := m.paletteFocus()
	if !ok || row.act == nil || row.dim != "" {
		t.Fatalf("the offer's row should be live, got %+v", row)
	}
	ran, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := ran.(Model).input.Value(); got != "run the tests" {
		t.Fatalf("the row should put the offer in the draft, got %q", got)
	}
}

// An act that cannot run now is greyed as an unreachable command is, with
// the reason its own handler gives and a short field in place of its chord.
func TestPaletteActs_AnActThatCannotRunIsGreyed(t *testing.T) {
	m := paletteModel(t)
	m.setTurnState(stateStreaming)
	m = openPaletteWith(t, m, "suspend")
	row, ok := m.paletteFocus()
	if !ok || row.label != "suspend" {
		t.Fatalf("suspend should be found mid-turn, got %+v", row)
	}
	if row.dim == "" || row.meta != idleOnlyMeta {
		t.Fatalf("suspend mid-turn should be greyed with %q, got dim %q meta %q", idleOnlyMeta, row.dim, row.meta)
	}
	if view := m.picker.card.View(110); !strings.Contains(view, "⊘ suspend") {
		t.Fatalf("the card should draw the act greyed:\n%s", view)
	}

	idle := openPaletteWith(t, paletteModel(t), "next agent")
	row, ok = idle.paletteFocus()
	if !ok || row.dim == "" || row.meta != actOffMeta {
		t.Fatalf("with no agent the walk should be greyed with %q, got %+v", actOffMeta, row)
	}
	if ready := openPaletteWith(t, paletteModel(t), "reading mode"); func() bool { r, _ := ready.paletteFocus(); return r.dim != "" }() {
		t.Fatal("reading mode always opens, so it is never greyed")
	}
}

// Every rail door has a row in the palette's SCREENS group, named as the rail
// names the block — two blocks sharing a door share one row, named for both —
// and both read the one command table: the row's command is the one the door
// runs, and the row opens what the heading's click opens.
func TestPaletteScreens_EveryRailDoorHasARowFromTheCommandTable(t *testing.T) {
	order := paletteDoorOrder()
	doors := railDoorSet()
	if len(order) != len(doors) {
		t.Errorf("the palette lists %d doors and the rail has %d: %v", len(order), len(doors), order)
	}
	for block := range doors {
		if n := len(slices.DeleteFunc(slices.Clone(order), func(b string) bool { return b != block })); n != 1 {
			t.Errorf("the %s door is listed %d times in the palette", block, n)
		}
		name := railDoorCommand(block)
		if c, ok := commands()[name]; !ok || c.slash == nil {
			t.Errorf("the %s door runs %q, which is no row of the command table", block, name)
		}
	}

	for _, c := range []struct {
		block string
		model func(*testing.T) Model
	}{
		{components.RailSummary, railSummaryModel},
		{components.RailTurn, railTurnModel},
		{components.RailAlerts, railAlertsModel},
		{components.RailChanges, railDoorModel},
		{components.RailAgents, railDoorModel},
		{components.RailProcesses, railProcessesModel},
		{components.RailCalls, railProcessesModel},
		{components.RailSteps, railStepsModel},
		{components.RailPlan, railPlanModel},
		{components.RailTodo, railTodoModel},
		{components.RailContext, railDoorModel},
		{components.RailSpend, railDoorModel},
		{components.RailTools, railToolsModel},
		{components.RailWhole, railDoorModel},
	} {
		t.Run(c.block, func(t *testing.T) {
			m := openPaletteWith(t, c.model(t), "")
			names := func(e paletteEntry) bool { return e.door != "" && slices.Contains(e.match, c.block) }
			at := slices.IndexFunc(m.palette.all, names)
			if at < 0 {
				t.Fatalf("the palette has no row for the %s door", c.block)
			}
			row := m.palette.all[at]
			if row.group != paletteScreens || !slices.Contains(strings.Split(row.label, " AND "), c.block) || row.text != railDoorCommand(c.block) {
				t.Fatalf("the %s row should be a screen named for the block that runs %s, got %+v", c.block, railDoorCommand(c.block), row)
			}
			if n := len(slices.DeleteFunc(slices.Clone(m.palette.all), func(e paletteEntry) bool { return e.text != row.text })); n != 1 {
				t.Fatalf("%s is listed %d times; its screen row is its only row", row.text, n)
			}
			// Asked for by the rail's own word for it, and opened.
			m = typeChars(t, m, strings.ToLower(c.block))
			focus := slices.IndexFunc(m.palette.rows, names)
			if focus < 0 {
				t.Fatalf("typing %q should find the %s row, got %v", strings.ToLower(c.block), c.block, paletteLabels(m))
			}
			m.picker.card.Focus = focus
			opened, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			if railDoors()[c.block].surface(opened.(Model)) == nil {
				t.Fatalf("the %s row should open what the heading's click opens, got state %d", c.block, opened.(Model).state)
			}
		})
	}
}

// A query is matched against what a row does and the few synonyms its
// command keeps, under every match on a name: `spend` and `cost` find the
// spend screen, and a query that names something keeps the order it had.
func TestPalette_DescriptionsAndSynonymsRankUnderNames(t *testing.T) {
	m := paletteModel(t)
	for _, q := range []string{"spend", "cost", "tokens", "stats", "/stats"} {
		got := openPaletteWith(t, m, q)
		if row, ok := got.paletteFocus(); !ok || row.label != components.RailSpend || row.text != "/stats" {
			t.Errorf("%q should put the spend screen, which /stats opens, first; got %v", q, paletteLabels(got))
		}
		if slices.Contains(paletteLabels(got), "/stats") {
			t.Errorf("%q: /stats is the spend screen's row and is not listed again, got %v", q, paletteLabels(got))
		}
	}
	// Tab on a screen row writes its command, so the arguments are still a
	// key away.
	diff := openPaletteWith(t, m, "changes")
	written, _ := diff.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if v := written.(Model).input.Value(); v != "/diff " {
		t.Errorf("tab on the CHANGES row should write its command for a path, got %q", v)
	}
	if got := openPaletteWith(t, m, "changed files"); !slices.Contains(paletteLabels(got), components.RailChanges) {
		t.Errorf("a synonym of more than one word should find its screen, got %v", paletteLabels(got))
	}

	all := m.paletteCandidates()
	bare := make([]paletteEntry, len(all))
	for i, e := range all {
		e.also = nil
		bare[i] = e
	}
	for _, q := range []string{"co", "st", "help", "alerts", "mo", "di", "agent"} {
		var named []string
		for _, e := range paletteMatches(bare, q) {
			named = append(named, e.label)
		}
		var kept []string
		seenAlso := false
		for _, e := range paletteMatches(all, q) {
			if e.rank == paletteRankAlso {
				seenAlso = true
				continue
			}
			if seenAlso {
				t.Errorf("%q: %q matched by name and ranks under a description match", q, e.label)
			}
			if e.group == paletteRelated {
				t.Errorf("%q: %q matched by name and is drawn as related", q, e.label)
			}
			kept = append(kept, e.label)
		}
		if strings.Join(kept, "\n") != strings.Join(named, "\n") {
			t.Errorf("%q: the name matches changed order once descriptions were searched:\n got  %v\n want %v", q, kept, named)
		}
	}
}
