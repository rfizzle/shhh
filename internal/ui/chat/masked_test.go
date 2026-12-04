package chat

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/approval"
	"github.com/rfizzle/shhh/internal/tools"
)

// In auto mode, with every command granted, a command naming a key behind
// the deny mask is refused by rule before the classifier is paid to think,
// with no card, a row naming the rule, and `/permissions why` telling the
// reader their own way through; typed after `!` it is the reader's own and
// goes to their confirm.
func TestMaskedPath_RefusedBeforeTheClassifierAndTheCard(t *testing.T) {
	var ran []string
	p := &verdictProvider{decision: "allow", reason: "looks fine"}
	m := irreplaceableHome(t, classifierModel(t, &ran, p))
	m.policy.allCommands = true
	key := filepath.Join(os.Getenv("HOME"), ".ssh", "id_rsa")
	if err := os.MkdirAll(filepath.Dir(key), 0o700); err != nil {
		t.Fatal(err)
	}

	updated, _ := m.Update(toolCallsMsg{calls: []llm.ToolCall{
		{ID: "call_x", Name: tools.ExecCommandName, Arguments: `{"command":"cat ~/.ssh/id_rsa"}`},
	}})
	m = updated.(Model)

	if p.calls != 0 || len(ran) != 0 || m.approval.request != nil {
		t.Fatalf("classifier asked %d, ran %v, card %v", p.calls, ran, m.approval.request != nil)
	}
	if row := m.transcript[len(m.transcript)-1]; row.denyRule != approval.MaskedReason {
		t.Fatalf("the row names the rule, got %q", row.denyRule)
	}
	if m.lastDenial != "cat ~/.ssh/id_rsa — "+maskedWhy {
		t.Fatalf("/permissions why: %q", m.lastDenial)
	}

	own := irreplaceableHome(t, runCapableModel("no blocks here"))
	own = sendText(t, own, "!cat ~/.ssh/id_rsa")
	if own.state != stateConfirmRun || own.pendingRun != "cat ~/.ssh/id_rsa" {
		t.Fatalf("the reader's own command should reach their confirm, got state=%d pending=%q", own.state, own.pendingRun)
	}
}
