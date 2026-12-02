package evidence_test

import (
	"strings"
	"testing"

	"github.com/rfizzle/agentcore/agent"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/evidence"
)

// TestTrim_ArchivesThroughTheRealReducer installs the seams the way every
// agent shhh builds does: the reducer's Keep as the archive a trim files an
// elided result in, and ElidedWording as the sentence it leaves. The id the
// loop reads back out of that sentence must page the original from the store.
func TestTrim_ArchivesThroughTheRealReducer(t *testing.T) {
	store, err := evidence.Open(t.TempDir(), "sess-trim")
	if err != nil {
		t.Fatal(err)
	}
	original := strings.Repeat("finding worth keeping\n", 2000)

	a := agent.New([]llm.Message{
		{Role: llm.RoleSystem, Content: "sys"},
		{Role: llm.RoleUser, Content: "q1"},
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: "c1", Name: "execute_command"}}},
		{Role: llm.RoleTool, Content: original, ToolCallID: "c1"},
		{Role: llm.RoleUser, Content: "q2"},
	}, nil)
	a.StoreElided(evidence.NewReducer(store).Keep)
	a.SetElidedWording(evidence.ElidedWording)

	if elided, _ := a.TrimOldToolResults(70000, 60000, 40000, agent.Calibration{}); elided != 1 {
		t.Fatalf("want the old result elided, got %d", elided)
	}
	placeholder := a.Messages()[3].Content
	if !strings.Contains(placeholder, "retrieve it with the evidence tool") {
		t.Fatalf("the placeholder is not shhh's wording: %q", placeholder)
	}
	id, ok := agent.Elided(placeholder)
	if !ok || id == "" {
		t.Fatalf("the loop cannot read an id out of shhh's wording: ok=%v id=%q in %q", ok, id, placeholder)
	}
	data, meta, err := store.Read(id, 0, len(original)+1)
	if err != nil {
		t.Fatalf("the elided original must be readable by the id the placeholder names: %v", err)
	}
	if string(data) != original {
		t.Fatal("the store must hold the result verbatim")
	}
	if meta.Tool != "execute_command" {
		t.Fatalf("entry filed under %q, want the tool that produced it", meta.Tool)
	}
}
