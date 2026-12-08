package chat

// A key of the person's own, given from the palette
// (docs/interface/surfaces.md#a-key-of-your-own).
//
// The assign key on a selected row opens one line in the palette's own panel
// asking for the chord, takes the next keystroke as it, and answers with what
// that chord would displace or the sentence the keymap file's rules refuse it
// with. A yes writes the file and applies it to the running session: there
// is no second place the key is kept, so the row, the draft and the next
// session all read it from the file the person can open. The same key on a
// row that already has a chord of the person's own offers to take it out.
//
// The capture is a step of the palette, not a mode: the keyboard is the
// palette's while it is up, the next keystroke is the only one it reads as a
// chord, and esc puts the list back as it was.

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/rfizzle/shhh/internal/ui/keys"
)

// KeymapFile is where the palette's assign writes, and how: the file a
// session start reads keys from, and the configuration writer that replaces
// it whole.
type KeymapFile struct {
	Path  string
	Write func(path, text string) error
}

// assignStage is where an assign stands: waiting for the chord, asking
// about what it would displace or take out, or saying why it cannot.
type assignStage int

const (
	assignCapture assignStage = iota
	assignAsk
	assignRefused
)

// paletteAssign is an assign in progress on one row.
type paletteAssign struct {
	row   paletteEntry
	stage assignStage
	// name is what the row is called in the panel's sentences.
	name string
	// act is the file's name for an act row (draft.editor); line the command
	// line a screen or command row binds.
	act  string
	line string
	// say is the panel's line, and text the rewritten file a yes writes.
	say  string
	text string
}

// startAssign answers the assign key on the selected row: the capture, or —
// where the row already carries a chord of the person's own — the offer to
// take it out.
func (m Model) startAssign(row paletteEntry) (tea.Model, tea.Cmd) {
	a := &paletteAssign{row: row, stage: assignCapture}
	m.palette.assign = a
	switch {
	case m.wiring.Keymap.Write == nil || m.wiring.Keymap.Path == "":
		a.refuse("this session has no keymap file to write a key into")
	case row.act != nil:
		name, ok := keys.InputName(*row.act)
		if !ok {
			a.refuse(row.label + " is not a key a keymap file can move")
			break
		}
		a.act, a.name = name, row.label
		if act, ok := keyboardAct(name); ok && act.Moved() && len(act.Keys) > 0 {
			a.offerRemoval(m.wiring.Keymap.Path, strings.Join(act.Keys, "/"), keys.Edit{Act: name, Drop: true})
		}
	case row.door != "" || (row.group == paletteCommands && strings.HasPrefix(row.text, "/")):
		c, ok := commands()[commandName(row.text)]
		if !ok {
			a.refuse(row.text + " names no command shhh has")
			break
		}
		a.name, a.line = c.name, c.name
		if c.slash != nil && strings.HasPrefix(c.slash.args, "<") {
			// A command that needs its argument is bound to wait for it.
			a.line += " "
		}
		if own, ok := ownChord(c.name); ok {
			a.offerRemoval(m.wiring.Keymap.Path, own.Chord, keys.Edit{Chord: own.Chord, Drop: true})
		}
	default:
		a.refuse("a saved chat or a file cannot take a key; a screen, a command or an act can")
	}
	if a.stage == assignCapture {
		a.say = "press the chord for " + a.name
	}
	m.showAssign()
	return m, nil
}

func (a *paletteAssign) refuse(why string) { a.stage, a.say = assignRefused, why }

// offerRemoval asks to take a chord of the person's own out of the file.
func (a *paletteAssign) offerRemoval(path, chord string, drop keys.Edit) {
	text, err := keys.Rewrite(path, drop)
	if err != nil {
		a.refuse(err.Error())
		return
	}
	a.stage, a.text = assignAsk, text
	a.say = fmt.Sprintf("%s is yours for %s: remove it?", chord, a.name)
}

// keyboardAct is one act as the keyboard this process holds lists it.
func keyboardAct(name string) (keys.Act, bool) {
	for _, g := range keys.Keyboard() {
		for _, a := range g.Acts {
			if a.Name == name {
				return a, true
			}
		}
	}
	return keys.Act{}, false
}

// updateAssign routes keys while an assign is up. Esc is always the way back
// to the list, and nothing has been written until a yes.
func (m Model) updateAssign(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	a := m.palette.assign
	pressed := msg.String()
	if keys.Is(pressed, keys.Select.Cancel) {
		m.endAssign()
		return m, nil
	}
	switch a.stage {
	case assignCapture:
		m.captureChord(pressed)
	case assignAsk:
		if keys.Is(pressed, keys.Confirm.Yes) {
			m.writeAssign()
		}
	}
	return m, nil
}

// captureChord takes one keystroke as the chord: what it would displace is
// asked about, a refusal is said, and a chord nothing holds is written at
// once — the keystroke was the answer.
func (m *Model) captureChord(chord string) {
	a := m.palette.assign
	if !keys.IsChord(chord) && !keys.Typed(chord) {
		// A letter is left to the rules, which say the draft's own sentence
		// about it; a bare enter or arrow is a key the draft already answers.
		a.refuse(keys.NotAChord(chord, a.name).Error())
		m.showAssign()
		return
	}
	edits := []keys.Edit{{Chord: chord, Line: a.line}}
	if a.act != "" {
		edits = []keys.Edit{{Act: a.act, Keys: keys.Keystrokes(chord)}}
	}
	h := assignHolder(chord, a)
	if h.already {
		a.refuse(fmt.Sprintf("%s is already %s", chord, a.name))
		m.showAssign()
		return
	}
	text, err := keys.Rewrite(m.wiring.Keymap.Path, append(h.drop, edits...)...)
	switch {
	case err != nil:
		a.refuse(err.Error())
	case h.holder != "":
		holder := h.holder
		a.stage, a.text = assignAsk, text
		a.say = fmt.Sprintf("%s is %s: replace it?", chord, holder)
	default:
		a.text = text
		m.writeAssign()
		return
	}
	m.showAssign()
}

// chordHolder is what already answers a chord at the draft: its words as the
// panel names it, the edits that take it off, or that the row itself holds
// it already.
type chordHolder struct {
	holder  string
	drop    []keys.Edit
	already bool
}

// assignHolder is what already answers chord at the draft and the edit that
// takes it off. A shipped act is unbound — it keeps its name and loses the
// key, never moved somewhere the person did not choose — and a command line
// of their own is taken out; one held under the same spelling is replaced
// where it stands, so it needs no edit of its own.
func assignHolder(chord string, a *paletteAssign) chordHolder {
	for _, o := range keys.InputOffers() {
		for _, b := range o.Binds {
			if !slices.ContainsFunc(b.Keys(), func(k string) bool { return keys.SameKeystroke(k, chord) }) {
				continue
			}
			name, _ := keys.InputName(b)
			if name != "" && name == a.act {
				return chordHolder{already: true}
			}
			// Only the keystroke taken is let go of: an act with a second
			// key keeps it.
			rest := slices.DeleteFunc(slices.Clone(b.Keys()), func(k string) bool { return keys.SameKeystroke(k, chord) })
			return chordHolder{holder: keys.Words(b), drop: []keys.Edit{{Act: name, Keys: rest}}}
		}
	}
	own, ok := keys.CommandAt(chord)
	if !ok {
		return chordHolder{}
	}
	line := strings.TrimSpace(own.Line)
	switch {
	case a.act == "" && line == strings.TrimSpace(a.line):
		return chordHolder{already: true}
	case a.act == "" && own.Chord == chord:
		return chordHolder{holder: line}
	}
	return chordHolder{holder: line, drop: []keys.Edit{{Chord: own.Chord, Drop: true}}}
}

// writeAssign writes the rewritten file and applies it to this session. A
// write that fails is said in the panel, and nothing in the session moved.
func (m *Model) writeAssign() {
	a := m.palette.assign
	if err := keys.Adopt(m.wiring.Keymap.Path, a.text, m.wiring.Keymap.Write); err != nil {
		a.refuse(err.Error())
		m.showAssign()
		return
	}
	// The command table and its completion rows carry a few chords in their
	// words; built again, they read the keyboard the file now holds.
	resetCommandTables()
	row := a.row
	m.endAssign()
	m.palette.all = m.paletteCandidates()
	m.refreshPalette()
	for i, r := range m.palette.rows {
		if !r.header && r.fold == 0 && r.label == row.label && r.text == row.text {
			m.picker.card.Focus = i
		}
	}
}

// showAssign puts the assign's line and its keys on the palette's card.
func (m *Model) showAssign() {
	a := m.palette.assign
	card := m.picker.card
	card.Warning = a.say
	card.CancelLabel = ""
	back := components.OfferAs(keys.Select.Cancel, components.EscBack)
	switch a.stage {
	case assignAsk:
		card.HintKeys = []components.KeyOffer{components.OfferAs(keys.Confirm.Yes, "yes"), back}
	default:
		card.HintKeys = []components.KeyOffer{back}
	}
}

// endAssign puts the palette's own line and keys back.
func (m *Model) endAssign() {
	m.palette.assign = nil
	m.picker.card.Warning = ""
	m.picker.card.HintKeys = paletteHint()
	m.picker.card.CancelLabel = paletteWayOut
}
