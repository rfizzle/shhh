package components

// Agent manager v2: a row reports through the fan-out lane's
// renderer, states what a blocked or failed child is waiting on or died of,
// and offers [a] and [r] only where they do something.

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/rfizzle/shhh/internal/ui/keys"
)

func agentKey(s string) tea.KeyPressMsg {
	if s == "enter" {
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	}
	return tea.KeyPressMsg{Code: []rune(s)[0], Text: s}
}

// managerRows is one of each state, blocked first the way the host sorts it.
func managerRows() []AgentRow {
	p := func(v AgentProgress) *AgentProgress { return &v }
	return []AgentRow{
		{State: AgentCurrent, Name: "orchestrator", Status: "round 7", Spend: "$0.12"},
		{State: AgentBlocked, Name: "runner-2", Task: "go test ./...", Answerable: true,
			Progress: p(AgentProgress{State: FanoutBlocked, Tools: 3, Spend: "$0.01"}),
			Note:     "waiting approval: run go test ./..."},
		{State: AgentRunning, Name: "writer-1", Task: "docs/loop.md",
			Progress: p(AgentProgress{State: FanoutRunning, Step: 2, Steps: 5, Tools: 6, Spend: "$0.02"})},
		{State: AgentFailed, Name: "patcher-4", Task: "apply patch", Retryable: true,
			Progress: p(AgentProgress{State: FanoutFailed, Tools: 1, Spend: "$0.01"}),
			Note:     "round limit (25) reached"},
	}
}

// roleRows is the section under the agents: a role read from a file, and one
// shhh ships, which has none.
func roleRows() []AgentRow {
	return []AgentRow{
		{State: AgentRole, Name: "researcher", Task: "read-only tools", Status: "built-in"},
		{State: AgentRole, Name: "critic", Task: "reads a diff", Status: "project", Editable: true},
	}
}

// TestAgentListReadsTheSessionsRoles: the manager is where a person finds out
// what this session has, so a role is a row of its own — what it is called,
// what it is for, and where the file that says so lives — and enter opens
// that file. A role shhh ships has no file, so the key is silent over it and
// is not offered there.
func TestAgentListReadsTheSessionsRoles(t *testing.T) {
	rows := append(managerRows(), roleRows()...)
	fromFile, builtIn := len(rows)-1, len(rows)-2

	view := ansi.Strip((&AgentList{Rows: rows, Focus: fromFile}).View(96))
	for _, want := range []string{
		"researcher · read-only tools", "built-in",
		"critic · reads a diff", "project",
		"[enter] open it", "[e] edit",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("the roles section lacks %q:\n%s", want, view)
		}
	}
	if done, res := (&AgentList{Rows: rows, Focus: fromFile}).Update(agentKey("enter")); !done ||
		res.Action != AgentOpenRole || res.Index != fromFile {
		t.Fatalf("enter on a role with a file = %#v (done=%v), want AgentOpenRole on row %d", res, done, fromFile)
	}

	l := &AgentList{Rows: rows, Focus: builtIn}
	if done, res := l.Update(agentKey("enter")); done || res.Action != AgentNone {
		t.Fatalf("enter on a role with no file = %#v (done=%v), want nothing", res, done)
	}
	if view := ansi.Strip(l.View(96)); strings.Contains(view, "[enter]") {
		t.Fatalf("a role with no file must offer no enter:\n%s", view)
	}
}

// A role whose file is in the older shape says so after where the file
// lives, in a glyph and words; a current role and a shipped one draw no mark.
func TestAgentList_AnOlderProfileIsMarked(t *testing.T) {
	rows := []AgentRow{
		{State: AgentRole, Name: "critic", Task: "reads a diff", Status: "project", Editable: true, Migratable: true},
		{State: AgentRole, Name: "reviewer", Task: "reads a change", Status: "global", Editable: true},
		{State: AgentRole, Name: "researcher", Task: "read-only tools", Status: "built-in"},
	}
	view := ansi.Strip((&AgentList{Rows: rows}).View(110))
	lines := strings.Split(view, "\n")
	for _, line := range lines {
		switch {
		case strings.Contains(line, "critic"):
			if !strings.Contains(line, "project · "+OlderShapeMark) {
				t.Fatalf("the older role lacks its mark: %q", line)
			}
		case strings.Contains(line, "reviewer"), strings.Contains(line, "researcher"):
			if strings.Contains(line, OlderShapeMark) {
				t.Fatalf("a current or shipped role is marked: %q", line)
			}
		}
	}
}

// Moving an older role into the sections is the drafter's own key: the
// manager offers no [m], and enter opens the older role on the drafter like
// any other role with a file.
func TestAgentList_MigrateIsTheDraftersKeyNotTheManagers(t *testing.T) {
	rows := append(managerRows(),
		AgentRow{State: AgentRole, Name: "critic", Task: "reads a diff", Status: "project", Editable: true, Migratable: true})
	older := len(rows) - 1
	l := &AgentList{Rows: rows, Focus: older}
	if view := ansi.Strip(l.View(110)); strings.Contains(view, "[m]") {
		t.Fatalf("the manager should not offer [m]:\n%s", view)
	}
	if done, res := l.Update(agentKey("m")); done || res.Action != AgentNone {
		t.Fatalf("m on the older role = %#v (done=%v), want nothing", res, done)
	}
	if done, res := l.Update(agentKey("enter")); !done || res.Action != AgentOpenRole || res.Index != older {
		t.Fatalf("enter on the older role = %#v (done=%v), want the drafter", res, done)
	}
}

// Enter opens a role with a file on the drafter, and its raw file is one key
// away; a shipped role has neither.
func TestAgentList_EnterOpensTheProfileAndItsFileIsAKeyAway(t *testing.T) {
	rows := roleRows()
	fromFile, builtIn := 1, 0
	if done, res := (&AgentList{Rows: rows, Focus: fromFile}).Update(agentKey("enter")); !done || res.Action != AgentOpenRole {
		t.Fatalf("enter = %#v (done=%v)", res, done)
	}
	if done, res := (&AgentList{Rows: rows, Focus: fromFile}).Update(agentKey("e")); !done || res.Action != AgentEditRole || res.Index != fromFile {
		t.Fatalf("e = %#v (done=%v)", res, done)
	}
	l := &AgentList{Rows: rows, Focus: builtIn}
	if done, res := l.Update(agentKey("e")); done || res.Action != AgentNone {
		t.Fatalf("e on a shipped role = %#v (done=%v)", res, done)
	}
	if view := ansi.Strip(l.View(110)); strings.Contains(view, "[e]") {
		t.Fatalf("a shipped role must not offer [e]:\n%s", view)
	}
}

// The keys that act on an agent are silent over a role row, as they are over
// the drafter row: a role is not something that can be cancelled, killed,
// redirected or run again.
func TestAgentListIgnoresAgentKeysOverARoleRow(t *testing.T) {
	rows := append(managerRows(), roleRows()...)
	l := &AgentList{Rows: rows, Focus: len(rows) - 1}
	for _, pressed := range []string{"d", "s", "r"} {
		if done, res := l.Update(agentKey(pressed)); done || res.Action != AgentNone {
			t.Fatalf("[%s] over a role row = %#v (done=%v), want nothing", pressed, res, done)
		}
	}
	if l.steer != nil {
		t.Fatal("[s] over a role row must not open the redirect field")
	}
	view := ansi.Strip(l.View(96))
	for _, gone := range []string{"[d] stop", "[s] steer", "[r] retry"} {
		if strings.Contains(view, gone) {
			t.Fatalf("a role row must not offer %q:\n%s", gone, view)
		}
	}
}

// TestAgentRowAndLaneAgreeOnProgress is the "one renderer" claim, asserted:
// the same child drawn as a manager row and as a fan-out lane reports the
// same thing in the same words.
func TestAgentRowAndLaneAgreeOnProgress(t *testing.T) {
	progress := AgentProgress{State: FanoutRunning, Step: 2, Steps: 5, Tools: 6, Spend: "$0.02"}
	row := AgentRow{State: AgentRunning, Name: "writer-1", Task: "docs/loop.md", Progress: &progress}
	lane := FanoutLane{State: FanoutRunning, Name: "writer-1", Task: "docs/loop.md",
		Step: 2, Steps: 5, Tools: 6, Spend: "$0.02"}
	if got, want := row.rightField(), lane.outcomeField(); got != want {
		t.Fatalf("row reports %q, lane reports %q — they must be one renderer", got, want)
	}
}

func TestAgentListStatesWhatARowIsWaitingOnAndDiedOf(t *testing.T) {
	l := &AgentList{Rows: managerRows()}
	view := ansi.Strip(l.View(96))
	for _, want := range []string{
		"⚠ needs you",
		"waiting approval: run go test ./...",
		"failed",
		"round limit (25) reached",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("manager missing %q:\n%s", want, view)
		}
	}
}

// TestAgentListOffersWhatTheListCanDo: answering in place is an offer about the list, so it stands wherever the pointer is
// standing — an offer a reader has to go hunting for with the pointer is
// indistinguishable from an offer that is not there. Retry is the row's, and
// stays with it.
func TestAgentListOffersWhatTheListCanDo(t *testing.T) {
	rows := append(managerRows(), AgentRow{State: AgentOffer, Name: "draft a new profile"})
	for focus := range rows {
		view := ansi.Strip((&AgentList{Rows: rows, Focus: focus}).View(96))
		for _, want := range []string{"[a] answer without attaching", "[esc] back"} {
			if !strings.Contains(view, want) {
				t.Fatalf("focus %d missing %q:\n%s", focus, want, view)
			}
		}
		if got := strings.Contains(view, "[d] stop"); got != (focus != 4) {
			t.Fatalf("focus %d offers stop=%v, want %v:\n%s", focus, got, focus != 4, view)
		}
		if got := strings.Contains(view, "[r] retry"); got != (focus == 3) {
			t.Fatalf("focus %d offers retry=%v, want %v:\n%s", focus, got, focus == 3, view)
		}
	}
}

// The two list-wide offers are still offers, so neither is drawn where it
// would do nothing: nothing blocked, no answer to give; one child left, no
// second one for kill-all to reach.
func TestAgentListDropsTheOffersTheListCannotMake(t *testing.T) {
	p := func(v AgentProgress) *AgentProgress { return &v }
	rows := []AgentRow{
		{State: AgentCurrent, Name: "orchestrator", Status: "round 7"},
		{State: AgentRunning, Name: "writer-1", Task: "docs/loop.md",
			Progress: p(AgentProgress{State: FanoutRunning, Step: 2, Steps: 5})},
		{State: AgentDone, Name: "reader-3", Task: "survey",
			Progress: p(AgentProgress{State: FanoutDone})},
	}
	view := ansi.Strip((&AgentList{Rows: rows, Focus: 1}).View(96))
	for _, gone := range []string{"[a] answer", "stop every agent"} {
		if strings.Contains(view, gone) {
			t.Fatalf("one running child and nothing blocked must not offer %q:\n%s", gone, view)
		}
	}
	if _, res := (&AgentList{Rows: rows, Focus: 0}).Update(agentKey("d")); res.Action != AgentStop {
		t.Fatalf("[d] over the session's row with a live child = %#v, want AgentStop", res)
	}
}

// A manager row joins the child's name to its task with the separator every
// row in the product joins two facts with, which is what the lane above it in
// the transcript joins the same two with.
func TestAgentRowJoinsNameAndTaskWithTheSeparator(t *testing.T) {
	view := ansi.Strip((&AgentList{Rows: managerRows()}).View(96))
	if !strings.Contains(view, "writer-1 · docs/loop.md") {
		t.Fatalf("the row should read `writer-1 · docs/loop.md`:\n%s", view)
	}
}

func TestAgentListAnswerAndRetryKeys(t *testing.T) {
	rows := managerRows()

	l := &AgentList{Rows: rows, Focus: 1}
	done, result := l.Update(agentKey("a"))
	res := result
	if res.Action != AgentAnswer || res.Index != 1 {
		t.Fatalf("[a] on a blocked row = %#v, want AgentAnswer on row 1", result)
	}
	if done {
		// The card renders over the list and hands it back, so the list stays.
		t.Fatal("answering must not dismiss the list")
	}

	l = &AgentList{Rows: rows, Focus: 3}
	done, result = l.Update(agentKey("r"))
	res = result
	if res.Action != AgentRetry || res.Index != 3 || done {
		t.Fatalf("[r] on a failed row = %#v (done=%v), want AgentRetry on row 3", result, done)
	}
}

// A child that stopped without reporting is asked again from the manager the
// way a finished one is: the row offers the follow-up, under the state's own
// mark rather than a tick.
func TestAgentListOffersAFollowUpToAChildWithNoReport(t *testing.T) {
	row := AgentRow{State: AgentUnreported, Name: "researcher-2",
		Progress: &AgentProgress{State: FanoutUnreported, Tools: 24}, TakesFollowUp: true}
	if !row.followsUp() || !row.steerable() {
		t.Fatal("a child that stopped without reporting should take a follow-up")
	}
	if g := ansi.Strip(row.stateGlyph()); g != "⚠" {
		t.Fatalf("the row leads with %q, want the warning mark", g)
	}
	if f := ansi.Strip(row.rightField()); !strings.Contains(f, "⚠ no report") {
		t.Fatalf("the row's outcome should say no report: %q", f)
	}
}

func TestAgentListIgnoresKeysARowDoesNotOffer(t *testing.T) {
	rows := managerRows()
	// [a] away from the blocked row answers the blocked row: the key is the
	// list's, and blocked children sort to the top, so the one it reaches is
	// the one the manager was opened for.
	if _, result := (&AgentList{Rows: rows, Focus: 2}).Update(agentKey("a")); result.Action != AgentAnswer || result.Index != 1 {
		t.Fatalf("[a] from the running row = %#v, want AgentAnswer on row 1", result)
	}
	if _, result := (&AgentList{Rows: rows, Focus: 1}).Update(agentKey("r")); result.Action != AgentNone {
		t.Fatalf("[r] on a row that cannot be retried = %#v, want nothing", result)
	}
}

// typeIntoAgentList sends each character of a sentence to the list, one key press at a
// time, the way a reader types it.
func typeIntoAgentList(l *AgentList, text string) {
	for _, r := range text {
		l.Update(agentKey(string(r)))
	}
}

// TestAgentListSteersTheRowThePointerIsOn: [s] opens the field under a child
// that can still take a redirect, and enter sends what was typed against that
// row and no other.
func TestAgentListSteersTheRowThePointerIsOn(t *testing.T) {
	l := &AgentList{Rows: managerRows(), Focus: 2}
	if done, result := l.Update(agentKey("s")); done || result.Action != AgentNone {
		t.Fatalf("[s] = %#v (done=%v), want the field open and nothing sent yet", result, done)
	}
	view := ansi.Strip(l.View(110))
	if !strings.Contains(view, "steer writer-1") {
		t.Fatalf("the field should name the child it will reach:\n%s", view)
	}
	typeIntoAgentList(l, "read the exit condition too")
	done, result := l.Update(agentKey("enter"))
	if done || result.Action != AgentSteer || result.Index != 2 {
		t.Fatalf("enter = %#v (done=%v), want AgentSteer on row 2 with the list open", result, done)
	}
	if result.Text != "read the exit condition too" {
		t.Fatalf("the redirect carried %q", result.Text)
	}
	if strings.Contains(ansi.Strip(l.View(110)), "steer writer-1") {
		t.Fatal("the field should close once the redirect is sent")
	}
}

// The keys the list answers with the field shut are letters of the redirect
// while it is open, which is invariant 5 inside a takeover: the field holds
// the keyboard, so nothing else may act on a keystroke a sentence produces.
func TestAgentListSteerFieldTakesEveryLetter(t *testing.T) {
	l := &AgentList{Rows: managerRows(), Focus: 2}
	l.Update(agentKey("s"))
	for _, k := range []string{"x", "d", "a", "r", "K", "j"} {
		if done, result := l.Update(agentKey(k)); done || result.Action != AgentNone {
			t.Fatalf("%q while the field is open = %#v (done=%v), want a character", k, result, done)
		}
	}
	view := ansi.Strip(l.View(110))
	if !strings.Contains(view, "xdarKj") {
		t.Fatalf("every letter should have gone into the field:\n%s", view)
	}
	if strings.Contains(view, "[d] stop") {
		t.Fatalf("the list's own keys are not live while the field is:\n%s", view)
	}
}

// Esc closes the field and sends nothing, and the list is what it closes to.
func TestAgentListSteerIsAbandonedByEsc(t *testing.T) {
	l := &AgentList{Rows: managerRows(), Focus: 2}
	l.Update(agentKey("s"))
	typeIntoAgentList(l, "never mind")
	done, result := l.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if done || result.Action != AgentNone {
		t.Fatalf("esc over the field = %#v (done=%v), want the field closed and the list kept", result, done)
	}
	view := ansi.Strip(l.View(110))
	if strings.Contains(view, "never mind") || !strings.Contains(view, "[d] stop") {
		t.Fatalf("the list should be back with nothing sent:\n%s", view)
	}
}

// An empty field is not a redirect, so enter over one sends nothing and
// leaves the field where it is.
func TestAgentListSendsNoEmptySteer(t *testing.T) {
	l := &AgentList{Rows: managerRows(), Focus: 2}
	l.Update(agentKey("s"))
	if done, result := l.Update(agentKey("enter")); done || result.Action != AgentNone {
		t.Fatalf("enter over an empty field = %#v (done=%v), want nothing sent", result, done)
	}
	if !strings.Contains(ansi.Strip(l.View(110)), "steer writer-1") {
		t.Fatal("the field should still be open")
	}
}

// The key is offered over a child that can still read a redirect and nowhere
// else: not over the orchestrator, which is steered by typing at it, and not
// over a child that has stopped, which the supervisor refuses.
func TestAgentListOffersSteerOnlyWhereItReaches(t *testing.T) {
	rows := managerRows()
	if view := ansi.Strip((&AgentList{Rows: rows, Focus: 2}).View(110)); !strings.Contains(view, "[s] steer") {
		t.Fatalf("a running child should offer it:\n%s", view)
	}
	for _, focus := range []int{0, 3} {
		l := &AgentList{Rows: rows, Focus: focus}
		if view := ansi.Strip(l.View(110)); strings.Contains(view, "[s] steer") {
			t.Fatalf("row %d should not offer a redirect:\n%s", focus, view)
		}
		if _, result := l.Update(agentKey("s")); result.Action != AgentNone {
			t.Fatalf("[s] on row %d = %#v, want nothing", focus, result)
		}
		if strings.Contains(ansi.Strip(l.View(110)), "┄ steer") {
			t.Fatalf("[s] on row %d opened a field", focus)
		}
	}
}

// A redirect follows the child it was aimed at rather than the position it
// was typed over: the host re-sorts these rows on every frame, and a blocked
// child floating to the top under the reader's hand must not move the target.
// The pointer follows it too — the window is positioned on the pointer, so a
// pointer left behind would scroll the field it belongs to off the screen.
func TestAgentListSteerFollowsTheChildNotTheIndex(t *testing.T) {
	rows := managerRows()
	// Short enough that the list is windowed, which is where a pointer left
	// behind costs the field its place on the screen.
	l := &AgentList{Rows: rows, Focus: 2, MaxLines: 9}
	l.Update(agentKey("s"))
	typeIntoAgentList(l, "check the exit")
	// writer-1 has floated to the head of the list, as a blocked child does.
	l.Rows = []AgentRow{rows[2], rows[0], rows[1], rows[3]}
	view := ansi.Strip(l.View(110))
	if !strings.Contains(view, "❯ ◇ writer-1") {
		t.Fatalf("the pointer should have followed the field to the row's new place:\n%s", view)
	}
	if !strings.Contains(view, "check the exit") {
		t.Fatalf("the window should still be drawing the field:\n%s", view)
	}
	_, result := l.Update(agentKey("enter"))
	if result.Action != AgentSteer || result.Index != 0 {
		t.Fatalf("the redirect = %#v, want it on writer-1 at its new row", result)
	}
	if l.Focus != 0 {
		t.Fatalf("the pointer is on row %d, want the row that was just acted on", l.Focus)
	}
}

// The field goes with the row it is aimed at. A child killed or finished
// while the sentence was being typed leaves nothing to draw the field under,
// and a field nobody can see is a field holding the keyboard out of sight —
// so it closes, and the keystroke that found it gone goes with it rather than
// acting on whichever agent now stands where the pointer was.
func TestAgentListSteerGoesWithTheRowThatLeaves(t *testing.T) {
	rows := managerRows()
	l := &AgentList{Rows: rows, Focus: 2}
	l.Update(agentKey("s"))
	typeIntoAgentList(l, "check the exit")
	l.Rows = []AgentRow{rows[0], rows[1], rows[3]} // writer-1 is gone
	if done, result := l.Update(agentKey("d")); done || result.Action != AgentNone {
		t.Fatalf("the keystroke after the row left = %#v (done=%v), want nothing", result, done)
	}
	view := ansi.Strip(l.View(110))
	if strings.Contains(view, "┄ steer") {
		t.Fatalf("the field should have gone with its row:\n%s", view)
	}
	if !strings.Contains(view, "[d] stop") {
		t.Fatalf("the list should have the keyboard back:\n%s", view)
	}
}

// [d] over the session's own row is about the list, and it stays silent where
// no child is live: the session's own turn is stopped where it is stopped
// everywhere else.
func TestAgentListStopOverTheSessionRowNeedsALiveChild(t *testing.T) {
	l := &AgentList{Rows: managerRows(), Focus: 0}
	if done, result := l.Update(agentKey("d")); done || result.Action != AgentStop || result.Index != 0 {
		t.Fatalf("[d] = %#v (done=%v), want AgentStop on row 0 and the list open", result, done)
	}
	settled := []AgentRow{managerRows()[0],
		{State: AgentDone, Name: "reader-3", Progress: &AgentProgress{State: FanoutDone}}}
	if _, result := (&AgentList{Rows: settled}).Update(agentKey("d")); result.Action != AgentNone {
		t.Fatalf("[d] with nothing live = %#v, want nothing", result)
	}
}

func TestAgentListKeepsTodaysSemantics(t *testing.T) {
	rows := managerRows()
	l := &AgentList{Rows: rows, Focus: 2}
	if done, result := l.Update(agentKey("enter")); !done || result.Action != AgentAttach {
		t.Fatalf("enter = %#v (done=%v), want AgentAttach", result, done)
	}
	if done, result := l.Update(agentKey("d")); done || result.Action != AgentStop {
		t.Fatalf("d = %#v (done=%v), want AgentStop with the list open", result, done)
	}
	if done, result := l.Update(tea.KeyPressMsg{Code: tea.KeyEscape}); !done || result.Action != AgentBack {
		t.Fatalf("esc = %#v (done=%v), want AgentBack", result, done)
	}
}

// TestAgentListTallyIsTheFanoutHeader: the manager's title rail and the
// rail's map heading count the same children the same way, the fan-out card's
// header says they are working together, and only the manager's border leads
// with who needs you
// (docs/interface/departures.md#the-childrens-tally-says-who-needs-you-first).
func TestAgentListTallyIsTheFanoutHeader(t *testing.T) {
	rows := managerRows()
	block := FanoutBlock{Lanes: []FanoutLane{
		{State: FanoutBlocked}, {State: FanoutRunning}, {State: FanoutFailed},
	}}
	rail := InspectorRail{Agents: []InspectorAgent{
		{Name: "orchestrator", Self: true, State: FanoutRunning},
		{Name: "a", State: FanoutBlocked}, {Name: "b", State: FanoutRunning}, {Name: "c", State: FanoutFailed},
	}}
	if got := ansi.Strip((&AgentList{Rows: rows}).tally()); got != "1 needs you · 2 running" {
		t.Fatalf("manager tally = %q, want the ask first and the live children counted", got)
	}
	if got := ansi.Strip(block.headerOutcome()); got != "in parallel" {
		t.Fatalf("fan-out header = %q, want the children working together and no ask", got)
	}
	if got := ansi.Strip(rail.childTally()); got != "3 working · 1 failed" {
		t.Fatalf("rail heading = %q, want every row counted, the orchestrator's too, and no ask", got)
	}
	if view := ansi.Strip((&AgentList{Rows: rows}).View(96)); !strings.Contains(view, "1 needs you") {
		t.Fatalf("the title rail must state who needs you:\n%s", view)
	}
}

// TestAgentListWithoutChildrenHasNoTally: a manager holding only the
// orchestrator states nothing about children it does not have.
func TestAgentListWithoutChildrenHasNoTally(t *testing.T) {
	l := &AgentList{Rows: []AgentRow{{State: AgentCurrent, Name: "orchestrator", Status: "ready"}}}
	if tally := l.tally(); tally != "" {
		t.Fatalf("tally = %q, want empty with no children", tally)
	}
}

// nestedManagerRows is the list a host hands over once a child has
// delegated: the group holding the request has floated whole, so the
// grandchild waiting on an answer sits directly under the row it belongs to.
func nestedManagerRows() []AgentRow {
	p := func(v AgentProgress) *AgentProgress { return &v }
	return []AgentRow{
		{State: AgentCurrent, Name: "orchestrator", Status: "round 7", Spend: "$0.12"},
		{State: AgentRunning, Name: "writer-1", Task: "docs/loop.md", Depth: 1,
			Progress: p(AgentProgress{State: FanoutRunning, Step: 2, Steps: 5, Tools: 6, Spend: "$0.02"})},
		{State: AgentBlocked, Name: "reviewer-1a", Task: "read the change", Depth: 2, Answerable: true,
			Progress: p(AgentProgress{State: FanoutBlocked, Tools: 2, Spend: "$0.01"}),
			Note:     "waiting approval: read internal/agent/loop.go"},
		{State: AgentDone, Name: "reader-2", Task: "survey internal/ui", Depth: 1,
			Progress: p(AgentProgress{State: FanoutDone, Tools: 8, Spend: "$0.02"})},
	}
}

// TestAgentRowDrawsADescendantUnderItsParent: a row a child spawned takes the
// column before its glyph for the corner, which is where the rail's map puts
// the same corner on the same agent, and its note moves in with it.
func TestAgentRowDrawsADescendantUnderItsParent(t *testing.T) {
	view := ansi.Strip((&AgentList{Rows: nestedManagerRows()}).View(96))
	var row, note string
	for _, line := range strings.Split(view, "\n") {
		switch {
		case strings.Contains(line, "reviewer-1a"):
			row = line
		case strings.Contains(line, "waiting approval"):
			note = line
		}
	}
	if !strings.Contains(row, "└⚠ reviewer-1a") {
		t.Fatalf("a row a child spawned should draw behind the corner: %q", row)
	}
	// Under its own name rather than under a sibling of its parent's: the
	// line belongs to the row above it, and the row moved. In columns, not
	// bytes — the corner and the state mark are three bytes each.
	column := func(line, text string) int {
		return len([]rune(line[:strings.Index(line, text)]))
	}
	if a, b := column(row, "reviewer-1a"), column(note, "waiting"); a != b {
		t.Fatalf("the note starts at column %d and the name at %d: %q under %q", b, a, note, row)
	}
}

// TestAgentListPinsTheWholeGroup: a request under a nested row is pinned
// above the window with the row it hangs off, because half a group above the
// fold is a corner under nothing.
func TestAgentListPinsTheWholeGroup(t *testing.T) {
	l := &AgentList{Rows: nestedManagerRows()}
	pinned, scrolling := l.split()
	if len(pinned) != 3 {
		t.Fatalf("pinned %v, want the orchestrator, the parent and the request under it", pinned)
	}
	if len(scrolling) != 1 || scrolling[0] != 3 {
		t.Fatalf("scrolling %v, want only the settled child", scrolling)
	}
}

func TestAgentListFitsItsWidth(t *testing.T) {
	for _, width := range []int{60, 80, 110, 130} {
		view := (&AgentList{Rows: managerRows(), Focus: 1}).View(width)
		for _, line := range strings.Split(view, "\n") {
			if got := len([]rune(ansi.Strip(line))); got > width {
				t.Fatalf("width %d: line is %d columns: %q", width, got, ansi.Strip(line))
			}
		}
	}
}

// A check-slot wait is counted as waiting on the manager's title rail, the
// way the fan-out header counts it: nobody held that child.
func TestAgentListTallyCountsASlotWaitAsWaiting(t *testing.T) {
	rows := []AgentRow{
		{State: AgentCurrent, Name: "orchestrator", Status: "ready"},
		{State: AgentRunning, Name: "a", Progress: &AgentProgress{State: FanoutHeld, SlotWait: 2}},
		{State: AgentRunning, Name: "b", Progress: &AgentProgress{State: FanoutHeld}},
	}
	block := FanoutBlock{Lanes: []FanoutLane{
		{State: FanoutHeld, SlotWait: 2}, {State: FanoutHeld},
	}}
	got, want := ansi.Strip((&AgentList{Rows: rows}).tally()), ansi.Strip(block.headerOutcome())
	if got != want || !strings.Contains(got, "1 held · 1 waiting") {
		t.Fatalf("manager tally %q, fan-out header %q", got, want)
	}
}

// A failed child's handle is drawn under the row after the reason, and
// alone where there is no reason to put it after.
func TestAgentListNamesTheHandoffUnderTheRow(t *testing.T) {
	row := AgentRow{State: AgentFailed, Name: "writer-5", Task: "docs/round.md",
		Progress: &AgentProgress{State: FanoutFailed}, Note: "cancelled", Handoff: "handoff-7"}
	view := ansi.Strip((&AgentList{Rows: []AgentRow{row}}).View(96))
	if !strings.Contains(view, "cancelled · handoff handoff-7") {
		t.Fatalf("the line under the row should name the handle after the reason:\n%s", view)
	}
	row.Note = ""
	if got := row.noteLine(); got != "handoff handoff-7" {
		t.Fatalf("a row with no reason should still name the handle: %q", got)
	}
}

// The manager's register is nine keys: move, enter, a, s, r, e, d, ? and esc.
// What used to be a key of its own — x, X, K, p, g, m — is not one, and q was
// never the way out.
func TestManager_TheRegisterIsNineKeys(t *testing.T) {
	var shown []string
	for _, b := range keys.OnAgentManager.Surface().Bindings {
		shown = append(shown, keys.Shown(b))
	}
	want := []string{keys.MoveShown, "enter", "a", "s", "r", "e", "d", "esc", "?"}
	slices.Sort(shown)
	slices.Sort(want)
	if !slices.Equal(shown, want) {
		t.Fatalf("the manager's register is %v, want %v", shown, want)
	}

	rows := append(managerRows(), AgentRow{State: AgentFailed, Name: "writer-5", Retryable: true, PatchKept: true,
		Progress: &AgentProgress{State: FanoutFailed}})
	for _, retired := range []string{"x", "X", "K", "p", "g", "m", "q"} {
		for focus := range rows {
			l := &AgentList{Rows: rows, Focus: focus}
			if done, res := l.Update(agentKey(retired)); done || res.Action != AgentNone {
				t.Fatalf("%q on row %d = %#v (done=%v), want nothing", retired, focus, res, done)
			}
		}
	}

	// enter on a stopped writer's row opens the kept patch instead of
	// attaching, and the list stays open under it.
	l := &AgentList{Rows: rows, Focus: len(rows) - 1}
	if done, res := l.Update(agentKey("enter")); done || res.Action != AgentReview {
		t.Fatalf("enter on a kept patch = %#v (done=%v), want AgentReview with the list open", res, done)
	}
}
