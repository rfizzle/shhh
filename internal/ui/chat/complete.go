package chat

// Slash-command autocomplete. Typing "/" plus a prefix in the input opens a
// completion menu under the textarea: ↑↓ moves, tab completes into the input,
// enter runs the highlighted command, esc dismisses. The menu is derived from
// a single command registry filtered by what this session actually has wired
// (no /save without a DB, no /agents without a supervisor), so it never
// offers a command that would answer "unavailable".
//
// Completion continues past the command name: each registry row
// carries argument specs — static subcommand lists, or dynamic sources read
// once when the menu opens on that position — and the menu re-filters on the
// token under the cursor. See completeargs.go.

import (
	"fmt"
	"strings"
	"sync"

	"charm.land/lipgloss/v2"
	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/rfizzle/shhh/internal/ui/keys"
)

// slashCommand is one registry row: the primary name shown in the menu, an
// argument hint, a one-line description, alternate names that also match
// while filtering, and an optional availability predicate.
type slashCommand struct {
	name    string
	args    string
	desc    string
	aliases []string
	enabled func(*Model) bool
	// key is the binding that reaches the command without typing it, shown
	// beside the name in the palette. nil means the command has none. It is
	// the register's own declaration and not its spelling, so the row reads
	// the chord that is live when it is drawn: the table is built once, and
	// a keymap file — or the palette's own assign — moves the key later.
	key *keys.Binding
	// argSpecs describes the command's positional arguments, one
	// spec per position; positions past the list are free-form and get no
	// menu.
	argSpecs []argSpec
	// idleOnly is why the command needs the session's own turn to be
	// finished — it rewrites or replaces the conversation the agent is
	// working in. Empty means it runs while the agent works, which
	// is the default: inspecting and steering a running session is the point
	// of having one. An idle-only command stays in the menu for the duration,
	// greyed behind ⊘ with idleOnlyMeta beside it; an unwired one never
	// appears at all, because it is not a command this session has.
	idleOnly string
	// help is the command's /help paragraph, at the length a reader who
	// could not find something needs — which is longer than the line the
	// menu shares with a name. Each line is a paragraph, wrapped where it is
	// drawn, and a line whose first words are followed by two spaces is a
	// row of its own inside the paragraph — `default [name]   show or
	// persist…` — that wraps under the text after the gap rather than under
	// the term (helpsheet.go).
	help string
	// core is the command's tier: set, it is one a first week needs and /help
	// and the palette open on it; unset, it is advanced and sits behind the one
	// row that opens the rest. The tier hides nothing — every command still
	// completes, runs when typed and is found by the palette's search — and
	// the core set's size is pinned by TestTheCoreTierIsADozenAtMost.
	core bool
	// synonyms are the words a person looking for the command would type
	// where its name does not say the job — spend or cost for /stats. The
	// palette searches them with the description, under every match on a
	// name (docs/interface/surfaces.md#the-palette). Few, and only where the
	// name and the description both miss the word.
	synonyms []string
	// gloss is what the palette's screen row draws for a command that opens
	// one of the rail's screens: a few plain words that fit beside the
	// block's name at eighty columns, where the description, written for
	// the command sheet, would be cut. The description stays searchable.
	gloss string
}

// idleOnlyMeta is the short field a menu puts at the end of a row it cannot
// offer yet. The registry's own reason is a sentence naming what the command
// would disturb, and a sentence does not fit a right-aligned column beside
// twenty other rows — the sentence is what the notice says when the row is
// taken anyway, so the two are the same fact at two lengths.
const idleOnlyMeta = "idle only"

// idleOnlyReason reports why a command cannot run mid-turn, if it cannot.
func idleOnlyReason(name string) (string, bool) {
	for _, c := range slashCommands() {
		if c.idleOnly == "" {
			continue
		}
		if c.name == name {
			return c.idleOnly, true
		}
		for _, a := range c.aliases {
			if a == name {
				return c.idleOnly, true
			}
		}
	}
	return "", false
}

// completionItem is one menu row: either a command name (the args column
// holds its hint) or a value for the argument under the cursor. name is what
// tab writes into the input; space asks for a trailing space because more
// can follow.
type completionItem struct {
	name  string
	args  string
	desc  string
	space bool
	// off is why the row cannot be run right now, in the words the row shows
	// (idleOnlyMeta). Empty means it can. The row is still completed and still
	// run: running it is how the session says the longer reason out loud.
	off string
	// colleague marks an @ row that names a conversation's role rather than
	// a file (mention.go): it is written with its @ and never peeked at.
	colleague bool
}

var (
	slashOnce  sync.Once
	slashTable []slashCommand
)

// slashCommands is the completion registry, in menu order. Descriptions are
// deliberately shorter than /help's — they share a row with the name.
//
// It is built on first use rather than at initialisation because a row's
// argument list is resolved against the session — the width it is drawn at,
// the attachments it offers — and the session asks the overlay register which
// mode owns the screen (overlay.go), which reads a table built the same way.
// A package-level registry closes that loop into an initialisation cycle.
//
// slashOrder is the one order every command list keeps — the menu, the
// palette and /help. Each row is the command's own declaration, on its row of
// the command table (command.go), completion row and paragraph included.
func slashCommands() []slashCommand {
	slashOnce.Do(func() { slashTable = buildSlashCommands() })
	return slashTable
}

// slashOrder is the menu's order, by name. Each command's row — its argument
// hint, its words, its argument specs and its /help paragraph — is declared
// with the command, on its row of the command table (command.go). The slot is
// the only thing this list says about it.
var slashOrder = []string{
	"/help", "/clear", "/paste", "/copy", "/run", "/model", "/permissions",
	"/reasoning", "/context", "/stats", "/readings", "/turns", "/alerts", "/rail",
	"/step", "/steps", "/status", "/sessions", "/trust", "/ui", "/config",
	"/add-dir", "/sandbox", "/safety", "/sources", "/evidence", "/gate",
	"/ps", scaffoldCommandName, setupCommandName, toolchainCommandName,
	"/skills", "/mcp", "/skill", "/secret", "/notes", "/memory", patternsCommandName, "/agents",
	"/attach", "/detach", "/todo", "/plan", "/edit", "/diff", "/review", "/undo",
	"/logout", "/compact", handoffCommandName, "/rewind", "/branches", "/save", "/load", "/chats", "/suggest", "/exit",
}

func buildSlashCommands() []slashCommand {
	rows := make([]slashCommand, 0, len(slashOrder))
	for _, name := range slashOrder {
		rows = append(rows, declaredSlash(name))
	}
	return rows
}

// declaredSlash is the menu row a command declares under this name, on its
// command table row. A name no row declares is a menu that has drifted from
// the commands, and there is no row to show for it.
func declaredSlash(name string) slashCommand {
	if c, ok := commands()[name]; ok && c.name == name && c.slash != nil {
		row := *c.slash
		row.name = c.name
		return row
	}
	panic("no command declares the menu row " + name)
}

// maxCompletionRows caps how many commands the menu shows at once; longer
// match lists scroll to keep the focused row visible.
const maxCompletionRows = 6

// matchesCommand reports whether the typed token ("/mo") is a prefix of the
// command's name or one of its aliases.
func (c slashCommand) matches(token string) bool {
	if strings.HasPrefix(c.name, token) {
		return true
	}
	for _, a := range c.aliases {
		if strings.HasPrefix(a, token) {
			return true
		}
	}
	return false
}

// namesExactly reports whether the token is this command's own name or one of
// its aliases written in full.
func (c slashCommand) namesExactly(token string) bool {
	if c.name == token {
		return true
	}
	for _, a := range c.aliases {
		if a == token {
			return true
		}
	}
	return false
}

// syncCompletions recomputes the completion menu from the current input.
// Call it after every keypress that may have changed the input; every other
// path invalidates the menu implicitly because completeFor no longer matches
// the input value.
func (m *Model) syncCompletions() {
	val := m.input.Value()
	if m.complete.dismissedFor != "" && val != m.complete.dismissedFor {
		m.complete.dismissedFor = ""
	}
	if !m.inputLive() || m.attachedTo != "" || m.agentList != nil || m.activeChildAsk() != nil ||
		strings.ContainsAny(val, "\t\n") || val == m.complete.dismissedFor {
		m.clearCompletions()
		m.complete.mentionCache = nil
		return
	}

	var prev string
	if m.complete.idx < len(m.complete.items) {
		prev = m.complete.items[m.complete.idx].name
	}
	arrowed := m.complete.moved

	prior, token, start, end := tokenAtCursor(val, m.inputCursor())
	var matches []completionItem
	files := false
	switch {
	case strings.HasPrefix(val, "/"):
		// A slash line is a command being typed, and the menu is the
		// registry's.
		if len(prior) == 0 {
			matches = m.commandMatches(token)
		} else {
			matches = m.argumentMatches(prior, token)
		}
	case strings.HasPrefix(token, "@"):
		// An @ token — at the start of the draft or after whitespace,
		// because tokens are whitespace-split — is a file mention
		// (mention.go). A space or a cursor moved off the token closes
		// the menu the same way it always has: the token under the
		// cursor is no longer this one.
		matches = m.mentionMatches(strings.TrimPrefix(token, "@"))
		files = true
	default:
		m.clearCompletions()
		m.complete.mentionCache = nil
		return
	}
	// The mention cache outlives an empty match list on purpose: the walk
	// behind it runs once per @ draft, and a token that matches nothing is
	// still that draft mid-edit. It is dropped above, where the draft stops
	// being one — never per keystroke.
	if !files {
		m.complete.mentionCache = nil
	}
	if len(matches) == 0 {
		m.clearCompletions()
		return
	}

	m.complete.items = matches
	m.complete.forInput = val
	m.complete.arg = len(prior) > 0 && !files
	m.complete.files = files
	m.complete.start = start
	m.complete.end = end
	m.complete.idx = 0
	m.complete.token = token
	// A keystroke is a new menu, whatever the last one was pointed at: what
	// ↑↓ said about a list the reader has since retyped is not an answer
	// about this one.
	m.complete.moved = false
	// Keep the arrowed-to row focused across keystrokes — unless the typed
	// text now names a candidate exactly, which always wins the focus. An @
	// menu keeps a row only when it was arrowed onto: its rows are ranked by
	// what was typed, so the row the bare @ happened to open on is not a
	// choice, and keeping it would have `@sec` insert whichever colleague or
	// file sorted first before anything was typed (mention.go).
	if !exactlyNamed(m, token) && (!files || arrowed) {
		for i, c := range matches {
			if c.name == prev {
				m.complete.idx = i
				break
			}
		}
	}
}

// exactlyNamed reports whether the typed token is some available command's
// name or alias in full — the case that always wins the menu's focus.
func exactlyNamed(m *Model, token string) bool {
	c, ok := lookupCommand(m, token)
	return ok && c.namesExactly(token)
}

// commandMatches are the available commands whose name or an alias starts
// with the typed token. An exact match ranks first so typing "/permissions"
// in full never leaves "/model" (or any longer sibling) highlighted — and an
// alias typed in full counts, because a reader who typed "/mode" from muscle
// memory has named a command exactly, whatever the menu calls it.
func (m *Model) commandMatches(token string) []completionItem {
	var matches []completionItem
	for _, c := range slashCommands() {
		if c.enabled != nil && !c.enabled(m) {
			continue
		}
		if !c.matches(token) {
			continue
		}
		item := completionItem{name: c.name, args: c.args, desc: c.desc, space: c.args != ""}
		// A command that needs an idle session is unavailable, not gone: it
		// shows greyed with the reason beside it and comes back when the turn
		// ends. Dropping it left the reader who typed /comp mid-turn with an
		// empty menu and no way to tell a command that is waiting from one
		// this build does not have
		// (docs/interface/principles.md#fold-never-hide).
		if c.idleOnly != "" && m.working() {
			item.off = idleOnlyMeta
		}
		if c.namesExactly(token) {
			matches = append([]completionItem{item}, matches...)
		} else {
			matches = append(matches, item)
		}
	}
	// A connected server's prompts are commands too (mcp.go), and they
	// come last: what the session promises to answer outranks what a
	// server happens to publish today.
	return append(matches, m.mcpCommandMatches(token)...)
}

// argumentMatches are the candidates for the argument under the cursor:
// prior[0] names the command, and the remaining prior tokens fix the
// position. Free-form positions (a chat name to save, a memory body) have no
// spec and so no menu.
func (m *Model) argumentMatches(prior []string, token string) []completionItem {
	c, ok := lookupCommand(m, prior[0])
	if !ok {
		return nil
	}
	spec, ok := argSpecFor(c, len(prior)-1, prior)
	if !ok {
		return nil
	}
	opts := filterArgs(m.argCandidates(c.name, len(prior)-1, spec), token, spec.fuzzy)
	// A trailing space only helps when another argument can follow — counted
	// in positions, since gated alternatives share one.
	more := argPositions(c) > len(prior)
	items := make([]completionItem, len(opts))
	for i, o := range opts {
		items[i] = completionItem{name: o.value, desc: o.desc, space: more}
	}
	return items
}

// clearCompletions hides the menu and drops the dynamic-source cache, so the
// next menu re-reads branch and chat names rather than showing stale ones.
func (m *Model) clearCompletions() {
	m.complete.items = nil
	m.complete.forInput = ""
	m.complete.arg = false
	m.complete.files = false
	m.complete.token = ""
	m.complete.moved = false
	m.complete.argCache = nil
	m.complete.argCacheFor = ""
}

// completionRunsInput reports whether enter belongs to the line rather than
// to the focused row. An argument menu that opened on an empty token and has
// not been arrowed onto is a list of what could follow, not a choice already
// made: "/mo" then tab leaves "/model " with the whole catalog under it, and
// the reader who presses enter there means bare /model — the picker — not
// whichever model happens to sort first. Type a prefix or point at a row and
// the menu is a choice again, which enter takes.
//
// See docs/interface/surfaces.md#the-completion-menu.
func (m Model) completionRunsInput() bool {
	return m.complete.arg && !m.complete.files && m.complete.token == "" && !m.complete.moved
}

// completionActive reports whether the menu applies to the input right now; a
// stale menu (the input changed through a path that skipped syncCompletions,
// e.g. a reset) deactivates itself because completeFor no longer matches.
func (m Model) completionActive() bool {
	return m.inputLive() && len(m.complete.items) > 0 &&
		m.complete.forInput != "" && m.complete.forInput == m.input.Value()
}

// dismissCompletions hides the menu until the input text changes again (esc).
func (m *Model) dismissCompletions() {
	dismissed := m.complete.forInput
	m.clearCompletions()
	m.complete.dismissedFor = dismissed
}

// acceptCompletion writes the focused candidate into the input (tab),
// replacing only the token under the cursor. Candidates that can be
// followed by more text get a trailing space so the user can keep typing.
func (m *Model) acceptCompletion() {
	c := m.complete.items[m.complete.idx]
	r := []rune(m.input.Value())
	start, end := m.complete.start, min(m.complete.end, len(r))
	text := c.name
	cursor := start + len([]rune(text))
	if c.space {
		if end < len(r) && r[end] == ' ' {
			// Step over the space that is already there rather than doubling it.
			cursor++
		} else {
			text += " "
			cursor = start + len([]rune(text))
		}
	}
	m.input.SetValue(string(r[:start]) + text + string(r[end:]))
	m.input.SetCursorColumn(cursor)
	m.syncCompletions()
}

// completionMenuLines renders the menu rows plus the hint line, bounded so
// the bottom panel (input + menu) stays within the confirm-panel height cap.
func (m Model) completionMenuLines() []string {
	if !m.completionActive() {
		return nil
	}
	width := m.completionMenuWidth()
	// The box's own rows plus the menu must fit the confirm-panel cap; on
	// very short terminals the hint line goes first, then rows. The box is
	// asked how tall it is rather than assumed to be three rows: it follows
	// its content now (frame.go, syncInputHeight), so a menu budgeted against
	// a constant would leave the rows an empty draft is not using unspent.
	budget := max(m.maxConfirmPanelHeight()-m.input.Height(), 1)
	showHint := budget >= 2
	if showHint {
		budget--
	}
	visible := min(len(m.complete.items), maxCompletionRows, budget)
	start := 0
	if m.complete.idx >= visible {
		start = m.complete.idx - visible + 1
	}

	nameW := 0
	for _, c := range m.complete.items[start : start+visible] {
		if w := lipgloss.Width(plainCommandLabel(c)); w > nameW {
			nameW = w
		}
	}

	lines := make([]string, 0, visible+1)
	for i := start; i < start+visible; i++ {
		lines = append(lines, completionRow(m.complete.items[i], i == m.complete.idx, nameW, width))
	}

	if !showHint {
		return lines
	}
	segments := m.completionHint()
	if len(m.complete.items) > visible {
		segments = append([]hintSeg{{Label: fmt.Sprintf("%d/%d", m.complete.idx+1, len(m.complete.items))}}, segments...)
	}
	// The row sheds a whole segment rather than being cut where the pane ends:
	// half an offer is worse than no offer, because a reader cannot tell it
	// from a key that is spelled that way
	// (docs/interface/principles.md#fold-never-hide).
	return append(lines, components.ToneTones(sty.Complete.Hint).Fit(segments, width))
}

// completionHint is the menu's key row, in the order it may be given up.
// Every spelling is the draft binding the menu answers underneath it — the
// menu is the draft's own surface and borrows nothing from the selector
// family — so a keymap file that moves one moves the offer with it
// (docs/interface/principles.md#a-key-is-inert-until-its-surface-holds-the-keyboard).
//
// Tab leads because completing is what the menu is for; running is what
// happens once there is nothing left to complete.
func (m Model) completionHint() []hintSeg {
	pair := keys.BracketPair(keys.Draft.HistoryPrev, keys.Draft.HistoryNext)
	complete := segAs(keys.Draft.Complete, "complete")
	move := hintSeg{Key: pair, Label: "move"}
	dismiss := segAs(keys.Draft.Clear, components.EscBack)
	var run []hintSeg
	switch {
	case m.complete.files:
		// A file row is inserted, never run: the sentence goes on.
		run = []hintSeg{
			{Key: keys.Bracket(keys.Draft.Complete) + "/" + keys.Bracket(keys.Draft.Send), Label: "insert"},
			move, dismiss,
		}
	case m.completionRunsInput():
		// Enter runs the line as it stands here, so the row says which line
		// that is: a reader who tab-completed "/model" is about to get the
		// picker, not the first row under the cursor.
		run = []hintSeg{
			complete,
			segAs(keys.Draft.Send, "run "+strings.TrimSpace(m.complete.forInput)),
			{Key: pair, Label: "pick"},
			dismiss,
		}
	default:
		run = []hintSeg{complete, segAs(keys.Draft.Send, "run"), move, dismiss}
	}
	// The row gives its offers up from the end, the order they are written in.
	for i := range run {
		run[i].Priority = i + 1
	}
	return run
}

// completionMenuWidth is the columns a menu row is drawn in. The frame's box
// spends four of the content width on its borders and their padding, and the
// menu lands inside it beside the draft; a row that measured itself against
// the content width would push its right-aligned field into the border, where
// the frame cuts it and the reason reads as a shorter word. Below the frame's
// narrowest rung the menu is written straight into the content and gets all
// of it.
func (m Model) completionMenuWidth() int {
	if !m.frameShowing() {
		return m.contentWidth()
	}
	return m.inputInnerWidth() + lipgloss.Width(m.promptGutter())
}

// completionRow lays one menu row: the name and its argument hint in a column
// measured over the window, the description after it, and — on a row the
// running turn has put out of reach — the ⊘ in front of the name and the
// reason right-aligned at the end.
//
// The reason takes its columns before the description does, which is the drop
// order every other list on the screen keeps: the description is what the
// command does, and a reader who cannot have it yet is asking why rather than
// what. It goes whole or not at all — half a clause reads as a different
// clause (docs/interface/principles.md#fold-never-hide).
func completionRow(c completionItem, focused bool, nameW, width int) string {
	plain := plainCommandLabel(c)
	pad := strings.Repeat(" ", max(nameW-lipgloss.Width(plain), 0))
	// The menu is a list like every other, so its pointer is the same mark in
	// the same column, outside whatever the row is painted with
	// (components.LitOption).
	head := components.PointerColumn()
	body := plain + pad + "  "
	lead := head + body

	avail := max(width-lipgloss.Width(lead), 0)
	tail := ""
	if c.off != "" && avail >= lipgloss.Width(c.off)+2 {
		tail = c.off
		avail -= lipgloss.Width(tail) + 2
	}
	desc := components.Clip(c.desc, avail)
	gap := ""
	if tail != "" {
		gap = strings.Repeat(" ", max(width-lipgloss.Width(lead+desc+tail), 0))
	}

	switch {
	case focused:
		// Painted whole: the row is already bold on the focus ground, and the
		// reason rides inside that rather than beside it.
		return components.LitOption(body+desc+gap+tail, width)
	case c.off != "":
		// One run across the whole row. Split into three it would say the row
		// is three things, when what it says is that none of it can be had yet.
		return components.Clip(sty.Complete.Off.Render(lead+desc+gap+tail), width)
	}
	label := sty.Complete.Name.Render(c.name)
	if c.args != "" {
		label += " " + sty.Complete.Args.Render(c.args)
	}
	return components.Clip(head+label+pad+"  "+sty.Complete.Desc.Render(desc), width)
}

// plainCommandLabel is the unstyled name+args column used for alignment,
// behind the ⊘ that marks a row the session cannot run right now. The glyph
// is part of the column rather than a prefix outside it, so a menu holding
// both kinds still lines its descriptions up — the same choice the selector's
// own rows make.
func plainCommandLabel(c completionItem) string {
	label := c.name
	if c.args != "" {
		label += " " + c.args
	}
	if c.off != "" {
		return "⊘ " + label
	}
	return label
}

// completionState is the open completion menu. It is one struct rather than
// thirteen fields on the session because every one of them is only ever read
// with the others: a candidate list means nothing without the input value it
// was built for, and a focused row means nothing without the span it would be
// written into.
type completionState struct {
	// items is the filtered candidate list for the input value forInput. A
	// mismatch means the list is stale, so the menu is hidden rather than
	// drawn against a draft it no longer describes.
	items    []completionItem
	forInput string
	// idx is the focused row, and dismissedFor is the input value esc
	// dismissed the menu for — typing anything else re-opens it.
	idx          int
	dismissedFor string
	// start and end are the span of the token being completed, as rune
	// offsets into the input, and arg says the focused row is an argument
	// value rather than a command name.
	start int
	end   int
	arg   bool
	// token is what has been typed of the token being completed, and moved
	// says ↑↓ has pointed at a row. Together they are how enter tells a menu
	// that is a list of what could follow from one that is a choice already
	// narrowed — see completionRunsInput.
	token string
	moved bool
	// files says the menu is the @ file mention's (mention.go): enter
	// inserts the focused path rather than running anything, and
	// mentionCache holds the file walk for the life of the @ draft — it
	// survives a token that matches nothing, so the walk never runs per
	// keystroke.
	files        bool
	mentionCache []paletteEntry
	// argCache holds a command's dynamic argument sources (branch names,
	// saved chats) so they are read once per menu rather than per keystroke.
	argCache    map[int][]argOption
	argCacheFor string
}
