package chat

// The paint: the whole screen, once.
//
// View is what Bubble Tea asks for and paint is what answers it — the header,
// the pane, the rails and the bottom panel drawn into the rectangles the
// layout resolved (layout.go). Everything here reads the model and writes
// cells; nothing here decides anything about the session.

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/ultraviolet/layout"
	"github.com/rfizzle/shhh/internal/project"
	"github.com/rfizzle/shhh/internal/receipt"
	"github.com/rfizzle/shhh/internal/subagent"
	"github.com/rfizzle/shhh/internal/ui/components"
)

// View is the frame the terminal shows. In v2 that is a value rather than a
// string: the screen's content, and the terminal states the session
// is asking for while it is up. Two of those used to be commands — the alt
// screen a program option each host passed, mouse reporting a command the
// toggle had to remember to send — and both were the same bug waiting, a
// state the model believed in and the terminal had never been told about. A
// field cannot drift from what View draws, because it is what View draws.
func (m Model) View() tea.View {
	var cur cursorSink
	// The chat is a full screen like every other, so it takes the terminal
	// through the same door: the alternate screen, and the theme's ground as
	// the terminal's default background, which is what it fills the
	// window's margin with outside every cell (components.FullScreen). The
	// cells carry the ground too, laid in paint.
	v := components.FullScreen(m.paint(&cur))
	// The one cursor the terminal draws, reported by whichever block was
	// painted with the keyboard (layout.go). Nil is a frame nobody is typing
	// into, and the terminal hides its own rather than parking it wherever
	// the last write left it.
	v.Cursor = cur.at
	// Focus reporting is asked for unconditionally, because it costs the
	// terminal nothing and it is the only thing that can say whether anyone
	// is looking. A terminal that does not know the mode says
	// nothing back, and saying nothing is an answer shhh can act on: no blur
	// ever arrives, so it never concludes the reader has gone.
	v.ReportFocus = true
	// Reporting is on for the session by default — the wheel scrolls the
	// transcript, shhh selects text itself and clicks open rows. `/ui mouse off`
	// hands selection back to the terminal.
	if m.pointer.mouseOn {
		v.MouseMode = tea.MouseModeCellMotion
	}
	// And the two states outside the rectangle, for the third and fourth
	// times the same argument: the tab's name and the tab's progress light
	// are what this frame says they are (terminal.go). Empty and nil mean
	// "nothing", which is what a terminal that was never asked, a reader who
	// turned them off, and the frame after the last one all want.
	v.WindowTitle = m.windowTitle()
	v.ProgressBar = m.progressBar()
	// The first frame drawn at the terminal's size is the one with the
	// prompt in it, which is where the person's wait for the session ends.
	if m.ready && m.timing.firstPaint != nil {
		m.timing.firstPaint()
	}
	return v
}

// screen paints the whole terminal, drawing each block into the rectangle
// layout.go resolved for it. Nothing here measures anything: a
// block is handed a rectangle, it fills what it can, and ultraviolet clips
// the rest at the edge.
func (m Model) screen() string { return m.paint(nil) }

// paint is screen() with somewhere to report the cursor to. A caller that
// holds no terminal — a capture, a measurement — passes nil and gets the
// same characters.
func (m Model) paint(cur *cursorSink) string {
	if m.quitting {
		return ""
	}
	if !m.ready {
		// The frame before the terminal's size has arrived stands on the
		// ground too, or a launch flashes from the terminal's own background
		// to the theme's. With no size yet it is painted as far as it
		// reaches, and the terminal's default background covers the rest.
		// See docs/interface/principles.md#a-colour-is-three-values-and-a-ground.
		return components.GroundFrame("Initializing…", m.width, m.height)
	}

	components.SetLinks(m.fileLinkRoot())

	// One frame's geometry and one render of each block whose size decides
	// it (layout.go). Everything below reads what this resolved.
	m.framed = &frame{}
	s := m.surface()
	scr := uv.NewScreenBuffer(max(m.width, 0), max(m.height, 0))
	draw := func(view string, area uv.Rectangle) { drawIn(scr, view, area) }

	draw(m.headerRow(s.header.Dx()), s.header)
	// The line under the header says which pane has the keyboard (reading
	// mode): a plain divider while the input does, the transcript's own rail
	// while focus mode does.
	draw(m.readingRail(s.rail.Dx()), s.rail)

	// The body renders into the transcript pane; the header, divider and the
	// prompt frame span both panes. Surfaces that take the pane
	// over get all of it — the scroll gutter's column is the transcript's own
	//, and they do their own scrolling.
	view := s.in(s.view, s.pane)
	draw(m.paneView(view), view)
	draw(m.liveTail(s.pane.Dx()), s.in(s.tail, s.pane))
	// Under what holds the turn, what wants the person and the count of the
	// agents that are fine (zone.go).
	draw(m.standingRows(s.pane.Dx()), s.in(s.standing, s.pane))

	// Past a 130-column terminal the body shares its rows with the inspector
	// rail; the split is horizontal only, so the row budget the
	// vertical split handed out is unchanged.
	if rail := m.inspectorData().Lines(s.inspector.Dx(), s.body.Dy()); len(rail) > 0 {
		column := strings.TrimSuffix(strings.Repeat(sty.Pane.Divider.Render("│")+"\n", s.body.Dy()), "\n")
		draw(column, s.in(s.body, s.divider))
		draw(strings.Join(rail, "\n"), s.in(s.body, s.inspector))
	}

	m.drawBottomPanel(scr, s.bottom, cur)
	components.LayGround(scr)

	return renderScreen(scr)
}

// headerRow is the title row: the surface's name, then in dim the facts that
// do not change while the session runs — the directory, the branch, the model
// and the reasoning level. They are here rather than on the vitals rail
// because the rail is read for what changes what the reader does next, and
// four constants beside the three that move made every glance at it a search
// (docs/interface/surfaces.md#the-input-frame).
//
// When the row runs out of columns the facts go from the right, except the
// model, which goes last: a reader checking mid-session which model is
// answering looks up, and a header that had shed it would send them to
// /model to find out. Attached to a child behind a takeover surface, the
// breadcrumb stays where it has always been, right after the title.
func (m Model) headerRow(width int) string {
	title := m.wiring.Title
	if title == "" {
		title = defaultTitle
	}
	header := sty.Header.Render(" " + title)
	if m.attachedTo != "" && !m.frameShowing() {
		// A takeover surface while attached keeps the breadcrumb visible.
		header += sty.HeaderHint.Render("  " + m.breadcrumb())
	}
	facts := m.headerFacts()
	sep := sty.HeaderHint.Render(" · ")
	for {
		row := header
		for _, f := range facts {
			row += sep + sty.HeaderHint.Render(f.text)
		}
		if lipgloss.Width(row) <= width || len(facts) == 0 {
			return row
		}
		facts = shedHeaderFact(facts)
	}
}

// headerFact is one of the header's constants, and whether it is the model.
type headerFact struct {
	text  string
	model bool
	// chip is the sandbox indicator, the last fact to go: what the session
	// runs in outranks the model's name, because a reader who has lost it
	// can ask /model and cannot ask whether their commands are on this machine.
	chip bool
}

// headerFacts is what the header states after the title, in reading order.
// Each is left out where the session cannot state it: a host that handed
// over no survey of the checkout, a directory outside a repository has no
// branch, and a session asking for no reasoning names no level.
func (m Model) headerFacts() []headerFact {
	var facts []headerFact
	if p, ok := m.headerCheckout(); ok {
		if p.Display != "" {
			facts = append(facts, headerFact{text: p.Display})
		}
		if p.Repo {
			facts = append(facts, headerFact{text: resumeBranch(p)})
		}
	}
	if child, ok := m.attachedStatus(); ok {
		// The header names the agent whose transcript is on screen: the child,
		// then the model it is running on. Its status carries no reasoning
		// level, so none is stated — the session's would be another agent's —
		// and the plan word is left out for the same reason
		// (docs/interface/surfaces.md#the-input-frame).
		facts = append(facts, headerFact{text: child.Name})
		model := child.Model
		if model == "" {
			// A child no model was named for runs on the session's.
			model = m.modelName
		}
		if model != "" {
			facts = append(facts, headerFact{text: model, model: true})
		}
	} else {
		if m.modelName != "" {
			facts = append(facts, headerFact{text: m.modelName, model: true})
			// A word and not a colour: whether the plan or a key is paying is
			// the one thing a person on both would most want to see at a glance.
			if m.onPlan() {
				facts = append(facts, headerFact{text: planWord, model: true})
			}
		}
		if level := m.reasoningSegment(); level != "" {
			facts = append(facts, headerFact{text: level})
		}
	}
	if m.inSandbox() {
		facts = append(facts, headerFact{text: sandboxChip, chip: true})
	}
	return facts
}

// attachedStatus is the supervisor's status of the child the keyboard is in,
// and false with the keyboard in the session or a child it no longer lists.
func (m Model) attachedStatus() (subagent.Status, bool) {
	if m.attachedTo == "" || m.wiring.Subagents == nil {
		return subagent.Status{}, false
	}
	return m.wiring.Subagents.Get(m.attachedTo)
}

// headerCheckout is the survey the header's directory and branch are read
// from: the start screen's where the session has one, and otherwise the one
// a conversation is handed, since a conversation opened in a checkout is in
// that checkout as much as a coding session is.
func (m Model) headerCheckout() (project.Info, bool) {
	switch {
	case m.start != nil:
		return m.start.Project, true
	case m.wiring.Checkout != nil:
		return *m.wiring.Checkout, true
	}
	return project.Info{}, false
}

// rereadHeaderBranch asks git again which branch the checkout is on and puts
// the answer in the header. The header's facts come from the start survey,
// read once, so without this a session that switched branches goes on being
// headed by the branch it started on. It is asked only where the branch is
// known to have moved — a switch the session made, or a tree reading that saw
// the branch change — so an ordinary turn pays for no git call here.
//
// Only the branch is taken from the new reading: the rest of the survey is
// what the start screen stated about the checkout as it was opened, and the
// header states nothing else of it.
func (m *Model) rereadHeaderBranch() {
	if m.start == nil || m.start.Project.Dir == "" {
		return
	}
	now := project.RereadGit(m.start.Project)
	// A copy rather than a write through the pointer: the model is a value,
	// and every copy of it shares the one StartInfo.
	info := *m.start
	info.Project.Repo, info.Project.Branch, info.Project.Detached = now.Repo, now.Branch, now.Detached
	m.start = &info
}

// noteBranchSwitch rereads the header's branch when the call that just
// landed was the git tool switching branches.
func (m *Model) noteBranchSwitch(tool, args string) {
	if receipt.Build(receipt.Call{Name: tool, Args: args}).SwitchesBranch() {
		m.rereadHeaderBranch()
	}
}

// shedHeaderFact drops the rightmost fact that is neither the model nor the
// sandbox chip; then the model, and the chip only once nothing else is left.
func shedHeaderFact(facts []headerFact) []headerFact {
	for _, keep := range []func(headerFact) bool{
		func(f headerFact) bool { return !f.model && !f.chip },
		func(f headerFact) bool { return !f.chip },
		func(headerFact) bool { return true },
	} {
		for i := len(facts) - 1; i >= 0; i-- {
			if keep(facts[i]) {
				return append(facts[:i:i], facts[i+1:]...)
			}
		}
	}
	return facts
}

// paneView is what the transcript pane's rows hold: whichever overlay takes
// the pane over (overlay.go), or the transcript itself. A pane overlay draws
// no live tail under it, so the rectangle it is handed is the whole body and
// it does its own scrolling in it. One whose subject has gone — a diff closed
// out from under the state — draws nothing and the transcript stands.
func (m Model) paneView(area uv.Rectangle) string {
	if o := overlayFor(m.state); o != nil && o.place == placePane {
		if lines := o.Lines(m, area.Dx(), area.Dy()); lines != nil {
			return strings.Join(lines, "\n")
		}
	}
	return m.transcriptBody()
}

// liveTail is what holds the turn, drawn under the transcript while it works:
// the running command's row, the retry's wait, the wait for the housekeeping
// the status rail does not report (zone.go). It is the one part
// of the pane whose height is not fixed, so the layout asks it rather than
// assuming — the row it takes used to be spent without being budgeted for,
// which put the bottom of the frame one row past the bottom of the terminal.
//
// Attached, the child's session fills the pane and its liveness shows in the
// child-scoped status bar, not a parent notice.
func (m Model) liveTail(width int) string {
	if m.framed == nil {
		return m.resolveLiveTail(width)
	}
	if m.framed.tail == nil || m.framed.tail.width != width {
		m.framed.tail = &tailBlock{width: width, view: m.resolveLiveTail(width)}
	}
	return m.framed.tail.view
}

// resolveLiveTail is the block itself, rendered once per frame: what the
// turn is doing now, and nothing under it. A running turn draws no total
// line: the frame's status and the cockpit already count it, and the turn's
// last line appears when the turn ends
// (docs/interface/surfaces.md#the-turns-close).
func (m Model) resolveLiveTail(width int) string {
	return m.liveBlock(width)
}

// liveBlock is what the turn is doing now, under the transcript.
func (m Model) liveBlock(width int) string {
	if m.attachedTo != "" {
		return ""
	}
	switch m.state {
	case stateStreaming:
		if m.streaming != "" {
			return ""
		}
		// What the turn is doing is the status rail's to say, once, above
		// the prompt (turnstatus.go): a line here would name the same phase
		// a second time, in a second vocabulary, a few rows apart. That
		// holds for a compaction too: the transcript's last row is already
		// its `· Compacting conversation…` notice (context.go), and a
		// second line under it would say so twice.
		return ""
	case stateRunningCmd:
		// A fetch that is sitting out a host's refusal says so on its own
		// row, ahead of the generic notice: "Applying changes…" for twenty
		// seconds names neither what is happening nor why it is slow
		// (activity.go).
		if row, ok := m.fetchWaitRow(width); ok {
			return row
		}
		if m.approval.request != nil && m.approval.request.kind != approvalExec {
			return m.waitRow("applying the approved change", "", width)
		}
		// The running command renders as a live activity row whose tail is
		// its last output line; spinner ticks keep it fresh. Where the step
		// it belongs to is already a card, the card holds its tail and its
		// clock, and a second row here would state the command twice
		// (docs/interface/surfaces.md#the-step).
		if m.liveCardHoldsCommand() {
			return ""
		}
		return m.runningCommandRow(width)
	case stateClassifying:
		// The frame's status already says `deciding…`, which is this wait
		// in the turn's own vocabulary; a line here would be the same fact
		// twice, a few rows apart.
		return ""
	case stateCloseGate:
		return m.closeGateBlock(width)
	case stateRetryWait:
		if m.retry == nil {
			return ""
		}
		// The failure row is already in the transcript; this is the wait it
		// left, counting down to the next attempt.
		return m.retryWaitBlock(width)
	case stateModelList:
		return m.waitRow("listing the provider's models", "", width)
	}
	return ""
}

// waitRow is a wait that holds the turn, as a row of the zone: the still
// `·`, what it waits on, and how long it has waited. Still, because the
// frame's status is the one thing on screen that animates, and a spinner
// under the transcript would count the turn beside it
// (docs/interface/surfaces.md#the-input-frame).
func (m Model) waitRow(subject, aside string, width int) string {
	return components.RunRow{
		State: components.StateQueued, Kind: components.RunKindWait,
		Subject: subject, Aside: aside, Clock: m.waitClock(),
	}.View(width)
}

// liveTailHeight is what that block costs the transcript. It is measured
// rather than declared: a retry's wait is a row and its offers, and
// a constant saying otherwise was how the surface came to overrun the
// terminal by a row.
func (m Model) liveTailHeight() int {
	tail := m.liveTail(m.paneWidth())
	if tail == "" {
		return 0
	}
	return lipgloss.Height(tail)
}

// drawBottomPanel paints the surface's bottom rows: the command-center frame
// (docs/interface/surfaces.md#the-input-frame), or the divider +
// status-bar stack with whichever takeover surface replaced the input under
// it.
func (m Model) drawBottomPanel(scr uv.Screen, area uv.Rectangle, cur *cursorSink) {
	if m.frameShowing() {
		// A decision that has not been given the keyboard rides above the
		// frame, with the rail that names the keyboard's owner between them.
		var head, frame uv.Rectangle
		layout.Vertical(layout.Len(m.interruptHeight()), layout.Fill(1)).
			Split(area).Assign(&head, &frame)
		drawIn(scr, m.renderInterrupt(area.Dx()), head)
		m.drawPromptFrame(scr, frame, cur)
		return
	}
	drawIn(scr, m.takeoverPanel(area.Dx()), area)
	// The panel opens with the divider and the status bar, so whatever is
	// being typed into under them starts that far down.
	body := area
	body.Min.Y += dividerHeight + statusBarHeight
	if m.panel().lines == nil {
		// Nothing took the panel over, so what is under the status bar is
		// the draft — and the frameless layout leads it with the prompt
		// glyph (draftPanel), so the cursor starts that far in as well.
		body.Min.X += lipgloss.Width(m.plainPrompt())
	}
	cur.place(m.takeoverCursor(area.Dx()), body)
}

// takeoverCursor is where the terminal's cursor stands in the takeover panel,
// in the panel's own cells below the divider and the status bar: whichever
// mode is up and is typed into (the register's cursor column, overlay.go), or
// — on a terminal too narrow for the frame at all — the bare input that
// stands in for it. Every mode that offers none places none, and the terminal
// hides its cursor over it.
func (m Model) takeoverCursor(width int) *tea.Cursor {
	if m.agentList != nil || m.activeChildAsk() != nil {
		return nil
	}
	if o := overlayFor(m.state); o != nil {
		if o.cursor == nil {
			return nil
		}
		return o.cursor(m, width)
	}
	switch m.state {
	case stateInput, stateStreaming, stateRunningCmd, stateClassifying:
		// Below minFrameWidth the frame degrades to the bare input
		// (frame.go), which is still the draft and still owns the keyboard.
		return m.input.Cursor()
	}
	return nil
}

// takeoverPanel is the bottom of the surface when the prompt frame is not
// showing: the divider, the status bar, and under them whichever surface has
// the panel's rows — already rendered, because the vertical split had to
// render it to know how many rows to give it (layout.go).
func (m Model) takeoverPanel(width int) string {
	// One resolve, not one per read: a paint has the frame's, and a caller
	// with no frame — a test rendering this panel on its own — would
	// otherwise render the surface twice to ask it two questions.
	p := m.panel()
	body := p.view()
	if p.lines == nil {
		// Nothing took the panel over, so the draft box is what is under the
		// status bar and it renders itself — fitted, like every other body, to
		// the rows the split gave it, so a hint that wrapped onto a row the
		// split did not pay for cannot push the frame past the terminal.
		body = padPanel(strings.Split(m.draftPanel(), "\n"), p.height)
	}
	return dividerStyle(width) + "\n" + m.renderStatusBar(width) + "\n" + body
}

// draftPanel is the panel nothing has taken over: the draft box with the
// slash-command menu under it, or the one-line hint a full-screen surface
// leaves in the box's place while it holds the keyboard.
func (m Model) draftPanel() string {
	if o := overlayFor(m.state); o != nil && o.hint != nil {
		return m.paneHintRows(o)
	}
	inputView := m.draftView()
	// Below minFrameWidth there is no box, and the draft would otherwise be
	// blank rows under the status bar with nothing to say they are where you
	// type. The prompt glyph is what the design keeps at every width, so it
	// leads the first row here the way it leads the box's first row
	// (guidelines/layout-breakpoints).
	if gutter := m.plainPrompt(); gutter != "" {
		inputView = leadWithPrompt(gutter, inputView)
	}
	// The slash-command completion menu renders under the input.
	if m.completionActive() && m.attachedTo == "" && m.agentList == nil && m.activeChildAsk() == nil {
		inputView += "\n" + strings.Join(m.completionMenuLines(), "\n")
	}
	return inputView
}

// paneHintRows is the hint a full-screen surface leaves in the draft's place,
// wrapped at the panel's width. A hint is a run of offers, and a terminal
// narrower than the run stacks the rest onto the next row rather than cutting
// the way out off at the edge; the row it stacks onto is one the vertical
// split pays for (resolvePanel), which is why both read this one rendering.
func (m Model) paneHintRows(o *mode) string {
	return strings.Join(paneTones().Pack(o.hint(m), m.contentWidth()), "\n")
}

// plainPrompt is the prompt glyph the frameless layout draws in the box's
// place: below minFrameWidth the surface loses its frame, and the design
// keeps the bare glyph rather than leaving the draft as blank rows
// (guidelines/layout-breakpoints). It is empty wherever the box is drawn and
// wherever a full-screen surface has left a one-line hint in the draft's
// place, because the columns it costs are owed only where it is drawn.
//
// Attached, the frame's gutter names the child; a terminal this narrow has no
// columns for a breadcrumb, and what the design draws at this width is the
// glyph.
func (m Model) plainPrompt() string {
	if m.frameLayout() != framePlain {
		return ""
	}
	if o := overlayFor(m.state); o != nil && o.hint != nil {
		return ""
	}
	if m.attachedTo != "" {
		return sty.Frame.Idle.Render(draftGutter) + " "
	}
	return m.promptGutter()
}

// leadWithPrompt puts the glyph in front of the draft's first row and holds
// the rows under it at the same column, so a wrapped sentence stays one block
// rather than stepping back to the edge under its own first line.
func leadWithPrompt(gutter, view string) string {
	lines := strings.Split(view, "\n")
	pad := strings.Repeat(" ", lipgloss.Width(gutter))
	for i := range lines {
		if i == 0 {
			lines[i] = gutter + lines[i]
			continue
		}
		lines[i] = pad + lines[i]
	}
	return strings.Join(lines, "\n")
}
