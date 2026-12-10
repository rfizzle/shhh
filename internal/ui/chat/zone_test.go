package chat

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/rfizzle/shhh/internal/process"
	"github.com/rfizzle/shhh/internal/subagent"
)

// zoneSupervisor is a supervisor on the golden clock with n researchers
// running, held there by blockingEnv.
func zoneSupervisor(t *testing.T, n int) *subagent.Supervisor {
	t.Helper()
	sup := subagent.New(context.Background(), subagent.Options{Root: t.TempDir(), NewEnv: blockingEnv(), Now: goldenClock, MaxConcurrent: n})
	t.Cleanup(sup.Close)
	for _, task := range []string{"Say where the round counter is read.", "Say where the round limit is set.",
		"Say where the loop exits.", "Say where the ceiling is checked."}[:n] {
		spawnInto(t, sup, `{"role":"researcher","task":"`+task+`"}`)
	}
	waitFor(t, func() bool {
		for _, st := range sup.Snapshot() {
			if st.State != subagent.StateRunning {
				return false
			}
		}
		return len(sup.Snapshot()) == n
	})
	return sup
}

// zoneScreen is the whole screen at 110 columns, the colour taken off.
func zoneScreen(m Model) string {
	m.invalidateRenderCache()
	return ansi.Strip(m.screen())
}

// Normal is quiet: four agents working is one line that counts them, with
// the clock of the one that has run longest, and no row apiece.
func TestZone_FourHealthyAgentsDrawOneCountLine(t *testing.T) {
	holdClock(t)
	m := frameModel(t, 110, 40)
	m.wiring.Subagents = zoneSupervisor(t, 4)
	screen := zoneScreen(m)
	if !strings.Contains(screen, "▎▸ agents  4 · 4 working") {
		t.Fatalf("four agents working draw one count line:\n%s", screen)
	}
	for _, name := range []string{"researcher-1", "researcher-2", "researcher-3", "researcher-4"} {
		if strings.Contains(screen, name) {
			t.Errorf("a healthy agent gets no row of its own, but %s is on screen:\n%s", name, screen)
		}
	}
}

// A count of one says less than the agent's name, so one agent alone is
// named, with its task beside it.
func TestZone_OneAgentAloneIsNamed(t *testing.T) {
	holdClock(t)
	m := frameModel(t, 110, 40)
	m.wiring.Subagents = zoneSupervisor(t, 1)
	screen := zoneScreen(m)
	if !strings.Contains(screen, "▎▸ agent   researcher-1 · Say where the round counter is read.") {
		t.Fatalf("one agent alone is named on its own row:\n%s", screen)
	}
	if strings.Contains(screen, "agents  1") {
		t.Errorf("one agent is not a count:\n%s", screen)
	}
}

// An agent that wants the person gets a row of its own that says why, and
// the ones that are fine stay a count — the count's total is every agent the
// zone is about.
func TestZone_ABlockedAgentDrawsItsOwnRowWithItsReasonWhileTheOthersStayACount(t *testing.T) {
	holdClock(t)
	m := frameModel(t, 110, 40)
	agents := []subagent.Status{
		{Name: "researcher-1", Task: "Say where the round counter is read.", State: subagent.StateRunning, Started: goldenNow.Add(-time.Minute)},
		{Name: "writer-2", Task: "Thread the sentinel through the loop", State: subagent.StateBlocked,
			Detail: "waiting approval: apply patch (+12 −4, 1 file)", Started: goldenNow.Add(-160 * time.Second)},
		{Name: "researcher-3", Task: "Say where the loop exits.", State: subagent.StateRunning, Started: goldenNow.Add(-72 * time.Second)},
	}
	rows := strings.Split(ansi.Strip(m.standingView(agents, 110)), "\n")
	if len(rows) != 3 {
		t.Fatalf("a blocked agent's row and its reason, then the count, want 3 lines:\n%s", strings.Join(rows, "\n"))
	}
	if !strings.HasPrefix(rows[0], "  ▎⚠ agent   writer-2 · Thread the sentinel through the loop") ||
		!strings.HasSuffix(rows[0], "needs you   2m 40s") {
		t.Errorf("the blocked agent's row names it and says it needs you:\n%s", rows[0])
	}
	if strings.TrimSpace(rows[1]) != "apply patch (+12 −4, 1 file)" {
		t.Errorf("the line under it says what it waits on:\n%s", rows[1])
	}
	if !strings.HasPrefix(rows[2], "  ▎▸ agents  3 · 2 working") || !strings.HasSuffix(rows[2], "1m 12s") {
		t.Errorf("the others stay a count, with the longest one's clock:\n%s", rows[2])
	}
}

// A child that failed keeps its row, with what ended it, until the person
// sends the next prompt; the transcript is where it is read after that.
func TestZone_AFailedAgentStaysUntilTheNextPrompt(t *testing.T) {
	holdClock(t)
	m := frameModel(t, 110, 40)
	sup := zoneSupervisor(t, 2)
	m.wiring.Subagents = sup
	m.turnStarted = goldenNow.Add(-time.Minute)
	if err := sup.Kill("researcher-2"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { st, _ := sup.Get("researcher-2"); return st.State == subagent.StateFailed })
	screen := zoneScreen(m)
	if !strings.Contains(screen, "▎✗ agent   researcher-2 · Say where the round limit is set.") ||
		!strings.Contains(screen, "failed") {
		t.Fatalf("a failed agent draws its own row:\n%s", screen)
	}
	if !strings.Contains(screen, "▎▸ agent   researcher-1") {
		t.Errorf("the one left working is named:\n%s", screen)
	}
	m.turnStarted = goldenNow.Add(time.Second)
	if screen := zoneScreen(m); strings.Contains(screen, "researcher-2") {
		t.Errorf("the failed agent's row goes at the next prompt:\n%s", screen)
	}
}

// A background process has no row while it runs — the frame counts it — and
// one when it dies, with the last thing it wrote.
func TestZone_ADeadProcessDrawsARowAndARunningOneDoesNot(t *testing.T) {
	holdClock(t)
	h := &processHost{infos: []process.Info{
		{Name: "web", Command: "npm run dev", Running: true, Started: goldenNow.Add(-12 * time.Minute)},
		{Name: "api", Command: "go run ./cmd/api", ExitCode: 1, Started: goldenNow.Add(-5 * time.Minute), Ended: goldenNow.Add(-4 * time.Second)},
	}}
	m := withProcesses(frameModel(t, 110, 40), h)
	m.turnStarted = goldenNow.Add(-time.Minute)
	screen := zoneScreen(m)
	if !strings.Contains(screen, "▎✗ proc    api · go run ./cmd/api") || !strings.Contains(screen, "exited 1") {
		t.Fatalf("a dead process draws a row:\n%s", screen)
	}
	if !strings.Contains(screen, "warn: a deprecated option") {
		t.Errorf("the dead process's row carries its last line out:\n%s", screen)
	}
	if strings.Contains(screen, "proc    web") {
		t.Errorf("a running process has no row:\n%s", screen)
	}
	if !strings.Contains(screen, "1 process") {
		t.Errorf("the frame counts the running process:\n%s", screen)
	}
}

// Nothing running and nothing wanting the person: the zone is not drawn.
func TestZone_NothingRunningDrawsNoRows(t *testing.T) {
	holdClock(t)
	m := frameModel(t, 110, 40)
	m.wiring.Subagents = subagent.New(context.Background(), subagent.Options{Root: t.TempDir(), NewEnv: blockingEnv(), Now: goldenClock})
	t.Cleanup(m.wiring.Subagents.Close)
	m.framed = nil
	if got := m.liveTailHeight() + m.standingHeight(); got != 0 {
		t.Fatalf("an idle session spends %d rows on the zone, want none", got)
	}
}

// The frame's line under the input counts what runs beside the turn in
// words, agents and processes, rather than a glyph and a number.
func TestZone_TheFrameCountsAgentsAndProcessesInWords(t *testing.T) {
	holdClock(t)
	m := withProcesses(frameModel(t, 110, 40), newProcessHost())
	m.wiring.Subagents = zoneSupervisor(t, 2)
	bar := ansi.Strip(m.renderStatusBar(120))
	if !strings.Contains(bar, "2 agents · 2 processes") {
		t.Fatalf("the frame counts agents and processes in words: %q", bar)
	}
	if strings.Contains(bar, "◇2") {
		t.Errorf("the glyph count is gone: %q", bar)
	}
}
