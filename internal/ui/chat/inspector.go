package chat

// Two-pane cockpit (docs/interface/surfaces.md#the-inspector-rail). At
// or above a 130-column terminal the surface splits: the transcript keeps the
// left pane, the inspector rail takes the right — 46 columns at the rung and
// wider with the terminal — and one dim │ column divides them. Under that the
// rail is dropped entirely and the single-pane layout is exactly what it was.
//
// The split is horizontal only — it is one of the two constraints the
// column half of the layout model resolves (layout.go), and the row
// budget it hands out is unchanged — and the prompt frame spans both panes,
// because steering is a session-level act. Takeover surfaces
// (approval cards, pickers, the full-screen diff, the agent list) span the
// full width and hide the rail, restoring it when they are dismissed. An
// attached child's session is not a takeover: the rail stays, and its AGENTS
// block marks the row the keyboard is in.
//
// Everything the rail shows is already known to the session; the rail is a
// passive renderer fed from here, like components.Cockpit. It is also
// somewhere to go from: its rows carry what they name, so a click on a
// changed file opens that file's diff and a click on a session attaches to it
// (railclick.go).
//
// THIS TURN is the turn; CHANGES, AGENTS, CONTEXT and SPEND are the session
//. The chat transcript is the turn-by-turn feed, so the rail is
// the standing overview beside it rather than a second copy of the same
// scroll.

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/rfizzle/agentcore/meter"
	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/storage"
	"github.com/rfizzle/shhh/internal/subagent"
	"github.com/rfizzle/shhh/internal/ui/components"
)

const (
	// paneDividerWidth is the single │ column between the panes.
	paneDividerWidth = 1
	// contextBurnSamples bounds the per-round context series to what the
	// widest rail's sparkline can draw. It is the ceiling rather than the
	// current width because the series outlives any one terminal size: a
	// window dragged wider must not find that the rounds it could now show
	// were thrown away while it was narrow.
	contextBurnSamples = components.SparkCellsRailMax
)

// twoPane reports whether the surface is split. Width is the first condition;
// a takeover surface is the second.
func (m Model) twoPane() bool { return m.columns().inspector.Dx() > 0 }

// inspectorHidden reports whether something is covering the rail. Takeover
// surfaces span both panes.
//
// An attached child is not one of them, and the obvious argument that it
// should be — the rail's numbers are the parent's — is the reason it is not.
// The changeset, the context and the bill are the session's whichever session
// the keyboard is in, so hiding all three to read one child's transcript
// costs every standing question the rail exists to answer and settles none.
// What keeps that honest is two things: the map marks the row holding the
// keyboard, and each block that is one agent's — the summary, the turn and the
// context — names it (railWhose), because a mark on one row did not stop
// "10 tools" beside a child's transcript being read as that child's. The
// session's own blocks say nothing, and the bill breaks itself down by agent
// (docs/interface/surfaces.md#the-inspector-rail).
func (m Model) inspectorHidden() bool {
	if m.agentList != nil {
		return true
	}
	// A decision that draws above the frame is not a takeover: the panes above
	// it are what the reader is looking at, and a card landing must not reflow
	// the screen behind it. Every decision does that while the draft still
	// holds the keyboard (the mid-sentence rule), and the one-answer question
	// does it holding the keyboard too — one row of answer buys nothing with
	// the columns the rail is standing in (interrupt.go, question.go).
	if m.decisionRides() {
		return false
	}
	if m.activeChildAsk() != nil {
		return true
	}
	// The rest is the mode's own row (overlay.go).
	if o := overlayFor(m.state); o != nil {
		return o.hidesRail
	}
	return false
}

// paneWidth is the transcript pane's own width: the reduced pane when the
// surface is split, the full content width otherwise. It is what the surfaces
// that take the pane over — the full-screen diff, review mode, the agent rows
// — render to, and the columns the body is drawn into (layout.go).
func (m Model) paneWidth() int { return m.columns().pane.Dx() }

// transcriptWidth is the width the transcript wraps to: the pane less the
// scroll gutter's column, which the pane reserves whether or
// not there is anything to draw in it. Everything the viewport shows — the
// feed, reading mode's gutter render, an attached child's session, the start
// screen — wraps to this, and so does the selection's coordinate space, so
// the gutter is never inside anything a drag can reach.
func (m Model) transcriptWidth() int { return max(m.columns().feed.Dx(), 1) }

// turnStartIndex is the first entry of the current turn — the last user entry
// in the transcript. It returns len(transcript) when no turn has started.
func (m Model) turnStartIndex() int {
	for i := len(m.transcript) - 1; i >= 0; i-- {
		if m.transcript[i].kind == entryUser {
			return i
		}
	}
	return len(m.transcript)
}

// turnEntries is the current turn's slice of the transcript.
func (m Model) turnEntries() []entry {
	return m.transcript[m.turnStartIndex():]
}

// clock is the moment every clock the surface draws is read against: the
// turn's elapsed, a running command's duration, a checkpoint's age, the
// grace window and the press-again window, the retry countdown. It is a
// variable so a golden can hold it still — a figure the machine's speed
// writes into a fixture is one the next run takes out again. The durations
// measured around work done off the update loop keep the wall clock, since
// they time the work itself.
var clock = time.Now

// turnElapsed is how long the current turn has been running — live while it
// works, final once it is done.
func (m Model) turnElapsed() time.Duration {
	if m.turnStarted.IsZero() {
		return 0
	}
	if m.working() || m.turnEnded.IsZero() {
		return clock().Sub(m.turnStarted)
	}
	return m.turnEnded.Sub(m.turnStarted)
}

// inspectorData is the rail a frame draws, resolved onto the frame the first
// time it is asked for and read back from there after (layout.go). Outside a
// paint there is no frame and every caller resolves its own.
func (m Model) inspectorData() components.InspectorRail {
	if m.framed == nil {
		return m.resolveInspector()
	}
	if key := m.railKey(); m.framed.rail == nil || m.framed.rail.key != key {
		m.framed.rail = &railBlock{key: key, rail: m.resolveInspector()}
	}
	return m.framed.rail.rail
}

// railBlock is the rail resolved, with the reading it was resolved under.
type railBlock struct {
	key  railKey
	rail components.InspectorRail
}

// railKey is what the rail was drawn against: the spinner's frame, what the
// transcript reads, and which turn the session is on. Between them they move
// on every tick the rail has anything new to say, which is what makes them
// the reading to compare rather than the whole of it.
//
// It is a key and not an assumption because everything else the rail reads —
// the changeset, a child's token count, the bill — moves on its own clock. A
// frame is one paint (layout.go), and inside one paint none of those can
// move; a memo that outlived a paint would be answering with a reading that
// had, and comparing the key is what stops that from being something the next
// reader has to know.
type railKey struct {
	frame      int
	transcript transcriptReading
	turn       int64
}

// railKey reads the three the rail is keyed on off the session. It is here
// rather than beside the fields because what the rail depends on is the
// rail's own business.
func (m Model) railKey() railKey {
	return railKey{frame: m.spinFrame, transcript: m.transcriptReading(), turn: m.turnCount}
}

// transcriptReading is what a reading taken off the transcript was taken
// against: how many rows there were, and how many of them have since been
// rewritten where they lie (model.go).
//
// It is the pair and not either half. The count is what moves when a row
// lands, which is most of what happens to a transcript and is free to read.
// The revision is the half the count cannot see: the context trim replaces
// a result with its placeholder and leaves the length exactly as it found it
// (context.go), so a reading keyed on the count alone answers a trimmed
// session with what it said before the trim — and for the alert scan below
// that means re-reporting a failure the quality gate has already answered
// and the turn's close row has already called green (resolved.go).
type transcriptReading struct {
	entries int
	rev     int64
}

// transcriptReading reads that pair off the session.
func (m Model) transcriptReading() transcriptReading {
	return transcriptReading{entries: len(m.transcript), rev: m.transcriptRev}
}

// resolveInspector assembles the rail from what the session already tracks. A
// block with nothing to say is left nil, and the component omits it.
//
// The approved plan's checklist is read once and handed to both blocks that
// need it: THIS TURN takes its denominator from it and PLAN draws it, and
// reading the transcript twice to tell one story would be waste.
func (m Model) resolveInspector() components.InspectorRail {
	steps := m.planChecklist()
	return components.InspectorRail{
		// The rail a healthy session reads is the map and one line, and a
		// block appears while it has something to say; the setting is for the
		// person who wants every block, always
		// (docs/interface/surfaces.md#the-inspector-rail).
		Quiet:     !m.wiring.FullRail,
		Whose:     m.railWhose(),
		Summary:   m.inspectorSummary(),
		Turn:      m.inspectorTurn(steps),
		Plan:      m.inspectorPlan(steps),
		Steps:     m.inspectorSteps(),
		Todo:      m.inspectorTodo(),
		Alerts:    m.inspectorAlerts(),
		Changes:   m.inspectorChanges(),
		Agents:    m.inspectorAgents(),
		Processes: m.inspectorProcesses(),
		Calls:     m.inspectorCalls(),
		Tools:     m.inspectorTools(),
		Context:   m.inspectorContext(),
		Spend:     m.inspectorSpend(),
		Doors:     railDoorSet(),
	}
}

// railWhose is the agent the rail's own blocks belong to while the keyboard is
// in a child: the one named on the row the AGENTS block gives it. With the
// keyboard in the session it is empty, and the headings are bare.
func (m Model) railWhose() string {
	if m.attachedTo == "" {
		return ""
	}
	return orchestratorName
}

// inspectorTurn counts this turn's steps and tools. Without an approved plan
// the step count is observed, not declared, so it feeds "step 3" and no
// meter. An approved plan is the one place a total is authoritative,
// and only then does the progress meter have a true denominator.
func (m Model) inspectorTurn(steps []components.InspectorPlanStep) *components.InspectorTurn {
	es := m.turnEntries()
	t := components.InspectorTurn{Running: m.working()}
	if len(steps) > 0 {
		t.Step, t.Steps = planProgress(steps), len(steps)
	} else {
		for _, blk := range m.blocksOf(es) {
			if blk.step != nil && !blk.step.queued() {
				t.Step = blk.step.ordinal
			}
		}
	}
	// A retry is a turn of its own, so the count starts at the retry line as
	// the turn's total does: the failed attempt's calls are already counted
	// on its own total above that line, and counting them here as well would
	// state 22 tools beside a close row saying 9.
	// See docs/interface/surfaces.md#the-turns-close.
	for _, e := range sinceRetry(es) {
		if isActivityEntry(e) {
			t.Tools++
		}
	}
	// The turn's own files come from the same changeset its close row reads
	//, so THIS TURN and the row it leaves in the transcript cannot
	// report the turn two ways.
	if turn, ok := m.changes.Turn(m.turnCount); ok {
		t.Files, t.Added, t.Removed = turn.Files(), turn.Added, turn.Removed
	}
	if t.Tools == 0 && t.Files == 0 && !t.Running {
		return nil
	}
	return &t
}

// inspectorPlan is the PLAN block: the approved plan as a live checklist, so
// "where are we" never needs asking. It follows the plan rather
// than the turn or the session, because a plan that spans two turns is still
// the answer to the same question and is retired by the next instruction
// rather than by the clock.
func (m Model) inspectorPlan(steps []components.InspectorPlanStep) *components.InspectorPlan {
	if m.planRun == nil || len(steps) == 0 || !m.codingSurfaces() {
		return nil
	}
	return &components.InspectorPlan{
		Steps: steps,
		Done:  planStepsDone(steps),
		Drift: m.planRun.driftLabel(),
	}
}

// inspectorChanges is the session's net change to the workspace (
// every path this session has touched, collapsed to one row each with
// the turns behind it, and the commands still coming back broken above them.
//
// It is session-scoped deliberately. A file edited in turn 2 is still on
// screen in turn 8, because "what has this session done to my machine" does
// not reset when the agent starts a new turn — the turn-by-turn feed is the
// transcript's job, and THIS TURN is the one block that answers for the turn.
// The rows are read from the changeset store rather than from the transcript,
// so an undo nets out and a child's applied patch counts.
func (m Model) inspectorChanges() *components.InspectorChanges {
	if !m.codingSurfaces() {
		return nil
	}
	var c components.InspectorChanges
	touched := map[string]bool{}
	if t, ok := m.runNow(); ok {
		for _, r := range t.Records {
			touched[r.Path] = true
		}
	}
	for _, f := range m.changes.SessionFiles() {
		c.Added += f.Added
		c.Removed += f.Removed
		c.Files = append(c.Files, components.InspectorFile{
			Path:     f.Path,
			Added:    f.Added,
			Removed:  f.Removed,
			Turns:    f.Turns,
			ThisTurn: touched[f.Path],
			Last:     f.Last,
			Mode:     f.ModeChange,
		})
	}
	// What the session has banked, and what it deliberately left floating
	// beside it. Both are read once, when the commit was made, rather than
	// off the tree here: this runs on every frame, and a rail that shelled
	// out to git to draw itself would be paying for a fact that only changes
	// when a commit does (commit.go).
	if st := m.commit; st != nil && st.banked != nil {
		c.Committed, c.Foreign = st.banked, st.leaves
	}
	if len(c.Foreign) == 0 {
		// A resume that dropped a file because the tree moved under it
		// still names the path: it is no longer this sitting's to undo
		// or commit, and leaving it off the rail would look like the
		// session never touched it.
		c.Foreign = m.changes.Drifted()
	}
	if len(c.Files) == 0 && len(c.Foreign) == 0 {
		return nil
	}
	return &c
}

// inspectorAlerts is the workspace's standing bad news: every command this
// session ran that came back broken, in the order they broke, each with the
// turn it broke in and how many runs it has taken since
// (docs/interface/surfaces.md#the-inspector-rail).
//
// An alert follows the workspace rather than the turn — it is answered by the
// same command coming back clean, not by a new turn starting. That is the
// whole point of the block: a red row that clears itself because the agent
// moved on is the failure this rail exists to prevent.
//
// The other thing that answers one is the repository's own suite coming back
// clean over the tree the command failed on, which answers that failure
// whether or not the same line is ever run again. The rail asks the same
// resolution the close row does, so it cannot be red about a turn the close
// row called green (resolved.go).
//
// Neither answer deletes the alert. An answered one is marked and kept, so
// the block can count what it took to get to green without any of it being
// on screen as a current failure — which is the block's own rule and not
// this reading's (inspectoralerts.go).
//
// The scan walks every command the session has run, so it costs the whole
// transcript every time it is asked — and the rail asks twice a frame, on a
// spinner tick that moves whether or not anything happened. So the answer is
// kept with the reading it was taken against and handed back until the
// transcript reads differently, which is the whole of what an alert is a
// function of: a command lands, or the trim rewrites what a landed one says
// (transcriptReading).
//
// The checkout's flake ledger is the block's other source, and a session
// with nothing in its transcript can still have a check that keeps flaking —
// so even the first read of an empty transcript scans rather than taking the
// empty box as its answer.
func (m Model) inspectorAlerts() components.InspectorAlerts {
	if m.alertMemo == nil {
		return m.scanAlerts()
	}
	reading := m.transcriptReading()
	if !m.alertMemo.scanned || m.alertMemo.reading != reading {
		alerts := m.scanAlerts()
		m.alertMemo.reading, m.alertMemo.alerts, m.alertMemo.scanned = reading, alerts, true
	}
	return m.alertMemo.alerts
}

// alertMemo is the last scan and the reading it was a scan of. A reading that
// still matches is a scan that is still true (model.go).
//
// It also keeps the last read of the flake ledger and how many gate verdicts
// the transcript held when it was taken. The ledger is a store on disk and
// the scan runs on every row that lands, so it is read again only when a new
// verdict has landed — the one thing in a session that writes to it.
type alertMemo struct {
	reading transcriptReading
	scanned bool
	alerts  components.InspectorAlerts

	flakes     []storage.Flake
	verdicts   int
	ledgerRead bool
}

// scanAlerts is the block's reading of the walk: each episode's alert, in the
// order the walk hands them back.
func (m Model) scanAlerts() components.InspectorAlerts {
	var alerts components.InspectorAlerts
	for _, ep := range alertEpisodes(m.transcript, m.flakyEpisodes()) {
		alerts = append(alerts, ep.alert)
	}
	return alerts
}

// flakyEpisodes is the checkout's flake ledger read against the held clock:
// a standing episode for each check that has flaked often enough and
// recently enough to be news (flakyAlerts).
func (m Model) flakyEpisodes() []alertEpisode {
	count, days := m.wiring.Gate.FlakeAlertCount, m.wiring.Gate.FlakeAlertDays
	if count <= 0 {
		count = config.DefaultFlakeAlertCount
	}
	if days <= 0 {
		days = config.DefaultFlakeAlertDays
	}
	return flakyAlerts(m.flakeLedger(), count, days, clock())
}

// flakeLedger is the checkout's ledger, read again only when a gate verdict
// has landed since the last read (alertMemo). A ledger that will not read is
// no flaky alerts: the rail is not where a store's failure is reported, and
// `/gate flakes` says it in words.
func (m Model) flakeLedger() []storage.Flake {
	if m.wiring.Gate.Flakes == nil {
		return nil
	}
	read := func() []storage.Flake {
		flakes, err := m.wiring.Gate.Flakes()
		if err != nil {
			return nil
		}
		return flakes
	}
	if m.alertMemo == nil {
		return read()
	}
	verdicts := 0
	for _, e := range m.transcript {
		if _, ok := gateVerdict(e); ok {
			verdicts++
		}
	}
	if !m.alertMemo.ledgerRead || m.alertMemo.verdicts != verdicts {
		m.alertMemo.flakes, m.alertMemo.verdicts, m.alertMemo.ledgerRead = read(), verdicts, true
	}
	return m.alertMemo.flakes
}

// flakyAlerts is the ledger's standing news: every check that has flaked at
// least count times in this checkout and last flaked inside the window of
// days before now. A check stops being news when the window passes without
// another flake, which is the only thing that settles one — a gate that
// passes does not, because a flake is a pass (docs/interface/surfaces.md#the-inspector-rail).
//
// The ledger keeps a count and the first and latest moments rather than every
// flake, so the count is said as "in the window" only where the first flake
// is inside it too; otherwise the row says the whole count and that the
// latest was in the window, rather than claim all of it happened this week.
func flakyAlerts(flakes []storage.Flake, count, days int, now time.Time) []alertEpisode {
	since := now.Add(-time.Duration(days) * 24 * time.Hour)
	var out []alertEpisode
	for _, f := range flakes {
		if f.Seen < count || f.LastAt.IsZero() || !f.LastAt.After(since) {
			continue
		}
		note := fmt.Sprintf("flaked %d× %s", f.Seen, flakeWindow(days))
		if f.FirstAt.IsZero() || !f.FirstAt.After(since) {
			note = fmt.Sprintf("flaked %d× · again %s", f.Seen, flakeWindow(days))
		}
		out = append(out, alertEpisode{
			alert:    components.InspectorAlert{Label: f.Check, Note: note, Flaky: true},
			lastFail: noAnswer, answer: noAnswer,
		})
	}
	return out
}

// flakeWindow says the window of days the way a reader says it.
func flakeWindow(days int) string {
	switch days {
	case 1:
		return "in the last day"
	case 7:
		return "this week"
	}
	return fmt.Sprintf("in the last %d days", days)
}

// alertEpisode is one command's alert as the walk read it: the alert the
// block draws, the transcript positions of the failing runs behind it, and
// the position of what answered it — a clean run of the command or the
// suite's pass — or noAnswer while it stands. The block keeps only the alert;
// the alerts screen reads the rest (alerts.go), and both read this one walk.
type alertEpisode struct {
	alert    components.InspectorAlert
	runs     []int
	lastFail int
	lastTurn int64
	answer   int
}

// noAnswer is an episode nothing has answered yet.
const noAnswer = -1

// alertEpisodes is the walk itself, over es in transcript order, with the
// flaky checks the ledger stands (flakyAlerts) ahead of every command's
// episode.
//
// A flaky check is never an answer to anything and nothing in the transcript
// answers it, so it takes no part in the walk; and it goes first, as the
// oldest news, so a failure always takes a drawn row ahead of it and a flake
// is the first thing behind the block's fold. A flake never supersedes a
// failure: every run behind it passed, and the command that is failing now
// is the thing that wants an answer.
//
// An alert is one command rather than one command line: an agent that runs a
// formatter over three directories has one thing wrong with its workspace and
// not three, and the rail drew three rows for it. The runs are collapsed onto
// the last one, because the last run is what the workspace is currently like.
//
// Nor is it one command in one turn. An alert is an episode: a command's run
// of failures from the first one to whatever answered it, however many turns
// that took. A suite still failing in the fourth turn running is the same one
// piece of news it was in the first, so the alert says the turn the command
// first broke in and every run since; and once it is answered it is one
// superseded entry carrying the same account, not one per turn it stood in.
// That is what makes the heading's count the number of rows under it and the
// fold's count the number of things that were fixed, rather than either
// counting the attempts behind them.
//
// A failure answered inside its own turn is an episode too, and a superseded
// one from the start. It never stood long enough to be news, so it is never a
// row — but it was red, and the fold is the account of how much red it took
// to get to green (docs/interface/surfaces.md#the-inspector-rail).
func alertEpisodes(es []entry, flaky []alertEpisode) []alertEpisode {
	verified := lastVerification(es)
	var closed []*alertEpisode
	open := map[string]*alertEpisode{}
	// passed is where the suite last came back clean so far in the walk. A
	// failure after it is about a tree the pass never saw, so it opens an
	// episode of its own rather than going on with one the pass answered.
	passed := -1
	answer := func(name string, by int) {
		if ep := open[name]; ep != nil {
			ep.alert.Superseded = true
			ep.answer = by
			closed = append(closed, ep)
			delete(open, name)
		}
	}
	for i, e := range es {
		if s, ok := gateVerdict(e); ok && s.OK() {
			passed = i
			continue
		}
		if e.kind != entryCommand {
			continue
		}
		label := firstLine(e.text)
		if label == "" {
			continue
		}
		// A command that never exited says what ended it rather than a
		// status it never had, the way its row does (activity.go) — and the
		// one the reader stopped is neither. This block is answered by a
		// command coming back clean, and somebody who cancelled a run is not
		// waiting for it to do that; nor did the run reach a verdict about
		// the tree for anything to be answered by. So a stop leaves the
		// episode exactly as it found it, rather than overwriting the failure
		// the run before it reported.
		outcome := commandOutcome(e)
		if outcome == components.OutcomeCancelled {
			continue
		}
		name := alertName(label)
		// A clean run answers every failure of that command before it, in
		// whatever turn it ran: it is the command rather than the line that
		// the workspace is either wrong about or not.
		if e.exitCode == 0 && e.end.outcome == "" {
			answer(name, i)
			continue
		}
		if ep := open[name]; ep != nil && passed > ep.lastFail {
			answer(name, passed)
		}
		ep := open[name]
		if ep == nil {
			ep = &alertEpisode{alert: components.InspectorAlert{Label: name, Turn: e.turn, Turns: 1},
				lastTurn: e.turn, answer: noAnswer}
			open[name] = ep
		} else if e.turn != ep.lastTurn {
			ep.alert.Turns++
			ep.lastTurn = e.turn
		}
		ep.alert.Runs++
		ep.alert.Note = outcome
		ep.lastFail = i
		ep.runs = append(ep.runs, i)
	}
	// What is still open at the end is standing unless the suite has since
	// passed over the tree its last failure ran on — the same resolution the
	// close row reads (resolved.go).
	for _, ep := range open {
		if verified.settled(ep.lastFail) {
			ep.alert.Superseded = true
			ep.answer = int(verified)
		}
		closed = append(closed, ep)
	}
	// The block's order is the order the commands last broke in, so an alert
	// sits where its most recent failure is and the block draws it as the
	// recent news it is.
	sort.Slice(closed, func(a, b int) bool { return closed[a].lastFail < closed[b].lastFail })
	episodes := make([]alertEpisode, 0, len(flaky)+len(closed))
	episodes = append(episodes, flaky...)
	for _, ep := range closed {
		episodes = append(episodes, *ep)
	}
	return episodes
}

// commandOutcome is what a command's run came to, in the word its own row
// states: the exit code, or what ended it where nothing let it exit.
func commandOutcome(e entry) string {
	if e.end.outcome != "" {
		return e.end.outcome
	}
	return components.OutcomeExit(e.exitCode)
}

// alertName is what an alert calls a command line: its first word, and the
// subcommand after it where the second word is a bare one rather than a flag
// or a path. That is the difference between the collapse worth making and
// the one that is not — `gofmt -w a.go` and `gofmt -w b.go` are one thing
// wrong with the workspace, and `go test ./...` and `go build ./...` are two
// (docs/interface/surfaces.md#the-inspector-rail).
//
// The environment a line sets in front of the command is not part of its
// name. Two commands run under one variable are still two commands, and a
// name read off the assignment would say the same thing about both.
func alertName(command string) string {
	fields := strings.Fields(command)
	for len(fields) > 0 && strings.Contains(fields[0], "=") {
		fields = fields[1:]
	}
	if len(fields) == 0 {
		return ""
	}
	if len(fields) > 1 && bareWord(fields[0]) && bareWord(fields[1]) {
		return fields[0] + " " + fields[1]
	}
	return fields[0]
}

// bareWord reports whether a token is a word a command is named by rather
// than something it was given: a flag, a path, an assignment, a glob and a
// redirection each have a character in them that a subcommand does not.
func bareWord(s string) bool {
	if s == "" || s[0] == '-' {
		return false
	}
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

// inspectorAgents is the session map: this session first, then every child in
// spawn order — running, waiting or finished. Listing only what is in flight
// answers "what is running now" and leaves "what has this run done" to a
// surface somebody has to open, which is the interrogation the rail exists to
// end. Carrying every session is also what makes the rail usable while the
// keyboard is in a child: the row it is in is marked, so the blocks under it
// are visibly the session's rather than that child's.
//
// The order is the tree the manager lists (nestAgents): each child followed by
// the ones it started, so a grandchild's corner hangs off its own parent's row
// rather than off whichever sibling was spawned just before it. That tree,
// in spawn order among siblings, is the order the cycle walks (attach.go),
// so moving one row on the keyboard moves one row on screen wherever nothing
// has floated.
func (m Model) inspectorAgents() []components.InspectorAgent {
	if m.wiring.Subagents == nil {
		return nil
	}
	snapshot := m.wiring.Subagents.Snapshot()
	if len(snapshot) == 0 {
		return nil
	}
	nested, depth := m.nestAgents(snapshot)
	agents := []components.InspectorAgent{m.orchestratorAgent()}
	for _, st := range nested {
		// Every surface that draws a child reads it through the same
		// progress struct — the fan-out lane, the manager's row and this —
		// so what the rail says about a child cannot drift from what the
		// transcript beside it says about the same child.
		p := m.childProgress(st)
		a := components.InspectorAgent{
			Name:    st.Name,
			Detail:  st.Detail,
			Spend:   p.Spend,
			Tools:   p.Tools,
			Step:    p.Step,
			Steps:   p.Steps,
			Planned: p.Planned,
			State:   p.State,
			Focused: st.Name == m.attachedTo,
			// What the child has taken in against what it was given, so the
			// row can draw the ceiling coming rather than the word it died
			// on; how many times this turn it has been told it left its
			// task; and whether a replacement could pick its work up.
			Fresh:     st.Tokens.Fresh,
			Budget:    st.Budget,
			Steers:    st.Steers,
			Handoff:   st.Handoff != "",
			PatchKept: st.PatchKept,
			Depth:     depth[st.Name],
		}
		if st.State == subagent.StateRunning {
			// The supervisor's line for a working child is its roster line for
			// the model, and it counts the tools itself (`running · 3 tools`).
			// The row carries that count in a field of its own, ranked to be the
			// first thing a narrow rail gives up, so the label beside the
			// spinner is what the lane says under the same child — the question
			// it is answering or the slot it waits for — and nothing where there
			// is none, the state being said beside the name
			// (docs/interface/surfaces.md#the-inspector-rail).
			a.Detail = childNote(st)
		}
		if st.FollowUp != "" {
			// The question it was asked after it answered, which is what it
			// is working on rather than the task its name was spawned for.
			a.Detail = childNote(st)
		}
		if p.State == components.FanoutHeld {
			// A parked child has stopped without having ended, and the row
			// says so in the field the words a session ends on go in: the map,
			// the lane and the manager row are one child, and a row drawing
			// motion beside a child that has stopped is the one reading of it
			// the hold was pressed to end
			// (docs/capabilities/subagents.md#a-hold-reaches-the-whole-fan-out).
			a.Outcome = "held"
			if p.Reseeding {
				// The same park, taken for a landed patch rather than by the
				// reader (docs/capabilities/subagents.md#a-writer-starts-from-your-tree).
				a.Outcome = "reseeding"
			}
			if p.SlotWait > 0 {
				// The same park again, in front of a check waiting for one of
				// the session's slots; the detail row says so in full
				// (docs/capabilities/subagents.md#what-they-share).
				a.Outcome = "waiting"
				a.SlotWait = p.SlotWait
			}
		}
		switch st.State {
		case subagent.StateDone, subagent.StateFailed, subagent.StateUnreported:
			// The supervisor's own word for how it ended, because the
			// supervisor is the only thing that knows; the line under it
			// says what it found or why it broke, rather than repeating the
			// word with a tool count on it.
			a.Outcome, a.Detail = st.State.String(), childNote(st)
			if st.State == subagent.StateDone && st.Conclusion != "" {
				// How it ended and not how it began: the last line of the
				// report, where a report puts what it found. The lane and the
				// manager keep the first line, the opening of the report they
				// fold open beneath.
				a.Detail = st.Conclusion
			}
		}
		agents = append(agents, a)
	}
	return agents
}

// orchestratorAgent is the map's first row: this session itself. Its state is
// what the session is doing rather than a lifecycle — nothing spawned the
// orchestrator and nothing collects it — so it is running while a turn is,
// waiting while a decision stands in front of you, and idle otherwise. That
// is the same three answers the manager's row gives in words, and it is built
// from that row so the two cannot come to disagree.
func (m Model) orchestratorAgent() components.InspectorAgent {
	row := m.orchestratorRow()
	a := components.InspectorAgent{
		Name:    row.Name,
		Spend:   row.Spend,
		Self:    true,
		Focused: m.attachedTo == "",
		State:   components.FanoutIdle,
	}
	// The state is said in the column beside the name, so the line under it
	// is the round and, while a turn runs, how long it has been going: none
	// of it where the session is at rest.
	var detail []string
	if r := m.agent.Rounds(); r > 0 && m.state != stateInput {
		detail = append(detail, fmt.Sprintf("round %d", r))
	}
	switch {
	case m.working():
		a.State = components.FanoutRunning
		detail = append(detail, components.FormatElapsed(m.turnElapsed()))
	case m.state == stateConfirmRun || m.state == statePlanApprove || m.state == stateQuestion:
		a.State = components.FanoutBlocked
	}
	a.Detail = strings.Join(detail, " · ")
	return a
}

// inspectorContext reports occupancy against the model's window, with the
// same thresholds the status bar and the trim warnings use, plus the
// per-round burn behind the sparkline. A session with fewer than two
// rounds reported has no trend, and the row says the number is an estimate
// rather than drawing a flat line.
func (m Model) inspectorContext() *components.InspectorContext {
	b := m.contextAccounting()
	tokens := b.total()
	if tokens <= 0 {
		return nil
	}
	window := m.contextWindow()
	c := components.InspectorContext{
		Pct:       int(tokens * 100 / window),
		Tokens:    tokens,
		Window:    window,
		WarnPct:   warnThresholdPercent,
		AlertPct:  trimThresholdPercent,
		Estimated: b.estimated(),
		Corrected: b.Corrected,
	}
	if m.TotalTokensIn != 0 || m.TotalTokensOut != 0 {
		c.Tokens1 = "↑" + formatTokenCount(m.TotalTokensIn)
		c.Tokens2 = "↓" + formatTokenCount(m.TotalTokensOut)
	}
	c.Burn = m.vitals.series()
	return &c
}

// inspectorSpend is the turn's cost and the session's total. The session
// figure is the ledger's — the agent's turns, the permission classifier, the
// session summary and every child, each priced against the model that
// actually answered it — so the rail's bottom line is the whole bill rather
// than the part of it the main agent ran up. The shares by model that explain
// the difference are /stats's (spendScreenData), where every one is priced as
// it went, so they add up to this total
// (docs/interface/surfaces.md#the-inspector-rail).
func (m Model) inspectorSpend() *components.InspectorSpend {
	total := m.billTotal()
	if !spent(total) {
		return nil
	}
	s := components.InspectorSpend{
		Turn:    m.totalsLabel(m.railTurnSpend()),
		Session: m.totalsLabel(total),
	}
	// A bill priced in dollars leads with the total and divides it; one the
	// table could not price is the block it was, because a division of
	// estimates would state figures nobody was charged.
	if total.Priced {
		s.Lead = true
		s.Breakdown = m.spendBreakdown(total)
	}
	return &s
}

// spendBreakdown is the line under the session total: what the orchestrator
// spent, what the agents the map lists spent — the figure on each of their
// rows, summed — and what neither accounts for, which is the permission
// classifier, the session's readings and the rest of the machinery around a
// turn. That last part is left out where it is nothing, so the line does not
// say "other $0.0000", and so is agents where none has been billed yet. A
// session with no agent has nothing to divide and no line, nor has one whose
// total is all the orchestrator's, and nor has one with a figure on it that
// was estimated rather than billed, whose parts would not add up to the total.
func (m Model) spendBreakdown(total meter.Totals) string {
	if m.wiring.Subagents == nil {
		return ""
	}
	snapshot := m.wiring.Subagents.Snapshot()
	if len(snapshot) == 0 {
		return ""
	}
	own := m.mainSpend()
	var agents meter.Totals
	for _, st := range snapshot {
		if spent(st.Spend) && !st.Spend.Priced {
			return ""
		}
		agents = agents.Plus(st.Spend)
	}
	if spent(own) && !own.Priced {
		return ""
	}
	parts := []string{orchestratorName + " " + formatCost(own.Cost)}
	if spent(agents) {
		parts = append(parts, "agents "+formatCost(agents.Cost))
	}
	if other := total.Cost - own.Cost - agents.Cost; other >= spendOtherFloor {
		parts = append(parts, "other "+formatCost(other))
	}
	if len(parts) == 1 {
		// Everything the total holds is the orchestrator's, which is what the
		// heading already says.
		return ""
	}
	return strings.Join(parts, " · ")
}

// spendOtherFloor is the smallest remainder worth a part of its own: half of
// the last place formatCost writes, so a remainder that would read $0.0000 is
// not drawn.
const spendOtherFloor = 0.00005

// railTurnSpend is the figure the SPEND heading carries: the running turn's
// cost while one is open, and once it has closed what it came to, until the
// next turn opens (docs/interface/surfaces.md#the-inspector-rail). The turn's
// books are closed into the history at its end (vitals.endTurn), which zeroes
// the running figure, so reading that alone drew the heading blank beside a
// close row stating what the turn cost.
func (m Model) railTurnSpend() meter.Totals {
	running := m.turnSpend()
	if m.vitals.open || running.In+running.Out > 0 || running.Cost > 0 {
		return running
	}
	v, ok := m.vitals.lastTurn()
	if !ok {
		return meter.Totals{}
	}
	return meter.Totals{In: v.In, Out: v.Out, Cached: v.Cached, Cost: v.Cost, Priced: v.Priced}
}

// billTotal is the figure the block's `session total` row states and the
// spend screen's total: the ledger's, which already holds every child. A
// session with no ledger has the agent's own figure and the children's
// roll-up as a row above it, so the total is the two added, or the rows would
// not add up to it.
func (m Model) billTotal() meter.Totals {
	if m.wiring.Ledger == nil {
		return m.sessionSpend().Plus(m.childSpend())
	}
	return m.sessionSpend()
}

// spendShare is one model's part of the session's bill: what its own
// requests cost and which kinds of request they were — each kind's own part
// of that in parts, beside it in sources — and what the children that ran on
// it cost.
type spendShare struct {
	model    string
	own      meter.Totals
	sources  []meter.Source
	parts    []meter.Totals
	children meter.Totals
	// plan is that the plan answered some of this model's requests.
	plan bool
}

// spendShares divides the ledger by model, in the order /stats lists them
// (Ledger.ByModel), and each model's entries between the children and
// everything else — the same entries spendByModelReport names the sources of,
// so the rail and /stats cannot disagree about who billed which model. A
// model nothing was spent on is left out, and so is a kind of request that
// spent nothing. A session with no ledger has only the agent's own
// accounting and the children's roll-up, on the session's model.
func (m Model) spendShares() []spendShare {
	if m.wiring.Ledger == nil {
		share := spendShare{model: m.modelName, own: m.mainSpend(), children: m.childSpend()}
		if spent(share.own) {
			share.sources = []meter.Source{meter.SourceAgent}
			share.parts = []meter.Totals{share.own}
		}
		if !spent(share.own) && !spent(share.children) {
			return nil
		}
		return []spendShare{share}
	}
	entries := m.wiring.Ledger.Entries()
	var shares []spendShare
	for _, model := range m.wiring.Ledger.ByModel() {
		if !spent(meter.Totals{In: model.In, Out: model.Out}) {
			continue
		}
		share := spendShare{model: model.Model}
		for _, e := range entries {
			if e.Model != model.Model {
				continue
			}
			share.plan = share.plan || e.Provider == planName
			t := meter.Totals{In: e.In, Out: e.Out, Cached: e.Cached, Cost: e.Cost, Priced: e.Priced, Requests: e.Requests, LongContext: e.LongContext}
			if e.Origin.Source == meter.SourceSubagent {
				share.children = share.children.Plus(t)
				continue
			}
			share.own = share.own.Plus(t)
			if !spent(t) {
				continue
			}
			if i := slices.Index(share.sources, e.Origin.Source); i >= 0 {
				share.parts[i] = share.parts[i].Plus(t)
				continue
			}
			share.sources = append(share.sources, e.Origin.Source)
			share.parts = append(share.parts, t)
		}
		shares = append(shares, share)
	}
	return shares
}

// spent reports whether a roll-up has any tokens in it — the rail's test for
// "this has something to say", as everywhere else on it.
func spent(t meter.Totals) bool { return t.In != 0 || t.Out != 0 }

// spendWord is a kind of request as a SPEND row names it: the session's own
// turns are "main", as the block has always called them, and the machinery
// keeps the ledger's word for it, which is the word /stats uses.
func spendWord(s meter.Source) string {
	if s == meter.SourceAgent {
		return "main"
	}
	return string(s)
}

// shareLabel is one model's share as a row states it: the cost it was billed
// at, or its tokens where nothing priced it. It never falls back to the
// session model's fresh rate the way totalsLabel does, because a share priced
// there is a figure nobody was billed, and the total under the rows — which
// counts only what was priced — would stop being what they add up to.
func shareLabel(t meter.Totals) string {
	switch {
	case !spent(t):
		return ""
	case t.Priced:
		return formatCost(t.Cost)
	}
	return "~" + formatTokenCount(t.In+t.Out) + " tok"
}

// childSpend is what every sub-agent has cost. The session ledger is the
// answer where there is one: it prices each child against the model that
// child ran on, which a fan-out across several models makes the only
// defensible figure. A session with no ledger sums the children's own bills,
// which are priced the same way — each child keeps a ledger of its own — and
// so is a roll-up rather than a token pair.
func (m Model) childSpend() meter.Totals {
	if m.wiring.Ledger != nil {
		return m.wiring.Ledger.SourceTotal(meter.SourceSubagent)
	}
	var t meter.Totals
	if m.wiring.Subagents != nil {
		for _, st := range m.wiring.Subagents.Snapshot() {
			t = t.Plus(st.Spend)
		}
	}
	return t
}

// totalsLabel formats a ledger roll-up: the cost it was priced at, or a token
// count where the pricing table knew none of the models involved. It is the
// label for any spend the session priced as it went, because the roll-up
// carries what each request was actually billed — the cache split included —
// and nothing here has to price it a second time.
func (m Model) totalsLabel(t meter.Totals) string {
	if t.In == 0 && t.Out == 0 {
		return ""
	}
	if t.Priced {
		return formatCost(t.Cost)
	}
	if m.onPlan() {
		// The plan is not billed per token, so the session model's fresh rate
		// would be a figure nobody was charged.
		return "~" + formatTokenCount(t.In+t.Out) + " tok"
	}
	if t.Plan > 0 {
		// The session has left the plan, but what the plan paid is still in
		// the roll-up and is not billed per token: count it, never price it.
		return "~" + formatTokenCount(t.In+t.Out) + " tok"
	}
	return m.freshRateLabel(t.In, t.Out)
}

// inspectorStatus is the /stats-adjacent line describing the split, used by
// /ui to say what the current layout is. It names the rail's width as it
// resolved, not as it was asked for: a number the ladder would not allow at
// this terminal is the whole reason a person reads this line.
func (m Model) inspectorStatus() string {
	if m.twoPane() {
		return fmt.Sprintf("two panes — %d-column transcript + %d-column inspector rail (%s)",
			m.paneWidth(), m.columns().inspector.Dx(), m.railSource())
	}
	return fmt.Sprintf("one pane — %d columns", m.contentWidth())
}

// railSource says where the rail's width came from, in the parenthesis the
// readout ends with: the ladder, the session's own setting, or a setting one
// of the two limits moved. The limits are named apart because they are
// different answers to "why is this not the number I typed" — one of them
// goes away on a wider terminal and the other never does — and a reader who
// typed a number and got a different one is owed which.
func (m Model) railSource() string {
	if m.railCols <= 0 {
		return "auto"
	}
	switch got := m.columns().inspector.Dx(); {
	case got > m.railCols:
		return fmt.Sprintf("set to %d, widened to the narrowest rail there is", m.railCols)
	case got < m.railCols:
		return fmt.Sprintf("set to %d, as wide as this terminal allows", m.railCols)
	}
	return "set"
}

// railCommand handles /ui rail: how many columns the inspector rail takes.
// `auto` hands it back to the width ladder.
func (m *Model) railCommand(parts []string) string {
	if len(parts) == 2 {
		return fmt.Sprintf("layout: %s.\n%s", m.inspectorStatus(), railUsage)
	}
	if len(parts) != 3 {
		return railUsage
	}
	cols, err := components.ParseRailWidth(parts[2])
	if err != nil {
		return failed("ui", err.Error())
	}
	m.railCols = cols
	m.invalidateRenderCache()
	// A rail that changed width is a transcript that changed width, and
	// nothing else on this path resizes the viewport: without this the feed
	// stays wrapped to the old pane until the next terminal resize, which
	// reads as a command that half worked.
	m.syncViewport()
	if decl := m.layout(); decl.Rail.folds(m.contentWidth()) {
		// Nothing on screen changes at this width, so the reply has to carry
		// the whole answer: the setting took, and the rung is why it is not
		// visible.
		return fmt.Sprintf("inspector rail %s — this terminal is too narrow to split, so nothing changes until it is %d columns wide",
			railSetting(cols), decl.Rail.fold+decl.Padding.n*2)
	}
	return fmt.Sprintf("inspector rail %s — %s", railSetting(cols), m.inspectorStatus())
}

// railSetting is the setting in the words the reply leads with.
func railSetting(cols int) string {
	if cols <= 0 {
		return "back on the width ladder"
	}
	return fmt.Sprintf("set to %d columns", cols)
}

// railUsage is the one line /ui rail answers with, on its own and when the
// value is not one it takes.
const railUsage = "usage: /ui rail <auto|columns> — auto widens the rail with the terminal; a number fixes it, held to what the terminal has room for"
