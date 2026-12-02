package trustreview

import (
	"strconv"
	"strings"

	"github.com/rfizzle/shhh/internal/diff"
	"github.com/rfizzle/shhh/internal/ui/components"
)

// wrapMark leads the rows a long line is carried on to: the line goes on,
// nothing was cut.
const wrapMark = "…"

// detail is one file opened: everything it declares, in full, and then the
// change itself where a before was kept, or what would load where none was.
// The rows are every row there is; the caller pages them, and nothing here
// is cut to fit a screen. What is bounded (a file past maxShow) says how
// much it left.
func (s *Screen) detail(f *File, width int) []string {
	var out []string
	if f.Link != "" {
		out = append(out, hardWrap(linkWarning(f.Link), width, "", wrapMark+" ")...)
	}
	if f.Problem != "" {
		out = append(out, hardWrap(f.Problem, width, "", wrapMark+" ")...)
	}
	for _, e := range f.Entries {
		out = append(out, hardWrap(e.Text, width, entryGlyph(e), wrapMark+" ")...)
		if e.Note != "" {
			out = append(out, hardWrap(noteRow(e.Note), width, "  ", "  "+wrapMark+" ")...)
		}
		for _, d := range e.Detail {
			out = append(out, hardWrap(d, width, "    ", "    "+wrapMark+" ")...)
		}
	}
	if len(out) > 0 {
		out = append(out, "")
	}
	if f.Withhold {
		return append(out, paint(components.Palette.Dim, components.Clip("the file itself is not shown: it can hold the values a server or a setting is given, and those are named, never shown", width)))
	}
	switch {
	case f.Link != "":
		return out
	case f.Mark == MarkRemoved && f.was == nil:
		return append(out, s.note("removed · no before kept", width))
	case f.Mark == MarkRemoved:
		out = append(out, s.note("removed · what was accepted:", width))
		return append(out, textRows(f.was, "-", width)...)
	case f.now == nil:
		return out
	case f.Mark == MarkChanged && !f.NoBefore:
		out = append(out, s.note("changed · the change since you accepted it:", width))
		return append(out, diffRows(f.was, f.now, width)...)
	case f.Mark == MarkChanged:
		out = append(out, s.note("changed · no before kept · what would load:", width))
	default:
		out = append(out, s.note("new · what would load:", width))
	}
	return append(out, textRows(f.now, " ", width)...)
}

func (s *Screen) note(words string, width int) string {
	return paint(components.Palette.Info, components.Clip(words, width))
}

// rawShown is the first maxShow bytes of data as they are, and the count of
// bytes past them. Nothing is cleaned here: a change is found in the bytes,
// and each line is cleaned only as it is drawn.
func rawShown(data []byte) (string, int) {
	cut := 0
	if len(data) > maxShow {
		cut, data = len(data)-maxShow, data[:maxShow]
	}
	return strings.TrimSuffix(string(data), "\n"), cut
}

// textRows is a file's text, a sign column first so the rows read as one
// side of a change: every row kept, a long one wrapped behind wrapMark.
func textRows(data []byte, sign string, width int) []string {
	text, cut := rawShown(data)
	var out []string
	for _, l := range strings.Split(text, "\n") {
		out = append(out, signed(cleanLine(l), sign, width)...)
	}
	return append(out, cutRow(cut, width)...)
}

// diffRows is the change from was to now as a unified diff of the raw
// lines, every changed line whole. The cleaning that makes a line safe to
// draw is not one to one — an escape and the mark that stands for it, a tab
// and its spaces — so a changed line can draw the same as the line it
// replaced; that row says so, rather than the change being invisible.
func diffRows(was, now []byte, width int) []string {
	before, cutWas := rawShown(was)
	after, cutNow := rawShown(now)
	var out []string
	for _, h := range diff.Compute(before, after) {
		out = append(out, paint(components.Palette.Hunk, components.Clip(h.Header(), width)))
		drawn := map[diff.Kind]map[string]bool{diff.Add: {}, diff.Del: {}}
		for _, l := range h.Lines {
			if l.Kind != diff.Context {
				drawn[l.Kind][cleanLine(l.Text)] = true
			}
		}
		for _, l := range h.Lines {
			sign, other := " ", diff.Context
			switch l.Kind {
			case diff.Add:
				sign, other = "+", diff.Del
			case diff.Del:
				sign, other = "-", diff.Add
			}
			line := cleanLine(l.Text)
			out = append(out, signed(line, sign, width)...)
			if other != diff.Context && drawn[other][line] {
				out = append(out, paint(components.Palette.Accent, components.Clip(sign+"↑ differs from its pair only in characters shown as marks", width)))
			}
		}
	}
	if len(out) == 0 {
		out = append(out, paint(components.Palette.Dim, components.Clip("the shown text is the same; what moved is past what the review shows", width)))
	}
	return append(out, cutRow(max(cutWas, cutNow), width)...)
}

// signed is one cleaned line behind its sign, painted by it, wrapped behind
// the same sign so a continuation still says which side it is on.
func signed(line, sign string, width int) []string {
	tone := components.Palette.Body
	switch sign {
	case "+":
		tone = components.Palette.Add
	case "-":
		tone = components.Palette.Del
	}
	rows := hardWrap(line, width, sign+" ", sign+wrapMark)
	for i, r := range rows {
		rows[i] = paint(tone, r)
	}
	return rows
}

func cutRow(cut, width int) []string {
	if cut == 0 {
		return nil
	}
	return []string{paint(components.Palette.Dim, components.Clip("… "+strconv.Itoa(cut)+" more bytes past what the review shows; they load with the rest", width))}
}
