package keys

// The register against itself (
// docs/interface/principles.md#a-key-is-inert-until-its-surface-holds-the-keyboard).
//
// The register's rule is that "a rule nobody can check against a list is a
// rule each new surface gets to rediscover". These are the checks the list
// makes possible: that every binding is in it, that no surface answers one
// keystroke twice, and that nothing on it is half-declared.

import (
	"strings"
	"testing"
)

// all is every surface in the product, chat and standalone alike.
func all() []Surface { return append(Surfaces(), Programs()...) }

// shippedUnbound is the acts the shipped keyboard gives no key. Each is still
// a binding on the surfaces that answer it, so a keymap file can give it one
// and every rule that reads keystrokes reads it; what it lacks is the
// keystrokes and the spelling, and nothing else.
func shippedUnbound() []Binding {
	return []Binding{Draft.Agents, Draft.Backlog, Draft.Mouse, Draft.KeyList, Draft.Reasoning}
}

func isShippedUnbound(b Binding) bool {
	for _, u := range shippedUnbound() {
		if Words(u) == Words(b) {
			return true
		}
	}
	return false
}

// TestEveryBindingIsDeclaredWhole catches the half-written binding: keys with
// no words is a key no hint can offer, and words with no keys is an offer no
// handler answers. Either one is the drift this package exists to stop.
func TestEveryBindingIsDeclaredWhole(t *testing.T) {
	for _, s := range all() {
		for _, b := range s.Bindings {
			if isShippedUnbound(b) && !Bound(b) {
				if Shown(b) != "" || Words(b) == "" {
					t.Errorf("%s: the unbound act %q should have words and no spelling", s.Name, Words(b))
				}
				continue
			}
			if len(b.Keys()) == 0 {
				t.Errorf("%s: a binding with no keystrokes (%q)", s.Name, Words(b))
			}
			if Shown(b) == "" || Words(b) == "" {
				t.Errorf("%s: %v has no help text", s.Name, b.Keys())
			}
		}
	}
}

// TestNoSurfaceAnswersOneKeystrokeTwice is the check the register could not
// make on a markdown table. Two bindings on one surface claiming the same
// keystroke is a surface where the first case in a switch silently wins —
// which is how [a] and [A] would have drifted apart on the approval card.
func TestNoSurfaceAnswersOneKeystrokeTwice(t *testing.T) {
	for _, s := range all() {
		seen := map[string]string{}
		for _, b := range s.Bindings {
			for _, k := range b.Keys() {
				if prev, ok := seen[k]; ok {
					t.Errorf("%s: %q is claimed by both %q and %q", s.Name, k, prev, Shown(b))
				}
				seen[k] = Shown(b)
			}
		}
	}
}

// TestShownIsAKeyOrASpellingOfOne guards the other direction: a hint may
// print `j/k` for four keystrokes and `↑` for one, but it may not print a key
// the binding does not answer. Where the spelling is not one of the
// keystrokes it has to be built from them, so every character of it that
// looks like a key is one.
func TestShownIsAKeyOrASpellingOfOne(t *testing.T) {
	// The spellings that are a composite of the binding's own keystrokes, or
	// the glyph the whole product draws for one. Each is checked against the
	// keys it stands for rather than waved through.
	// The spellings a hint prints that are not the keystroke itself: the
	// glyphs the whole product draws for the arrow and return keys, and the
	// two-letter abbreviation every key row in shhh has always used for the
	// pager keys.
	alias := map[string]string{
		"↑": "up", "↓": "down", "←": "left", "→": "right",
		"↵": "enter", "space": " ",
		"pgdn": "pgdown", "pgup": "pgup",
	}
	for _, s := range all() {
		for _, b := range s.Bindings {
			if isShippedUnbound(b) && !Bound(b) {
				continue
			}
			shown := Shown(b)
			ok := false
			for _, k := range b.Keys() {
				if shown == k {
					ok = true
				}
			}
			if ok {
				continue
			}
			// A composite. Every part of it — split on the slash, and then
			// on the character where a part is a run of single-character
			// keys like `jk` or `↑↓` — has to be one of the keystrokes.
			parts := strings.Split(shown, "/")
			ok = len(parts) > 0
			for _, part := range parts {
				ok = ok && covers(b.Keys(), part, alias)
			}
			if !ok {
				t.Errorf("%s: %q is shown as %q, which is not a spelling of its keys",
					s.Name, b.Keys(), shown)
			}
		}
	}
}

// TestEveryDeclaredBindingIsOnASurface is the register's completeness check:
// a binding declared in this package and left off every surface is a key
// nothing lists, which is exactly the state the register was written to end.
// covers reports whether a shown part names keys the binding answers: the
// part whole, or every character of it read as a key of its own.
func covers(bound []string, part string, alias map[string]string) bool {
	named := func(k string) bool {
		if a, ok := alias[k]; ok {
			k = a
		}
		for _, b := range bound {
			if b == k {
				return true
			}
		}
		return false
	}
	// The part whole, with any glyph inside it read as the key it draws —
	// `shift+↑` is the shift key and the up key, spelled the way every hint
	// row in the product spells it.
	spelled := part
	for glyph, key := range alias {
		if len([]rune(glyph)) == 1 {
			spelled = strings.ReplaceAll(spelled, glyph, key)
		}
	}
	if named(part) || named(spelled) {
		return true
	}
	// Or a range: `1–5` is a run of keys spelled by its ends, which is how a
	// hint prints a binding standing for one offer over several rows. Both
	// ends and everything between them has to be a key the binding answers.
	if ends := strings.Split(part, "–"); len(ends) == 2 &&
		len([]rune(ends[0])) == 1 && len([]rune(ends[1])) == 1 {
		lo, hi := []rune(ends[0])[0], []rune(ends[1])[0]
		if lo > hi {
			return false
		}
		for r := lo; r <= hi; r++ {
			if !named(string(r)) {
				return false
			}
		}
		return true
	}
	// Or a run of single-character keys: `jk`, `↑↓`.
	for _, r := range part {
		if !named(string(r)) {
			return false
		}
	}
	return part != ""
}

func TestEveryDeclaredBindingIsOnASurface(t *testing.T) {
	on := map[string]bool{}
	for _, s := range all() {
		for _, b := range s.Bindings {
			on[strings.Join(b.Keys(), ",")+"|"+Shown(b)] = true
		}
	}
	declared := []struct {
		group string
		bs    []Binding
	}{
		{"Draft", []Binding{Draft.Send, Draft.Newline, Draft.Queue,
			Draft.Editor, Draft.Attach,
			Draft.Complete, Draft.Palette, Draft.Reasoning, Draft.Mode,
			Draft.HistoryPrev, Draft.HistoryNext, Draft.HistorySearch,
			Draft.PointUp, Draft.PointDown, Draft.Open, Draft.Close,
			Draft.PageUp, Draft.PageDown, Draft.Reading,
			Draft.Agents, Draft.Backlog, Draft.NextAgent, Draft.PrevAgent,
			Draft.Mouse, Draft.KeyList, Draft.Suspend, Draft.Redraw,
			Draft.Answer, Draft.Clear,
			Draft.Cancel}},
		{"Search", []Binding{Search.Older, Search.Keep, Search.Cancel}},
		{"Reading", Reading.All()},
		{"Find", Find.All()},
		{"Context", Context.All()},
		{"Tabs", []Binding{Tabs.Next, Tabs.Prev}},
		{"Backlog", Backlog.All()},
		{"Sprint", Sprint.All()},
		{"Row", []Binding{Row.Withdraw, Row.Retry, Row.Continue, Row.Resume,
			Row.Key, Row.Provider, Row.ChatGPT, Row.Usage, Row.Rounds, Row.Uncap}},
		{"Commit", Commit.All()},
		{"Decision", []Binding{Decision.Allow, Decision.Deny, Decision.Refuse,
			Decision.Always, Decision.Full,
			Decision.ScrollUp, Decision.ScrollDown,
			Decision.PanLeft, Decision.PanRight}},
		{"Confirm", []Binding{Confirm.Yes, Confirm.No, Confirm.Force}},
		{"Select", []Binding{Select.Move, Select.MoveJK, Select.Take, Select.Alt,
			Select.Filter, Select.Toggle, Select.All, Select.Note, Select.Jump,
			Select.Delete, Select.Rename, Select.Cancel, Select.Palette.Prev, Select.Palette.Next,
			Select.Palette.Run, Select.Palette.Write}},
		{"Review", []Binding{Review.MoveFile, Review.MoveHunk, Review.SideBySide,
			Review.PageUp, Review.PageDown, Review.Back}},
		{"Profile", []Binding{Profile.Move, Profile.Take, Profile.Note,
			Profile.ScrollUp, Profile.ScrollDown, Profile.Back}},
		{"Agent", []Binding{Agent.Move, Agent.Go, Agent.Attach, Agent.Answer,
			Agent.Steer, Agent.Retry, Agent.Edit, Agent.Stop, Agent.Kill,
			Agent.Back}},
		{"Plan", []Binding{Plan.Jump, Plan.Save, Plan.Implement}},
		{"Query", []Binding{Query.Rub}},
		{"Wait", []Binding{Wait.Fallback, Wait.Stop, Wait.Compact, Wait.NewSession,
			Wait.KeepGoing, Wait.UseKey, Wait.KeepKey}},
		{"Diff", []Binding{Diff.Scroll, Diff.Hunk, Diff.SideBySide, Diff.Back}},
		{"Output", []Binding{Output.Scroll, Output.PageUp, Output.PageDown,
			Output.Collapse, Output.Back}},
		{"Preview", Preview.All()},
		{"Paste", Paste.All()},
		{"KeyList", KeyList.All()},
		{"Screen", append(Screen.Shared(),
			Screen.Copy, Screen.Delete, Screen.Rename, Screen.Again, Screen.Apply,
			Screen.Worked, Screen.Failed, Screen.Skip)},
		{"OneShot", []Binding{OneShot.Show, OneShot.Confirm,
			OneShot.Edit, OneShot.Revise, OneShot.Copy, OneShot.Save, OneShot.Quit}},
		{"Setup", []Binding{Setup.Wizard, Setup.Paste, Setup.Local}},
		{"Editor", append(Editor.All(), Editor.Leaving()...)},
	}
	for _, g := range declared {
		for _, b := range g.bs {
			if !on[strings.Join(b.Keys(), ",")+"|"+Shown(b)] {
				t.Errorf("%s: %q (%s) is declared but on no surface", g.group, Shown(b), Words(b))
			}
		}
	}
}

// TestReadlineChordsStayWithTheTextarea holds the draft to the shell's own
// line editing: the chords readline spends on the line are declared on no
// surface, so they reach the textarea, which binds all three by default.
func TestReadlineChordsStayWithTheTextarea(t *testing.T) {
	for _, freed := range []string{"ctrl+a", "ctrl+e", "ctrl+k"} {
		for _, s := range all() {
			for _, b := range s.Bindings {
				for _, k := range b.Keys() {
					if k == freed {
						t.Errorf("%s: %q is claimed by %q; it belongs to the textarea",
							s.Name, freed, Shown(b))
					}
				}
			}
		}
	}
}

// TestRealignedChordsHaveOneHome pins the realignment: the editor, reading
// mode and the decision handover each answer on exactly one surface, so none
// of them can quietly grow a second meaning the way the freed chords had.
func TestRealignedChordsHaveOneHome(t *testing.T) {
	for _, chord := range []string{"ctrl+g", "ctrl+o", "ctrl+space"} {
		var homes []string
		for _, s := range all() {
			for _, b := range s.Bindings {
				for _, k := range b.Keys() {
					if k == chord {
						homes = append(homes, s.Name)
					}
				}
			}
		}
		if len(homes) != 1 {
			t.Errorf("%q is bound on %d surfaces (%v), want exactly one", chord, len(homes), homes)
		}
	}
}

// TestMapCycleChordsHaveOneHome pins the pair the rail's session map is
// walked with, the way the realigned chords are pinned. A chord taken from
// the draft is only free if it is free everywhere: a second home for either
// key, or for the manager beside them, is a surface that answers the
// keyboard's own movement key with something else, on a keystroke no
// sentence can produce and nobody would think to check.
func TestMapCycleChordsHaveOneHome(t *testing.T) {
	for _, chord := range []string{"shift+f7", "shift+f8"} {
		var homes []string
		for _, s := range all() {
			for _, b := range s.Bindings {
				for _, k := range b.Keys() {
					if k == chord {
						homes = append(homes, s.Name)
					}
				}
			}
		}
		if len(homes) != 1 || homes[0] != "the input" {
			t.Errorf("%q is bound on %v, want the input alone", chord, homes)
		}
	}
}

// TestReadingRowKeysHaveOneHome pins reading mode's bare letters the way the
// realigned chords are pinned: the half-page and match bindings belong to
// reading mode and to no other surface. The keystrokes themselves have other
// lives — [n] steps a hunk — but those are other surfaces' bindings; these
// two may not quietly grow a second home. The copy and the slash are not
// among them: [c] and [/] are the shared vocabulary's, and the same binding
// on every surface that copies or filters is the point of it.
func TestReadingRowKeysHaveOneHome(t *testing.T) {
	for _, b := range []Binding{Reading.Half, Reading.Match} {

		sig := strings.Join(b.Keys(), ",") + "|" + Shown(b) + "|" + Words(b)
		var homes []string
		for _, s := range all() {
			for _, sb := range s.Bindings {
				if strings.Join(sb.Keys(), ",")+"|"+Shown(sb)+"|"+Words(sb) == sig {
					homes = append(homes, s.Name)
				}
			}
		}
		if len(homes) != 1 || homes[0] != "reading mode" {
			t.Errorf("%q is bound on %v, want reading mode alone", Shown(b), homes)
		}
	}
}

// TestRetiredChordsAreAnsweredByNothing pins the four chords the shipped
// keyboard gave up to the palette: no surface answers any of them, so they are
// free for a keymap file and for whatever the register spends next, and the
// four acts are still in the register by name with no key.
func TestRetiredChordsAreAnsweredByNothing(t *testing.T) {
	for _, chord := range []string{"f12", "ctrl+f", "ctrl+x", "ctrl+]"} {
		for _, s := range all() {
			for _, b := range s.Bindings {
				for _, k := range b.Keys() {
					if k == chord {
						t.Errorf("%s: %q answers %q, and the shipped keyboard gave it up", s.Name, chord, Words(b))
					}
				}
			}
		}
	}
	for _, name := range []string{"draft.agents", "draft.backlog", "draft.mouse", "draft.key_list"} {
		b := binding(name)
		if b == nil {
			t.Errorf("%s is no longer in the register, so a keymap file naming it would be refused", name)
			continue
		}
		if Bound(*b) || Shown(*b) != "" || Words(*b) == "" {
			t.Errorf("%s should ship with words and no key, got %v shown %q", name, b.Keys(), Shown(*b))
		}
	}
}

// TestSurfacesAreNamedAndPlaced keeps the register readable as a table:
// every row says what it is, which section is normative for it, and how it
// gets the keyboard.
func TestSurfacesAreNamedAndPlaced(t *testing.T) {
	for _, s := range all() {
		if s.Name == "" || s.Section == "" || s.Reached == "" || len(s.Bindings) == 0 {
			t.Errorf("incomplete surface: %+v", s.Name)
		}
	}
}

// TestEveryHandleNamesItsOwnRow keeps the handles and the register one list:
// a mode that names its surface by handle opens that row's keys and title, so
// two rows under one name, or a handle reading another's row, would put the
// wrong register under a card's `?`.
func TestEveryHandleNamesItsOwnRow(t *testing.T) {
	rows := Surfaces()
	if len(rows) != int(surfaceCount) {
		t.Fatalf("Surfaces has %d rows, want one per handle (%d)", len(rows), surfaceCount)
	}
	seen := map[string]SurfaceID{}
	for id := range surfaceCount {
		got := id.Surface()
		if got.Name != rows[id].Name {
			t.Errorf("handle %d reads %q, want the row at its place, %q", id, got.Name, rows[id].Name)
		}
		if prev, ok := seen[got.Name]; ok {
			t.Errorf("handles %d and %d are both %q", prev, id, got.Name)
		}
		seen[got.Name] = id
	}
}

// TestOnlyTakeoversHoldBareLetters is invariant 5 asked of the register
// . A surface that does not hold the keyboard may not answer a bare
// letter without the register also declaring the key that hands the keyboard
// over — which for both such surfaces is a chord no sentence can produce.
func TestOnlyTakeoversHoldBareLetters(t *testing.T) {
	handover := map[string]bool{
		Shown(Draft.Reading): true,
		Shown(Draft.Answer):  true,
	}
	for _, s := range all() {
		if s.Position != Beside {
			continue
		}
		named := false
		for h := range handover {
			named = named || strings.Contains(s.Reached, h)
		}
		if !named {
			t.Errorf("%s does not hold the keyboard and names no handover key (reached: %q)",
				s.Name, s.Reached)
		}
	}
}

// TestNoBareKeyIsLiveWhileTheDraftCanTakeText is the other half of invariant
// 5, asked of the register. The input holds the keyboard nearly all the time,
// so a key that is live beside it has to be one no sentence can produce:
// enter and esc are the two the rule excepts, and neither of those is a
// keystroke a sentence is made of, which is exactly what Typed reports. So
// the check is Typed and nothing beside it.
//
// A surface drawn beside the draft keeps its bare letters, because none of
// them is live there — the only key such a surface answers before the
// handover is the handover, and that has to be a chord for the same reason
// every other live key does. What the register can check is that; that the
// letters are not drawn as offers until then is the surfaces' own, and their
// goldens are where it is held.
func TestNoBareKeyIsLiveWhileTheDraftCanTakeText(t *testing.T) {
	for _, s := range all() {
		switch s.Position {
		case Home:
			for _, b := range s.Bindings {
				for _, k := range b.Keys() {
					if Typed(k) {
						t.Errorf("%s: %q answers %q, which is a key a sentence produces; beside a draft that can take text every binding is a chord",
							s.Name, Shown(b), k)
					}
				}
			}
		case Beside:
			for _, b := range handoversNamedBy(s) {
				for _, k := range b.Keys() {
					if Typed(k) {
						t.Errorf("%s is reached by %q, which answers %q — a key a sentence produces cannot be the one that hands the keyboard over",
							s.Name, Shown(b), k)
					}
				}
			}
		}
	}
}

// TestKeys_ATypedSurfaceKeepsTheDraftsRule is the rule a surface typed into
// as a whole keeps, asked of the register: it holds the keyboard as a
// takeover, every key it answers is one no sentence produces, and esc is one
// of them, because esc is what hands the keyboard back
// (docs/interface/principles.md#a-surface-typed-into-keeps-the-drafts-rule).
func TestKeys_ATypedSurfaceKeepsTheDraftsRule(t *testing.T) {
	typed := 0
	for _, s := range all() {
		if !s.Typed {
			continue
		}
		typed++
		if s.Position != Takeover {
			t.Errorf("%s is typed into and is not a takeover", s.Name)
		}
		back := false
		for _, b := range s.Bindings {
			for _, k := range b.Keys() {
				if Typed(k) {
					t.Errorf("%s: %q answers %q, which is a letter of the text typed there", s.Name, Shown(b), k)
				}
				back = back || k == "esc"
			}
		}
		if !back {
			t.Errorf("%s answers no esc, so nothing hands the keyboard back", s.Name)
		}
	}
	if typed == 0 {
		t.Error("the register has no surface typed into, and the editor pane is one")
	}
	if !OnEditor.Surface().Typed || OnEditorLeave.Surface().Typed {
		t.Error("the pane is typed into, and its leave question is not")
	}
}

// handoversNamedBy is the keys a surface's Reached column names as the way it
// gets the keyboard. There are two in the product and a surface names one of
// them; a surface that names neither is the other test's failure, not this
// one's.
func handoversNamedBy(s Surface) []Binding {
	var named []Binding
	for _, b := range []Binding{Draft.Reading, Draft.Answer} {
		if strings.Contains(s.Reached, Shown(b)) {
			named = append(named, b)
		}
	}
	return named
}

// TestTheKeyListIsReachedWithoutTheOptionSetting pins the one thing that made
// the key list's chord a ctrl chord rather than an alt one. Alt is where the
// register's spare chords are, and an alt chord is dead on a stock macOS
// terminal until a profile setting is ticked — which this is the list that
// names (docs/interface/reserved-keys.md#the-draft-spends-chords-only).
func TestTheKeyListIsReachedWithoutTheOptionSetting(t *testing.T) {
	for _, k := range Draft.KeyList.Keys() {
		if strings.HasPrefix(k, "alt+") {
			t.Errorf("the key list answers %q; it is the row that names the Option setting, so it cannot be behind it", k)
		}
	}
}

// The handover answers to two chords, not one, because the canonical one is
// taken by the desktop on macOS. Both must reach the same act, and the hint
// must print both — the card is where somebody whose ctrl+space did nothing
// is looking, so the alias has to be named there and not only in /help.
func TestHandoverHasASecondChord(t *testing.T) {
	if got := Shown(Draft.Answer); got != "ctrl+space/ctrl+y" {
		t.Errorf("hint spelling = %q, want ctrl+space/ctrl+y", got)
	}
	for _, chord := range []string{"ctrl+space", "ctrl+y"} {
		if !Is(chord, Draft.Answer) {
			t.Errorf("%q does not reach the handover", chord)
		}
	}
}

// And the alias is free: nothing in the draft's own register answers to it,
// so binding it takes no key away from the sentence being typed.
func TestHandoverAliasIsNotClaimedElsewhere(t *testing.T) {
	var homes []string
	for _, s := range all() {
		for _, b := range s.Bindings {
			for _, k := range b.Keys() {
				if k == "ctrl+y" {
					homes = append(homes, s.Name)
				}
			}
		}
	}
	if len(homes) != 1 {
		t.Errorf("ctrl+y is bound on %d surfaces (%v), want exactly one", len(homes), homes)
	}
}

// The pair convention, checked rather than remembered. A two-directional
// binding is one offer and one declaration, and what tells a handler which
// way the reader meant is the order its keystrokes are written in: in pairs,
// the half that goes back first. Step reads nothing else, so a pair written
// the other way round would move every list the wrong way with no compile
// error and no hint to contradict.
func TestEveryPairIsDeclaredBackFirst(t *testing.T) {
	// The keystrokes whose direction the keyboard itself fixes. A rebind can
	// put a pair on two chords this list has never heard of — that is the
	// point of a rebind — so what is checked is the shipped declarations,
	// where every half is one of these.
	back := map[string]bool{
		"up": true, "k": true, "N": true, "ctrl+u": true,
		"pgup": true, "left": true, "h": true, "home": true,
		// The model picker's target: shift+tab is the way on and tab the way
		// back, the reverse of a tab strip, as the person asked for it.
		"tab": true,
	}
	on := map[string]bool{
		"down": true, "j": true, "n": true, "ctrl+d": true,
		"pgdown": true, "right": true, "l": true, "end": true,
		"shift+tab": true,
	}
	for _, b := range pairs() {
		ks := b.Keys()
		if len(ks) == 0 || len(ks)%2 != 0 {
			t.Errorf("%q moves both ways on %v, which is not pairs of keystrokes", Words(b), ks)
			continue
		}
		for i := 0; i < len(ks); i += 2 {
			if !back[ks[i]] || !on[ks[i+1]] {
				t.Errorf("%q declares %q then %q; a pair is the half that goes back first",
					Shown(b), ks[i], ks[i+1])
			}
		}
	}
}

// And Step reads that order back. It is the one function every movement
// handler in the product now goes through, so the two directions and the
// keystroke that is neither are worth stating outright.
func TestStepReadsTheHalfThatWasPressed(t *testing.T) {
	for _, c := range []struct {
		pressed string
		bind    Binding
		want    int
	}{
		{"k", Reading.Move, -1},
		{"j", Reading.Move, 1},
		{"up", Screen.Move, -1},
		{"down", Screen.Move, 1},
		{"j", Screen.Move, 1},
		{"N", Diff.Hunk, -1},
		{"n", Diff.Hunk, 1},
		{"ctrl+u", Reading.Half, -1},
		{"ctrl+d", Reading.Half, 1},
		{"q", Screen.Move, 0},
	} {
		if got := Step(c.pressed, c.bind); got != c.want {
			t.Errorf("Step(%q, %q) = %d, want %d", c.pressed, Shown(c.bind), got, c.want)
		}
	}
}
