package chat

// The spinner's tick loop (docs/interface/README.md). A running turn
// drives three animations at once — the frame's activity slot (where the turn
// status sits, for an attached child's phase as much as for this session's
// own turn),
// the transcript's live rows, and the inspector rail's agent lanes — and the
// design's rule for them is that there is one tick source and never three.
// Three timers would be three different truths about one turn.
//
// One source has a consequence the old code did not carry: if the single
// chain is ever dropped, every animation freezes at once. It was dropped
// routinely. The `spinner.TickMsg` case answered only while a hard-coded list
// of states held, so a tick that arrived a moment after a turn state changed
// was discarded without returning the command that continues the chain — and
// the chain is the loop. Restarting it was left to each transition to
// remember with `tea.Batch(m.spinner.Tick, …)`, which twelve of them did and
// the three that actually start a turn — the user's own prompt, the tool
// round, and the request after a tool round — did not. The spinner froze on
// the first turn of every session and thawed only when some later transition
// happened to carry a `Tick` with it.
//
// So the loop is stated here as a rule instead of as a habit. spinnerWanted
// is the one predicate for "something on screen is animating"; spinCmd is the
// one place a chain starts; and Update applies the rule after every message,
// so entering a working state resumes the loop whatever route it took there.
// No transition has to remember anything, which is what the second and third
// acceptance criteria ask for.
//
// With motion stilled the one chain is the clock's instead: a tick every ten
// seconds that moves no frame a glyph reads and only lets the elapsed readouts
// be read again. Switching the setting under a running turn swaps the chain's
// kind on the next message rather than leaving two or none.
// See docs/interface/principles.md#motion-can-be-stilled.

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/rfizzle/shhh/internal/subagent"
	"github.com/rfizzle/shhh/internal/ui/components"
)

// spinnerWanted reports whether anything on screen is moving this frame.
//
// The list is the surfaces that read spinFrame or m.spinner, not the states a
// turn passes through: the frame's activity slot while the turn thinks,
// decides, runs a tool or streams; the same slot while an attached child
// works; the model picker's wait on the provider's catalog; and the agent
// lanes of a fan-out, whose clocks and counts keep moving after the parent's
// own turn has gone quiet on a decision. A lane draws no spinner of its own —
// the frame's status is the one thing that animates — but its elapsed field
// is read off the clock at each paint, and the tick is what repaints it.
func (m Model) spinnerWanted() bool {
	switch m.turnState() {
	case stateStreaming, stateRunningCmd, stateClassifying:
		return true
	}
	// Bare /model is querying the provider before it can open the picker
	//; the wait is the only thing on screen.
	if m.state == stateModelList {
		return true
	}
	// The profile drafter's wait, which is the same case: a surface with
	// nothing on it but the label saying what is being waited for.
	if m.personaDrafting() {
		return true
	}
	// Attached, the top rail is scoped to the child, so the child's state is
	// what the rail is animating.
	if m.frameWorking() {
		return true
	}
	// A child still working keeps the lanes' clocks and the rail's agent
	// block current even while the parent waits on an approval.
	if m.childrenRunning() {
		return true
	}
	// A server still connecting: its TOOLS row draws no spinner, but its
	// seconds are read off the clock at each paint, and the paint after its
	// connect ends is the one that turns it.
	if m.mcpStarting() {
		return true
	}
	// A counter still climbing to the figure a round reported. It is the one
	// entry here that outlives the turn it belongs to: the last usage of a
	// round can land as the turn stops for an approval, and the chain has to
	// stay up for the few frames the climb takes. It stops keeping it up on
	// the frame the climb lands (turnstatus.go), which is what keeps an ease
	// from animating an idle session.
	return m.countsEasing()
}

// childrenRunning reports whether any sub-agent is still working. A queued or
// blocked child is not: its lane draws a state, not a spinner. Neither is one
// parked at its round boundary — a fan-out held to the last child has nothing
// moving to animate, and a spinner over it would be the screen claiming
// progress that has been deliberately stopped (hold.go).
func (m Model) childrenRunning() bool {
	if m.wiring.Subagents == nil {
		return false
	}
	for _, st := range m.wiring.Subagents.Snapshot() {
		if st.State == subagent.StateRunning && !st.Held {
			return true
		}
	}
	return false
}

// spinCmd starts the tick chain, or returns nil when one is already running
// or nothing is animating. It is the only place in the package that produces
// a spinner tick: a transition that batched its own would be the second of
// the three timers the one-tick rule rules out.
func (m *Model) spinCmd() tea.Cmd {
	still := !components.MotionAllowed()
	if !m.spinnerWanted() {
		return nil
	}
	// A chain of the other kind is the one a person switched motion under;
	// the new one starts here and the old one answers to no one.
	if m.spinning && m.stilled.on == still {
		return nil
	}
	m.spinning, m.stilled.on = true, still
	if still {
		m.stilled.seq++
		return stillTickCmd(m.stilled.seq)
	}
	return m.spinner.Tick
}

// stillTickMsg is the tick a stilled screen redraws its clocks on: the turn's
// elapsed time, the live card's, the lanes' and the counters that settled. It
// is the only tick scheduled while motion is off, it comes every
// components.StillClockInterval, and nothing is drawn differently by it but
// what the clock reads.
type stillTickMsg struct{ seq int }

// stillChain is what the model keeps about the kind of chain spinning
// reports: on is a chain of stillTickMsg rather than of the spinner's own
// ticks, and seq fences those, so a chain a person turned still off under
// answers to no one.
type stillChain struct {
	on  bool
	seq int
}

func stillTickCmd(seq int) tea.Cmd {
	return tea.Tick(components.StillClockInterval, func(time.Time) tea.Msg { return stillTickMsg{seq: seq} })
}

// stillTick is spinTick for a stilled screen. The frame counter moves because
// the rail's cache is keyed on it and a clock read at the next paint is the
// reason the tick came; no glyph reads it.
func (m Model) stillTick(msg stillTickMsg) (tea.Model, tea.Cmd) {
	if !m.spinning || !m.stilled.on || msg.seq != m.stilled.seq {
		return m, nil
	}
	if components.MotionAllowed() {
		// Motion came back between ticks; Update's tail starts the real chain.
		m.spinning = false
		return m, nil
	}
	m.spinFrame++
	m.easeCounts()
	if m.liveCardTicks() {
		m.streamDirty = true
	}
	if m.streamDirty {
		m.flushStream()
	}
	if !m.spinnerWanted() {
		m.spinning = false
		return m, nil
	}
	return m, stillTickCmd(m.stilled.seq)
}

// animating reports whether the spinner's own chain is in flight, which is
// what a chunk's repaint may ride on. A stilled screen's chain is every ten
// seconds, so a chunk repaints itself.
func (m Model) animating() bool { return m.spinning && !m.stilled.on }

// spinTick advances the one frame every animating surface reads, and answers
// with the command that keeps the chain alive.
//
// Two things it deliberately does not do. It does not advance spinFrame for a
// tick bubbles rejected — a tick from a superseded chain answers with no
// command, and counting it would drift the passive surfaces' frame away from
// m.spinner's by one for the rest of the session. And it does not drop a tick
// it cannot use: when nothing is animating any more it lets the chain end and
// records that it has, so the next working state starts a fresh one instead
// of waiting on a loop that is no longer running.
func (m Model) spinTick(msg tea.Msg) (tea.Model, tea.Cmd) {
	// A tick that outlived the setting: the chain it belongs to was started
	// before motion was turned off, or is not the chain now running. It ends
	// here, and Update's tail starts the kind the setting asks for.
	if !components.MotionAllowed() {
		if !m.stilled.on {
			m.spinning = false
		}
		return m, nil
	}
	if m.stilled.on {
		return m, nil
	}
	var cmd tea.Cmd
	m.spinner, cmd = m.spinner.Update(msg)
	if cmd == nil {
		return m, nil
	}
	m.spinFrame++
	// The counters climb on this frame too — here rather than only in the
	// update's tail so that the frame a climb lands on is the frame the check
	// below can end the chain on (turnstatus.go).
	m.easeCounts()
	// The tick is also what the streaming transcript is repainted on (
	// the streaming render) — the one clock, spent on the one other thing that
	// wants one. The live step's card is on it too: its clock moves with no
	// row landing to repaint it (card.go).
	if m.liveCardTicks() {
		m.streamDirty = true
	}
	if m.streamDirty {
		m.flushStream()
	}
	if !m.spinnerWanted() {
		m.spinning = false
		return m, nil
	}
	return m, cmd
}
