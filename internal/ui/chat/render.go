package chat

// The transcript, rendered.
//
// One entry at a time, cached by width, into the lines the pane scrolls. The
// cache is why the render is a method on a pointer receiver: re-wrapping a
// long session at every frame is the stutter, so a line is wrapped once per
// width and kept until something invalidates it.

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/rfizzle/shhh/internal/ui/markdown"
)

// appendEntry files an entry and reports the transcript index it landed at.
//
// Nearly everything lands at the end. A row for one of the current round's
// calls lands at the place that call had in the round instead, which is
// behind the rows of any calls the model asked for after it and that ran
// while a decision held this one up (queue.go).
func (m *Model) appendEntry(e entry) int {
	// Every entry knows the turn it belongs to, so a row that outlives its
	// turn can still name it — the rail's alerts do. An entry
	// that already carries one (a close block, a round-limit pause) keeps it.
	if e.turn == 0 {
		e.turn = m.turnCount
	}
	at := len(m.transcript)
	if e.callSeq > 0 {
		at = m.placeCall(e.callSeq)
	}
	if at >= len(m.transcript) {
		m.transcript = append(m.transcript, e)
		return at
	}
	// A live selection is a pair of rendered lines, so the render it was
	// taken against is read before the row goes in: the lines after the
	// insert are what move, and only the two renders side by side say by
	// how much.
	var drawn []string
	if m.pointer.sel.on {
		drawn = slices.Clone(m.renderHistoryRawLines())
	}
	m.transcript = slices.Insert(m.transcript, at, e)
	// Only the round's own later rows move — placeCall walks back over those
	// and nothing else — so the indices kept into the transcript outside a
	// round (the think row, the run's row, an approved plan's start) still
	// name what they named. Three readers do have to be told: the
	// stable-prefix caches have frozen the rows behind this one at the index
	// they had, the reading cursor names the row a reader is standing on, and
	// a selection names the lines it covers (select.go).
	m.invalidateRenderCache()
	if m.focusIdx >= at {
		m.focusIdx++
	}
	if m.pointer.sel.on {
		m.shiftSelection(drawn, m.renderHistoryRawLines())
	}
	return at
}

// appendEntries appends a run of entries a single act left behind — the
// session boundary's account and the offer beside it — so a caller that owns
// none of them individually does not have to know how many there were.
func (m *Model) appendEntries(es []entry) {
	for _, e := range es {
		m.appendEntry(e)
	}
}

func (m *Model) resetTranscript() {
	m.transcript = nil
	// The index a fan-out would have converted points into a transcript that
	// no longer exists, and so does the round's think row and the run's row.
	m.spawnRow = 0
	m.thinkIdx = 0
	// The round's order is where in a transcript its rows go, and this one
	// no longer exists.
	m.batch = callBatch{}
	m.todo.runner.rowIdx, m.todo.runner.followUpRow = 0, 0
	// The checklist is read off the transcript, so a transcript that is gone
	// takes the approved plan with it rather than pointing at entries that no
	// longer exist.
	m.planRun = nil
	// A selection is a pair of coordinates into a render of this transcript;
	// with the transcript gone they name nothing.
	m.clearSelection()
	m.invalidateRenderCache()
}

// flushStream repaints the transcript with as much of the arriving message as
// has landed, and forgets that a repaint was owed.
//
// A reader who has opened reading mode or lit the pointer and scrolled off
// the live end is shown none of it: the arriving message is not on their
// screen (renderFocusLines draws the transcript and nothing after it), so the
// repaint would cost the gutter's render to change nothing they can see. The
// owed repaint is kept rather than dropped, so the flush that follows them
// back to the bottom — or out of the gutter — is the one that pays for it.
func (m *Model) flushStream() {
	// One repaint tiles the transcript once, the way one paint does
	// (plan.go). The gutter's own question — is the pointed row still on
	// screen — is a scan over the tiling, the render that follows it is
	// another, and nothing between them can change it.
	if m.framed == nil {
		m.framed = &frame{}
		defer func() { m.framed = nil }()
	}
	// The cheap half of the condition first: a reader at the live end is
	// being repainted whatever surface they are on, and asking after the
	// pointer would be a scan spent to learn nothing.
	if !m.atBottom && m.gutterShowing() {
		m.streamDirty = true
		return
	}
	m.streamDirty = false
	m.redrawTranscript()
}

// redrawTranscript repaints the transcript on screen from its entries and
// keeps the reader where they were: a view at the live end follows it, and a
// view the reader scrolled away from keeps its top line, whichever agent's
// transcript is on screen and whatever moved. It is the one way an event
// that is not the reader's own act repaints the pane. Only the reader's own
// act (sending a message, answering a card, steering the child on screen,
// walking back with pgdn) goes to the end, and says so itself.
//
// A reader off the live end is told so by the notice rail, which draws it
// for any transcript the viewport shows (navigate.go).
//
// See docs/interface/surfaces.md#the-transcript-keeps-the-place-it-was-left.
func (m *Model) redrawTranscript() {
	m.viewport.SetLines(m.renderHistoryLines())
	if m.atBottom {
		m.viewport.GotoBottom()
	}
}

// invalidateRenderCache forces the next renderHistory to re-render every
// entry (used when an entry's rendering changes in place, e.g. focus-mode
// expansion). Both caches go: the feed's lines and the gutter's units are
// two renders of the same entries, and an entry that changed changed in both.
//
// It is also the transcript revision (model.go), because every rewrite of a
// row where it lies already has to come through here — a row the caches kept
// would otherwise go on drawing what it said before. Recording the revision
// anywhere else is a second call each site has to remember, and the readings
// memoised on it drift on the first site that forgets.
func (m *Model) invalidateRenderCache() {
	m.transcriptRev++
	m.cached.reset()
	m.gutter.reset()
}

// entryLineStarts is each transcript entry's first rendered line in the pane
// as it is drawn right now, by the same walk the pane's own render makes
// (lines.go: the open line every unit continues, and separatorBefore's
// rhythm between them). Under the gutter it is the reading cursor's own map
// instead, because that render wraps selectable rows two columns narrower
// and a line taken from the other one would name a different row.
//
// It exists so a change that reflows the transcript can be told where a row
// went. A pane repainted around a row the reader is looking at has to put
// that row back where it was, and a line number taken from a render that is
// no longer on screen would put it somewhere else.
func (m *Model) entryLineStarts() map[int]int {
	if m.gutterShowing() {
		return m.unitLineStarts()
	}
	starts := map[int]int{}
	units := m.transcriptUnits(*m.entries(), m.transcriptWidth(), false, noFocusRow)
	// One open line to begin with, the way both renders begin.
	n := 1
	var prev entry
	havePrev := false
	for i := range units {
		u := &units[i]
		if havePrev {
			n += strings.Count(separatorBefore(prev, u.sepBefore), "\n")
		}
		if !u.shadow {
			starts[u.idx] = n - 1
		}
		n += strings.Count(u.text, "\n")
		prev, havePrev = u.sepAfter, true
	}
	return starts
}

// topEntry is the entry the top of the pane is showing: the last one that
// starts at or above the scroll offset. It is what a reflow is re-anchored
// to, and -1 where the pane is showing nothing that has an entry behind it.
func topEntry(starts map[int]int, offset int) int {
	top, best := -1, -1
	for idx, line := range starts {
		if line <= offset && (line > best || (line == best && idx > top)) {
			top, best = idx, line
		}
	}
	return top
}

// placeOf is the pane row the entry idx starts on, or -1 where it is not on
// the pane. A toggle reads it before it changes the row, for holdPlace.
func (m *Model) placeOf(idx int) int {
	line, ok := m.entryLineStarts()[idx]
	if row := line - m.viewport.YOffset(); ok && row >= 0 && row < m.viewport.Height() {
		return row
	}
	return -1
}

// holdPlace puts the entry idx back on the pane row it stood on before a
// toggle opened or closed it (placeOf): the row the reader pressed is the
// place they are keeping, and a body opening under it is read downward. Where
// the body runs past the bottom the pane scrolls only as far as shows it, and
// never past the row itself. An entry that was off the pane leaves the pane
// where it was.
func (m *Model) holdPlace(idx, row int) {
	starts := m.entryLineStarts()
	if start, ok := starts[idx]; ok && row >= 0 {
		next := idx + 1
		for _, blk := range m.blocksOf(*m.entries()) {
			if _, end := blk.members(); blk.holds(idx) {
				next = max(next, end)
			}
		}
		end := m.entryEnd(starts, next)
		top := start - row
		if end > top+m.viewport.Height() {
			top = min(end-m.viewport.Height(), start)
		}
		m.viewport.SetYOffset(top)
	}
	m.atBottom = m.viewport.AtBottom()
}

// entryEnd is the line after the entries before next: where the first entry
// from next on starts, or the end of the transcript.
func (m *Model) entryEnd(starts map[int]int, next int) int {
	end := m.viewport.TotalLineCount()
	for i, line := range starts {
		if i >= next {
			end = min(end, line)
		}
	}
	return end
}

// anchorTo puts the pane back on the line it was showing at its top, after
// something reflowed the transcript underneath it: the entry the top was in,
// and how far into it (into). A reader following the live end is left
// following it, because that is the row they were looking at; a reader
// scrolled up to a row keeps that row. An entry that the reflow folded away
// is answered by the nearest one before it, which is the row that swallowed
// it, from its first line; one that shrank keeps as much of into as is left.
func (m *Model) anchorTo(idx, into int, follow bool) {
	if follow || idx < 0 {
		m.viewport.GotoBottom()
		m.atBottom = m.viewport.AtBottom()
		return
	}
	starts := m.entryLineStarts()
	for i := idx; i >= 0; i-- {
		if line, ok := starts[i]; ok {
			if i == idx {
				line += min(into, m.entryEnd(starts, idx+1)-line-1)
			}
			m.viewport.SetYOffset(line)
			break
		}
	}
	m.atBottom = m.viewport.AtBottom()
}

// renderEntry renders one entry's own lines, always ending in exactly one
// newline and never in a trailing blank line. Spacing between entries is not
// an entry's business — separatorBefore owns it, so every caller that
// concatenates entries gets the same rhythm.
func (m Model) renderEntry(e entry, width int) string {
	return m.renderEntryKeys(e, width, rowUnselected)
}

// renderEntryKeys is the same, told where the row stands against the
// selection — which decides whether its own keys are live
// (docs/interface/principles.md#a-key-is-inert-until-its-surface-holds-the-keyboard).
// Its letters are live only under reading mode's cursor; everywhere else the
// row is beside a live draft, `r` is a letter, and the row says so: its keys
// go grey and the key that hands the keyboard over is offered in the live
// treatment beside them (inertkeys.go).
func (m Model) renderEntryKeys(e entry, width int, sel rowSel) string {
	return m.renderEntryDetail(e, width, sel, false)
}

// renderEntryDetail is the same again, told whether the step this row belongs
// to has its detail open. Only the activity rows can answer to
// it; every other kind of entry renders the same inside an opened step as
// outside one, because a step opens the bodies of its calls and nothing else.
func (m Model) renderEntryDetail(e entry, width int, sel rowSel, stepDetail bool) string {
	switch e.kind {
	case entryUser:
		// The same renderer the model's prose gets. A sent message is not a
		// draft any more: it is a message in a transcript, and a reader
		// scrolling back has no way to tell which half of a conversation was
		// allowed to use a code fence. Someone who writes `--flag` or pastes
		// a fenced block into the box means it, and rendering it as plain
		// text is the transcript declining to read what it was given.
		//
		// The draft above deliberately does not do this — it stays a plain
		// editor, because a sentence being typed is bytes and a renderer that
		// reflowed them under the cursor would be fighting the writer.
		//
		// No speaker label on either half of the conversation. The prompt
		// mark in the margin says whose words these are and the rule under
		// them says where they stop, which is two of the transcript's own
		// devices doing a job a word was doing badly: `You` and `Assistant`
		// cost a row each, said nothing a reader scrolling a log needed, and
		// spent Add — the token for a thing that landed — on a heading
		// (docs/interface/surfaces.md#the-activity-row).
		//
		// A message in a child's transcript the person did not write is not
		// theirs to wear the mark: it is headed by its author instead
		// (authored.go).
		if label, ok := authorLabel(e.author); ok {
			return authoredBlock(e, label, width)
		}
		row := paintPasteFolds(promptMarked(renderReaderMarkdown(e.text, width))) + "\n"
		if e.trayed {
			// The tray's last row closes the message (trayBlock).
			return row
		}
		return row + promptRule(width) + "\n"
	case entryTray:
		// One attachment the message above carried, on the flush band
		// under its words (attachments.go).
		if e.fold == nil {
			return ""
		}
		return trayBlock(e, width, sel)
	case entryAssistant:
		// Unless the session asked for it. A public status is the model's
		// prose written to a request nobody typed, so it is drawn a rung
		// under the answers and bounded
		// (docs/interface/surfaces.md#the-progress-checkpoint). A checkpoint
		// short enough to title the calls under it never reaches here: the
		// step draws its header instead, which is one row already.
		if e.checkpoint {
			block := m.checkpointBlock(e, width)
			if block == "" {
				return ""
			}
			return block + "\n"
		}
		return renderMarkdown(e.text, width) + "\n"
	case entryCompactSummary:
		block := m.compactBlock(e, width)
		if block == "" {
			return ""
		}
		return block + "\n"
	case entryRewound:
		// The turns a rewind took back, folded (rewind.go).
		if e.rewound == nil {
			return ""
		}
		return m.rewoundBlock(e, width, sel) + "\n"
	case entryTool, entryCommand:
		// Compact one-row activity rendering; focus mode expands it,
		// and so does the step around it.
		return m.activityRowDetail(e, stepDetail, width).View(width) + "\n"
	case entryThink:
		// The round's reasoning, as prose on bare screen (think.go).
		if !m.showThink() {
			return ""
		}
		block := m.thinkBlock(e.text, width)
		if block == "" {
			return ""
		}
		return block + "\n"
	case entrySummary:
		if e.reading == nil {
			return ""
		}
		return m.summaryLineFor(e, width).View(width) + "\n"
	case entryRetry:
		return components.RetryLine{NewModel: e.failModel}.View(width) + "\n"
	case entryPicture:
		// A picture a call returned, under the calls of the card that is
		// open onto them (card.go).
		return pictureRowFor(e, sel != rowUnselected).View(width) + "\n"
	case entryTurnClose:
		if e.close == nil {
			return ""
		}
		return m.closeFor(*e.close, sel).View(width) + "\n"
	case entryFailure:
		return m.failureCardFor(e, sel).View(width) + "\n"
	case entryStreamDrop:
		return m.gateRecovery(e, m.dropRow(e), sel).View(width) + "\n"
	case entryRoundPause:
		row := m.roundPauseRow(e)
		if sel != rowUnselected && e.pause != nil && e.pause.files > 0 {
			// Selected, the pause opens the turn's review the way the
			// close it stands in for does, and leads with it.
			row.Keys = append([]components.KeyOffer{reviewTurnOffer()}, row.Keys...)
		}
		return m.gateRow(e, row, sel).View(width) + "\n"
	case entryFanout:
		// Its card, with no sentence to take as its body: the one that
		// titled it is taken where the block is tiled (blockUnits).
		block := m.fanoutCardFor(e, "", sel)
		if len(block.Lanes) == 0 {
			return ""
		}
		return block.View(width) + "\n"
	case entryPlan:
		if e.plan == nil {
			return ""
		}
		return m.plannedCardFor(e, sel).View(width) + "\n"
	case entryTodoRun:
		if e.todorun == nil {
			return ""
		}
		return m.todoRunRowView(e, width, sel) + "\n"
	case entryDiff:
		if e.diff == nil {
			return ""
		}
		// While its full-screen view is showing, the transcript behind keeps
		// the bounded expanded form.
		if e.diff.Mode == components.DiffFull {
			return strings.Join(e.diff.ExpandedLines(width), "\n") + "\n"
		}
		return e.diff.View(width) + "\n"
	case entrySystem:
		// The offer an interruption's notice carries, where it carries one:
		// the machinery wrote a message into this conversation, and `[u]` is
		// how the reader takes it back (intervene.go).
		return m.systemRow(e, width) + m.steerOfferLine(e, sel) + "\n"
	case entryError:
		// On the content column with the notices, and for the same reason: an
		// error the session is reporting about itself is prose in the
		// transcript, not a kind of text with an edge of its own
		// (docs/interface/surfaces.md#the-leading-columns).
		return m.marginProse(sty.Error, "✗ "+e.text, width) + "\n"
	}
	return ""
}

// failed is a notice for an act that did not happen, in the failure
// vocabulary every row uses: the ✗, the act's own word, then what went
// wrong. It replaced an `Error: ` prefix, which named the category of the
// sentence instead of the thing that failed.
func failed(act, what string) string { return "✗ " + act + "  " + what }

// systemRow renders a notice: its one line, and — for the notices that carry
// one — the body a reader opened it for, indented under the line the way
// every other detail body is indented rather than re-gridded.
//
// Most notices have no body and render exactly as they always did. The ones
// that do are the refusals whose short form is the useful one to scan and
// whose long form is the one to act on
// (docs/interface/principles.md#fold-never-hide).
// A notice that carries a row of its own is drawn as that row: what the
// session did to itself sits in the transcript's columns rather than beside
// them (docs/interface/principles.md#one-grid). One that is only prose sits
// in the same columns by starting on the content column
// (docs/interface/surfaces.md#the-leading-columns), which is why the body
// under either of them is indented from the same place.
func (m Model) systemRow(e entry, width int) string {
	if e.notice != nil {
		row := *e.notice
		row.Expanded = e.expanded
		if e.expanded {
			row.Detail = m.noticeBody(e, width)
		}
		return row.View(width)
	}
	if e.help != nil {
		lines := e.help.lines(max(width-components.GridPointerWidth, 1), true)
		for i, l := range lines {
			lines[i] = marginPaint(plainStyle, l)
		}
		return strings.Join(lines, "\n")
	}
	row := m.sessionNotice(e.text, width)
	if !e.expanded {
		return row
	}
	if body := m.noticeBody(e, width); len(body) > 0 {
		inner := max(width-components.GridDetailIndent, 1)
		indent := strings.Repeat(" ", components.GridDetailIndent)
		for _, l := range body {
			row += "\n" + indent + sty.SystemMsg.Render(components.Clip(l, inner))
		}
	}
	return row
}

// sessionNotice is a notice's own line: one flat dim line with the notice mark
// in the glyph slot, wrapped under its first word — it happened to the
// session, not in it, so it stands on bare screen and states no act
// (docs/interface/surfaces.md#the-leading-columns). A notice that leads with
// a mark of its own — a failure's `✗` — keeps it in that slot rather than
// standing behind a second one. A notice that arrived as several lines laid
// itself out, and is drawn as it came (wrapped).
func (m Model) sessionNotice(text string, width int) string {
	if strings.Contains(text, "\n") {
		return m.wrapped(text, width)
	}
	mark, said := "", text
	if r, size := utf8.DecodeRuneInString(text); size > 0 && strings.HasPrefix(text[size:], " ") &&
		!unicode.IsLetter(r) && !unicode.IsDigit(r) && unicode.IsGraphic(r) && !unicode.IsSpace(r) {
		mark, said = string(r), strings.TrimSpace(text[size:])
	}
	return components.NoticeLine{Mark: mark, Text: said}.View(width)
}

// noticeBody is what a notice folds: the sentence a reader opened it for,
// wrapped rather than clipped, because half a sentence is worse than a row
// that costs two lines.
func (m Model) noticeBody(e entry, width int) []string {
	lines := outputLines(e)
	if len(lines) == 0 {
		return nil
	}
	inner := max(width-components.GridDetailIndent, 1)
	return strings.Split(m.wordWrap(strings.Join(lines, "\n"), inner), "\n")
}

// wrapped is a notice's own line, wrapped to the pane. A notice is prose,
// and prose that ran past the right edge was not a long row: it was a row
// the terminal broke wherever it happened to run out, over the top of
// whatever the pane drew in the column beside it. Wrapping is what keeps it
// inside the grid, however many lines it costs
// (docs/interface/principles.md#one-grid); a single word wider than the pane
// — a path, a URL — has nowhere to break and clips instead.
//
// A notice that already arrived as several lines is left alone, and is left
// alone whatever its widest line measures. It laid itself out — the key help,
// a run's report — with its own columns and indents, so re-flowing it by
// words would take a table apart and clipping it would cut a row of that
// table off with no way to reach the rest, which is the one thing a fold may
// not do (docs/interface/principles.md#fold-never-hide). A block wider than
// the pane is its author's to fit; what the terminal does to it meanwhile
// keeps the words on screen, which neither of the alternatives here does.
func (m Model) wrapped(text string, width int) string {
	return m.marginProse(sty.SystemMsg, text, width)
}

// marginProse is a block of the session's own prose on the transcript's
// content column: the gutter every entry holds back for a mark about it,
// then the words (docs/interface/surfaces.md#the-leading-columns). A notice
// carries no mark of its own, so those columns stay blank rather than being
// the place its first word starts — the check-in, the tree reading and the
// error under it are the lines a reader is most likely to be scanning for,
// and they were the three that began outside the edge everything else is
// read down.
//
// The width the words are wrapped to is the pane less the gutter, so a
// continuation lands under the first word rather than two columns to the
// left of it, and the line ends on the pane the way a row's fields do
// (components.gridLine): a terminal narrower than the gutter and one column
// leaves the wrap nothing to work with, and a line that kept its indent
// there would be drawn over the column beside it.
//
// A block that arrived already laid out takes the gutter on every line and
// is neither re-wrapped nor clipped, which is what it was before the gutter
// and for the same reason: re-flowing by words takes a table apart, and
// clipping cuts a row of it off with no way to reach the rest
// (docs/interface/principles.md#fold-never-hide). The gutter therefore costs
// a block that was already wider than the pane two more columns of what the
// pane was already cutting — and it is the block's own width that is wrong
// there, not the two columns every other entry in the transcript is drawn
// past. Neither alternative is available here: dropping the gutter for a
// long line takes an ordinary two-line notice off the grid to protect a
// sentence the pane had already cut, and clipping is the thing a laid-out
// block is exempt from.
func (m Model) marginProse(style lipgloss.Style, text string, width int) string {
	inner := max(width-components.GridPointerWidth, 1)
	if strings.Contains(text, "\n") {
		lines := strings.Split(text, "\n")
		for i, l := range lines {
			lines[i] = marginPaint(style, l)
		}
		return strings.Join(lines, "\n")
	}
	var out []string
	for _, l := range strings.Split(m.wrapAfterHead(text, inner), "\n") {
		out = append(out, marginLine(style, l, inner, width))
	}
	return strings.Join(out, "\n")
}

// actGap is the gap a notice's head — the glyph and the act, or the glyph
// and the agent it is about (failed, the child verdict rows) — leaves before
// what it says: the two columns every row on the grid leaves after its act.
const actGap = "  "

// wrapAfterHead is wordWrap for a notice that leads with a head: the text up
// to its first two-space gap is kept whole, gap included, and only the detail
// after it is re-flowed. wordWrap re-tokenises the line on whitespace, so a
// notice that had to wrap came back with its gap collapsed to one space and
// its act a column out of line with every row around it. A line that fits,
// one with no gap, and one whose head leaves the detail no column on the
// first line wrap as plain prose.
func (m Model) wrapAfterHead(text string, width int) string {
	head, detail, ok := strings.Cut(text, actGap)
	words := strings.Fields(detail)
	lead := lipgloss.Width(head) + len(actGap)
	if !ok || lipgloss.Width(text) <= width || strings.TrimSpace(head) == "" ||
		len(words) == 0 || lead >= width {
		return m.wordWrap(text, width)
	}
	rows := components.WrapHang(detail, width-lead, width)
	rows[0] = head + actGap + rows[0]
	// A first word that did not fit beside the head left the gap at the end
	// of the head's line, where nothing follows it.
	rows[0] = strings.TrimRight(rows[0], " ")
	return strings.Join(rows, "\n")
}

// marginPaint is one line on the content column: the gutter, then the words.
// An empty line stays empty — trailing blanks on a line nobody can see are
// what a terminal's own selection picks up.
func marginPaint(style lipgloss.Style, line string) string {
	if line == "" {
		return ""
	}
	return components.PointerColumn() + style.Render(line)
}

// marginLine is marginPaint for a line that was wrapped to inner and still
// has to end on the pane: the inner clip is what a word longer than the
// column cannot escape, and the outer one measures the gutter in with it.
// A caller that wrapped the words itself needs the same two clips as the one
// that let marginProse do it (progress.go), and measuring them twice is how
// they drift.
func marginLine(style lipgloss.Style, line string, inner, width int) string {
	return components.Clip(marginPaint(style, components.Clip(line, inner)), width)
}

// entryIsBlock reports whether an entry reads as a standalone block — a
// conversational turn, or a notice long enough to wrap onto its own lines —
// rather than as a row in the compact activity feed.
//
// An applied edit is not one of them. It is an activity row like the call
// that made it (components/diff.go), and a row with a blank line either side
// of it is the archetypal mutation set apart from the acts it belongs among
// — which broke the one thing the feed is for, scanning a step's rows as one
// run (docs/interface/principles.md#one-grid). Opened, it costs the lines
// its body costs, the way an opened tool row does.
func entryIsBlock(e entry) bool {
	switch e.kind {
	case entryUser, entryAssistant, entryThink, entryCompactSummary,
		entryTurnClose, entryFanout, entryTodoRun, entryRewound, entryTray,
		entryFailure, entryRetry, entryPlan:
		return true
	case entrySystem, entryError:
		return strings.Contains(strings.TrimSpace(e.text), "\n")
	}
	return false
}

// separatorBefore returns the spacing between two adjacent entries: one blank
// line whenever either side is a block, and nothing between feed rows. A
// card is a block — its units say so (steps.go) — so there is one blank line
// between two cards and between a card and anything beside it, its padding
// rows are inside its band rather than spent as that blank, and prose with
// no calls behind it stands on bare screen with its air either side
// (docs/interface/surfaces.md#the-step). The rows an open card draws are
// feed rows on its band and pack tight.
func separatorBefore(prev, cur entry) string {
	// A tray row sits flush under the message it came with, and under the
	// row before it: the tray is one band, and a blank line inside it would
	// be two (docs/interface/surfaces.md#the-input-frame).
	if cur.kind == entryTray {
		return ""
	}
	if entryIsBlock(prev) || entryIsBlock(cur) {
		return "\n"
	}
	return ""
}

// renderStatusBar renders the cockpit rail (
// docs/interface/surfaces.md#the-input-frame): the active mode, tool-round
// counter, context occupancy meter (coloured at the trim thresholds), usage
// or spend, queued steering, policy grants, and the sub-agent badge. The
// model and the reasoning level are the header's (headerRow).
func (m Model) renderStatusBar(width int) string {
	// Attached, the status bar scopes to the focused child.
	if m.attachedTo != "" && m.wiring.Subagents != nil {
		return m.renderChildStatusBar(width)
	}
	return m.cockpitData(true).View(width)
}

// modeWord is what a mode segment says, on this session's frame and on an
// attached child's: the mode's own name (permission.Mode.Word), which is also the
// settings row's. The class is what the mark in front of it carries — `⏵⏵`
// where work goes through, `⏸` where it does not — so a word for the class
// would be the mark said twice, and it cost the modes that share a class
// their names. `auto` is one of the five and stands here only in auto,
// because a segment read before every keystroke that draws another mode's
// name is the drift a closed vocabulary exists to prevent
// (docs/interface/surfaces.md#the-input-frame,
// docs/interface/principles.md#closed-vocabularies,
// docs/interface/departures.md#the-mode-segment-names-the-mode-not-its-class).
func modeWord(mode permission.Mode) string { return mode.Word() }

// modeMarked is a mode as the cockpit takes it: its word, and the class its
// mark and tone come from — the modes that let work through, and the ones
// that ask first or write nothing.
func modeMarked(mode permission.Mode) components.Cockpit {
	c := components.Cockpit{Mode: modeWord(mode), ModeKind: components.CockpitGated}
	if mode == permission.ModeAcceptEdits || mode == permission.ModeAuto {
		c.ModeKind = components.CockpitPermissive
	}
	return c
}

// cockpitData assembles the cockpit segments. The frame's vitals rail
// omits the queued-steering extra — the notice rail carries it — so
// includeQueued is false there.
func (m Model) cockpitData(includeQueued bool) components.Cockpit {
	// The model and the reasoning level are not here: they do not change
	// while the session runs, and the header states them (headerRow).
	c := components.Cockpit{
		CtxWord:  m.contextWord(),
		CtxPct:   -1,
		WarnPct:  warnThresholdPercent,
		AlertPct: trimThresholdPercent,
	}
	if m.turnState() == stateClassifying {
		c.Mode, c.ModeKind = "deciding", components.CockpitChecking
	} else {
		session := modeMarked(m.policy.mode)
		c.Mode, c.ModeKind = session.Mode, session.ModeKind
		if m.wiring.Conversation {
			c.Mode = conversationModeWord
		} else if gate := m.gateMode(); gate != m.policy.mode {
			// The word is the person's mode, and while a flow answers under
			// another one the segment says that one too, beside it: a reader
			// told `manual` and watching edits apply unasked has been lied
			// to by the one segment read before every keystroke
			// (docs/interface/departures.md#the-mode-segment-names-the-mode-not-its-class).
			flow := modeMarked(gate)
			c.Flow, c.FlowKind = flow.Mode, flow.ModeKind
		}
	}
	// The round counter stands as soon as there is one to state, idle
	// included: what it answers at rest, how much of the ceiling the last
	// turn spent, is exactly what the reader about to send the next one is
	// asking, and it is live the moment a turn has used a round. The grant on offer is stated beside it through
	// a round-limit pause, so the counter says both what the bound is and
	// what taking the offer would make it.
	if m.agent.Rounds() > 0 {
		c.Round = m.roundCounter()
	}
	// The session's account carries the running turn's live token estimate,
	// so its counters move with the round instead of standing still until it
	// reports. While they are moving they print every digit; at rest they go
	// back to the shape a total is read in.
	sessionIn, sessionOut := m.liveSessionTokens()
	if sessionIn != 0 || sessionOut != 0 {
		c.Tokens = fmt.Sprintf("↑%s ↓%s tok", m.countLabel(sessionIn), m.countLabel(sessionOut))
		if tokens := m.estimatedContextTokens(); tokens > 0 {
			c.CtxPct = int(tokens * 100 / m.contextWindow())
		}
	}
	// Spend is the ledger's billed total, cache split included. Re-pricing the
	// live token pair at the fresh input rate turns cached prompt reads into an
	// inflated estimate that contradicts the inspector.
	// See docs/capabilities/providers.md#the-prompt-prefix-is-paid-for-once.
	if label := m.totalsLabel(m.sessionSpend()); strings.HasPrefix(label, "$") {
		c.Spend = label
		// The token pair stands in for a price nobody knows and for nothing
		// else: beside the bill it is the same account read a second way
		// (docs/interface/principles.md#a-stat-that-cannot-be-reported-is-left-out).
		c.Tokens = ""
	}
	if _, warned := m.wiring.Ledger.Warning(); warned {
		c.Extra = append(c.Extra, "spend warning")
	}
	// The word beside the figure says that some of it was billed at a model's
	// higher rate, so a figure that outgrew the standard rate card is not
	// taken for a mistake. See docs/interface/surfaces.md#the-inspector-rail.
	if m.sessionSpend().LongContext > 0 {
		c.Extra = append(c.Extra, components.LongContextWord)
	}
	// What the fold in the draft is about to cost. It is here with the
	// session's own counters rather than beside the chip, because it is a
	// price and this rail is where prices are read — and it is on the rail
	// before the send rather than in the receipt after it, which is the
	// whole point: a paste is the one keystroke that can double what a
	// message costs (docs/interface/surfaces.md#the-input-frame).
	if cost := m.pasteCost(); cost != "" {
		c.Extra = append(c.Extra, cost)
	}
	// Steering messages waiting to be injected, counted off the rows the
	// queue draws above the box so the two cannot disagree (msgqueue.go).
	if n := m.queuedForTurnCount(); n > 0 && includeQueued {
		c.Extra = append(c.Extra, queuedForTurn(n))
	}
	// Active approval policy; absent in the default ask-everything
	// state.
	if p := m.policyLabel(); p != "" {
		c.Extra = append(c.Extra, p)
	}
	// Working sub-agents, a child blocked on an approval among them, and the
	// background processes still running, which have no row of their own
	// while they are healthy (zone.go).
	c.Agents, c.Processes = m.frameWork()
	return c
}

// frameCockpit is the session's cockpit as the frame's line under the input
// draws it. With the rail on screen the context and the bill have their home
// on the rail's vitals line, so the frame's line leaves them out and keeps the
// mode, the round and the count of the work beside the turn: one figure on
// two surfaces is two figures the reader has to reconcile. With the rail
// hidden the line carries them, since nothing else on screen does
// (docs/interface/surfaces.md#the-inspector-rail).
func (m Model) frameCockpit() components.Cockpit {
	c := m.cockpitData(false)
	if m.twoPane() {
		c.CtxPct, c.Tokens, c.Spend = -1, "", ""
	}
	return c
}

// formatTokenCount is a settled count's shape, `412` or `41.2k`, which every
// listing and every rail at rest prints a total in.
func formatTokenCount(n int64) string { return components.FormatCount(n) }

// countLabel is the same count at the resolution the moment calls for: every
// digit while a turn is producing it, the rested shape once nothing is moving
// it (turnstatus.go).
func (m Model) countLabel(n int64) string {
	if m.countsLive() {
		return components.FormatLiveCount(n)
	}
	return formatTokenCount(n)
}

// renderHistoryLines is the transcript the pane shows: the history, with any
// application-owned selection lit over it (select.go). The highlight
// is the last thing applied and the first thing dropped — the raw render is
// what the clipboard extraction reads, so no selection styling can reach it.
//
// Lines rather than one string is the currency the pane takes,
// so nothing between the block cache and the screen splits the session into
// lines again.
func (m *Model) renderHistoryLines() []string {
	lines := m.renderHistoryRawLines()
	if !m.selectableSurface() {
		return lines
	}
	return m.applySelectionHighlight(lines)
}

// renderHistory and renderHistoryRaw are the same two renders as one string.
// Nothing on the drawing path uses them: they are what the goldens capture
// and what the tests read, joined back up from the lines above.
func (m *Model) renderHistory() string {
	return strings.Join(m.renderHistoryLines(), "\n")
}

func (m *Model) renderHistoryRaw() string {
	return strings.Join(m.renderHistoryRawLines(), "\n")
}

func (m *Model) renderHistoryRawLines() []string {
	if testHookRenderHistory != nil {
		testHookRenderHistory()
	}
	if m.gutterShowing() {
		// Reading mode and the pointer draw the selection gutter, from a
		// cache of their own (focus.go); it scopes to whichever agent is
		// focused. A pointer lit from the prompt is the same gutter without
		// the mode.
		lines, _, _ := m.renderFocusLines()
		return lines
	}
	// Attached view: the focused child's session, rendered fresh from
	// the supervisor's live transcript (the parent's cache is untouched).
	if m.attachedTo != "" && m.wiring.Subagents != nil {
		return strings.Split(m.renderAttachedHistory(), "\n")
	}
	if len(m.transcript) == 0 && m.turnState() != stateStreaming {
		// First contact: the empty session states what it already
		// knows about the project and offers work. Hosts without a survey —
		// the attached child view, a bare test model — keep the plain line.
		if m.startScreenShowing() {
			return strings.Split(m.renderStartScreen(m.transcriptWidth()), "\n")
		}
		return strings.Split(sty.Welcome.Render("nothing yet — ask for anything"), "\n")
	}
	w := m.transcriptWidth()
	if w != m.cached.width {
		m.cached.width = w
		// A new width re-wraps every row and rewrites none of them, so the
		// caches go and the transcript revision stays: this runs inside a
		// render, and a revision moved here would make the readings memoised
		// on it scan again for a resize.
		m.cached.reset()
		m.gutter.reset()
	}
	// The newest failure names itself as the handover's target only while it
	// is still the last failure (inertkeys.go), and that row is usually in a
	// block that froze long before the turn after it moved on. So the target
	// keys the cache the way the width does: a different one drops it.
	_, t := m.latestRecovery()
	if t != m.cached.latest {
		m.cached.latest = t
		m.cached.reset()
	}
	// History renders as step blocks. Every block but the last
	// is frozen — the grouping scan is left to right, so a block that already
	// has a successor can never change — and only the last one re-renders
	// each frame, because a running step's header restates its count and
	// duration as rows land.
	blocks := m.blocksOf(m.transcript)
	// Freeze everything before the last block rows can still land in. With an
	// approved plan that is not the last block: its declared-but-not-started
	// steps trail it, and they change as the run reaches them.
	// A live fan-out is the one entry that keeps changing without a row
	// landing in it, so its block cannot be frozen either.
	// A run's row is the other one: it redraws from the machine's state on
	// every transition, and a transition lands no row of its own. So is a
	// running plan's card, whose rows tick as the run reaches each step.
	freeze := min(lastLiveBlock(blocks), m.liveFanoutBlock(blocks), m.liveTodoRunBlock(blocks), m.livePlanBlock(blocks))
	// Back to the settled lines and no further: what the frozen blocks wrote
	// stays written, and only the tail after them is built again.
	m.cached.rewind()
	for bi := 0; bi < freeze; bi++ {
		blk := blocks[bi]
		if blk.end <= m.cached.count {
			continue
		}
		block, prev, have := joinUnits(m.blockUnits(blk, m.transcript, w, false, -1), m.cached.sep, m.cached.hasSep)
		m.cached.write(block)
		m.cached.freeze()
		m.cached.sep, m.cached.hasSep = prev, have
		m.cached.count = blk.end
	}
	prev, havePrev := m.cached.sep, m.cached.hasSep
	for _, blk := range blocks {
		if blk.end <= m.cached.count {
			continue
		}
		var block string
		block, prev, havePrev = joinUnits(m.blockUnits(blk, m.transcript, w, false, -1), prev, havePrev)
		m.cached.write(block)
	}
	if m.answerIsArriving() {
		if havePrev {
			m.cached.write(separatorBefore(prev, entry{kind: entryAssistant}))
		}
		// The one thing in the transcript that is not frozen, and the only
		// place the stable-prefix cache is used: everything else here is
		// either cached whole or rendered once (streammd.go).
		m.cached.write(m.streamMD.Render(m.streaming, w))
	}
	// The call the round is writing, counted, under whatever the round has
	// said so far — which is where the reader is looking (activity.go).
	m.cached.write(m.composeRowLine(w, prev, havePrev))
	return m.cached.lines
}

// contentWidth is the surface inside the horizontal padding.
func (m Model) contentWidth() int {
	return m.columns().content.Dx()
}

// viewportHeight is the transcript's own rows, read off the vertical split
// rather than counted down from the terminal. The floor is a
// floor and not a layout: a terminal with no room left still has to hand the
// viewport a height it can render at.
func (m Model) viewportHeight() int {
	return max(m.surface().view.Dy(), 1)
}

func (m Model) wordWrap(text string, width int) string {
	if width <= 0 {
		return text
	}
	var rows []string
	for _, line := range strings.Split(text, "\n") {
		if lipgloss.Width(line) <= width {
			rows = append(rows, line)
			continue
		}
		rows = append(rows, components.Wrap(line, width)...)
	}
	return strings.TrimRight(strings.Join(rows, "\n"), "\n")
}

// promptMarked writes the ❯ into the first row of a sent message, in the two
// columns internal/ui/markdown holds every document back from the edge by.
// The mark lands in the transcript's own pointer column that way, so a sent
// message and the activity rows under it share one left edge (the `Main`
// artboard's first two rows).
func promptMarked(doc string) string {
	first, rest, multi := strings.Cut(doc, "\n")
	marked := sty.PromptMark.Render("❯") + " " + strings.TrimPrefix(first, strings.Repeat(" ", markdown.Margin))
	if !multi {
		return marked
	}
	return marked + "\n" + rest
}

// promptRule closes a sent message. It runs the pane rather than the
// document's width: what it separates is the reader's sentence from
// everything the session did about it, and that boundary is the pane's.
func promptRule(width int) string {
	return sty.PromptRule.Render(strings.Repeat("─", max(width, 0)))
}

// dividerStyle is the faint rule that opens the bottom panel and closes the
// header.
func dividerStyle(width int) string {
	return sty.Divider.Render(strings.Repeat("─", width))
}
