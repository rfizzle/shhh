package chat

// The zone under the transcript: what is holding the turn, then a row for
// each thing that wants the person or went wrong, then one line that counts
// the agents that are fine. Normal is quiet and an exception gets a row; a
// running background process has none, because the frame counts it
// (docs/interface/surfaces.md#the-input-frame). Every row is the one shape
// the components draw (components.RunRow).
//
// The holding rows are the live tail (paint.go), split from the rest because
// the turn's state decides them and nothing else does; the rows here are the
// standing block under them.

import (
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/rfizzle/shhh/internal/subagent"
	"github.com/rfizzle/shhh/internal/ui/components"
)

// maxStandingLines bounds the block's height. Past it each row gives up its
// second line, and past that the rows that do not fit fold into a count.
const maxStandingLines = 7

// zoneClock is a clock on a row of the zone: blank under half a second, and
// minutes and seconds past one, so every clock in the zone reads one way.
func zoneClock(d time.Duration) string {
	if d < 500*time.Millisecond {
		return ""
	}
	return components.FormatElapsed(d)
}

// waitClock is how long the turn has sat in the wait it is in.
func (m Model) waitClock() string {
	if m.waitSince.IsZero() {
		return ""
	}
	return zoneClock(clock().Sub(m.waitSince))
}

// standingRows is the block, rendered once per frame at the width the row
// count and the draw both ask for.
func (m Model) standingRows(width int) string {
	if m.framed == nil {
		return m.resolveStanding(width)
	}
	if m.framed.standing == nil || m.framed.standing.width != width {
		m.framed.standing = &tailBlock{width: width, view: m.resolveStanding(width)}
	}
	return m.framed.standing.view
}

// standingHeight is what the block costs the transcript.
func (m Model) standingHeight() int {
	rows := m.standingRows(m.paneWidth())
	if rows == "" {
		return 0
	}
	return lipgloss.Height(rows)
}

// resolveStanding reads the agents and processes and draws the block.
//
// It is not drawn while the keyboard is in a child or while the agent list
// is up: attached, the child's session fills the pane, and the list is the
// same agents drawn whole.
func (m Model) resolveStanding(width int) string {
	if m.attachedTo != "" || m.agentList != nil {
		return ""
	}
	var agents []subagent.Status
	if m.wiring.Subagents != nil {
		agents = m.wiring.Subagents.Snapshot()
	}
	return m.standingView(agents, width)
}

// onTheCard is the child whose request is on the card, or nothing. Its row
// goes while it is there: the card's title rail names the child asking and
// its lane in the transcript says why it stopped, so a row between the two
// says a third time what the reader is about to answer, in the rows they
// have to look past to reach the card. It is still counted.
func (m Model) onTheCard() string {
	if ask := m.activeChildAsk(); ask != nil {
		return ask.Agent
	}
	return ""
}

// standingView draws the block from what the agents report: the ones that
// want the person or went wrong first, each with the line that says why, then
// the dead processes, then the healthy agents counted on one line — or named,
// where there is one, since a count of one says less than its name.
func (m Model) standingView(agents []subagent.Status, width int) string {
	var rows []components.RunRow
	var working, queued []subagent.Status
	for _, st := range agents {
		switch st.State {
		case subagent.StateRunning:
			working = append(working, st)
		case subagent.StateQueued:
			queued = append(queued, st)
		}
	}
	// Needs you first, then how they ended.
	asking := m.onTheCard()
	excepted := 0
	for _, pass := range []func(subagent.Status) bool{
		func(st subagent.Status) bool { return st.State == subagent.StateBlocked },
		m.endedThisTurn,
	} {
		for _, st := range agents {
			if !pass(st) {
				continue
			}
			excepted++
			if st.Name != asking {
				rows = append(rows, m.agentExceptionRow(st))
			}
		}
	}
	rows = append(rows, m.deadProcessRows()...)
	var count *components.RunRow
	switch healthy := len(working) + len(queued); {
	case healthy == 1:
		alone := queued
		if len(working) == 1 {
			alone = working
		}
		if alone[0].Name != asking {
			row := m.agentRow(alone[0])
			count = &row
		}
	case healthy > 1:
		row := agentsCountRow(len(working), len(queued), excepted, m.longestRunning(working, queued))
		count = &row
	}
	// A surface that takes the pane over is what the reader is looking at,
	// so the rows under it give up their second lines to leave it the rows.
	o := overlayFor(m.state)
	return fitStanding(rows, count, width, o == nil || o.place != placePane)
}

// endedThisTurn reports whether a child that failed or stopped without its
// report did so after the person last sent a prompt. Its row stays through
// the end of that turn and while the session rests after it, so the person
// sees it whenever they look; their next prompt is the acknowledgement, and
// from then on the transcript's record is where it is read.
func (m Model) endedThisTurn(st subagent.Status) bool {
	if st.State != subagent.StateFailed && st.State != subagent.StateUnreported {
		return false
	}
	return !st.Started.Add(st.Elapsed).Before(m.turnStarted)
}

// agentRow is a healthy agent alone, named: its task beside it, its clock,
// and `queued` where it has not started.
func (m Model) agentRow(st subagent.Status) components.RunRow {
	row := components.RunRow{
		State: components.StateRunning, Kind: components.RunKindAgent,
		Subject: st.Name, Aside: firstLine(st.Task), Clock: zoneClock(m.aliveFor(st)),
	}
	if st.State == subagent.StateQueued {
		row.State, row.Word = components.StateQueued, components.StateQueued.Word()
	}
	return row
}

// agentExceptionRow is an agent that wants the person or went wrong: its
// name and task, the state's word, and under it why. One still waiting on
// you carries its clock; one that ended does not, since nothing is counting.
func (m Model) agentExceptionRow(st subagent.Status) components.RunRow {
	row := components.RunRow{Kind: components.RunKindAgent, Subject: st.Name, Aside: firstLine(st.Task)}
	switch st.State {
	case subagent.StateBlocked:
		row.State, row.Clock = components.StateWaiting, zoneClock(m.aliveFor(st))
		row.Note = strings.TrimPrefix(st.Detail, "waiting approval: ")
	case subagent.StateUnreported:
		row.State = components.StateUnreported
		row.Note = strings.TrimPrefix(st.Detail, st.State.String()+" · ")
	default:
		row.State = components.StateFailed
		row.Note = strings.TrimPrefix(st.Detail, st.State.String()+" · ")
	}
	row.Word = row.State.Word()
	return row
}

// aliveFor is how long a child has been going, on the held clock.
func (m Model) aliveFor(st subagent.Status) time.Duration {
	if st.Started.IsZero() {
		return 0
	}
	return max(clock().Sub(st.Started), 0)
}

// longestRunning is the clock the count line carries: the longest any of
// the working agents has been going, or the queued ones' where none works.
func (m Model) longestRunning(working, queued []subagent.Status) time.Duration {
	from := working
	if len(from) == 0 {
		from = queued
	}
	var longest time.Duration
	for _, st := range from {
		longest = max(longest, m.aliveFor(st))
	}
	return longest
}

// agentsCountRow is the one line for the agents that are fine. The total is
// every agent the zone is about, the ones with rows of their own included, so
// the number is the fan-out's and the clauses after it say what the rest are
// doing.
func agentsCountRow(working, queued, excepted int, longest time.Duration) components.RunRow {
	var said []string
	if working > 0 {
		said = append(said, strconv.Itoa(working)+" working")
	}
	if queued > 0 {
		said = append(said, strconv.Itoa(queued)+" "+components.StateQueued.Word())
	}
	row := components.RunRow{
		State: components.StateRunning, Kind: components.RunKindAgents,
		Subject: strconv.Itoa(working + queued + excepted), Aside: strings.Join(said, " · "),
		Clock: zoneClock(longest),
	}
	if working == 0 {
		row.State, row.Word = components.StateQueued, components.StateQueued.Word()
	}
	return row
}

// deadProcessRows are the background processes that died since the person's
// last prompt, each with its last line out. A running one has no row: the
// frame counts it. The rule for how long the row stays is the agents' and
// the rail's: a failure after the last turn started is news.
func (m Model) deadProcessRows() []components.RunRow {
	var rows []components.RunRow
	for _, p := range m.processRows("") {
		if !p.Failed() || p.Ended.Before(m.turnStarted) {
			continue
		}
		row := components.RunRow{
			State: components.StateFailed, Kind: components.RunKindProcess,
			Subject: p.Name, Aside: p.Summary, Word: p.Word(),
		}
		if tail := m.wiring.Processes.Tail; tail != nil {
			if out, errs, err := tail(p.Name); err == nil {
				row.Note = lastLine(errs)
				if row.Note == "" {
					row.Note = lastLine(out)
				}
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// lastLine is the last line a process wrote to one stream, out of what the
// process tool's read returns for it: the read's own header line first, and
// the notes it adds about evicted or further output, none of which the
// process wrote.
func lastLine(read string) string {
	_, body, _ := strings.Cut(read, "\n")
	lines := strings.Split(body, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if l == "" || strings.HasPrefix(l, "[older output was evicted") || strings.HasPrefix(l, "… (more output") {
			continue
		}
		return l
	}
	return ""
}

// fitStanding draws the rows and the count under them in the lines the block
// may take. The second lines go first; then the rows that still do not fit
// fold into a line that counts them, and the count line stays last.
// Without notes the rows are their first lines from the start.
func fitStanding(rows []components.RunRow, count *components.RunRow, width int, notes bool) string {
	all := rows
	if count != nil {
		all = append(append([]components.RunRow(nil), rows...), *count)
	}
	if len(all) == 0 {
		return ""
	}
	if notes {
		var full []string
		for _, r := range all {
			full = append(full, r.View(width))
		}
		if joined := strings.Join(full, "\n"); lipgloss.Height(joined) <= maxStandingLines {
			return joined
		}
	}
	room := maxStandingLines
	if count != nil {
		room--
	}
	var out []string
	if len(rows) > room {
		keep := room - 1
		for _, r := range rows[:keep] {
			out = append(out, r.Head(width))
		}
		out = append(out, components.RunFold(len(rows)-keep, width))
	} else {
		for _, r := range rows {
			out = append(out, r.Head(width))
		}
	}
	if count != nil {
		out = append(out, count.Head(width))
	}
	return strings.Join(out, "\n")
}

// frameWork is the frame's count of what runs beside the turn: the agents
// and the background processes, in words (components.Cockpit). It is one
// piece so a surface that moves it moves both.
func (m Model) frameWork() (agents, processes int) {
	if m.wiring.Subagents != nil {
		agents, _ = m.wiring.Subagents.ActiveCounts()
	}
	for _, p := range m.processRows("") {
		if p.Live() {
			processes++
		}
	}
	return agents, processes
}
