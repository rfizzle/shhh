package trustreview

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Everything the review draws from a checkout is somebody else's writing, and
// the review is the one screen that writing must not be able to steer: a
// hook command that clears the line and prints a harmless one in its place,
// a server name whose letters are reordered by a right-to-left override, a
// skill description with a zero-width space between two words that hides a
// difference. So every string read from the checkout passes through here
// before it reaches the terminal, and what would have acted or hidden is
// written out instead of dropped: the escape as ␛ with the rest of its
// sequence left as inert text, any other control or invisible character as
// its code point. A review that silently removed a character would be showing
// the reader a file nobody wrote
// (docs/interface/surfaces.md#the-trust-review).

// escapeMark is the escape character written out; what followed it is text.
const escapeMark = "␛"

// newlineMark stands for a line break inside a field drawn on one row.
const newlineMark = "↵"

// tabStop is the column a tab is expanded to a multiple of.
const tabStop = 4

// maxLineRunes is the longest line kept whole; past it the line is cut and
// says how much was cut. A file of one ten-megabyte line is the case: it is
// read, digested and counted, but no reader is served it a screen at a time.
const maxLineRunes = 2000

// cleanField makes a value meant for one row safe to draw: each line
// cleaned, a carriage return before a break dropped, and each break shown as
// newlineMark rather than starting a row the field does not own. A file's
// text is cleaned a line at a time, as it is drawn, and keeps its carriage
// returns visible: there, a line ending is part of what changed.
func cleanField(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	parts := strings.Split(s, "\n")
	for i, p := range parts {
		parts[i] = cleanLine(p)
	}
	return strings.Join(parts, newlineMark)
}

// cleanLine is one line with no break in it.
func cleanLine(s string) string {
	var b strings.Builder
	col, runes, cut := 0, 0, 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		if runes >= maxLineRunes {
			cut++
			continue
		}
		runes++
		var out string
		switch {
		case r == 0x1b:
			out = escapeMark
		case r == '\t':
			out = strings.Repeat(" ", tabStop-col%tabStop)
		case r == utf8.RuneError && size <= 1:
			out = fmt.Sprintf("<0x%02X>", s[i-size])
		case invisible(r):
			out = fmt.Sprintf("<U+%04X>", r)
		default:
			b.WriteRune(r)
			col++
			continue
		}
		b.WriteString(out)
		col += utf8.RuneCountInString(out)
	}
	if cut > 0 {
		b.WriteString(" … " + strconv.Itoa(cut) + " more characters on this line")
	}
	return b.String()
}

// invisible reports a rune that draws nothing, moves the cursor, or reorders
// what is drawn around it: the C0 and C1 controls, the bidirectional
// embeddings, overrides, isolates and marks, the zero-width characters and
// the word joiner, the soft hyphen, the byte-order mark, the interlinear
// annotation characters and the tag characters that can spell a hidden
// sentence after an emoji.
func invisible(r rune) bool {
	switch {
	case r < 0x20, r == 0x7f, r >= 0x80 && r <= 0x9f:
		return true
	case r == 0x00ad, r == 0x061c, r == 0x115f, r == 0x1160, r == 0x180e:
		return true
	case r >= 0x200b && r <= 0x200f:
		return true
	case r >= 0x2028 && r <= 0x202e:
		return true
	case r >= 0x2060 && r <= 0x206f:
		return true
	case r == 0x3164, r == 0xfeff, r == 0xffa0:
		return true
	case r >= 0xfff9 && r <= 0xfffb:
		return true
	case r >= 0xe0000 && r <= 0xe007f:
		return true
	}
	return false
}
