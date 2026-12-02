package components

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/rfizzle/shhh/internal/diff"
	"github.com/rfizzle/shhh/internal/ui/golden"
)

// withLinks turns file links on against root for one test.
func withLinks(t *testing.T, root string) {
	t.Helper()
	SetLinks(root)
	t.Cleanup(func() { SetLinks("") })
}

func TestFileURL_EncodesWhateverTheFileIsCalled(t *testing.T) {
	withLinks(t, "/work/my proj")
	for _, tc := range []struct {
		path string
		line int
		want string
	}{
		{"a/b.go", 0, "file:///work/my%20proj/a/b.go"},
		{"a/b.go", 12, "file:///work/my%20proj/a/b.go#L12"},
		{"a b.go", 0, "file:///work/my%20proj/a%20b.go"},
		{"a#b.go", 0, "file:///work/my%20proj/a%23b.go"},
		{"100%.txt", 0, "file:///work/my%20proj/100%25.txt"},
		{"q?.txt", 0, "file:///work/my%20proj/q%3F.txt"},
		{"café/日本.go", 0, "file:///work/my%20proj/caf%C3%A9/%E6%97%A5%E6%9C%AC.go"},
		{"/work/my proj/abs.go", 0, "file:///work/my%20proj/abs.go"},
	} {
		got, ok := fileURL(tc.path, tc.line)
		if !ok || got != tc.want {
			t.Errorf("fileURL(%q, %d) = %q, %v; want %q", tc.path, tc.line, got, ok, tc.want)
		}
	}
}

func TestFileURL_NeverLinksWhatItShouldNot(t *testing.T) {
	withLinks(t, "/work")
	for _, path := range []string{
		"", "../etc/passwd", "a/../../x", "/etc/passwd", "/workshop/x",
		"a\x1b]8;;evil\x07b", "a\x07b", "a\nb", "a\x9bb", "a\x7fb", "bad\xffutf8",
	} {
		if got, ok := fileURL(path, 0); ok {
			t.Errorf("fileURL(%q) = %q; want no link", path, got)
		}
	}
	SetLinks("")
	if got, ok := fileURL("a.go", 0); ok {
		t.Errorf("links off: fileURL = %q; want no link", got)
	}
	SetLinks("relative/root")
	if _, ok := fileURL("a.go", 0); ok {
		t.Error("a root that is not absolute must leave links off")
	}
}

// A link adds no column: the same row measures the same, linked or not, at
// every golden width, and its visible text is the unlinked row's.
func TestLinkedRowKeepsItsWidthAtEveryGoldenWidth(t *testing.T) {
	withColorProfile(t, 3)
	row := ActivityRow{Kind: ActivityTool, Verb: "read", Target: "internal/agent/loop.go", File: "internal/agent/loop.go", Counts: "218 lines", Duration: "0.6s"}
	long := row
	long.Target, long.File = "internal/some/very/deeply/nested/directory/with/a/long/name/handler.go", "internal/some/very/deeply/nested/directory/with/a/long/name/handler.go"
	for _, base := range []ActivityRow{row, long} {
		for _, w := range append([]int{20, 30, 40}, goldenWidths...) {
			SetLinks("")
			plain := base.View(w)
			withLinks(t, "/work")
			linked := base.View(w)
			if !strings.Contains(linked, "\x1b]8;;file:///work/internal/") {
				t.Fatalf("w%d: no link in %q", w, linked)
			}
			// Every link a row opens it closes, even where the grid clipped
			// the row: a link left open would run into the next row.
			if open, closed := strings.Count(linked, "\x1b]8;;file://"), strings.Count(linked, "\x1b]8;;\a"); open != closed {
				t.Errorf("w%d: %d links opened, %d closed in %q", w, open, closed, linked)
			}
			if ansi.Strip(linked) != ansi.Strip(plain) {
				t.Errorf("w%d: visible text changed:\n%q\n%q", w, ansi.Strip(linked), ansi.Strip(plain))
			}
			if a, b := ansi.StringWidth(linked), ansi.StringWidth(plain); a != b || a > w {
				t.Errorf("w%d: linked row is %d wide, unlinked %d", w, a, b)
			}
		}
	}
}

// A target that is not a file is never linked, however much it looks like one.
func TestLinkIsDecidedByTheRowNotTheString(t *testing.T) {
	withLinks(t, "/work")
	pattern := ActivityRow{Kind: ActivityTool, Verb: "search", Target: "internal/agent/loop.go ./internal", Scope: "./internal"}
	if v := pattern.View(110); strings.Contains(v, "]8;") {
		t.Errorf("a search row was linked: %q", v)
	}
	cmd := ActivityRow{Kind: ActivityCommand, Verb: "run", Target: "cat internal/agent/loop.go"}
	if v := cmd.View(110); strings.Contains(v, "]8;") {
		t.Errorf("a command row was linked: %q", v)
	}
}

func TestOffTerminalGetsTodaysBytes(t *testing.T) {
	SetLinks("")
	row := ActivityRow{Kind: ActivityTool, Verb: "read", Target: "a.go", File: "a.go"}
	same := ActivityRow{Kind: ActivityTool, Verb: "read", Target: "a.go"}
	if row.View(80) != same.View(80) {
		t.Error("with links off a file row differs from a row with no file")
	}
}

func TestDiffHeadingIsALinkOnlyForOneFile(t *testing.T) {
	withLinks(t, "/work")
	one := &DiffView{Path: "internal/agent/loop.go", Hunks: goldenHunks(), Mode: DiffFull, Height: 14}
	if v := one.View(110); !strings.Contains(v, "file:///work/internal/agent/loop.go#L138") {
		t.Errorf("the heading is not linked to the first changed line: %q", v)
	}
	many := &DiffView{Path: "3 files", Files: []diff.File{{Path: "a.go"}}, Mode: DiffFull, Height: 14}
	if v := many.View(110); strings.Contains(v, "]8;") {
		t.Errorf("a multi-file label was linked: %q", v)
	}
}

// TestGolden_LinkedRows is the ansi block that carries the link; the layout
// block of each panel is the unlinked golden's, row for row.
func TestGolden_LinkedRows(t *testing.T) {
	withLinks(t, "/work/proj")
	captureBoundedGolden(t, "linked-rows", "a file on a row, as a link", goldenWidths, func(width int) []golden.Panel {
		read := ActivityRow{Kind: ActivityTool, Verb: "read", Target: "internal/agent/loop.go", File: "internal/agent/loop.go", Counts: "218 lines", Duration: "0.6s"}
		search := ActivityRow{Kind: ActivityTool, Verb: "search", Target: "ErrRoundLimit ./internal", Scope: "./internal", Counts: "6 matches · 4 files", Duration: "0.3s"}
		d := &DiffView{Path: "internal/agent/loop.go", Verb: "edit", Hunks: goldenHunks(), Height: 14}
		d.Mode = DiffCollapsed
		collapsed := d.View(width)
		d.Mode = DiffFull
		return []golden.Panel{
			{Label: "read · the path is the link", View: read.View(width)},
			{Label: "search · a pattern is not", View: search.View(width)},
			{Label: "diff · the collapsed row", View: collapsed},
			{Label: "diff · the full-screen heading, at its first changed line", View: d.View(width)},
		}
	})
}
