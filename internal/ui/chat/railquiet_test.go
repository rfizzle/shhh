package chat

import (
	"strings"
	"testing"

	"github.com/rfizzle/agentcore/reading"
)

// With the rail on screen the context and the bill are the rail's, and the
// frame's line under the input leaves them out; with the rail hidden the line
// carries them, since nothing else on screen does.
func TestFrameLine_DropsContextAndSpendWithTheRailOnScreen(t *testing.T) {
	m := frameModel(t, 130, 40)
	if !m.twoPane() {
		t.Fatal("a 130-column terminal splits")
	}
	line := stripANSI(m.frameVitals(m.frameLayout(), m.contentWidth()))
	for _, gone := range []string{"context ", "$", "↑"} {
		if strings.Contains(line, gone) {
			t.Errorf("with the rail on screen the frame's line does not say %q: %q", gone, line)
		}
	}
	if !strings.Contains(line, "⏸ manual") {
		t.Errorf("the mode stays: %q", line)
	}
	vitals := stripANSI(strings.Join(m.inspectorData().Lines(46, 0), "\n"))
	if !strings.Contains(vitals, "context ") || !strings.Contains(vitals, "$") {
		t.Errorf("the rail's vitals line carries both:\n%s", vitals)
	}

	m = frameModel(t, 129, 40)
	if m.twoPane() {
		t.Fatal("a 129-column terminal does not split")
	}
	line = stripANSI(m.frameVitals(m.frameLayout(), m.contentWidth()))
	for _, want := range []string{"context ", "$"} {
		if !strings.Contains(line, want) {
			t.Errorf("with the rail hidden the frame's line says %q: %q", want, line)
		}
	}
}

// The rail is quiet unless the setting asks for every block, and the setting
// taken from the settings screen moves it the way the other display settings
// move.
func TestRail_TheFullRailSettingRestoresEveryBlock(t *testing.T) {
	m := frameModel(t, 144, 40)
	if !m.inspectorData().Quiet {
		t.Fatal("the rail is quiet by default")
	}
	from := m.settingsNow()
	to := from
	to.FullRail = true
	m.takeSettings(from, to)
	rail := m.inspectorData()
	if rail.Quiet {
		t.Fatal("the setting draws every block")
	}
	if !m.settingsNow().FullRail {
		t.Fatal("the session runs on the setting it took")
	}
	view := stripANSI(strings.Join(rail.Lines(46, 0), "\n"))
	for _, want := range []string{"CONTEXT", "SPEND"} {
		if !strings.Contains(view, want) {
			t.Errorf("the full rail draws %s:\n%s", want, view)
		}
	}
}

// The rail in full is every block whatever the setting: the one screen that
// puts back what the quiet rail leaves to its doors.
func TestRailScreen_IsTheFullRailOnTheQuietOne(t *testing.T) {
	m := frameModel(t, 144, 40)
	if m.fullRail().Quiet {
		t.Fatal("the rail in full draws every block")
	}
}

// A reading the person asked for with /status is drawn on the quiet rail
// while it is current, whatever it says; the next reading the schedule takes
// is not.
func TestSummary_AReadingAskedForIsMarkedUntilTheNextLands(t *testing.T) {
	m := frameModel(t, 144, 40)
	m.summary.writer = reading.NewSummarizer(&readingProvider{}, reading.SummaryConfig{Model: "fast"})
	if _, cmd := m.summaryStatus(); cmd == nil {
		t.Fatal("/status forces a reading")
	}
	land := func() {
		m.finishSummary(summaryDoneMsg{runID: m.summary.runID, gen: m.summary.gen,
			verdict: reading.SummaryVerdict{Text: "Fine.", State: reading.SummaryOnTarget, Round: 1}})
	}
	land()
	if s := m.inspectorSummary(); s == nil || !s.Asked {
		t.Fatalf("the reading asked for is marked: %+v", s)
	}
	m.summary.inFlight = true
	land()
	if s := m.inspectorSummary(); s == nil || s.Asked {
		t.Fatalf("a reading nobody asked for is not: %+v", s)
	}
	// A steer discards the reading /status asked for, and the next one the
	// schedule takes is not that answer.
	m.summaryStatus()
	m.summarySteered()
	m.summary.inFlight = true
	land()
	if s := m.inspectorSummary(); s == nil || s.Asked {
		t.Fatalf("a reading after the asked one was discarded is not marked: %+v", s)
	}
}
