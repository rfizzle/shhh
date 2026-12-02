package chat

// The reading screen (docs/interface/surfaces.md#the-reading-screen): the
// screens that only read the session, as the tabs of one takeover. Each used
// to be a state, a register row and a door of its own, and going from one to
// the next was an esc and a command; now each command is a deep link that
// opens the one screen on its tab, and a key moves along the strip.
//
// A tab keeps what was its own: its body, its keys, its [enter] and where
// that comes back to. What the reading adds is the strip over the tab, the
// key that walks it, and the one esc that leaves from any tab. A tab is built
// the first time it is put in front during an opening, the way each screen
// was built once per opening, and is kept until the reading closes.

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/rfizzle/shhh/internal/ui/keys"
)

// readingTab is one tab, in the order the strip draws them.
type readingTab int

const (
	tabContext readingTab = iota
	tabSources
	tabSteps
	tabReadings
	tabTurns
	tabAlerts
	tabSpend
	tabFlakes
	tabSafety
	readingTabCount
)

// readingTabSpec is one tab of the reading: what it is called, whether this
// session has it, how it is built and drawn, how it answers a key, and the
// rail block that opens the reading on it.
type readingTabSpec struct {
	// label names the tab on the strip and on the line left where the draft
	// was.
	label string
	// offered reports that the session has the tab at all; nil is every
	// session.
	offered func(Model) bool
	// build is the tab's screen as the session stands, or the sentence saying
	// why there is nothing to read.
	build func(Model) (any, string)
	// draw renders the tab's screen into the rows under the strip.
	draw func(m Model, width, height int) []string
	// keys answers a key on the tab in front; the tab's own esc closes the
	// whole reading.
	keys func(m Model, msg tea.KeyPressMsg) (tea.Model, tea.Cmd)
	// ownsQuit reports that the tab answers the quit chord itself rather than
	// the session answering it ahead of the tab: the context tab, which has
	// never answered it.
	ownsQuit bool
	// command is the command whose job is opening the reading on this tab,
	// and the one a click on door runs.
	command string
	// door is the rail block whose heading and fold marker open the reading
	// on this tab, and doorAlso the blocks that share that door; "" is none.
	door     string
	doorAlso []string
}

// readingTabs is the reading's table, indexed by tab. It is a function and
// not a variable for the reason the screens' table is: the rows name the
// session's own methods.
func readingTabs() [readingTabCount]readingTabSpec {
	return [readingTabCount]readingTabSpec{
		tabContext: {label: "context", command: "/context", door: components.RailContext, ownsQuit: true,
			build: Model.contextTab, draw: sizedTab[components.ContextScreen](tabContext), keys: Model.updateContext},
		tabSources: {label: "sources", command: "/sources",
			offered: func(m Model) bool { return m.wiring.Sources != nil },
			build:   Model.sourcesTab, draw: sizedTab[components.SourcesScreen](tabSources), keys: Model.updateSources},
		// PLAN stands where STEPS would while an approved plan is being
		// executed, and the tab is then the plan's (worksteps.go).
		tabSteps: {label: "steps", command: "/steps", door: components.RailSteps, doorAlso: []string{components.RailPlan},
			offered: func(m Model) bool { return m.codingSurfaces() },
			build:   Model.stepsTab, draw: sizedTab[components.StepsScreen](tabSteps), keys: Model.updateSteps},
		tabReadings: {label: "readings", command: "/readings", door: components.RailSummary,
			build: Model.readingsTab, draw: sizedTab[components.ReadingsScreen](tabReadings), keys: Model.updateReadings},
		tabTurns: {label: "turns", command: "/turns", door: components.RailTurn,
			build: Model.turnsTab, draw: sizedTab[components.TurnsScreen](tabTurns), keys: Model.updateTurns},
		tabAlerts: {label: "alerts", command: "/alerts", door: components.RailAlerts,
			build: Model.alertsTab, draw: sizedTab[components.AlertsScreen](tabAlerts), keys: Model.updateAlerts},
		tabSpend: {label: "spend", command: "/stats", door: components.RailSpend,
			build: Model.spendTab, draw: sizedTab[components.SpendScreen](tabSpend), keys: Model.updateStats},
		// `/gate flakes`: the one tab opened by a form of a command whose
		// other forms do other things (gateOpen).
		tabFlakes: {label: "flakes", command: "/gate",
			offered: func(m Model) bool { return m.wiring.Gate.Flakes != nil },
			build:   Model.flakesTab, draw: sizedTab[components.FlakesScreen](tabFlakes), keys: Model.updateFlakes},
		tabSafety: {label: "safety", command: "/safety",
			build: Model.safetyTab, draw: sizedTab[components.SafetyScreen](tabSafety), keys: Model.updateSafety},
	}
}

// readingScreen is the reading while it is up: the tabs its strip offers, the
// one in front, and each tab built this opening — its screen, or the sentence
// a tab with nothing to read says in its place.
type readingScreen struct {
	tabs   []readingTab
	at     readingTab
	held   map[readingTab]any
	notice map[readingTab]string
}

func (h heldScreens) reading() *readingScreen {
	return heldAs[readingScreen](h, stateReading)
}

// heldTab is the screen a tab of the reading holds, or nil while the reading
// is down or the tab is unbuilt.
func heldTab[T any](h heldScreens, t readingTab) *T {
	r := h.reading()
	if r == nil {
		return nil
	}
	v, _ := r.held[t].(*T)
	return v
}

// openReadingTab is a reading command: the reading on its tab, or the line
// saying there is nothing there to read.
func (m Model) openReadingTab(t readingTab) (tea.Model, tea.Cmd) {
	screen, notice := readingTabs()[t].build(m)
	if notice != "" {
		return m.systemNotice(notice)
	}
	return m.openReadingOn(t, screen)
}

// openReading is a reading command's open in the command table: the deep
// link to its tab.
func openReading(t readingTab) func(Model, []string) (tea.Model, tea.Cmd) {
	return func(m Model, _ []string) (tea.Model, tea.Cmd) { return m.openReadingTab(t) }
}

// openReadingOn puts the reading up with screen in front on tab t, or puts it
// in front of the reading already up — the way one tab's [enter] opens
// another's row.
func (m Model) openReadingOn(t readingTab, screen any) (tea.Model, tea.Cmd) {
	r := m.screens.reading()
	if r == nil {
		r = &readingScreen{held: map[readingTab]any{}, notice: map[readingTab]string{}}
		specs := readingTabs()
		for tab := range readingTabCount {
			if offered := specs[tab].offered; tab == t || offered == nil || offered(m) {
				r.tabs = append(r.tabs, tab)
			}
		}
		m.screens = m.screens.with(stateReading, r)
	}
	if h, ok := screen.(interface{ SetHost([]components.KeyOffer) }); ok {
		h.SetHost(readingHostKeys())
	}
	r.held[t], r.at = screen, t
	delete(r.notice, t)
	if m.state != stateReading {
		m.enterSurface(stateReading)
	}
	return m, nil
}

// readingHostKeys are the reading's own keys, which a tab's register lists
// under its own: the strip's two.
func readingHostKeys() []components.KeyOffer {
	return []components.KeyOffer{components.Offer(keys.Tabs.Next), components.Offer(keys.Tabs.Prev)}
}

// stepReadingTab puts the next tab along the strip in front, building it the
// first time it is. A tab that had nothing to read is asked again each time
// it is reached, the way its command asks: a turn may have finished since.
func (m Model) stepReadingTab(step int) (tea.Model, tea.Cmd) {
	r := m.screens.reading()
	i := 0
	for j, t := range r.tabs {
		if t == r.at {
			i = j
		}
	}
	next := r.tabs[(i+step+len(r.tabs))%len(r.tabs)]
	if _, built := r.held[next]; !built {
		screen, notice := readingTabs()[next].build(m)
		if notice != "" {
			r.notice[next] = notice
			r.at = next
			return m, nil
		}
		return m.openReadingOn(next, screen)
	}
	r.at = next
	return m, nil
}

// updateReading routes a key, answering the quit chord ahead of it on every
// tab that does not answer that itself — the way the register answers it
// ahead of a screen that is its own row.
func (m Model) updateReading(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if r := m.screens.reading(); r != nil && !readingTabs()[r.at].ownsQuit {
		return m.surfaceKey(msg, m.readingKey)
	}
	return m.readingKey(msg)
}

// readingKey answers a key: the strip's keys move it, and every other key is
// the tab's own. A tab with nothing to read answers only its way out.
func (m Model) readingKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	r := m.screens.reading()
	if r == nil {
		return m.closeReading()
	}
	switch {
	case keys.Match(msg, keys.Tabs.Next):
		return m.stepReadingTab(1)
	case keys.Match(msg, keys.Tabs.Prev):
		return m.stepReadingTab(-1)
	}
	if _, built := r.held[r.at]; !built {
		if keys.Match(msg, keys.Screen.Quit) {
			return m.closeReading()
		}
		return m, nil
	}
	return readingTabs()[r.at].keys(m, msg)
}

// closeReading hands the screen back to the turn from whichever tab is in
// front, the way each tab's esc does and the way the rail cell that opened it
// does.
func (m Model) closeReading() (tea.Model, tea.Cmd) {
	m.keepContextFolds()
	m.screens = m.screens.without(stateReading)
	m.leaveSurface()
	m.syncViewport()
	return m, nil
}

// readingShowing is a door's showing: the tab's screen while the reading has
// it in front.
func readingShowing(t readingTab) func(Model) any {
	return func(m Model) any {
		r := m.screens.reading()
		if m.state != stateReading || r == nil || r.at != t || r.held[t] == nil {
			return nil
		}
		return r.held[t]
	}
}

// readingTabRows are the reading's tabs as register rows of their own, for
// the tables derived from the register: each names its command, and a tab
// with a door opens the reading on itself from the rail, the cell that
// opened it closing the reading.
func readingTabRows() []*mode {
	var rows []*mode
	for t, spec := range readingTabs() {
		tab := readingTab(t)
		row := &mode{command: spec.command}
		if spec.door != "" {
			row.door = &surfaceDoor{spec.door, railDoor{func(m Model) (tea.Model, tea.Cmd) { return m.openReadingTab(tab) }, readingShowing(tab), Model.closeReading}}
			row.doorAlso = spec.doorAlso
		}
		rows = append(rows, row)
	}
	return rows
}

// readingLines draws the strip and, under it, the tab in front.
func (m Model) readingLines(width, height int) []string {
	r := m.screens.reading()
	if r == nil {
		return nil
	}
	lines := []string{m.readingStrip(r).View(width)}
	if notice, ok := r.notice[r.at]; ok {
		return append(lines, "", sty.SystemMsg.Render(components.Clip(notice, width)))
	}
	return append(lines, readingTabs()[r.at].draw(m, width, max(height-1, 1))...)
}

// readingStrip is the question card's tab strip over the reading's tabs, its
// tail saying where the reader stands in words.
func (m Model) readingStrip(r *readingScreen) components.TabStrip {
	var s components.TabStrip
	for i, t := range r.tabs {
		s.Tabs = append(s.Tabs, components.Tab{Label: m.readingTabName(t)})
		if t == r.at {
			s.At = i
		}
	}
	s.Tail = fmt.Sprintf("%d of %d", s.At+1, len(r.tabs))
	return s
}

// readingTabName is a tab's name as the reading states it: the steps tab is
// the plan's while an approved plan runs, as stepsTab decides it, whether or
// not the tab has been built yet.
func (m Model) readingTabName(t readingTab) string {
	if t == tabSteps && m.planRun != nil {
		return "plan"
	}
	return readingTabs()[t].label
}

// renderReadingHint is the one line the reading leaves where the draft box
// was: the tab in front, and the key to the next.
func (m Model) renderReadingHint() []hintSeg {
	name := ""
	if r := m.screens.reading(); r != nil {
		name = m.readingTabName(r.at)
	}
	return paneHint(name, seg(keys.Tabs.Next))
}

// sizedTab is sizedPane for a tab: it sizes the tab's held screen to the
// rows under the strip on every paint.
func sizedTab[T any, P interface {
	*T
	SetSize(width, height int)
	View(width int) string
}](t readingTab) func(m Model, width, height int) []string {
	return func(m Model, width, height int) []string {
		held := P(heldTab[T](m.screens, t))
		if held == nil {
			return nil
		}
		held.SetSize(width, height)
		return strings.Split(held.View(width), "\n")
	}
}
