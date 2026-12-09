package subagent

import (
	"strings"
	"testing"
	"time"
)

// A child standing in the parent's checkout is named when it made a writing
// call since the mark, or is still working after having made one. A child
// that made none, one that finished before the mark, and a worktree child
// are not.
func TestRanInCheckout(t *testing.T) {
	mark := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	before, after := mark.Add(-time.Minute), mark.Add(time.Minute)
	for _, c := range []struct {
		name  string
		child *child
		want  string
	}{
		{"wrote after the mark", &child{name: "a", ranAt: after, ended: after}, "agent a"},
		{"still working since an earlier call", &child{name: "b", ranAt: before}, "agent b"},
		{"made no writing call", &child{name: "c"}, ""},
		{"finished before the mark", &child{name: "d", ranAt: before, ended: before}, ""},
		{"worktree child", &child{name: "e", ranAt: after, worktree: "/tmp/wt"}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := &Supervisor{children: []*child{c.child}}
			if got := strings.Join(s.RanInCheckout(mark), ","); got != c.want {
				t.Errorf("RanInCheckout = %q, want %q", got, c.want)
			}
		})
	}
}
