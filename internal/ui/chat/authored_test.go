package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/rfizzle/shhh/internal/subagent"
	"github.com/rfizzle/shhh/internal/ui/golden"
)

// TestGolden_ChildMessagesByAuthor pins how a child's transcript says who
// wrote each message it was given: a long brief folded and unfolded, the
// orchestrator's steer, the person's follow-up beside it, and the harness's
// own finish turn.
func TestGolden_ChildMessagesByAuthor(t *testing.T) {
	sup := subagent.New(context.Background(), subagent.Options{Root: t.TempDir(), NewEnv: blockingEnv(), Now: goldenClock})
	t.Cleanup(sup.Close)
	spawnWithBrief(t, sup, longBrief(21))
	user := func(a subagent.Author, text string) subagent.TranscriptEntry {
		return subagent.TranscriptEntry{Kind: subagent.EntryUser, Author: a, Text: text}
	}
	noteChild(t, sup, "researcher-1", subagent.TranscriptEntry{Kind: subagent.EntryAssistant, Text: "Starting with the first check."})
	noteChild(t, sup, "researcher-1", user(subagent.AuthorOrchestrator,
		"Deliver the final report now: PASS / CONCERN / FAIL for each of the five items."))
	noteChild(t, sup, "researcher-1", user(subagent.AuthorPerson, "which exec sites are the documented exceptions?"))
	noteChild(t, sup, "researcher-1", user(subagent.AuthorSupervisor,
		"Your last message answered a request for a status note. Carry on from where you stopped and finish the task."))

	captureGolden(t, "child-message-authors", "a child's transcript says who wrote each message", goldenWidths, func(width int) []golden.Panel {
		draw := func(open bool) string {
			m := frameModel(t, width, 40)
			m.wiring.Subagents = sup
			m.adoptChildren()
			m.attach("researcher-1")
			if open {
				m.syncChildView("researcher-1").entries[0].expanded = true
			}
			return m.renderAttachedHistory()
		}
		return []golden.Panel{
			{Label: "a brief over six rows opens folded, headed by the orchestrator and not the person's mark", View: draw(false)},
			{Label: "the same brief unfolded by the key every other fold uses", View: draw(true)},
		}
	})
}

// longBrief is a task of n rows once drawn: a sentence and a list under it,
// one item a row.
func longBrief(n int) string {
	rows := []string{"You are auditing the repo. Read-only: change nothing.", ""}
	for i := 1; i <= n-2; i++ {
		rows = append(rows, fmt.Sprintf("- Check %02d: report PASS, CONCERN or FAIL.", i))
	}
	return strings.Join(rows, "\n")
}

// spawnWithBrief spawns a researcher whose task is the text given, and waits
// for it to be running, held there by blockingEnv.
func spawnWithBrief(t *testing.T, sup *subagent.Supervisor, task string) {
	t.Helper()
	args, err := json.Marshal(map[string]string{"role": "researcher", "task": task})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sup.WrapExecutor("", nil)(context.Background(), subagent.SpawnToolName, args); err != nil {
		t.Fatal(err)
	}
	// The child is running before its turn has written the brief down, so a
	// test that appends its own entries waits for the brief to be first.
	waitFor(t, func() bool {
		st, ok := sup.Get("researcher-1")
		return ok && st.State == subagent.StateRunning && len(sup.Transcript("researcher-1")) > 0
	})
}

// authoredChild is a model attached to a child whose brief is n rows and
// which has been given one steer from each author the test names.
func authoredChild(t *testing.T, n int, steers ...subagent.TranscriptEntry) Model {
	t.Helper()
	sup := subagent.New(context.Background(), subagent.Options{Root: t.TempDir(), NewEnv: blockingEnv(), Now: goldenClock})
	t.Cleanup(sup.Close)
	spawnWithBrief(t, sup, longBrief(n))
	for _, e := range steers {
		noteChild(t, sup, "researcher-1", e)
	}
	m := newSubagentModel(t, sup)
	m.attach("researcher-1")
	return m
}

func drawnChild(m Model) string { return ansi.Strip(m.renderAttachedHistory()) }

// A brief of more than six rows opens folded to its first rows and a count of
// the rest, under the agent's mark and not the person's.
func TestAChildsLongBriefOpensFoldedUnderTheOrchestratorsName(t *testing.T) {
	m := authoredChild(t, 21)
	got := drawnChild(m)
	for _, want := range []string{"◇ orchestrator's brief", "21 rows", "… 18 more rows · [enter] unfold"} {
		if !strings.Contains(got, want) {
			t.Errorf("the folded brief should say %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "❯") {
		t.Errorf("the orchestrator's brief wears the person's mark:\n%s", got)
	}
	if strings.Contains(got, "Check 10") {
		t.Errorf("the folded brief shows rows past its fold:\n%s", got)
	}
}

// A brief of exactly the bound is drawn whole: nothing to fold.
func TestABriefOfSixRowsIsNotFolded(t *testing.T) {
	m := authoredChild(t, 6)
	got := drawnChild(m)
	if !strings.Contains(got, "Check 04") || strings.Contains(got, "unfold") || strings.Contains(got, "rows\n") {
		t.Errorf("a six-row brief is whole, with no count:\n%s", got)
	}
	if !strings.Contains(got, "◇ orchestrator's brief") {
		t.Errorf("a short brief still says whose it is:\n%s", got)
	}
}

// Enter in reading mode, with the cursor on the brief, unfolds it, and again
// folds it: the key every other fold in the transcript uses.
func TestEnterUnfoldsAndRefoldsTheBrief(t *testing.T) {
	m := authoredChild(t, 21)
	next, _ := m.enterFocusMode()
	m = next.(Model)
	idxs := m.expandableIndices()
	if len(idxs) == 0 || (*m.entries())[idxs[0]].author != subagent.AuthorBrief {
		t.Fatalf("the folded brief should be a stop for the reading cursor: %v", idxs)
	}
	m.focusIdx = idxs[0]
	press := func(m Model) Model {
		next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		return next.(Model)
	}
	m = press(m)
	if got := drawnChild(m); !strings.Contains(got, "Check 19") || strings.Contains(got, "unfold") {
		t.Fatalf("enter should open the whole brief:\n%s", got)
	}
	m = press(m)
	if got := drawnChild(m); strings.Contains(got, "Check 19") || !strings.Contains(got, "18 more rows") {
		t.Fatalf("enter again should fold it back:\n%s", got)
	}
}

// A steer the orchestrator sent later is headed by its author and is not
// folded; the person's own follow-up keeps the prompt mark. A message no
// author was recorded for reads as it always did.
func TestEachAuthorIsHeadedInItsOwnWords(t *testing.T) {
	user := func(a subagent.Author, text string) subagent.TranscriptEntry {
		return subagent.TranscriptEntry{Kind: subagent.EntryUser, Author: a, Text: text}
	}
	m := authoredChild(t, 3,
		user(subagent.AuthorOrchestrator, "Deliver the final report now."),
		user(subagent.AuthorPerson, "which exec sites are the exceptions?"),
		user(subagent.AuthorSupervisor, "carry on and finish"),
		user("", "written before authors were kept"))
	got := drawnChild(m)
	for _, want := range []string{
		"◇ orchestrator\n", "Deliver the final report now.",
		"❯ which exec sites are the exceptions?",
		"◇ shhh\n", "carry on and finish",
		"❯ written before authors were kept",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("want %q in:\n%s", want, got)
		}
	}
	if n := strings.Count(got, "❯"); n != 2 {
		t.Errorf("only the person's follow-up and the unattributed entry take the prompt mark, got %d:\n%s", n, got)
	}
}

// The reading-mode bar says what enter does to a folded brief and to an
// unfolded one, as it does for a group line.
func TestTheHintSaysUnfoldAndFoldForABrief(t *testing.T) {
	m := authoredChild(t, 21)
	next, _ := m.enterFocusMode()
	m = next.(Model)
	m.focusIdx = 0
	if got := ansi.Strip(joinSegs(m.readingModeKeys())); !strings.Contains(got, "[enter] unfold it") {
		t.Errorf("a folded brief offers to unfold: %q", got)
	}
	(*m.entries())[0].expanded = true
	if got := ansi.Strip(joinSegs(m.readingModeKeys())); !strings.Contains(got, "[enter] fold it") {
		t.Errorf("an unfolded brief offers to fold: %q", got)
	}
}

// A brief that is six rows at the transcript's width and seven at the width
// reading mode draws a row at is folded and unfoldable, or neither, in both
// modes: the drawing, the expand check and the select check agree. A row is
// only drawn at the narrower width when it is selectable, which needs seven
// rows at the wider one already, so the two never part.
func TestABriefAtTheBoundIsFoldedAndUnfoldableInBothModes(t *testing.T) {
	sup := subagent.New(context.Background(), subagent.Options{Root: t.TempDir(), NewEnv: blockingEnv(), Now: goldenClock})
	t.Cleanup(sup.Close)
	m := newSubagentModel(t, sup)
	wide := m.transcriptWidth()
	var task string
	for k := 20; k < 400 && task == ""; k++ {
		text := strings.TrimSpace(strings.Repeat("alpha ", k))
		e := entry{kind: entryUser, text: text}
		if len(authoredRows(e, wide)) == authoredBound && len(authoredRows(e, wide-2)) == authoredBound+1 {
			task = text
		}
	}
	if task == "" {
		t.Skip("no brief wraps to six rows at the transcript's width and seven two columns in")
	}
	spawnWithBrief(t, sup, task)
	m.attach("researcher-1")

	es := *m.entries()
	e := es[0]
	folds := strings.Contains(drawnChild(m), "unfold")
	if m.rowExpands(e) != folds || m.selectableRow(e) != folds {
		t.Errorf("drawn folded %v, expandable %v, selectable %v: they must agree", folds, m.rowExpands(e), m.selectableRow(e))
	}
	next, _ := m.enterFocusMode()
	m = next.(Model)
	m.focusIdx = 0
	units := m.transcriptUnits(*m.entries(), m.transcriptWidth(), true, 0)
	body, _, _ := joinUnits(units, entry{}, false)
	if reading := strings.Contains(ansi.Strip(body), "unfold"); reading != folds {
		t.Errorf("folded in the transcript %v but in reading mode %v", folds, reading)
	}
}
