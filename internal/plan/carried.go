package plan

import (
	"fmt"
	"slices"
	"strings"

	"github.com/rfizzle/shhh/internal/tools"
)

// MaxCarriedChanges is how many changed paths a compaction puts back under
// the summary. A session that has touched more is told how many it touched,
// not handed a list as long as the work: the list is a pointer to where to
// look again, and a longer one is a second summary the window pays for.
const MaxCarriedChanges = 40

// CarriedChangesPrefix opens the list of files a session has changed.
const CarriedChangesPrefix = "Files you have changed in this session (paths only; read one again before you change it):"

// CarriedChanges is the paths a session has changed as they are put back in
// front of the model after a compaction, and "" where there are none, so a
// session that changed nothing is handed no heading. The paths are sorted and
// counted once each, the first MaxCarriedChanges are listed, and a cut list
// says how many more there were and how many in all. A path the deny mask or
// shhh's own data directory holds is left out: the model is refused those
// everywhere else, and a list is no place to name one.
// See docs/capabilities/coding-agent.md#the-window-recovers-where-nobody-is-watching.
func CarriedChanges(paths []string) string {
	var shown []string
	for _, p := range paths {
		if p = strings.TrimSpace(p); p != "" && tools.RefuseSecret(p) == nil {
			shown = append(shown, p)
		}
	}
	slices.Sort(shown)
	shown = slices.Compact(shown)
	if len(shown) == 0 {
		return ""
	}
	total := len(shown)
	if total > MaxCarriedChanges {
		shown = shown[:MaxCarriedChanges]
	}
	var b strings.Builder
	b.WriteString(CarriedChangesPrefix)
	for _, p := range shown {
		b.WriteString("\n- ")
		b.WriteString(p)
	}
	if total > len(shown) {
		fmt.Fprintf(&b, "\n…and %d more not listed; %d files changed in all.", total-len(shown), total)
	}
	return b.String()
}

// CarriedWork is what a compaction puts under the summary: the working list
// where the surface keeps one, then the files the session has changed. Either
// may be empty, and the two are one block apart.
func CarriedWork(steps Checklist, changed []string) string {
	var parts []string
	if s := CarriedSteps(steps); s != "" {
		parts = append(parts, s)
	}
	if c := CarriedChanges(changed); c != "" {
		parts = append(parts, c)
	}
	return strings.Join(parts, "\n\n")
}
