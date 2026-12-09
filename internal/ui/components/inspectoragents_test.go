package components

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// TestInspectorRail_AgentsMapFloatsBlockedChildrenUnderTheRoot: a child that
// wants something from you is the only row on this block that is a job rather
// than a reading, so it is drawn where the eye lands instead of wherever the
// fan-out happened to reach it. Everything else keeps spawn order, and so do
// the blocked rows among themselves.
func TestInspectorRail_AgentsMapFloatsBlockedChildrenUnderTheRoot(t *testing.T) {
	r := InspectorRail{
		Agents: []InspectorAgent{
			{Name: "orchestrator", Detail: "round 3", Self: true, State: FanoutRunning},
			{Name: "writer-1", Detail: "docs/loop.md", State: FanoutRunning},
			{Name: "reviewer-2", Detail: "waiting approval: apply patch", State: FanoutBlocked},
			{Name: "runner-3", Detail: "the package tests", State: FanoutIdle},
			{Name: "reviewer-4", Detail: "waiting approval: delete a file", State: FanoutBlocked},
		},
	}
	view := stripANSI(r.View(InspectorMaxWidth, 0))
	at := func(name string) int { return strings.Index(view, name) }
	for _, pair := range [][2]string{
		{"orchestrator", "reviewer-2"}, {"reviewer-2", "reviewer-4"},
		{"reviewer-4", "writer-1"}, {"writer-1", "runner-3"},
	} {
		if at(pair[0]) > at(pair[1]) {
			t.Fatalf("%s is drawn above %s:\n%s", pair[0], pair[1], view)
		}
	}
}

// TestInspectorRail_AgentsMapGivesUpItsRowsInOrder pins what a rail short of
// height takes off the map: the trailer first, then the sessions that have
// stopped oldest first, then one that never started, and a session still
// working last of all.
func TestInspectorRail_AgentsMapGivesUpItsRowsInOrder(t *testing.T) {
	r := InspectorRail{
		Agents: []InspectorAgent{
			{Name: "orchestrator", Detail: "round 3", Self: true, State: FanoutRunning},
			{Name: "writer-1", Detail: "wrote two files", Outcome: "done", State: FanoutDone},
			{Name: "writer-2", Detail: "its worktree was dirty", Outcome: "failed", State: FanoutFailed},
			{Name: "runner-3", Detail: "the package tests", State: FanoutRunning},
			{Name: "reader-4", Detail: "waiting for a slot", State: FanoutQueued},
		},
	}
	full := len(r.Lines(InspectorMaxWidth, 0))
	// What each successive row of pressure costs, in the order the block can
	// afford to lose it. The fold marker takes a row of its own the moment
	// anything is behind it, so the map buys back less than it gives.
	gone := func(rows int) string {
		return stripANSI(strings.Join(r.Lines(InspectorMaxWidth, full-rows), "\n"))
	}
	// Two rows of pressure: the oldest stopped session, whose two rows are
	// replaced by the marker counting it.
	v := gone(2)
	if strings.Contains(v, "writer-1") || !strings.Contains(v, "… 1 more") {
		t.Fatalf("the oldest settled session goes before the newer one:\n%s", v)
	}
	if !strings.Contains(v, "writer-2") {
		t.Fatalf("the newer outcome is still on screen:\n%s", v)
	}
	// Under enough pressure both settled sessions and the queued one are
	// gone, and the running one is still there: it is pinned, and a pinned
	// row is taken only once nothing else on the rail has one to give.
	v = gone(5)
	if strings.Contains(v, "writer-2") || strings.Contains(v, "reader-4") {
		t.Fatalf("settled and queued go before anything running:\n%s", v)
	}
	if !strings.Contains(v, "runner-3") || !strings.Contains(v, "orchestrator") {
		t.Fatalf("a running session is the last thing taken:\n%s", v)
	}
}

// TestNextToHide_TieGoesToTheLowerBlock: the rail reads downwards, from the
// turn out to the session, so two blocks with the same number of rows are a
// tie the one nearer the top wins. Without it the turn's own block hands over
// a row while a block of session history keeps all of its.
func TestNextToHide_TieGoesToTheLowerBlock(t *testing.T) {
	upper := railBlock{heading: "THIS TURN"}
	upper.add("step 2")
	upper.add("6 tools")
	lower := railBlock{heading: "CHANGES"}
	lower.add("loop.go")
	lower.add("round.go")
	block, row, ok := nextToHide([]railBlock{upper, lower})
	if !ok || block != 1 || row != 1 {
		t.Fatalf("the lower of two equal blocks gives the row: block %d row %d ok %v", block, row, ok)
	}
	// One row longer and length decides again rather than position.
	upper.add("3 files")
	if block, _, _ := nextToHide([]railBlock{upper, lower}); block != 0 {
		t.Fatalf("the longer block still gives first, got block %d", block)
	}
}

// TestNextToHide_GiveBeatsThePositionOnTheRow: a block that says which of its
// rows it can afford to lose is answered in that order, and a block that says
// nothing loses its bottom row.
func TestNextToHide_GiveBeatsThePositionOnTheRow(t *testing.T) {
	silent := railBlock{heading: "CHANGES"}
	silent.add("loop.go")
	silent.add("round.go")
	if _, row, _ := nextToHide([]railBlock{silent}); row != 1 {
		t.Fatalf("a block that numbers nothing loses its bottom row, got %d", row)
	}
	ordered := railBlock{heading: "AGENTS"}
	ordered.rows = []railLine{
		{text: "writer-1", give: 1},
		{text: "writer-2", give: 3},
		{text: "writer-3", give: 2},
	}
	if _, row, _ := nextToHide([]railBlock{ordered}); row != 0 {
		t.Fatalf("the lowest-numbered row goes first, got %d", row)
	}
}

// TestInspectorRail_AgentLaneDrawsTheBudgetPastHalf: the one denominator
// nobody has to declare. Under half its budget a child with no step count
// carries the running mark; past it the lane is the budget, and the bar
// takes the mark's place rather than standing beside it.
func TestInspectorRail_AgentLaneDrawsTheBudgetPastHalf(t *testing.T) {
	r := InspectorRail{
		Agents: []InspectorAgent{
			{Name: "writer-1", Detail: "docs/loop.md", Tools: 4, State: FanoutRunning,
				Fresh: 120_000, Budget: 300_000},
		},
	}
	view := stripANSI(r.View(InspectorMaxWidth, 0))
	if strings.Contains(view, "▰") || !strings.Contains(view, "▸ docs/loop.md") {
		t.Fatalf("under half its budget the lane keeps the running mark:\n%s", view)
	}
	// Exactly half is the first reading that draws: half spent is half left,
	// which is the point the distance to the ceiling becomes a decision.
	r.Agents[0].Fresh = 150_000
	if view := stripANSI(r.View(InspectorMaxWidth, 0)); !strings.Contains(view, "150k of 300k") {
		t.Fatalf("half its budget is where the bar starts:\n%s", view)
	}
	r.Agents[0].Fresh = 210_000
	view = stripANSI(r.View(InspectorMaxWidth, 0))
	if !strings.Contains(view, "▱ 210k of 300k · docs/loop.md · 4 tools") {
		t.Fatalf("past half the lane draws the budget:\n%s", view)
	}
	if strings.Contains(view, "▸ docs/loop.md") {
		t.Fatalf("a lane with a bar does not also carry the running mark:\n%s", view)
	}
	// A declared step count still wins: it is what the child said it was
	// doing, and the budget is what somebody set around it.
	r.Agents[0].Step, r.Agents[0].Steps = 2, 4
	if view := stripANSI(r.View(InspectorMaxWidth, 0)); !strings.Contains(view, "step 2 of 4") {
		t.Fatalf("a declared step count is still the lane:\n%s", view)
	}
	// Nothing bounded the child: there is no denominator, so there is no bar.
	r.Agents[0].Step, r.Agents[0].Steps, r.Agents[0].Budget = 0, 0, 0
	if view := stripANSI(r.View(InspectorMaxWidth, 0)); strings.Contains(view, "▰") {
		t.Fatalf("an unbounded child has no ceiling to draw:\n%s", view)
	}
}

// TestInspectorRail_AgentsMapWarnsFromTheSecondSteer: one steer is the
// machinery working, so the row says nothing; two is an interruption
// delivered, answered, and the next reading finding the same departure.
func TestInspectorRail_AgentsMapWarnsFromTheSecondSteer(t *testing.T) {
	r := InspectorRail{
		Agents: []InspectorAgent{
			{Name: "runner-2", Detail: "the package tests", Tools: 12,
				State: FanoutRunning, Steers: 1},
		},
	}
	if view := stripANSI(r.View(InspectorMaxWidth, 0)); strings.Contains(view, "off task") {
		t.Fatalf("one steer is not news:\n%s", view)
	}
	r.Agents[0].Steers = 2
	if view := stripANSI(r.View(InspectorMaxWidth, 0)); !strings.Contains(view, "⚠ off task ×2") {
		t.Fatalf("the second steer is stated with its count:\n%s", view)
	}
}

// TestInspectorRail_AgentsMapNamesTheHandoffAndItsKey: a failed child that
// left a record a replacement could resume from says so, and names the key —
// which stays the manager's, so the row itself points at the session and
// nothing else.
func TestInspectorRail_AgentsMapNamesTheHandoffAndItsKey(t *testing.T) {
	r := InspectorRail{
		Agents: []InspectorAgent{
			{Name: "writer-4", Detail: "token budget exceeded", Outcome: "failed",
				State: FanoutFailed, Handoff: true},
		},
	}
	view := stripANSI(r.View(InspectorMaxWidth, 0))
	if !strings.Contains(view, "token budget exceeded · handoff kept · [r] retry") {
		t.Fatalf("the row ends on what can still be done about it:\n%s", view)
	}
	for _, row := range r.Rows(InspectorMaxWidth, 0) {
		if strings.Contains(stripANSI(row.Text), "handoff kept") &&
			row.Target != (RailTarget{Kind: RailTargetSession, Name: "writer-4"}) {
			t.Fatalf("the row points at its session and nothing else: %+v", row.Target)
		}
	}
	r.Agents[0].Handoff = false
	if view := stripANSI(r.View(InspectorMaxWidth, 0)); strings.Contains(view, "handoff") {
		t.Fatalf("a failure with nothing to resume from says nothing:\n%s", view)
	}
}

// TestInspectorRail_AgentsMapDropsClausesWholeKeepingBothKept: the line under
// a killed writer that kept a patch and a handoff gives up the tool count and
// then the keys when the rail is narrow, never clips a clause mid-word, and
// never gives up one kept thing to fit the other.
func TestInspectorRail_AgentsMapDropsClausesWholeKeepingBothKept(t *testing.T) {
	r := InspectorRail{
		Agents: []InspectorAgent{
			{Name: "writer-1", Detail: "cancelled", Outcome: "killed", Tools: 3,
				State: FanoutFailed, PatchKept: true, Handoff: true},
		},
	}
	for _, tc := range []struct {
		width int
		want  string
	}{
		{InspectorWidth, "cancelled · patch kept · handoff kept"},
		{InspectorMaxWidth, "cancelled · patch kept · [enter] review · handoff kept · [r] retry"},
	} {
		view := stripANSI(r.View(tc.width, 0))
		if !strings.Contains(view, tc.want) || strings.Contains(view, "…") {
			t.Fatalf("at %d the line reads %q, whole:\n%s", tc.width, tc.want, view)
		}
	}
	// A reason too long to share the line with both kept things is the last
	// clause given up.
	r.Agents[0].Detail = "token budget exceeded after the third check-in"
	view := stripANSI(r.View(InspectorWidth, 0))
	if !strings.Contains(view, "patch kept · handoff kept") || strings.Contains(view, "token budget") {
		t.Fatalf("the reason goes before either kept thing:\n%s", view)
	}
}

// TestInspectorRail_AgentsMapNestsAChildsChild: a session another session
// started is drawn one column in, behind the frame's own corner, and its
// second line moves in with it.
func TestInspectorRail_AgentsMapNestsAChildsChild(t *testing.T) {
	r := InspectorRail{
		Agents: []InspectorAgent{
			{Name: "orchestrator", Detail: "round 3", Self: true, State: FanoutRunning},
			{Name: "writer-1", Detail: "docs/loop.md", Depth: 1, State: FanoutRunning},
			{Name: "reader-2", Detail: "round.go", Depth: 2, State: FanoutRunning},
		},
	}
	var parent, nested, under string
	for _, line := range r.Lines(InspectorMaxWidth, 0) {
		switch plain := stripANSI(line); {
		case strings.Contains(plain, "writer-1"):
			parent = plain
		case strings.Contains(plain, "reader-2"):
			nested = plain
		case strings.Contains(plain, "round.go"):
			under = plain
		}
	}
	if !strings.HasPrefix(parent, "  ◇ writer-1") {
		t.Fatalf("a session the run started keeps the block's indent: %q", parent)
	}
	if !strings.HasPrefix(nested, "  └◇ reader-2") {
		t.Fatalf("a session a session started is drawn one column in: %q", nested)
	}
	if !strings.HasPrefix(under, "     ") {
		t.Fatalf("the nested session's own line moves in with it: %q", under)
	}
}

// TestInspectorRail_AgentsMapMovesASubtreeWhole: a session another session
// started stays directly under its parent whatever floats. A failed sibling
// keeps its place, a blocked one floats over the pair rather than into it,
// a grandchild's request floats its parent with it, and a finished parent
// with a live descendant is not folded out from over the corner.
func TestInspectorRail_AgentsMapMovesASubtreeWhole(t *testing.T) {
	names := func(r InspectorRail) string {
		shown, _ := r.mappedAgents()
		var got []string
		for _, a := range shown {
			got = append(got, a.Name)
		}
		return strings.Join(got, ",")
	}
	self := InspectorAgent{Name: "orchestrator", Self: true, State: FanoutRunning}
	cases := []struct {
		name   string
		agents []InspectorAgent
		want   string
	}{
		{
			name: "a failed sibling stays beside the pair",
			agents: []InspectorAgent{self,
				{Name: "writer-1", Outcome: "failed", Depth: 1, State: FanoutFailed},
				{Name: "writer-3", Depth: 1, State: FanoutRunning},
				{Name: "reader-3a", Depth: 2, State: FanoutRunning},
			},
			want: "orchestrator,writer-1,writer-3,reader-3a",
		},
		{
			name: "a blocked sibling floats over the pair, not into it",
			agents: []InspectorAgent{self,
				{Name: "writer-3", Depth: 1, State: FanoutRunning},
				{Name: "reader-3a", Depth: 2, State: FanoutRunning},
				{Name: "writer-1", Outcome: "failed", Depth: 1, State: FanoutFailed},
				{Name: "writer-4", Depth: 1, State: FanoutBlocked},
			},
			want: "orchestrator,writer-4,writer-3,reader-3a,writer-1",
		},
		{
			name: "a grandchild's request floats its parent with it",
			agents: []InspectorAgent{self,
				{Name: "writer-1", Outcome: "failed", Depth: 1, State: FanoutFailed},
				{Name: "writer-3", Depth: 1, State: FanoutRunning},
				{Name: "reader-3a", Depth: 2, State: FanoutBlocked},
			},
			want: "orchestrator,writer-3,reader-3a,writer-1",
		},
		{
			name: "a finished parent is not folded from over a live child",
			agents: []InspectorAgent{self,
				{Name: "writer-1", Outcome: "done", Depth: 1, State: FanoutDone},
				{Name: "reader-1a", Depth: 2, State: FanoutRunning},
				{Name: "writer-2", Outcome: "done", Depth: 1, State: FanoutDone},
				{Name: "writer-3", Outcome: "failed", Depth: 1, State: FanoutFailed},
				{Name: "writer-4", Outcome: "done", Depth: 1, State: FanoutDone},
			},
			want: "orchestrator,writer-1,reader-1a,writer-3,writer-4",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := names(InspectorRail{Agents: tc.agents}); got != tc.want {
				t.Fatalf("the map draws %s, want %s", got, tc.want)
			}
		})
	}
}

// TestInspectorRail_AgentsMapShedsAChildWithItsParent: a rail short of
// height gives up a nested session before the session that started it, so at
// a height with room for one of the pair but not both, the one left is the
// parent and the corner never hangs under a stranger. A finished parent over
// a child still working is kept with it, and wherever a session has gone the
// marker counts it.
func TestInspectorRail_AgentsMapShedsAChildWithItsParent(t *testing.T) {
	self := InspectorAgent{Name: "orchestrator", Detail: "round 3", Self: true, State: FanoutRunning}
	cases := []struct {
		name   string
		agents []InspectorAgent
	}{
		{
			name: "a finished pair",
			agents: []InspectorAgent{self,
				{Name: "writer-1", Detail: "wrote two files", Outcome: "done", Depth: 1, State: FanoutDone},
				{Name: "reader-1a", Detail: "read the loop", Outcome: "done", Depth: 2, State: FanoutDone},
				{Name: "writer-2", Detail: "internal/agent/loop.go", Depth: 1, State: FanoutRunning},
			},
		},
		{
			name: "a finished parent over a child still working",
			agents: []InspectorAgent{self,
				{Name: "writer-1", Detail: "wrote two files", Outcome: "done", Depth: 1, State: FanoutDone},
				{Name: "reader-1a", Detail: "read the loop", Depth: 2, State: FanoutRunning},
				{Name: "writer-2", Detail: "wrote a test", Outcome: "failed", Depth: 1, State: FanoutFailed},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := InspectorRail{Agents: tc.agents}
			full := len(r.Lines(InspectorMaxWidth, 0))
			childShed := false
			for h := full; h >= 3; h-- {
				v := stripANSI(strings.Join(r.Lines(InspectorMaxWidth, h), "\n"))
				child, parent := strings.Contains(v, "reader-1a"), strings.Contains(v, "writer-1")
				if child && !parent {
					t.Fatalf("at height %d the child is drawn without its parent:\n%s", h, v)
				}
				if parent && !child {
					childShed = true
					if !strings.Contains(v, "… ") {
						t.Fatalf("at height %d a session went and no marker counts it:\n%s", h, v)
					}
				}
			}
			if !childShed {
				t.Fatalf("no height kept the parent and shed the child")
			}
		})
	}
}

// A check-slot wait is counted as waiting in the map's heading, the way the
// fan-out header counts it: nobody held that child.
func TestInspectorRail_TallyCountsASlotWaitAsWaiting(t *testing.T) {
	r := InspectorRail{Agents: []InspectorAgent{
		{Name: "orchestrator", Self: true, State: FanoutRunning},
		{Name: "a", State: FanoutHeld, SlotWait: 2},
		{Name: "b", State: FanoutHeld},
	}}
	if got := ansi.Strip(r.childTally()); !strings.Contains(got, "1 held · 1 waiting") {
		t.Fatalf("the map's tally = %q", got)
	}
}

// Working children fold past a preset at each level of delegation, oldest
// first, whatever height the rail has, and the marker says what state the
// folded ones are in. A child waiting on you never folds and takes its place
// in the preset first, the focused child never folds, and a parent stays
// while a child under it is drawn
// (docs/interface/surfaces.md#the-inspector-rail).
func TestInspectorRail_RunningChildrenFoldAtThePreset(t *testing.T) {
	self := InspectorAgent{Name: "orchestrator", Detail: "round 3", Self: true, Focused: true, State: FanoutRunning}
	shown := func(r InspectorRail) map[string]bool {
		s, _ := r.mappedAgents()
		names := make(map[string]bool, len(s))
		for _, a := range s {
			names[a.Name] = true
		}
		return names
	}

	t.Run("nine running keep the three newest", func(t *testing.T) {
		agents := []InspectorAgent{self}
		for i := 1; i <= 9; i++ {
			agents = append(agents, InspectorAgent{Name: fmt.Sprintf("writer-%d", i), Detail: "pkg", Depth: 1, State: FanoutRunning})
		}
		agents = append(agents, InspectorAgent{Name: "writer-10", Detail: "wrote a file", Outcome: "done", Depth: 1, State: FanoutDone})
		r := InspectorRail{Agents: agents}
		got := shown(r)
		for i := 1; i <= 9; i++ {
			name := fmt.Sprintf("writer-%d", i)
			if got[name] != (i > 9-inspectorAgentsRunning) {
				t.Fatalf("%s drawn=%v; the preset keeps the newest %d running", name, got[name], inspectorAgentsRunning)
			}
		}
		if !got["orchestrator"] || !got["writer-10"] {
			t.Fatalf("the orchestrator and a finished child within its own budget stay: %v", got)
		}
		view := stripANSI(r.View(InspectorMaxWidth, 0))
		if !strings.Contains(view, "… 6 more · 6 working") {
			t.Fatalf("the marker counts six sessions and says they are running:\n%s", view)
		}
	})

	t.Run("with the default slots the queued fold before the working", func(t *testing.T) {
		agents := []InspectorAgent{self}
		for i := 1; i <= 9; i++ {
			state := FanoutRunning
			if i > 3 {
				state = FanoutQueued
			}
			agents = append(agents, InspectorAgent{Name: fmt.Sprintf("writer-%d", i), Detail: "pkg", Depth: 1, State: state})
		}
		r := InspectorRail{Agents: agents}
		got := shown(r)
		for i := 1; i <= 9; i++ {
			name := fmt.Sprintf("writer-%d", i)
			if got[name] != (i <= 3) {
				t.Fatalf("%s drawn=%v; the three working stay and the six queued fold", name, got[name])
			}
		}
		if view := stripANSI(r.View(InspectorMaxWidth, 0)); !strings.Contains(view, "… 6 more · 6 working") {
			t.Fatalf("the marker spells queued the way the heading does:\n%s", view)
		}
	})

	t.Run("blocked children take their places first", func(t *testing.T) {
		r := InspectorRail{Agents: []InspectorAgent{self,
			{Name: "writer-1", Detail: "pkg", Depth: 1, State: FanoutRunning},
			{Name: "reviewer-2", Detail: "waiting approval", Depth: 1, State: FanoutBlocked},
			{Name: "writer-3", Detail: "pkg", Depth: 1, State: FanoutRunning},
			{Name: "reviewer-4", Detail: "waiting approval", Depth: 1, State: FanoutBlocked},
			{Name: "writer-5", Detail: "pkg", Depth: 1, State: FanoutRunning},
		}}
		got := shown(r)
		for name, want := range map[string]bool{
			"reviewer-2": true, "reviewer-4": true, "writer-5": true, "writer-1": false, "writer-3": false,
		} {
			if got[name] != want {
				t.Fatalf("%s drawn=%v, want %v", name, got[name], want)
			}
		}
		if view := stripANSI(r.View(InspectorMaxWidth, 0)); !strings.Contains(view, "… 2 more · 2 working") {
			t.Fatalf("the marker names the two running children it hid:\n%s", view)
		}
	})

	t.Run("the focused child never folds", func(t *testing.T) {
		agents := []InspectorAgent{{Name: "orchestrator", Self: true, State: FanoutRunning}}
		for i := 1; i <= 5; i++ {
			agents = append(agents, InspectorAgent{Name: fmt.Sprintf("writer-%d", i), Depth: 1, State: FanoutRunning, Focused: i == 1})
		}
		got := shown(InspectorRail{Agents: agents})
		if !got["writer-1"] || got["writer-2"] || got["writer-3"] || !got["writer-5"] {
			t.Fatalf("the focused oldest child stays and takes a place: %v", got)
		}
	})

	t.Run("each level has its own preset, and a parent stays over a drawn child", func(t *testing.T) {
		agents := []InspectorAgent{self,
			{Name: "writer-1", Depth: 1, State: FanoutRunning},
			{Name: "reader-1a", Depth: 2, State: FanoutRunning},
		}
		for i := 2; i <= 4; i++ {
			agents = append(agents, InspectorAgent{Name: fmt.Sprintf("writer-%d", i), Depth: 1, State: FanoutRunning})
		}
		got := shown(InspectorRail{Agents: agents})
		if !got["reader-1a"] || !got["writer-1"] {
			t.Fatalf("the nested child is within its level's preset and keeps its parent: %v", got)
		}
	})

	t.Run("a marker over finished children only stays a bare count", func(t *testing.T) {
		agents := []InspectorAgent{self}
		for i := 1; i <= 4; i++ {
			agents = append(agents, InspectorAgent{Name: fmt.Sprintf("reader-%d", i), Detail: "read", Outcome: "done", Depth: 1, State: FanoutDone})
		}
		view := stripANSI(InspectorRail{Agents: agents}.View(InspectorMaxWidth, 0))
		if !strings.Contains(view, "… 2 more") || strings.Contains(view, "more ·") {
			t.Fatalf("finished children fold behind a bare count:\n%s", view)
		}
	})
}

// TestRail_AgentRowsAreStatic: the AGENTS block draws a running child as its
// kind glyph and a still `▸` in the spin colour beside what it is doing —
// the mark the kit's glyph table gives running — and never a spinner frame,
// whatever the child is doing. The budget's bar still takes the mark's place
// past half, and a stopped child carries neither.
func TestRail_AgentRowsAreStatic(t *testing.T) {
	r := InspectorRail{Agents: []InspectorAgent{
		{Name: "orchestrator", Detail: "round 3 · streaming…", Self: true, State: FanoutRunning},
		{Name: "writer-1", Detail: "docs/loop.md", Tools: 4, State: FanoutRunning, Depth: 1},
		{Name: "reader-3", Detail: "survey internal/ui", State: FanoutRunning, Depth: 1,
			Fresh: 210_000, Budget: 300_000},
		{Name: "tester-4", Detail: "go test ./internal/agent", State: FanoutRunning, Depth: 1,
			Step: 2, Steps: 5},
	}}
	raw := r.View(InspectorMaxWidth, 0)
	view := stripANSI(raw)
	if strings.ContainsAny(view, "⠋⠙⠹⠸⠼⠴⠦⠧") {
		t.Fatalf("the AGENTS block draws a spinner frame:\n%s", view)
	}
	lines := strings.Split(view, "\n")
	has := func(want string) bool {
		for _, l := range lines {
			if strings.Join(strings.Fields(l), " ") == want {
				return true
			}
		}
		return false
	}
	for _, want := range []string{
		"◇ writer-1 running", "▸ docs/loop.md · 4 tools", "round 3 · streaming…",
		"◇ reader-3 running", "◇ tester-4 running",
	} {
		if !has(want) {
			t.Errorf("the rail lacks the row %q:\n%s", want, view)
		}
	}
	if !strings.Contains(raw, sty.spinText.Render("▸ docs/loop.md")) {
		t.Errorf("the running mark is in the spin colour:\n%s", raw)
	}
	if strings.Contains(view, "▸ survey internal/ui") || strings.Contains(view, "▸ go test") {
		t.Errorf("a lane with a bar does not also carry the running mark:\n%s", view)
	}
}

// Every row of the map states its state in the same column, running and the
// orchestrator's own included, so the second line is never the only place it is
// said (docs/interface/surfaces.md#the-inspector-rail).
func TestInspectorRail_EveryRowStatesItsStateBesideTheSpend(t *testing.T) {
	r := InspectorRail{Agents: []InspectorAgent{
		{Name: "orchestrator", Detail: "round 8 · running…", Spend: "$0.29", Self: true, State: FanoutRunning},
		{Name: "a-done", Outcome: "done", Detail: "5 PASS", Spend: "$0.34", State: FanoutDone},
		{Name: "a-running", Detail: "docs/loop.md", Spend: "$1.04", State: FanoutRunning},
		{Name: "a-blocked", Detail: "waiting approval: apply patch", Spend: "$0.02", State: FanoutBlocked},
		{Name: "a-queued", Spend: "$0.00", State: FanoutQueued},
	}}
	view := ansi.Strip(r.View(InspectorMaxWidth, 0))
	for name, want := range map[string]string{
		"orchestrator": "running  $0.29",
		"a-done":       "done  $0.34",
		"a-running":    "running  $1.04",
		"a-blocked":    "needs you  $0.02",
		"a-queued":     "queued  $0.00",
	} {
		found := false
		for _, l := range strings.Split(view, "\n") {
			if strings.Contains(l, name) && strings.HasSuffix(strings.TrimRight(l, " "), want) {
				found = true
			}
		}
		if !found {
			t.Errorf("the %s row does not end on %q:\n%s", name, want, view)
		}
	}
}

// The heading counts every row under it, the orchestrator included; working
// folds running and blocked, and the settled ones are counted beside the live
// ones rather than left to the rows.
func TestInspectorRail_TallyCountsEveryRowUnderIt(t *testing.T) {
	for _, tc := range []struct {
		name   string
		agents []InspectorAgent
		want   string
	}{
		{"orchestrator and children", []InspectorAgent{
			{Name: "orchestrator", Self: true, State: FanoutRunning},
			{Name: "a", State: FanoutDone}, {Name: "b", State: FanoutDone},
			{Name: "c", State: FanoutRunning}, {Name: "d", State: FanoutBlocked},
		}, "3 working · 2 done"},
		{"an idle orchestrator is not working", []InspectorAgent{
			{Name: "orchestrator", Self: true, State: FanoutIdle},
			{Name: "a", State: FanoutDone}, {Name: "b", State: FanoutFailed},
		}, "1 done · 1 failed"},
		{"held and waiting keep their words", []InspectorAgent{
			{Name: "orchestrator", Self: true, State: FanoutRunning},
			{Name: "a", State: FanoutHeld}, {Name: "b", State: FanoutHeld, SlotWait: 1},
		}, "1 held · 1 waiting · 1 working"},
		{"a child with no report", []InspectorAgent{
			{Name: "orchestrator", Self: true, State: FanoutRunning},
			{Name: "a", State: FanoutUnreported},
		}, "1 working · 1 no report"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ansi.Strip(InspectorRail{Agents: tc.agents}.childTally()); got != tc.want {
				t.Fatalf("tally = %q, want %q", got, tc.want)
			}
		})
	}
}
