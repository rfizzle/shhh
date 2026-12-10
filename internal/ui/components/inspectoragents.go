package components

// The rail's AGENTS block: the session map — the orchestrator and every
// child under it, with the detail row a live one draws. It is a file of its
// own because it is the only block whose rows are themselves sessions, so it
// carries a fold, a tally and a per-row layout none of the others need.

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/rfizzle/shhh/internal/ui/keys"
)

// InspectorAgent is one session in the AGENTS block — the orchestrator or one
// of its children. Steps is only set when the child declared a step count;
// without one the row shows its tool count rather than a fabricated ratio.
type InspectorAgent struct {
	Name   string
	Detail string
	Spend  string
	Tools  int
	// Step and Steps drive the five-cell lane meter. Steps == 0 means the
	// child declared no total, so the lane shows a still `▸` beside what it
	// is doing instead of a bar drawn against a denominator nobody supplied.
	// Planned marks them as the child's own plan, which the row states in
	// words with the budget's share beside it (AgentProgress.Planned).
	Step, Steps int
	Planned     bool
	// State is the session's lifecycle state, in the same vocabulary a
	// fan-out lane and a manager row use, so one child cannot be drawn three
	// ways on one screen.
	State fanoutState
	// Outcome is the word a session that has stopped ends on, and the word a
	// session parked mid-run has stopped at. It is the host's own word rather
	// than one derived here: the block states how a child ended, and the only
	// authority on that is whatever ran it. Empty for a session still moving,
	// whose detail row already says what it is doing.
	Outcome string
	// Focused marks the session the keyboard is in. It is the one thing the
	// rest of the rail cannot say for itself: every other block answers for
	// the session as a whole, so beside a child's transcript the mark is
	// what stops the numbers reading as the child's.
	Focused bool
	// Self marks the orchestrator's own row. It is not a child: it never
	// finishes, so it never folds, and it is left out of the tally the
	// heading states about what the children still owe you.
	Self bool
	// Fresh and Budget are what the child has taken in and what it was given
	// to take in. They are the one denominator nobody has to declare, so a
	// child that named no step count still has a bar to draw once it is close
	// enough to the ceiling for the bar to be news
	// (docs/interface/surfaces.md#the-inspector-rail). Zero Budget is a child
	// nothing bounded, which is the still mark's case either way.
	Fresh, Budget int64
	// Steers is how many times this turn the child has been told it looks to
	// have left its task. The row states it from two, never from one: one
	// steer is the machinery working as designed, and a row that shouted
	// about it would be a warning on every healthy fan-out
	// (docs/capabilities/subagents.md#they-are-visible-while-they-run).
	Steers int
	// Handoff marks a stopped child that left a record a replacement could
	// resume from. It is a flag rather than the record's own handle because
	// the row does nothing with it: the rail says the record was kept and
	// names the key, and the key is the manager's.
	Handoff bool
	// PatchKept marks a stopped writer holding a change that never reached
	// the checkout. Like Handoff it names the manager's key and does nothing
	// itself.
	PatchKept bool
	// SlotWait marks a parked child waiting for one of the session's check
	// slots (AgentProgress.SlotWait). Its detail row keeps the supervisor's
	// sentence where a held row's goes blank: the wait is not the reader's
	// hold, and what it waits for is the part worth reading.
	SlotWait int
	// Depth is how far under the orchestrator the session sits — 0 for the
	// orchestrator, 1 for a child it spawned, 2 for that child's own child.
	// A depth past 1 draws the row one column in behind a corner, so a run
	// two levels deep reads as two levels rather than as five siblings.
	Depth int
}

// agentsBlock is the session map: the orchestrator, then every child in spawn
// order, running or finished, with the row the keyboard is in marked. Every
// other block on the rail answers for the session as a whole, which is what
// makes the mark load-bearing rather than decorative — beside a child's
// transcript it is the only thing saying which session those numbers are
// about (docs/interface/surfaces.md#the-inspector-rail).
//
// A map of one session is not a map, so the host sends nothing where there
// are no children and the block is omitted like any other with nothing to
// say.
func (r InspectorRail) agentsBlock(width int) (railBlock, bool) {
	if len(r.Agents) == 0 {
		return railBlock{}, false
	}
	b := railBlock{heading: railHeading("AGENTS", r.childTally(), sty.dim, width), class: r.agentsClass()}
	if r.childCount() > 0 {
		collapsed := sty.dim.Render(fmt.Sprintf("%d", len(r.Agents)))
		if tally := r.childTally(); tally != "" {
			collapsed += sty.dim.Render(" · ") + tally
		}
		b.collapsedHeading = railHeading("AGENTS", collapsed, sty.dim, width)
	}
	shown, folded := r.mappedAgents()
	rows := make([][]railLine, len(shown))
	for i, a := range shown {
		rows[i] = a.railLines(width, r.Quiet)
	}
	orderGiving(shown, rows)
	for _, group := range rows {
		b.rows = append(b.rows, group...)
	}
	for _, a := range folded {
		b.hidden = append(b.hidden, a.railLines(width, r.Quiet)...)
	}
	b.fold = func(hidden []railLine) string { return agentsFold(hidden, r.Agents, width) }
	return b, true
}

// agentsClass is how alive the map is. A child waiting on an answer or still
// working, or the keyboard in a child, is the thing on the rail that must not
// go; a map whose every child has settled is history read before the next
// send; anything between — a child queued, parked or idle — is a reading of
// this turn (docs/interface/surfaces.md#the-inspector-rail).
func (r InspectorRail) agentsClass() railClass {
	class := railStanding
	for _, a := range r.Agents {
		switch {
		case a.Self:
		case a.State == FanoutBlocked || a.State == FanoutRunning || a.Focused:
			return railAsks
		case !a.State.settled():
			class = railLive
		}
	}
	return class
}

// childCount is how many sessions the map draws under the orchestrator.
func (r InspectorRail) childCount() int {
	n := 0
	for _, a := range r.Agents {
		if !a.Self {
			n++
		}
	}
	return n
}

// orderGiving numbers the map's rows in the order height truncation may take
// them: every session that has stopped, oldest first, then every session that
// has not started or has been parked, and — because both of a session's rows
// are one session — the line under a row immediately before the row itself.
// A session still working is pinned, so its number is never reached: a
// pinned row is taken only once nothing else on the whole rail has one left
// to give (docs/interface/surfaces.md#the-inspector-rail).
//
// The two passes are the order rather than a sort key on the state, because
// what a rail short of height can afford to lose is not a property of the
// state: a finished child's outcome has been read once already and is still
// in the transcript, and a queued child has nothing to report yet.
//
// A session is never given up while anything it started is still drawn: a
// nested row hangs off its parent behind a corner, and with the parent taken
// that corner would hang off whichever stranger was drawn above — the hazard
// the fold already answers in mappedAgents. So a session goes after its whole
// subtree, a session over one that is not settled waits for the second pass,
// and a session over a pinned one has its name row pinned with it — the row
// the corner hangs off, and not the line under it, which is the parent's own
// news and goes before anything the pinned child is doing.
func orderGiving(agents []InspectorAgent, rows [][]railLine) {
	settled := make([]bool, len(agents))
	for i, a := range agents {
		settled[i] = a.State.settled()
	}
	for i := len(agents) - 1; i >= 0; i-- {
		for j := i + 1; j < len(agents) && agents[j].Depth > agents[i].Depth; j++ {
			settled[i] = settled[i] && settled[j]
			if len(rows[i]) > 0 && len(rows[j]) > 0 && rows[j][0].pinned {
				rows[i][0].pinned = true
				rows[i][0].ask = max(rows[i][0].ask, rows[j][0].ask)
			}
		}
	}
	give := 0
	for _, pass := range []bool{true, false} {
		for _, i := range subtreeFirst(agents) {
			if settled[i] != pass {
				continue
			}
			for j := len(rows[i]) - 1; j >= 0; j-- {
				rows[i][j].give = give
				give++
			}
		}
	}
}

// subtreeFirst is the map's sessions with every session after everything it
// started and siblings still in the order drawn — the order a subtree can be
// given up in without leaving a corner under nothing.
func subtreeFirst(agents []InspectorAgent) []int {
	order := make([]int, 0, len(agents))
	var open []int
	for i, a := range agents {
		for len(open) > 0 && agents[open[len(open)-1]].Depth >= a.Depth {
			order = append(order, open[len(open)-1])
			open = open[:len(open)-1]
		}
		open = append(open, i)
	}
	for len(open) > 0 {
		order = append(order, open[len(open)-1])
		open = open[:len(open)-1]
	}
	return order
}

// inspectorAgentsSettled is how many finished children the map keeps on
// screen before the rest fold behind their count. The number is what the
// arithmetic allows rather than a taste: a finished child costs two rows —
// its own and the line saying what it found — and the marker costs one, so
// folding only starts saving room at the third. Below that the fold would
// spend a row to hide a row, and above it the block would grow into a log of
// everything the session ever started, which is the agent manager's job and
// not a standing overview's.
const inspectorAgentsSettled = 2

// inspectorAgentsRunning is how many live children the map draws at each
// level of delegation before the rest fold behind the marker, whatever
// height the rail has. It is one per concurrency slot at a level: a wider
// fan-out than that is children queued behind the slots or a run wide
// enough that the rail would spend two rows on every one of them and push
// CHANGES off the bottom to do it. The rail counts them and the agent
// manager lists them (docs/interface/surfaces.md#the-inspector-rail). It is
// counted per level rather than over the tree because the slots are, so a
// child's own fan-out does not take its parent's siblings off the map. The
// preset is applied in mappedAgents, before fitBlocks, which still takes
// what is left in orderGiving's order when the rail is shorter than that.
const inspectorAgentsRunning = 3

// mappedAgents splits the map into the rows it draws and the rows it folds.
// What folds is the surplus of finished children, earliest first: an outcome
// you have not read yet is the one that just landed, so the budget is spent
// from the newest backwards. A failure folds like anything else, because a
// child that wants something from you is blocked rather than failed, and a
// blocked child is never what folds. The orchestrator never folds because it
// never finishes, and the focused session never folds because the mark on it
// is the reason the rest of the rail can be read at all.
//
// The surplus of live children folds too, past inspectorAgentsRunning at
// each level. A child waiting on you and the focused child never fold, so
// they take their places in the preset first; the children working fill what
// is left, newest first, since the newest is the one whose first rounds are
// the news; and a child queued for a slot comes last, because it has nothing
// to report yet — with the default slots a fan-out of nine is three working
// and six queued, and the six are what fold. The block stays the width the
// preset promises, and what goes is always a child that only needs watching.
// A parked or idle child neither folds nor takes a place: those rows say why
// a child stopped, which is not a fan-out's width.
func (r InspectorRail) mappedAgents() (shown, folded []InspectorAgent) {
	ordered := r.mapOrder()
	drop := make(map[int]bool)
	places := make(map[int]int)
	live := func(s fanoutState) bool { return s == FanoutRunning || s == FanoutQueued }
	for _, a := range ordered {
		if !a.Self && (a.State == FanoutBlocked || a.Focused && live(a.State)) {
			places[a.Depth]++
		}
	}
	for _, state := range []fanoutState{FanoutRunning, FanoutQueued} {
		for i := len(ordered) - 1; i >= 0; i-- {
			a := ordered[i]
			if a.Self || a.Focused || a.State != state {
				continue
			}
			if places[a.Depth] < inspectorAgentsRunning {
				places[a.Depth]++
			} else {
				drop[i] = true
			}
		}
	}
	budget := inspectorAgentsSettled
	// On the quiet map a child that failed or ended with no report is the
	// one settled row with something to say, so it takes the budget before
	// a child that finished well: the quiet rail's exceptions speak first.
	speaks := func(s fanoutState) bool { return r.Quiet && (s == FanoutFailed || s == FanoutUnreported) }
	for _, first := range []bool{true, false} {
		for i := len(ordered) - 1; i >= 0; i-- {
			a := ordered[i]
			if a.Self || a.Focused || live(a.State) || !a.State.settled() || speaks(a.State) != first {
				continue
			}
			if budget > 0 {
				budget--
				continue
			}
			drop[i] = true
		}
	}
	// A session keeps its row while anything under it is still drawn: the
	// nested row hangs off it behind a corner, and with the parent folded
	// away that corner would hang off whichever stranger was drawn above.
	for i := range ordered {
		if !drop[i] {
			continue
		}
		for j := i + 1; j < len(ordered) && ordered[j].Depth > ordered[i].Depth; j++ {
			if !drop[j] {
				delete(drop, i)
				break
			}
		}
	}
	for i, a := range ordered {
		if drop[i] {
			folded = append(folded, a)
		} else {
			shown = append(shown, a)
		}
	}
	return shown, folded
}

// mapOrder is the order the map draws its sessions in: the orchestrator, then
// every child waiting on an answer, then everything else — each group in the
// tree order the host handed over. A child that wants something from you is
// the only row on this block that is a job rather than a reading, and a run
// of six leaves those rows wherever the fan-out happened to reach them.
//
// What floats is the subtree and not the row, the way the manager and a
// fan-out lane float theirs: a nested row hangs off the row above it, so a
// row lifted out on its own — or one floating up between a parent and the
// session it started — would leave a corner under a stranger. A subtree
// floats when anything in it is waiting, because a parent whose delegate is
// waiting on you is a parent waiting on you
// (docs/capabilities/subagents.md#a-child-may-delegate-to-a-configured-depth).
//
// The chord does not float with them: it walks spawn order whole, which is
// where the map and the chord may differ
// (docs/interface/surfaces.md#the-inspector-rail). A key whose destination
// moved every time a child blocked or was answered would be a key nobody
// could aim, and the map is read rather than aimed.
func (r InspectorRail) mapOrder() []InspectorAgent {
	ordered := make([]InspectorAgent, 0, len(r.Agents))
	var children []InspectorAgent
	for _, a := range r.Agents {
		if a.Self {
			ordered = append(ordered, a)
		} else {
			children = append(children, a)
		}
	}
	depths := make([]int, len(children))
	for i, a := range children {
		depths[i] = a.Depth
	}
	var rest []InspectorAgent
	for _, g := range depthGroups(depths) {
		waiting := false
		for _, i := range g {
			waiting = waiting || children[i].State == FanoutBlocked
		}
		for _, i := range g {
			if waiting {
				ordered = append(ordered, children[i])
			} else {
				rest = append(rest, children[i])
			}
		}
	}
	return append(ordered, rest...)
}

// childTally is the heading's own count: it counts what the rows under it
// show, the orchestrator's among them, in the words the fan-out header and the
// manager's title rail use for the same states, bar one: `working` for a
// session running or waiting on an answer, since the row beside it already
// says which. It does not say who needs you — the row's own state word does.
// A session at rest is not counted, because it is not working and the table
// has no word for it that a count would read as news. A child parked in front
// of a check is counted as waiting, as the fan-out header counts it, since
// nobody held it.
func (r InspectorRail) childTally() string {
	var states []fanoutState
	waits := 0
	for _, a := range r.Agents {
		if a.Self && a.State == FanoutIdle {
			continue
		}
		states = append(states, a.State)
		if a.State == FanoutHeld && a.SlotWait > 0 {
			waits++
		}
	}
	return railTally(states, waits)
}

// railTally states a set of sessions in a few words: what is held, what is
// waiting for a slot, what is working, then what has settled, so a finished
// session is counted beside a live one and not left to its row. The words are
// waitingTally's except that running and blocked are one count. Past
// railTallyParts the clause for what finished well is the one given up, since
// it is the part that asks nothing of the reader.
func railTally(states []fanoutState, slotWaits int) string {
	working, blocked, held, done, failed, unreported := tallyStates(states)
	waiting := min(slotWaits, held)
	held -= waiting
	type clause struct {
		n     int
		style lipgloss.Style
		word  string
		done  bool
	}
	clauses := []clause{
		{held, sty.dim, "held", false},
		{waiting, sty.dim, "waiting", false},
		{working + blocked, sty.dim, "working", false},
		{done, sty.add, "done", true},
		{unreported, sty.accent, StateUnreported.Word(), false},
		{failed, sty.err, "failed", false},
	}
	var kept []clause
	for _, c := range clauses {
		if c.n > 0 {
			kept = append(kept, c)
		}
	}
	for len(kept) > railTallyParts {
		drop := len(kept) - 1
		for i, c := range kept {
			if c.done {
				drop = i
			}
		}
		kept = append(kept[:drop:drop], kept[drop+1:]...)
	}
	parts := make([]string, 0, len(kept))
	for _, c := range kept {
		parts = append(parts, c.style.Render(fmt.Sprintf("%d %s", c.n, c.word)))
	}
	return strings.Join(parts, sty.dim.Render(" · "))
}

// railTallyParts is how many clauses the map's heading says at most: it shares
// a row with the name AGENTS in a rail that is not wide.
const railTallyParts = 3

// agentsFold is the marker the map folds behind: a count of sessions, which
// is what the counted rows are. Where anything it hid has not finished — the
// preset folds working children too — it says what state they are in,
// `… 6 more · 4 working · 2 done`, since a bare count reads as outcomes
// already landed. The words are the heading's (railTally), so the marker and
// the heading above it spell a state one way; the finished ones are said
// after the live ones, because beside a live count "done" is the part that
// asks nothing.
func agentsFold(hidden []railLine, agents []InspectorAgent, width int) string {
	n := 0
	var states []fanoutState
	waits := 0
	for _, h := range hidden {
		if !h.counted {
			continue
		}
		n++
		for _, a := range agents {
			if !a.Self && a.Name == h.target.Name {
				states = append(states, a.State)
				if a.State == FanoutHeld && a.SlotWait > 0 {
					waits++
				}
				break
			}
		}
	}
	if running, blocked, held, _, _, _ := tallyStates(states); n > 0 && running+blocked+held > 0 {
		text := sty.hint.Render(fmt.Sprintf("… %d more", n)) + sty.dim.Render(" · ") + railTally(states, waits)
		return indentRow(text, width)
	}
	if n == 0 {
		// Height truncation can take a session's detail row on its own,
		// leaving hidden rows that belong to sessions still on screen. They
		// are not sessions the marker is hiding, and they are not nothing
		// either, so the marker falls back to counting what it has.
		n = len(hidden)
	}
	return indentRow(sty.hint.Render(fmt.Sprintf("… %d more", n)), width)
}

// railLines is one session's rows: who it is, how it is and what it has
// spent, and under that what it is doing or what it found. The quiet map's
// row is who it is and how it is, and only a session that speaks has a line
// under it (quietLine).
func (a InspectorAgent) railLines(width int, quiet bool) []railLine {
	// The mark sits in the indent every other row spends on nothing, so a
	// marked row starts in the same column as an unmarked one. The mark is
	// ❯ and the row is lit under it, the way the keyboard's place is said on
	// every list: ▸ here read as running, which is what the glyph means three
	// rows above on a session that is actually working.
	lead := PointerColumn()
	if a.Focused {
		lead = sty.focusPointer.Render("❯") + " "
	}
	lead += a.nesting()
	// Both of a session's rows point at that session. They are one thing
	// drawn on two lines — the name and what it is doing — and a pointer that
	// answered on the first and not the second would make the target half a
	// row tall for no reason the reader can see.
	target := RailTarget{Kind: RailTargetSession, Name: a.Name}
	if a.Self {
		// The rail's own session has no name to attach to: it is where the
		// keyboard goes back to, which every host spells as no name at all.
		target.Name = ""
	}
	right := a.rightField()
	if quiet {
		right = outcomeStyle(a.State).Render(a.stateWord())
	}
	row := railRow(lead+AgentProgress{State: a.State}.rowGlyph()+" "+sty.body.Render(a.Name),
		right, width, 0)
	if a.Focused {
		row = LitRow(row, GridPointerWidth, width)
	}
	// The orchestrator, the session the keyboard is in, a child waiting on an
	// answer and a child still working are the rows the map exists to keep on
	// screen; truncation takes them only when nothing else is left. Both of
	// a session's rows are pinned together, because half a pinned session is
	// a name with no line saying what it is doing — which is the whole of
	// what the pin was keeping.
	pinned := a.Self || a.Focused || a.State == FanoutBlocked || a.State == FanoutRunning
	ask := askChildRunning
	if a.State == FanoutBlocked {
		ask = askAnswer
	}
	rows := []railLine{{
		text:   row,
		pinned: pinned,
		ask:    ask,
		// The fold counts sessions, and this is the row that is one.
		counted: true,
		target:  target,
	}}
	detail := a.detailRow(width)
	if quiet {
		detail = a.quietLine(width)
	}
	if detail != "" {
		rows = append(rows, railLine{text: detail, pinned: pinned, ask: ask, target: target})
	}
	return rows
}

// quietLine is the line the quiet map draws under a session, which only a
// child that speaks gets: one waiting on the person, one that failed and one
// that ended with no report, each saying why. What it is doing, its meter,
// its tool count and its spend are the agent manager's, one chord away
// (docs/interface/surfaces.md#the-inspector-rail). The orchestrator's own
// line is its round and how long the turn has run, which the frame's line
// already says, so it has none here even while a decision waits on you.
func (a InspectorAgent) quietLine(width int) string {
	if a.Self {
		return ""
	}
	switch a.State {
	case FanoutBlocked, FanoutFailed, FanoutUnreported:
	default:
		return ""
	}
	a.Tools, a.Step, a.Steps, a.Planned, a.Budget = 0, 0, 0, false, 0
	return a.detailRow(width)
}

// nesting is the column a session started by another session is drawn in
// behind, and nothing at all for a session the orchestrator started itself.
// It is the shared one (AgentNesting), because the map, the manager and a
// fan-out lane draw the same child and must indent it by the same rule.
func (a InspectorAgent) nesting() string { return AgentNesting(a.Depth) }

// detailIndent is where a session's second line starts: under its own name,
// so a nested session's line moves in with the row it belongs to rather than
// lining up with a sibling of its parent.
func (a InspectorAgent) detailIndent() int {
	return inspectorIndent + 2 + max(a.Depth-1, 0)
}

// rightField is what a session's row reports, the same two facts on every row:
// the state it is in, and the spend, which it has whatever it is doing. The
// line under it says what it is doing or what came of it and is never the
// only place the state is said.
func (a InspectorAgent) rightField() string {
	word := outcomeStyle(a.State).Render(a.stateWord())
	if a.Spend == "" {
		return word
	}
	return word + "  " + sty.dim.Render(a.Spend)
}

// stateWord is the word the row's state column carries: the host's own where
// it gave one, because the supervisor is the only thing that knows how a
// session ended, and the state table's for every session still moving.
func (a InspectorAgent) stateWord() string {
	if a.Outcome != "" {
		return a.Outcome
	}
	switch a.State {
	case FanoutQueued:
		return StateQueued.Word()
	case FanoutBlocked:
		return StateWaiting.Word()
	case FanoutIdle:
		return StateIdle.Word()
	case FanoutHeld:
		return "held"
	case FanoutDone:
		return StateDone.Word()
	case FanoutFailed:
		return StateFailed.Word()
	case FanoutUnreported:
		return StateUnreported.Word()
	}
	return "running"
}

// outcomeStyle is the weight a session's state word carries: a failure and a
// session waiting on you are the only ones that ask anything of the reader.
func outcomeStyle(s fanoutState) lipgloss.Style {
	switch s {
	case FanoutFailed, FanoutBlocked:
		return sty.err
	case FanoutDone:
		return sty.add
	case FanoutUnreported:
		return sty.accent
	}
	return sty.dim
}

// detailRow is the line under a session. A session that has stopped moving
// gets neither a bar nor the running mark: a bar against a finished child
// measures nothing, and `▸` beside one says it is running when it is not.
//
// The meter leads this line rather than sitting on the name row: its head is
// the one slot saying how a child is moving, shared with the budget's bar and
// the running mark, and the name row is what has to survive the rail's narrowest
// width (docs/interface/departures.md#the-agents-blocks-meter-is-on-the-detail-row).
func (a InspectorAgent) detailRow(width int) string {
	if a.State == FanoutHeld && a.SlotWait == 0 {
		// A parked row says `held` once, in the outcome field on its name
		// row. The detail a host has for a parked child is the supervisor's
		// sentence saying the same thing, and the release it waits on is
		// named on the frame where the key is live, not on a map row where
		// no key reaches it (docs/interface/surfaces.md#the-agent-manager).
		a.Detail = ""
	}
	var parts []detailField
	switch m, ok := AgentMeter(a.Step, a.Steps); {
	case a.State.settled():
		if a.Detail != "" {
			field := detailField{text: sty.dimmer.Render(a.Detail)}
			if a.PatchKept || a.Handoff {
				field.drop = dropReason
			}
			parts = append(parts, field)
		}
	case a.Planned && a.Steps > 0:
		// The child's own plan, in words, and the budget's share beside it:
		// two denominators stated rather than one bar that merges them
		// (docs/capabilities/subagents.md#how-far-along-is-three-numbers-not-one).
		parts = append(parts, detailField{text: sty.dim.Render(stepsOf(a.Step, a.Steps))})
		if pct := BudgetPct(a.Fresh, a.Budget); pct > 0 {
			parts = append(parts, detailField{text: sty.dimmer.Render(fmt.Sprintf("%d%% of budget", pct))})
		}
		if a.Detail != "" {
			parts = append(parts, detailField{text: sty.dimmer.Render(a.Detail)})
		}
	case ok:
		// A declared step count earns a bar; the lane is info whatever
		// the child's health, and states its count beside it.
		parts = append(parts, detailField{text: countedMeter(m)})
		if a.Detail != "" {
			parts = append(parts, detailField{text: sty.dimmer.Render(a.Detail)})
		}
	case a.State == FanoutRunning && a.pastHalfItsBudget():
		// Nobody declared a step count, but somebody set a ceiling, and the
		// child is close enough to it for the distance to be news. The bar
		// is the budget's rather than a step count's, and it takes the
		// running mark's place: a child near its ceiling is doing one thing worth
		// watching, and it is not the fact that it is still moving.
		parts = append(parts, detailField{text: a.budgetMeter().View()})
		if a.Detail != "" {
			parts = append(parts, detailField{text: sty.dimmer.Render(a.Detail)})
		}
	case a.Detail == "":
	case a.Self:
		// The root's line is its round and what it is waiting on, with how long
		// the turn has run. Its state is in the column above, so the line
		// carries no running mark.
		parts = append(parts, detailField{text: sty.dimmer.Render(a.Detail)})
	case a.State != FanoutRunning:
		// Waiting on an answer, waiting for a slot, or waiting to be
		// steered: none of them is running, so none of them gets the mark.
		parts = append(parts, detailField{text: sty.dimmer.Render(a.Detail)})
	default:
		// No declared total: the still running mark beside the words naming
		// what is running, never a fabricated ratio. It does not move: the
		// frame's status is the one thing on screen that animates
		// (docs/interface/surfaces.md#the-inspector-rail).
		parts = append(parts, detailField{text: sty.spinText.Render("▸ " + a.Detail)})
	}
	if a.PatchKept {
		// The same words the manager's row carries for the same child, and
		// straight after why it stopped: a change that never reached the
		// checkout is the one thing on the line that is somebody's work, so
		// it is not the part a narrow rail gives up. Its key is split from
		// it so that the key can go first.
		parts = append(parts, detailField{text: sty.dimmer.Render("patch kept")},
			detailField{text: sty.hint.Render(keys.Bracket(keys.Agent.Attach) + " review"),
				drop: dropReviewKey})
	}
	if a.Steers >= inspectorSteersWorthSaying {
		// The count and not a flag: one steer is the machinery working, and a
		// second is an interruption delivered, answered, and the next reading
		// finding the same departure — which is the thing worth knowing forty
		// rounds before the report says it
		// (docs/capabilities/subagents.md#they-are-visible-while-they-run).
		parts = append(parts, detailField{text: sty.del.Render(fmt.Sprintf("⚠ off task ×%d", a.Steers))})
	}
	if a.Tools > 0 {
		parts = append(parts, detailField{text: sty.dimmer.Render(plural(a.Tools, "tool")), drop: dropTools})
	}
	if a.Handoff {
		// The row ends on what can still be done about it, and does nothing
		// about it: the key is the manager's, and the heading is how a reader
		// gets there
		// (docs/interface/surfaces.md#the-inspector-rail).
		parts = append(parts, detailField{text: sty.dimmer.Render("handoff kept")},
			detailField{text: sty.hint.Render(keys.Bracket(keys.Agent.Retry) + " " + keys.Words(keys.Agent.Retry)),
				drop: dropRetryKey})
	}
	if len(parts) == 0 {
		return ""
	}
	return railRow(fitDetail(parts, railRoom(width, "", a.detailIndent())), "", width, a.detailIndent())
}

// detailField is one clause of the line under a session, with the rank it is
// given up at when the line is wider than the rail. Zero is never: an
// unranked clause stays, and only what is still too wide once every ranked
// clause has gone is clipped.
type detailField struct {
	text string
	drop int
}

// The line under a session gives up whole clauses, least said first — the
// kit's rule for a left-hand field, which is dropped rather than cut
// mid-word. The tool count goes first: it tallies work already done and asks
// nothing of the reader. The keys go next, retry before review: both are the
// manager's, the block's heading opens the way there, and a change that never
// reached the checkout is somebody's work where a handoff is a record. Why a
// child stopped goes last, and only on a row that kept something, since the
// name row's outcome word still says how it ended. `patch kept` and `handoff
// kept` are never ranked, so a narrow rail cannot give up one kept thing to
// fit the other (docs/interface/surfaces.md#the-inspector-rail).
const (
	dropTools = iota + 1
	dropRetryKey
	dropReviewKey
	dropReason
)

// fitDetail joins the clauses, giving up the ranked ones in rank order
// until the line fits the room it has.
func fitDetail(parts []detailField, room int) string {
	sep := sty.dimmer.Render(detailSep)
	join := func() string {
		texts := make([]string, 0, len(parts))
		for _, p := range parts {
			texts = append(texts, p.text)
		}
		return strings.Join(texts, sep)
	}
	line := join()
	for lipgloss.Width(line) > room {
		next := -1
		for i, p := range parts {
			if p.drop > 0 && (next < 0 || p.drop < parts[next].drop) {
				next = i
			}
		}
		if next < 0 {
			break
		}
		parts = append(parts[:next:next], parts[next+1:]...)
		line = join()
	}
	return line
}

// inspectorSteersWorthSaying is the steer count the map draws a warning at.
// One is the machinery working as designed — a child told once and back on
// task is the case it was built for — so a row that said so would carry a
// warning on every healthy fan-out
// (docs/capabilities/subagents.md#they-are-visible-while-they-run).
const inspectorSteersWorthSaying = 2

// pastHalfItsBudget reports whether the child has taken in half or more of
// the fresh tokens it was given. Half is where the distance to the ceiling
// stops being arithmetic and starts being a decision: under it there is
// nothing to do about the number, and over it there is.
func (a InspectorAgent) pastHalfItsBudget() bool {
	return a.Budget > 0 && a.Fresh*2 >= a.Budget
}

// budgetMeter is the lane drawn against the budget instead of against a step
// count: the same five cells and the same info tone every lane meter takes,
// with the intake and the ceiling stated beside it, because the bar is never
// the only carrier of the value.
func (a InspectorAgent) budgetMeter() Meter {
	return Meter{
		pctValue:  int(min(a.Fresh*100/a.Budget, 100)),
		cellCount: meterCellsAgent,
		tone:      meterAgent,
		Text:      formatTokens(a.Fresh) + " of " + formatTokens(a.Budget),
	}
}
