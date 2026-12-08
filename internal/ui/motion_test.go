package ui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// The guard on motion (docs/interface/principles.md#motion-can-be-stilled).
// Everything that moves with no event behind it starts from a timer, so every
// place a screen's code starts one is written down here with why it may.
// A site is one of two things:
//
//   - it asks: it is a clock or a frame, and the file says so by going through
//     the components package's one question (MotionAllowed, SpinnerTick,
//     ClockEvery, Still) before it schedules; or
//   - it is an event: a deadline, a debounce or a poll that something else
//     already happened behind, and nothing is drawn differently by it.
//
// A new tick, ticker or timer in these trees fails here until it is added to
// the table with its reason, which is the moment someone has to say which of
// the two it is. The counts are per file so a second site in a file that
// already asks is noticed too.

// askers are the names a file reaches the one question by.
var askers = []string{"MotionAllowed", "SpinnerTick", "ClockEvery", "StillClockInterval"}

type tickSite struct {
	n   int
	ask bool
	why string
}

var tickSites = map[string]tickSite{
	// What asks.
	"chat/spin.go":           {2, true, "the spinner's chain and the stilled screen's clock chain"},
	"chat/resume.go":         {1, true, "the retry countdown is redrawn on the clock's interval"},
	"chat/todorunsprint.go":  {1, true, "the sprint lanes' re-read redraws their clocks on the clock's interval"},
	"components/motion.go":   {1, false, "the seam itself: the one place a spinner model's tick is taken, after asking"},
	"../cli/doctorscreen.go": {1, true, "the doctor's spinner and elapsed time"},

	// What is an event: a deadline, a debounce or a poll nothing is drawn on.
	"generate.go":                     {1, false, "the window in which a second press is the same press; its spinners go through SpinnerTick"},
	"../subagent/supervisor_retry.go": {2, false, "how long a retry waits for the old attempt's teardown"},
	"chat/cancel.go":                  {1, false, "the window in which a second press is the same press"},
	"chat/terminal.go":                {1, false, "how long a failed progress report is held in the terminal's own chrome"},
	"chat/system.go":                  {1, false, "a resize's debounce"},
	"chat/keepalive.go":               {1, false, "the provider's cache lease, a deadline"},
	"chat/idlecompact.go":             {1, false, "the idle-compaction deadline"},
	"chat/interrupt.go":               {1, false, "the grace window's expiry, which repaints the card once"},
	"chat/inbound.go":                 {1, false, "the quiet a line must wait out before it opens a turn"},
	"chat/wheel.go":                   {1, false, "the one probe for whether the wheel reports"},
	"chat/select.go":                  {1, false, "auto-scroll while a drag is held at the pane's edge"},
	"../cli/todorunlanes.go":          {2, false, "polls of a sprint's files that draw nothing"},
}

func TestEveryTimerAScreenStartsEitherAsksOrIsAnEvent(t *testing.T) {
	timers := map[string]bool{"Tick": true, "Every": true, "NewTicker": true, "NewTimer": true, "AfterFunc": true}
	fset := token.NewFileSet()
	found := map[string]int{}
	asks := map[string]bool{}
	for _, root := range screenSources {
		err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			f, perr := parser.ParseFile(fset, path, nil, 0)
			if perr != nil {
				return perr
			}
			rel := strings.TrimPrefix(filepath.ToSlash(path), "./")
			ast.Inspect(f, func(n ast.Node) bool {
				sel, ok := n.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				// A timer is tea's or time's, or a spinner's own Tick taken
				// as a value; context.AfterFunc is a cancellation, not one.
				pkg, _ := sel.X.(*ast.Ident)
				switch {
				case pkg != nil && (pkg.Name == "tea" || pkg.Name == "time") && timers[sel.Sel.Name]:
					found[rel]++
				case sel.Sel.Name == "Tick" && (pkg == nil || (pkg.Name != "tea" && pkg.Name != "time")):
					found[rel]++
				}
				for _, a := range askers {
					if sel.Sel.Name == a {
						asks[rel] = true
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	var files []string
	for f := range found {
		files = append(files, f)
	}
	sort.Strings(files)
	for _, f := range files {
		site, listed := tickSites[f]
		switch {
		case !listed:
			t.Errorf("%s starts %d timer(s) and is not in the table: say whether it asks components.MotionAllowed or is an event, and why", f, found[f])
		case site.n != found[f]:
			t.Errorf("%s starts %d timer(s), the table says %d (%s): a new one is a new animation or a new event, and which is the question", f, found[f], site.n, site.why)
		case site.ask && !asks[f]:
			t.Errorf("%s is listed as asking whether motion is allowed (%s) and never does", f, site.why)
		}
	}
	for f := range tickSites {
		if found[f] == 0 {
			t.Errorf("%s is in the table and starts no timer any more; remove it", f)
		}
	}
}
