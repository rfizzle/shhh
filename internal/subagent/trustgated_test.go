package subagent

import (
	"context"
	"testing"

	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/permission"
)

// A child's write to a file the checkout's trust covers is put to the person
// in every mode that would have run it unasked, as the session's own is: a
// worktree is a checkout whose files a session loads like any other.
// See docs/capabilities/approvals-and-safety.md#a-write-to-what-trust-covers-is-always-asked.
func TestRoutedApproval_AChildsWriteToWhatTrustCoversAsks(t *testing.T) {
	write := func(mode permission.Mode, path string) *Ask {
		repo := initTestRepo(t)
		env := &scriptedEnv{
			steps: []streamStep{
				{calls: []llm.ToolCall{{ID: "w1", Name: "write_file",
					Arguments: `{"path":"` + path + `","content":"{}"}`}}},
				{text: "done"},
			},
			gated: map[string]bool{"write_file": true},
		}
		sup := New(context.Background(), Options{Root: repo, NewEnv: env.factory()})
		t.Cleanup(sup.Close)
		sup.SetParentMode(mode)
		execTool(t, sup, SpawnToolName, `{"role":"writer","task":"write the file"}`)
		for ev := range sup.Events() {
			switch ev.Kind {
			case EventAsk:
				ev.Ask.Respond(false)
				return ev.Ask
			case EventDone:
				return nil
			}
		}
		return nil
	}
	for _, mode := range []permission.Mode{permission.ModeManual, permission.ModeAcceptEdits, permission.ModeAuto} {
		if ask := write(mode, ".shhh/mcp.json"); ask == nil || ask.Kind != AskEdit {
			t.Fatalf("%s: a child's write to the server list was not put to the parent: %+v", mode, ask)
		}
	}
	if ask := write(permission.ModeAcceptEdits, "notes.json"); ask != nil {
		t.Fatalf("an ordinary write should run unasked in accept-edits mode, got %+v", ask)
	}
}
