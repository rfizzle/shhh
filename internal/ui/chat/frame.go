package chat

// Command-center prompt surface (
// docs/interface/surfaces.md#the-input-frame). The input sits in a
// rounded-corner frame whose borders carry information: the top rail shows
// the live activity state and, attached, the session identity beside it, the
// vitals rail re-homes the cockpit segments, and the bottom rail carries
// contextual key hints. A notice rail above the frame appears only while
// there is something to say, a status row under it stands in for the
// inspector rail the narrow layouts drop, and a staged rail under that while
// an attachment is waiting to ride.
// Takeover surfaces (approval cards, pickers, the agent list, routed child asks,
// focus/diff hints) replace the framed input wholesale and keep the divider +
// status-bar stack, so their geometry is unchanged.

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/ultraviolet/layout"
	"github.com/charmbracelet/x/ansi"
	"github.com/rfizzle/agentcore/agent"
	"github.com/rfizzle/shhh/internal/subagent"
	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/rfizzle/shhh/internal/ui/keys"
)

// Layout thresholds in content columns (guidelines/layout-breakpoints).
//
// The breakpoints the design states are the terminal's columns — an artboard
// is drawn at 130ch with the surface's own inset inside it — and everything
// on this surface is measured in content columns, which is the terminal less
// horizontalPadding on each side. So each rung is written as the terminal
// width the guideline names, less that inset: the number a reader can check
// against the guideline stays on the page, and what it is compared against
// stays the one datum the rest of the file uses
// (docs/interface/surfaces.md#the-input-frame).
const (
	// frameWideWidth is the 110-column terminal: the vitals get a rail of
	// their own inside the box and the bottom rail carries the key hints.
	frameWideWidth = 110 - horizontalPadding*2
	// frameCompactWidth is the 70-column terminal: the vitals fold into the
	// box's bottom border and the hints go.
	frameCompactWidth = 70 - horizontalPadding*2
	// minFrameWidth is the 12-column terminal, below which there is no frame
	// at all: the prompt surface degrades to plain rows (divider + status bar
	// + the bare prompt, paint.go). Twelve is the guideline's own line and
	// the last width the box is drawn at, cramped as it is there. What the
	// guideline is protecting is the prompt rather than the box — it is the
	// glyph, not the border, that says where you type — so the layout under
	// this rung keeps the glyph, and no terminal of any width shows a draft
	// with nothing in front of it.
	minFrameWidth = 12 - horizontalPadding*2
	// frameRailEnd is a rail's fixed end: the corner and the dash beside it.
	// It is the one part of a border row that never gives ground, which is
	// why it is a Len and the labels between the two ends are not.
	frameRailEnd = 2
)

type frameLayout int

const (
	framePlain frameLayout = iota
	frameNarrow
	frameCompact
	frameWide
)

func frameLayoutFor(width int) frameLayout {
	switch {
	case width < minFrameWidth:
		return framePlain
	case width < frameCompactWidth:
		return frameNarrow
	case width < frameWideWidth:
		return frameCompact
	default:
		return frameWide
	}
}

func (m Model) frameLayout() frameLayout {
	if m.framed == nil {
		return frameLayoutFor(m.contentWidth())
	}
	if m.framed.mode == nil {
		mode := frameLayoutFor(m.contentWidth())
		m.framed.mode = &mode
	}
	return *m.framed.mode
}

// footRail reports whether the frame has the two rails of its own under the
// draft: the vitals on one and the foot row of keys on the other. Every
// framed width has them at the root session, so a row of keys is never
// missing at sixty or eighty columns; an attached child's frame below the wide
// layout keeps the single closing rail, which carries the child's vitals with
// the way back on the top rail beside them
// (docs/interface/surfaces.md#the-input-frame).
func (m Model) footRail() bool {
	switch m.frameLayout() {
	case framePlain:
		return false
	case frameWide:
		return true
	}
	return m.attachedTo == ""
}

// frameShowing reports whether the framed input is the current bottom panel.
func (m Model) frameShowing() bool {
	if m.agentList != nil {
		return false
	}
	if m.decisionRides() {
		// The card rides above the frame rather than replacing it
		// (interrupt.go). Ungated the draft still holds the keyboard, so the
		// frame is still on screen, still accented and still being typed
		// into; on the one-answer question the frame stays for what it says
		// rather than for what it takes — the mode, the pressure and the
		// spend are the reading the answer is given against, and they are on
		// its vitals rail.
		return m.frameLayout() != framePlain
	}
	if m.activeChildAsk() != nil {
		return false
	}
	switch m.state {
	case stateInput, stateStreaming, stateRunningCmd, stateClassifying:
		return m.frameLayout() != framePlain
	}
	return false
}

// framePreRails are the rows the surface draws above the box, in the order
// they stand in: whatever the session is saying, the status row that stands
// in for a dropped inspector rail, what is queued for the turn, and what is
// staged to ride out with the next message. Each is empty when it has nothing
// to say and takes no row. The order is the rails' scopes, narrowing towards
// the box: the notices are the session talking, the status row is what the
// session amounts to, the queue is what the reader already wrote, and the
// staged rail belongs to the sentence being typed.
func (m Model) framePreRails() []string {
	if m.framed == nil {
		return m.resolveFramePreRails()
	}
	if m.framed.rails == nil {
		rails := m.resolveFramePreRails()
		m.framed.rails = &rails
	}
	return *m.framed.rails
}

// resolveFramePreRails renders the three rails. The row budget counts them
// and the draw prints them, so a frame renders them once.
func (m Model) resolveFramePreRails() []string {
	rails := []string{m.noticeLine(), m.statusRow()}
	rails = append(rails, m.queueRail()...)
	return append(rails, m.stagedRail())
}

// frameExtraHeight is what the frame adds beyond the standard chrome rows:
// the rails above the box and, in the wide layout, the
// dedicated vitals rail. The frame's top and bottom borders take the rows the
// bottom divider and status bar otherwise use, so the compact and narrow
// layouts add nothing.
func (m Model) frameExtraHeight() int {
	if !m.frameShowing() {
		return 0
	}
	extra := m.interruptHeight()
	for _, rail := range m.framePreRails() {
		if rail != "" {
			extra++
		}
	}
	if m.footRail() {
		extra++
	}
	return extra
}

// frameWorking reports whether the focused agent is actively working — the
// top rail's phase and the steering gutter glyph key off it.
func (m Model) frameWorking() bool {
	if m.attachedTo != "" {
		if m.wiring.Subagents == nil {
			return false
		}
		st, ok := m.wiring.Subagents.Get(m.attachedTo)
		// A held child is still `running` as far as its lifecycle goes — it
		// keeps its slot and its worktree — but it holds no stream, which is
		// the only thing this answer is used for: whether the frame states a
		// phase at all, and whether the suspend chord is refused (hold.go).
		return ok && st.State == subagent.StateRunning && !st.Held
	}
	switch m.turnState() {
	case stateStreaming, stateRunningCmd, stateClassifying:
		return true
	}
	return false
}

// frameAccentStyle is the frame's border: chrome, the tone every rule on the
// surface is drawn in, whatever the mode and whether or not a child is
// attached. The mode is carried by the mode segment on the vitals rail, word
// and glyph, which also spins `checking` while the classifier decides; a
// border in the accent would share its tone with a card's and stop that
// border saying "weigh this".
// See docs/interface/departures.md#the-frames-border-is-chrome-and-the-mode-segment-carries-the-mode.
func (m Model) frameAccentStyle() lipgloss.Style {
	return sty.Frame.Border
}

// frameIdentity is the top rail's far side: the attached breadcrumb, or
// nothing at all in the root session.
//
// The rail used to open with the title on every frame of every session,
// which named the surface a second time — the header above the transcript
// already does — and spent the width the turn's live account of itself
// (turnstatus.go) reads best across. Attached, the rail is the one place
// that says which session the keyboard is in, so the identity stays.
// It is drawn in the palette's own greys rather than left bare. An unstyled
// label inherits whatever foreground the terminal happens to be set to, which
// is the one colour on this surface the palette never issued: the path leads
// in Status and the sessions along it wear Info, the token every sub-agent
// wears wherever one is named (docs/interface/README.md).
//
// nearest keeps only the two segments closest to the keyboard and elides what
// is above them, which is what a rail with no room for the whole path draws
// (attach.go, nearestBreadcrumb).
func (m Model) frameIdentity(nearest bool) string {
	if m.attachedTo == "" {
		return ""
	}
	title := m.wiring.Title
	if title == "" {
		title = defaultTitle
	}
	path := m.breadcrumb()
	if nearest {
		path = m.nearestBreadcrumb()
	}
	// The path first and what the session is called after it: the breadcrumb
	// answers which session the keyboard is in, which is why the rail carries
	// an identity at all, and the title is the same word the header above the
	// transcript is already showing.
	return m.styledBreadcrumb(path) + sty.Frame.Identity.Render(" · "+title)
}

// styledBreadcrumb is a path in those two tones: the orchestrator the path
// starts at in Status — and the … that stands in for it where the path was
// elided, which is the same segment — and every child along it, its arrow
// with it so the pair reads as one step, in Info.
func (m Model) styledBreadcrumb(path string) string {
	parts := strings.Split(path, " · ")
	out := sty.Frame.Identity.Render(parts[0])
	for _, child := range parts[1:] {
		out += sty.Frame.IdentityChild.Render(" · " + child)
	}
	return out
}

// frameActivity is the top rail's near side, the corner over the prompt
// glyph: the running turn's status line while the turn works, the summary it
// resolved into once it is done, `⏸ N waiting` while decisions are queued
// and ungated, and dim `idle` when there is nothing to report. width is the
// room the slot has; a slot too small for even the phase says nothing rather
// than clipping the identity beside it.
func (m Model) frameActivity(width int) string {
	if width <= 0 {
		return ""
	}
	// A turn paused on a decision is not working, and what the rail should
	// say is how many answers it is waiting for.
	if n := m.waitingCount(); n > 0 {
		return sty.Frame.WaitingChip.Render(components.Clip(fmt.Sprintf("⏸ %d waiting", n), width))
	}
	// A turn asked to hold, and a turn parked at the boundary, are the next
	// thing the slot says: a phase would be the wrong answer to both, since
	// the first is still in one and the second is in none (hold.go).
	if chip := m.holdChip(); chip != "" {
		return sty.Frame.WaitingChip.Render(components.Clip(chip, width))
	}
	// Attached, the frame is scoped to the child, and the slot says what the
	// child is doing in the same closed vocabulary a turn of this session's
	// own is reported in. It used to say `WORKING`, which is the one word the
	// vocabulary rules out: it is true of every moment of every turn, so it
	// answers nothing, and it is upper case where a phase is a word the
	// product is saying rather than a heading over a block.
	//
	// No elapsed rides beside it. The number the artboard draws there is how
	// long the turn has been running, and what the supervisor reports of a
	// child is how long the child has been alive — a different span, and
	// putting it under the same label would be answering a question with a
	// figure from another one. A stat that cannot be reported is left out
	// (docs/interface/principles.md#a-stat-that-cannot-be-reported-is-left-out).
	//
	// The call is not named here either, for the reason the session's own
	// line does not name one: the child's pending call is already a row in
	// the transcript the attach view is showing (turnstatus.go).
	if m.attachedTo != "" {
		if m.frameWorking() {
			return components.TurnStatus{Frame: m.spinFrame, Phase: m.attachedReading().phase}.View(width)
		}
		return m.attachedRestLabel(width)
	}
	// A session that has just been rewound says where it stands, and says it
	// ahead of the last turn's summary: after a rewind that summary is about
	// a turn that has left the window, or about the rewind itself, and
	// neither answers the question the reader has just created — where am I
	// now. It holds until the next turn is sent, which makes the default
	// reading true again (docs/interface/surfaces.md#the-rewind).
	if m.rewoundTo != nil {
		at := "at the start"
		if *m.rewoundTo > 0 {
			at = fmt.Sprintf("at turn %d", *m.rewoundTo)
		}
		return sty.Frame.Idle.Render(components.Clip(at, width))
	}
	if s, ok := m.turnStatus(); ok {
		if line := s.View(width); line != "" {
			return line
		}
	}
	return sty.Frame.Idle.Render(components.Clip("idle", width))
}

// attachedRestLabel is the slot over a child that is not running: the child's
// own state, in the word the state table gives it and the vitals rail beside
// the frame draws, and `idle` only for the child it names, one whose turn was
// cancelled and waits to be steered. A parked child says `held`, which is
// the word its row on the rail's map says.
//
// While the session works elsewhere the label adds a count and never another
// agent's phase: what is counted is the parent's own turn and every other
// child that is running or blocked and not parked, the children the rail's
// AGENTS tally counts as working. A call or a process in flight is part of the
// turn that made it, so it is inside those counts already
// (docs/interface/surfaces.md#the-input-frame).
func (m Model) attachedRestLabel(width int) string {
	var st subagent.Status
	found := false
	if m.wiring.Subagents != nil {
		st, found = m.wiring.Subagents.Get(m.attachedTo)
	}
	word := components.StateIdle.Painted()
	switch {
	case !found:
	case st.Held:
		word = sty.Frame.Idle.Render("held")
	default:
		switch st.State {
		case subagent.StateQueued:
			word = components.StateQueued.Painted()
		case subagent.StateBlocked:
			word = components.StateBlocked.Painted()
		case subagent.StateDone:
			word = components.StateDone.Painted()
		case subagent.StateFailed:
			word = components.StateFailed.Painted()
		case subagent.StateUnreported:
			word = components.StateUnreported.Painted()
		}
	}
	if n := m.workingElsewhere(); n > 0 {
		word += sty.Frame.Idle.Render(fmt.Sprintf(" · %d working elsewhere", n))
	}
	return components.Clip(word, width)
}

// workingElsewhere counts the sessions at work other than the one on screen.
func (m Model) workingElsewhere() int {
	n := 0
	if m.working() {
		n++
	}
	if m.wiring.Subagents == nil {
		return n
	}
	for _, st := range m.wiring.Subagents.Snapshot() {
		if st.Name == m.attachedTo || st.Held {
			continue
		}
		if st.State == subagent.StateRunning || st.State == subagent.StateBlocked {
			n++
		}
	}
	return n
}

// frameHints is the contextual bottom-rail hint set, swapped by state; it
// absorbs the old static header hint and the textarea placeholder. room is
// the columns the rail's label slot has, which is what the run is fitted
// against: the rail draws its label into a fixed rectangle and cuts whatever
// runs past it, so a run measured against anything else loses its last offer
// to the corner.
func (m Model) frameHints(room int) string {
	var hints []hintSeg
	// armed is an open two-press window, whose note is the one thing the
	// rail says while it is open.
	armed := false
	// ladder is a rail written as the ladder, which places the key list in
	// its own rung; every other rail ends on it (below).
	ladder := false
	switch {
	case m.attachedTo == "" && m.questionAside():
		// Only where the frame is the orchestrator's own: attached, enter
		// acts on the child and this rail is the child's, so a hint about
		// the orchestrator's question would be an offer enter does not keep
		// (attach.go).
		//
		// The card is gone and the question is not, so the rail says the
		// two ways back to it — the sentence being typed, and the chord that
		// draws the card again — beside the chord that queues for after the
		// turn, which still means what it always did (question.go).
		hints = []hintSeg{
			segAs(keys.Draft.Send, "answer the question"),
			segAs(keys.Draft.Answer, "show the card again"),
			segAs(keys.Draft.Queue, "queue for after the turn").At(1),
		}
	case m.decisionGated():
		// The card above holds the keyboard, so not one of the draft's keys
		// is live and a rail offering them would be offering nothing. What is
		// still true of the box is what it is holding, so the rail says that
		// and stops — the same evidence the undressed draft states under a
		// card that took the panel instead (interrupt.go). An empty box holds
		// nothing and says nothing.
		// The one key the card holding the keyboard answers the same way
		// every other surface does takes the rail's last slot: it is where
		// the rest of the card's keys are, and the card's own row is short so
		// that it can be
		// (docs/interface/principles.md#a-key-is-inert-until-its-surface-holds-the-keyboard).
		list := segAs(keys.Screen.List, keys.Words(keys.Screen.List))
		//
		// The row is a ladder like the others: the key list is the handover
		// floor, and the draft's position is the rung that leaves when the
		// width cannot hold both, whole and never cut against the corner.
		// The position is the draft's own words, in the draft's own tone.
		if m.input.Value() == "" {
			return hintTones().Paint(list)
		}
		tones := hintTones()
		tones.Fact = lipgloss.NewStyle()
		return tones.Fit([]hintSeg{{Label: m.draftPosition(), Priority: 1}, list}, room)
	case m.decisionUngated():
		// The three keys that matter while a decision waits. Stopping the run
		// is the cancel chord, never esc: esc on this surface goes back rather
		// than stopping anything, and ending a turn belongs to a chord no
		// reflex produces
		// (docs/interface/principles.md#esc-is-always-the-safe-answer).
		//
		// The waiting ladder, floor first: the handover, the key that
		// answers the card, which every width keeps. Then the steer, the
		// stop and the key list, shed from the right as the width runs out,
		// so no width cuts a word against the corner.
		hints = []hintSeg{
			segAs(keys.Draft.Answer, keys.Words(keys.Draft.Answer)),
			segAs(keys.Draft.Send, "add to this turn").At(1),
			m.ctrlCHint().At(2),
		}
		if m.attachedTo == "" {
			hints = append(hints, m.keyListHints(3)...)
		}
		ladder = true
	case m.attachedTo != "":
		hints = []hintSeg{
			segAs(keys.Agent.Detach, components.EscBack),
			agentsHint().At(1),
		}
		// A child that has answered is still listening, and what is typed
		// here is its next question rather than text with nowhere to go.
		if m.wiring.Subagents == nil {
			break
		}
		if st, ok := m.wiring.Subagents.Get(m.attachedTo); ok && st.TakesFollowUp {
			hints = append([]hintSeg{segAs(keys.Draft.Send, "ask a follow-up")}, hints...)
		}
		// Attached, the screen is one child's and a routed card is narrowed
		// to that child (activeChildAsk), so another child's request is
		// nowhere on it — the reader is looking at a transcript while an
		// agent they cannot see waits on them. The rail is where that fact
		// belongs: it is the one row that is about the session rather than
		// about the agent whose transcript this is. The chord that reaches it
		// stops shedding while it is up, because a warning whose answer the
		// rail dropped is a warning with nothing to do about it
		// (docs/interface/surfaces.md#the-agent-manager).
		if n := m.othersWaiting(); n > 0 {
			hints = []hintSeg{
				{Label: "⚠ " + plural(n, "other agent") + " waiting"},
				agentsHint(),
				segAs(keys.Agent.Detach, components.EscBack).At(1),
			}
		}
	case m.heldAtBoundary():
		// A held turn is idle in every way the frame can see, so its rail
		// has to say the three things only it knows: the key that lets the
		// turn go, that what is typed now rides out with it, and that the
		// turn can still be given up on (hold.go).
		if note, ok := m.armedHint(); ok {
			hints = []hintSeg{note}
			armed = true
			break
		}
		hints = []hintSeg{
			segAs(keys.Draft.Pause, "resume the turn"),
			segAs(keys.Draft.Send, "add to this turn").At(1),
			m.ctrlCHint(),
		}
	case m.working():
		// An open two-press window replaces the hints: what the next
		// press does is the one thing the rail must say (cancel.go).
		if note, ok := m.armedHint(); ok {
			hints = []hintSeg{note}
			armed = true
			break
		}
		// Three chords, floor first: hold and stop, the two keys a person
		// reaches for with a turn running — and the cancel chord is the
		// only key that stops one, which this rail is the one place to say,
		// because esc doing nothing looks exactly like esc being unread
		// (docs/interface/principles.md#esc-is-always-the-safe-answer) —
		// then the key list, where the steer, the agent manager, the
		// commands that run mid-turn and the queue are one chord away
		// (docs/interface/surfaces.md#the-input-frame).
		hints = []hintSeg{
			segAs(keys.Draft.Pause, "hold"),
			m.ctrlCHint(),
			m.paletteHint().At(1),
		}
		hints = append(hints, m.keyListHints(2)...)
		ladder = true
	default:
		// The quit window's hint takes the idle rail the same way the
		// cancel window takes the working one.
		if note, ok := m.armedHint(); ok {
			hints = []hintSeg{note}
			armed = true
			break
		}
		// Three chords: how a message leaves, the mode, and the key list,
		// which every width keeps. The chords a person cannot guess are the
		// ones on the row; the commands (`/` typed at the prompt opens
		// them), the queue, the two-press quit, the newline, the editor and
		// the attach chord are in the key list, and the attach chord is
		// offered above the prompt only while the clipboard holds something
		// to attach (attachOffer). The mode is shed before the key list as
		// the width runs out, so no width cuts a word against the corner
		// (docs/interface/surfaces.md#the-input-frame).
		hints = []hintSeg{segAs(keys.Draft.Send, "send")}
		hints = append(hints, m.modeHint(2)...)
		hints = append(hints, m.paletteHint().At(1))
		hints = append(hints, m.keyListHints(0)...)
		// An offered next step leads the rail while it is drawn, because the
		// arrow that takes it is the one key on this row nobody would press
		// without being told, and it is live only while the words are there
		// (suggest.go). Below the wide layout the words are the short ones,
		// so the lead leaves the floor its room.
		if m.suggestionShown() {
			words := "take the suggestion"
			if m.frameLayout() != frameWide {
				words = "take it"
			}
			hints = append([]hintSeg{segAs(keys.Draft.TakeSuggestion, words)}, hints...)
		}
		// The reading a quit left owing is being taken: the one thing the
		// row says about the wait, ahead of the keys, so a person who types
		// into it knows why the account has not moved (account.go).
		if m.readingOwed() {
			hints = append([]hintSeg{{Label: "reading the session…"}}, hints...)
		}
		ladder = true
	}
	// The key list takes the last slot while the draft holds the keyboard,
	// spelled as the chord that opens it here: `?` is a character in a
	// sentence, so the list the other surfaces open on it is on a chord at
	// the prompt. Attached, the chord is not answered — the keyboard is
	// pointed at a child and the orchestrator's register is not what it is
	// about — so the rail does not offer it.
	if !armed && !ladder && m.attachedTo == "" && len(hints) > 0 {
		hints = append(hints, m.paletteHint().At(2))
		hints = append(hints, m.keyListHints(1)...)
	}
	return hintTones().Fit(hints, room)
}

// paletteHint is the palette's rung: the one chord that reaches every
// screen, command and act by a few letters of its name or of what it does,
// so the foot names it wherever the draft's own keys are live
// (docs/interface/surfaces.md#the-input-frame).
func (m Model) paletteHint() hintSeg {
	return segAs(keys.Draft.Palette, "find")
}

// modeHint is the mode chord's rung at the place the ladder gives it, and
// nothing for a conversation, which has no mode to cycle and so no key to
// offer for one (conversation.go).
func (m Model) modeHint(give int) []hintSeg {
	if m.wiring.Conversation {
		return nil
	}
	return []hintSeg{segAs(keys.Draft.Mode, "mode").At(give)}
}

// keyListHints is the key list's rung, spelled as the chord that opens it
// here: `?` is a character in a sentence, so the list the other surfaces open
// on it is on a chord at the prompt. The shipped keyboard gives it none: the
// palette's chord is the rung beside it and lists the keys, so a row with no
// chord to name has no rung (docs/interface/surfaces.md#the-input-frame).
func (m Model) keyListHints(give int) []hintSeg {
	if !keys.Bound(keys.Draft.KeyList) {
		return nil
	}
	seg := segAs(keys.Draft.KeyList, keys.Words(keys.Screen.List))
	if give > 0 {
		seg = seg.At(give)
	}
	return []hintSeg{seg}
}

// agentsHint is the way into the agent manager from the rail of an attached
// session: its chord where a keymap file gave it one, and the command that
// opens it where the keyboard has none.
func agentsHint() hintSeg {
	if keys.Bound(keys.Draft.Agents) {
		return segAs(keys.Draft.Agents, "agents")
	}
	return hintSeg{Label: "/agents"}
}

// ctrlCHint is the foot row's one offer for the one quit chord on the three
// feet that draw it: a held turn (cancel it), a working run or a waiting
// decision (stop the run). The idle foot does not draw it: the quit is named
// in the key list, and `[ctrl+c] again quits` shows once the first press has
// opened its window (armedHint, cancel.go). It is the single place the
// chord's wording is decided, so a re-ranking of the rail moves the
// segment's givesUp where it is placed and never the words.
func (m Model) ctrlCHint() hintSeg {
	label := "stop the run"
	if m.heldAtBoundary() {
		label = "cancel it"
	}
	return hintSeg{Key: keys.Bracketed(quitChord()), Label: label}
}

// promptGutter is the input's leading glyph. The glyph is ▸ and only the
// tone moves: dim while the draft is idle, spin while the agent works and
// typed text becomes steering, accent while the draft is in bang form (enter
// runs a command, through the confirm), and info while something behind the
// draft is waiting on it. The child's name leads it while attached.
//
// It is not ❯. That mark is the reader — the transcript's own prompt rows and
// the reading cursor — and one glyph that meant both "you said this" and
// "type here" would be the same mark for two different facts on one screen.
//
// A question waiting behind the draft used to take a ? of its own. The top
// rail says `⏸ 1 question waiting` in words while it waits, so the glyph is
// the tone and the count is the rail's.
func (m Model) promptGutter() string {
	if m.attachedTo != "" {
		// The child's name and the glyph are one run in Info, which is the
		// token a sub-agent wears wherever one is named: what this gutter
		// says first is whose draft it is.
		return sty.Frame.GutterIdle.Render(m.attachedTo+" "+draftGutter) + " "
	}
	// Bang form outranks the working glyph: enter on this draft is a
	// command either way — confirmed idle, refused mid-turn — never
	// steering, and the gutter must not claim otherwise (bang.go). It
	// outranks the question's glyph for the same reason: a bang line is
	// answered as a command before anything asks what a sentence answers
	// (command.go).
	if m.bangDraft() {
		return sty.Frame.GutterBang.Render(draftGutter) + " "
	}
	// A question waiting behind the draft takes the offered-key tone, because
	// an answer and a steer reach the model differently — an answer is the
	// call's result, a steer is a message — and a reader must know which of
	// the two they are writing (question.go). What is waiting is said in words
	// on the top rail; this is the same fact in the draft's own column.
	if m.questionAside() {
		return sty.Frame.NoticeInfo.Render(draftGutter) + " "
	}
	if m.frameWorking() {
		return sty.Frame.GutterWork.Render(draftGutter) + " "
	}
	return sty.Frame.Idle.Render(draftGutter) + " "
}

// draftGutter is the glyph in the draft's own column, on every tone the
// draft can be in.
const draftGutter = "›"

// frameBox is the prompt frame's own rectangles: the box, the
// two border columns, what they leave between them, and the split a draft
// row makes of that — the prompt gutter's columns and the text's.
type frameBox struct {
	area   uv.Rectangle
	left   uv.Rectangle
	right  uv.Rectangle
	inner  uv.Rectangle
	gutter uv.Rectangle
	draft  uv.Rectangle
}

// frameBoxFor resolves the box inside a rectangle. The columns are the same
// at every row, which is why a caller that only wants a width can hand it a
// single row.
func (m Model) frameBoxFor(area uv.Rectangle) frameBox {
	var b frameBox
	b.area = area
	// border, its padding column, the content, and the same again mirrored.
	layout.Horizontal(
		layout.Len(1), layout.Len(1),
		layout.Fill(1),
		layout.Len(1), layout.Len(1),
	).Split(b.area).Assign(&b.left, new(uv.Rectangle), &b.inner, new(uv.Rectangle), &b.right)
	layout.Horizontal(
		layout.Len(lipgloss.Width(m.promptGutter())),
		layout.Fill(1),
	).Split(b.inner).Assign(&b.gutter, &b.draft)
	return b
}

// inputInnerWidth is the textarea's usable width inside the frame: what the
// box leaves after its borders and the prompt gutter. The plain
// (sub-minFrameWidth) layout has no borders to pay for, but it still draws
// the prompt glyph (paint.go), so it pays for that.
func (m Model) inputInnerWidth() int {
	if m.frameLayout() == framePlain {
		return max(m.contentWidth()-lipgloss.Width(m.plainPrompt()), 1)
	}
	return max(m.frameBoxFor(uv.Rect(0, 0, max(m.contentWidth(), 0), 1)).draft.Dx(), 1)
}

// syncInputWidth re-fits the textarea to the frame; call it when the width
// or the gutter (attach/detach) changes. The box counts its own rows against
// the width it is given, so this can move its height too — fitDraft is the
// caller that cares (layout.go).
func (m *Model) syncInputWidth() {
	m.input.SetWidth(m.inputInnerWidth())
}

// maxDraftRows caps how far the draft box grows before the textarea scrolls
// inside it instead. Twelve rows is where a prompt stops being written and
// starts being read — past it the box would be a pager, and $EDITOR (ctrl+g)
// is the surface for that.
const maxDraftRows = 12

// minDraftRows is the box at rest: the one row the sentence is being typed
// on, and nothing under it
// (docs/interface/surfaces.md#the-input-frame).
//
// The box used to open at three whatever was in it, so an empty draft carried
// two blank rows in every state of every session — and it is the transcript
// that pays for every row the bottom panel keeps
// (docs/interface/departures.md#the-wide-frames-vitals-are-drawn-on-the-rule-not-in-a-row-under-it).
// Two of the six rows the frame took were blank, on every frame of every
// session, at the moment the reader is watching the turn work rather than
// typing. What they were reserving is room to type into, and the box grows a
// row the instant there is a second line to put in one, so the room arrives
// when it is wanted rather than standing empty until then.
const minDraftRows = 1

// draftMaxRows is the box's ceiling on this terminal: maxDraftRows, or the
// panel's own bound where that is lower
// (docs/interface/principles.md#the-grammar: the bottom panel takes at most
// 40% of the terminal), less the two chrome rows around the box. It never
// falls below the box's resting row, because a ceiling under the floor is a
// box that cannot show the line being typed into it.
func (m Model) draftMaxRows() int {
	return max(min(maxDraftRows, m.maxConfirmPanelHeight()-bottomChromeHeight), minDraftRows)
}

// syncInputHeight settles what the draft box costs the transcript. The height
// itself is no longer counted here: the textarea grows and shrinks with its
// own content between draftMaxRows and the one row the box rests at, and
// it wraps that content with the same rule it draws it by, so the box and its
// contents can no longer disagree about how many rows there are. What is left
// is the rows the viewport gives up or gets back, through the same split
// every panel change settles by (layout.go).
//
// It runs on the update tail, so a keystroke, a paste, a recalled message and
// a resize all settle the same way.
func (m *Model) syncInputHeight() {
	if !m.ready {
		return
	}
	// Only the pane's rows move; its lines are wrapped to a width this did
	// not change, so nothing is re-rendered — a keystroke that grows the box
	// must not snap a reader scrolled up back to the bottom, and a resize
	// mid-drag must not spend the render its settle window is deferring.
	// Follow mode is the exception it always is: a pane pinned to the live
	// end stays pinned through the height change.
	if vh := m.viewportHeight(); vh != m.viewport.Height() {
		follow := m.viewport.AtBottom()
		m.viewport.SetHeight(vh)
		if follow {
			m.viewport.GotoBottom()
		}
	}
}

// questionNotice is the notice rail's count of the questions waiting behind
// the draft, and what the reader's next message will do about them. The three
// queues are counted separately because "answer the question", "change what
// you are doing" and "when you are done, then" are three different promises,
// and a reader who has typed one sentence is owed which of them it keeps
// (docs/interface/surfaces.md#the-question-card).
func (m Model) questionNotice() string {
	if !m.questionAside() {
		return ""
	}
	// Where the frame has no foot rail the count
	// also says what the next message will do with the sentence in the box.
	// It is the move the armed window already makes above, for the same
	// reason: the invariant that the surface says what a key will do cannot
	// depend on the terminal being wide. Where the hint rail is there it
	// says so already, and the count stays the count — which is also what
	// keeps the three promises legible side by side at sixty columns, where
	// they compete for one rail.
	return questionNoticeFor(m.questionsWaiting(), !m.footRail())
}

// questionNoticeFor is the wording, counted, in the shape followUpNotice
// uses: what is waiting, and the key fact about it after a dash where there
// is one to add. The count is a parameter rather than the one the queue can
// hold today, because the rail is the sentence and the arithmetic is not its
// business.
func questionNoticeFor(n int, sayTheKey bool) string {
	if n <= 0 {
		return ""
	}
	label := fmt.Sprintf("%d question", n)
	if n > 1 {
		label += "s"
	}
	label += " waiting"
	if sayTheKey {
		// Two words rather than a sentence: at sixty columns this rail
		// also has to hold the steering count beside it, and a promise
		// that pushed the other two off the row would be the rail
		// answering one of three questions.
		label += " — " + keys.Bracket(keys.Draft.Send) + " answers"
	}
	return label
}

// handoverNotice reports that the notice rail carries the handover where the
// frame has no foot rail: a card is waiting, the draft holds the keyboard, and the
// frame has no hint rail to name the chord that hands it over. The chord is
// the one offer the design gives that rail while a card waits
// (docs/interface/principles.md#a-key-is-inert-until-its-surface-holds-the-keyboard),
// so it leads the rail and is never the clause the edge cuts. A question set
// aside is not this state: its count already says how to get back to it.
func (m Model) handoverNotice() bool {
	return !m.footRail() && m.decisionUngated() && !m.questionAside()
}

// noticeLine assembles the notice rail: update notice, queued
// steering, blocked sub-agents, and the latest auto-mode denial. Empty —
// rail hidden — when there is nothing to say; orchestrator-scoped, so it
// hides while attached, except for the one notice that is about the
// transcript on screen and not the session: that it is off its live end.
func (m Model) noticeLine() string {
	if m.attachedTo != "" {
		if note := m.followNotice(); note != "" {
			return fitNotice([]noticePart{{text: sty.Frame.NoticeInfo.Render(note)}}, m.contentWidth())
		}
		return ""
	}
	var parts []noticePart
	// Where the frame has no foot rail an open
	// two-press window says what the next press does here — the invariant
	// that the surface says what a key will do cannot depend on the
	// terminal being wide (cancel.go).
	handover := m.handoverNotice()
	if !m.footRail() {
		if note, ok := m.armedHint(); ok {
			parts = append(parts, noticePart{text: hintTones().Paint(note)})
		}
		if handover {
			parts = append(parts, noticePart{text: hintTones().Paint(segAs(keys.Draft.Answer, keys.Words(keys.Draft.Answer)))})
		}
		// The offered next step has no key bar to name its arrow here, and the
		// dim words in the box are not a sentence anyone would think to take
		// with it; it asks the one predicate the words and the key do, so the
		// note goes with the offer (suggest.go).
		if m.suggestionShown() {
			parts = append(parts, noticePart{text: hintTones().Paint(segAs(keys.Draft.TakeSuggestion, "take it"))})
		}
	}
	// What the last esc folded, or why it folded nothing (readinghint.go).
	// It leads everything but the open two-press window because it is the
	// only thing here that accounts for the pane having just moved under the
	// reader, and it is gone by the next press: a rail that clipped it would
	// leave the movement unexplained for the one frame it could have been
	// explained in. It rides the rail rather than the transcript for the
	// reason the copy caption does — appending a row would scroll the reader
	// away from what they just put back.
	if m.pointer.foldNotice != "" {
		parts = append(parts, noticePart{text: sty.Frame.NoticeInfo.Render(m.pointer.foldNotice)})
	}
	if m.keysNotice != "" && !handover {
		// The rebind notice (keysnotice.go): shown for one session after a
		// release that moved keys, ahead of the counts below because it
		// explains what a reflex just failed to do. It yields while the
		// handover holds this rail: the notice is a row wide on its own, so
		// beside the chord it would be cut mid-clause, and unlike the chord
		// it is still true once the card is answered — it comes back then.
		// Its changes are parts of the rail rather than one part, so a
		// terminal too narrow for the whole list gives up its oldest changes
		// whole instead of losing the row; the door to the full list is kept
		// whatever goes, because it is where the dropped changes are still
		// written down (fitNotice).
		changes, door, _ := strings.Cut(m.keysNotice, noticeDoorSep)
		for _, change := range strings.Split(changes, noticeSep) {
			parts = append(parts, noticePart{text: sty.Frame.NoticeInfo.Render(change)})
		}
		if door != "" {
			parts = append(parts, noticePart{
				text: sty.Frame.NoticeInfo.Render(door),
				glue: sty.Frame.NoticeInfo.Render(noticeDoorSep),
				keep: true,
			})
		}
	}
	if m.updateNotice != "" {
		parts = append(parts, noticePart{text: sty.UpdateNotice.Render(m.updateNotice)})
	}
	// A question the reader handed to the draft leads the three counts,
	// because it is the one that claims the next message: the draft holds
	// the keyboard and nothing is on the screen to say a question is
	// waiting, so this rail is the only thing that can (question.go).
	if note := m.questionNotice(); note != "" {
		parts = append(parts, noticePart{text: sty.Frame.NoticeInfo.Render(note)})
	}
	// What is queued is drawn as rows of its own above the box; the rail
	// carries the key that reaches them and whether a cancel held them
	// (followup.go).
	if note := m.followUpNotice(); note != "" {
		parts = append(parts, noticePart{text: sty.Frame.NoticeInfo.Render(note)})
	}
	// Scrolled off the live end, so the transcript has stopped following the
	// turn (navigate.go). The draft still holds the keyboard, so this
	// rail is the only thing that can say so.
	if note := m.followNotice(); note != "" {
		parts = append(parts, noticePart{text: sty.Frame.NoticeInfo.Render(note)})
	}
	// What the last mouse selection put on the clipboard (select.go).
	// It rides here rather than in the transcript because a copy is not part
	// of the conversation, and because appending a row would scroll the pane
	// away from the selection the reader is still looking at.
	if m.pointer.selNotice != "" {
		parts = append(parts, noticePart{text: sty.Frame.NoticeInfo.Render(m.pointer.selNotice)})
	}
	// A child waiting on the reader has no part here. Its lane says so, and
	// the frame's title counts its ask among the decisions waiting
	// (waitingCount) at every width, so a row over the draft would be the
	// same fact a fourth time one row below the title.
	// The denial carries the refused call's first line, which has no bound,
	// and the pointer after it is the way to the whole reading. So it is kept
	// whatever else goes, and where the row is still too narrow it is the
	// call that gives ground, a word at a time, never the pointer.
	if m.denialNotice != "" {
		parts = append(parts, denialPart(firstLine(m.denialNotice)))
	}
	if len(parts) == 0 {
		return ""
	}
	return fitNotice(parts, m.contentWidth())
}

// noticeSep joins the notice rail's parts, and the keys-changed notice's
// changes with it, which is what lets the rail take that notice apart at the
// same seams it joins everything else at. noticeDoorSep is what stands in
// front of that notice's door to the full list.
const (
	noticeSep     = " · "
	noticeDoorSep = " — "
)

// noticeMore stands where a notice rail gave up parts: the row says it has
// more to say rather than ending as if it had finished.
const noticeMore = " …"

// noticePart is one part of the notice rail: its text, what joins it to the
// part before (noticeSep when empty), whether it is kept whatever else goes,
// and, for a kept part whose text has no bound, how to draw it again in
// fewer columns once nothing else is left to give up.
type noticePart struct {
	text string
	glue string
	keep bool
	fit  func(cols int) string
}

// denialPart is the auto-mode denial as a rail part: the label, the refused
// call's first line, and the pointer to /permissions why. Asked to fit fewer
// columns it drops the call's words from the end and says so with an
// ellipsis; the label and the pointer are drawn whole at any width.
func denialPart(call string) noticePart {
	const label, pointer = "✗ auto denied: ", " (/permissions why)"
	render := func(words string) string { return sty.Frame.NoticeAlert.Render(label + words + pointer) }
	return noticePart{
		text: render(call),
		keep: true,
		fit: func(cols int) string {
			room := cols - lipgloss.Width(label+pointer)
			words := strings.Fields(call)
			for len(words) > 0 && lipgloss.Width(strings.Join(words, " ")+"…") > room {
				words = words[:len(words)-1]
			}
			return render(strings.Join(words, " ") + "…")
		},
	}
}

// fitNotice joins the rail's parts into the one row it has, giving up whole
// parts from the right until what is left fits and putting noticeMore where
// the first of them stood — a part is dropped, never cut into. The parts
// are already in the order the rail would rather keep them, so the fit is
// the take-over screens' SectionFitter, each part costing its columns and
// its glue, taking the rightmost part not marked keep. The fitter reserves
// one column for its marker once anything goes; this marker is wider than
// one, so the budget it is handed is short by the difference. A part that
// can be drawn narrower (the denial's call) gives up its own text first and
// is drawn into whatever the row leaves it; a row wider than the terminal
// even then is the one case left to the edge, since there is nothing further
// to give up.
func fitNotice(parts []noticePart, room int) string {
	sep := sty.SystemMsg.Render(noticeSep)
	glue := func(i int) string {
		switch {
		case i == 0:
			return ""
		case parts[i].glue != "":
			return parts[i].glue
		}
		return sep
	}
	var b strings.Builder
	for i, p := range parts {
		b.WriteString(glue(i) + p.text)
	}
	if room <= 0 || lipgloss.Width(b.String()) <= room {
		return components.Clip(b.String(), room)
	}
	budget := room - (lipgloss.Width(noticeMore) - 1)
	// A part that can be drawn narrower is charged its narrowest drawing, so
	// its unbounded text gives ground before any whole part is given up —
	// the handover chord beside it says what a key does, which the call's
	// tail does not — and the narrower drawing below takes what is left.
	fitter := components.SectionFitter{
		Rows: func(i int) int {
			if parts[i].fit != nil {
				return lipgloss.Width(glue(i) + parts[i].fit(0))
			}
			return lipgloss.Width(glue(i) + parts[i].text)
		},
		Next: func(kept []int) int {
			for at := len(kept) - 1; at >= 0; at-- {
				if !parts[kept[at]].keep {
					return at
				}
			}
			return len(kept) - 1
		},
	}
	kept := fitter.Fit(len(parts), budget)
	shown := make(map[int]bool, len(kept))
	for _, i := range kept {
		shown[i] = true
	}
	row := func() string {
		b.Reset()
		marked := false
		for i, p := range parts {
			switch {
			case shown[i]:
				if b.Len() > 0 {
					b.WriteString(glue(i))
				}
				b.WriteString(p.text)
			case !marked:
				b.WriteString(sty.SystemMsg.Render(noticeMore))
				marked = true
			}
		}
		return b.String()
	}
	line := row()
	if over := lipgloss.Width(line) - room; over > 0 {
		for _, i := range kept {
			if parts[i].fit != nil {
				parts[i].text = parts[i].fit(lipgloss.Width(parts[i].text) - over)
				line = row()
				break
			}
		}
	}
	return components.Clip(line, room)
}

// railSlots splits a border row into the five rectangles it is drawn from:
// the two fixed ends, the left label, the dash fill between the labels, and
// the right label. It is separate from drawRail because the top rail has to
// know how wide the right-hand slot is *before* it can ask the status line
// what to put in it.
func railSlots(leftLabel, rightLabel string, width int) (head, left, fill, right, tail uv.Rectangle) {
	var labels uv.Rectangle
	layout.Horizontal(
		layout.Len(frameRailEnd),
		layout.Fill(1),
		layout.Len(frameRailEnd),
	).Split(uv.Rect(0, 0, max(width, 0), 1)).Assign(&head, &labels, &tail)

	// A right label too wide for what is left says nothing rather than
	// crowding the identity beside it. That is the design's rule, not
	// the fill's, so it is spelled out here rather than left to the solver's
	// idea of which segment should give ground.
	rw := lipgloss.Width(rightLabel)
	if rw > labels.Dx() {
		rw = 0
	}
	var rest uv.Rectangle
	layout.Horizontal(layout.Fill(1), layout.Len(rw)).Split(labels).Assign(&rest, &right)
	layout.Horizontal(
		layout.Len(min(lipgloss.Width(leftLabel), max(rest.Dx(), 0))),
		layout.Fill(1),
	).Split(rest).Assign(&left, &fill)
	return head, left, fill, right, tail
}

// drawRail draws one border row into those rectangles: corner and dash at
// each end, the labels in their slots, dashes across what is left. Nothing
// is measured against a remainder — a label wider than the columns it was
// given is cut by the edge it was drawn against.
func drawRail(scr uv.Screen, area uv.Rectangle, accent lipgloss.Style, leftCorner, rightCorner, leftLabel, rightLabel string) {
	head, left, fill, right, tail := railSlots(leftLabel, rightLabel, area.Dx())
	at := func(r uv.Rectangle) uv.Rectangle { return r.Add(area.Min) }
	drawIn(scr, accent.Render(leftCorner+"─"), at(head))
	drawIn(scr, leftLabel, at(left))
	drawIn(scr, accent.Render(strings.Repeat("─", max(fill.Dx(), 0))), at(fill))
	if right.Dx() > 0 {
		drawIn(scr, rightLabel, at(right))
	}
	drawIn(scr, accent.Render("─"+rightCorner), at(tail))
}

// queuedForTurn is how every rail counts the sentences typed while a turn was
// working and held for its next boundary: one spelling on the notice rail,
// the free-floating status bar and an attached child's rail, and in the
// reader's words rather than the product's `steering`. A follow-up is the
// other queue, the one that waits for the turn to end, and it says so in its
// own notice.
func queuedForTurn(n int) string {
	return fmt.Sprintf("%d queued for this turn", n)
}

// frameVitals renders the vitals rail content: the cockpit segments with the
// layout modes' field-drop order. The narrow layout keeps only the
// never-dropped fields (minimal rail); attached, the vitals scope to the
// child.
func (m Model) frameVitals(layout frameLayout, width int) string {
	var segs []components.RailSegment
	if m.attachedTo != "" && m.wiring.Subagents != nil {
		segs = m.childRailSegments()
	} else {
		segs = m.cockpitData(false).RailSegments()
	}
	if layout == frameNarrow {
		minimal := segs[:0:0]
		for _, s := range segs {
			if s.Drop <= components.RailVital {
				minimal = append(minimal, s)
			}
		}
		segs = minimal
	}
	return components.FitRail(segs, sty.StatusBar.Render(" · "), width)
}

// childRailSegments is the attached child's vitals: mode, live detail
// (alert-styled where the child is waiting on the reader or has stopped), the
// child's own context pressure, what it has spent of what the session has, the
// parent round it is running under, queued steering, and the child's name as
// the droppable-first detail field.
//
// It carries pressure and spend at every width because the field-drop order
// never sheds them (guidelines/layout-drop-order): the child's name goes
// first, then the round counter, then the extras, and context
// pressure, spend, blocked or failed state and the mode segment are not on
// that ladder at all. This rail used to state neither the pressure nor the
// spend, so the one place that reports what a child is burning went quiet
// exactly where somebody was watching it
// (docs/interface/surfaces.md#the-input-frame).
func (m Model) childRailSegments() []components.RailSegment {
	name := m.attachedTo
	st, ok := m.wiring.Subagents.Get(name)
	if !ok {
		return []components.RailSegment{{Text: sty.StatusBar.Render(name), Drop: components.RailKeep}}
	}
	mode, _ := m.wiring.Subagents.AgentMode(name)
	segs := []components.RailSegment{{Text: childModeSegment(mode), Drop: components.RailKeep}}
	// A child waiting on an answer and a child that stopped are the two
	// states the reader has to act on, so both are alert-styled and both are
	// off the drop ladder: an attached rail that shed the word `failed` to
	// make room for a round counter would be silent about the one thing the
	// reader is attached to find out (guidelines/layout-drop-order).
	detail, drop := sty.StatusBar.Render(attachedDetail(st)), components.RailNormal
	switch st.State {
	case subagent.StateBlocked, subagent.StateFailed, subagent.StateUnreported:
		detail, drop = sty.CtxAlert.Render(st.Detail), components.RailVital
	}
	segs = append(segs, components.RailSegment{Text: detail, Drop: drop})
	if pct, ok := m.childContextPct(st); ok {
		segs = append(segs, components.RailSegment{
			Text: components.CtxMeter(m.contextWord(), pct, warnThresholdPercent, trimThresholdPercent),
			Drop: components.RailVital,
		})
	}
	if spend := m.childSpendAgainstSession(st); spend != "" {
		segs = append(segs, components.RailSegment{Text: sty.StatusBar.Render(spend), Drop: components.RailVital})
	}
	// The round is the parent's, and says so: a child runs inside one of its
	// spawner's tool rounds and keeps no ceiling of its own, so an unlabelled
	// counter here would read as a bound on the child.
	if m.agent.Rounds() > 0 {
		segs = append(segs, components.RailSegment{
			Text: sty.StatusBar.Render("parent " + m.roundLabel()),
			Drop: components.RailNormal,
		})
	}
	// What is queued, said in words. `queued 1` beside a spend and a round
	// counter reads as a queue of anything the frame counts; what is actually
	// waiting is a sentence the reader typed at this prompt, held until the
	// child's next round boundary, and the rail is the only surface that says
	// so before `/stats` is asked
	// (docs/capabilities/subagents.md#they-are-visible-while-they-run).
	if q := m.wiring.Subagents.QueuedSteering(name); q > 0 {
		segs = append(segs, components.RailSegment{
			Text: sty.StatusBar.Render(queuedForTurn(q)),
			Drop: components.RailNormal,
		})
	}
	return append(segs, components.RailSegment{Text: sty.StatusBar.Render(st.Name), Drop: components.RailDetail})
}

// childSpendAgainstSession is what the child has cost and what the whole
// session has: `$0.02 of $0.14`. The pair is the reading — a figure for one
// agent means little without the total it is part of, and the reader attached
// to a child is deciding whether to let it keep going
// (docs/interface/surfaces.md#the-input-frame). A session that cannot price
// its own total states the child's alone rather than a denominator it made up.
func (m Model) childSpendAgainstSession(st subagent.Status) string {
	spend := m.childSpendLabel(st)
	if spend == "" {
		return ""
	}
	if total := m.totalsLabel(m.sessionSpend()); strings.HasPrefix(total, "$") && strings.HasPrefix(spend, "$") {
		return spend + " of " + total
	}
	return spend
}

// childContextPct is how much of its own model's window the attached child's
// conversation fills, and whether there is anything to report yet. The
// estimate is the session's own len/4 arithmetic (context.go) over the
// transcript the supervisor mirrors, measured against the window the child's
// model was resolved to — so a child on a smaller model reports the pressure
// that model is under rather than this session's.
//
// It is an estimate and reads low: the mirror carries the conversation and
// not the system prompt or the tool schemas in front of it. That is the same
// direction the session's own estimate errs in before a request reports, and
// a floor on the pressure is the reading worth having — a rail that said
// nothing was the alternative.
func (m Model) childContextPct(st subagent.Status) (int, bool) {
	tokens := m.attachedReading().tokens
	window := m.windowFor(st.Model)
	if tokens <= 0 || window <= 0 {
		return 0, false
	}
	return int(min(tokens*100/window, 100)), true
}

// childReading is what one pass over the attached child's mirrored transcript
// answers: the phase the child is in, and how much of its context window the
// conversation has filled. The top rail asks for the first and the vitals
// rail for the second, so the pass is made once per paint and both read it
// (layout.go).
type childReading struct {
	phase  components.TurnPhase
	tokens int64
}

// attachedReading is that pass, memoised on the frame being painted.
func (m Model) attachedReading() childReading {
	if m.framed == nil {
		return m.readChild(m.attachedTo)
	}
	if m.framed.child == nil {
		r := m.readChild(m.attachedTo)
		m.framed.child = &r
	}
	return *m.framed.child
}

// readChild reads the child's transcript once. The phase is taken off what
// the supervisor already reports rather than invented: calls the child still
// has open are `running`, prose already arriving is `streaming…`, and a child
// with neither is the model reasoning before it acts. Which call it is stays
// where the reader can read it whole — the mirrored row in the transcript
// under the rail — the way the session's own status line leaves it
// (turnstatus.go).
func (m Model) readChild(name string) childReading {
	r := childReading{phase: components.PhaseThinking}
	if m.wiring.Subagents == nil || name == "" {
		return r
	}
	entries := m.wiring.Subagents.Transcript(name)
	open := 0
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if e.Kind != subagent.EntryTool || !e.Pending {
			break
		}
		open++
	}
	streaming := m.wiring.Subagents.StreamingText(name)
	switch {
	case open > 0:
		r.phase = components.PhaseActing
	case streaming != "":
		r.phase = components.PhaseStreaming
	}
	for _, e := range entries {
		r.tokens += agent.EstimateTokens(e.Text) + agent.EstimateTokens(e.Args) + agent.EstimateTokens(e.Result)
	}
	r.tokens += agent.EstimateTokens(streaming)
	return r
}

// railLabelWidth is the room a rail label has once the ends and an
// already-placed label have taken theirs: the slot the split leaves, less the
// space on each side of the label itself.
func railLabelWidth(leftLabel string, width int) int {
	_, _, fill, _, _ := railSlots(leftLabel, "", width)
	var slot uv.Rectangle
	layout.Horizontal(layout.Len(1), layout.Fill(1), layout.Len(1)).
		Split(fill).Assign(new(uv.Rectangle), &slot, new(uv.Rectangle))
	return slot.Dx()
}

// topRailLabels is the top rail's two labels: the running turn's account of
// itself on the left and the identity on the right, except attached below the
// wide layout, where the identity keeps the left and the right is the hints
// rail that has nowhere else to go.
//
// The account leads because it is the only thing on the rail that moves, and
// the eye watching it is already on the prompt glyph two rows below the
// rail's left corner. On a three-thousand-pixel window the same figures sat
// against the right edge, a hundred and fifty columns from anything the
// reader was looking at (docs/interface/surfaces.md#the-input-frame).
func (m Model) topRailLabels(mode frameLayout, width int) (left, right string) {
	var identity, identityLabel string
	if m.attachedTo != "" && mode != frameNarrow {
		// Below the wide layout the rail is short enough that a third segment
		// is taken out of the label beside it, so the path keeps the nearest
		// two and elides the root
		// (docs/capabilities/subagents.md#a-child-may-delegate-to-a-configured-depth).
		identity = m.frameIdentity(mode != frameWide)
		identityLabel = " " + identity + " "
	}
	if m.attachedTo != "" && mode != frameWide {
		// Compact/narrow drop the hints rail; the detach affordance moves to
		// the top rail, and takes the slot the account would have had.
		return identityLabel, " " + m.frameHints(railLabelWidth(identityLabel, width)) + " "
	}
	// The account is measured against the whole rail and the identity takes
	// what is left of it, so a breadcrumb that does not fit is dropped whole
	// rather than squeezing the account into a fragment. Measuring the other
	// way round leaves a full-width breadcrumb beside an account clipped to
	// `⠋W…`, which is the one label on the rail nobody can read and the only
	// one that changes while a turn runs; which session the keyboard is in is
	// a fact a key can ask for again.
	activity := m.frameActivity(railLabelWidth("", width))
	if activity == "" {
		return "", ""
	}
	left = " " + activity + " "
	if lipgloss.Width(identity) > railLabelWidth(left, width) {
		// The whole path does not fit beside the account, so the nearest two
		// segments are put to the same measurement before the rail gives the
		// identity up altogether: a path that says which child the keyboard
		// is in is worth more than no path at all.
		identity = m.frameIdentity(true)
		identityLabel = " " + identity + " "
		if lipgloss.Width(identity) > railLabelWidth(left, width) {
			return left, ""
		}
	}
	return left, identityLabel
}

// attachOffer is the top rail's far side while the clipboard holds something
// to attach: the chord and the name of what it would take, muted, above the
// prompt where the eye already is and never a slot on the foot row. It is the
// rail's to give up — the name goes first and the label whole after it when
// the room is short, so the corner never cuts it in half. Only the root
// session's idle frame offers it; the clipboard was read when the frame went
// idle and when the window came back (clipboardOfferCmd), not now.
func (m Model) attachOffer(room int) string {
	if m.clipOffer == "" || m.attachedTo != "" || m.turnInFlight() || m.decisionRides() {
		return ""
	}
	chord := keys.Bracket(keys.Draft.Attach) + " attach"
	for _, text := range []string{chord + " " + m.clipOffer, chord} {
		if label := " " + text + " "; lipgloss.Width(label) <= room {
			return sty.Hint.Dim.Render(label)
		}
	}
	return ""
}

// draftView is the draft box's own render. It is the one place the field is
// drawn, because the palette's colours reach a field only where it is drawn
// (components.StyleTextArea) — a swap while a session is open otherwise
// leaves the draft in the table the session started with.
func (m Model) draftView() string {
	components.StyleTextArea(&m.input)
	// An offered next step stands where a placeholder would, in the tone the
	// field paints one, on the one row an empty draft has: it is the box's
	// own suggestion and not something typed, and it is cut rather than
	// wrapped so the box stays the size an empty draft is
	// (docs/capabilities/chat.md#the-next-step-is-offered-not-typed).
	if m.suggestionShown() {
		return m.input.Styles().Focused.Placeholder.Render(components.Clip(m.suggest.text, m.input.Width()))
	}
	if m.suggestAsking() {
		return m.input.Styles().Focused.Placeholder.Render(suggestAskingWord)
	}
	return paintPasteFolds(m.input.View())
}

// paintPasteFolds draws every fold in a rendered body in the tone a thing the
// session is carrying wears, so the token a paste left in the sentence reads
// as a token and not as words somebody typed
// (docs/interface/surfaces.md#the-input-frame).
//
// It repaints the finished render rather than the value, which is the only
// place it can: the draft is a field that paints itself from one table, and
// the sentence in the transcript has already been through the markdown
// renderer. The span is cut by display cell through x/ansi, never by byte
// offset, for the reason a selection is (select.go): the row is full of
// escape sequences and an index into one is not a column.
//
// A fold that wrapped across two rows is painted on both, because the state
// is carried between them: what opens the run is `⟨` and what closes it is
// `⟩`, and those two marks are drawn nowhere else in the product
// (docs/interface/departures.md#the-paste-fold-is-written-in-angle-quotes),
// so a run between them is a fold and there is nothing else it could be.
func paintPasteFolds(body string) string {
	if !strings.ContainsRune(body, components.PasteFoldOpen) {
		return body
	}
	lines := strings.Split(body, "\n")
	open := false
	for i, line := range lines {
		plain := ansi.Strip(line)
		marked := strings.ContainsRune(plain, components.PasteFoldOpen) ||
			strings.ContainsRune(plain, components.PasteFoldClose)
		switch {
		case marked:
			lines[i], open = paintFoldsIn(line, plain, open)
		case open:
			// The whole row is inside a fold that opened above it.
			lines[i] = paintSpan(line, 0, lastContentCol(line), sty.Frame.PasteFold)
		}
	}
	return strings.Join(lines, "\n")
}

// paintFoldsIn paints the fold runs on one row, told whether a fold was open
// when the row started, and answers whether one is still open after it.
func paintFoldsIn(line, plain string, open bool) (string, bool) {
	from := 0
	if !open {
		from = -1
	}
	var spans [][2]int
	col := 0
	for _, r := range plain {
		switch {
		case r == components.PasteFoldOpen && from < 0:
			from = col
		case r == components.PasteFoldClose && from >= 0:
			spans = append(spans, [2]int{from, col + 1})
			from = -1
		}
		col += ansi.StringWidth(string(r))
	}
	if from >= 0 {
		spans = append(spans, [2]int{from, lastContentCol(line)})
	}
	// Right to left, so an earlier span's columns are not moved by a later
	// one's escape sequences.
	for i := len(spans) - 1; i >= 0; i-- {
		if spans[i][0] < spans[i][1] {
			line = paintSpan(line, spans[i][0], spans[i][1], sty.Frame.PasteFold)
		}
	}
	return line, from >= 0
}

// paintSpan restyles cells [lo, hi) of a rendered row, the way a selection
// does (select.go) — the run loses whatever styling it had, which is what
// makes a fold one continuous mark rather than a token with the sentence's
// colours showing through it.
func paintSpan(line string, lo, hi int, style lipgloss.Style) string {
	w := ansi.StringWidth(line)
	if lo >= hi || lo >= w {
		return line
	}
	hi = min(hi, w)
	post := ""
	if hi < w {
		post = ansi.Cut(line, hi, w)
	}
	return ansi.Cut(line, 0, lo) + style.Render(ansi.Strip(ansi.Cut(line, lo, hi))) + post
}

// frameDraftLines is what goes inside the box: the textarea's rows and, under
// them, the completion menu. bottomPanelHeight already caps the pair
// at the confirm-panel bound, and the cut is taken here so the box's height
// and its contents can never be counted differently.
func (m Model) frameDraftLines() (lines, menu []string) {
	lines = strings.Split(m.draftView(), "\n")
	switch {
	case m.historySearching():
		// The search states itself where the completion menu would: both
		// are the input explaining what the next keystroke does to it, and
		// the two cannot be open at once.
		menu = m.historySearchLines()
	case m.completionActive() && m.attachedTo == "":
		menu = m.completionMenuLines()
	}
	if maxRows := m.bottomPanelHeight(); len(lines)+len(menu) > maxRows {
		if len(lines) > maxRows {
			return lines[:maxRows], nil
		}
		menu = menu[:maxRows-len(lines)]
	}
	return lines, menu
}

// promptRects is the frame's vertical split inside a rectangle: the rails
// above the box, the box's own columns, and the four bands of it. The paint
// reads it and so does the cursor, which is what keeps the two from
// disagreeing about which row the draft is on.
type promptRects struct {
	above  uv.Rectangle
	rails  []string
	box    frameBox
	top    uv.Rectangle
	drafts uv.Rectangle
	vitals uv.Rectangle
	bottom uv.Rectangle
}

// promptFrameRects resolves the frame inside a rectangle.
func (m Model) promptFrameRects(area uv.Rectangle) promptRects {
	var r promptRects
	r.rails = m.framePreRails()
	shown := 0
	for _, rail := range r.rails {
		if rail != "" {
			shown++
		}
	}
	var boxArea uv.Rectangle
	layout.Vertical(layout.Len(shown), layout.Fill(1)).Split(area).Assign(&r.above, &boxArea)

	// The foot rail has a rail of its own for the vitals; an attached child's
	// frame below the wide layout hangs them on the closing rail.
	vitalsRows := 0
	if m.footRail() {
		vitalsRows = 1
	}
	r.box = m.frameBoxFor(boxArea)
	// The rails are fixed and the draft rows absorb whatever is left, so a
	// box given more rows than it has content for stays closed rather than
	// trailing blank rows under its own bottom border.
	layout.Vertical(
		layout.Len(1),
		layout.Fill(1),
		layout.Len(vitalsRows),
		layout.Len(1),
	).Split(r.box.area).Assign(&r.top, &r.drafts, &r.vitals, &r.bottom)
	return r
}

// drawPromptFrame paints the whole surface into its rectangle: the rails
// above the box, then the box — top rail, gutter + input rows (+ completion
// menu), vitals rail, bottom rail — each in the rectangle promptFrameRects
// resolved for it. The rails above the box are rows of the
// surface rather than rows of the box, which is why they are split off first.
//
// cur is where the terminal's own cursor is reported from, because this is
// the one place that knows the screen cell the draft's first character lands
// in. A caller with no screen to place a cursor on passes nil.
func (m Model) drawPromptFrame(scr uv.Screen, area uv.Rectangle, cur *cursorSink) {
	mode := m.frameLayout()
	accent := m.frameAccentStyle()
	width := area.Dx()

	r := m.promptFrameRects(area)
	row := 0
	for _, rail := range r.rails {
		if rail == "" {
			continue
		}
		drawIn(scr, rail, rowAt(r.above, row))
		row++
	}

	lines, menu := m.frameDraftLines()
	box := r.box
	topLeft, topRight := m.topRailLabels(mode, width)
	if topRight == "" {
		topRight = m.attachOffer(railLabelWidth(topLeft, width))
	}
	drawRail(scr, r.top, accent, "╭", "╮", topLeft, topRight)

	for i := range r.drafts.Dy() {
		y := r.drafts.Min.Y - box.area.Min.Y + i
		drawIn(scr, accent.Render("│"), rowAt(box.left, y))
		drawIn(scr, accent.Render("│"), rowAt(box.right, y))
		switch {
		case i == 0:
			// The prompt glyph owns its columns and the draft wraps to the
			// rest; a continuation line simply leaves the gutter blank.
			drawIn(scr, m.promptGutter(), rowAt(box.gutter, y))
			drawIn(scr, lines[i], rowAt(box.draft, y))
		case i < len(lines):
			drawIn(scr, lines[i], rowAt(box.draft, y))
		case i-len(lines) < len(menu):
			// The menu is the frame's, not the draft's: it starts at the box
			// edge rather than under the text.
			drawIn(scr, menu[i-len(lines)], rowAt(box.inner, y))
		}
	}
	m.placeFrameCursor(cur, r, len(lines))

	vitals := " " + m.frameVitals(mode, railLabelWidth("", width)) + " "
	if m.footRail() {
		drawRail(scr, r.vitals, accent, "├", "┤", vitals, "")
		// A rail with nothing to say is rule the whole way across rather than
		// rule with a two-cell notch in it: the spaces are the label's, so a
		// label that is not there does not get them (frameHints).
		var hints string
		if run := m.frameHints(railLabelWidth("", width)); run != "" {
			hints = " " + run + " "
		}
		drawRail(scr, r.bottom, accent, "╰", "╯", hints, "")
		return
	}
	drawRail(scr, r.bottom, accent, "╰", "╯", vitals, "")
}

// placeFrameCursor reports where the terminal's cursor stands inside the
// frame just painted. The draft owns it — it is the surface's editor, and its
// cursor is the terminal's own rather than a glyph shhh paints
// (docs/interface/surfaces.md#the-input-frame) — except while the history
// search is open, where the draft shows the match and the row under it is
// what is being typed into. A frame nobody is typing into places none, and
// the terminal hides its cursor.
func (m Model) placeFrameCursor(cur *cursorSink, r promptRects, drafted int) {
	if cur == nil {
		return
	}
	if m.decisionGated() {
		// A card riding above the frame that holds the keyboard leaves the
		// box drawn and not live (interrupt.go). A cursor standing in it
		// would say the next character lands there, which is the one thing
		// about this frame that is no longer true.
		return
	}
	if m.historySearching() {
		// The search states itself on the first menu row, which starts at the
		// box edge rather than under the draft's text.
		row := rowAt(r.box.inner, r.drafts.Min.Y-r.box.area.Min.Y+drafted)
		cur.place(m.searchCursor(), row)
		return
	}
	// The textarea reports its cursor against its own first cell, which is
	// the first draft row inside the gutter.
	draft := r.box.draft
	draft.Min.Y, draft.Max.Y = r.drafts.Min.Y, r.drafts.Max.Y
	cur.place(m.input.Cursor(), draft)
}

// renderPromptFrame is the same surface as a string, for the captures and for
// callers that hold no screen. Its height is the bottom panel's own rows less
// the interrupt card riding above it, which is the same accounting the
// vertical split hands out — the frame cannot be sized one way and budgeted
// for another.
func (m Model) renderPromptFrame() string { return m.renderPromptFrameWith(nil) }

// renderPromptFrameWith is the same render with somewhere to report the
// cursor to, for a caller holding the frame's own coordinates rather than the
// screen's.
func (m Model) renderPromptFrameWith(cur *cursorSink) string {
	scr := uv.NewScreenBuffer(max(m.contentWidth(), 0), max(m.bottomRows()-m.interruptHeight(), 0))
	m.drawPromptFrame(scr, scr.Bounds(), cur)
	return renderScreen(scr)
}
