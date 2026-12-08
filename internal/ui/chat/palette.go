package chat

// The command palette (docs/interface/surfaces.md#the-palette). Its chord opens
// one prompt over everything the session can reach — the commands in the
// command registry, the saved chats, and the files this session touched or
// the checkout changed most recently — filtered as you type.
//
// It complements the inline `/` menu rather than replacing it: `/` completes
// a command you are already typing, the chord finds one you are looking for.
// Both keep a command that needs an idle turn, dimmed behind ⊘ with the
// reason right-aligned on its row, because "why is /compact missing" is a
// worse question to be left with than "why is it grey" — and a menu that
// answers the first by saying nothing sends the reader hunting through
// /help for a command that is two keystrokes away
// (docs/interface/principles.md#fold-never-hide).
//
// The surface is statePick with a query on it, not a fourth list
// implementation: the same components.Select card, the same open/leave
// accounting, the same bottom-panel height. What the palette adds is the
// query line, the group rails, and a dispatch that runs the entry rather than
// applying an index — a command from the palette goes through runCommand, so
// an idle-only command answers with the same notice it would from the input.

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/rfizzle/shhh/internal/project"
	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/rfizzle/shhh/internal/ui/keys"
)

// paletteFileLimit bounds each half of the FILES group: the paths this
// session changed, and the checkout's most recently modified files.
const paletteFileLimit = 30

// paletteGroup is one of the things the palette searches, in the order they
// render. The rail's screens come first: with nothing typed they are what a
// reader without a pointer has no other door to, and each is one row
// (paletteacts.go).
type paletteGroup int

const (
	paletteScreens paletteGroup = iota
	paletteCommands
	paletteSessions
	paletteFiles
	// paletteRelated is not a kind of entry but a rank: whatever a query
	// found by what it does rather than by its name, gathered under every
	// group that matched a name.
	paletteRelated
)

// label is the group's rail, which is also the row it renders as.
func (g paletteGroup) label() string {
	switch g {
	case paletteScreens:
		return "SCREENS"
	case paletteRelated:
		return "RELATED"
	case paletteSessions:
		return "SESSIONS"
	case paletteFiles:
		return "FILES"
	}
	return "COMMANDS"
}

// paletteEntry is one candidate, or — with header set — one of the rails
// between them. text is what enter dispatches and tab writes into the input;
// match holds every string the query is tested against, so an alias finds its
// command and a file is found by its base name as well as by its path.
type paletteEntry struct {
	group  paletteGroup
	header bool
	text   string
	label  string
	desc   string
	match  []string
	// also is what the entry is found by besides its names: what it does,
	// and the few other words its command's row keeps for a job its name
	// does not say. A match here ranks under every match on a name, so a
	// query that names something still finds it first.
	also []string
	// act is the draft binding the entry presses, and door the rail block
	// whose door it opens; each is nil or empty on every other entry.
	act  *keys.Binding
	door string
	// phrase marks names that are several words, matched word by word and
	// never as a subsequence: across a phrase a subsequence finds nearly
	// any query of four letters (`cost` is in "close the pointed row").
	phrase bool
	// space asks for a trailing space when tab writes the entry, because
	// something else follows it: a command's argument, a path in a sentence.
	space bool
	// meta is the short field right-aligned at the end of the row: a
	// command's key binding, and nothing that needs a sentence.
	meta string
	// dim is why the entry cannot be acted on right now — the registry's
	// idleOnly reason while the agent works. Empty means it can.
	dim string
	// fold marks the marker row that counts the matches this card had no room
	// for, and holds that count. It is not an entry: nothing dispatches it.
	fold int
	// rank is how well the query matched: 0 an exact command name, 1 a
	// prefix, 2 a subsequence, 3 a description or a synonym.
	rank int
	// core is the command's tier, and more marks the one row that opens the
	// advanced tier: it holds the count of commands it stands for in fold-like
	// fashion, and enter on it opens them instead of running anything.
	core bool
	more int
}

// paletteHint is the palette's key row, in reading order. Every spelling on
// it is the declaration the handler answers to, so a keymap file that moves
// one moves both — and the brackets are the notation every other surface
// writes a live key in
// (docs/interface/principles.md#a-key-is-inert-until-its-surface-holds-the-keyboard).
// The words are the palette's own: `tab` here writes the entry into the
// input, which is completing it, and "run" says what enter does rather than
// what a list does. Esc is not on it: the card adds it in paletteWayOut's
// words, which is where every selector's way out is worded.
//
// It is a function and not a package var for the reason planHint is: a keymap
// file is read after this package is initialised and before anything draws.
func paletteHint() []components.KeyOffer {
	return []components.KeyOffer{
		components.OfferAs(keys.Select.Palette.Run, "run"),
		components.OfferAs(keys.Select.Palette.Write, "complete"),
		{Key: keys.BracketPair(keys.Select.Palette.Prev, keys.Select.Palette.Next), Label: "move"},
		components.OfferAs(keys.Select.Palette.Assign, "key"),
	}
}

// paletteWayOut is what esc leaves on the palette. Nothing was chosen and the
// palette holds nothing a reader would lose, so it says only that the card
// goes away (docs/interface/principles.md#esc-is-always-the-safe-answer).
const paletteWayOut = components.EscBack

// paletteState is the open palette: what has been typed, every candidate
// gathered when it opened, and the rows currently showing — one per option in
// the picker, headers included, so a chosen row is an index into it.
type paletteState struct {
	query string
	all   []paletteEntry
	rows  []paletteEntry
	// opened is the advanced tier shown beside the core one. A query shows
	// every command whichever tier it is in, so this is only the empty query's.
	opened bool
	// assign is a key of the person's own being given to the selected row,
	// or nil (paletteassign.go).
	assign *paletteAssign
}

// openPalette gathers the candidates and shows the palette over the frame.
// The dynamic halves — saved chats, recent files — are read here and not per
// keystroke.
func (m Model) openPalette() (tea.Model, tea.Cmd) {
	m.palette = &paletteState{all: m.paletteCandidates()}
	m.picker.card = &components.Select{
		// The chord is the title: the card is the answer to a key that was
		// pressed, and naming the key is what tells the reader which of the two
		// doors into this list they came through. "Palette" only named the
		// thing they were already looking at
		// (docs/interface/principles.md#a-key-is-inert-until-its-surface-holds-the-keyboard).
		Title:      keys.Shown(keys.Draft.Palette),
		Unnumbered: true,
		// The palette is the filter row always open: the query line
		// it used to draw for itself is the card's own now, so the two cannot
		// disagree about what a query line looks like. It keeps its own chip,
		// which counts matches rather than a catalog.
		Filtering:   true,
		HintKeys:    paletteHint(),
		CancelLabel: paletteWayOut,
	}
	// The panel places the terminal's own cursor on the query row, so the
	// card stops painting one (docs/interface/surfaces.md#selectors).
	m.picker.card.SetVirtualCursor(false)
	m.picker.apply = nil
	m.refreshPalette()
	m.enterSurface(statePick)
	m.syncViewport()
	return m, nil
}

// closePalette hands the screen back to whatever the turn became while the
// palette had it.
func (m *Model) closePalette() {
	m.palette = nil
	m.picker.card = nil
	m.picker.apply = nil
	m.leaveSurface()
}

// updatePalette routes keys while the palette is showing. Everything that is
// not movement, dispatch or dismissal is text: a digit is a digit and j is a
// j, which is why the card is unnumbered.
func (m Model) updatePalette(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.palette.assign != nil {
		return m.updateAssign(msg)
	}
	switch pressed := msg.String(); {
	case keys.Is(pressed, keys.Select.Palette.Assign):
		if row, ok := m.paletteFocus(); ok && row.more == 0 {
			return m.startAssign(row)
		}
		return m, nil

	case keys.Is(pressed, keys.Select.Cancel) && m.picker.card.Query == "":
		// esc backs out one level: a query typed into the palette is
		// cleared by the card below, and the press that finds it empty
		// closes the palette.
		m.closePalette()
		m.syncViewport()
		return m, nil

	case keys.Is(pressed, keys.Select.Palette.Prev):
		m.picker.card.Update(tea.KeyPressMsg{Code: tea.KeyUp})
		return m, nil

	case keys.Is(pressed, keys.Select.Palette.Next):
		m.picker.card.Update(tea.KeyPressMsg{Code: tea.KeyDown})
		return m, nil

	case keys.Is(pressed, keys.Select.Palette.Run, keys.Select.Palette.Write):
		row, ok := m.paletteFocus()
		if !ok {
			return m, nil
		}
		if row.more > 0 {
			// The row that opens the rest opens it in place: the palette stays.
			m.palette.opened = true
			m.refreshPalette()
			return m, nil
		}
		m.closePalette()
		// An act has nothing to write: both keys press its chord.
		if row.act != nil {
			return m.runAct(*row.act)
		}
		// A file has nothing to run: both keys put its path in the draft,
		// which is the only thing a path means to a prompt.
		if keys.Is(pressed, keys.Select.Palette.Write) || row.group == paletteFiles {
			m.paletteInsert(row)
			m.syncViewport()
			return m, nil
		}
		return m.dispatchPalette(row)

	}

	// Everything else belongs to the card's query line — backspace, esc
	// and every key that types. The palette stopped keeping its own copy of
	// that when the filter row landed; it keeps the match rule, which
	// is the half the component never had.
	m.picker.card.Update(msg)
	if m.picker.card.QueryChanged() {
		m.palette.query = m.picker.card.Query
		m.refreshPalette()
	}
	return m, nil
}

// refreshPalette rebuilds the card from the query: the matches, the rows that
// fit, the count on the title rail, and the pointer back on the first row a
// key can land on.
func (m *Model) refreshPalette() {
	p := m.palette
	matches := paletteMatches(p.all, p.query)
	shown := matches
	if p.query == "" && !p.opened {
		shown = paletteCore(matches)
	}
	shares := paletteShares
	if strings.TrimSpace(p.query) == "" {
		shares = paletteEmptyShares
	}
	m.picker.card.Query = p.query
	m.picker.card.MaxLines = m.maxConfirmPanelHeight()
	p.rows = paletteRowsBy(shown, m.paletteRowBudget(), shares)

	opts := make([]components.SelectOption, len(p.rows))
	for i, r := range p.rows {
		opts[i] = components.SelectOption{
			Label:  r.label,
			Desc:   r.desc,
			Meta:   r.meta,
			Header: r.header,
			Fold:   r.fold,
			Dim:    r.dim != "",
		}
	}
	m.picker.card.Options = opts
	m.picker.card.Chips = []string{paletteCount(len(matches), len(p.all))}
	m.picker.card.Focus = m.picker.card.FirstSelectable()
}

// paletteRowBudget is how many result rows fit the bottom panel: everything
// the card spends before them — its frame, the query line and the hint run,
// which wraps on a narrow terminal — comes off the top, as the card itself
// counts it. Descriptions ride their own rows' right-hand columns on every
// row, so the focused row no longer buys one of its own.
func (m Model) paletteRowBudget() int {
	if n := m.picker.card.ListBudget(m.contentWidth()); n > 0 {
		return n
	}
	return max(m.maxConfirmPanelHeight()-4, 1)
}

// paletteCount is the title rail's chip. It counts the matches against the
// whole reach rather than the rows showing, because the rail is where you look
// to find out that there is more — and the denominator is what says whether
// the query narrowed anything at all
// (docs/interface/surfaces.md#the-palette).
func paletteCount(matched, all int) string {
	if matched == 0 {
		return "no matches"
	}
	if matched >= all {
		// Nothing typed, or a query that kept everything: a fraction against
		// itself is arithmetic the reader has to do to learn that nothing was
		// filtered out.
		return fmt.Sprintf("%d matches", all)
	}
	return fmt.Sprintf("%d of %d matches", matched, all)
}

// paletteFocus is the entry under the pointer, or false when the pointer is
// on nothing — an empty list, or a query that matched nothing.
func (m Model) paletteFocus() (paletteEntry, bool) {
	idx := m.picker.card.Focus
	if idx < 0 || idx >= len(m.palette.rows) {
		return paletteEntry{}, false
	}
	if row := m.palette.rows[idx]; row.header || row.fold > 0 {
		return paletteEntry{}, false
	}
	return m.palette.rows[idx], true
}

// dispatchPalette runs the chosen entry. A command goes through the same
// dispatch the input uses, so an idle-only command answers with the notice
// that names what it would disturb rather than being refused here.
func (m Model) dispatchPalette(row paletteEntry) (tea.Model, tea.Cmd) {
	if row.door != "" {
		return m.openDoorFromPalette(row.door)
	}
	name := commandName(row.text)
	if name == "" {
		m.paletteInsert(row)
		m.syncViewport()
		return m, nil
	}
	m.recordInput(row.text)
	return m.runCommand(row.text, name)
}

// paletteInsert writes the entry into the draft rather than running it (tab,
// and enter on a file). It appends: the palette is opened over whatever was
// being typed, and a path picked mid-sentence belongs at the end of that
// sentence, not instead of it.
func (m *Model) paletteInsert(row paletteEntry) {
	val := m.input.Value()
	if val != "" && !strings.HasSuffix(val, " ") {
		val += " "
	}
	val += row.text
	if row.space {
		val += " "
	}
	m.input.SetValue(val)
	m.input.SetCursorColumn(len([]rune(val)))
	m.syncCompletions()
}

// --- candidates ------------------------------------------------------------

// paletteCandidates is everything the palette can offer, in group order.
func (m Model) paletteCandidates() []paletteEntry {
	out := m.paletteScreenEntries()
	out = append(out, m.paletteCommandEntries()...)
	out = append(out, m.paletteActEntries()...)
	out = append(out, m.paletteSessionEntries()...)
	return append(out, m.paletteFileEntries()...)
}

// paletteCommandEntries is the command registry: the commands this session
// has wired, with their descriptions and their key bindings. A command that
// needs an idle turn is dimmed with its reason rather than dropped.
func (m Model) paletteCommandEntries() []paletteEntry {
	working := m.working()
	screens := m.paletteScreenCommands()
	var rows []slashCommand
	for _, c := range slashCommands() {
		if c.enabled != nil && !c.enabled(&m) {
			continue
		}
		if screens[c.name] {
			// Its screen's row is this command's row: a screen is listed once.
			continue
		}
		rows = append(rows, c)
	}
	rows = coreFirst(rows)

	out := make([]paletteEntry, 0, len(rows))
	for _, c := range rows {
		e := paletteEntry{
			group: paletteCommands,
			text:  c.name,
			label: c.name,
			// The key binding is the row's meta field, right-aligned by the
			// card. It used to be padded into the label here,
			// which made a second column the component knew nothing about and
			// could not keep aligned once a filter shortened the list.
			meta:  c.chord(),
			desc:  c.desc,
			match: append([]string{strings.TrimPrefix(c.name, "/")}, trimSlashes(c.aliases)...),
			also:  append([]string{c.desc}, c.synonyms...),
			space: c.args != "",
			core:  c.core,
		}
		if own, ok := ownChord(c.name); ok {
			// A chord of the person's own is the row's key: it is the one
			// that reaches the command, and they gave it.
			e.meta = own.Chord
		}
		if working && c.idleOnly != "" {
			// An unavailable command's shortcut is not an offer, so the meta
			// field states why it is unavailable instead of what would have
			// run it (invariant 5). The command's own description stays: a row
			// that swapped what the command does for why it is grey would make
			// the reader run it to find out which command they had found.
			e.dim, e.meta = c.idleOnly, idleOnlyMeta
		}
		out = append(out, e)
	}
	return out
}

// paletteCore is the matches with the advanced commands held behind one row,
// placed where they would have begun: a command is the palette's only entry
// with a tier, so the sessions and the files are left as they are.
func paletteCore(matches []paletteEntry) []paletteEntry {
	out := make([]paletteEntry, 0, len(matches))
	hidden, at := 0, 0
	for _, e := range matches {
		if e.group == paletteCommands && !e.core {
			if hidden == 0 {
				at = len(out)
			}
			hidden++
			continue
		}
		out = append(out, e)
	}
	if hidden == 0 {
		return out
	}
	rest := paletteEntry{group: paletteCommands, more: hidden, label: "more commands",
		desc: fmt.Sprintf("%d more, each found by typing its name", hidden), match: []string{"more"}}
	return slices.Insert(out, at, rest)
}

// paletteSessionEntries is the saved chats, most recently updated first.
// Loading one replaces the conversation, so while the agent works they carry
// /load's own reason.
func (m Model) paletteSessionEntries() []paletteEntry {
	if m.wiring.DB == nil {
		return nil
	}
	entries, err := m.wiring.DB.ListChats()
	if err != nil {
		return nil
	}
	reason, _ := idleOnlyReason("/load")
	out := make([]paletteEntry, 0, len(entries))
	for _, e := range entries {
		label := e.Name
		if e.Name == m.sessionName {
			label += "  (current)"
		}
		row := paletteEntry{
			group: paletteSessions,
			text:  "/load " + e.Name,
			label: label,
			desc:  chatDesc(e),
			match: []string{e.Name},
		}
		if e.Title != "" {
			// A title is a second name for the same row, so it is searched
			// the way the name is.
			row.match = append(row.match, e.Title)
		}
		if m.working() {
			row.dim, row.meta = reason, idleOnlyMeta
		}
		out = append(out, row)
	}
	return out
}

// paletteFileEntries is the paths this session changed, newest turn first,
// then the checkout's own recently modified files. A path this session
// touched is described by what it did to it, which is the thing you would
// have opened the palette to find.
func (m Model) paletteFileEntries() []paletteEntry {
	seen := make(map[string]bool)
	var out []paletteEntry
	if m.changes != nil {
		turns := m.changes.Turns()
		for i := len(turns) - 1; i >= 0 && len(out) < paletteFileLimit; i-- {
			for _, r := range turns[i].Records {
				if seen[r.Path] {
					continue
				}
				seen[r.Path] = true
				out = append(out, paletteEntry{
					group: paletteFiles,
					text:  r.Path,
					label: r.Path,
					desc:  fmt.Sprintf("changed this session · +%d −%d", r.Added, r.Removed),
					match: pathMatches(r.Path),
					space: true,
				})
			}
		}
	}
	now := clock()
	for _, f := range m.recentProjectFiles() {
		if seen[f.Path] {
			continue
		}
		seen[f.Path] = true
		out = append(out, paletteEntry{
			group: paletteFiles,
			text:  f.Path,
			label: f.Path,
			desc:  "modified " + agoLabel(f.Mod, now),
			match: pathMatches(f.Path),
			space: true,
		})
	}
	return out
}

// recentProjectFiles walks the checkout — and whatever directories the
// session added to its working scope — for the most recently modified
// files, less what .gitignore ignores. The hook is what the tests set, so
// nothing in the package depends on the directory the suite happens to
// run in.
func (m Model) recentProjectFiles() []project.RecentFile {
	if m.recentFiles != nil {
		return m.recentFiles()
	}
	dir := ""
	if m.start != nil {
		dir = m.start.Project.Dir
	}
	return project.RecentFilesIn(append([]string{dir}, m.scopeDirs()...), paletteFileLimit)
}

// pathMatches is what a file is found by: its whole path, so a directory
// narrows it, and its base name, so the name alone still ranks as a prefix.
func pathMatches(path string) []string {
	base := path
	if i := strings.LastIndex(path, "/"); i >= 0 {
		base = path[i+1:]
	}
	if base == path {
		return []string{path}
	}
	return []string{base, path}
}

// trimSlashes drops the leading / from a command's aliases, so the query is
// matched against them the way it is matched against the name.
func trimSlashes(names []string) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		out = append(out, strings.TrimPrefix(n, "/"))
	}
	return out
}

// --- matching --------------------------------------------------------------

// paletteMatches filters and ranks the candidates against the query. Matching
// is subsequence-based across all three groups, because the whole point is
// finding something you only half remember; an exact command name outranks
// everything, so typing a command in full never leaves a longer sibling — or
// a file that happens to contain those letters — under the pointer.
func paletteMatches(all []paletteEntry, query string) []paletteEntry {
	q := strings.ToLower(strings.TrimSpace(query))
	q = strings.TrimPrefix(q, "/")
	if q == "" {
		return all
	}
	out := make([]paletteEntry, 0, len(all))
	// exact is the group holding an exact command name. The rows are drawn
	// a group at a time, so the name floats over every other group by taking
	// its own group with it.
	exact := paletteGroup(-1)
	for _, e := range all {
		rank, ok := paletteRank(e, q)
		if !ok {
			continue
		}
		e.rank = rank
		if rank == 0 {
			exact = e.group
		}
		if rank == paletteRankAlso {
			// Found by what it does: under every match on a name, so a query
			// that names something keeps the order it had before
			// descriptions were searched, and its rail says why it is there.
			e.group = paletteRelated
		}
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if (out[i].group == exact) != (out[j].group == exact) {
			return out[i].group == exact
		}
		if out[i].group != out[j].group {
			return out[i].group < out[j].group
		}
		return out[i].rank < out[j].rank
	})
	return out
}

// paletteRankAlso is the rank of a match on what an entry does rather than
// on what it is called: under every name match, exact, prefix or
// subsequence.
const paletteRankAlso = 3

// paletteAlsoMin is the shortest query searched against descriptions. One
// or two letters begin a word of nearly every sentence, and a query that
// short is a name being typed, not a job being described.
const paletteAlsoMin = 3

// paletteRank scores one candidate against the lowered query: 0 an exact
// command name, 1 a prefix, 2 a subsequence, 3 a description or a synonym,
// and false for no match at all.
func paletteRank(e paletteEntry, q string) (int, bool) {
	rank, ok := paletteNameRank(e, q)
	if ok || len([]rune(q)) < paletteAlsoMin {
		return rank, ok
	}
	for _, hay := range e.also {
		if wordsMatch(hay, q) {
			return paletteRankAlso, true
		}
	}
	return 0, false
}

// wordsMatch reports whether every word of the query begins a word of the
// text, in any order. A subsequence over a sentence would match nearly any
// query of three letters, so a description is searched by its words: `cost`
// finds "what it cost" and `files changed` finds "the changed files".
func wordsMatch(text, q string) bool {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '$'
	})
	for _, want := range strings.Fields(q) {
		if !slices.ContainsFunc(words, func(w string) bool { return strings.HasPrefix(w, want) }) {
			return false
		}
	}
	return len(words) > 0
}

// paletteNameRank scores a candidate's names: 0 an exact command name, 1 a
// prefix, 2 a subsequence — or, for a name that is a phrase, its words.
func paletteNameRank(e paletteEntry, q string) (int, bool) {
	best, ok := 3, false
	for _, hay := range e.match {
		hay = strings.ToLower(hay)
		switch {
		case hay == q:
			// A screen row is its command's row too, so a name typed in full
			// finds it at the command's own rank.
			rank := 1
			if e.group == paletteCommands || e.door != "" {
				rank = 0
			}
			return rank, true
		case strings.HasPrefix(hay, q):
			best, ok = min(best, 1), true
		case e.phrase && wordsMatch(hay, q):
			best, ok = min(best, 2), true
		case !e.phrase && subsequence(hay, q):
			best, ok = min(best, 2), true
		}
	}
	return best, ok
}

// paletteRows lays the matches out as the card's rows: a rail above each
// group that has anything in it, and the matches under it. What did not fit
// is counted on a last row rather than dropped silently (invariant 4) — the
// answer to it is to keep typing.
//
// When the budget cannot hold everything, each group that matched keeps a
// share of it rather than the first group taking the card. A query that found
// something in all three places has to say so: a palette that answers "there
// are no sessions" by not mentioning sessions is the thing the share rule
// exists to stop.
func paletteRows(matches []paletteEntry, budget int) []paletteEntry {
	return paletteRowsBy(matches, budget, paletteShares)
}

// paletteRowsBy is paletteRows with the rule that shares the budget out.
func paletteRowsBy(matches []paletteEntry, budget int, shares func([]paletteGroupRun, int) map[paletteGroup]int) []paletteEntry {
	if budget < 1 {
		budget = 1
	}
	groups := paletteByGroup(matches)
	take := shares(groups, budget)

	rows := make([]paletteEntry, 0, budget)
	hidden := 0
	for _, g := range groups {
		n := take[g.group]
		if n > 0 {
			rows = append(rows, paletteEntry{group: g.group, header: true, label: g.group.label()})
			shown := g.entries[:n]
			// The row that opens the rest is the group's last; a share too
			// short for the group keeps it in place of the last command.
			if last := g.entries[len(g.entries)-1]; last.more > 0 && n > 0 && n < len(g.entries) {
				shown = append(slices.Clone(shown[:n-1]), last)
			}
			rows = append(rows, shown...)
		}
		hidden += len(g.entries) - n
	}
	if hidden == 0 {
		return rows
	}
	// The count needs a row of its own; the last result gives it up rather
	// than the card overflowing its panel.
	for len(rows)+1 > budget && len(rows) > 0 {
		if !rows[len(rows)-1].header {
			hidden++
		}
		rows = rows[:len(rows)-1]
	}
	rows = trimDanglingHeader(rows)
	// A fold marker, in the words and the tone every other windowed list on
	// the screen folds in — not a fourth group rail, which is what a bold Info
	// heading over nothing read as
	// (docs/interface/principles.md#fold-never-hide).
	return append(rows, paletteEntry{fold: hidden})
}

// paletteGroupRun is one group's matches, in the order they will render.
type paletteGroupRun struct {
	group   paletteGroup
	entries []paletteEntry
}

// paletteByGroup partitions the matches, keeping both the group order and the
// order within each group that the ranking produced.
func paletteByGroup(matches []paletteEntry) []paletteGroupRun {
	var runs []paletteGroupRun
	for _, e := range matches {
		if n := len(runs); n > 0 && runs[n-1].group == e.group {
			runs[n-1].entries = append(runs[n-1].entries, e)
			continue
		}
		runs = append(runs, paletteGroupRun{group: e.group, entries: []paletteEntry{e}})
	}
	return runs
}

// paletteShares is how many of each group's matches fit: all of them when
// there is room, and otherwise an even share, with what one group cannot use
// handed to the ones that can.
func paletteShares(groups []paletteGroupRun, budget int) map[paletteGroup]int {
	take := make(map[paletteGroup]int, len(groups))
	need := 0
	for _, g := range groups {
		need += len(g.entries) + 1
	}
	if need <= budget {
		for _, g := range groups {
			take[g.group] = len(g.entries)
		}
		return take
	}

	// One row per rail, one for the count of what is left over.
	left := budget - len(groups) - 1
	if left < len(groups) {
		// Too tight to seat every group: fill in order and let the count row
		// speak for the rest.
		for _, g := range groups {
			n := min(max(left-1, 0), len(g.entries))
			take[g.group] = n
			left -= n + 1
			if left <= 0 {
				break
			}
		}
		return take
	}
	// The share is taken once, before any group spends from it: read again
	// after each group, it shrank for every group after the first, and the
	// group drawn first — the screens, above the core tier — took the card.
	share := left / len(groups)
	for _, g := range groups {
		n := min(share, len(g.entries))
		take[g.group] = n
		left -= n
	}
	// Whatever an under-full group did not use goes to the ones still short.
	for _, g := range groups {
		if left <= 0 {
			break
		}
		spare := min(len(g.entries)-take[g.group], left)
		take[g.group] += spare
		left -= spare
	}
	return take
}

// paletteEmptyShares is how the rows are shared with nothing typed. The
// screens and the commands are what an empty palette is opened for, so they
// come first and share the rows: each is shown whole when there is room, and
// otherwise the two split what there is about evenly and fold. The sessions
// and the files get what is left, and a row each only once the screens and
// the commands keep three apiece.
func paletteEmptyShares(groups []paletteGroupRun, budget int) map[paletteGroup]int {
	need := 0
	for _, g := range groups {
		need += len(g.entries) + 1
	}
	if need <= budget {
		return paletteShares(groups, budget)
	}
	var first, rest []paletteGroupRun
	for _, g := range groups {
		if g.group == paletteScreens || g.group == paletteCommands {
			first = append(first, g)
		} else {
			rest = append(rest, g)
		}
	}
	take := make(map[paletteGroup]int, len(groups))
	// One row for the fold marker and one for each first group's rail; a
	// panel too short for those shows what it can and the marker counts the
	// rest.
	left := max(budget-1-len(first), 0)
	needFirst := 0
	for _, g := range first {
		needFirst += len(g.entries)
	}
	if needFirst <= left {
		for _, g := range first {
			take[g.group] = len(g.entries)
		}
		left -= needFirst
	} else {
		reserve := 0
		for range rest {
			if left-reserve-2 >= 3*len(first) {
				reserve += 2
			}
		}
		spread := left - reserve
		if len(first) > 0 {
			share := spread / len(first)
			for _, g := range first {
				n := min(share, len(g.entries))
				take[g.group] = n
				spread -= n
			}
			for _, g := range first {
				spare := min(len(g.entries)-take[g.group], spread)
				take[g.group] += spare
				spread -= spare
			}
		}
		left = reserve + spread
	}
	// What is left: a rail and a row for each in turn, then more rows to
	// whichever still has some.
	for _, g := range rest {
		if left >= 2 {
			take[g.group] = 1
			left -= 2
		}
	}
	for _, g := range rest {
		if take[g.group] == 0 {
			continue
		}
		spare := min(len(g.entries)-take[g.group], left)
		take[g.group] += spare
		left -= spare
	}
	return take
}

// trimDanglingHeader drops a rail left with nothing under it.
func trimDanglingHeader(rows []paletteEntry) []paletteEntry {
	for len(rows) > 0 && rows[len(rows)-1].header {
		rows = rows[:len(rows)-1]
	}
	return rows
}
