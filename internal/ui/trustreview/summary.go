package trustreview

import (
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/rfizzle/shhh/internal/diff"
	"github.com/rfizzle/shhh/internal/trust"
	"github.com/rfizzle/shhh/internal/ui/components"
)

// The summary is the review's first screen: the question, the checkout, that
// nothing has loaded, and one row per kind saying what the kind does. The
// files are one level down, so the question can be answered at a glance and
// looked at closer only by choice
// (docs/interface/surfaces.md#the-trust-review).

// The summary's columns: the pointer and the dot before the kind, and the
// gap between columns. The dot is a column of its own so it can carry
// whether a kind is taken without moving anything beside it.
const (
	summaryLead = 6
	summaryGap  = 3
	// wordsRoom is the narrowest the words column is let get before the words
	// go under the row instead.
	wordsRoom = 12
)

// summary is the whole of the first screen above the key row.
func (s *Screen) summary(width int) []string {
	r := s.Reading
	out := []string{s.title(width), ""}
	out = append(out, wrapRows("Nothing it declares has loaded yet.", width)...)
	if line := serversLine(r); line != "" {
		out = append(out, wrapRows(line, width)...)
	}
	out = append(out, "")
	if len(r.Groups) == 0 {
		return append(out, paint(components.Palette.Dim, components.Clip("nothing to review", width)), "")
	}
	cols := s.columns(width)
	blocks := make([][]string, len(r.Groups))
	total := 0
	for gi := range r.Groups {
		blocks[gi] = s.kindRows(gi, cols, width)
		total += len(blocks[gi])
	}
	room := 0
	if s.height > 0 {
		room = max(s.height-len(out)-1-max(s.foot, 1), 2)
	}
	if room == 0 || total <= room {
		s.top = 0
		for _, b := range blocks {
			out = append(out, b...)
		}
		return append(out, "")
	}
	// Too many rows for the terminal: a window of whole kinds that keeps the
	// pointer's on screen, and a line counting the kinds outside it.
	room--
	first := min(s.top, s.kind)
	for first < s.kind && rowsIn(blocks[first:s.kind+1]) > room {
		first++
	}
	end := first
	for end < len(blocks) && (end == first || rowsIn(blocks[first:end+1]) <= room) {
		end++
	}
	s.top = first
	for _, b := range blocks[first:end] {
		out = append(out, b...)
	}
	fold := plural(len(blocks)-end, "more kind") + " below"
	if first > 0 {
		fold = strconv.Itoa(first) + " above · " + fold
	}
	return append(out, paint(components.Palette.Status, components.Clip(fold, width)), "")
}

// serversLine is the one sentence the review adds where a language server is
// on the machine: an answer here also lets it start, and it runs what the
// checkout's build files name. It is a sentence and not a kind's row because
// there is no file to open and nothing in it is fingerprinted. Nothing where
// no server was named.
// See docs/capabilities/approvals-and-safety.md#a-language-server-starts-only-in-a-trusted-checkout.
func serversLine(r Reading) string {
	if len(r.Servers) == 0 {
		return ""
	}
	names := r.Servers[0]
	if n := len(r.Servers); n > 1 {
		names = strings.Join(r.Servers[:n-1], ", ") + " and " + r.Servers[n-1]
	}
	verb, lead := "it runs", "Trusting also lets "
	if !r.Untrusted {
		lead = "Accepting also lets "
	}
	if len(r.Servers) > 1 {
		verb = "they run"
	}
	return lead + names + " start here; " + verb + " what its build files name."
}

func rowsIn(blocks [][]string) int {
	n := 0
	for _, b := range blocks {
		n += len(b)
	}
	return n
}

// title is the question on the left and the checkout on the right, the
// checkout's path giving up its front first.
func (s *Screen) title(width int) string {
	r := s.Reading
	q := "Trust this checkout?"
	if !r.Untrusted {
		q = plural(r.Files(), "file") + " changed since you trusted this checkout"
	}
	room := width - lipgloss.Width(q) - 2
	if room < 4 {
		return paint(components.Palette.Bright, components.Clip(q, width))
	}
	path := components.ClipLeft(cleanField(r.Root), room)
	return paint(components.Palette.Bright, q) + strings.Repeat(" ", width-lipgloss.Width(q)-lipgloss.Width(path)) +
		paint(components.Palette.Dim, path)
}

// summaryColumns is how wide the summary's columns are: the kind's name, the
// middle (a count of files, or what moved), and the line counts a changed
// checkout carries where a copy was kept.
type summaryColumns struct {
	kind, mid, counts int
	// path caps a changed file's path, which gives up its front.
	path int
}

func (s *Screen) columns(width int) summaryColumns {
	var c summaryColumns
	numbers := 0
	for _, g := range s.Reading.Groups {
		c.kind = max(c.kind, lipgloss.Width(string(g.Kind)))
		numbers = max(numbers, len(strconv.Itoa(g.Count())))
		if !s.Reading.Untrusted {
			c.mid = max(c.mid, lipgloss.Width(movedWhat(g)))
			if a, d, ok := lineCounts(g); ok {
				c.counts = max(c.counts, lipgloss.Width(countWords(a, d)))
			}
		}
	}
	if s.Reading.Untrusted {
		// " 1 file " and "12 files" end in the same place.
		c.mid = numbers + 1 + len("files")
		return c
	}
	fixed := summaryLead + c.kind + summaryGap + summaryGap
	if c.counts > 0 {
		fixed += c.counts + summaryGap
	}
	// The path is what a changed row is read for, so the words wrap before
	// the path gives up its front.
	c.path = max(min(c.mid, width-fixed-wordsRoom-4), 10)
	c.mid = min(c.mid, c.path)
	return c
}

// movedWhat is a changed kind's middle column: the file that moved, where
// one did, and how many where several did.
func movedWhat(g Group) string {
	if len(g.Files) == 1 && g.More == 0 {
		return cleanField(g.Files[0].Rel)
	}
	return plural(g.Count(), "file")
}

// kindRows is one kind on the summary: its row, and under it one line of
// warning where it has one. A kind that does not load says so on its row,
// with the reason wrapped rather than cut.
func (s *Screen) kindRows(gi int, c summaryColumns, width int) []string {
	g := s.Reading.Groups[gi]
	lead := "    "
	if gi == s.kind {
		lead = "  " + paint(components.Palette.Info, "❯") + " "
	}
	dot := components.Palette.Info
	if g.NotLoaded {
		dot = components.Palette.Dim
	}
	row := lead + paint(dot, "●") + " " + padRight(string(g.Kind), c.kind) + strings.Repeat(" ", summaryGap)
	if s.Reading.Untrusted {
		noun := "files"
		if g.Count() == 1 {
			noun = "file"
		}
		row += components.PadLeft(strconv.Itoa(g.Count()), c.mid-1-len("files")) + " " + padRight(noun, len("files"))
	} else {
		row += padRight(components.ClipLeft(movedWhat(g), c.path), c.mid)
		if c.counts > 0 {
			counts := ""
			if a, d, ok := lineCounts(g); ok {
				counts = paint(components.Palette.Add, "+"+strconv.Itoa(a)) + " " + paint(components.Palette.Del, "−"+strconv.Itoa(d))
			}
			row += strings.Repeat(" ", summaryGap) + padRight(counts, c.counts)
		}
	}
	row += strings.Repeat(" ", summaryGap)
	words, tone := does(g), components.Palette.Body
	if g.NotLoaded {
		words, tone = "⚠ does not load: "+whyNot(g), components.Palette.Accent
	}
	at := lipgloss.Width(row)
	var out []string
	if width-at < wordsRoom {
		out = append(out, components.Clip(strings.TrimRight(row, " "), width))
		for _, l := range wrapWhole(words, width-summaryLead) {
			out = append(out, strings.Repeat(" ", summaryLead)+paint(tone, l))
		}
	} else {
		for i, l := range wrapWhole(words, width-at) {
			if i == 0 {
				out = append(out, row+paint(tone, l))
				continue
			}
			out = append(out, strings.Repeat(" ", at)+paint(tone, l))
		}
	}
	if w := groupWarnings(g); len(w) > 0 {
		line := w[0]
		if len(w) > 1 {
			line = strconv.Itoa(len(w)) + " warnings · " + line
		}
		out = append(out, components.Clip(strings.Repeat(" ", summaryLead)+noteRow(line), width))
	}
	return out
}

// wrapWhole wraps text between words into rows no wider than width, and
// breaks a word wider than a row rather than leaving it to be clipped: a
// reason is read whole.
func wrapWhole(text string, width int) []string {
	width = max(width, 1)
	var out []string
	for _, l := range components.Wrap(text, width) {
		if lipgloss.Width(l) <= width {
			out = append(out, l)
			continue
		}
		out = append(out, strings.Split(ansi.Hardwrap(l, width, true), "\n")...)
	}
	return out
}

// does is what a kind does, in the fewest words that are true of it, from
// what its files declare: what runs a command counts the commands, a server
// list counts the programs it starts and the servers it reaches, settings
// count their keys, agent profiles the agents they define, and the rest is
// text the model reads. A file that is gone adds nothing, and a kind whose
// files are all gone says so.
func does(g Group) string {
	var commands, programs, servers, keyCount, agents, live int
	for _, f := range g.Files {
		if f.Mark == MarkRemoved {
			continue
		}
		live++
		for _, e := range f.Entries {
			commands += e.Commands
			switch {
			case e.Runs:
				programs++
			case e.Remote:
				servers++
			}
			if e.Key {
				keyCount++
			}
		}
		if g.Kind == trust.KindAgents {
			agents += len(f.Entries)
		}
	}
	if live == 0 && g.More == 0 {
		return "removed"
	}
	switch g.Kind {
	case trust.KindHooks, trust.KindGate, trust.KindToolchain, trust.KindProfile:
		return "runs " + plural(commands, "command")
	case trust.KindServers:
		var parts []string
		if programs > 0 || servers == 0 {
			parts = append(parts, "starts "+plural(programs, "program"))
		}
		if servers > 0 {
			parts = append(parts, "reaches "+plural(servers, "server"))
		}
		return strings.Join(parts, ", ")
	case trust.KindSettings:
		return plural(keyCount, "key")
	case trust.KindAgents:
		if agents > 0 {
			return "defines " + plural(agents, "agent")
		}
	}
	return "text the model reads"
}

// whyNot is why a kind does not load: the walk's bound, and the refusal of
// each file in it, in the sentence the start screen uses.
func whyNot(g Group) string {
	var why []string
	if g.Capped {
		why = append(why, cappedReason())
	}
	for _, f := range g.Files {
		if f.Refused != "" {
			why = append(why, cleanField(f.Refused))
		}
	}
	if len(why) == 0 {
		return "trust refuses a path in it"
	}
	return strings.Join(why, "; ")
}

// groupWarnings is every warning a kind's files carry, and that it lists
// fewer files than it holds; a kind's not loading is said on its row.
func groupWarnings(g Group) []string {
	var out []string
	for i := range g.Files {
		out = append(out, g.Files[i].warnings()...)
	}
	if g.More > 0 {
		out = append(out, plural(g.More, "file")+" counted and not listed, so the review cannot accept them")
	}
	return out
}

// warnings is what a file warns about: why it was not read or will not
// parse, a command it runs that is a file trust does not cover, a setting
// the checkout may not set. A refusal is not among them: it stops the whole
// kind, and the kind's row says so.
func (f *File) warnings() []string {
	var out []string
	if f.Problem != "" && f.Refused == "" && f.Mark != MarkRemoved {
		out = append(out, f.Problem)
	}
	for _, e := range f.Entries {
		switch {
		case e.Note != "":
			out = append(out, e.Note)
		case e.Warns:
			out = append(out, e.Text)
		}
	}
	return out
}

// warned is whether the file is one enter on the summary opens rather than
// accepting: it carries a warning, or it keeps its kind from loading.
func (f *File) warned() bool { return f.Refused != "" || len(f.warnings()) > 0 }

// lineCounts is the lines a changed kind added and removed against the kept
// copy, where every file in it has one to compare.
func lineCounts(g Group) (add, del int, ok bool) {
	if len(g.Files) == 0 || g.More > 0 {
		return 0, 0, false
	}
	for _, f := range g.Files {
		switch {
		case f.Link != "" || f.was == nil:
			return 0, 0, false
		case f.Mark == MarkRemoved:
			del += lineCount(f.was)
		case f.Mark == MarkChanged && !f.NoBefore && f.now != nil:
			before, _ := rawShown(f.was)
			after, _ := rawShown(f.now)
			for _, h := range diff.Compute(before, after) {
				for _, l := range h.Lines {
					switch l.Kind {
					case diff.Add:
						add++
					case diff.Del:
						del++
					}
				}
			}
		default:
			return 0, 0, false
		}
	}
	return add, del, true
}

func lineCount(data []byte) int {
	text, _ := rawShown(data)
	if text == "" {
		return 0
	}
	return strings.Count(text, "\n") + 1
}

func countWords(add, del int) string { return "+" + strconv.Itoa(add) + " −" + strconv.Itoa(del) }
