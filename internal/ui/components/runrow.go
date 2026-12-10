package components

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
)

// The kinds a row under the transcript names in its verb column. They are the
// whole vocabulary of what can hold a turn or want the person while it works
// (docs/interface/surfaces.md#the-activity-row).
const (
	RunKindCommand = "run"
	RunKindWait    = "wait"
	RunKindRetry   = "retry"
	RunKindAgent   = "agent"
	RunKindAgents  = "agents"
	RunKindProcess = "proc"
)

// RunRow is one row under the transcript: what is holding the turn — a
// command, a wait, a retry — something that wants the person or went wrong,
// or the one line that counts the agents that are fine. Every one of them is
// this shape, on the activity row's grid: the gutter's `▎`, the state's mark
// from the state table, the kind in the verb column, the subject clipped to
// what is left, and on the right the state word and the clock in the grid's
// outcome and duration columns. A second line, indented under the subject,
// says why or what it printed last
// (docs/interface/surfaces.md#the-activity-row).
//
// It is a passive renderer: what is running and what the clock reads are the
// host's, read off the held clock.
type RunRow struct {
	// State is the mark and the tone, from the state table. Running is the
	// still `▸`: the frame's status is what animates for the turn.
	State State
	// Kind is one of the RunKind words.
	Kind string
	// Subject is what the row is about — the command, the agent's name, the
	// thing being waited on — and Aside what is said of it after a ` · `, in
	// dim: an agent's task, a process's command, an attempt's count. The two
	// clip as one field, the aside first.
	Subject, Aside string
	// Word is the state word, and it is drawn only where the state is not
	// running: `needs you`, `failed`, `exited 1`, `in 8s`. A row that is
	// simply running says so with its mark and its clock.
	Word string
	// Clock is how long it has been going, in the grid's duration column.
	Clock string
	// Note is the second line: a command's last line out, why an agent
	// stopped, a dead process's last words. It is foreign text, re-painted
	// into the palette, and it is the first thing the row gives up.
	Note string
	// Keys are offers the row makes while it holds the turn, on lines of
	// their own under the subject. They wrap rather than clip and are never
	// dropped, because an offer cut off the edge is a key that acts with
	// nothing on screen saying so.
	Keys []KeyOffer
	// Mutates says the row is a command, which takes the mutation rail's
	// accent in the gutter: shhh cannot know whether a command wrote
	// something, so it assumes it did
	// (docs/interface/principles.md#weight-tracks-risk).
	Mutates bool
}

// gutter is the row's `▎`: del where it broke or is stopped on the person,
// the warning tone where it ended without what it owed, the accent beside a
// command, and dim for everything else, which is chrome.
func (r RunRow) gutter() string {
	switch r.State {
	case StateFailed, StateWaiting, StateError:
		return sty.err.Render("▎")
	case StateUnreported, StateStalled, StateBlocked:
		return sty.accent.Render("▎")
	}
	if r.Mutates {
		return sty.accent.Render("▎")
	}
	return sty.dim.Render("▎")
}

// subjectStyle is bright while the row is running, as the activity row's
// subject is, and body text otherwise.
func (r RunRow) subjectStyle() lipgloss.Style {
	if r.State == StateRunning {
		return sty.bright
	}
	return sty.body
}

// target is the growing field as one run, so the grid clips it once.
func (r RunRow) target() string {
	if r.Aside == "" {
		return r.Subject
	}
	if r.Subject == "" {
		return r.Aside
	}
	return r.Subject + detailSep + r.Aside
}

// paintTarget paints the clipped field: the subject in the row's tone and
// the aside dim behind it. A field clipped into the subject is the subject.
func (r RunRow) paintTarget(s string) string {
	style := r.subjectStyle()
	if r.Aside != "" && r.Subject != "" {
		if rest, ok := strings.CutPrefix(s, r.Subject+detailSep); ok {
			return style.Render(r.Subject) + sty.dim.Render(detailSep+rest)
		}
	}
	if r.Subject == "" {
		return sty.dim.Render(s)
	}
	return style.Render(s)
}

// word is the state word in the state's tone, or nothing while it runs.
func (r RunRow) word() string {
	if r.Word == "" {
		return ""
	}
	return stateTable[r.State].tone(sty).Render(r.Word)
}

// lead is the fixed columns ahead of the subject: the marker gutter held
// clear, the `▎`, the mark and the kind.
func (r RunRow) lead() string {
	mark := stateTable[r.State].mark
	if mark == "" {
		mark = " "
	}
	return strings.Repeat(" ", ptrWidth) + r.gutter() +
		stateTable[r.State].tone(sty).Render(mark) + " " + verbFieldIn(r.Kind, r.subjectStyle())
}

// Head is the row's first line alone, for a host short of rows: the second
// line is the first thing the row gives up.
func (r RunRow) Head(width int) string {
	word := r.word()
	if word != "" {
		// Two more columns than the grid's own gap. A state word here is a
		// time as often as not — `in 8s` beside a clock of `1m 02s` — and at
		// the grid's one column the two read as one phrase. The gap is held
		// whether or not a clock is drawn, so the word's column does not move.
		word += strings.Repeat(" ", runWordGap)
	}
	return gridLineWith(r.lead(), r.target(), r.paintTarget, word, r.Clock, width)
}

// runWordGap is what the row adds to the grid's gap between the state word
// and the clock.
const runWordGap = 2

// View renders the row and the lines under it at the given width. The note
// goes where the subject would be squeezed under minTargetWidth, because the
// subject is what the note is about; the offers stay at every width.
func (r RunRow) View(width int) string {
	lines := []string{r.Head(width)}
	if r.Note != "" && r.roomy(width) {
		lines = append(lines, indented(r.Note, leadWidth, width))
	}
	if len(r.Keys) > 0 {
		pad := strings.Repeat(" ", leadWidth)
		inner := max(width-leadWidth, 1)
		if inner < r.widestOffer() {
			// An offer that would fold inside itself under the subject moves
			// out to the detail body's column rather than break mid-label.
			pad, inner = strings.Repeat(" ", detailIndent), max(width-detailIndent, 1)
		}
		for _, k := range packOffers(r.Keys, inner) {
			lines = append(lines, pad+k)
		}
	}
	return strings.Join(lines, "\n")
}

// RunFold is the line under the rows a host had no room for, in the
// subject's column: how many there are, since a fold says what it swallowed
// (docs/interface/principles.md#fold-never-hide).
func RunFold(n, width int) string {
	return strings.Repeat(" ", leadWidth) + sty.dim.Render(Clip(fmt.Sprintf("… %d more", n), max(width-leadWidth, 1)))
}

// widestOffer is the columns the longest of the row's offers takes whole.
func (r RunRow) widestOffer() int {
	w := 0
	for _, k := range r.Keys {
		w = max(w, lipgloss.Width(k.Key+" "+k.Label))
	}
	return w
}

// roomy reports whether the subject keeps at least minTargetWidth at this
// width beside the state word and the clock.
func (r RunRow) roomy(width int) bool {
	right := durGap + durWidth
	if w := lipgloss.Width(r.Word); w > 0 {
		right += w + runWordGap + 2
	}
	return width-leadWidth-right >= minTargetWidth
}
