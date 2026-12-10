package components

import (
	"strings"
	"testing"
)

// whoseRail is a rail with every block that is one agent's, and the two that
// are the session's, populated.
func whoseRail(whose string) InspectorRail {
	return InspectorRail{
		Whose:   whose,
		Summary: &InspectorSummary{Text: "Auditing the repo.", State: SummaryOnTarget, Round: 8},
		Turn:    &InspectorTurn{Step: 2, Tools: 10},
		Agents:  []InspectorAgent{{Name: "writer-1", State: FanoutRunning}},
		Context: &InspectorContext{Pct: 6, Tokens: 61000, Window: 1000000},
		Spend:   &InspectorSpend{Session: "$2.46", Lead: true, Breakdown: "orchestrator $0.29 · agents $2.14 · other $0.03"},
	}
}

func headingRows(view string) map[string]string {
	rows := map[string]string{}
	for _, line := range strings.Split(stripANSI(view), "\n") {
		for _, h := range []string{RailSummary, RailTurn, RailAgents, RailContext, RailSpend} {
			if strings.HasPrefix(strings.TrimSpace(line), h) {
				rows[h] = line
			}
		}
	}
	return rows
}

// While a child holds the keyboard the blocks that are one agent's name it,
// and the session's own blocks are not labelled.
func TestInspectorRail_BlocksNameWhoseTheyAre(t *testing.T) {
	rows := headingRows(whoseRail("orchestrator").View(72, 0))
	for h, want := range map[string]string{
		RailSummary: "SUMMARY · orchestrator",
		RailTurn:    "THIS TURN · orchestrator",
		RailContext: "CONTEXT · orchestrator",
	} {
		if !strings.Contains(rows[h], want) {
			t.Errorf("%s heading = %q, want %q", h, rows[h], want)
		}
	}
	for _, h := range []string{RailAgents, RailSpend} {
		if strings.Contains(rows[h], "orchestrator") {
			t.Errorf("%s is the session's and is not labelled: %q", h, rows[h])
		}
	}
	// The right-hand fields stay.
	for h, want := range map[string]string{
		RailSummary: "as of round 8", RailTurn: "step 2", RailContext: "6% of 1.0M",
	} {
		if !strings.HasSuffix(strings.TrimRight(rows[h], " "), want) {
			t.Errorf("%s keeps its right-hand field %q: %q", h, want, rows[h])
		}
	}

	// With the keyboard in the session the headings are as they were.
	rows = headingRows(whoseRail("").View(72, 0))
	for _, h := range []string{RailSummary, RailTurn, RailContext} {
		if strings.Contains(rows[h], "·  ") || strings.Contains(rows[h], "orchestrator") {
			t.Errorf("%s carries no label in the session: %q", h, rows[h])
		}
	}
}

// At the narrowest rail the label gives way before the right-hand field does.
func TestInspectorRail_TheLabelGivesWayToTheField(t *testing.T) {
	rows := headingRows(whoseRail("orchestrator").View(InspectorWidth, 0))
	for h, want := range map[string]string{
		RailSummary: "as of round 8", RailTurn: "step 2", RailContext: "6% of 1.0M",
	} {
		row := strings.TrimRight(rows[h], " ")
		if !strings.HasSuffix(row, want) {
			t.Errorf("%s keeps %q at the narrow width: %q", h, want, row)
		}
		if !strings.HasPrefix(strings.TrimSpace(row), h) {
			t.Errorf("%s keeps its own name first: %q", h, row)
		}
	}
}

// SPEND leads with the session total and breaks it down on the line under.
func TestInspectorSpend_LeadsWithTheTotalAndBreaksItDown(t *testing.T) {
	lines := strings.Split(stripANSI(whoseRail("").View(72, 0)), "\n")
	for i, line := range lines {
		if !strings.Contains(line, "SPEND") {
			continue
		}
		if !strings.HasSuffix(strings.TrimRight(line, " "), "$2.46") {
			t.Fatalf("the heading leads with the session total: %q", line)
		}
		if got := strings.TrimSpace(lines[i+1]); got != "orchestrator $0.29 · agents $2.14 · other $0.03" {
			t.Fatalf("the breakdown is the second line: %q", got)
		}
		return
	}
	t.Fatal("no SPEND block")
}

// A breakdown wider than the rail wraps rather than clipping a figure.
func TestInspectorSpend_ABreakdownWrapsAtTheNarrowRail(t *testing.T) {
	view := stripANSI(whoseRail("").View(InspectorWidth, 0))
	for _, want := range []string{"orchestrator $0.29 · agents $2.14", "other $0.03"} {
		if !strings.Contains(view, want) {
			t.Fatalf("the narrow rail still says %q:\n%s", want, view)
		}
	}
}

// A session whose cost is not in dollars keeps the block it had: the turn on
// the heading and the total under it.
func TestInspectorSpend_TokensKeepToday(t *testing.T) {
	r := InspectorRail{Spend: &InspectorSpend{Turn: "~3.1k tok", Session: "~12.2k tok"}}
	view := stripANSI(r.View(72, 0))
	for _, want := range []string{"~3.1k tok", "session total · ~12.2k tok"} {
		if !strings.Contains(view, want) {
			t.Fatalf("an unpriced bill says %q:\n%s", want, view)
		}
	}
}
