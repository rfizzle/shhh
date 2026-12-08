package trustreview

import (
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/rfizzle/shhh/internal/trust"
	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/rfizzle/shhh/internal/ui/keys"
)

// Answer is how the review closed. The zero value is Back, so a screen torn
// down without an answer has said nothing.
type Answer int

const (
	// Back is esc on the summary: nothing is recorded and nothing loads, and
	// the review asks again next time.
	Back Answer = iota
	// Accept is the accept: the files as shown load.
	Accept
	// Skip is carry on without: nothing loads, and the review is not shown
	// again for the same files.
	Skip
)

// level is how far down the review is open: the summary of every kind, one
// kind's files, or one file.
type level int

const (
	atSummary level = iota
	atKind
	atFile
)

// Screen is the review: a summary with one row per kind, one kind's files
// below it, and one file below that. It holds the whole keyboard and answers
// three ways; moving, looking inside and paging decide nothing
// (docs/interface/surfaces.md#the-trust-review).
type Screen struct {
	Reading Reading
	files   []*File
	// first is the index in files of each group's first file.
	first []int
	// kind is the group under the summary's pointer, and the one open below
	// it; focus is the file under the kind list's pointer, an index in files.
	kind, focus int
	at          level
	// top is the first body row drawn: the summary's first kind, the list's
	// window, or the open file's page.
	top    int
	height int
	// foot is how many rows the key row took when it was last drawn.
	foot int
	// armed says the accept key was pressed and the foot is asking to
	// confirm it; any key but the confirm disarms.
	armed bool
	// clock is the time the settle is measured on, and drawnAt when the
	// screen was first drawn; zero until it has been.
	clock   func() time.Time
	drawnAt time.Time
}

// settle is how long after it is first drawn the screen takes no answer. A
// person who started shhh and went on typing a prompt would otherwise answer
// the review with whatever letter came next, before they had seen it.
const settle = 300 * time.Millisecond

// New is the review over r.
func New(r Reading) *Screen {
	s := &Screen{Reading: r, clock: time.Now}
	for gi := range s.Reading.Groups {
		s.first = append(s.first, len(s.files))
		for fi := range s.Reading.Groups[gi].Files {
			s.files = append(s.files, &s.Reading.Groups[gi].Files[fi])
		}
	}
	return s
}

// SetSize gives the screen the terminal's rectangle; it lays itself out from
// the width it is rendered at, so only the height is kept.
func (s *Screen) SetSize(_, height int) { s.height = height }

// Update answers one key. Only an accept, skip and esc on the summary end the
// screen; esc below it goes back one level. Accept and skip are not taken
// until the screen has been drawn and has settled. Enter on the summary
// accepts in one press where nothing carries a warning, and opens the first
// warning where something does; the accept key takes two from anywhere: the
// first asks, in the foot, and only the confirm answers.
func (s *Screen) Update(msg tea.KeyPressMsg) (done bool, result Answer) {
	pressed := msg.String()
	if s.armed {
		s.armed = false
		if keys.Is(pressed, keys.Confirm.Yes) {
			return true, Accept
		}
		// Any other key, esc included, only takes the question down.
		return false, Back
	}
	settled := !s.drawnAt.IsZero() && s.clock().Sub(s.drawnAt) >= settle
	switch {
	case keys.Is(pressed, keys.Screen.Apply):
		s.armed = settled && len(s.files) > 0
	case keys.Is(pressed, keys.TrustReview.Skip):
		if settled {
			return true, Skip
		}
	case keys.Is(pressed, keys.Screen.Quit):
		if s.at == atSummary {
			return true, Back
		}
		s.at, s.top = s.at-1, 0
	case keys.Is(pressed, keys.Screen.Take):
		switch s.at {
		case atSummary:
			return s.enter(settled)
		case atKind:
			s.openFile()
		}
	case keys.Is(pressed, keys.TrustReview.Inside):
		switch s.at {
		case atSummary:
			s.openKind(s.kind)
		case atKind:
			s.openFile()
		}
	case keys.Is(pressed, keys.Output.PageUp):
		s.scroll(-s.page())
	case keys.Is(pressed, keys.Output.PageDown):
		s.scroll(s.page())
	default:
		step := keys.Step(pressed, keys.Screen.Move)
		switch {
		case step == 0:
		case s.at == atSummary:
			s.kind = min(max(s.kind+step, 0), max(len(s.Reading.Groups)-1, 0))
		case s.at == atKind:
			lo, hi := s.span(s.kind)
			s.focus = min(max(s.focus+step, lo), max(hi-1, lo))
		default:
			s.scroll(step)
		}
	}
	return false, Back
}

// enter is enter on the summary: the first warning opened where there is
// one, and otherwise the accept, once the screen has settled.
// See docs/interface/surfaces.md#the-trust-review.
func (s *Screen) enter(settled bool) (bool, Answer) {
	if g, f, ok := s.firstWarned(); ok {
		s.openKind(g)
		if f >= 0 {
			s.focus, s.at = f, atFile
		}
		return false, Back
	}
	if settled && len(s.files) > 0 {
		return true, Accept
	}
	return false, Back
}

// span is the indexes in files of group g's files, end exclusive.
func (s *Screen) span(g int) (int, int) {
	if g < 0 || g >= len(s.first) {
		return 0, 0
	}
	return s.first[g], s.first[g] + len(s.Reading.Groups[g].Files)
}

// openKind opens group g's list with the pointer on its first file.
func (s *Screen) openKind(g int) {
	if g < 0 || g >= len(s.Reading.Groups) {
		return
	}
	s.kind, s.at, s.top = g, atKind, 0
	s.focus, _ = s.span(g)
}

// openFile opens the file under the kind list's pointer.
func (s *Screen) openFile() {
	if lo, hi := s.span(s.kind); s.focus >= lo && s.focus < hi {
		s.at, s.top = atFile, 0
	}
}

// firstWarned is the first thing the review warns about, in the kinds'
// order: a file and its group, or a group alone (file -1) where what it
// warns about is the kind itself.
func (s *Screen) firstWarned() (group, file int, ok bool) {
	for gi, g := range s.Reading.Groups {
		lo, _ := s.span(gi)
		for fi := range g.Files {
			if g.Files[fi].warned() {
				return gi, lo + fi, true
			}
		}
		if g.NotLoaded || g.More > 0 {
			return gi, -1, true
		}
	}
	return 0, 0, false
}

func (s *Screen) scroll(by int) { s.top = max(s.top+by, 0) }

// page is how far a page key moves: the body's rows, less one kept in view.
func (s *Screen) page() int { return max(s.budget()-1, 1) }

// budget is the body's rows below the summary: the terminal less the
// header, the rule, the fold line, the cap line where there is one, and the
// key rows. Zero is unbounded.
func (s *Screen) budget() int {
	if s.height <= 0 {
		return 0
	}
	foot := 4 + max(s.foot, 1)
	if s.Reading.Capped {
		foot++
	}
	return max(s.height-foot, 3)
}

// View draws the summary, a kind's files, or the open file.
func (s *Screen) View(width int) string {
	if width <= 0 {
		return ""
	}
	if s.drawnAt.IsZero() {
		s.drawnAt = s.clock()
	}
	offers := s.offers()
	if s.armed {
		r := s.Reading
		offers = []components.KeyOffer{
			{Label: "accept " + plural(r.Files(), "file") + " in " + plural(len(r.Groups), "kind") + "?"},
			components.OfferAs(keys.Confirm.Yes, "yes"),
			components.OfferAs(keys.Screen.Quit, components.EscBack+" — nothing accepted"),
		}
	}
	foot := components.HintRows(offers, width)
	s.foot = len(foot)
	var out []string
	if s.at == atSummary {
		out = s.summary(width)
	} else {
		var head, fold string
		var body []string
		if s.at == atFile {
			f := s.files[s.focus]
			head = "trust review · " + string(f.Kind) + " · " + cleanField(f.Rel) + " · " + f.Mark.Word()
			body, fold = s.pageOf(s.detail(f, width))
		} else {
			head = "trust review · " + string(s.Reading.Groups[s.kind].Kind) + " · " + s.state()
			body, fold = s.list(width)
		}
		out = []string{paint(components.Palette.Bright, components.Clip(head, width)), rule(width)}
		out = append(out, body...)
		out = append(out, rule(width), paint(components.Palette.Status, components.Clip(fold, width)))
		if s.Reading.Capped {
			// Its own line under the counts, so neither clips the other.
			out = append(out, paint(components.Palette.Accent, components.Clip("⚠ "+cappedWords("the kind that stopped"), width)))
		}
	}
	out = append(out, foot...)
	return strings.Join(out, "\n")
}

// offers is the key row for the level that is open. Each fits one row at 80
// columns, in a session's pane as in a terminal: what a narrower row cannot
// carry it packs onto a second.
// See docs/interface/surfaces.md#the-trust-review.
func (s *Screen) offers() []components.KeyOffer {
	skip := components.Offer(keys.TrustReview.Skip)
	accept := components.OfferAs(keys.Screen.Apply, "accept")
	back := components.OfferAs(keys.Screen.Quit, components.EscBack)
	switch s.at {
	case atFile:
		return []components.KeyOffer{
			components.Offer(keys.Screen.Move), components.OfferAs(keys.Output.PageDown, "page"), accept, skip, back,
		}
	case atKind:
		return []components.KeyOffer{components.Offer(keys.Screen.Move), components.Offer(keys.Screen.Take), accept, skip, back}
	}
	notNow := components.OfferAs(keys.Screen.Quit, components.EscBack+" — not now")
	if len(s.Reading.Groups) == 0 {
		return []components.KeyOffer{skip, notNow}
	}
	enter := components.OfferAs(keys.Screen.Take, "accept")
	switch _, _, warned := s.firstWarned(); {
	case warned:
		enter = components.OfferAs(keys.Screen.Take, "see warning")
	case s.Reading.Untrusted:
		enter = components.OfferAs(keys.Screen.Take, "trust all")
	}
	return []components.KeyOffer{enter, components.OfferAs(keys.TrustReview.Inside, "look"), skip, notNow}
}

// state is the header's word for the checkout.
func (s *Screen) state() string {
	if s.Reading.Untrusted {
		return "not trusted yet"
	}
	return "changed since you trusted it"
}

// list is the open kind's files in the window around the pointer, and the
// fold line under it: what is above and below the window, counted, always.
func (s *Screen) list(width int) ([]string, string) {
	r := s.Reading
	g := r.Groups[s.kind]
	before := "before: kept when you trusted it"
	if !r.Before {
		before = "no before: this is what would load"
	}
	pinned := []string{paint(components.Palette.Dim, components.Clip(before, width)), ""}
	// rows scroll under the pinned line; info says what each row stands for.
	var rows []string
	var info []rowInfo
	add := func(row string, i rowInfo) { rows, info = append(rows, row), append(info, i) }
	heading := string(g.Kind) + " · " + plural(g.Count(), "file")
	switch {
	case g.Capped:
		heading += " · ⚠ " + cappedWords("this kind")
	case g.NotLoaded:
		heading += " · ⚠ does not load"
	}
	add(paint(components.Palette.Info, components.Clip(heading, width)), rowInfo{file: -1})
	lo, hi := s.span(s.kind)
	for n := lo; n < hi; n++ {
		for _, l := range s.fileRows(s.files[n], n == s.focus, width) {
			add(l, rowInfo{file: n, kind: g.Kind})
		}
	}
	if g.More > 0 {
		add(paint(components.Palette.Dim, components.Clip("  … "+plural(g.More, "more file")+" in "+string(g.Kind)+", counted and not listed", width)),
			rowInfo{file: -1, kind: g.Kind, more: g.More})
	}
	listed := hi - lo
	budget := s.budget()
	if budget == 0 || len(pinned)+len(rows) <= budget {
		fold := "all " + plural(listed, "file") + " shown"
		if g.More > 0 {
			fold = "all " + plural(listed, "listed file") + " shown · " + strconv.Itoa(g.More) + " more counted and not listed"
		}
		return append(pinned, rows...), fold
	}
	// The window keeps the pointer's file whole and on screen, with its
	// kind's heading where the heading is the row above it.
	room := max(budget-len(pinned), 1)
	first, end := -1, 0
	for i, ri := range info {
		if ri.file == s.focus {
			if first < 0 {
				first = i
			}
			end = i + 1
		}
	}
	if first > 0 && info[first-1].file == -1 {
		first--
	}
	top := min(s.top, max(first, 0))
	if end > top+room {
		top = min(end-room, first)
	}
	top = min(max(top, 0), max(len(rows)-room, 0))
	s.top = top
	stop := min(top+room, len(rows))
	return append(pinned, rows[top:stop]...), foldWords(info, top, stop)
}

// rowInfo is what one row of the list stands for: a file's row, or a kind's
// heading (file -1), or a kind's count of files it does not list (more).
type rowInfo struct {
	file int
	kind trust.Kind
	more int
}

// foldWords counts the files above and below the window: a file any row of
// which is out of the window is counted, and a kind's files not listed are
// counted where their row is.
func foldWords(info []rowInfo, top, end int) string {
	count := func(rows []rowInfo) int {
		files := 0
		seen := map[int]bool{}
		for _, ri := range rows {
			switch {
			case ri.more > 0:
				files += ri.more
			case ri.file >= 0 && !seen[ri.file]:
				seen[ri.file] = true
				files++
			}
		}
		return files
	}
	above, below := count(info[:top]), count(info[end:])
	words := plural(below, "more file") + " below"
	if above > 0 {
		words = strconv.Itoa(above) + " above · " + words
	}
	return words
}

// fileRows is one file in the list: its mark, its path and what it says
// about itself, and under it the first of what it declares.
func (s *Screen) fileRows(f *File, focused bool, width int) []string {
	lead := "  "
	if focused {
		lead = paint(components.Palette.Info, "❯") + " "
	}
	head := lead + paint(markTone(f.Mark), padRight(f.Mark.Word(), 8)) + " " + cleanField(f.Rel)
	switch {
	case f.Link != "":
		head += " → " + cleanField(f.Link) + " · a link"
	case f.Problem != "":
		head += " · " + f.Problem
	case f.NoBefore && f.Mark == MarkChanged:
		head += " · no before kept"
	}
	out := []string{components.Clip(head, width)}
	if w := f.landing(); w != "" {
		out = append(out, components.Clip("             "+w, width))
	}
	const shown = 3
	for i, e := range f.Entries {
		if i == shown {
			out = append(out, paint(components.Palette.Dim, components.Clip("             … "+plural(len(f.Entries)-shown, "more")+" · "+keys.Bracket(keys.Screen.Take)+" opens them all", width)))
			break
		}
		out = append(out, components.Clip("             "+entryGlyph(e)+e.Text, width))
		if e.Note != "" {
			out = append(out, components.Clip("               "+noteRow(e.Note), width))
		}
	}
	return out
}

// noteRow is an entry's warning behind the risk mark.
func noteRow(note string) string { return paint(components.Palette.Accent, "⚠") + " " + note }

// linkWarning is what a refused file's row says, behind the risk mark: the
// sentence the start screen uses, and that its kind does not load until it is
// fixed.
func linkWarning(refused string) string {
	return paint(components.Palette.Accent, "⚠") + " this kind does not load until it is fixed: " + cleanField(refused)
}

// landing is what a refused file or a link says under its row, or nothing: a
// link the loaders follow says where it lands and that trust digests the
// target under its own name.
func (f File) landing() string {
	switch {
	case f.Refused != "":
		return linkWarning(f.Refused)
	case f.Into != "":
		return "a link to " + cleanField(f.Link) + ": loads " + cleanField(f.Into) + ", which trust digests under its own name"
	}
	return ""
}

// cappedWords is what a kind whose walk stopped at the bound says; kind is
// how the line refers to it.
func cappedWords(kind string) string { return kind + " does not load: " + cappedReason() }

// cappedReason is why a kind whose walk stopped at the bound does not load.
func cappedReason() string {
	return "the walk stopped at " + strconv.Itoa(maxWalk) +
		" files, what lies past them is not listed, and a smaller directory lifts it"
}

// entryGlyph is the activity table's mark for what an entry does: $ for a
// program it starts, ⇄ for a server it reaches.
func entryGlyph(e Entry) string {
	switch {
	case e.Runs:
		return paint(components.Palette.Accent, components.KindGlyph(components.ActivityCommand)) + " "
	case e.Remote:
		return paint(components.Palette.Accent, components.KindGlyph(components.ActivityRemote)) + " "
	}
	return "  "
}

func markTone(m Mark) components.Token {
	switch m {
	case MarkChanged:
		return components.Palette.Accent
	case MarkRemoved:
		return components.Palette.Del
	}
	return components.Palette.Add
}

// pageOf is the open file's rows from the page's top, and the line that says
// where in them the page is.
func (s *Screen) pageOf(rows []string) ([]string, string) {
	budget := s.budget()
	if budget == 0 || len(rows) <= budget {
		s.top = 0
		return rows, "all " + plural(len(rows), "line") + " shown"
	}
	s.top = min(s.top, len(rows)-budget)
	end := s.top + budget
	return rows[s.top:end], "lines " + strconv.Itoa(s.top+1) + "–" + strconv.Itoa(end) + " of " + strconv.Itoa(len(rows)) +
		" · " + plural(len(rows)-end, "more line") + " below"
}

func rule(width int) string { return paint(components.Palette.Dim, strings.Repeat("─", width)) }

func wrapRows(text string, width int) []string { return components.Wrap(text, width) }

func padRight(s string, n int) string { return components.PadRight(s, n) }

// paint draws s in a palette colour, read at the moment of drawing so a
// palette swapped while the screen is up is the palette it is drawn in.
func paint(t components.Token, s string) string {
	return lipgloss.NewStyle().Foreground(t.Color()).Render(s)
}

// hardWrap cuts a line into rows of width cells, never dropping a cell: the
// first row behind lead, every row after it behind cont.
func hardWrap(line string, width int, lead, cont string) []string {
	room := max(width-lipgloss.Width(lead), 1)
	parts := strings.Split(ansi.Hardwrap(line, room, true), "\n")
	out := make([]string, len(parts))
	for i, p := range parts {
		if i == 0 {
			out[i] = lead + p
		} else {
			out[i] = cont + p
		}
	}
	return out
}
