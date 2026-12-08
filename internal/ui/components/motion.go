package components

// The one question every moving thing asks: may I move. `appearance.still` is
// a person's answer, and it is package-wide for the reason the palette is:
// the components contract is View(width) string, which leaves nowhere to
// thread a setting through, and a surface that carried its own copy would be
// one that forgot to ask.
//
// Everything that animates asks MotionAllowed, or goes through a helper here
// that does: the spinner's glyph, the working label's entrance and sweep, the
// counters' climb, the cursor a field draws itself, and every timer a host
// would start to repaint a clock. A host that schedules a tick without asking
// is caught by the source check in internal/ui (motion_test.go), so a new
// animation has one thing to ask and a test that fails until it does.
//
// Stilled does not mean stale. What is drawn is the same screen with the
// motion taken out: the spinner is the state table's `▸` beside its word, the
// label is its settled self, a counter lands at once, and a clock is redrawn
// when something else redraws its row and otherwise every StillClockInterval.
// The terminal's own cursor blink is the terminal's and out of reach here.
//
// See docs/interface/principles.md#motion-can-be-stilled.

import (
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"

	"charm.land/bubbles/v2/spinner"
)

// StillClockInterval is the slowest a stilled screen lets an elapsed-time
// readout go without a redraw, and the only cadence a stilled host ticks at.
const StillClockInterval = 10 * time.Second

var still atomic.Bool

// SetStill turns motion off or back on for every surface in the process. A
// field's caret is part of the palette's styles, so they are rebuilt when the
// answer moves.
func SetStill(on bool) {
	if still.Swap(on) != on {
		applyPalette()
	}
}

// Still reports whether motion has been turned off.
func Still() bool { return still.Load() }

// MotionAllowed is the one question: nothing that moves with no event behind
// it is drawn, or scheduled, while this is false.
func MotionAllowed() bool { return !still.Load() }

// ClockEvery is how often a host repaints a readout that counts time: the
// interval it asked for, or StillClockInterval where that is longer and the
// screen is stilled.
func ClockEvery(d time.Duration) time.Duration {
	if still.Load() {
		return max(d, StillClockInterval)
	}
	return d
}

// SpinnerTick starts a Bubble Tea spinner's chain, or nothing when the screen
// is stilled: a spinner that never ticks never leaves its first frame, which
// SpinnerView draws as the state table's mark.
func SpinnerTick(s spinner.Model) tea.Cmd {
	if still.Load() {
		return nil
	}
	return s.Tick
}

// SpinnerView is the spinner model's frame, or the state table's running mark
// when the screen is stilled. The mark is the glyph that already means
// working, painted as the frame is.
func SpinnerView(s spinner.Model) string {
	if still.Load() {
		return sty.spinText.Render(StateRunning.Glyph())
	}
	return s.View()
}

// SpinnerWorded is SpinnerView for a spinner that stands alone with no word
// of its own beside it: the state table's word follows the frame or the mark,
// because motion never says a state alone
// (docs/interface/principles.md#motion-can-be-stilled).
func SpinnerWorded(s spinner.Model) string {
	return SpinnerView(s) + " " + sty.spinText.Render(StateRunning.Word())
}
