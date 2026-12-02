package components

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/rfizzle/shhh/internal/ui/golden"
)

// spendFixture is a session's bill: the total, two models — the session's
// own with its turns and a classifier, the small one with the summary and a
// child's share — two children, and three turns, the newest still running.
func spendFixture() []SpendRow {
	return []SpendRow{
		{Kind: SpendTotal, Cost: "$0.4210", Tokens: "↑182.4k ↓9.1k · 96.0k cached", Requests: 23,
			Parts: []SpendPart{
				{Word: "main", Cost: "$0.3620", Tokens: "↑140.2k ↓7.8k · 96.0k cached", Requests: 14},
				{Word: "classifier", Cost: "$0.0030", Tokens: "↑12.0k ↓120", Requests: 4},
				{Word: "summary", Cost: "$0.0010", Tokens: "↑6.2k ↓410", Requests: 2},
				{Word: "sub-agent", Cost: "$0.0550", Tokens: "↑24.0k ↓770", Requests: 3},
			}},
		{Kind: SpendModel, Name: "claude-opus-5-5", Cost: "$0.3650", Children: "$0.0520",
			Tokens: "↑152.2k ↓7.9k · 96.0k cached", Requests: 18,
			Parts: []SpendPart{
				{Word: "main", Cost: "$0.3620", Tokens: "↑140.2k ↓7.8k · 96.0k cached", Requests: 14},
				{Word: "classifier", Cost: "$0.0030", Tokens: "↑12.0k ↓120", Requests: 4},
			}},
		{Kind: SpendModel, Name: "claude-haiku-4-5", Cost: "$0.0010", Children: "$0.0030",
			Tokens: "↑6.2k ↓410", Requests: 2,
			Parts: []SpendPart{{Word: "summary", Cost: "$0.0010", Tokens: "↑6.2k ↓410", Requests: 2}}},
		{Kind: SpendChild, Name: "writer-1", Cost: "$0.0520", Models: []string{"claude-opus-5-5"},
			Tokens: "↑20.0k ↓600", Requests: 2},
		{Kind: SpendChild, Name: "researcher-1", Cost: "$0.0030", Models: []string{"claude-haiku-4-5"},
			Tokens: "↑4.0k ↓170", Requests: 1},
		{Kind: SpendTurn, Cost: "$0.0410", Turn: &TurnsItem{N: 3, Running: &InspectorTurn{Running: true}}},
		{Kind: SpendTurn, Cost: "$0.2870", Turn: &TurnsItem{N: 2, Close: &TurnClose{Spend: "$0.2870", Elapsed: "2m 10s"}}},
		{Kind: SpendTurn, Cost: "$0.0930", Turn: &TurnsItem{N: 1, Close: &TurnClose{State: TurnCancelled, Spend: "$0.0930", Elapsed: "31s"}}},
	}
}

// spendScreen is the screen over the fixture with the pointer on focus.
func spendScreen(focus int) *SpendScreen {
	s := &SpendScreen{Rows: spendFixture(), MaxLines: 24}
	s.Focus = focus
	return s
}

// pausedSpendScreen is the screen over the fixture with the running turn
// replaced by one stopped at its round limit, the pointer on it.
func pausedSpendScreen() *SpendScreen {
	s := spendScreen(5)
	s.Rows[5] = SpendRow{Kind: SpendTurn, Cost: "$0.0410", Turn: &TurnsItem{N: 3,
		Paused: &TurnsPause{Used: 50, Limit: 50, Elapsed: "4m 12s", Spend: "$0.0410"}}}
	return s
}

// planSpendScreen is the screen over a session the ChatGPT plan paid for: no
// dollar figure anywhere, the tokens and requests in place of one, and where
// the allowance is managed.
func planSpendScreen(focus int) *SpendScreen {
	const usage = "https://chatgpt.com/settings/usage"
	s := &SpendScreen{MaxLines: 24, Rows: []SpendRow{
		{Kind: SpendTotal, Cost: "~152.2k tok", Tokens: "↑140.2k ↓12.0k", Requests: 18, OnPlan: true, PlanUsage: usage,
			Parts: []SpendPart{
				{Word: "main", Cost: "~148.0k tok", Tokens: "↑140.2k ↓7.8k", Requests: 14},
				{Word: "classifier", Cost: "~4.2k tok", Tokens: "↑4.1k ↓120", Requests: 4},
			}},
		{Kind: SpendModel, Name: "gpt-5.6-terra", Cost: "~152.2k tok", Tokens: "↑140.2k ↓12.0k", Requests: 18,
			OnPlan: true, PlanUsage: usage,
			Parts: []SpendPart{
				{Word: "main", Cost: "~148.0k tok", Tokens: "↑140.2k ↓7.8k", Requests: 14},
				{Word: "classifier", Cost: "~4.2k tok", Tokens: "↑4.1k ↓120", Requests: 4},
			}},
		{Kind: SpendTurn, Cost: "~38.0k tok", Turn: &TurnsItem{N: 1, Close: &TurnClose{Spend: "~38.0k tok", Elapsed: "1m 02s"}}},
	}}
	s.Focus = focus
	return s
}

// A turn stopped at its round limit is on the bill under the pause row's
// mark and word, at the figure it kept, and its account says how long it ran
// and the rounds it used.
func TestSpendScreen_APausedTurnIsItsPauseRowsFigures(t *testing.T) {
	view := ansi.Strip(pausedSpendScreen().View(130))
	for _, want := range []string{"⚠ turn 3", "paused", "$0.0410", "took         4m 12s", "rounds       50 of 50 used"} {
		if !strings.Contains(view, want) {
			t.Errorf("the paused turn is missing %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "no figures kept") {
		t.Errorf("a paused turn was drawn as one whose figures were not kept:\n%s", view)
	}
}

// The list is the total and the bill three ways under headings, a model in
// the SPEND block's own words, and the header counts the cuts beside the
// total.
func TestSpendScreen_ListsTheBillThreeWays(t *testing.T) {
	view := ansi.Strip(spendScreen(0).View(130))
	for _, want := range []string{
		"/stats", "2 models · 2 children · 3 turns", "$0.4210 spent", "[esc] back",
		"session total", "by model", "claude-opus-5-5", "main · classifier · $0.0520 ◇",
		"by child", "◇ writer-1", "by turn", "▸ turn 3", "running", "■ turn 1", "cancelled",
		"by kind of request", "sub-agent", "96.0k cached",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("the screen is missing %q:\n%s", want, view)
		}
	}
}

// A model's account is each kind of request with what it cost and was billed
// for, and what its children cost after their ◇.
func TestSpendScreen_AModelsAccountIsItsKinds(t *testing.T) {
	view := ansi.Strip(spendScreen(1).View(130))
	for _, want := range []string{"model", "classifier", "$0.0030 · ↑12.0k ↓120 · 4 requests", "children", "$0.0520 ◇"} {
		if !strings.Contains(view, want) {
			t.Errorf("the model's account is missing %q:\n%s", want, view)
		}
	}
}

// The pointer walks the rows over the headings, enter on a turn leaves with
// that turn and anywhere else does nothing, and esc leaves.
func TestSpendScreen_EnterOpensATurnAndNothingElse(t *testing.T) {
	s := spendScreen(0)
	s.View(130)
	if done, _ := s.Update(tea.KeyPressMsg{Code: tea.KeyEnter}); done {
		t.Fatal("enter on the total should do nothing")
	}
	for range 5 {
		s.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	}
	if s.Focus != 5 || s.Rows[s.Focus].Kind != SpendTurn {
		t.Fatalf("five steps down from the total is the newest turn, got row %d", s.Focus)
	}
	if !strings.Contains(ansi.Strip(s.View(130)), "[enter] open the turn") {
		t.Fatalf("a turn under the pointer offers to open it:\n%s", ansi.Strip(s.View(130)))
	}
	done, result := s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !done || result.Turn != 3 {
		t.Fatalf("enter on turn 3: done %v, turn %d", done, result.Turn)
	}
	if done, result := s.Update(tea.KeyPressMsg{Code: tea.KeyEscape}); !done || result.Turn != 0 {
		t.Fatal("esc should leave with nothing")
	}
}

// Nothing a narrow screen draws runs past the terminal.
func TestSpendScreen_NarrowStaysInside(t *testing.T) {
	s := spendScreen(1)
	s.MaxLines = 40
	for _, line := range strings.Split(s.View(60), "\n") {
		if lipgloss.Width(line) > 60 {
			t.Errorf("a row ran past the terminal: %q", ansi.Strip(line))
		}
	}
}

// A session that has spent nothing opens on a sentence saying so.
func TestSpendScreen_EmptySaysNothingWasBilled(t *testing.T) {
	s := &SpendScreen{MaxLines: 12}
	view := ansi.Strip(s.View(130))
	if !strings.Contains(view, "the session has not been billed for anything yet") || strings.Contains(view, "spent") {
		t.Errorf("the empty screen:\n%s", view)
	}
	if done, _ := s.Update(tea.KeyPressMsg{Code: tea.KeyEnter}); done {
		t.Fatal("enter on an empty screen should do nothing")
	}
}

// longContextSpendScreen is the fixture with three of the total's requests
// and two of the first model's billed at the higher rate.
func longContextSpendScreen(focus int) *SpendScreen {
	s := spendScreen(focus)
	s.Rows[0].LongContext = LongContextLine(3, s.Rows[0].Requests)
	s.Rows[1].LongContext = LongContextLine(2, s.Rows[1].Requests)
	return s
}

// A row with no request at the higher rate says nothing of it, and the
// sentence counts against the requests the figure covers.
func TestSpendScreen_LongContextLine(t *testing.T) {
	if got := LongContextLine(0, 41); got != "" {
		t.Fatalf("no long-context request, line = %q", got)
	}
	if got := LongContextLine(3, 41); got != "3 of 41 requests at the long-context rate" {
		t.Fatalf("line = %q", got)
	}
	if got := LongContextLine(1, 1); got != "1 of 1 request at the long-context rate" {
		t.Fatalf("line = %q", got)
	}
	if view := ansi.Strip(spendScreen(0).View(130)); strings.Contains(view, "long-context") {
		t.Fatalf("an untiered bill mentions the tier:\n%s", view)
	}
	if view := ansi.Strip(longContextSpendScreen(0).View(130)); !strings.Contains(view, "billed") || !strings.Contains(view, "at the long-context rate") {
		t.Fatalf("the total carries the line:\n%s", view)
	}
}

// TestGolden_SpendScreenLongContext captures the total and a model whose
// requests were billed at the higher rate.
func TestGolden_SpendScreenLongContext(t *testing.T) {
	captureGolden(t, "spend-screen-long-context", "the spend screen with long-context requests", goldenWidths, func(width int) []golden.Panel {
		return []golden.Panel{
			{Label: "the total · how many of its requests were billed at the higher rate", View: longContextSpendScreen(0).View(width)},
			{Label: "a model · its own count", View: longContextSpendScreen(1).View(width)},
		}
	})
}

// TestGolden_SpendScreen captures `/stats` over a bill of two models, two
// children and three turns: the pointer on the total, on a model, on a
// child and on a turn, on a turn paused at its round limit, and a session
// that has spent nothing.
func TestGolden_SpendScreen(t *testing.T) {
	captureGolden(t, "spend-screen", "the spend screen", goldenWidths, func(width int) []golden.Panel {
		return []golden.Panel{
			{Label: "the total · the whole bill by kind of request", View: spendScreen(0).View(width)},
			{Label: "a model · its own kinds of request, and its children's share after the ◇", View: spendScreen(1).View(width)},
			{Label: "a child · its share by name, and the model it ran on", View: spendScreen(3).View(width)},
			{Label: "a turn · its cost as its close states it, enter opens it on the turns screen", View: spendScreen(6).View(width)},
			{Label: "a paused turn · the figure its pause row kept, the time and rounds it used", View: pausedSpendScreen().View(width)},
			{Label: "on the plan · the total says the cost is on the plan, and where it is managed", View: planSpendScreen(0).View(width)},
			{Label: "on the plan · a turn is tokens, never a dollar figure", View: planSpendScreen(2).View(width)},
			{Label: "empty · a session that has spent nothing", View: (&SpendScreen{MaxLines: 12}).View(width)},
		}
	})
}
