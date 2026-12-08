package components

// Meters (docs/interface/README.md). Every quantitative glyph run in
// the product is one of three things — a block meter, a sparkline, or the
// spinner — and each has exactly one implementation here, so the context bar,
// step progress, agent lanes and the retry countdown cannot drift apart.
//
// Two rules are enforced rather than documented. A meter always states its
// percent or count in text beside its bar: a bar alone is a shape, not a
// number, and the bar and the number turn colour together. The spinner always
// names what is running: motion without a subject says only that something is
// happening. And a ratio is never fabricated — a lane whose agent declared no
// step count gets the spinner, not a bar drawn against a denominator nobody
// supplied.

import (
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/lipgloss/v2"
)

// Meter cell counts by role. The only supported widths: a meter that
// wants some other count is a meter that is drifting. The rail's is the count
// at the rail's own floor — a rail with more columns asks railCells for them.
const (
	meterCellsVitals    = 8  // the context meter in the vitals rail
	meterCellsRail      = 22 // context and step progress in the inspector rail
	meterCellsAgent     = 5  // an agent lane's progress
	meterCellsCountdown = 20 // a retry countdown
)

// railCells is a rail run's cell count at a rail width: the role's count at
// the narrowest rail, and one more cell for each column the rail has above
// it. The extra columns go to the run rather than to the gap beside it,
// because the gap is what a wider rail would otherwise be
// (docs/interface/surfaces.md#the-inspector-rail).
func railCells(base, width int) int {
	return base + max(width-InspectorWidth, 0)
}

// SparkCellsRailMax is the longest burn run the rail can ask for — railCells
// at the rail's ceiling. A host feeding the series keeps this many samples,
// so the widest rail is never a run with cells nobody gave it a value for.
const SparkCellsRailMax = sparkCellCount + InspectorMaxWidth - InspectorWidth

// Context-meter warning thresholds, matching the window trim's warnings.
// Hosts with their own thresholds override them per meter.
const (
	ctxWarnPct  = 70
	ctxAlertPct = 90
)

// meterTone selects how a meter colours its cells and its number.
type meterTone int

const (
	// meterPressure colours by the value: add below the warn threshold,
	// accent from it, del from the alert threshold — where it also goes bold.
	// This is the context meter, in both rails and in the pressure card.
	meterPressure meterTone = iota
	// meterProgress is step progress: the completed cells add, the cells of
	// the step in flight spin, the rest dim.
	meterProgress
	// meterAgent is an agent lane — always info. A lane is never colour-coded
	// by health.
	meterAgent
	// meterCountdown is a draining countdown — always accent.
	meterCountdown
	// MeterCategory is the metrics screen's category meter: one share of a total
	// nobody set a threshold on — where the money went, how the answers came
	// back. Always accent, never the context ladder, because a threshold
	// colour here would imply a limit that does not exist.
	MeterCategory
	// MeterUnasked is a category meter over a share that is a cost nobody
	// asked for — the retries row, and the requests that never answered.
	// Del, for the same reason the ladder's own top rung is: this is the
	// part of the total the reader would rather not have paid.
	MeterUnasked
)

// Meter is the block meter: `▰` filled, `▱` empty. Never a bar element, never
// a percentage without its bar, never a bar without its number.
type Meter struct {
	// pctValue is the fill, 0–100; values outside the range are clamped.
	pctValue int
	// cellCount is the bar's width; 0 means meterCellsRail.
	cellCount int
	tone      meterTone
	// labelText is the optional leading field — the "ctx" of the vitals rail, or
	// the percent itself when the host wants the number ahead of the bar.
	labelText string
	// Text is what the meter states after its bar. Empty means its own
	// percent, because the bar is never the only carrier of the value.
	Text string
	// valueFirst states that number ahead of the bar instead of after it —
	// `ctx 62% ▰▰▰▰▰▱▱▱`, which is the shape every rail carrying a context
	// meter draws. The value stays beside the bar and stays in the meter's
	// own colour; only the side it stands on changes, and nothing follows the
	// bar (docs/interface/surfaces.md#the-input-frame).
	valueFirst bool
	// warn and alert override meterPressure's thresholds (0 keeps 70/90), so
	// a meter matches the host's own trim warnings.
	warn, alert int
	// running is how many of the filled cells belong to the step in flight
	// (meterProgress only); they render in spin, the rest in add.
	running int
}

// stepMeter is the step-progress meter for step of steps: the completed steps
// filled, the step in flight taking its own slice of cells in spin, and the
// count stated beside the bar. It returns ok=false when no total was
// declared — there is no honest ratio to draw.
func stepMeter(step, steps, cells int, running bool) (Meter, bool) {
	if steps <= 0 {
		return Meter{}, false
	}
	if cells <= 0 {
		cells = meterCellsRail
	}
	step = min(max(step, 0), steps)
	m := Meter{
		pctValue:  step * 100 / steps,
		cellCount: cells,
		tone:      meterProgress,
		Text:      fmt.Sprintf("step %d of %d", step, steps),
	}
	if running && step > 0 {
		m.running = max(cells/steps, 1)
	}
	return m, true
}

// sprintMeter is the sprint board's progress: how many of a set's items are
// finished, out of the ones the backlog still holds. It is the step meter's
// bar under the set's own noun — a sprint's items are not stages of one
// thing, and "step 3 of 7" would read as a run rather than as a week. It
// returns ok=false for a set with nothing in it, because a bar drawn against
// a total of nothing is a bar that says a sprint is finished.
func sprintMeter(done, total, cells int) (Meter, bool) {
	m, ok := stepMeter(done, total, cells, false)
	if !ok {
		return Meter{}, false
	}
	m.Text = fmt.Sprintf("%d of %d done", min(max(done, 0), total), total)
	return m, true
}

// AgentMeter is a lane's progress meter — five cells, always info, and only
// when the child declared a step count. A lane without one gets the
// Spinner, because a bar drawn against a denominator nobody supplied is a
// number the interface invented.
func AgentMeter(step, steps int) (Meter, bool) {
	m, ok := stepMeter(step, steps, meterCellsAgent, false)
	if !ok {
		return Meter{}, false
	}
	m.tone = meterAgent
	return m, true
}

// style is the meter's colour, so a host stating the value in its own row can
// colour the number to match the bar.
func (m Meter) style() lipgloss.Style {
	switch m.tone {
	case meterProgress:
		return sty.add
	case meterAgent:
		return sty.info
	case meterCountdown, MeterCategory:
		return sty.accent
	case MeterUnasked:
		return sty.del
	default:
		return ctxStyle(min(max(m.pctValue, 0), 100), m.warn, m.alert)
	}
}

// View renders the meter: leading label, bar, and the value stated beside it.
// The fill and the number are the meter's own colour and turn together; the
// track between them does not, because a track is not part of the value.
//
// valueFirst moves the number into the label, so the bar is the last thing on
// the row rather than the first — the value is beside the bar either way,
// which is the rule.
func (m Meter) View() string {
	if m.valueFirst {
		return join(m.label(), m.bar())
	}
	return join(m.label(), m.bar(), m.style().Render(m.text()))
}

// label is the leading field — dim for step progress, and in the meter's own
// colour otherwise, where the label names the value the bar is about ("ctx")
// and, under valueFirst, states it as well.
// A meter without one renders nothing at all rather than a styled empty
// string: an empty Render is a pair of escapes, which join keeps and spaces,
// and the row would then sit one column right of the row above it
// (docs/interface/surfaces.md#the-inspector-rail).
func (m Meter) label() string {
	label := m.labelText
	if m.valueFirst {
		label = strings.TrimSpace(label + " " + m.text())
	}
	if label == "" {
		return ""
	}
	if m.tone == meterProgress {
		return sty.dim.Render(label)
	}
	return m.style().Render(label)
}

// bar is the styled bar alone, for a host that states the meter's value
// elsewhere on the same row — the inspector rail right-aligns its token count
// at the rail's edge. A host using it still has to state that number: the
// rule is that the value is beside the bar, not that View wrote it.
func (m Meter) bar() string {
	cells, pct := m.cells(), m.pct()
	filled := meterFill(pct, cells)
	// The track is chrome under every tone: an unfilled cell is the shape the
	// fill is measured against, not a quantity of its own, so it is the same
	// neutral grey whatever the fill is doing — never bold, and never the
	// fill's own colour, which would draw a full bar at every percentage.
	track := meterRun(sty.dim, "▱", cells-filled)
	if m.tone != meterProgress {
		return meterRun(m.style(), "▰", filled) + track
	}
	// The only two-colour fill: the run in flight is motion, and motion is
	// never the same colour as what is already done.
	// It is also a glyph of its own: `▸` is what a running step wears in every
	// list, so the cells in flight differ from the finished ones by shape and
	// not by hue alone.
	spin := min(max(m.running, 0), filled)
	return meterRun(sty.add, "▰", filled-spin) + meterRun(sty.spinText, "▸", spin) + track
}

func (m Meter) cells() int {
	if m.cellCount <= 0 {
		return meterCellsRail
	}
	return m.cellCount
}

func (m Meter) pct() int { return min(max(m.pctValue, 0), 100) }

// text is what the meter states beside its bar — the host's own count, or the
// percent when it gave none.
func (m Meter) text() string {
	text := m.Text
	if text == "" {
		text = fmt.Sprintf("%d%%", m.pct())
	}
	if m.tone == meterPressure {
		return join(text, ctxLevel(m.pct(), m.warn, m.alert))
	}
	return text
}

// join spaces the present fields of a meter row.
func join(fields ...string) string {
	var out []string
	for _, f := range fields {
		if f != "" {
			out = append(out, f)
		}
	}
	return strings.Join(out, " ")
}

// meterRun is n cells of one glyph in one style, and nothing at all for a run
// of none — the same reason label has: styling an empty string writes a pair
// of escapes, and a bar concatenated from styled runs would carry one for
// every run it does not have.
func meterRun(style lipgloss.Style, glyph string, n int) string {
	if n <= 0 {
		return ""
	}
	return style.Render(strings.Repeat(glyph, n))
}

// meterFill is the cell count for a percentage. Cells are truncated rather
// than rounded, so a bar only fills completely at 100%, with one exception: a
// non-zero percentage always shows at least one cell, because an empty bar
// beside "1%" reads as nothing running.
func meterFill(pct, cells int) int {
	filled := pct * cells / 100
	if filled == 0 && pct > 0 {
		filled = 1
	}
	return min(filled, cells)
}

// ctxStyle colours the context meter and its number together: healthy
// in add, pressured in accent, and bold del once compaction is the next
// thing that should happen.
func ctxStyle(pct, warn, alert int) lipgloss.Style {
	if warn <= 0 {
		warn = ctxWarnPct
	}
	if alert <= 0 {
		alert = ctxAlertPct
	}
	switch {
	case pct >= alert:
		return sty.err.Bold(true)
	case pct >= warn:
		return sty.accent
	default:
		return sty.add
	}
}

// ctxLevel is the word beside a context number once the window is worth
// acting on: "high" from the warn threshold, "critical" from the alert one,
// and nothing below. The fill and the number change colour at the same two
// thresholds, so a reader without the hue still learns which rung they are on
// (docs/interface/principles.md#colour-never-carries-meaning-alone).
func ctxLevel(pct, warn, alert int) string {
	if warn <= 0 {
		warn = ctxWarnPct
	}
	if alert <= 0 {
		alert = ctxAlertPct
	}
	switch {
	case pct >= alert:
		return "critical"
	case pct >= warn:
		return "high"
	default:
		return ""
	}
}

// sparkCellCount is the sparkline's fixed cell count: eight rounds, the last
// eight samples, no more.
const sparkCellCount = 8

// sparkline is the `▁▂▃▄▅▆▇█` run — tokens per round in the CONTEXT block,
// and nothing else so far. It is a shape, not a measurement; the numbers
// beside it are the measurement, which is why it is always dimmer and never
// coloured.
type sparkline struct {
	// values is the series, oldest first; only the last cells samples are
	// drawn.
	values []float64
	// cells is the run's width; 0 means sparkCellCount.
	cells int
}

// view renders the run. An empty series renders nothing at all rather than a
// flat line, because a series with no samples has no shape.
func (s sparkline) view() string {
	cells := s.cells
	if cells <= 0 {
		cells = sparkCellCount
	}
	run := sparkCells(s.values, cells)
	if run == "" {
		return ""
	}
	return sty.dimmer.Render(run)
}

// sparkCells renders the last cells values of a series as a ▁▂▃▄▅▆▇█ run,
// scaled to the series' own maximum, unstyled. A flat series is a flat run at
// full height — the shape is honest about having no variation — and an
// all-zero series is a flat run at the floor.
func sparkCells(series []float64, cells int) string {
	if len(series) == 0 || cells <= 0 {
		return ""
	}
	if len(series) > cells {
		series = series[len(series)-cells:]
	}
	ramp := []rune("▁▂▃▄▅▆▇█")
	maxV := series[0]
	for _, v := range series {
		if v > maxV {
			maxV = v
		}
	}
	var b strings.Builder
	for _, v := range series {
		idx := 0
		if maxV > 0 {
			idx = int(v / maxV * float64(len(ramp)-1))
		}
		b.WriteRune(ramp[min(max(idx, 0), len(ramp)-1)])
	}
	return b.String()
}

// SpinnerFrames is the product's only animation. Anything else that
// wants to move gets a meter.
var SpinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧"}

// SpinnerInterval is the frame cadence.
const SpinnerInterval = 80 * time.Millisecond

// Spinner is one frame of that animation beside the word naming what is
// running. Hosts that animate with Bubble Tea use NewSpinnerModel; hosts that
// render a passive surface (the inspector rail) pass the frame index they are
// ticking.
type Spinner struct {
	Frame int
	// label names what is running ("running go test"). Without it the spinner
	// renders nothing: motion with no subject reports only that the program
	// is alive, which the user can already see.
	label string
	// elapsed is the optional wall-clock tail ("3s").
	elapsed string
}

// Glyph is the current frame, or the state table's running mark when the
// screen is stilled (motion.go): the word beside it was always the label, so
// what stands where a frame turned is a mark and that word.
func (s Spinner) Glyph() string {
	if !MotionAllowed() {
		return StateRunning.Glyph()
	}
	n := len(SpinnerFrames)
	return SpinnerFrames[((s.Frame%n)+n)%n]
}

// view renders the frame, its label, and any elapsed time.
func (s Spinner) view() string {
	if s.label == "" {
		return ""
	}
	out := sty.spinText.Render(s.Glyph() + " " + s.label)
	if s.elapsed != "" {
		out += sty.dim.Render(" · " + s.elapsed)
	}
	return out
}

// NewSpinnerModel is the Bubble Tea spinner every animating host uses, so the
// frame set and the 80ms cadence live in one place.
func NewSpinnerModel() spinner.Model {
	s := spinner.New()
	s.Spinner = spinner.Spinner{Frames: SpinnerFrames, FPS: SpinnerInterval}
	s.Style = sty.spinText
	return s
}
