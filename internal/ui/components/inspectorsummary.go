package components

// The rail's SUMMARY block: the reading a cheap model gives a finished turn,
// and the vocabulary its verdict is drawn in. It is a file of its own because
// it is the one block that carries prose rather than fields, so the wrapping
// rules and the words a verdict may say are decided here and nowhere else.

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
)

// InspectorSummary is the SUMMARY block: a cheap model's read of what
// the session is doing and whether it is still doing what was asked. It is
// the one block that is not a count — the numbers under it say how much has
// happened, and this says what.
type InspectorSummary struct {
	// Text is the reading itself, in the model's own words. It is wrapped to
	// the rail rather than clipped, because a sentence cut at 44 columns is a
	// sentence nobody can finish.
	Text string
	// State is the reading's judgement, drawn as its own row.
	State SummaryTone
	// Reason qualifies a state that is not on target, and is empty otherwise
	// — a departure the reader can see is worth a row, and "on target
	// because…" is the model narrating.
	Reason string
	// Round is the tool round the reading was taken at, which the heading
	// states. A summary without it is a claim about now that nobody can
	// check.
	Round int
	// Stale marks a reading the session has outrun — a refresh that failed,
	// or one still in flight past its interval. The heading says so rather
	// than letting an old sentence pass for a current one.
	Stale bool
	// Age is how many rounds the session has gone on since the reading was
	// taken. Past SummaryBehindRounds the heading says how far and the verdict
	// is no longer drawn as the state of the session.
	Age int
	// Asked marks the reading the person asked for with /status. The quiet
	// rail draws it while it is current, whatever its verdict: asking is
	// saying the answer is wanted on screen.
	Asked bool
}

// SummaryBehindRounds is how far behind the session a reading may be and still
// be drawn as current. Three is the schedule's own first-reading round: a
// reading older than the span the schedule counts a first reading in is one
// the reader should not take for the present.
const SummaryBehindRounds = 3

// Behind reports whether the reading is too old to be drawn as the session's
// state.
func (s InspectorSummary) Behind() bool { return s.Round > 0 && s.Age > SummaryBehindRounds }

// summaryStamp is the heading's right-hand field: the round the reading was
// taken at, and past the bound how many rounds ago that was.
func (s InspectorSummary) summaryStamp() string {
	switch {
	case s.Round <= 0:
		return ""
	case s.Behind():
		return fmt.Sprintf("round %d · %d rounds ago", s.Round, s.Age)
	}
	return fmt.Sprintf("as of round %d", s.Round)
}

// SummaryBehindLabel is the verdict of a reading that is behind: dim, with the
// round it was true at and no state glyph, so it cannot be read as a claim
// about now (docs/interface/surfaces.md#the-session-summary).
func SummaryBehindLabel(s SummaryTone, round int) string {
	return sty.dim.Render(fmt.Sprintf("· %s at round %d", SummaryWord(s), round))
}

// summaryTitle is the heading's left part. It is one small piece so the
// heading can take a suffix after the word SUMMARY without the rest of the
// block knowing.
func summaryTitle() string { return "SUMMARY" }

// SummaryTone is the rail's rendering of a summary's state. It mirrors
// sidejobs.SummaryState; the component keeps its own type for the same reason
// PlanStepState is not the transcript's own — the rail draws, it does not
// import the session's vocabulary.
type SummaryTone int

const (
	// SummaryUnclear is the reading that could not tell.
	SummaryUnclear SummaryTone = iota
	// SummaryOnTarget is the run still serving the instruction it started
	// from.
	SummaryOnTarget
	// SummaryOffTarget is the run that has departed from it.
	SummaryOffTarget
	// SummarySufficient is the run still on its instruction that has found
	// what it needs and has not started acting on it.
	SummarySufficient
)

// summaryLines is how many wrapped rows the reading may take. Three is what
// two short sentences need at this width; a model that wrote more has written
// more than the block asked for, and the rest folds.
const summaryLines = 3

// summaryReasonLines is how many rows a departure's reason may take under the
// state row. Two, because a reason that needs three is not a reason, it is a
// second summary.
const summaryReasonLines = 2

// summaryBlock is the rail's one prose block. It sits first because
// it is the answer the rest of the rail is the detail of: SUMMARY says what
// is happening, THIS TURN says how far through, CHANGES says what it cost the
// workspace.
//
// The state row is drawn in every state, including on target. PLAN's drift
// line is not — "no drift is not news" — and the difference is where the two
// come from: PLAN's drift is computed from the plan and the steps taken, so
// its absence is a fact, while this is a model's judgement, and a block that
// went quiet when the judgement was "fine" would be indistinguishable from
// one whose reading failed.
func (r InspectorRail) summaryBlock(width int) (railBlock, bool) {
	s := r.Summary
	if s == nil || strings.TrimSpace(s.Text) == "" {
		return railBlock{}, false
	}
	var fields []string
	if stamp := s.summaryStamp(); stamp != "" {
		fields = append(fields, stamp)
	}
	metaStyle := sty.dim
	if s.Stale {
		// An old reading is still the best reading there is — it is just not
		// a current one, and the heading is where that is said.
		fields, metaStyle = append(fields, "stale"), sty.accent
	}
	meta := strings.Join(fields, " · ")
	title := summaryTitle()
	b := railBlock{heading: r.whoseHeading(title, meta, metaStyle, width), class: railLive}
	if s.State == SummaryOffTarget && !s.Behind() {
		// A run that has left its instruction is the one reading that asks
		// something of the reader. One that is behind asks nothing: it is not
		// known to still be true.
		b.class = railAsks
	}
	// Collapsed, the verdict moves into the heading beside the round it was
	// taken at, and a stale reading still says so.
	collapsed := SummaryLabel(s.State)
	if s.Behind() {
		collapsed = SummaryBehindLabel(s.State, s.Round) + sty.dim.Render(fmt.Sprintf(" · %d rounds ago", s.Age))
	} else if s.Round > 0 {
		collapsed += sty.dim.Render(fmt.Sprintf(" · round %d", s.Round))
	}
	if s.Stale {
		collapsed += sty.dim.Render(" · ") + sty.accent.Render("stale")
	}
	b.collapsedHeading = r.whoseHeading(title, collapsed, metaStyle, width)

	lines := Wrap(s.Text, width-inspectorIndent)
	if len(lines) > summaryLines {
		lines = lines[:summaryLines]
		lines[summaryLines-1] = Clip(lines[summaryLines-1], width-inspectorIndent-1) + "…"
	}
	for i, line := range lines {
		// The first line is pinned: a block truncated to its heading would
		// leave the rail with a word and no sentence, and the sentence is the
		// whole block. The rest fold from the bottom like any other rows.
		row := indentRow(sty.body.Render(line), width)
		if i == 0 {
			b.pin(row)
			continue
		}
		b.add(row)
	}

	verdict := SummaryLabel(s.State)
	if s.Behind() {
		verdict = SummaryBehindLabel(s.State, s.Round)
	}
	b.rows = append(b.rows, railLine{text: indentRow(verdict, width), pinned: true, stated: true})
	// The reason gets its own rows rather than a suffix on the state row: it
	// is the whole content of a departure, and at 46 columns a suffix is a
	// reason clipped mid-word. It follows its state the way an alert's note
	// follows its alert in CHANGES — one indent further in, dim, bounded.
	for i, line := range Wrap(s.Reason, width-inspectorIndent-2) {
		if s.Reason == "" || i >= summaryReasonLines {
			break
		}
		b.pin(railRow(sty.dim.Render(line), "", width, inspectorIndent+2))
	}
	return b, true
}

// speaks reports whether the reading has something to say to the quiet rail:
// any verdict but on target, and a reading the person asked for while it is
// still current. `has enough` speaks too — it is the reading telling the
// person the session could stop — and an on-target reading nobody asked for
// is the normal the quiet rail does not repeat
// (docs/interface/surfaces.md#the-inspector-rail).
func (s InspectorSummary) speaks() bool {
	return s.State != SummaryOnTarget || s.Asked && !s.Behind()
}

// quietSummaryBlock is SUMMARY on the quiet rail: there only while the
// reading speaks, and then the round it was taken at and its verdict with the
// reason beside it. The reading's prose is /status's, which is where the
// person who wants the sentence asks for it.
func (r InspectorRail) quietSummaryBlock(width int) (railBlock, bool) {
	s := r.Summary
	if s == nil || strings.TrimSpace(s.Text) == "" || !s.speaks() {
		return railBlock{}, false
	}
	var fields []string
	if s.Round > 0 {
		round := fmt.Sprintf("round %d", s.Round)
		if s.Behind() {
			round += fmt.Sprintf(" · %d rounds ago", s.Age)
		}
		fields = append(fields, round)
	}
	metaStyle := sty.dim
	if s.Stale {
		fields, metaStyle = append(fields, "stale"), sty.accent
	}
	meta := strings.Join(fields, " · ")
	b := railBlock{heading: r.whoseHeading(summaryTitle(), meta, metaStyle, width), class: railLive}
	if s.State == SummaryOffTarget && !s.Behind() {
		b.class = railAsks
	}
	verdict := SummaryLabel(s.State)
	if s.Behind() {
		verdict = SummaryBehindLabel(s.State, s.Round)
	}
	collapsed := verdict
	if meta != "" {
		collapsed += sty.dim.Render(" · ") + metaStyle.Render(meta)
	}
	b.collapsedHeading = r.whoseHeading(summaryTitle(), collapsed, metaStyle, width)

	// The reason follows its verdict on the same row and hangs under it, the
	// way the panel draws a departure: one thought, bounded like the full
	// block's reason.
	const sep = " · "
	hang := inspectorIndent + 2
	first := width - inspectorIndent - lipgloss.Width(verdict) - lipgloss.Width(sep)
	rows := WrapHang(s.Reason, first, width-hang)
	if len(rows) > summaryReasonLines+1 {
		rows = rows[:summaryReasonLines+1]
		rows[summaryReasonLines] = Clip(rows[summaryReasonLines], width-hang-1) + "…"
	}
	head := verdict
	if len(rows) > 0 && rows[0] != "" {
		head += sty.dim.Render(sep + rows[0])
	}
	b.rows = append(b.rows, railLine{text: indentRow(head, width), pinned: true, stated: true})
	for _, line := range rows[min(1, len(rows)):] {
		b.pin(railRow(sty.dim.Render(line), "", width, hang))
	}
	return b, true
}

// SummaryLabel is a reading's judgement as one clause: the glyph, then the
// words. The rail draws it as a row of its own and the input frame's status
// row leads a line with it, so a terminal too narrow for the rail reads the
// same verdict in the same marks
// (docs/interface/surfaces.md#the-inspector-rail).
func SummaryLabel(s SummaryTone) string {
	glyph, label, style := summaryTone(s)
	return glyph + " " + style.Render(label)
}

// summaryTone is the state row's glyph, its words and its weight: ✓ for a run
// still on its instruction, ⚠ for one that has left it, · for a reading that
// could not tell.
//
// The verdict is three marks and four words. A run still on its instruction
// and a run that has found what it needs are both a run going where it was
// sent, so they share ✓ (the state table's done, never the running mark) and
// are told apart by the word beside it — which is
// the half a monochrome terminal reads anyway, and the half that says what
// the difference actually is. A fourth mark for the fourth verdict would be a
// mark a reader meets once a session and has to look up, on a rail whose
// whole job is to be read at a glance
// (docs/interface/departures.md#the-summarys-fourth-verdict-shares-the-thirds-mark).
//
// Only the departure is drawn in the accent: a run that has found what it
// needs is not a warning, it is news, so it takes the reading weight. Neither
// ▸ verdict is in motion, so both marks are chrome: the spinner's colour
// means a thing in motion and only that.
func summaryTone(s SummaryTone) (string, string, lipgloss.Style) {
	glyph, word := SummaryGlyph(s), SummaryWord(s)
	switch s {
	case SummaryOnTarget:
		return sty.dim.Render(glyph), word, sty.dim
	case SummarySufficient:
		return sty.dim.Render(glyph), word, sty.body
	case SummaryOffTarget:
		return sty.accent.Render(glyph), word, sty.body
	}
	return sty.dim.Render(glyph), word, sty.dim
}

// SummaryGlyph and SummaryWord are the same verdict unpainted, for the
// callers that render it into a field of their own — the transcript's summary
// row states its verdict in the outcome column, and a colour set there would
// be a second wrapper around a string the row is about to paint itself
// (activityrow.go). The glyph goes first wherever both are used: it is what
// carries the distinction on a terminal with no colour at all.
func SummaryGlyph(s SummaryTone) string {
	switch s {
	case SummaryOnTarget, SummarySufficient:
		return StateDone.Glyph()
	case SummaryOffTarget:
		return "⚠"
	}
	return "·"
}

func SummaryWord(s SummaryTone) string {
	switch s {
	case SummaryOnTarget:
		return "on target"
	case SummarySufficient:
		return "has enough"
	case SummaryOffTarget:
		return "off target"
	}
	return "unclear"
}
