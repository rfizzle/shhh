package components

import (
	"strings"
	"testing"
)

// A fold that would swallow one row draws the row: the foot costs the same
// row, and says less than the row does.
func TestFoldKeep(t *testing.T) {
	for _, c := range []struct{ total, limit, want int }{
		{0, 3, 0}, {2, 3, 2}, {3, 3, 3}, {4, 3, 4}, {5, 3, 3}, {9, 3, 3},
	} {
		if got := FoldKeep(c.total, c.limit); got != c.want {
			t.Errorf("FoldKeep(%d, %d) = %d, want %d", c.total, c.limit, got, c.want)
		}
	}
}

func TestActivityRow_ABodyOneLinePastItsBoundIsShownWhole(t *testing.T) {
	row := func(n int) string {
		r := ActivityRow{Verb: "run", Target: "go test", Expanded: true, MaxDetail: 3}
		for i := 0; i < n; i++ {
			r.Detail = append(r.Detail, "detail line "+string(rune('a'+i)))
		}
		return stripANSI(r.View(80))
	}
	if got := row(4); strings.Contains(got, "more line") || !strings.Contains(got, "detail line d") {
		t.Errorf("a body one past its bound should be whole:\n%s", got)
	}
	if got := row(5); !strings.Contains(got, "… 2 more lines") || strings.Contains(got, "detail line d") {
		t.Errorf("a body two past its bound should fold and count:\n%s", got)
	}
}
