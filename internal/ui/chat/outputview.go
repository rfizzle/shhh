package chat

// The full-screen output view (docs/interface/surfaces.md#the-activity-row):
// the depth past a row's in-place body. A command's output, a read's file
// content or a search's matches opens whole here from reading mode's [enter]
// when the bounded body was not all of it, and the command approval card's
// [enter] opens its own facts the same way — the host the full-screen diff uses,
// with lines for hunks. Esc returns to wherever it was opened from; esc
// never destroys.

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/rfizzle/agentcore/agent"
	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/rfizzle/shhh/internal/ui/keys"
)

// noOutputEntry marks a view that came from no transcript row — the command
// card's full view — so [enter] has no row to fold and simply leaves.
const noOutputEntry = -1

// openOutputFull takes the viewer full screen; esc returns to ret. idx is
// the transcript entry the view came from, or noOutputEntry — which is also
// what tells the view it has no row for [enter] to close.
func (m Model) openOutputFull(v *components.OutputView, idx int, ret state) (tea.Model, tea.Cmd) {
	v.Rowless = idx == noOutputEntry
	m.fullOutput = v
	m.outputIdx = idx
	m.outputReturn = ret
	m.enterSurface(stateOutputFull)
	return m, nil
}

// rowOutputView builds the full-screen view of one row's body: the row's own
// words as the title, and the whole stored result — already bounded upstream
// by the evidence store — as the lines.
func (m Model) rowOutputView(e entry) *components.OutputView {
	if e.kind == entryFanout {
		// A fan-out block's body is its children's reports, which live on
		// the supervisor rather than on the row (fanout.go).
		return m.fanoutOutputView(e)
	}
	if e.fold != nil {
		// A sent paste's body is on its row rather than in the store:
		// nothing trimmed it and nothing can page it back (attachments.go).
		return pasteOutputView(e)
	}
	return &components.OutputView{
		Title: strings.TrimSpace(m.receiptOf(e).Title()),
		Lines: m.rowOutputLines(e),
	}
}

// rowOutputLines is what the full screen shows for a row: its stored body,
// or — for a row the window trim took the body of (context.go) — the
// original paged back out of the evidence store. The offer is the point of
// keeping it there: the transcript let the text go to keep the session
// small, and this is the one surface that gives it back
// (docs/capabilities/evidence.md#a-trim-makes-the-same-promise).
//
// A store that no longer holds it says so rather than opening a screen with
// a placeholder on it: a purge is a thing that happens, and the row is still
// the account of what ran.
func (m Model) rowOutputLines(e entry) []string {
	lines := outputLines(e)
	if e.elided == nil {
		return lines
	}
	// The same bound the sources screen opens a stored page under, and for
	// the same reason: the viewer holds what it is given in memory.
	if text, ok := m.readEvidence(e.elided.evidence, sourcesOpen); ok {
		return strings.Split(strings.TrimRight(text, "\n"), "\n")
	}
	return append(lines, "", "The full output is no longer in the evidence store.")
}

// opensFullOutput reports whether a row has more behind its body than the
// in-place window shows: more lines than the window holds, or a body the
// window trim replaced whose original the evidence store can still page
// back. Without the second case an elided row is one line and the cycle
// stops at it, which is the offer being made and not taken.
func (e entry) opensFullOutput(lines []string) bool {
	if e.elided != nil {
		return e.elided.evidence != ""
	}
	return len(lines) > maxExpandedResultLines
}

// outputLines is a row's detail body as the transcript shows it: the stored
// result split into lines, and nothing at all for a call that never ran —
// denied, cancelled, or still pending (activity.go clears those the same
// way).
func outputLines(e entry) []string {
	result := e.toolResult
	if e.kind != entryCommand {
		switch {
		case e.deniedBy != "", result == pendingToolResult, result == agent.CancelledResult:
			return nil
		}
	}
	if strings.TrimSpace(result) == "" {
		return nil
	}
	return strings.Split(strings.TrimRight(result, "\n"), "\n")
}

// updateOutputFull routes keys to the full-screen viewer; esc and q return
// to where it was opened from, and [enter] — the depth past full screen —
// folds the row the view came from on its way out.
func (m Model) updateOutputFull(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.fullOutput == nil {
		return m.closeOutputFull()
	}
	m.fullOutput.Height = m.viewportHeight()
	done, result := m.fullOutput.Update(msg)
	if !done {
		return m, nil
	}
	if result == components.OutputCollapse {
		if es := *m.entries(); m.outputIdx >= 0 && m.outputIdx < len(es) {
			es[m.outputIdx].expanded = false
		}
	}
	return m.closeOutputFull()
}

// closeOutputFull returns from the full screen to wherever it was opened
// from — reading mode, or the approval card.
func (m Model) closeOutputFull() (tea.Model, tea.Cmd) {
	m.fullOutput = nil
	m.outputIdx = noOutputEntry
	if m.outputReturn.isSurface() {
		m.state = m.outputReturn
	} else {
		m.leaveSurface()
	}
	m.outputReturn = stateInput
	m.invalidateRenderCache()
	// The chrome the view borrowed is given back, which resizes the pane and
	// takes it to the live end (syncViewport); where the reader was is read
	// first.
	top := m.viewport.YOffset()
	m.syncViewport()
	switch m.state {
	case stateFocus:
		m.refreshFocusView()
	case stateConfirmRun, stateQuestion:
		// A decision was still waiting when the screen opened and is still
		// waiting now, so the pane comes back where it was rather than at the
		// live end: the reader has not moved, only read something.
		m.viewport.SetLines(m.renderHistoryLines())
	default:
		if m.pointerLit() {
			// Opened from the prompt over the pointer, so the pane comes
			// back to the pointed row and not to the live end.
			m.refreshCursorView()
			break
		}
		m.viewport.SetLines(m.renderHistoryLines())
		if m.atBottom {
			m.viewport.GotoBottom()
		} else {
			// A reader scrolled up to the row they opened is back at it: the
			// view was a look at the row, and the pane did not move.
			m.viewport.SetYOffset(top)
		}
	}
	return m, nil
}

// renderOutputFullHint fills the input area while the full screen shows.
func (m Model) renderOutputFullHint() []hintSeg {
	label := seg(keys.Output.Back)
	switch m.outputReturn {
	case stateConfirmRun:
		label = segAs(keys.Output.Back, components.EscWaits)
	case stateQuestion:
		label = segAs(keys.Output.Back, components.EscWaits)
	case stateReading:
		// A run's kept output, opened from the alerts tab, goes back to its
		// runs rather than to the prompt the reading itself goes back to.
		if r := m.screens.reading(); r != nil && r.at == tabAlerts {
			label = segAs(keys.Output.Back, components.EscBack)
		}
	}
	return []hintSeg{label}
}
