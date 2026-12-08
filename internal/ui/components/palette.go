// Package components is the reusable TUI interaction catalog (
// docs/interface/surfaces.md): approval card, diff viewer, selectors, inline
// confirm, activity rows, cockpit rail, and agent list. Components are plain
// state with two methods — Update(tea.KeyPressMsg) (done, result) and
// View(width) string — owned by a host Bubble Tea model via states; they are
// never nested programs and never start goroutines. Esc always dismisses or
// declines, never destroys.
package components

import (
	"fmt"
	"image/color"
	"io"
	"os"
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/exp/charmtone"
)

// Token is one palette colour, written once for every colour profile a
// terminal can report rather than once and degraded.
//
// A downsampler will happily derive the other two from a hex, and it gets the
// greys right — every rung of the ladder derives to the 256 index written
// beside it. It gets the other two profiles wrong in ways that cost meaning.
// At sixteen colours it is a nearest match, and the nearest match to accent
// (#ffaf00) and to spin (#ff5faf) is del's red: a warning, a thing in motion
// and a failure, all one hue, which is invariant 1 losing its argument on the
// profile invariant 1 exists for. And at 256 it would replace the five tokens
// that are the terminal's own colours *by choice* — add, del, hunk, info,
// bright — with literal approximations of the design system's hexes, taking
// the user's theme out of the five places the design gave it.
//
// So each rung says what it is, and nothing derives anything.
//
// The values are transcribed from the palette goldens (docs/interface/README.md),
// which state both halves already: a hex, and the 256 index it stands for.
//
// Lip Gloss v2 has no CompleteColor and no renderer to degrade through: a
// Style holds a resolved image/color.Color and Render always emits it at full
// fidelity. So a token stays three colours and Color picks the one
// the profile asked for, at the moment the styles are built rather than at
// the moment they are drawn — which is the rule the palette always stated,
// now with somewhere of its own to live.
type Token struct {
	trueColor, ansi256, ansi color.Color
}

// token writes one row of the palette table: the design system's hex, the 256
// index it was chosen for, and the theme colour a 16-colour terminal falls
// back to.
//
// All three rungs go through lipgloss.Color, which reads a number under
// sixteen as one of the terminal's own sixteen and anything above it as an
// index into the 256-colour table. That is the right reading for both index
// rungs: the five tokens whose 256 index is under sixteen — add, del, hunk,
// info, bright — were chosen *as* theme colours, which is why their
// two index columns hold the same number, and a terminal is told so in the
// form that says it.
func token(hex, ansi256, ansi16 string) Token {
	return Token{
		trueColor: lipgloss.Color(hex),
		ansi256:   lipgloss.Color(ansi256),
		ansi:      lipgloss.Color(ansi16),
	}
}

// ColorTokens is the shared palette
// (docs/architecture.md#colour-is-resolved-once-at-the-top) promoted from the
// chat and generate style files, so every TUI surface uses identical tokens.
// No new colors without adding them here.
//
// The assignments below are reconciled with the palette goldens
// (docs/interface/README.md): same token set, one documented job each.
// Three of them carry the redesign — Spin means anything in motion and only
// that, Accent additionally means the mutation rail, and Key marks every key
// the interface offers, so a key written in any other color is not an offer.
// Key is quieter than Info on purpose: a key is how to act on what the screen
// says rather than something it is saying, and a reader who has learned the
// keys stops reading them
// (docs/interface/principles.md#a-key-is-inert-until-its-surface-holds-the-keyboard).
//
// colors.css also defines canvas-only shades (--page, --rule-faint,
// --meter-empty, --win-*) that let the artboards be drawn in a browser. They
// have no ANSI counterpart: faint rules and empty meter cells (▱) are Dim.
// The one canvas shade the terminal does take is --screen, and it is not a
// token: it is the dark theme's ground (themes, below), because the band is
// drawn against it.
type ColorTokens struct {
	Add     Token // diff additions, ✓, [x], permissive mode, staged hunks, healthy context
	Del     Token // diff deletions, ✗, failures, blocked agents, a rule's denial, ctx ≥90%
	addBg   Token // intraline emphasis background for additions
	delBg   Token // intraline emphasis background for deletions
	Hunk    Token // @@ hunk headers and nothing else
	Accent  Token // the mutation rail and the glyphs beside it, ⚠ warnings, gated modes, ctx ≥70%
	Info    Token // sub-agents, block headings, decision cards
	FocusBg Token // selected option/row background, the cursor block
	band    Token // the ground a step card rests on; docs/interface/principles.md#a-colour-is-three-values-and-a-ground
	Dim     Token // chrome, counts, hints, faint rules, empty meter cells, the scroll gutter's thumb
	Dimmer  Token // tool output, live tails, detail bodies, sparklines
	Spin    Token // anything in motion — spinner frames, ▸ running…, ✦ deciding
	Status  Token // status text, the ⛨ containment line
	Bright  Token // headings, the focused row's text, the working label's crest
	Subtle  Token // the one-shot rung a revise superseded; no colors.css counterpart
	Body    Token // ordinary body text
	Code    Token // a name in prose — inline code, and a code block nothing highlighted
	Key     Token // every key the interface offers, live; an inert one is Dimmer
}

// PaletteSize is how many tokens a table holds: every field of ColorTokens,
// one job each. It is the one place the count is written.
// TestPalette_TheCountIsHeld holds both the struct and the design system's
// table to it, so a token added or dropped fails there instead of leaving a
// sentence somewhere still reciting the old number — which is also why the
// prose in docs/interface/principles.md#a-colour-is-three-values-and-a-ground
// speaks of the palette's tokens and never of how many there are.
const PaletteSize = 18

// Palette is the live token set: whichever of the shipped tables the theme
// resolves to, or the two-grey mono palette while mono conformance is on
// (mono.go). Every style in the product reads it through newStyles, which
// applyPalette re-runs whenever the palette is swapped.
var Palette = fullPalette

// fullPalette is the coloured token set chosen against a dark ground — the
// palette unless mono is on or another theme was asked for.
//
// Every hex but five is exactly the 256 index beside it, because the
// cube and the greyscale ramp are colours a design can name. The five —
// add, del, info, hunk and bright — live in the range a terminal theme owns,
// where 10 is whatever green the user's config says it is and 12 is a blue
// dark enough on some themes to lose what it marks. Those
// five are the design system's own colours on a truecolor terminal, and the
// index they were chosen for everywhere else.
var fullPalette = ColorTokens{
	Add:     token("#5fd75f", "10", "10"),
	Del:     token("#ff5f5f", "9", "9"),
	addBg:   token("#005f00", "22", "2"),
	delBg:   token("#5f0000", "52", "1"),
	Hunk:    token("#5fd7d7", "14", "14"),
	Accent:  token("#ffaf00", "214", "11"),
	Info:    token("#5f87ff", "12", "12"),
	FocusBg: token("#5f5faf", "61", "12"),
	band:    band("#1c1c1c", "234"),
	Dim:     token("#8a8a8a", "245", "8"),
	Dimmer:  token("#a8a8a8", "248", "8"),
	Spin:    token("#ff5faf", "205", "13"),
	Status:  token("#949494", "246", "8"),
	Bright:  token("#eaeaea", "15", "15"),
	// Subtle is the one token colors.css has no counterpart for, so its hex
	// is the exact value of 250 rather than a colour chosen for it.
	Subtle: token("#bcbcbc", "250", "7"),
	Body:   token("#d0d0d0", "252", "7"),
	Code:   token("#d7af87", "180", "3"),
	Key:    token("#8787af", "103", "12"),
}

// LightPalette is the same jobs on a light ground.
//
// A table is chosen against a ground and is legible only on it
// (docs/interface/principles.md#a-colour-is-three-values-and-a-ground): body
// text at #d0d0d0 is the most readable thing on a black terminal and almost
// nothing on a white one, while the chrome greys — chosen to sit *below* the
// body on a dark ground — come out above it. So this is not the dark table
// lightened; it is the same decisions taken again with the ground
// the other way up.
//
// Three things carry over unchanged, because they are not about the ground:
//
//   - The three rungs. Every token still says what it is at truecolor, at
//     256 and at sixteen, and nothing derives anything.
//   - The five that are the terminal's own — add, del, hunk, info and
//     bright. A user's own red is still the red their diffs are deleted in;
//     what changes is which end of their theme is asked for, since on a
//     light ground the readable half of sixteen colours is the un-bolded
//     half and 15 is invisible where 0 is not.
//   - Every other hex is exactly the 256 index beside it, for the same
//     reason: the cube and the greyscale ramp are colours a design can name.
//
// One thing is deliberately inverted. Dim and Dimmer swap their relative
// weight: Dim is chrome and Dimmer is content, so Dimmer is always the rung
// with more contrast against the ground — which on a dark terminal makes it
// the *lighter* grey and on a light one the *darker* one. Reverse it and a
// tool's output on Dimmer goes fainter than the rules around it on Dim, so
// the chrome of the pane reads as the loudest thing in it.
//
// The chrome grey is the faintest text on the screen and it is still text:
// Dim stands off white by 6.10:1 and off the band by 4.80:1, and the dark
// table's stands off its ground by 5.47:1 and its band by 4.94:1. Both clear
// the 4.5:1 floor on both of their grounds, which is what
// TestPalette_EveryThemeClearsAA holds, and the body is equally readable.
// The signal inks are held to the same floor: add (#005f00), del (#af0000),
// hunk (#005f5f) and accent (#8f4f00) are the darker end of their own hue,
// so a diff still tells green from red at a glance and none of them is the
// faintest text on a light screen.
var LightPalette = ColorTokens{
	Add:     token("#005f00", "2", "2"),
	Del:     token("#af0000", "1", "1"),
	addBg:   token("#d7ffd7", "194", "10"),
	delBg:   token("#ffd7d7", "224", "9"),
	Hunk:    token("#005f5f", "6", "6"),
	Accent:  token("#8f4f00", "130", "3"),
	Info:    token("#005fd7", "4", "4"),
	FocusBg: token("#d7d7ff", "189", "7"),
	band:    band("#e4e4e4", "254"),
	Dim:     token("#626262", "241", "8"),
	Dimmer:  token("#4e4e4e", "239", "8"),
	Spin:    token("#af005f", "125", "5"),
	Status:  token("#585858", "240", "8"),
	Bright:  token("#121212", "0", "0"),
	// Subtle has no counterpart to reconcile with on either ground, so its
	// hex is the exact value of 238.
	Subtle: token("#444444", "238", "8"),
	Body:   token("#303030", "236", "0"),
	Code:   token("#875f00", "94", "3"),
	Key:    token("#5f5f87", "60", "4"),
}

// charmPalette is the same jobs done in CharmTone, the palette the
// libraries this interface is built on are drawn in. It is a dark table like
// the first one and it is not a variant of it: every hue is picked from the
// published set rather than approximated, which is why it exists at all —
// a theme that only shifted the greys would be a preference, and this one is
// a different set of colours doing the same jobs.
//
// The five that defer to the terminal on the other tables do not defer
// here. A named palette that handed its green back to whatever the user's
// config says is not that palette, so every token carries a real 256 index
// and the sixteen-colour rung is the only place the terminal's own theme is
// still spent.
var charmPalette = ColorTokens{
	Add:     tone(charmtone.Guac, "42", "10"),
	Del:     tone(charmtone.Coral, "203", "9"),
	addBg:   tint(charmtone.Guac, "22", "2"),
	delBg:   tint(charmtone.Coral, "52", "1"),
	Hunk:    tone(charmtone.Turtle, "44", "14"),
	Accent:  tone(charmtone.Tang, "209", "11"),
	Info:    tone(charmtone.Malibu, "39", "12"),
	FocusBg: tone(charmtone.Charple, "63", "12"),
	band:    band(charmtone.Charcoal.Hex(), "237"),
	Dim:     tone(charmtone.Iron, "239", "8"),
	Dimmer:  tone(charmtone.Squid, "245", "8"),
	Spin:    tone(charmtone.Cheeky, "212", "13"),
	Status:  tone(charmtone.Oyster, "241", "8"),
	Bright:  tone(charmtone.Salt, "255", "15"),
	Subtle:  tone(charmtone.Smoke, "250", "7"),
	Body:    tone(charmtone.Ash, "253", "7"),
	Code:    tone(charmtone.Cumin, "137", "3"),
	Key:     tone(charmtone.Hazy, "105", "12"),
}

// highContrastPalette is the same jobs on a pure-black ground, for a reader
// who needs more light between the text and what it is written on and would
// otherwise turn the screen's brightness up or the colours off. Every text
// token clears 7:1 on the ground and on the band, the chrome greys included;
// the selected row's ground is dark enough to carry Bright at 7:1 and still
// stands off black by a factor of two, so the row is told apart by light and
// not by its hue.
//
// It is not the dark table with the greys lifted. The ramp keeps its order —
// dim, status, dimmer, subtle, body, bright, each further from the ground
// than the last — and the whole of it moves up, so the hierarchy a reader has
// learned survives. Every hex is exactly the 256 index beside it, and every
// token carries a real index and a sixteen-colour rung of its own, as the
// CharmTone table does. The two tints are told apart by luminance as well as
// hue, because a pair that only differs in hue is no pair to a reader who
// cannot see it.
var highContrastPalette = ColorTokens{
	Add:     token("#87ff87", "120", "10"),
	Del:     token("#ff8787", "210", "9"),
	addBg:   token("#005f00", "22", "2"),
	delBg:   token("#5f0000", "52", "1"),
	Hunk:    token("#5fffff", "87", "14"),
	Accent:  token("#ffaf00", "214", "11"),
	Info:    token("#5fafff", "75", "12"),
	FocusBg: token("#5f00d7", "56", "4"),
	band:    band("#1c1c1c", "234"),
	Dim:     token("#a8a8a8", "248", "8"),
	Dimmer:  token("#bcbcbc", "250", "8"),
	Spin:    token("#ff87d7", "212", "13"),
	Status:  token("#b2b2b2", "249", "8"),
	Bright:  token("#ffffff", "231", "15"),
	Subtle:  token("#d0d0d0", "252", "7"),
	Body:    token("#e4e4e4", "254", "7"),
	Code:    token("#d7af87", "180", "3"),
	Key:     token("#afafd7", "146", "12"),
}

// colorblindPalette is the same jobs with the signal colours moved onto the
// Okabe-Ito set, which was chosen so that its members stay apart for a reader
// with any of the common colour deficiencies: blue for an addition, orange for
// a removal, yellow for the accent, a violet for work in motion, sky blue for
// information and a pale lime for the hunk header. The set's own blue,
// vermilion and bluish green are too dark for text on the dark ground, so each
// is lifted until it clears 4.5:1 on the band, and the pairs that must not be
// confused were checked after the lifting, under deuteranopia, protanopia and
// tritanopia (TestPalette_ColorblindPairsStayApart).
//
// Nothing here is red against green: the dark table's pair is the one a
// reader with the commonest deficiency cannot tell apart, and the tints
// beneath the diff's lines are blue and brown for the same reason. The
// greys, the selected row, Code and Key are the dark table's, which already
// clear the floor, so the ramp and the ground are the ones a reader knows. The
// ground is the dark table's and paints by default, for the band's sake.
//
// A hex that is not exactly its 256 index is beside the nearest cube entry,
// and the sixteen-colour rung is chosen by hue family: there is no orange in
// sixteen colours, so the removal takes bright red there, and the tints take
// blue and yellow so that they stay apart.
var colorblindPalette = ColorTokens{
	Add:     token("#5b94ff", "69", "12"),
	Del:     token("#ff7a3d", "209", "9"),
	addBg:   token("#00005f", "17", "4"),
	delBg:   token("#5a2300", "52", "3"),
	Hunk:    token("#c4ec6a", "191", "10"),
	Accent:  token("#f0e442", "221", "11"),
	Info:    token("#56b4e9", "74", "14"),
	FocusBg: token("#5f5faf", "61", "12"),
	band:    band("#1c1c1c", "234"),
	Dim:     token("#8a8a8a", "245", "8"),
	Dimmer:  token("#a8a8a8", "248", "8"),
	Spin:    token("#c77dff", "177", "13"),
	Status:  token("#949494", "246", "8"),
	Bright:  token("#eaeaea", "15", "15"),
	Subtle:  token("#bcbcbc", "250", "7"),
	Body:    token("#d0d0d0", "252", "7"),
	Code:    token("#d7af87", "180", "3"),
	Key:     token("#8787af", "103", "12"),
}

// band writes the band's row: a grey one step off the table's ground, and no
// sixteen-colour rung. Sixteen colours has only bright-black between the
// ground and the chrome grey, so a band there would read as chrome, and a card
// is its padding rows alone. The light table's is the nearest named grey that
// stands off white by what the dark table's stands off black; CharmTone's is
// the published grey one step up from that set's own ground.
func band(hex, ansi256 string) Token {
	return Token{
		trueColor: lipgloss.Color(hex),
		ansi256:   lipgloss.Color(ansi256),
		ansi:      lipgloss.NoColor{},
	}
}

// tone writes one row of the CharmTone table: the published hex, and the two
// indices it stands for on a terminal that cannot show it.
func tone(k charmtone.Key, ansi256, ansi16 string) Token {
	return token(k.Hex(), ansi256, ansi16)
}

// tint is tone for the two intraline backgrounds, which CharmTone has no
// colour for: it is a foreground set, and every entry in it is a colour meant
// to be read rather than read against.
//
// Mixing the hue into the set's own ground is the obvious derivation and it
// is wrong here. The ground is a dark purple, the mix runs through hue rather
// than through light, and the short way round from purple to CharmTone's
// green is blue: an eighth of the way out of it is a slate that says nothing
// about an addition, and the deletion's eighth is a slate a shade to the left
// of it. Two tints told apart only by a reader who has both on screen at once
// is the one thing an intraline background must not be.
//
// So the hue keeps its own hue and gives up light instead: three eighths of
// it, which is where the first table's tints sit — its green is 95 of 255,
// and that is the weight a ground can carry without taking the row's text
// with it. The two index rungs are the ones that table chose, because a dark
// green and a dark red are the whole of what those two columns can say.
func tint(k charmtone.Key, ansi256, ansi16 string) Token {
	r, g, b, _ := k.RGBA()
	darken := func(v uint32) uint8 { return uint8(v >> 8 * 3 / 8) }
	return Token{
		trueColor: color.RGBA{R: darken(r), G: darken(g), B: darken(b), A: 0xff},
		ansi256:   lipgloss.Color(ansi256),
		ansi:      lipgloss.Color(ansi16),
	}
}

// catppuccinMochaPalette is Catppuccin's Mocha flavour
// (https://github.com/catppuccin/catppuccin, the palette): the published hex
// for every token that clears 4.5:1 on its ground #1e1e2e and its band
// #313244 (surface0), the selected row surface1. Three overlay greys were
// short and are lifted in their own hue by LiftToAA (dim, dimmer and status,
// which all land near #959ab1), then dim is kept and status, dimmer and subtle
// are spaced evenly from it up to the body so the ladder keeps its order;
// addBg and delBg are the ground with 28% of add and of del. The 256 rungs are
// DistinctRungs' and the sixteen-colour column is the dark table's. The
// figures are in docs/interface/departures.md.
var catppuccinMochaPalette = ColorTokens{
	Add:     token("#a6e3a1", "151", "10"),
	Del:     token("#f38ba8", "211", "9"),
	addBg:   token("#44554e", "238", "2"),
	delBg:   token("#5a3d50", "240", "1"),
	Hunk:    token("#94e2d5", "116", "14"),
	Accent:  token("#fab387", "216", "11"),
	Info:    token("#89b4fa", "111", "12"),
	FocusBg: token("#45475a", "239", "12"),
	band:    band("#313244", "237"),
	Dim:     token("#959ab1", "247", "8"),
	Dimmer:  token("#a8aec8", "249", "8"),
	Spin:    token("#f5c2e7", "218", "13"),
	Status:  token("#9ea4bc", "248", "8"),
	Bright:  token("#cdd6f4", "189", "15"),
	Subtle:  token("#b1b8d3", "250", "7"),
	Body:    token("#bac2de", "146", "7"),
	Code:    token("#f9e2af", "223", "3"),
	Key:     token("#b4befe", "147", "12"),
}

// catppuccinMochaGround is Mocha's base, #1e1e2e and 235, painted by default
// like the dark ground and for the same reason: its band is half of a pair.
// It has no sixteen-colour rung.
var catppuccinMochaGround = Token{
	trueColor: lipgloss.Color("#1e1e2e"),
	ansi256:   lipgloss.Color("235"),
	ansi:      lipgloss.NoColor{},
}

// draculaPalette is the Dracula palette
// (https://github.com/dracula/dracula-theme, the README colour table): the
// published hex for every token that clears 4.5:1 on its ground #282a36 and
// its band #363848, the selected row #44475a (current line). Three inks were
// short and LiftToAA lifts them in their own hue: dim (the comment grey), del
// and key. Dracula publishes no blue, so info is its purple and key is
// derived, the purple shaded toward the comment grey and then lifted. The
// foreground #f8f8f2 is bright; body, subtle, dimmer and status are derived
// between it and the comment grey, then status, dimmer and subtle are spaced
// in even quarters from the lifted dim up to body so the ladder keeps its
// order. addBg and delBg are the ground with 28% of add and of del. The 256
// rungs are DistinctRungs' and the sixteen-colour column is the dark table's.
// The figures are in docs/interface/departures.md.
var draculaPalette = ColorTokens{
	Add:     token("#50fa7b", "84", "10"),
	Del:     token("#ff7872", "209", "9"),
	addBg:   token("#336449", "238", "2"),
	delBg:   token("#64363f", "240", "1"),
	Hunk:    token("#8be9fd", "117", "14"),
	Accent:  token("#ffb86c", "215", "11"),
	Info:    token("#bd93f9", "141", "12"),
	FocusBg: token("#44475a", "239", "12"),
	band:    band("#363848", "237"),
	Dim:     token("#8fa1d6", "104", "8"),
	Dimmer:  token("#b8c3de", "146", "8"),
	Spin:    token("#ff79c6", "212", "13"),
	Status:  token("#a4b2da", "110", "8"),
	Bright:  token("#f8f8f2", "255", "15"),
	Subtle:  token("#cdd3e2", "188", "7"),
	Body:    token("#e1e4e6", "254", "7"),
	Code:    token("#f1fa8c", "228", "3"),
	Key:     token("#ad94eb", "140", "12"),
}

// draculaGround is Dracula's background, #282a36 and 236, painted by default
// like the dark ground and for the same reason: its band is half of a pair.
// It has no sixteen-colour rung.
var draculaGround = Token{
	trueColor: lipgloss.Color("#282a36"),
	ansi256:   lipgloss.Color("236"),
	ansi:      lipgloss.NoColor{},
}

// tokyoNightPalette is Tokyo Night's night variant
// (https://github.com/folke/tokyonight.nvim, extras/lua/tokyonight_night.lua):
// the published hex for every token that clears 4.5:1 on its ground #1a1b26
// and its band #292e42 (bg_highlight), the selected row #283457 (bg_visual,
// not blue0, which reads 4.14:1 under bright). Four inks were short and
// LiftToAA lifts them in their own hue: dim (the comment grey), dimmer
// (dark5), the derived status, and key (purple, short on the band only).
// Subtle is derived between fg_dark and dark5. The grey ladder is respaced:
// status, dimmer and subtle sit in even quarters from the lifted dim up to
// body (fg_dark) so the order holds. addBg and delBg are the ground with 28%
// of add and of del. The 256 rungs are DistinctRungs' and the sixteen-colour
// column is the dark table's. The figures are in docs/interface/departures.md.
var tokyoNightPalette = ColorTokens{
	Add:     token("#9ece6a", "149", "10"),
	Del:     token("#f7768e", "210", "9"),
	addBg:   token("#3f4d39", "238", "2"),
	delBg:   token("#583443", "239", "1"),
	Hunk:    token("#7dcfff", "117", "14"),
	Accent:  token("#ff9e64", "215", "11"),
	Info:    token("#7aa2f7", "111", "12"),
	FocusBg: token("#283457", "237", "12"),
	band:    band("#292e42", "236"),
	Dim:     token("#8a94c2", "109", "8"),
	Dimmer:  token("#9aa3cc", "104", "8"),
	Spin:    token("#bb9af7", "141", "13"),
	Status:  token("#929bc7", "103", "8"),
	Bright:  token("#c0caf5", "153", "15"),
	Subtle:  token("#a1aad1", "110", "7"),
	Body:    token("#a9b1d6", "146", "7"),
	Code:    token("#e0af68", "179", "3"),
	Key:     token("#a685e2", "140", "12"),
}

// tokyoNightGround is Tokyo Night's bg, #1a1b26 and 234, painted by default
// like the dark ground and for the same reason: its band is half of a pair.
// It has no sixteen-colour rung.
var tokyoNightGround = Token{
	trueColor: lipgloss.Color("#1a1b26"),
	ansi256:   lipgloss.Color("234"),
	ansi:      lipgloss.NoColor{},
}

// gruvboxDarkPalette is Gruvbox Dark, medium contrast
// (https://github.com/morhetz/gruvbox, colors/gruvbox.vim): the published hex
// for every token that clears 4.5:1 on its ground #282828 (bg0) and its band
// #3c3836 (bg1), the selected row #504945 (bg2). Six inks were short and
// LiftToAA lifts them in their own hue: dim (gray), the derived status, del
// (bright red), info (bright blue), spin (bright purple) and the derived key.
// The grey ladder is respaced: status, dimmer and subtle sit in even quarters
// from the lifted dim up to body (fg1) so the order holds, subtle moving
// though it clears on its own. addBg and delBg are the ground with 28% of add
// and of the lifted del. The 256 rungs are DistinctRungs' and the
// sixteen-colour column is the dark table's. The figures are in
// docs/interface/departures.md.
var gruvboxDarkPalette = ColorTokens{
	Add:     token("#b8bb26", "142", "10"),
	Del:     token("#ff7965", "209", "9"),
	addBg:   token("#505127", "238", "2"),
	delBg:   token("#643f39", "240", "1"),
	Hunk:    token("#8ec07c", "108", "14"),
	Accent:  token("#fe8019", "208", "11"),
	Info:    token("#87a99c", "109", "12"),
	FocusBg: token("#504945", "239", "12"),
	band:    band("#3c3836", "237"),
	Dim:     token("#af9f90", "247", "8"),
	Dimmer:  token("#cdbda1", "180", "8"),
	Spin:    token("#d98ba0", "175", "13"),
	Status:  token("#beae99", "144", "8"),
	Bright:  token("#fbf1c7", "230", "15"),
	Subtle:  token("#dcccaa", "181", "7"),
	Body:    token("#ebdbb2", "187", "7"),
	Code:    token("#fabd2f", "214", "3"),
	Key:     token("#b29da1", "248", "12"),
}

// gruvboxDarkGround is Gruvbox Dark's bg0, #282828 and 235, painted by default
// like the dark ground and for the same reason: its band is half of a pair.
// It has no sixteen-colour rung.
var gruvboxDarkGround = Token{
	trueColor: lipgloss.Color("#282828"),
	ansi256:   lipgloss.Color("235"),
	ansi:      lipgloss.NoColor{},
}

// nordPalette is Nord (https://www.nordtheme.com/docs/colors-and-palettes, the
// values of src/nord.css): the published hex for every token that clears 4.5:1
// on its ground #2e3440 (nord0) and its band #3b4252 (nord1), the selected row
// #434c5e (nord2). Six inks were short and LiftToAA lifts them in their own
// hue: dim (derived from nord4 and nord3), del (nord11), accent (nord12), info
// (nord9), spin (nord15) and the derived status. The lifted del, accent, info
// and spin are brighter than Nord's frost and aurora as published. The grey
// ladder is respaced: status, dimmer and subtle sit in even quarters from the
// lifted dim up to body (nord5) so the order holds, subtle moving though it
// clears on its own. addBg and delBg are the ground with 28% of add (nord14)
// and of the lifted del. The 256 rungs are DistinctRungs' and the
// sixteen-colour column is the dark table's. The figures are in
// docs/interface/departures.md.
var nordPalette = ColorTokens{
	Add:     token("#a3be8c", "144", "10"),
	Del:     token("#f59199", "210", "9"),
	addBg:   token("#4f5b55", "240", "2"),
	delBg:   token("#664e59", "59", "1"),
	Hunk:    token("#8fbcbb", "109", "14"),
	Accent:  token("#e79c84", "180", "11"),
	Info:    token("#90b1d1", "110", "12"),
	FocusBg: token("#434c5e", "239", "12"),
	band:    band("#3b4252", "238"),
	Dim:     token("#a5aebf", "249", "8"),
	Dimmer:  token("#c5ccd8", "252", "8"),
	Spin:    token("#c9a2c2", "181", "13"),
	Status:  token("#b5bdcb", "250", "8"),
	Bright:  token("#eceff4", "255", "15"),
	Subtle:  token("#d5dae4", "253", "7"),
	Body:    token("#e5e9f0", "254", "7"),
	Code:    token("#ebcb8b", "186", "3"),
	Key:     token("#88c0d0", "116", "12"),
}

// nordGround is Nord's nord0, #2e3440 and 237, painted by default like the
// dark ground and for the same reason: its band is half of a pair. It has no
// sixteen-colour rung.
var nordGround = Token{
	trueColor: lipgloss.Color("#2e3440"),
	ansi256:   lipgloss.Color("237"),
	ansi:      lipgloss.NoColor{},
}

// oneDarkPalette is One Dark (the Atom One Dark values as
// https://github.com/joshdick/onedark.vim carries them in autoload/onedark.vim):
// the published hex for every token that clears 4.5:1 on its ground #282c34 and
// its band #2c323c (cursor_grey), the selected row #3e4452 (visual_grey). Five
// inks were short: dim (comment_grey), del (red) and spin (purple) are lifted
// by LiftToAA in their own hue, and the derived dimmer and status are respaced
// with the ladder. The lifted del and spin are brighter than One Dark's red and
// purple as published. The grey ladder is respaced: status, dimmer and subtle
// sit in even quarters from the lifted dim up to body (foreground), so the
// order holds, subtle moving though it clears on its own. Bright is derived,
// the mix of the foreground and white, since One Dark has no neutral brighter
// than its foreground. addBg and delBg are the ground with 28% of add (green)
// and of the lifted del. The 256 rungs are DistinctRungs' and the
// sixteen-colour column is the dark table's. The figures are in
// docs/interface/departures.md.
var oneDarkPalette = ColorTokens{
	Add:     token("#98c379", "108", "10"),
	Del:     token("#ea757d", "174", "9"),
	addBg:   token("#475647", "239", "2"),
	delBg:   token("#5e4048", "240", "1"),
	Hunk:    token("#56b6c2", "73", "14"),
	Accent:  token("#d19a66", "173", "11"),
	Info:    token("#61afef", "75", "12"),
	FocusBg: token("#3e4452", "238", "12"),
	band:    band("#2c323c", "236"),
	Dim:     token("#929aa8", "246", "8"),
	Dimmer:  token("#9fa6b4", "248", "8"),
	Spin:    token("#c97be0", "176", "13"),
	Status:  token("#98a0ae", "247", "8"),
	Bright:  token("#c8cdd5", "252", "15"),
	Subtle:  token("#a5acb9", "145", "7"),
	Body:    token("#abb2bf", "249", "7"),
	Code:    token("#e5c07b", "180", "3"),
	Key:     token("#9494e6", "104", "12"),
}

// oneDarkGround is One Dark's background, #282c34 and 235, painted by default
// like the dark ground and for the same reason: its band is half of a pair. It
// has no sixteen-colour rung.
var oneDarkGround = Token{
	trueColor: lipgloss.Color("#282c34"),
	ansi256:   lipgloss.Color("235"),
	ansi:      lipgloss.NoColor{},
}

// gruvboxLightPalette is Gruvbox Light, medium contrast
// (https://github.com/morhetz/gruvbox, colors/gruvbox.vim): the published hex
// for every token that clears 4.5:1 on its ground #fbf1c7 (light0) and its band
// #ebdbb2 (light1), the selected row #d5c4a1 (light2). Add (faded green), hunk
// (faded aqua), accent (faded orange, short on the band only) and code (faded
// yellow) were short and LiftToAA darkens them in their own hue; dim (gray) is
// short too and its lift stands. The grey ladder runs the other way from the
// dark table: dim is the lifted gray, the lightest ink, and status, dimmer and
// subtle sit in even quarters from it down to body (dark1) so the order holds,
// dimmer and subtle moving though they clear on their own. addBg and delBg are
// the ground with 28% of the lifted add and of del. The 256 rungs are
// DistinctRungs' and the sixteen-colour column is the light table's. The
// figures are in docs/interface/departures.md.
var gruvboxLightPalette = ColorTokens{
	Add:     token("#686300", "58", "2"),
	Del:     token("#9d0006", "124", "1"),
	addBg:   token("#d2c98f", "186", "10"),
	delBg:   token("#e1ae91", "180", "9"),
	Hunk:    token("#336c4a", "241", "6"),
	Accent:  token("#ae3902", "130", "3"),
	Info:    token("#076678", "24", "4"),
	FocusBg: token("#d5c4a1", "187", "7"),
	band:    band("#ebdbb2", "223"),
	Dim:     token("#6c5e50", "59", "8"),
	Dimmer:  token("#544b43", "239", "8"),
	Spin:    token("#8f3f71", "95", "5"),
	Status:  token("#60554a", "240", "8"),
	Bright:  token("#282828", "235", "0"),
	Subtle:  token("#48423d", "238", "8"),
	Body:    token("#3c3836", "237", "0"),
	Code:    token("#895600", "94", "3"),
	Key:     token("#4b5274", "60", "4"),
}

// gruvboxLightGround is Gruvbox Light's light0, #fbf1c7 and 230, painted by
// default: the cream is the theme's identity and its band is half of a pair on
// it, where the plain light table leaves the terminal's own white. It has no
// sixteen-colour rung.
var gruvboxLightGround = Token{
	trueColor: lipgloss.Color("#fbf1c7"),
	ansi256:   lipgloss.Color("230"),
	ansi:      lipgloss.NoColor{},
}

// everforestPalette is Everforest Dark, medium contrast (as
// https://github.com/sainnhe/everforest carries it in palette.md): the
// published hex for every token that clears 4.5:1 on its ground #2d353b (bg0)
// and its band #343f44 (bg1), the selected row #475258 (bg3). Two inks were
// short and are lifted: dim (grey0) and del (red) by LiftToAA in their own
// hue; the lifted del is brighter than Everforest's red as published. The grey
// ladder is respaced: status, dimmer and subtle sit in even quarters from the
// lifted dim up to body (fg), so the order holds, all three moving though
// subtle clears on the ground by itself. Bright is derived, the foreground
// moved a fifth of the way to white, since Everforest has no neutral brighter
// than its foreground, and key is the mix of purple and blue. addBg and delBg
// are the ground with 28% of add (green) and of the lifted del. The 256 rungs
// are DistinctRungs' and the sixteen-colour column is the dark table's. The
// figures are in docs/interface/departures.md.
var everforestPalette = ColorTokens{
	Add:     token("#a7c080", "144", "10"),
	Del:     token("#f38a8b", "210", "9"),
	addBg:   token("#4f5c4e", "240", "2"),
	delBg:   token("#644d51", "59", "1"),
	Hunk:    token("#83c092", "108", "14"),
	Accent:  token("#e69875", "174", "11"),
	Info:    token("#7fbbb3", "109", "12"),
	FocusBg: token("#475258", "239", "12"),
	band:    band("#343f44", "237"),
	Dim:     token("#a0aa9e", "247", "8"),
	Dimmer:  token("#bab8a4", "249", "8"),
	Spin:    token("#d699b6", "175", "13"),
	Status:  token("#adb1a1", "248", "8"),
	Bright:  token("#dcd1bb", "187", "15"),
	Subtle:  token("#c6bfa7", "250", "7"),
	Body:    token("#d3c6aa", "181", "7"),
	Code:    token("#dbbc7f", "180", "3"),
	Key:     token("#aaaab4", "145", "12"),
}

// everforestGround is Everforest's bg0, #2d353b and 236, painted by default
// like the dark ground and for the same reason: its band is half of a pair. It
// has no sixteen-colour rung.
var everforestGround = Token{
	trueColor: lipgloss.Color("#2d353b"),
	ansi256:   lipgloss.Color("236"),
	ansi:      lipgloss.NoColor{},
}

// softPalette is shhh's own lower-glare table, not a published one: the dark
// table's jobs on a warm ground (#15130f, band #211e19), with the greys
// shifted toward amber (OKLCH hue 75, chroma 0.018) and brought down so body
// is 9.05:1 on the ground and bright 12.02:1, against the dark table's 12.2
// and 15.6. Every ink still clears 4.5:1 on the ground and on the band. The
// signal inks are the dark table's, lowered by 6% in lightness, 15% in chroma
// and nudged 6 degrees toward amber, then lifted (LiftToAA) where that left
// one short. The grey ladder is body and bright from those two ratios, dim at
// about 5.2:1, and status, dimmer and subtle in even quarters between dim and
// body. addBg and delBg are the ground with 28% of add and del. The 256 rungs
// are DistinctRungs' and the sixteen-colour column is the dark table's. It is
// a preference for a reader who finds the dark table's whites harsh. The
// figures are in docs/interface/departures.md.
var softPalette = ColorTokens{
	Add:     token("#74c153", "107", "10"),
	Del:     token("#e36150", "167", "9"),
	addBg:   token("#304422", "236", "2"),
	delBg:   token("#4f2921", "237", "1"),
	Hunk:    token("#66c5be", "79", "14"),
	Accent:  token("#e7a332", "179", "11"),
	Info:    token("#6b7ee5", "68", "12"),
	FocusBg: token("#4b4660", "239", "12"),
	band:    band("#211e19", "234"),
	Dim:     token("#8f877c", "102", "8"),
	Dimmer:  token("#a69e93", "247", "8"),
	Spin:    token("#e85f94", "168", "13"),
	Status:  token("#9a9287", "246", "8"),
	Bright:  token("#d7cfc3", "252", "15"),
	Subtle:  token("#b1a99e", "248", "7"),
	Body:    token("#bcb4a9", "249", "7"),
	Code:    token("#c1a37f", "144", "3"),
	Key:     token("#8782a4", "103", "12"),
}

// softGround is the soft table's warm near-black, #15130f and 233, painted by
// default like the dark ground: a warm ground of its own is the point. It has
// no sixteen-colour rung.
var softGround = Token{
	trueColor: lipgloss.Color("#15130f"),
	ansi256:   lipgloss.Color("233"),
	ansi:      lipgloss.NoColor{},
}

// The theme names, which are what `/ui theme` takes and what appearance.theme
// holds. ThemeAuto is the one that is not a table: it is whichever of dark and
// light matches the ground the terminal reported, and it is the default,
// because a terminal that never answers keeps the table the product has
// always had.
const (
	ThemeAuto  = "auto"
	ThemeDark  = "dark"
	ThemeLight = "light"
	ThemeCharm = "charm"
	// ThemeHighContrast is the one word with a hyphen in it, which is why a
	// name in theme.toml is a quoted string.
	ThemeHighContrast = "high-contrast"
	ThemeColorblind   = "colorblind"
	// ThemeCatppuccinMocha is Catppuccin's Mocha flavour, a brand theme.
	ThemeCatppuccinMocha = "catppuccin-mocha"
	// ThemeDracula is the Dracula palette, a brand theme.
	ThemeDracula = "dracula"
	// ThemeTokyoNight is Tokyo Night's night variant, a brand theme.
	ThemeTokyoNight = "tokyo-night"
	// ThemeGruvboxDark is Gruvbox Dark, medium contrast, a brand theme.
	ThemeGruvboxDark = "gruvbox-dark"
	// ThemeNord is Nord, a brand theme.
	ThemeNord = "nord"
	// ThemeOneDark is One Dark, a brand theme.
	ThemeOneDark = "one-dark"
	// ThemeGruvboxLight is Gruvbox Light, medium contrast, a brand theme on
	// its own cream ground.
	ThemeGruvboxLight = "gruvbox-light"
	// ThemeEverforest is Everforest Dark, medium contrast, a brand theme.
	ThemeEverforest = "everforest"
	// ThemeSoft is shhh's own lower-glare table: the dark table's jobs on a
	// warm ground, with body and bright brought down. A preference, not an
	// accessibility fix.
	ThemeSoft = "soft"
)

// theme is one shipped table and the ground it was chosen against. The table
// is the whole of the theme — PaletteSize tokens, no more, so a surface cannot
// reach for a colour a theme forgot to bring — and the ground is beside it
// rather than in it because no surface draws with it: it is what the screen
// is painted with where the screen is painted (GroundColor), and the
// terminal's own otherwise.
type theme struct {
	tokens ColorTokens
	ground Token
}

// themes is every table that ships. A theme is added by adding a row here and
// a word to ThemeNames; nothing else in the product knows how many there are.
var themes = map[string]theme{
	ThemeDark:  {fullPalette, darkGround},
	ThemeLight: {LightPalette, token("#ffffff", "231", "15")},
	ThemeCharm: {charmPalette, tone(charmtone.Pepper, "235", "0")},

	ThemeHighContrast: {highContrastPalette, highContrastGround},
	ThemeColorblind:   {colorblindPalette, darkGround},

	ThemeCatppuccinMocha: {catppuccinMochaPalette, catppuccinMochaGround},
	ThemeDracula:         {draculaPalette, draculaGround},
	ThemeTokyoNight:      {tokyoNightPalette, tokyoNightGround},
	ThemeGruvboxDark:     {gruvboxDarkPalette, gruvboxDarkGround},
	ThemeNord:            {nordPalette, nordGround},
	ThemeOneDark:         {oneDarkPalette, oneDarkGround},
	ThemeGruvboxLight:    {gruvboxLightPalette, gruvboxLightGround},
	ThemeEverforest:      {everforestPalette, everforestGround},
	ThemeSoft:            {softPalette, softGround},
}

// darkGround is the design system's screen, #0f1117, and 233 for it at 256
// colours: the ground the band was chosen against, so a card on it is the
// catalogue's pair, #1c1c1c on #0f1117, rather than a band on whatever the
// terminal's own ground happens to be. It has no sixteen-colour rung, for
// the band's own reason turned round: sixteen colours has no band to stand
// off a ground, and painting the theme's black would replace the reader's
// ground with a colour their theme chose for text, which is often not the
// one it chose for the screen.
var darkGround = Token{
	trueColor: lipgloss.Color("#0f1117"),
	ansi256:   lipgloss.Color("233"),
	ansi:      lipgloss.NoColor{},
}

// highContrastGround is black, #000000 and 16, painted by default like the
// dark ground and for the same reason: its band is half of a pair. It has no
// sixteen-colour rung, for the dark ground's reason.
var highContrastGround = Token{
	trueColor: lipgloss.Color("#000000"),
	ansi256:   lipgloss.Color("16"),
	ansi:      lipgloss.NoColor{},
}

// ThemeNames is the words a reader may choose between, auto first because it
// is the default and the one that needs no decision.
func ThemeNames() []string {
	return []string{ThemeAuto, ThemeDark, ThemeLight, ThemeCharm, ThemeHighContrast, ThemeColorblind, ThemeCatppuccinMocha, ThemeDracula, ThemeTokyoNight, ThemeGruvboxDark, ThemeNord, ThemeOneDark, ThemeGruvboxLight, ThemeEverforest, ThemeSoft}
}

var (
	// themeName is what was asked for, which is not always what is drawn:
	// mono outranks it and auto resolves through the ground below.
	themeName = ThemeAuto
	// lightGround is what the terminal said about its own background. False
	// until it answers, which is the same answer as a dark terminal — and
	// deliberately so, since the table that stands while nobody has answered
	// should be the one that was right for every terminal before the
	// question was asked.
	lightGround bool
	// paintGround is the reader's answer to the switch, where it departs
	// from the theme's own default; groundDefault until then. See
	// GroundColor.
	paintGround = groundDefault
)

// groundAnswer is the switch's state: no answer, so the theme's own default
// stands, or the reader's on or off.
type groundAnswer int

const (
	groundDefault groundAnswer = iota
	groundOn
	groundOff
)

// ThemeName is the theme that was asked for, by name.
func ThemeName() string { return themeName }

// ResolvedTheme is the table that is drawn for it: the name itself, or for
// auto the table the ground chose.
func ResolvedTheme() string { return resolveTheme(themeName) }

// SetTheme swaps the table every surface draws with, through the same door
// SetMono uses. An unknown name is refused and nothing changes: a themes
// table that silently fell back would leave the reader looking at the old
// colours and reading their own configuration to find out why.
//
// Mono outranks it. A theme asked for while mono is on is remembered and
// takes effect when mono is turned off, which is the same bargain the full
// palette has always had.
func SetTheme(name string) error {
	if name == "" {
		name = ThemeAuto
	}
	if _, ok := themes[resolveTheme(name)]; !ok {
		return fmt.Errorf("unknown theme %q (%s)", name, strings.Join(ThemeNames(), ", "))
	}
	if name == themeName {
		return nil
	}
	themeName = name
	if !mono {
		swapPalette(activeTokens())
	}
	return nil
}

// SetGround records what the terminal said its own background is and reports
// whether the palette moved because of it — which it does only under the auto
// theme, and only when the answer is new. A host that draws from a cache
// invalidates it on true.
//
// A terminal is asked once and may answer more than once (a re-attach, a
// theme changed under a running session), so this is idempotent rather than
// one-shot.
func SetGround(dark bool) bool {
	if lightGround == !dark {
		return false
	}
	lightGround = !dark
	if mono || themeName != ThemeAuto {
		return false
	}
	swapPalette(activeTokens())
	return true
}

// PaletteForGround is the table that would be drawn if the terminal's
// background were dark or light. Under the auto theme that is the table the
// ground chooses; under mono or a theme asked for by name the ground has no
// say, and it is the live palette. A page drawn before any terminal has been
// asked (the help text) takes both rungs from here and lets its own writer
// pick one.
func PaletteForGround(dark bool) ColorTokens {
	if mono || themeName != ThemeAuto {
		return Palette
	}
	name := ThemeLight
	if dark {
		name = ThemeDark
	}
	return withOverrides(themes[name].tokens, overrides)
}

// PaintGround turns the theme's own background on or off for the whole
// screen, and reports whether that changed anything. An answer that is the
// theme's own default is no answer at all, so the default stands again for
// whichever theme comes next. See GroundColor for why it is a switch.
func PaintGround(on bool) bool {
	changed := on != GroundPainted()
	switch {
	case on == groundPaintedByDefault():
		paintGround = groundDefault
	case on:
		paintGround = groundOn
	default:
		paintGround = groundOff
	}
	return changed
}

// GroundPainted reports whether the screen is painted with the theme's
// background rather than left on the terminal's own.
func GroundPainted() bool {
	switch paintGround {
	case groundOn:
		return true
	case groundOff:
		return false
	}
	return groundPaintedByDefault()
}

// groundPaintedByDefault is the theme's own answer: the dark table paints
// its ground, as does the high-contrast one, and the rest leave the
// terminal's. See GroundColor.
func groundPaintedByDefault() bool {
	switch resolveTheme(themeName) {
	case ThemeDark, ThemeHighContrast, ThemeColorblind, ThemeCatppuccinMocha, ThemeDracula, ThemeTokyoNight, ThemeGruvboxDark, ThemeNord, ThemeOneDark, ThemeGruvboxLight, ThemeEverforest, ThemeSoft:
		return true
	}
	return false
}

// GroundColor is the colour the whole screen is painted with, or nil for the
// terminal's own.
//
// The dark table, and the high-contrast one on pure black, paint their
// ground unless the reader turns it off, because the band is half of a
// pair: the design draws a card's band #1c1c1c on the
// screen #0f1117, and a band laid on a ground the binary does not control is
// whatever that ground makes of it — the band's own grey on a terminal whose
// background is #1c1c1c, which is no card at all. A step off the ground would
// be a different card on every terminal; painting the ground is the one way
// the pair is the pair. The light and CharmTone tables leave the terminal's
// own unless asked: the terminal's background belongs to the reader and to
// every other program on that screen, and those bands were chosen as a step
// off their grounds rather than as half of a pair the catalogue draws.
// See docs/interface/principles.md#a-colour-is-three-values-and-a-ground.
//
// Under mono there is nothing to paint: a third shade is exactly what two
// greys have given up. A profile with no rung for the ground — the dark
// ground at sixteen colours, any ground with no colour at all — paints
// nothing either.
func GroundColor() color.Color {
	if !GroundPainted() || mono {
		return nil
	}
	c := groundWithOverrides(themes[resolveTheme(themeName)].ground, overrides).Color()
	if c == nil || c == (lipgloss.NoColor{}) {
		return nil
	}
	return c
}

// resolveTheme is the table a name names. Everything but auto names itself.
func resolveTheme(name string) string {
	if name != ThemeAuto {
		return name
	}
	if lightGround {
		return ThemeLight
	}
	return ThemeDark
}

// activeTokens is the token set the current theme resolves to, ignoring mono
// — SetMono owns that question and asks this one on the way back out. The
// theme file's overrides (override.go) are laid on it here, so every door that
// chooses a table keeps them, and mono, which never asks, outranks them.
func activeTokens() ColorTokens {
	return withOverrides(themes[resolveTheme(themeName)].tokens, overrides)
}

// swapPalette installs a token set and rebuilds every derived style, here and
// in every host that registered with OnPaletteChange. It is the one door:
// mono, the theme, the terminal's own ground and the colour profile all reach
// the styles through it, so a swap can never rebuild half the product.
func swapPalette(p ColorTokens) {
	Palette = p
	applyPalette()
	for _, fn := range paletteHooks {
		fn()
	}
}

// profile is the colour profile every token resolves against: what the
// terminal shhh is drawing on can actually show. It is detected once, from
// stdout and the environment, and is the same value the program hands Bubble
// Tea, so the writer downsampling on the way out has nothing left to do.
//
// It is a package var rather than a field because the palette it belongs to
// is one too (Palette, above), and for the same reason: the components
// contract is View(width) string, which leaves nowhere to thread a
// theme through. Both are swapped through the same door, applyPalette.
var profile = detectProfile(os.Stdout, os.Environ())

// detectProfile settles the profile for one output and environment. shhh's
// reading of NO_COLOR is stricter than colorprofile's — any non-empty value,
// not a parseable truth, which is what no-color.org actually asks for — and
// TERM=dumb means the same thing here, so both land on ASCII: no colour at
// all, bold and glyphs intact.
func detectProfile(out io.Writer, environ []string) colorprofile.Profile {
	p := colorprofile.Detect(out, environ)
	if monoFromEnviron(environ) && p > colorprofile.ASCII {
		p = colorprofile.ASCII
	}
	return p
}

// Profile is the colour profile the palette is resolving against. The program
// reads it to tell Bubble Tea what it is already drawing for.
func Profile() colorprofile.Profile { return profile }

// DetectProfile settles the profile for a stream other than the one the
// palette was built against — the plain-text reports, which are written to
// whichever stream a command was handed and may be a pipe while stdout is a
// terminal. It is exported so those reports read NO_COLOR exactly the way the
// palette does rather than the way colorprofile does on its own.
func DetectProfile(out io.Writer, environ []string) colorprofile.Profile {
	return detectProfile(out, environ)
}

// SetProfile re-resolves every style against a different profile. It is the
// same door SetMono uses — a token is a colour and a profile together, and
// changing either means the derived styles are stale.
func SetProfile(p colorprofile.Profile) {
	if p == profile {
		return
	}
	profile = p
	swapPalette(Palette)
}

// Color is the rung of the token the profile can show — the one value a
// lipgloss.Style can hold, picked at the moment the styles are built. A
// profile with no colour to give returns lipgloss's NoColor, which a Style
// draws by leaving the colour out of the escape entirely rather than by
// writing a default.
//
// It is a method rather than a package function because every host builds its
// own Styles from these tokens (chat, browse, the generate UI) and reads them
// the same way: p.Info.Color() is the token and the profile in one place.
func (t Token) Color() color.Color {
	return lipgloss.Complete(profile)(t.ansi, t.ansi256, t.trueColor)
}

// styles is the derived style set: one populated value per theme, built by
// newStyles from the token set and nothing else. Every style this package
// draws with is a field on it, so a theme is a struct to build rather than a
// list of globals to remember to rebuild — which is what the seven
// applyXStyles functions were (Finding 2).
//
// The fields are grouped the way the design doc groups them, and the group
// comments are the argument for the assignment; the palette is the table they
// answer to.
type styles struct {
	// shared is the one-colour set the other packages read (Shared). The
	// fields below that carry one colour alias it, so a colour written once
	// is one style, not a copy per name.
	shared SharedStyles

	border   lipgloss.Style
	headline lipgloss.Style
	// hint is what a surface says about itself — the keys it offers, the fold
	// markers under a truncated list, the note under a viewer. It is dim and
	// upright: italic means quoted model output, and chrome is the product's
	// own voice, so it wears the grey and nothing else. That leaves hint and
	// dim the same tone, and the two names still say different things — a
	// hint answers "what can I do here", dim is a rung on the grey scale.
	hint     lipgloss.Style
	warn     lipgloss.Style
	shield   lipgloss.Style
	dim      lipgloss.Style
	dimmer   lipgloss.Style
	status   lipgloss.Style
	body     lipgloss.Style
	bright   lipgloss.Style
	accent   lipgloss.Style
	info     lipgloss.Style
	key      lipgloss.Style // a key this surface will answer, and nothing else
	err      lipgloss.Style
	spinText lipgloss.Style

	// The reading cursor: the row it sits on is lit, and the pointer
	// that names it stays outside the highlight.
	//
	// focusRow names its foreground rather than letting the lit row inherit
	// one. Left unset it is the terminal's own default, which is a colour the
	// palette never issued: on half the terminals in use it reads brighter
	// than the bright token beside it, so the row the keyboard is on was the
	// one row on screen whose text came from outside the palette
	// (docs/interface/principles.md#one-grid).
	focusRow     lipgloss.Style
	litText      lipgloss.Style
	focusPointer lipgloss.Style

	// The diff body: the kind's colour, the intraline background tints,
	// and the context lines the tints sit between.
	add     lipgloss.Style
	del     lipgloss.Style
	addEmph lipgloss.Style
	delEmph lipgloss.Style
	hunk    lipgloss.Style
	context lipgloss.Style

	// The filter row: what has been typed reads bright against the card. The
	// run of an option the query named is bold — the one emphasis that costs
	// no colour and survives mono — and it is not a style of its own: bold is
	// added to whatever tone the row is already in, because a bold run
	// rendered inside a coloured one ends in a reset and takes the rest of
	// the label out with it (emphasizeMatch).
	queryText lipgloss.Style

	// The scroll gutter's thumb: chrome like every other faint mark on the
	// frame, and the only thing drawn in that column. It is a shape, not a
	// measurement.
	scrollThumb lipgloss.Style

	// The working label's sweep: the crest of the light that runs
	// along a label in motion, over a base of Spin. It is the second rung of
	// a two-rung ramp and not a colour of its own — under mono it is the same
	// grey as the base, which is how the sweep goes away.
	animCrest lipgloss.Style

	// The text fields, in the two style records bubbles hands out. A field
	// paints itself from a table of its own, so the only way the palette
	// reaches one is to give it that table; left alone it keeps a set of
	// literal 256 indices chosen for one ground, which is a surface reaching
	// outside the palette
	// (docs/interface/principles.md#a-colour-is-three-values-and-a-ground).
	textArea  textarea.Styles
	textInput textinput.Styles
}

// sty is the live style set, rebuilt by applyPalette whenever the theme or
// the profile is swapped. It is a var rather than a value threaded through
// View(width) because that signature is the components contract, and
// the v2 migration did not change it: v2 moved the renderer out of the Style,
// which is what made a resolved profile something this package has to own
// , but it left the catalog's own contract alone.
var sty = newStyles(Palette)

// SharedStyles is the one-colour styles every package draws with: a style that
// is only a token's foreground. This package builds them once per palette swap
// and the hosts (chat, the generate UI, markdown) read them rather than
// writing the same NewStyle call again, keeping only the styles that carry more
// than one colour or an attribute of their own. A hint is Dim and upright; the
// two names say different things and are the same value.
type SharedStyles struct {
	Border lipgloss.Style
	Hint   lipgloss.Style
	Dim    lipgloss.Style
	Dimmer lipgloss.Style
	Status lipgloss.Style
	Body   lipgloss.Style
	Bright lipgloss.Style
	Accent lipgloss.Style
	Info   lipgloss.Style
	Key    lipgloss.Style
	Add    lipgloss.Style
	Del    lipgloss.Style
	Spin   lipgloss.Style
	Subtle lipgloss.Style
	Code   lipgloss.Style
}

// Shared is the live shared set, rebuilt by applyPalette before any host's
// OnPaletteChange callback runs, so a host reading it in its callback sees the
// palette that was just installed.
var Shared = sty.shared

// styleBuilds counts newStyles calls; a palette swap must make exactly one.
var styleBuilds int

func newShared(p ColorTokens) SharedStyles {
	fg := func(t Token) lipgloss.Style { return lipgloss.NewStyle().Foreground(t.Color()) }
	return SharedStyles{
		Border: fg(p.Dim), Hint: fg(p.Dim), Dim: fg(p.Dim), Dimmer: fg(p.Dimmer),
		Status: fg(p.Status), Body: fg(p.Body), Bright: fg(p.Bright),
		Accent: fg(p.Accent), Info: fg(p.Info), Key: fg(p.Key),
		Add: fg(p.Add), Del: fg(p.Del), Spin: fg(p.Spin),
		Subtle: fg(p.Subtle), Code: fg(p.Code),
	}
}

// newStyles builds the whole style set from one token set. It reads its
// argument and no global, so a theme can be rendered in a test without
// swapping the one the session is using.
func newStyles(p ColorTokens) styles {
	styleBuilds++
	t := newShared(p)
	return styles{
		shared: t,

		border:   t.Border,
		headline: lipgloss.NewStyle().Bold(true).Foreground(p.Info.Color()),
		hint:     t.Hint,
		warn:     t.Del,
		shield:   t.Status,
		dim:      t.Dim,
		dimmer:   t.Dimmer,
		status:   t.Status,
		body:     t.Body,
		bright:   t.Bright,
		accent:   t.Accent,
		info:     t.Info,
		key:      t.Key,
		err:      t.Del,
		spinText: t.Spin,

		focusRow:     lipgloss.NewStyle().Bold(true).Foreground(p.Bright.Color()).Background(p.FocusBg.Color()),
		litText:      lipgloss.NewStyle().Foreground(p.Bright.Color()).Background(p.FocusBg.Color()),
		focusPointer: t.Info,

		add:     t.Add,
		del:     t.Del,
		addEmph: lipgloss.NewStyle().Foreground(p.Add.Color()).Background(p.addBg.Color()),
		delEmph: lipgloss.NewStyle().Foreground(p.Del.Color()).Background(p.delBg.Color()),
		hunk:    lipgloss.NewStyle().Foreground(p.Hunk.Color()),
		context: t.Dimmer,

		queryText: t.Bright,

		// One token, the same Dim the frame's own rules are drawn in: the
		// gutter is chrome, and it has nothing in its column to be told apart
		// from, so a second rung would be a distinction with nothing on the
		// other side of it. What the mark says is said by its stroke and its
		// length, both of which survive a terminal with no colour at all.
		scrollThumb: t.Dim,

		animCrest: t.Bright,

		textArea:  textAreaStyles(p, t),
		textInput: textInputStyles(p, t),
	}
}

// textAreaStyles is the multi-line field's table. What has been typed is
// body text, the placeholder and the per-line prompt are chrome, and a run
// covered by a selection takes the same background every other selected run
// in the product takes.
//
// Nothing is lit behind the text. Bubbles paints the caret's own row and the
// rows past the end of the buffer on backgrounds of its own, and this
// interface says where the keyboard is with a labelled rail and a pointer
// instead
// (docs/interface/principles.md#a-key-is-inert-until-its-surface-holds-the-keyboard)
// — a second, fainter highlight under the caret would be a third thing
// saying it, in a colour no token issued. So the caret's row is body text
// like every other row, and the rows past the end are left alone entirely:
// bubbles fills them with spaces, and a foreground on whitespace is an
// escape written for nothing.
//
// One table serves focused and blurred alike. Every surface that holds a
// field either draws it only while it has the keyboard or echoes it as plain
// text when it does not, so a dimmer blurred table would be a colour making
// a distinction the surface has already made in words.
func textAreaStyles(p ColorTokens, t SharedStyles) textarea.Styles {
	state := textarea.StyleState{
		Base:        lipgloss.NewStyle(),
		Text:        t.Body,
		Placeholder: t.Dim,
		Prompt:      t.Dim,
		Selection:   lipgloss.NewStyle().Background(p.FocusBg.Color()),
		// No field shhh builds shows line numbers (input.go), so neither of
		// these draws. They are written anyway, because a token is cheaper
		// than a field that turns them on and arrives in grey 249.
		LineNumber:       t.Dim,
		CursorLineNumber: t.Dim,
		CursorLine:       t.Body,
		EndOfBuffer:      lipgloss.NewStyle(),
	}
	return textarea.Styles{Focused: state, Blurred: state, Cursor: fieldCursor(p)}
}

// textInputStyles is the one-line field's table, the same assignments over
// the smaller record. A suggestion is chrome for the same reason a
// placeholder is: neither is text the reader typed.
func textInputStyles(p ColorTokens, t SharedStyles) textinput.Styles {
	state := textinput.StyleState{
		Text:        t.Body,
		Placeholder: t.Dim,
		Suggestion:  t.Dim,
		Prompt:      t.Dim,
	}
	return textinput.Styles{Focused: state, Blurred: state, Cursor: cursorStyle(p)}
}

// cursorStyle is the block a field draws where the caret is when it is
// drawing one itself. It is the focus background, which is the token the
// cursor block has always been. The shape and the blink are bubbles' own
// defaults, which are the terminal's conventions and not a colour decision.
func cursorStyle(p ColorTokens) textinput.CursorStyle {
	return textinput.CursorStyle{Color: p.FocusBg.Color(), Shape: tea.CursorBlock, Blink: MotionAllowed()}
}

// fieldCursor is cursorStyle over the textarea's identical record. The two
// packages declare the same struct rather than sharing one, so the table is
// written once here and converted.
func fieldCursor(p ColorTokens) textarea.CursorStyle {
	c := cursorStyle(p)
	return textarea.CursorStyle{Color: c.Color, Shape: c.Shape, Blink: c.Blink, BlinkSpeed: c.BlinkSpeed}
}

// applyPalette rebuilds this package's styles from the current Palette, and
// drops the animation's prerendered frames with them (anim.go) — they are
// styled strings, so a frame kept across a swap is a colour from the theme
// the session just left.
func applyPalette() {
	sty = newStyles(Palette)
	Shared = sty.shared
	clearAnimCache()
}
