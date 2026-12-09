package chat

import (
	"fmt"
	"strings"

	"github.com/rfizzle/shhh/internal/subagent"
	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/rfizzle/shhh/internal/ui/keys"
	"github.com/rfizzle/shhh/internal/ui/markdown"
)

// A message in a child's transcript the person did not write.
//
// The model reads every message a child is given as the user's turn, so the
// transcript holds them all as user entries; the person's prompt mark says
// the words are theirs, and on the others it would be a lie. They are headed
// by the agent mark and the author, and one that runs long opens folded,
// because a child's task is often a page and the person came for what the
// child did (docs/interface/surfaces.md#the-agent-manager).

// authoredBound is how many rows such a message draws before it folds, and
// authoredKeep how many it keeps once it has. A message of exactly the bound
// is drawn whole.
const (
	authoredBound = 6
	authoredKeep  = 3
)

// authorLabel is the words a message's head names its author in, and whether
// the message is one the person did not write. An entry held with no author,
// and the person's own, are drawn as they always were.
func authorLabel(a subagent.Author) (string, bool) {
	switch a {
	case subagent.AuthorBrief:
		return "orchestrator's brief", true
	case subagent.AuthorOrchestrator:
		return "orchestrator", true
	case subagent.AuthorHook:
		return "hook", true
	case subagent.AuthorLanding:
		return "landing", true
	case subagent.AuthorReading:
		return "reading", true
	case subagent.AuthorSession:
		return "another session", true
	case subagent.AuthorSupervisor:
		return "shhh", true
	}
	return "", false
}

// authoredRows is the message as the reader's markdown draws it, row by row.
func authoredRows(e entry, width int) []string {
	return strings.Split(renderReaderMarkdown(e.text, width), "\n")
}

// authoredFolds reports whether a message is one that opens folded at this
// width: not the person's, and longer than the bound.
func authoredFolds(e entry, width int) bool {
	if e.kind != entryUser {
		return false
	}
	if _, ok := authorLabel(e.author); !ok {
		return false
	}
	return len(authoredRows(e, width)) > authoredBound
}

// What enter does to a long message the person did not write, in the words a
// group line's fold uses.
const (
	authoredFoldWords   = "fold it"
	authoredUnfoldWords = "unfold it"
)

// focusedAuthoredWords is those words for the row under reading mode's
// cursor, and whether the row is one that folds.
func (m Model) focusedAuthoredWords() (string, bool) {
	es := *m.entries()
	if m.focusIdx < 0 || m.focusIdx >= len(es) || !authoredFolds(es[m.focusIdx], m.transcriptWidth()) {
		return "", false
	}
	if es[m.focusIdx].expanded {
		return authoredFoldWords, true
	}
	return authoredUnfoldWords, true
}

// authoredBlock draws a message the person did not write: the head, the
// words on the column a prompt's words are on, the foot of a fold, and the
// rule a sent message closes with.
func authoredBlock(e entry, label string, width int) string {
	rows := authoredRows(e, width)
	long := len(rows) > authoredBound
	head := sty.Tool.Render("◇") + " " + sty.Tool.Render(label)
	if long {
		head = joinRow(head, sty.SystemMsg.Render(plural(len(rows), "row")), width)
	}
	lines := []string{head}
	shown := rows
	if long && !e.expanded {
		shown = rows[:authoredKeep]
	}
	lines = append(lines, shown...)
	if more := len(rows) - len(shown); more > 0 {
		lines = append(lines, components.Clip(strings.Repeat(" ", markdown.Margin)+sty.SystemMsg.Render(
			fmt.Sprintf("… %s · %s unfold", plural(more, "more row"), keys.Bracket(keys.Reading.Expand))), width))
	}
	return strings.Join(lines, "\n") + "\n" + promptRule(width) + "\n"
}
