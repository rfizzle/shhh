package chat

// What the palette reaches besides the commands: the acts the draft's own
// keys do, and the rail's screens (docs/interface/surfaces.md#the-palette).
//
// A person who cannot remember a chord, or has no pointer to click a rail
// heading with, still has one chord and a few letters. Neither list is kept
// here. An act is a row of the key register that names itself for the
// palette (keys.Offer.Acts), and the palette runs it by pressing its chord —
// so the row does what the key does, refusals and all, and a keymap file
// that moves the key moves the row. A screen is a rail door, read off the
// register row that declares it, and the palette opens it through the door
// itself — so the heading's click and the palette's row are the same entry
// of the command table and cannot come to open different things.

import (
	"cmp"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/rfizzle/shhh/internal/ui/keys"
)

// actOffMeta is the short field a greyed act carries at its row's end in
// place of its chord, for every reason but a turn being in flight, which
// is idleOnlyMeta's. The reason in full is what pressing it says.
const actOffMeta = "not now"

// paletteActEntries are the draft's acts as rows of the commands group, in
// the register's order. They are in no tier of their own: with nothing typed
// they are behind the row that opens the rest, like every advanced command,
// and a query finds them by name or by what they do.
func (m Model) paletteActEntries() []paletteEntry {
	var out []paletteEntry
	for _, o := range keys.InputOffers() {
		for i, a := range o.Acts {
			if a.Name == "" || i >= len(o.Binds) {
				continue
			}
			bind := o.Binds[i]
			if _, ok := chordPress(bind); !ok && !runsWithoutKey(bind) {
				// A keymap file bound it to something no keystroke spells:
				// there is no press to run, so there is no row.
				continue
			}
			gloss := a.Gloss
			if gloss == "" {
				gloss = keys.Words(bind)
			}
			e := paletteEntry{
				group:  paletteCommands,
				label:  a.Name,
				desc:   gloss,
				meta:   keys.Shown(bind),
				match:  []string{a.Name},
				phrase: true,
				also:   []string{gloss},
				act:    &bind,
			}
			if reason, meta := m.actOff(bind); reason != "" {
				e.dim, e.meta = reason, meta
			}
			out = append(out, e)
		}
	}
	return out
}

// actOff is why an act cannot run now and the short field that says so, or
// "" where it can. Each is the refusal the act's own handler gives, asked
// before the palette takes the keyboard rather than after; an act that
// always does something — reading mode, the redraw, the mouse, the
// handover, which says where it reached — is never grey.
func (m Model) actOff(b keys.Binding) (string, string) {
	off := func(reason string) (string, string) {
		if m.working() || m.frameWorking() {
			return reason, idleOnlyMeta
		}
		return reason, actOffMeta
	}
	switch {
	case sameBinding(b, keys.Draft.Suspend):
		if reason, refused := m.suspendRefusal(); refused {
			return off(reason)
		}
	case sameBinding(b, keys.Draft.Editor):
		if reason, refused := m.editorRefusal(); refused {
			return off(reason)
		}
	case sameBinding(b, keys.Draft.Pause):
		if !m.working() && !m.heldAtBoundary() && !m.holdAsked {
			return "nothing is running to hold", actOffMeta
		}
	case sameBinding(b, keys.Draft.Queue):
		draft := strings.TrimSpace(m.input.Value())
		queues := m.turnInFlight() && draft != ""
		sends := draft == "" && len(m.queuedRows()) > 0
		if !queues && !sends {
			return "nothing to queue: type a message while a turn runs", actOffMeta
		}
	case sameBinding(b, keys.Draft.Queued):
		if len(m.queuedRows()) == 0 {
			return "nothing is queued", actOffMeta
		}
	case sameBinding(b, keys.Draft.HistorySearch):
		if len(m.inputHistory) == 0 {
			return "no input history to search yet", actOffMeta
		}
	case sameBinding(b, keys.Draft.TakeSuggestion):
		if !m.suggestionShown() {
			return "no next step is offered in the draft", actOffMeta
		}
	case sameBinding(b, keys.Draft.Open, keys.Draft.Close):
		if !m.pointerLit() {
			return "the pointer is on no row", actOffMeta
		}
	case sameBinding(b, keys.Draft.NextAgent, keys.Draft.PrevAgent):
		if len(m.sessionMap()) < 2 {
			return "no agent is running", actOffMeta
		}
	}
	return "", ""
}

// chordIfBound is a chord written into a sentence when the register holds one
// for the act and nothing at all when it does not: a hint that names a key
// the keyboard does not carry is a false offer, and the sentence reads whole
// without it. A last argument closes what the first opened.
func chordIfBound(lead string, b keys.Binding, tail ...string) string {
	if !keys.Bound(b) {
		return ""
	}
	return lead + keys.Bracket(b) + strings.Join(tail, "")
}

// sameBinding reports whether b is one of the register's bindings, by the
// words that name it in a keymap file: two bindings never share them, and a
// rebind keeps them.
func sameBinding(b keys.Binding, of ...keys.Binding) bool {
	for _, o := range of {
		if keys.Words(b) == keys.Words(o) {
			return true
		}
	}
	return false
}

// runAct presses the act's chord on the session the palette has handed back.
// It is the whole key route and not the act's handler: the press settles the
// grace window, consumes an armed press and reaches whatever surface now
// answers it, exactly as the chord typed at the draft would.
func (m Model) runAct(b keys.Binding) (tea.Model, tea.Cmd) {
	press, ok := chordPress(b)
	if !ok {
		if sameBinding(b, keys.Draft.Mouse) {
			return m.toggleMouse()
		}
		return m, nil
	}
	return m.Update(press)
}

// runsWithoutKey is an act the palette runs although the keyboard gives it no
// key: the mouse, which ships unbound and has no command row to stand on
// (/ui mouse takes an argument). A row for an act with neither is a row that
// does nothing.
func runsWithoutKey(b keys.Binding) bool { return sameBinding(b, keys.Draft.Mouse) }

// chordPress is the keystroke a binding answers to, built from the first of
// its spellings the runtime spells back the same way. A keymap file can bind
// an act to any name; one no keystroke round-trips to is one the palette has
// no press for.
func chordPress(b keys.Binding) (tea.KeyPressMsg, bool) {
	for _, spelled := range b.Keys() {
		if press, ok := spellPress(spelled); ok {
			return press, true
		}
	}
	return tea.KeyPressMsg{}, false
}

// namedKeys are the runtime's own names for the keys that are not a
// character, read off the runtime rather than written out, so a name it
// spells differently is a press that fails the round trip rather than one
// that arrives as a different key.
var namedKeys = func() map[string]rune {
	codes := []rune{
		tea.KeyUp, tea.KeyDown, tea.KeyLeft, tea.KeyRight, tea.KeyEnter, tea.KeyTab,
		tea.KeySpace, tea.KeyEscape, tea.KeyBackspace, tea.KeyDelete, tea.KeyInsert,
		tea.KeyHome, tea.KeyEnd, tea.KeyPgUp, tea.KeyPgDown,
		tea.KeyF1, tea.KeyF2, tea.KeyF3, tea.KeyF4, tea.KeyF5, tea.KeyF6, tea.KeyF7,
		tea.KeyF8, tea.KeyF9, tea.KeyF10, tea.KeyF11, tea.KeyF12,
	}
	named := make(map[string]rune, len(codes))
	for _, c := range codes {
		named[tea.KeyPressMsg{Code: c}.String()] = c
	}
	return named
}()

// spellPress is one spelling — "ctrl+o", "shift+f8", "right" — as the press
// whose String is that spelling, or false.
func spellPress(spelled string) (tea.KeyPressMsg, bool) {
	var press tea.KeyPressMsg
	name := spelled
	for {
		mod, rest, ok := strings.Cut(name, "+")
		if !ok || rest == "" {
			break
		}
		switch mod {
		case "ctrl":
			press.Mod |= tea.ModCtrl
		case "alt":
			press.Mod |= tea.ModAlt
		case "shift":
			press.Mod |= tea.ModShift
		default:
			return tea.KeyPressMsg{}, false
		}
		name = rest
	}
	if code, ok := namedKeys[name]; ok {
		press.Code = code
	} else if r := []rune(name); len(r) == 1 {
		press.Code = r[0]
		if press.Mod == 0 {
			press.Text = name
		}
	} else {
		return tea.KeyPressMsg{}, false
	}
	return press, press.String() == spelled
}

// paletteScreenEntries are the rail's doors as the SCREENS group, one row per
// screen, in the order the rail click's paragraph names them. Blocks that
// share a door are one row named for both, since two rows that open the same
// screen are a choice that is not one. The row stands for its command as
// well: it carries the command's names, aliases and synonyms and writes the
// command on tab, and the command is not listed again under COMMANDS
// (docs/interface/surfaces.md#the-palette). It draws the command's short
// gloss, where the description would be cut beside the block's name. A door
// whose command this session does not have is left out, as that command is.
func (m Model) paletteScreenEntries() []paletteEntry {
	var out []paletteEntry
	at := map[string]int{}
	for _, block := range paletteDoorOrder() {
		name := railDoorCommand(block)
		if i, ok := at[name]; ok {
			e := &out[i]
			e.label += " AND " + block
			e.match = append(e.match, block)
			continue
		}
		c, ok := commands()[name]
		if !ok || c.slash == nil {
			continue
		}
		row := c.slash
		if row.enabled != nil && !row.enabled(&m) {
			continue
		}
		e := paletteEntry{
			group: paletteScreens,
			text:  name,
			label: block,
			desc:  cmp.Or(row.gloss, row.desc),
			meta:  name,
			match: append([]string{strings.TrimPrefix(name, "/")}, trimSlashes(row.aliases)...),
			also:  append([]string{row.desc, row.gloss}, row.synonyms...),
			door:  block,
			space: row.args != "",
		}
		e.match = append(e.match, block)
		if own, ok := ownChord(name); ok {
			// The row stands for its command, so a chord of the person's own
			// for the command is the row's key, drawn where the command's
			// name was.
			e.meta = own.Chord
		}
		if m.working() && row.idleOnly != "" {
			e.dim, e.meta = row.idleOnly, idleOnlyMeta
		}
		at[name] = len(out)
		out = append(out, e)
	}
	return out
}

// paletteScreenCommands is the commands a screen row already stands for, so
// the commands group leaves them out.
func (m Model) paletteScreenCommands() map[string]bool {
	out := map[string]bool{}
	for _, e := range m.paletteScreenEntries() {
		out[e.text] = true
	}
	return out
}

// paletteDoorOrder is every block with a door, in the rail click's order,
// with the blocks that share a door after the block whose door they share.
func paletteDoorOrder() []string {
	shares := map[string][]string{}
	for _, o := range doorRows(overlays()) {
		if o.door != nil && len(o.doorAlso) > 0 {
			shares[o.door.block] = o.doorAlso
		}
	}
	var order []string
	for _, block := range railDoorOrder {
		order = append(order, block)
		order = append(order, shares[block]...)
	}
	return order
}

// openDoorFromPalette opens a screen the way its rail heading does. There is
// no cell to remember: the palette's row is a key, and the screen's own esc
// is what leaves it.
func (m Model) openDoorFromPalette(block string) (tea.Model, tea.Cmd) {
	door, ok := railDoors()[block]
	if !ok {
		return m, nil
	}
	return door.open(m)
}
