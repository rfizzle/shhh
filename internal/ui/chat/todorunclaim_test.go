package chat

import (
	"testing"

	"github.com/rfizzle/shhh/internal/subagent"
	"github.com/rfizzle/shhh/internal/todo/run"
)

// A backlog run's lane takes a writer's patch without a card only while it
// carries no warning. One that leaves the paths its lane claimed carries one,
// like a clash, and is declined and blocks the run rather than landing with
// nobody looking.
func TestTodoLaneAsk_APatchWithAWarningIsDeclined(t *testing.T) {
	for _, tc := range []struct {
		name     string
		warnings []string
		approved bool
	}{
		{"a clean patch lands", nil, true},
		{"a patch outside its claim is declined", []string{"changes main.go, outside the paths it claimed"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := runModel(t)
			m.input.SetValue("/todo run do-it")
			updated, _ := m.submitInput()
			m = updated.(Model)
			m.todo.runner.state.Lanes = []run.Lane{{Name: "a", Agent: "writer-1"}}

			ask := subagent.NewAsk("writer-1", subagent.AskPatch, "apply patch")
			ask.Warnings = tc.warnings
			next, _, handled := m.todoLaneAsk(ask)
			if !handled {
				t.Fatal("a lane's patch is the run's to answer")
			}
			got, ok := ask.Answered()
			if !ok || got != tc.approved {
				t.Fatalf("answered %v (given %v), want %v", got, ok, tc.approved)
			}
			st := next.(Model).todo.runner.state
			if blocked := st == nil || st.Over(); blocked == tc.approved {
				t.Fatalf("the run blocked = %v, want %v", blocked, !tc.approved)
			}
		})
	}
}
