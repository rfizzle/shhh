package chat

// The session summary (
// docs/interface/surfaces.md#the-session-summary).
//
// The inspector rail answers every standing question about a session in
// numbers. It cannot answer the one a reader asks after looking away for five
// minutes — what is this actually doing, and is it still doing what I asked —
// and reconstructing that means scrolling the transcript, which is the work
// the rail exists to remove. So every few tool rounds a cheap model reads a
// small digest of the session and writes the two sentences the rail was
// missing, plus its judgement of whether the run is still on the instruction
// that started it.
//
// Three rules shape the mechanism, and they are the same three the scheduling
// constants below encode:
//
//   - A summary is never the reason a turn is slower. The reading is a
//     background command like the classifier's, nothing waits on it, and a
//     reading still in flight when the next one falls due is simply not
//     asked twice.
//   - A failed reading changes nothing. The last summary stands and the
//     block says it is stale. Blanking a status block because one request
//     timed out is how a reader learns not to trust it.
//   - The block is honest about its age. Every reading carries the round it
//     was taken at, and the heading states it, because a sentence about
//     "now" that is forty rounds old is worse than no sentence.
//
// The verdict is also acted on, in intervene.go: an off-target reading
// interrupts the turn at the next round boundary. Three properties of this
// file are what make that safe, and none of them may be traded away for
// convenience. The target is anchored at turn start rather than re-derived,
// so a run that drifts cannot drag its own yardstick along — the reader is
// the exception, and a steer they type into the turn extends it, because the
// anchor is a rule about the run and not about the person it works for. The
// verdict is a
// closed enum rather than prose, so the policy branches on a value instead of
// on a sentence written by whatever it is judging. And the digest carries no
// tool output — which used to be a cost and privacy nicety and is now a
// prompt-injection boundary: a fetched web page that could reach the digest
// could write the instruction the agent is steered with.
// See docs/capabilities/coding-agent.md#the-verdict-is-a-steering-signal-so-the-digest-is-a-boundary.

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/rfizzle/agentcore/reading"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/rfizzle/agentcore/agent"
	"github.com/rfizzle/shhh/internal/digest"
	"github.com/rfizzle/shhh/internal/observe"
	"github.com/rfizzle/shhh/internal/subagent"
	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/rfizzle/shhh/internal/ui/keys"
)

// The summary is turn-scoped, which is the one scope decision the rest of
// this file follows from. The round counter resets with every turn, so a
// reading stamped "round 24" only means anything inside the turn it was taken
// in; and a new instruction is a new target, so last turn's narrative held on
// screen while the agent works on something else would be the exact stale
// status this block exists to prevent. A finished turn's last reading does
// stand while the session is idle — that is the one you come back to the
// terminal for.
const (
	// summaryActivityRows bounds the recent work in the digest.
	summaryActivityRows = 24
	// summaryAssistantChars bounds the last assistant message in the digest.
	summaryAssistantChars = 600
	// summaryBackoff is how many consecutive failures put the summarizer on
	// a doubled interval. A provider that is refusing should be asked less
	// often, not at the same rate for the rest of the session.
	summaryBackoff = 2
	// summaryHistoryMax bounds the readings a session keeps for the readings
	// screen. A reading is a few sentences and a session takes one every few
	// rounds, so the bound is only ever reached by a session that has run for
	// days; the oldest go first, and the screen says how many went.
	summaryHistoryMax = 200
)

// summaryState is what the session knows about its own summary: the reading
// on screen, when it was taken, and whether another is in flight.
type summaryState struct {
	// writer is the summarizer, and cancel abandons the reading it has out.
	writer *reading.Summarizer
	cancel context.CancelFunc
	// last is the reading being drawn. It survives a failed refresh, which is
	// the whole reason it is kept here rather than rebuilt per frame.
	last *reading.SummaryVerdict
	// schedule is when the next reading is due. It is the agent's own type
	// rather than a pair of fields here because an unattended run schedules
	// against the same bounds, and two copies of one predicate is one place
	// for a rule to be forgotten.
	schedule agent.SummarySchedule
	// interventions are the interruptions delivered this turn, as the rows
	// the next reading is told about them in. They are turn-scoped like the
	// schedule: a steer answered last turn is not evidence about this one.
	interventions []string
	// steers is how many of those were steers still standing — the count the
	// record files this turn's outcome against. It is beside the rows rather
	// than counted off them because a withdrawn steer leaves the rows (the
	// next reading must not be told about a message that left the
	// conversation) and it must leave this too: the second steer of a turn
	// whose first was taken back is the first one anybody read.
	steers int
	// roster is the children as the last reading was asked about them, as
	// rosterSignature words it, and rosterPending marks that the session has
	// since seen them change and has told the schedule so. It is told once per
	// reading: a fan-out whose children end one round apart is one reason for
	// the next reading, not one each.
	roster        string
	rosterPending bool
	// inFlight marks a reading already asked for; a second is never sent.
	inFlight bool
	// wanted marks that the person asked for a reading with /status and it
	// has not landed yet, and asked that the reading on screen is the one
	// they asked for. The quiet rail draws an asked reading while it is
	// current, whatever it says; the next reading the schedule takes clears
	// it (docs/interface/surfaces.md#the-inspector-rail).
	wanted, asked bool
	// runID is the run the in-flight reading belongs to, so a verdict that
	// arrives after the turn was cancelled is discarded rather than drawn.
	runID int
	// gen counts the times the person has extended this turn's target. A
	// reading carries the generation it was asked under, so one already out
	// when they steered is discarded rather than drawn: it judged the work
	// against part of what has been asked.
	gen int
	// failures counts consecutive failed readings, for the backoff.
	failures int
	// tokensIn/tokensOut are what summaries have cost this session. /status
	// names them: a mechanism that spends the user's money in the background
	// should be able to say how much.
	tokensIn, tokensOut int64
	// readings are every reading that has landed this session, quiet ones
	// included, oldest first — the history the readings screen draws
	// (readings.go). They are the session's rather than the turn's, since a
	// history scoped to one turn is the rail again; dropped counts the oldest
	// let go at summaryHistoryMax.
	readings []summaryReading
	dropped  int
}

// startTurn scopes the summary to the turn that is beginning: the reading on
// screen described the last instruction, and the round it was stamped with is
// about to mean something else. What survives is the accounting — spend is
// the session's, and a provider that was failing a moment ago still is.
func (s *summaryState) startTurn() {
	s.last = nil
	s.schedule = agent.SummarySchedule{}
	s.rosterPending = false
	s.interventions = nil
	s.steers = 0
}

// summarySteered retires what the summary had in hand when a person typed
// into the running turn. Their words have just joined the target
// (agent.ExtendTarget), and everything queued or in flight was judged against
// the instruction without them: a verdict about the work before they spoke
// would be delivered as an accusation they have already answered, and a
// reading still out would land as a fresh verdict on a stale question.
//
// The schedule goes back to a turn's start for the reason the round counter
// does — steering resets it, and a schedule anchored ahead of the counter it
// counts in takes no further reading this turn, close included. What survives
// is what a turn start also leaves alone: the reading on screen, which is
// still the last thing anybody knows, and the accounting.
//
// The Agent holds the queued verdict, and retiring it is the loop's half of a
// steer (agent.Agent.Steered); this file holds the reading.
func (m *Model) summarySteered() {
	m.summary.gen++
	m.summary.schedule = agent.SummarySchedule{}
	m.summary.rosterPending = false
	if !m.summary.inFlight {
		return
	}
	m.summary.inFlight = false
	// The reading /status asked for is the one being discarded, so the next
	// reading the schedule takes is nobody's answer to it.
	m.summary.wanted = false
	if m.summary.cancel != nil {
		// A reading whose verdict will be discarded is not worth paying the
		// rest of. It is the generation that discards it, not the
		// cancellation: a cancelled request comes back failed, and a failure
		// the session caused itself must not push the summarizer into its
		// backoff.
		m.summary.cancel()
		m.summary.cancel = nil
	}
}

// noteIntervention records an interruption the boundary has just delivered:
// the next reading is told about it, and falls due sooner for it.
func (s *summaryState) noteIntervention(iv agent.Intervention, round int) {
	s.schedule.Intervened(round)
	s.interventions = append(s.interventions, iv.Row(round))
	if iv.Kind == agent.InterveneSteer {
		s.steers++
		s.markSteered(iv, iv.Row(round))
	}
}

// keepReading adds a landed reading to the session's history, letting the
// oldest go once the history is full.
func (s *summaryState) keepReading(r summaryReading) {
	s.readings = append(s.readings, r)
	if over := len(s.readings) - summaryHistoryMax; over > 0 {
		s.readings = append(s.readings[:0:0], s.readings[over:]...)
		s.dropped += over
	}
}

// markSteered files a delivered steer against the reading that earned it.
// Only an off-target reading earns a steer, so the candidates are those that
// have not steered yet: the newest whose reason the steer carries, or the
// newest of them where none does. It keeps the steer's digest row, which is
// what a withdrawal names it by (dropIntervention).
func (s *summaryState) markSteered(iv agent.Intervention, row string) {
	at := -1
	for i := len(s.readings) - 1; i >= 0; i-- {
		r := s.readings[i]
		if r.steer != "" || r.verdict.State != reading.SummaryOffTarget {
			continue
		}
		if at < 0 {
			at = i
		}
		if iv.Reason != "" && r.verdict.Reason == iv.Reason {
			at = i
			break
		}
	}
	if at >= 0 {
		s.readings[at].steer = row
	}
}

// dropIntervention unsays one of those rows, for an interruption the reader
// has taken back (intervene.go). The message left the conversation, so a
// digest still reporting it would be handing the next reader evidence of a
// round that no longer exists — and asking it to judge the work since a steer
// the model never read.
//
// The schedule is left where the interruption put it. A reading pulled
// forward is a reading taken sooner, which is what the reader wants after
// telling the machinery it was wrong: the sooner answer is the one that says
// whether it still thinks so.
func (s *summaryState) dropIntervention(iv agent.Intervention, row string) {
	if iv.Kind == agent.InterveneSteer {
		if s.steers > 0 {
			s.steers--
		}
		// The reading that earned it keeps its words and says the steer
		// went, which is the one outcome the readings screen most needs.
		// Newest first, and only the one: a round restarts every turn, so an
		// earlier turn's steer can carry the same row, and only a steer of
		// the running turn can be taken back.
		for i := len(s.readings) - 1; i >= 0; i-- {
			if s.readings[i].steer == row {
				s.readings[i].withdrawn = true
				break
			}
		}
	}
	for i, have := range s.interventions {
		if have == row {
			s.interventions = append(s.interventions[:i:i], s.interventions[i+1:]...)
			return
		}
	}
}

// intervened reports whether this turn's machinery interrupted it at all —
// including an interruption the reader has since taken back, which is the
// one outcome the thresholds most need to hear about.
func (m Model) intervened() bool {
	return len(m.summary.interventions) > 0 || m.summary.steers > 0 ||
		m.agent.InterventionWithdrawn()
}

// resetSummary starts the whole mechanism over at a session boundary, where
// startTurn is not enough: the spend is this session's, the backoff describes
// a provider that was failing this session, and a reading still out was asked
// for about a conversation that no longer exists. Its cancel goes with it, so
// the answer is never paid for twice over.
func (m *Model) resetSummary() {
	if m.summary.cancel != nil {
		m.summary.cancel()
		m.summary.cancel = nil
	}
	m.summary = summaryState{writer: m.summary.writer}
}

// summaryDoneMsg carries a finished reading back to the model.
type summaryDoneMsg struct {
	runID   int
	gen     int
	verdict reading.SummaryVerdict
}

// summaryEnabled reports whether readings are taken at all.
func (m Model) summaryEnabled() bool { return m.summary.writer.Enabled() }

// summaryInterval is the round interval in force, doubled while the
// summarizer is failing.
func (m Model) summaryInterval() int {
	n := m.summary.writer.Config().Interval()
	if m.summary.failures >= summaryBackoff {
		n *= 2
	}
	return n
}

// summaryDue reports whether a reading should be taken now. What is left
// here is the session's own half — whether readings are configured at all,
// and whether one is already out — because the rest is the schedule an
// unattended run keeps too (schedule.go).
func (m Model) summaryDue() bool {
	if !m.summaryEnabled() || m.summary.inFlight {
		return false
	}
	return m.summary.schedule.Due(m.agent.Rounds(), m.summaryInterval(), m.summary.writer.Config().Gap())
}

// summaryCmd takes a reading if one is due, and is a no-op otherwise — so
// every call site is one line and none of them has to know the schedule.
func (m *Model) summaryCmd() tea.Cmd {
	m.noteRoster()
	if !m.summaryDue() {
		return nil
	}
	return m.forceSummaryCmd()
}

// noteRoster makes a reading fall due for a child that was spawned or has
// ended since the last one. It is a call on the schedule's own interruption
// bound and not a rule of its own: the reading comes the first-reading span of
// rounds after the change was seen, under the same wall-clock floor as every
// reading, so a fan-out of several children is one reading and a burst of
// endings cannot be a burst of requests. It only ever brings a reading
// sooner, never later, and a turn that has not been read yet is left to its
// first reading, which reads the roster anyway.
// See docs/interface/surfaces.md#the-session-summary.
func (m *Model) noteRoster() {
	if !m.summaryEnabled() || m.summary.rosterPending || m.summary.schedule.LastRound() == 0 {
		return
	}
	if m.rosterSignature() == m.summary.roster {
		return
	}
	m.summary.rosterPending = true
	m.summary.schedule.Intervened(m.agent.Rounds())
}

// rosterSignature is the children as one comparable string: each name and
// whether it is still at work. A state change inside the live states (running
// to blocked and back) is not a change the reading would say anything about.
func (m Model) rosterSignature() string {
	if m.wiring.Subagents == nil {
		return ""
	}
	var sb strings.Builder
	for _, st := range m.wiring.Subagents.Snapshot() {
		sb.WriteString(st.Name)
		if childEnded(st.State) {
			sb.WriteString(":ended;")
		} else {
			sb.WriteString(":live;")
		}
	}
	return sb.String()
}

// childEnded reports whether a child's lifecycle is over.
func childEnded(s subagent.State) bool {
	switch s {
	case subagent.StateDone, subagent.StateFailed, subagent.StateUnreported:
		return true
	}
	return false
}

// summaryCloseCmd is the reading a turn ends on, derived from the model
// before against the model after — the same shape the desktop notification is
// derived with, and for the same reason: a turn ending is a
// transition, not a message any one of the dozen handlers that reach it could
// be trusted to send.
//
// Whether the close is worth a reading — a turn long enough to be worth
// reading, with something in it since the last reading — is the schedule's,
// because an unattended run closes on the same question and a rule added to
// one of them has to reach the other (schedule.go).
func (m *Model) summaryCloseCmd(prev Model) tea.Cmd {
	if !prev.working() || m.working() {
		return nil
	}
	if !m.summary.schedule.CloseDue(m.agent.Rounds()) {
		return nil
	}
	return m.forceSummaryCmd()
}

// forceSummaryCmd takes a reading now, ignoring the interval. The turn's
// close and /status are the callers: both are moments where the reading is
// about to be read rather than glanced at.
func (m *Model) forceSummaryCmd() tea.Cmd {
	if !m.summaryEnabled() || m.summary.inFlight {
		return nil
	}
	m.summary.inFlight = true
	m.summary.roster, m.summary.rosterPending = m.rosterSignature(), false
	m.summary.runID = m.agent.RunID()
	summarizer := m.summary.writer
	runID, gen := m.summary.runID, m.summary.gen
	req := m.summaryRequest()
	// Background, like the classifier's judge: nothing on screen
	// waits for it, and the turn under it is untouched either way.
	ctx, cancel := context.WithCancel(context.Background())
	m.summary.cancel = cancel
	return func() tea.Msg {
		defer cancel()
		return summaryDoneMsg{runID: runID, gen: gen, verdict: summarizer.Summarize(ctx, req)}
	}
}

// finishSummary applies a reading. A failed one keeps what was on screen and
// marks it stale; nothing is ever blanked.
//
// It reports whether the reading landed a transcript row, because a reading
// arrives with no stream behind it owing a repaint and the caller is the only
// thing that will draw one.
func (m *Model) finishSummary(msg summaryDoneMsg) bool {
	if !m.summary.inFlight || msg.runID != m.summary.runID || msg.gen != m.summary.gen {
		// A reading from a run the session has moved past, or one asked
		// before the person extended the target it was judged against. Its
		// cost still counts — it was spent — but its words are about a
		// question nobody is asking any more.
		m.countSummarySpend(msg.verdict)
		return false
	}
	m.summary.inFlight = false
	m.countSummarySpend(msg.verdict)
	m.summary.asked, m.summary.wanted = m.summary.wanted && !msg.verdict.Failed, false
	if msg.verdict.Failed {
		m.summary.failures++
		// The clock still moves on a failure, so a provider that is down is
		// retried on the floor rather than on every round.
		m.summary.schedule.Missed()
		return false
	}
	m.summary.failures = 0
	v := msg.verdict
	m.signal(observe.SignalSummary, observe.SummaryCode(v.State))
	m.summary.last = &v
	m.summary.schedule.Read(v.Round)
	if strings.TrimSpace(v.Text) != "" {
		// Kept whether or not it earns a transcript row: a quiet reading is
		// drawn nowhere once the next replaces it, and the readings screen is
		// where it is read afterwards. A reading with no words is not one,
		// for the reason the rail and the row decline it.
		m.summary.keepReading(summaryReading{verdict: v, target: m.summaryTarget, turn: m.turnCount})
	}
	// A reading that says the run has drifted, or that it has what it needs,
	// is the one thing a summary does besides being read. It only ever queues
	// here; the round boundary delivers it (intervene.go).
	m.considerVerdict(v)
	// The row is decided once the verdict has been weighed, since whether the
	// reading earned an interruption is part of whether it has anything to
	// say. It still lands above the interruption it explains: a queued one is
	// delivered at the next round boundary, never here.
	return m.appendSummaryRow(v)
}

// countSummarySpend records what a reading cost against the summary's own
// running figure, which is what the /summary line quotes.
//
// It does not add to the session totals: the reading was billed at the
// provider gate as it streamed, and adding it here as well would count it
// twice. What the session spent on summaries is the ledger's answer.
func (m *Model) countSummarySpend(v reading.SummaryVerdict) {
	if v.Usage.PromptTokens == 0 && v.Usage.CompletionTokens == 0 {
		return
	}
	m.summary.tokensIn += int64(v.Usage.PromptTokens)
	m.summary.tokensOut += int64(v.Usage.CompletionTokens)
	m.notifyUsage()
}

// summaryRequest assembles the digest. Everything in it is something the
// session already knows and already shows; the only thing being paid for is
// the reading of it.
func (m Model) summaryRequest() reading.SummaryRequest {
	req := reading.SummaryRequest{
		Target:   m.summaryTarget,
		Plan:     m.summaryPlan(),
		Activity: m.summaryActivityAndRoster(),
		Changes:  m.summaryChanges(),
		Alerts:   m.summaryAlerts(),
		// What the session has been over without writing anything, from the
		// detector that is already wrapped around both of its tiers. The
		// rows above are what it searched for; this is what all of it has
		// come to, which is the part a reading otherwise has to infer.
		Sweeps: m.wiring.Repeats.Sweeps(),
		// What the machinery has said to the model this turn, so a reading
		// after a steer judges the work since it rather than revising the
		// verdict that caused it.
		Interventions: m.summary.interventions,
		Round:         m.agent.Rounds(),
		Elapsed:       m.turnElapsed(),
	}
	if m.summary.last != nil {
		req.Previous = m.summary.last.Text
	}
	req.Assistant = m.summaryAssistant()
	return req
}

// summaryPlan is the approved plan's steps with their states, so a reading
// judging "on target" has the declared list in front of it rather than only
// the work.
func (m Model) summaryPlan() []string {
	steps := m.planChecklist()
	if len(steps) == 0 {
		return nil
	}
	out := make([]string, 0, len(steps))
	for _, s := range steps {
		out = append(out, fmt.Sprintf("[%s] %s", summaryStepState(s.State), s.Title))
	}
	return out
}

func summaryStepState(s components.PlanStepState) string {
	switch s {
	case components.PlanStepRunning:
		return "running"
	case components.PlanStepDone:
		return "done"
	case components.PlanStepFailed:
		return "failed"
	}
	return "queued"
}

// summaryActivity is the recent work as rows the observability layer would
// recognise: what was called, what it was pointed at, how it came back.
//
// It carries no tool output and no file contents, which is the digest's whole
// security posture. The summary is a steering signal, so material an outside
// party can write — a fetched page, a dependency's README, a test's stdout —
// must not be able to reach the thing that steers. The row is a tool name, an
// argument, and an outcome word from a closed set; the result text is read
// only to choose between those words and never travels.
func (m Model) summaryActivity() []string {
	var rows []string
	for _, e := range m.transcript {
		if !isActivityEntry(e) {
			continue
		}
		switch e.kind {
		case entryCommand:
			rows = append(rows, reading.SummaryActivity(
				"command", firstLine(e.text), components.OutcomeExit(e.exitCode)))
		default:
			rows = append(rows, reading.SummaryActivity(
				e.toolName, digest.Arg(e.toolName, e.toolArgs), rowOutcome(e)))
		}
	}
	if len(rows) > summaryActivityRows {
		rows = rows[len(rows)-summaryActivityRows:]
	}
	return rows
}

// summaryRosterChildren bounds the children the digest lists by name; the
// tally line counts them all.
const summaryRosterChildren = 8

// summaryRoster is the session's sub-agents as the digest names them: one
// tally and a row per child, in spawn order. Each row is the name, the role,
// the supervisor's state word and the count of tools it has called, and
// nothing a child read, wrote, reported or was told. The summariser's own
// digest has no field for children, so the rows ride the activity grid
// (an agent is something the session called, and "agent · name · state" is
// the same shape as "tool · target · outcome"), which also keeps them to words
// the supervisor chose from a closed set.
// See docs/capabilities/coding-agent.md#the-verdict-is-a-steering-signal-so-the-digest-is-a-boundary.
func (m Model) summaryRoster() []string {
	if m.wiring.Subagents == nil {
		return nil
	}
	snapshot := m.wiring.Subagents.Snapshot()
	if len(snapshot) == 0 {
		return nil
	}
	counts := map[subagent.State]int{}
	var order []subagent.State
	for _, st := range snapshot {
		if counts[st.State] == 0 {
			order = append(order, st.State)
		}
		counts[st.State]++
	}
	slices.Sort(order)
	var states []string
	for _, s := range order {
		states = append(states, fmt.Sprintf("%d %s", counts[s], s))
	}
	rows := []string{reading.SummaryActivity("agents", fmt.Sprintf("%d spawned", len(snapshot)), strings.Join(states, " · "))}
	for i, st := range snapshot {
		if i == summaryRosterChildren {
			break
		}
		rows = append(rows, reading.SummaryActivity("agent",
			fmt.Sprintf("%s (%s)", st.Name, st.Role),
			fmt.Sprintf("%s · %s", st.State, plural(st.ToolCalls, "tool"))))
	}
	return rows
}

// summaryActivityAndRoster is the digest's activity grid with the roster at
// its end, where the summariser's own bound on the grid cannot take it off:
// the recent work gives up the rows the roster needs.
func (m Model) summaryActivityAndRoster() []string {
	activity, roster := m.summaryActivity(), m.summaryRoster()
	if room := summaryActivityRows - len(roster); len(activity) > room {
		activity = activity[len(activity)-max(room, 0):]
	}
	return append(activity, roster...)
}

// rowOutcome is the digest's word for how a call came back, read off the
// result — except on a row the window trim has taken the body of, where what
// the row said before it went is the only record left (context.go). The
// placeholder is not an error message, so a failed call read back out of it
// would report to the summariser as a clean one, and the steering it drives
// would be steering about a turn that did not happen.
func rowOutcome(e entry) string {
	if e.elided != nil {
		if e.elided.state == components.ActivityFailed {
			return digest.OutcomeError
		}
		return digest.OutcomeOK
	}
	return digest.Outcome(e.toolResult)
}

// summaryAssistant is the last thing the agent said in its own words. It is
// the one piece of free text in the digest, and the most useful part of it:
// what the agent believes it is doing is most of what a status line is.
func (m Model) summaryAssistant() string {
	for i := len(m.transcript) - 1; i >= 0; i-- {
		if m.transcript[i].kind != entryAssistant {
			continue
		}
		if text := strings.TrimSpace(m.transcript[i].text); text != "" {
			return truncateRunes(text, summaryAssistantChars)
		}
	}
	// Mid-round the current reply has not landed in the transcript yet, so
	// the words on screen are the freshest thing there is.
	return truncateRunes(strings.TrimSpace(m.streaming), summaryAssistantChars)
}

// summaryChanges is the session's changeset in words, so the reading can talk
// about what has been done without being told to count it. The wording is the
// digest's own (sidejobs.SummaryChanges), which is what keeps a session's
// changeset and an unattended run's the same evidence.
func (m Model) summaryChanges() string {
	return reading.SummaryChanges(m.changes.Totals())
}

// summaryAlerts is the standing bad news the rail already keeps on screen.
// Only the live ones: an alert the suite has since answered is history the
// rail does not draw, and a reading that told the model the workspace was
// still broken would be describing a session that has moved on (resolved.go).
func (m Model) summaryAlerts() []string {
	alerts := m.inspectorAlerts().Live()
	if len(alerts) == 0 {
		return nil
	}
	out := make([]string, 0, len(alerts))
	for _, a := range alerts {
		// A flaky check is the rail's to show and not the reading's to
		// state: the result already told the model the check flaked, and
		// how often (docs/capabilities/testing.md#a-flake-is-counted-where-it-happened).
		if a.Flaky {
			continue
		}
		out = append(out, strings.TrimSpace(a.Label+" — "+a.Note))
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// inspectorSummary is the rail's SUMMARY block, or nil when no reading has
// landed yet — a block with nothing to say is omitted, not drawn empty.
func (m Model) inspectorSummary() *components.InspectorSummary {
	v := m.summary.last
	if v == nil || !m.summaryEnabled() {
		return nil
	}
	return &components.InspectorSummary{
		Text:   v.Text,
		State:  summaryTone(v.State),
		Reason: v.Reason,
		Round:  v.Round,
		Stale:  m.summaryStale(),
		Age:    max(m.agent.Rounds()-v.Round, 0),
		Asked:  m.summary.asked,
	}
}

// summaryStale reports whether the session has outrun its own summary: a
// whole extra interval of rounds has passed and no reading has replaced it.
// A refresh merely in flight is not stale — that is the ordinary state of the
// block for a second or two, and a heading that flickered every interval
// would be noise, not news.
func (m Model) summaryStale() bool {
	if m.summary.last == nil {
		return false
	}
	return m.agent.Rounds()-m.summary.schedule.LastRound() > 2*m.summaryInterval()
}

// summaryTone maps the session's verdict onto the rail's own vocabulary.
func summaryTone(s reading.SummaryState) components.SummaryTone {
	switch s {
	case reading.SummaryOnTarget:
		return components.SummaryOnTarget
	case reading.SummaryOffTarget:
		return components.SummaryOffTarget
	case reading.SummarySufficient:
		return components.SummarySufficient
	}
	return components.SummaryUnclear
}

// statusCommand is `/status`: the SUMMARY block in words, for the terminals
// that have no rail to draw it in.
//
// Below 130 columns the rail is dropped, and what stands in for it is one
// row of the reading's verdict (statusrow.go) — the sentence behind that
// verdict, what it was read against and what the readings have cost are all
// still the rail's, and on a narrow terminal they have to be asked for. This
// is the same answer the rail's rules gives for PLAN — nothing is lost, it
// just has to be asked for — and asking is itself a reason to have a current
// reading, so the command forces one where the row can only display the last.
// It says which tool sources the session has for the same reason: the block
// naming them is the rail's too.
func (m *Model) statusCommand() (string, tea.Cmd) {
	text, cmd := m.summaryStatus()
	if sources := m.toolSourceStatus(); sources != "" {
		text += "\n\n" + sources
	}
	// What the session's commands run under, for the same reason: a
	// terminal with no room for the rail has no room for the card's chip
	// either, and the answer is the same one (containment.go).
	if contained := m.containmentStatus(); contained != "" {
		text += "\n\n" + contained
	}
	// And the tools the checkout declared that the contained PATH lacks,
	// which is what the start screen said and a reader who typed past it
	// still needs (toolchain.go).
	if tools := m.toolchainStatus(); tools != "" {
		text += "\n\n" + tools
	}
	// And the person's own commands at the session's seams, for the same
	// reason again: a hook is a thing this session does that the one beside
	// it does not (hooks.go).
	if hooks := m.hooksStatus(); hooks != "" {
		text += "\n\n" + hooks
	}
	// And when this session starts sub-agents: the policy is the model's
	// side of that decision, and a session that never spawns reads the same
	// as one told not to unless something says which it is
	// (docs/capabilities/subagents.md#spawning-is-a-decision).
	if m.defaults.Delegation != "" {
		text += "\n\nDelegation\n" + m.defaults.Delegation
	}
	// And the keys the checkout's settings file named that were not read,
	// before what the checkout was not allowed to put here: the file is in
	// force and these are the lines of it that are not (trust.go).
	if settings := m.settingsStatus(); settings != "" {
		text += "\n\n" + settings
	}
	// And what the checkout was not allowed to put here, for the same
	// reason: a session is not only what it has, it is also what it is
	// missing and why (trust.go).
	if withheld := m.trustStatus(); withheld != "" {
		text += "\n\n" + withheld
	}
	return text, cmd
}

// toolSourceStatus is the rail's TOOLS block in words: one line per source
// with the same state word the block draws, and nothing at all when the
// session has no external source to have lost.
func (m Model) toolSourceStatus() string {
	if len(m.mcpSources()) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("Tools\n")
	if n := m.builtinToolCount(); n > 0 {
		fmt.Fprintf(&sb, "built-in — %s · %s\n",
			components.ToolSourceWord(components.ToolSourceUp), plural(n, "tool"))
	}
	for _, s := range m.mcpSources() {
		line := s.Name + " — " + components.ToolSourceWord(s.State)
		if s.Note != "" {
			line += " · " + s.Note
		}
		sb.WriteString(line + "\n")
	}
	return strings.TrimRight(sb.String(), "\n")
}

// summaryStatus is the reading half of `/status`, and the half that forces a
// fresh one.
func (m *Model) summaryStatus() (string, tea.Cmd) {
	if !m.summaryEnabled() {
		if m.summary.writer.Config().Disabled {
			return "the session summary is off (summary.disabled). Turn it back on in ~/.config/shhh/config.toml", nil
		}
		return "the session summary is not configured — no model resolved for it", nil
	}
	cmd := m.forceSummaryCmd()
	// The reading this forces, or the one already out, is the one asked for.
	m.summary.wanted = m.summary.inFlight
	v := m.summary.last
	if v == nil {
		if cmd != nil {
			return "reading the session now — the summary lands in a moment", cmd
		}
		return "a reading is already in flight; the summary lands in a moment", nil
	}

	var sb strings.Builder
	sb.WriteString(v.Text + "\n")
	fmt.Fprintf(&sb, "%s · read at round %d", v.State, v.Round)
	if behind := m.agent.Rounds() - v.Round; behind > 0 {
		sb.WriteString(" (" + reading.SummaryElapsed(behind) + ")")
	}
	sb.WriteString("\n")
	if v.Reason != "" {
		sb.WriteString(v.Reason + "\n")
	}
	if m.summaryTarget != "" {
		sb.WriteString("Read against: " + truncateRunes(agent.TargetLine(m.summaryTarget), 120) + "\n")
	}
	model := v.Model
	if model == "" {
		model = m.modelName
	}
	fmt.Fprintf(&sb, "%s · every %d rounds · %s so far",
		model, m.summaryInterval(), m.freshRateLabel(m.summary.tokensIn, m.summary.tokensOut))
	if m.summary.writer.Config().Model == "" {
		sb.WriteString("\nSet summary.model in config to read these on a faster model than the session's.")
	}
	return sb.String(), cmd
}

// truncateRunes bounds a string on a rune boundary, marking what it took.
func truncateRunes(s string, limit int) string {
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return strings.TrimRight(string(runes[:limit]), " ") + "…"
}

// The summary row (docs/interface/surfaces.md#the-session-summary).
//
// The rail draws the latest reading bounded to three lines, which is right
// for a rail — it is 46 columns of standing status and a block that grew
// would push the counts under it off the screen. But a reading that runs past
// three lines is then a sentence nobody can finish, and the reading before it
// is gone entirely: the rail holds one, and only the current one.
//
// So a landed reading with something to say also lands in the transcript; a
// quiet one the rail already draws whole does not (quietReading, below). It
// is in one place: the body of the card it read, where the round said
// nothing about its calls (card.go), and otherwise a row of its own — the
// sentence whole, dimmer and italic, its verdict on the right. Opened, the
// row adds the reason behind a departure and the instruction it was judged
// against — the last of which the rail never had room for at all and only
// `/status` could answer.
//
// It is a row rather than a block for the reason everything else is: one
// grid. And it is every such reading rather than the last one because the
// readings in order are the run's own account of itself — what it thought it
// was doing at round 6 and again at round 24 is a thing the transcript can
// now be scrolled for, which is exactly the reconstruction the rail exists to
// remove and could only ever do for the present moment.

// summaryReading is what an entrySummary row holds: the verdict as it landed
// and the target it was judged against.
//
// The target is copied rather than read back off the model at render time
// because it moves: the next instruction replaces it and a steer typed into
// this turn extends it, and a row that then claimed to have been read against
// words that did not exist yet would be the one lie this row can tell.
type summaryReading struct {
	verdict reading.SummaryVerdict
	target  string
	// turn, steer and withdrawn are the readings screen's and the row never
	// reads them: the turn the reading was taken in, the digest row of the
	// steer it earned ("" for none), and whether that steer was taken back —
	// the same two facts recordIntervened files a turn's outcome from.
	turn      int64
	steer     string
	withdrawn bool
}

// summaryVerb is the row's verb, closed like every other
// (docs/interface/principles.md#closed-vocabularies).
const summaryVerb = "summary"

// summaryReasonIndent is how far a departure's reason sits under the verdict
// it qualifies.
const summaryReasonIndent = 2

// summaryReadAgainstChars bounds the instruction quoted in an opened row. It
// is `/status`'s bound, for the same reason: the row states what the reading
// was judged against, and a whole pasted brief restated under every reading
// would bury the reading.
const summaryReadAgainstChars = 120

// appendSummaryRow puts a landed reading in the transcript when it has
// something to say there. It reports whether it did, because the caller is
// the only thing that will repaint the transcript for it — a reading arrives
// out of band, with no stream behind it owing a frame.
func (m *Model) appendSummaryRow(v reading.SummaryVerdict) bool {
	if strings.TrimSpace(v.Text) == "" {
		// A reading with no words is not a reading. The rail declines to
		// draw one for the same reason, and a row counting zero lines would
		// be a fold over nothing.
		return false
	}
	if quietReading(v) {
		return false
	}
	m.appendEntry(entry{kind: entrySummary, reading: &summaryReading{verdict: v, target: m.summaryTarget}})
	return true
}

// quietReading reports whether a reading is already said in full everywhere
// it is drawn, and so earns no transcript row. It is quiet when its verdict
// is on target or unclear — the two agent.ConsiderVerdict never queues an
// interruption for, so there is no steer below it for a row to explain — and
// the rail's SUMMARY block draws its words whole. Anything else keeps the
// row, which stays the one place a long reading is read whole and the record
// of what an interruption was earned by. Below the rail's threshold the
// verdict is on the status row and the text on /status, so a quiet reading
// is not lost there either. This is drawing, not recording: the record files
// every reading in finishSummary whether it rows or not
// (docs/interface/surfaces.md#the-session-summary).
func quietReading(v reading.SummaryVerdict) bool {
	switch v.State {
	case reading.SummaryOnTarget, reading.SummaryUncertain:
	default:
		return false
	}
	return railDrawsWhole(v.Text)
}

// railDrawsWhole reports whether the rail's SUMMARY block draws text without
// clipping it, asked of the block itself so its bound is read where it is
// decided rather than copied here. It is asked at the narrowest rail there is,
// so the answer holds at every width the rail can be drawn at: a reading the
// transcript declined cannot be clipped by a later resize.
func railDrawsWhole(text string) bool {
	rail := components.InspectorRail{Summary: &components.InspectorSummary{Text: text}}
	lines := rail.Lines(components.InspectorWidth, 0)
	// The heading first and the verdict's row last; between them, the
	// reading as the rail wrapped it.
	if len(lines) < 3 {
		return false
	}
	var drawn []string
	for _, line := range lines[1 : len(lines)-1] {
		drawn = append(drawn, strings.Fields(ansi.Strip(line))...)
	}
	return slices.Equal(drawn, strings.Fields(text))
}

// summaryRowFor builds a reading as an activity row at the width it will be
// drawn at, so the body re-wraps on a resize like every other entry. The
// readings screen draws its preview from it; the transcript draws a reading
// as summaryLineFor's row.
func (m Model) summaryRowFor(e entry, width int) components.ActivityRow {
	r := e.reading
	tone := summaryTone(r.verdict.State)
	lines := m.summaryBodyLines(r, width)
	row := components.ActivityRow{
		Kind:    components.ActivitySummary,
		Verb:    summaryVerb,
		Target:  fmt.Sprintf("round %d", r.verdict.Round),
		Outcome: components.SummaryGlyph(tone) + " " + components.SummaryWord(tone),
		Counts:  lineCounts(len(m.summaryTextLines(r.verdict.Text, width))),
	}
	// Closed, the row carries no offer: its count says what the fold holds,
	// the way a tool row's does, and enter belongs to the draft until reading
	// mode takes the keyboard
	// (docs/interface/principles.md#a-key-is-inert-until-its-surface-holds-the-keyboard).
	if e.expanded {
		row.Expanded = true
		// Unbounded, unlike a tool result's body: a reading is a few
		// sentences by construction, and a fold over a fold would be this
		// row hiding the thing it exists to show.
		row.Detail = lines
	}
	return row
}

// summaryLineFor is a reading's row in the transcript: the sentence whole,
// dimmer and italic, its verdict on the right in its colour. Only a reading
// that cannot tell offers a key — it is the one that asks the reader to step
// in, and reading mode is the way in — and only where that chord is live
// (docs/interface/principles.md#a-key-is-inert-until-its-surface-holds-the-keyboard).
// Opened, it adds what the verdict was argued from and read against.
// See docs/interface/departures.md#a-readings-row-opens-to-its-argument.
func (m Model) summaryLineFor(e entry, width int) components.SummaryLine {
	r := e.reading
	line := components.SummaryLine{Text: r.verdict.Text, Tone: summaryTone(r.verdict.State)}
	if line.Tone == components.SummaryUnclear && m.inputLive() && m.state != stateFocus {
		line.Offer = components.KeyOffer{Key: keys.Bracket(keys.Draft.Reading), Label: keys.Words(keys.Draft.Reading)}
	}
	if e.expanded {
		inner := max(width-components.CardBodyIndent, 1)
		if reason := strings.TrimSpace(r.verdict.Reason); reason != "" {
			line.Detail = append(line.Detail, strings.Split(m.wordWrap(reason, inner), "\n")...)
		}
		if target := strings.TrimSpace(r.target); target != "" {
			quoted := truncateRunes(agent.TargetLine(target), summaryReadAgainstChars)
			line.Detail = append(line.Detail, strings.Split(m.wordWrap("read against: "+quoted, inner), "\n")...)
		}
	}
	return line
}

// summaryTextLines is the reading wrapped to the detail body's width. It is
// what the closed row counts, so the number on it is the number of lines
// opening it costs — the verdict and the instruction under them are the row's
// own furniture and are not counted, the way a diff's header is not a hunk.
func (m Model) summaryTextLines(text string, width int) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	return strings.Split(m.wordWrap(text, max(width-components.GridDetailIndent, 1)), "\n")
}

// summaryBodyLines is the opened row: the reading, its verdict, the reason
// behind a departure, and the instruction the verdict was reached against.
//
// The verdict is repeated here in the rail's own glyph and words even though
// the folded row already carries it, because the folded row's copy is in the
// outcome column at the far right and this one sits under the sentence it
// judges. Prose is wrapped rather than clipped: a detail body clips, which is
// right for a log line and wrong for a sentence (think.go).
func (m Model) summaryBodyLines(r *summaryReading, width int) []string {
	inner := max(width-components.GridDetailIndent, 1)
	lines := m.summaryTextLines(r.verdict.Text, width)
	tone := summaryTone(r.verdict.State)
	lines = append(lines, components.SummaryGlyph(tone)+" "+components.SummaryWord(tone))
	if reason := strings.TrimSpace(r.verdict.Reason); reason != "" {
		// One indent further in, under the verdict it qualifies — the same
		// place the rail puts it, and the same place an alert's note sits
		// under its alert. Without it the reason reads as a second paragraph
		// of the reading rather than as the argument for the verdict.
		for _, line := range strings.Split(m.wordWrap(reason, max(inner-summaryReasonIndent, 1)), "\n") {
			lines = append(lines, strings.Repeat(" ", summaryReasonIndent)+line)
		}
	}
	if target := strings.TrimSpace(r.target); target != "" {
		quoted := truncateRunes(agent.TargetLine(target), summaryReadAgainstChars)
		lines = append(lines, strings.Split(m.wordWrap("read against: "+quoted, inner), "\n")...)
	}
	return lines
}
