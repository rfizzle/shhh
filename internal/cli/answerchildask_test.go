package cli

import (
	"testing"

	"github.com/rfizzle/shhh/internal/subagent"
)

// The unattended answer takes a writer's patch only where the run may write
// and the patch carries no warning, and refuses everything else — so a patch
// that leaves the paths its writer claimed, which carries one like a clash,
// is declined with no rule of its own.
func TestAnswerChildAsk(t *testing.T) {
	for _, tc := range []struct {
		name     string
		kind     subagent.AskKind
		warnings []string
		writes   bool
		want     bool
	}{
		{"a clean patch in a writing run", subagent.AskPatch, nil, true, true},
		{"a clean patch in a run that may not write", subagent.AskPatch, nil, false, false},
		{"a patch that overlaps a landed one", subagent.AskPatch, []string{"overwrites changes already applied by writer-1"}, true, false},
		{"a patch outside its claim", subagent.AskPatch, []string{"changes main.go, outside the paths it claimed"}, true, false},
		{"a command", subagent.AskCommand, nil, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ask := subagent.NewAsk("writer-1", tc.kind, "t")
			ask.Warnings = tc.warnings
			if got := answerChildAsk(ask, tc.writes); got != tc.want {
				t.Fatalf("answerChildAsk = %v, want %v", got, tc.want)
			}
		})
	}
}
