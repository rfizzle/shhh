package components

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/rfizzle/shhh/internal/ui/keys"
)

// SelectOption is one row of a selector: the label, the dim continuation
// beside it, and the short field right-aligned at the end of the row.
// RequireNote marks options that a NoteSelect refuses to confirm without a
// note.
type SelectOption struct {
	Label string
	// Desc is the option's own continuation, drawn dim on the same row in a
	// column of its own — the price beside a model, what a command does, when
	// a session was last touched. Every row carries it, not only the
	// focused one: a catalog you have to walk to read is a catalog you cannot
	// compare. The plan card is the exception and says why (FocusDesc).
	Desc string
	// Value is the row's own answer, drawn between the label column and the
	// description in a colour of its own: `⏵⏵ auto`, `⛨ workspace-write`,
	// `gpt-5.2`. It is the config screen's field and no other list's —
	// everywhere else a continuation is a note about the option, and a note
	// has nothing to be toned about. A list that sets none renders exactly as
	// it did before this field existed.
	Value string
	// valueTone reads the value the way a card field is read: safe,
	// open, at risk, or an unremarkable statement of fact. The glyph beside
	// it says the same thing, so the colour is never carrying it alone
	// (invariant 1).
	valueTone FieldTone
	// Number is what the row is called where that is not its position in the
	// list — the rewind picker's turn number, which counts down as the list
	// is read. It takes the numbering column, so the figure stays chrome and
	// right-aligned instead of riding the label as text the query would
	// match. A card that sets it takes Unnumbered with it: the jump keys
	// address positions, and the digits on screen are not those digits.
	Number int
	// Detail is the row's continuation where Desc's one dim run will not do:
	// a fact made of several tokens, each read in its own tone — the rewind
	// picker's `▎3 files +30 −4`, where the mutation mark, the lines added
	// and the lines removed say three different things and the words between
	// them say none. It joins the label with the ` · ` a row's facts are
	// joined with everywhere else, and it takes Desc's place on a row that
	// sets both.
	//
	// The spans are text and a tone rather than a string the caller has
	// already painted, because the row is painted twice: unlit each span
	// wears its own tone, and lit the whole row goes bright on the focus
	// background, which a run of escapes arriving from outside could only
	// punch holes in.
	Detail []DetailSpan
	// Meta is the right-aligned field at the end of the row: a key binding,
	// `this one`, the reason an unavailable row is unavailable. It is the
	// short field — one clause, never a sentence — and it is dropped before
	// Desc is, because Desc is the row's own words and Meta is a label on
	// them.
	Meta     string
	metaTone FieldTone
	// Recommended is the list's own answer to "which of these would you
	// take". It rides the meta field in a word, ahead of whatever the meta
	// already said, so a monochrome terminal loses nothing — a recommendation
	// carried by position or by colour would be a recommendation half the
	// readers never see
	// (docs/interface/principles.md#colour-never-carries-meaning-alone).
	// Leading the list is the caller's: the rows arrive in the order they are
	// drawn.
	Recommended bool
	RequireNote bool
	// Values are the answers this row can hold, and Value is which of them
	// it holds now. A row that carries them is a field rather than a choice:
	// the key that toggles a checkbox elsewhere steps this row's answer to
	// the next one, in place, and the card is never left. It is how a header
	// is set without a form and without an editor — kind, priority, size —
	// and a row that sets none behaves exactly as it did before this field
	// existed.
	Values []string
	// Header marks a row that labels the run of options beneath it rather than
	// offering one — the palette's COMMANDS / SESSIONS / FILES rails (
	// docs/interface/surfaces.md#the-palette). Focus steps over it, it is never
	// numbered, and no key can land on it.
	Header bool
	// Fold marks the marker at the foot of a list the caller trimmed itself,
	// and holds the count it is standing in for: `↓ 16 more`, dim, in the
	// wording every windowed list on the screen already folds in
	// (docs/interface/principles.md#fold-never-hide). The caller writes no
	// Label — a fold that said "… keep typing" on one list and "↓ 16 more" on
	// the next would be two markers for one fact.
	//
	// It is separate from Header because a rail and a fold are opposite
	// things: a rail is a heading over rows that are there, bold and Info,
	// and a fold is chrome about rows that are not. Focus steps over both.
	Fold int
	// Dim marks an option that is showing but cannot be acted on right now,
	// rendered behind ⊘ with its Desc stating why. It stays
	// selectable, because choosing it is how the surface says why.
	Dim bool
}

// DetailSpan is one token of a row's Detail: what it says and how it is
// read. The tones are the card field's, because a list row's facts and a
// card field's are the same facts — an answer that reassures, one that should
// give pause, and the words in between that are neither.
type DetailSpan struct {
	Text string
	Tone FieldTone
}

// detailSep joins the label to its detail. It is the separator every row in
// the product joins two equal facts with, so a reader who has learned it on
// the frame's vitals has learned it here
// (docs/interface/principles.md#one-grid).
const detailSep = " · "

// detailText is the detail as plain cells: what the row is measured by, and
// what a lit row is painted from.
func (opt SelectOption) detailText() string {
	var b strings.Builder
	for _, s := range opt.Detail {
		b.WriteString(s.Text)
	}
	return b.String()
}

// detailPainted is the detail with each span in its own tone, clipped to the
// room the row has left. Clipping is done on the painted run rather than on
// the plain one so a span cut in half still ends inside its own colour.
func (opt SelectOption) detailPainted(width int) string {
	var b strings.Builder
	for _, s := range opt.Detail {
		b.WriteString(s.Tone.style().Render(s.Text))
	}
	return Clip(b.String(), width)
}

// selectResult is the single-select Update result.
type selectResult struct {
	Index    int
	Canceled bool
	// Alt is set when AltKey took the option rather than enter. It is the
	// card's way of answering "which of the two readings of this choice",
	// for a surface where taking an option means one thing now and another
	// thing from now on.
	Alt bool
}

// queryCursor is the block that follows what has been typed into the filter
// row when the card is painting its own cursor. A card knows nothing about
// where on the screen it was drawn, so it cannot place the terminal's; a host
// that does know turns the painted one off and reads Cursor instead
// (docs/interface/surfaces.md#selectors).
const queryCursor = "█"

// queryPrompt leads the filter row. The cursor stands after it and after
// whatever has been typed, so it is measured rather than written down twice.
const queryPrompt = "› "

// Select is the single-select card (docs/interface/surfaces.md#selectors):
// ↑↓/jk move, enter selects, number keys select immediately, esc cancels, and
// — on a list long enough to want one — / opens a filter row above the
// window.
type Select struct {
	Title   string
	Options []SelectOption
	Focus   int
	// MaxLines bounds the card height, frame included; long lists scroll with
	// … markers. 0 means unbounded.
	MaxLines int
	// Chips ride the right end of the title border. A card that sets
	// none gets the window's own count instead — see chips.
	Chips []string
	// Tone is the frame's colour: chrome on a card that is showing a list,
	// Info on one that is asking a question with it (cardTone).
	Tone cardTone
	// Rail is the label the host puts on the rule above the card, for a
	// picker that is a surface in its own right rather than a menu a command
	// dropped — the rewind's timeline. The card carries the word and does not
	// draw it: the rule that names the keyboard's owner is the session's
	// chrome, drawn where DRAFT, DECISION and READING are drawn, and a card
	// that drew one for itself would be a second rail in a second place
	// (docs/interface/surfaces.md#the-rewind). Empty on every other picker.
	Rail string
	// Lead is the sentence the options answer, in rows the caller has already
	// wrapped, pinned above them. It is a body row rather than the card's
	// title because a title is clipped into the border it is drawn on, and
	// the one thing on a question card that must never be half-read is the
	// question (docs/interface/surfaces.md#the-question-card).
	Lead []string
	// HintKeys replaces the default key row for a surface whose keys are not
	// the family's, given as its offers and in reading order. Offers rather
	// than one string because nothing on a key row is ever truncated
	// (docs/interface/principles.md#fold-never-hide): a terminal too narrow
	// for the joined run takes another row, and a row handed over pre-joined
	// can only be cut in the middle of a clause — and because the key and
	// the words beside it are painted apart, which a sentence cannot be.
	// A host that also names CancelLabel leaves esc off its own offers: the
	// card puts it last, in those words, so the way out is worded where every
	// card in the family words it.
	HintKeys []KeyOffer
	// AltKey is a second way to take the focused option, and AltLabel is what
	// it buys. They are for a card whose choice has two readings — /model's
	// "this session" and "and from now on" — where an option that quietly
	// picked one of them would be a decision the card made for the reader.
	// Empty AltKey leaves the card with enter alone.
	//
	// Like j/k it is a bare letter, so it acts only while the query line is
	// closed: a card being typed into keeps every letter as text. On a card
	// that opens as a search that is ctrl+u away, and the key row says so.
	AltKey   string
	AltLabel string
	// Target is the offer for a card whose host points it at one of several
	// things — the /model picker's session or flow — and answers the key
	// itself (keys.Select.Flow). The card only offers it on its key row,
	// where it is never dropped and is up with the query line open too,
	// because the chord is not text. Empty offers nothing.
	Target KeyOffer
	// CancelLabel is what esc leaves, as one of the closed list, with
	// the clause after it that a surface needs — `back — stays on gpt-5.2` on
	// the model picker, `keeps waiting — nothing is sent` on a question. Empty
	// takes the family's, which is `back` (cancelOffer); it is never the
	// register's bare `cancel`
	// (docs/interface/principles.md#esc-is-always-the-safe-answer).
	CancelLabel string
	// EnterLabel is what enter buys, for a card where "select" is not the
	// whole answer because AltKey buys something else. Empty is "select".
	EnterLabel string
	// Actions are keys the host answers on the focused option beyond
	// taking it — the saved-chat picker's delete and rename. The card only
	// offers them on its key row; like AltKey they are bare letters and so
	// are text while the query line is open, which is the host's to honour
	// (it reads Filtering before answering one). They are offers and are
	// never dropped from the row.
	Actions []keys.Binding
	// Unnumbered drops the "1." prefixes and the number-jump keys, for a
	// surface where a digit is text rather than a jump.
	Unnumbered bool
	// idle draws the card with no row lit, for a card on a surface where
	// something else holds the keyboard until a key hands it over — the
	// profile drafter's sections. A pointer on a card that is not answering
	// keys would claim the keyboard twice
	// (docs/interface/principles.md#a-key-is-inert-until-its-surface-holds-the-keyboard).
	// The host supplies the key row that says how the card is reached.
	idle bool
	// FocusDesc keeps each option's Desc under the focused option instead of
	// on every row. It is the plan card's rule and no other surface's:
	// there the descriptions are consequences of taking the option, and four
	// consequences stacked at once is a wall rather than a choice. Everywhere
	// else the description is a property of the option, which is a thing you
	// read across the list.
	FocusDesc bool
	// Stack lets a row below CardFloor give up its right column before it
	// gives up its words: the description wraps in the column it already
	// has and the meta field moves under it, instead of the description
	// being clipped to a stub beside the meta. A card whose rows are
	// sentences the reader decides on sets it; a menu of short names does not
	// need to.
	Stack bool
	// QueryHint is the placeholder the query row draws while nothing has been
	// typed into it. A row opened by a key names what it is for; a surface
	// that is a query line from the start (the palette) does not need telling.
	QueryHint string

	// Body is a reading pinned under the options, in rows the caller has
	// already rendered — the prose of the thing the options are about. It is
	// the last thing the card spends height on and the first it folds: the
	// options are what a key can land on, and a card that dropped those to
	// keep the reading would be a card that cannot be answered.
	Body []string
	// Warning is the one line a card states above its key row when something
	// about the answer it is holding will not survive being taken — a
	// dependency that names nothing, a value off its scale. Pinned like the
	// hints, because a warning that scrolls away is a warning nobody made.
	Warning string

	// Filterable offers / on the key row and lets it open the query line.
	// Past a dozen entries walking is the slow way, so every picker
	// that opens over a catalog sets this; a card that is a fixed set of
	// answers does not.
	Filterable bool
	// Filtering is whether the query line is open. It is the card's own
	// state when / opened it, and a caller's when the surface is a query
	// line with a list under it from the start — the palette, and every card
	// that opens over a catalog rather than over a fixed set of answers
	// (docs/interface/surfaces.md#selectors). ctrl+u on an empty query closes
	// it again, which is how a card whose rows carry their own letters gets
	// them back.
	Filtering bool
	// Query is the text that produced Options. The component never filters:
	// the caller passes the matches and the query that made them, so the
	// match rule stays where it is chosen rather than hiding in a primitive
	//. Query is what the row echoes and what a matched run is bolded
	// against.
	Query string
	// Total is how many options Query was applied to, for the row's "4 of 24
	// match" and for the title rail. 0 means the caller has not said, and
	// the card counts what it was given instead.
	Total int
	// Closest names the nearest option that does exist, shown on the card
	// that matched nothing. The caller knows it because the caller is what
	// matched.
	Closest string

	// queryEdited records that the last Update changed Query, so a host can
	// re-run its match rule. QueryChanged reads and clears it.
	queryEdited bool

	// hostCursor says the host places the terminal's own cursor on the filter
	// row, so the card draws a space where its block would go. It is stored
	// as the negation of what SetVirtualCursor takes because every card in
	// the tree is a composite literal: the zero value has to be the painted
	// cursor, which is the only cursor a card whose host never said otherwise
	// can have.
	hostCursor bool

	// list is the shared pointer and window (list.go). It is a field rather
	// than a local because the window is state: a card that recomputed where
	// it was scrolled to on every keystroke would re-centre under the reader.
	// A filter that shortened the list clamps it and a Focus outside it pulls
	// it back, so no host has to reset it.
	list List[SelectOption]

	// laidWidth and laidNumbered are the width and numbering the rows were
	// last laid out at, kept so the list can ask how many screen rows an
	// option takes: a stacked option takes more than one, and the window
	// cannot know that from the option.
	laidWidth    int
	laidNumbered bool
}

// pointer aims the shared list at this card's own fields and hands it back.
// Options and Focus stay the card's, because hosts set both — a picker opens
// with the pointer on the model in use — so the shape of the list is restated
// here on the way in and the focus the movement left is read back out.
//
// Restated on every call, and that is not waste: the two functions close over
// this receiver, and a card is a value that gets copied — the session holds
// its picker by value and hands copies of the whole model around. A pair kept
// from an earlier call would be answering about the card it was built on,
// which after one copy is not this one.
//
// Every option is one row, its description riding the row rather than sitting
// under it, except on a FocusDesc card where the focused option carries its
// consequence underneath. Group rails label the options beneath them rather
// than offering one, so the pointer steps over them and the markers do not
// offer to scroll to them.
func (s *Select) pointer() *List[SelectOption] {
	s.list.Items, s.list.Focus = s.Options, s.Focus
	s.list.skipFn = func(o SelectOption) bool { return o.passive() }
	s.list.rows = func(i int) int {
		if s.FocusDesc && i == s.Focus && !s.Options[i].passive() && s.Options[i].Desc != "" {
			return 2
		}
		if s.Stack && s.laidWidth > 0 && !s.Options[i].passive() {
			g, inner := s.gridAt(s.laidWidth, s.laidNumbered)
			leftW := g.label
			if g.num > 0 {
				leftW += g.num + 1
			}
			if d, m, ok := s.stackText(s.Options[i], leftW, g, inner); ok {
				return max(len(d)+len(m), 1)
			}
		}
		return 1
	}
	return &s.list
}

// moved applies the family's movement keys and reports whether the keystroke
// was one of them. Which binding answers is the register's own reading of
// this card: a card with its query line open is a surface being typed into,
// where the arrows move and a j is a letter, and so is a card whose rows
// carry no numbers — the picker a setting opens, which the register lists as
// moving on the arrows alone.
func (s *Select) moved(pressed string) bool {
	l := s.pointer()
	moved := false
	switch {
	case s.Filtering:
		moved = l.moveTyping(pressed, keys.Select.Move)
	case s.Unnumbered:
		moved = l.Move(pressed, keys.Select.Move)
	default:
		moved = l.Move(pressed, keys.Select.MoveJK)
	}
	s.Focus = l.Focus
	return moved
}

func (s *Select) Update(msg tea.KeyPressMsg) (done bool, result selectResult) {
	s.normalizeFocus()
	pressed := msg.String()
	switch {
	case s.moved(pressed):
		return false, selectResult{}
	case keys.Is(pressed, keys.Select.Take):
		// A card that matched nothing has nothing for enter to take, and a
		// key that cannot act does not act (invariant 5).
		if s.selectable() == 0 {
			return false, selectResult{}
		}
		return true, selectResult{Index: s.Focus}
	case keys.Is(pressed, keys.Select.Cancel):
		// esc backs out one level and changes nothing: a query typed into
		// the row is cleared, an empty row in front of the card's own keys
		// closes and hands them back, and only then does the card go
		// (docs/interface/principles.md#esc-is-always-the-safe-answer).
		if s.Filtering && s.Query != "" {
			s.Query, s.queryEdited = "", true
			return false, selectResult{}
		}
		if s.Filtering && s.hasRowKeys() {
			s.Filtering = false
			return false, selectResult{}
		}
		return true, selectResult{Index: -1, Canceled: true}
	}
	// With the query line open, the query line is the surface: everything
	// that is not movement or dispatch is text. A digit typed into a model
	// name is a digit and so is a j — the reading the palette has always had
	//, which the filter row is what generalizes. It is also what
	// stops a model name with a 5 in it from switching the model mid-word.
	if s.Filtering {
		s.editQuery(msg)
		return false, selectResult{}
	}
	// The second reading of the focused option, checked before the digits so
	// a card whose alt key is a digit is still coherent. Like enter it needs
	// something to take.
	if s.AltKey != "" && pressed == s.AltKey && s.selectable() > 0 {
		return true, selectResult{Index: s.Focus, Alt: true}
	}
	switch {
	case keys.Is(pressed, keys.Select.Toggle):
		s.cycle(1)
	case keys.Is(pressed, keys.Select.Filter):
		if s.Filterable {
			s.Filtering = true
		}
	default:
		if s.Unnumbered {
			break
		}
		if n := digitIndex(pressed, s.selectable()); n >= 0 {
			s.Focus = s.selectableIndex(n)
			return true, selectResult{Index: s.Focus}
		}
	}
	return false, selectResult{}
}

// cycle steps the focused row's own answer to the next of the answers it
// carries, wrapping at the end. A row that carries none is not a row this key
// can land on, and nothing happens — which is what keeps the key free on
// every card whose rows are choices rather than fields.
//
// A value that is not one of the row's own — a header field off its scale, as
// a file may well carry — steps to the first, which is how an off-scale value
// is got back onto the scale without a second key for it.
func (s *Select) cycle(delta int) bool {
	if s.Focus < 0 || s.Focus >= len(s.Options) {
		return false
	}
	opt := &s.Options[s.Focus]
	if len(opt.Values) == 0 {
		return false
	}
	n := len(opt.Values)
	at := slices.Index(opt.Values, opt.Value)
	opt.Value = opt.Values[((at+delta)%n+n)%n]
	return true
}

// cycles reports whether any row is a field, which is what puts the key that
// changes one on the key row.
func (s *Select) cycles() bool {
	for _, opt := range s.Options {
		if len(opt.Values) > 0 {
			return true
		}
	}
	return false
}

// editQuery applies one keystroke to the open query line: backspace takes a
// rune back, and anything that types adds to it. Clearing it is esc's
// (Update).
func (s *Select) editQuery(msg tea.KeyPressMsg) {
	switch pressed := msg.String(); {
	case keys.Is(pressed, keys.Query.Rub):
		if r := []rune(s.Query); len(r) > 0 {
			s.Query, s.queryEdited = string(r[:len(r)-1]), true
		}
	default:
		if text := typedRunes(msg); text != "" {
			s.Query, s.queryEdited = s.Query+text, true
		}
	}
}

// QueryChanged reports — and clears — whether the last Update edited the
// query. It is how a host learns to re-run its match rule: the card does not
// filter, so the answer to a changed query is new Options from the caller.
func (s *Select) QueryChanged() bool {
	changed := s.queryEdited
	s.queryEdited = false
	return changed
}

// typedRunes is what a key contributes to a query line, or "" for a key that
// types nothing — which in v2 is the key's own Text, empty for every special
// key and for a key held under a modifier.
func typedRunes(msg tea.KeyPressMsg) string { return msg.Text }

func (s *Select) View(width int) string {
	s.normalizeFocus()
	// The query line, the warning and the key hints are pinned: the list
	// scrolls under them, so what the card spends on them comes off the
	// list's budget before the window is drawn.
	head := append(leadRows(s.Lead, width), s.queryRows(width)...)
	tail := append(s.warningRows(width), hintRows(s.hintSegments(width), width)...)
	budget := s.bodyBudget(len(head) + len(tail))
	// The reading under the options is what the options are about, so the
	// options keep their rows and the reading folds. It keeps a row wherever
	// the card has one to spare, down to the marker alone: a reading that
	// vanished leaves a frame around four fields, which says nothing about
	// what the fields are for.
	options := budget
	if len(s.Body) > 0 && budget > 1 {
		options = max(budget-minProseRows, 1)
	}
	body, shown := s.visibleRows(width, options, !s.Unnumbered)
	prose := -1
	if budget > 0 {
		prose = max(budget-len(body), 0)
	}
	rows := append(head, body...)
	rows = append(rows, s.proseRows(width, prose)...)
	rows = append(rows, tail...)
	rows = boundRows(rows, s.MaxLines)
	return Card{Title: s.Title, chips: s.chips(shown), tone: s.Tone}.Render(rows, width)
}

// leadRows are the sentence a card's options answer and the blank row that
// keeps it off them. It is pinned, so what it spends comes off the list's
// budget before the window is drawn — a question that pushed its own answers
// off the card would be worse than no question at all.
//
// It is a function rather than a method because the checkbox list draws the
// same rows above the same kind of question, and a second copy of five lines
// is where two cards come to disagree about a blank row.
func leadRows(lead []string, width int) []string {
	if len(lead) == 0 {
		return nil
	}
	inner := Card{}.Inner(width)
	rows := make([]string, 0, len(lead)+1)
	for _, l := range lead {
		rows = append(rows, sty.body.Render(Clip(l, inner)))
	}
	return append(rows, "")
}

// minProseRows is the least the reading under the options is worth keeping:
// a row of it and the marker saying how much was folded. Below that the card
// is too short to be showing prose at all, and the whole budget goes to the
// options.
const minProseRows = 2

// warningRows is the pinned warning, or nothing. It wraps rather than clips:
// a warning is a sentence, and half a sentence about what will not survive
// being taken is worse than no room for it at all.
func (s *Select) warningRows(width int) []string {
	if s.Warning == "" {
		return nil
	}
	return wrapWarn(s.Warning, Card{}.Inner(width))
}

// proseRows is the reading under the options, folded to the rows it was
// given with the count of what was folded — the same marker the lists use, so
// a reader who has learned one has learned the other. A negative budget is a
// card with no height bound, which is what a test or a self-sizing surface
// gets.
func (s *Select) proseRows(width, budget int) []string {
	if len(s.Body) == 0 || budget == 0 {
		return nil
	}
	inner := Card{}.Inner(width)
	if budget < 0 || len(s.Body) <= budget {
		rows := make([]string, 0, len(s.Body))
		for _, l := range s.Body {
			rows = append(rows, Clip(l, inner))
		}
		return rows
	}
	keep := max(budget-1, 0)
	rows := make([]string, 0, budget)
	for _, l := range s.Body[:keep] {
		rows = append(rows, Clip(l, inner))
	}
	return append(rows, listOverflowRow("↓", len(s.Body)-keep, "", inner))
}

// cancelOffer is esc as this card offers it: the host's words where it has
// them, and the single-select family's where it does not.
func (s *Select) cancelOffer() KeyOffer { return cancelOffer(s.CancelLabel, takeNone) }

// filterBack is esc while the query row is open. On a card holding a
// decision — one whose way out keeps it waiting — it says that at every
// level, because `back` on a card asking for an answer reads as dismissing
// it; everywhere else it is the plain way back.
func (s *Select) filterBack() KeyOffer {
	if s.CancelLabel == EscWaits {
		return s.cancelOffer()
	}
	return keyOfferAs(keys.Select.Cancel, EscBack)
}

// hintSegments is the card's key row, and the order it gives things up in.
// The filter changes it twice: an open query line offers the key that clears
// it, and a card that matched nothing offers only that one and esc, because
// nothing else on it can act.
//
// Nothing on a key row is ever truncated (invariant 4), so a row too long for
// the terminal sheds a segment rather than clipping one: the number-jump
// reminder goes first, because every row on screen is already carrying its
// own number, and then j/k, which is a second name for a key the row still
// offers. What an offer is — the filter, the selection, the way out — never
// goes.
// enterLabel is what enter buys, defaulting to the plain reading.
func (s *Select) enterLabel() string {
	if s.EnterLabel != "" {
		return s.EnterLabel
	}
	return "select"
}

// hasRowKeys reports whether closing the query line would hand anything back:
// the numbers, the card's second reading of a choice, or a host action. A card
// with none of them has nothing behind its filter row and never offers a way
// out of it.
func (s *Select) hasRowKeys() bool {
	return !s.Unnumbered || s.AltKey != "" || len(s.Actions) > 0
}

func (s *Select) hintSegments(width int) []KeyOffer {
	if len(s.HintKeys) > 0 {
		if s.CancelLabel != "" {
			return append(append([]KeyOffer(nil), s.HintKeys...), s.cancelOffer())
		}
		return s.HintKeys
	}
	if s.Filtering {
		// esc is one level per press while the row is open: with something
		// typed it clears, with nothing typed it closes the row, and on a
		// card with nothing behind the row it leaves. Each is a step back
		// with nothing staged, so the row says `back` for all three
		// (docs/interface/principles.md#esc-is-always-the-safe-answer).
		back := s.filterBack()
		if s.Query != "" && s.selectable() == 0 {
			return presentSegments([]KeyOffer{s.Target, back})
		}
		return presentSegments([]KeyOffer{keyOffer(keys.Select.Move), keyOffer(keys.Select.Take), s.Target, back})
	}
	move := keyOffer(keys.Select.MoveJK)
	// A card whose rows are fields offers the key that changes one. It is an
	// offer and never dropped: on such a card it is the only key that does
	// anything to what the card is holding.
	var change KeyOffer
	if s.cycles() {
		change = keyOfferAs(keys.Select.Toggle, "change it")
	}
	// The number jump is a key row offer like any other, so it is written
	// the way every offer is: the range in brackets and the imperative
	// beside it, rather than a bare `1–9` a reader has to be told is a key
	// (docs/interface/principles.md#a-key-is-inert-until-its-surface-holds-the-keyboard).
	jump := KeyOffer{Key: keys.Bracketed(fmt.Sprintf("1–%d", s.selectable())), Label: "jump"}

	var filter KeyOffer
	if s.Unnumbered {
		// No numbers to offer means no j/k either, on a list typed into.
		move, jump = keyOffer(keys.Select.Move), KeyOffer{}
	}
	if s.Filterable {
		filter = keyOffer(keys.Select.Filter)
	}
	// The two readings of the choice, when there are two. Both are offers and
	// so neither is ever dropped; what enter buys has to be named once the
	// alt key names something else, or the pair reads as "select, or this
	// other specific thing" and enter becomes the unlabelled one.
	take, alt := keyOffer(keys.Select.Take), KeyOffer{}
	if s.AltKey != "" {
		take = keyOfferAs(keys.Select.Take, s.enterLabel())
		alt = KeyOffer{Key: keys.Bracketed(s.AltKey), Label: s.AltLabel}
	}
	inner := Card{}.Inner(width)
	actions := make([]KeyOffer, 0, len(s.Actions))
	for _, b := range s.Actions {
		actions = append(actions, keyOffer(b))
	}
	rungs := [][]KeyOffer{
		rung([]KeyOffer{move, change, take, alt, s.Target}, actions, []KeyOffer{jump, filter, s.cancelOffer()}),
		rung([]KeyOffer{move, change, take, alt, s.Target}, actions, []KeyOffer{filter, s.cancelOffer()}),
		rung([]KeyOffer{keyOffer(keys.Select.Move), change, take, alt, s.Target}, actions, []KeyOffer{filter, s.cancelOffer()}),
	}
	for _, rung := range rungs {
		segs := presentSegments(rung)
		if lipgloss.Width(keyOffers(segs)) <= inner {
			return segs
		}
	}
	return presentSegments(rungs[len(rungs)-1])
}

// rung is one key row in order: what moves and takes, then the
// host's own actions, then the filter and the way out.
func rung(head, actions, tail []KeyOffer) []KeyOffer {
	out := make([]KeyOffer, 0, len(head)+len(actions)+len(tail))
	out = append(out, head...)
	out = append(out, actions...)
	return append(out, tail...)
}

// presentSegments drops the rungs' empty placeholders, which is what a
// segment the card has no reason to offer leaves behind.
func presentSegments(segs []KeyOffer) []KeyOffer {
	out := make([]KeyOffer, 0, len(segs))
	for _, s := range segs {
		if s.Key != "" {
			out = append(out, s)
		}
	}
	return out
}

// queryRows is the pinned filter row: the ▸ prompt with what has been
// typed and its block cursor, and — for a caller that said how big the
// catalog behind it is — how many of that catalog the query matched. Both
// counts are on the row so the list it came from is never hidden, and where
// the terminal cannot carry them side by side they stack rather than one
// being dropped (invariant 4).
func (s *Select) queryRows(width int) []string {
	if !s.Filtering {
		return nil
	}
	inner := Card{}.Inner(width)
	typed := sty.info.Render(queryPrompt) + sty.queryText.Render(s.Query+s.cursorCell())
	if s.Query == "" && s.QueryHint != "" {
		// A row that has just been opened by a key says what the key was for.
		// It goes as soon as anything is typed, because from then on the row
		// is showing what it is doing.
		typed += sty.dim.Render(" " + s.QueryHint)
	}
	if s.Total <= 0 {
		return []string{Clip(typed, inner)}
	}
	count := sty.dim.Render(fmt.Sprintf("%d of %d match", s.selectable(), s.Total))
	if pad := inner - lipgloss.Width(typed) - lipgloss.Width(count); pad >= 2 {
		return []string{typed + strings.Repeat(" ", pad) + count}
	}
	return []string{Clip(typed, inner), Clip(count, inner)}
}

// SetVirtualCursor says whether the card paints its own cursor on the filter
// row, the way bubbles' own text inputs take the same decision. It is on
// until a host says otherwise, because a host that has said nothing is not
// placing the terminal's cursor and a filter row with no cursor at all says
// nothing about where the next character will go.
func (s *Select) SetVirtualCursor(v bool) { s.hostCursor = !v }

// cursorCell is what the filter row draws where the cursor stands: the block
// when the card paints it, and the space the terminal's own cursor sits on
// when the host places it. The cell is spent either way, so the row is the
// same width under both.
func (s *Select) cursorCell() string {
	if s.hostCursor {
		return " "
	}
	return queryCursor
}

// Cursor is where the terminal's cursor belongs on the filter row, in the
// card's own cells — the host adds the corner it drew the card into. It is
// nil for a card with no filter row open and for one still painting its own,
// which is the nil bubbles' text inputs return and means the same thing: this
// block is not asking for the terminal's cursor.
//
// A query too long for the row is one the row clipped, and a cursor past the
// clip would stand on a character that is not there, so it stops at the last
// cell the row drew.
func (s *Select) Cursor(width int) *tea.Cursor {
	if !s.Filtering || !s.hostCursor {
		return nil
	}
	inner := Card{}.Inner(width)
	x := max(min(lipgloss.Width(queryPrompt+s.Query), inner-1), 0)
	if width < minCardWidth {
		// Below the frame the rows are drawn bare, so the filter row is the
		// card's first row and starts at its left edge.
		return tea.NewCursor(x, 0)
	}
	// Inside the frame the row is preceded by the border and its padding
	// column, and the top border is a row of its own.
	return tea.NewCursor(x+cardFrameWidth/2, 1)
}

// chips is the count on the title rail: how big the catalog is, and — when
// the card could not show all of it — how much of it is on screen. A caller
// that set its own chips keeps them, and a list that fits with no filter open
// spends no rail saying that nothing was hidden.
func (s *Select) chips(shown int) []string {
	if len(s.Chips) > 0 {
		return s.Chips
	}
	matched := s.selectable()
	if !s.Filtering && shown >= matched {
		return nil
	}
	total := s.Total
	if total <= 0 {
		total = matched
	}
	chip := fmt.Sprintf("%d available", total)
	if shown < matched {
		chip += fmt.Sprintf(" · %d showing", shown)
	}
	return []string{chip}
}

// optionGrid is the column grid the option rows share: the width of the
// numbering column and of the label column the descriptions start after. It
// is measured over the whole list rather than over the window, so the
// description column does not shift under the reader as the window slides.
type optionGrid struct{ num, label int }

// grid measures the columns. A list where nothing has a description or a meta
// field spends no columns on either, so a plain menu renders exactly as wide
// as its longest row; and a label wider than half the card takes the row,
// with its description following one space behind rather than pushed off the
// edge.
func (s *Select) grid(numbered, inner int) optionGrid {
	var g optionGrid
	if numbered > 0 {
		g.num = numbered
	}
	continued, detailed := false, false
	for _, opt := range s.Options {
		if opt.passive() {
			continue
		}
		if opt.Desc != "" || opt.Meta != "" || opt.Value != "" {
			continued = true
		}
		if len(opt.Detail) > 0 {
			detailed = true
		}
	}
	// A list whose rows carry their own detail spends no column aligning it.
	// The ` · ` is what tells the label from what follows it, and a column
	// would set every row's mutation mark at a different distance from the
	// words it is about — which is the one thing the reader is comparing
	// down the list.
	if !continued || s.FocusDesc || detailed {
		return g
	}
	for _, opt := range s.Options {
		if opt.passive() {
			continue
		}
		g.label = max(g.label, lipgloss.Width(opt.labelText()))
	}
	g.label = min(g.label, max(inner/2, 8))
	return g
}

// ownNumberWidth is the numbering column a list whose rows are called
// something other than their position needs: the widest of those numbers and
// the full stop after it. Zero where no row carries one.
func (s *Select) ownNumberWidth() int {
	widest := 0
	for _, opt := range s.Options {
		if opt.Number > 0 {
			widest = max(widest, len(strconv.Itoa(opt.Number))+1)
		}
	}
	return widest
}

// passive reports a row no key can land on: a group rail, or the fold marker
// that counts what the list is not showing. Neither is an option, so neither
// is numbered and the pointer steps over both.
func (opt SelectOption) passive() bool { return opt.Header || opt.Fold > 0 }

// labelText is what the row says before its description: the option, behind
// the ⊘ that marks it unavailable. The glyph, not the dimming, is what says
// unavailable — colour never carries meaning alone (invariant 1).
//
// It is the option's rather than the card's, because the checkbox list draws
// the same row from the same field and a row that said ⊘ on one list and
// nothing on the other would be two readings of one flag.
func (opt SelectOption) labelText() string {
	if opt.Dim {
		return "⊘ " + opt.Label
	}
	return opt.Label
}

// UnavailableNotice is what a surface says when a row that cannot be taken is
// taken anyway. The reason is the one already on the row, restated rather
// than re-derived, so the answer to "why not" is the same words in both
// places.
//
// The single-select hands the take to its host and this is the host's to
// state, which is why it is exported; the checkbox list ticks its own boxes,
// so it states it itself.
func (opt SelectOption) UnavailableNotice() string {
	reason := opt.Meta
	if reason == "" {
		reason = opt.Desc
	}
	if reason == "" {
		return opt.Label + " cannot be taken here"
	}
	return opt.Label + " cannot be taken here — " + reason
}

// recommendedWord is the recommendation as a word rather than a position.
const recommendedWord = "recommended"

// metaText is the row's right-aligned field with the recommendation in front
// of it: the recommendation is a fact about the option and the meta is a
// note on it, so the fact leads.
func (opt SelectOption) metaText() string {
	if !opt.Recommended {
		return opt.Meta
	}
	if opt.Meta == "" {
		return recommendedWord
	}
	return recommendedWord + " · " + opt.Meta
}

// gridAt is the grid a card of this width lays its options on, and the width
// inside its frame.
func (s *Select) gridAt(width int, numbered bool) (optionGrid, int) {
	inner := width - cardFrameWidth
	numWidth := 0
	if numbered {
		numWidth = len(strconv.Itoa(s.selectable())) + 1
	}
	// A list whose rows are called something other than their position keeps
	// the column and fills it from the rows, so the figures line up whether
	// the card offers a jump or not.
	if own := s.ownNumberWidth(); own > numWidth {
		numWidth = own
	}
	return s.grid(numWidth, inner), inner
}

// optionRows renders Options[lo:hi] with the ❯ pointer on the focused row.
// Numbering counts from the start of the list rather than from the window,
// because the number keys address the list and not what happens to be on
// screen.
func (s *Select) optionRows(width int, numbered bool, lo, hi int) []string {
	g, inner := s.gridAt(width, numbered)
	var rows []string
	n := 0
	for i, opt := range s.Options {
		if opt.Fold > 0 {
			if i >= lo && i < hi {
				rows = append(rows, listOverflowRow("↓", opt.Fold, "", inner))
			}
			continue
		}
		if opt.Header {
			if i >= lo && i < hi {
				// A group rail is info and bold, the way `decision/Select` draws it
				// (`c-info b`) and the way the palette and the config screen both show
				// it. It read dim until the config screen wanted the
				// SESSION / WORKSPACE rails and found the rails it already had painted as
				// chrome.
				rows = append(rows, sty.headline.Render(Clip(opt.Label, inner)))
			}
			continue
		}
		n++
		if i < lo || i >= hi {
			continue
		}
		rows = append(rows, strings.Split(s.optionRow(opt, n, i == s.Focus && !s.idle, g, inner), "\n")...)
		if s.FocusDesc && i == s.Focus && opt.Desc != "" {
			rows = append(rows, sty.dim.Render(Clip("    "+opt.Desc, inner)))
		}
	}
	return rows
}

// minDescWidth is the narrowest a description column is worth drawing. Below
// it the description is dropped whole rather than clipped to an ellipsis and
// two letters — a row that says nothing reads better than one that says
// almost nothing.
const minDescWidth = 8

// minValueWidth is the narrowest a value is worth drawing. It is lower than
// minDescWidth because a value is the row's answer rather than a note about
// it: `25` clipped to nothing tells the reader the setting is unset, which is
// a different and wrong thing.
const minValueWidth = 3

// descGap is the space between a continuation and what precedes it: two
// columns after the label, where the description is a field of its own, and
// one after a value, where it qualifies the value it follows —
// `normal — reads fold, mutations never do` reads as one clause and is one.
func descGap(value string) string {
	if value == "" {
		return "  "
	}
	return " "
}

// optionRow lays one option across the card: the pointer, the number
// right-aligned in its column, the label, the row's own value beside it, the
// description dim after that, and the meta field right-aligned at the end
// . What a narrow terminal cannot carry it gives up from the least
// load-bearing end: the description goes first, then the value is clipped,
// and the meta field — a whole clause naming why a row is what it is — is the
// last thing standing beside the label, which is the row and never goes.
func (s *Select) optionRow(opt SelectOption, n int, focused bool, g optionGrid, inner int) string {
	// The row is laid out inside the pointer's column rather than after it,
	// so the fields sit where they sit whether the cursor is on the row or
	// not, and the pointer stays outside whatever the row is painted with.
	room := max(inner-GridPointerWidth, 0)
	number := ""
	if g.num > 0 {
		if opt.Number > 0 {
			n = opt.Number
		}
		number = PadLeft(strconv.Itoa(n)+".", g.num) + " "
	}
	label := opt.labelText()
	left := number + PadRight(label, g.label)

	if d, m, ok := s.stackText(opt, lipgloss.Width(left), g, inner); ok {
		return s.stackedRow(opt, number, label, d, m, focused, g, inner)
	}

	meta, value, desc := "", "", ""
	metaWanted := opt.metaText()
	avail := room - lipgloss.Width(left)
	if metaWanted != "" && avail >= lipgloss.Width(metaWanted)+2 {
		meta = metaWanted
		avail -= lipgloss.Width(meta) + 2
	}
	if opt.Value != "" && avail >= minValueWidth+2 {
		value = Clip(opt.Value, avail-2)
		avail -= lipgloss.Width(value) + 2
	}
	// The detail takes the description's room and its place: a row that
	// carries both is a row that says the same thing twice, and the detail
	// is the one whose tones the reader is scanning for.
	detail := ""
	if len(opt.Detail) > 0 && avail >= minDescWidth {
		detail = Clip(opt.detailText(), avail-lipgloss.Width(detailSep))
		avail -= lipgloss.Width(detail) + lipgloss.Width(detailSep)
	}
	gap := descGap(value)
	if detail == "" && !s.FocusDesc && opt.Desc != "" && avail >= minDescWidth {
		desc = Clip(opt.Desc, avail-len(gap))
	}

	// The focused row is painted whole: it is already bold, so a matched run
	// has no emphasis left to spend on it, and the pointer and the background
	// are what say which row this is.
	if focused {
		row := left
		if value != "" {
			row += "  " + value
		}
		if detail != "" {
			row += detailSep + detail
		}
		if desc != "" {
			row += gap + desc
		}
		if meta != "" {
			row = PadRight(row, room-lipgloss.Width(meta)) + meta
		}
		return LitOption(row, inner)
	}

	// An unlit row is Body and its number is Dim. It used to be neither:
	// both went out unpainted, which is the terminal's own foreground —
	// a colour the palette never issued, that differs between two terminals
	// side by side, and that reads brighter than the lit row's own text on
	// half of them (docs/interface/principles.md#one-grid). Numbering is
	// chrome the eye counts down and the label is the row, so they take the
	// two tones that say exactly that.
	body, num, sep := emphasizeMatch(label, s.Query, sty.body), sty.dim, ""
	if opt.Dim {
		// A row that cannot be acted on is not a row the query is hunting
		// for, and the dimming is one run: emphasis inside it would break the
		// run and say the wrong thing twice. Its detail goes out in that run
		// too — the row's own tones would be saying that a restore is on
		// offer where the row exists to say it is not.
		body, num = sty.dimmer.Render(label), sty.dimmer
		desc, meta = sty.dimmer.Render(desc), sty.dimmer.Render(meta)
		value = sty.dimmer.Render(value)
		if detail != "" {
			sep, detail = sty.dimmer.Render(detailSep), sty.dimmer.Render(detail)
		}
	} else {
		if detail != "" {
			sep, detail = sty.dim.Render(detailSep), opt.detailPainted(lipgloss.Width(detail))
		}
		desc = sty.dim.Render(desc)
		if value != "" {
			value = opt.valueTone.style().Render(value)
		}
		if meta != "" {
			meta = opt.metaTone.style().Render(meta)
		}
	}
	// An unnumbered list buys no escapes for the column it does not have: a
	// style renders a pair of them around an empty string, and a row is
	// measured by what it paints rather than by how often it changed pen.
	row := PointerColumn()
	if number != "" {
		row += num.Render(number)
	}
	row += PadRight(body, g.label)
	if lipgloss.Width(value) > 0 {
		row += "  " + value
	}
	if sep != "" {
		row += sep + detail
	}
	if lipgloss.Width(desc) > 0 {
		row += gap + desc
	}
	if lipgloss.Width(meta) > 0 {
		row = PadRight(row, inner-lipgloss.Width(meta)) + meta
	}
	return Clip(row, inner)
}

// emphasizeMatch bolds the run of the label the query names. Bold and
// never a tint: exactly three background tints exist inside a screen and each
// already means one thing, and bold is the emphasis that survives mono.
//
// The match rule stays with the caller, so this only shows where a query the
// caller already accepted lands inside a row. A query that is not a literal
// run of the label — a subsequence match, a match on a field the row does not
// show — emphasizes nothing rather than guessing.
// It paints through the row's own base style rather than around it: a bold
// run rendered inside a coloured one ends in a reset, and everything after
// the match would go out in the terminal's foreground instead of the label's.
func emphasizeMatch(label, query string, base lipgloss.Style) string {
	if query == "" {
		return base.Render(label)
	}
	lower, lq := strings.ToLower(label), strings.ToLower(query)
	if len(lower) != len(label) || len(lq) != len(query) {
		// Lowering moved the bytes, so an offset into it is not an offset
		// into the label. Rare, and not worth emphasizing the wrong run.
		return base.Render(label)
	}
	i := strings.Index(lower, lq)
	if i < 0 {
		return base.Render(label)
	}
	// An empty head or tail is left out rather than rendered: a style around
	// nothing is still a pair of escapes, and a row is measured by what it
	// paints, not by how many times it changed pen.
	paint := func(s string) string {
		if s == "" {
			return ""
		}
		return base.Render(s)
	}
	return paint(label[:i]) + base.Bold(true).Render(label[i:i+len(query)]) +
		paint(label[i+len(query):])
}

// ListBudget is how many rows View gives the option list at this width,
// after the rows it pins — the query line and a key hint that may wrap. A
// caller that lays its own rows out to fit the card asks here rather than
// counting the pinned rows itself. 0 means unbounded.
func (s *Select) ListBudget(width int) int {
	head := append(leadRows(s.Lead, width), s.queryRows(width)...)
	tail := append(s.warningRows(width), hintRows(s.hintSegments(width), width)...)
	return s.bodyBudget(len(head) + len(tail))
}

// bodyBudget is how many rows the option list may spend on a card of this
// height: the total less its frame and less everything pinned above and below
// the list. It returns 0 — unbounded — for a card with no height bound, which
// is what a test or a surface that sizes itself gets.
func (s *Select) bodyBudget(pinned int) int {
	return bodyBudget(s.MaxLines, pinned)
}

// visibleRows renders the option list windowed to a body budget, with the
// overflow markers the window makes necessary, and reports how many options
// ended up on screen. A card that wraps a Select renders the list itself —
// NoteSelect puts a note field under it — and goes through here too, so
// the pointer is never clipped off the bottom.
func (s *Select) visibleRows(width, budget int, numbered bool) ([]string, int) {
	rows, shown, _ := s.visibleRowsFocus(width, budget, numbered)
	return rows, shown
}

// visibleRowsFocus is visibleRows and where in what it returned the focused
// option's last row landed, for a host that draws something under that row
// rather than over the list: the config screen opens its picker there.
// It is -1 when the window does not hold the focus, which is what a filter
// that matched nothing leaves behind.
func (s *Select) visibleRowsFocus(width, budget int, numbered bool) ([]string, int, int) {
	s.normalizeFocus()
	if s.Filtering && s.selectable() == 0 {
		return s.noMatchRows(width), 0, -1
	}
	s.laidWidth, s.laidNumbered = width, numbered
	l := s.pointer()
	lo, hi := l.Range(budget)
	rows := s.optionRows(width, numbered, lo, hi)
	focusAt := -1
	if s.Focus >= lo && s.Focus < hi {
		focusAt = l.rowsIn(lo, s.Focus+1) - 1
	}
	if lo > 0 {
		rows = append([]string{listOverflowRow("↑", l.countIn(0, lo), "", width-cardFrameWidth)}, rows...)
		if focusAt >= 0 {
			focusAt++
		}
	}
	if hi < len(s.Options) {
		rows = append(rows, listOverflowRow("↓", l.countIn(hi, len(s.Options)), "", width-cardFrameWidth))
	}
	return rows, l.countIn(lo, hi), focusAt
}

// noMatchRows is what a filter that matched nothing renders: a row, not
// an empty pane. The card keeps its frame, the query row above keeps both
// counts, the key that clears the filter stays on the key row, and a line
// names the nearest thing that does exist — which the caller supplies,
// because the caller is what matched.
func (s *Select) noMatchRows(width int) []string {
	inner := Card{}.Inner(width)
	rows := []string{sty.dim.Render(Clip("  "+fmt.Sprintf("no match for %q", s.Query), inner))}
	if s.Closest != "" {
		rows = append(rows, sty.dim.Render(Clip("  closest is "+s.Closest, inner)))
	}
	return rows
}

// normalizeFocus keeps the pointer on a row that can be chosen: a list that
// opens on a header — or on nothing, after a filter shortened it — moves the
// focus to the nearest option instead.
func (s *Select) normalizeFocus() {
	l := s.pointer()
	l.normalize()
	s.Focus = l.Focus
}

// FirstSelectable is the index of the first row a key can land on. A filtered
// list puts its pointer here after every keystroke, because the rows
// under it are not the rows that were there a moment ago.
func (s *Select) FirstSelectable() int { return s.pointer().first() }

// selectable counts the rows a key can land on, which is every row until a
// list carries headers.
func (s *Select) selectable() int { return s.pointer().count() }

// selectableIndex maps a 1-based position among the selectable rows — what
// the number keys and the "1." prefixes count — to its index in Options.
func (s *Select) selectableIndex(n int) int { return s.pointer().Index(n) }

// digitIndex maps a number key to a 1-based position among n rows, or -1. The
// digits are the register's Select.Jump, read by position the way a pair is
// read by half, so the key list names the keys this answers.
func digitIndex(key string, n int) int {
	if pos := keys.Nth(key, keys.Select.Jump) + 1; pos > 0 && pos <= n {
		return pos
	}
	return -1
}

// boundRows clips a row list to a card's MaxLines budget (frame included),
// replacing the last visible row with an … marker when rows were dropped.
func boundRows(rows []string, maxLines int) []string {
	if maxLines <= 0 {
		return rows
	}
	budget := max(maxLines-2, 1)
	if len(rows) <= budget {
		return rows
	}
	keep := max(budget-1, 1)
	return append(rows[:keep:keep], sty.dim.Render("…"))
}

// stackText is what an option says when its row is below CardFloor and
// cannot hold its description and its meta field on one line: the
// description wrapped in the column it would have had, and the meta field
// wrapped in the same column under it. ok is false for a row that fits, a
// card at or above the floor, and a row with no column worth wrapping in; the
// row is then laid out as ever.
//
// A row that carries a value is not stacked: that is a field the row reads
// across, and moving it under the label would put it in the description's
// place. A detail takes the description's place and is wrapped in its column,
// in one tone: the row reads its words before its colours.
func (s *Select) stackText(opt SelectOption, leftW int, g optionGrid, inner int) (desc, meta []string, ok bool) {
	if !s.Stack || s.FocusDesc || opt.passive() || opt.Value != "" {
		return nil, nil, false
	}
	if inner+cardFrameWidth >= CardFloor {
		return nil, nil, false
	}
	room := max(inner-GridPointerWidth, 0)
	said := opt.Desc
	if len(opt.Detail) > 0 {
		said = opt.detailText()
	}
	descW, metaW := lipgloss.Width(said), lipgloss.Width(opt.metaText())
	if descW+metaW == 0 {
		return nil, nil, false
	}
	need := leftW
	if descW > 0 {
		need += 2 + descW
	}
	if metaW > 0 {
		need += 2 + metaW
	}
	wrapW := room - (leftW + 2)
	if need <= room || wrapW < minDescWidth {
		return nil, nil, false
	}
	if len(opt.Detail) > 0 {
		// A detail is read after the label it belongs to, so it hangs under
		// the label's first word on the full width the card has, and the meta
		// field closes its last line. The first row is the label alone.
		hang := room
		if g.num > 0 {
			hang -= g.num + 1
		}
		if hang < minDescWidth {
			return nil, nil, false
		}
		text := said
		if m := opt.metaText(); m != "" {
			text += detailSep + m
		}
		return append([]string{""}, strings.Split(lipgloss.Wrap(text, hang, ""), "\n")...), nil, true
	}
	wrap := func(text string) []string {
		if text == "" {
			return nil
		}
		return strings.Split(lipgloss.Wrap(text, wrapW, ""), "\n")
	}
	return wrap(said), wrap(opt.metaText()), true
}

// stackedRow lays an option out over several rows: the label and the first
// of its description on the first, the rest of the description and then the
// meta field in the description's column under it. A focused row is lit on
// every one of its rows, so the reader sees it is one answer.
func (s *Select) stackedRow(opt SelectOption, number, label string, desc, meta []string, focused bool, g optionGrid, inner int) string {
	left := number + PadRight(label, g.label)
	pad := strings.Repeat(" ", lipgloss.Width(left)+2)
	if len(opt.Detail) > 0 {
		pad = strings.Repeat(" ", lipgloss.Width(number))
	}
	room := max(inner-GridPointerWidth, 0)
	type line struct {
		text string
		meta bool
	}
	var lines []line
	for _, d := range desc {
		lines = append(lines, line{text: d})
	}
	for _, m := range meta {
		lines = append(lines, line{text: m, meta: true})
	}
	rows := make([]string, 0, max(len(lines), 1))
	for i := 0; i == 0 || i < len(lines); i++ {
		tail, isMeta := "", false
		if i < len(lines) {
			tail, isMeta = lines[i].text, lines[i].meta
		}
		if focused {
			head := pad
			if i == 0 {
				head = left + "  "
			}
			if i == 0 {
				rows = append(rows, LitOption(head+tail, inner))
			} else {
				rows = append(rows, PointerColumn()+sty.focusRow.Render(PadRight(Clip(head+tail, room), room)))
			}
			continue
		}
		body, num, tone := emphasizeMatch(label, s.Query, sty.body), sty.dim, sty.dim
		if isMeta {
			tone = opt.metaTone.style()
		}
		if opt.Dim {
			body, num, tone = sty.dimmer.Render(label), sty.dimmer, sty.dimmer
		}
		row := PointerColumn()
		if i == 0 {
			if number != "" {
				row += num.Render(number)
			}
			row += PadRight(body, g.label) + "  "
		} else {
			row += pad
		}
		rows = append(rows, Clip(row+tone.Render(tail), inner))
	}
	return strings.Join(rows, "\n")
}
