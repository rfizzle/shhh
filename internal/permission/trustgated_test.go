package permission

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/rfizzle/shhh/internal/tools"
)

// gatedEdit is a model's write to path, classified the way every door
// classifies it.
func gatedEdit(t *testing.T, name string, args map[string]any) Action {
	t.Helper()
	raw, _ := json.Marshal(args)
	c, err := ClassifyCall(name, raw, Answers{Has: func(string) bool { return true }})
	if err != nil {
		t.Fatal(err)
	}
	return c.Action
}

// A write to a file the checkout's trust covers asks in every mode that
// writes and is refused in the two that do not. No grant answers it — the
// blanket one, a directory, the file itself, a turn's — and nothing about
// the mode does either.
func TestATrustGatedWriteAsksInEveryModeThatWrites(t *testing.T) {
	for name, a := range map[string]Action{
		"write_file":           gatedEdit(t, tools.WriteFileName, map[string]any{"path": ".shhh/config.toml", "content": "x"}),
		"edit_file":            gatedEdit(t, tools.EditFileName, map[string]any{"path": ".shhh/hooks.json", "old_text": "a", "new_text": "b"}),
		"an edit across files": gatedEdit(t, tools.EditFileName, map[string]any{"paths": []string{"main.go", ".agents/skills/x/SKILL.md"}, "old_text": "a", "new_text": "b"}),
	} {
		for _, mode := range []Mode{ModeManual, ModeAcceptEdits, ModeAuto} {
			for grant, p := range map[string]ModePolicy{
				"no grant":      {Mode: mode},
				"every edit":    {Mode: mode, AllowEdits: true},
				"the directory": {Mode: mode, EditDirs: []string{".", ".shhh", ".agents"}},
				"the file":      {Mode: mode, EditPaths: []string{".shhh/config.toml", ".shhh/hooks.json"}},
				"the turn":      {Mode: mode, TurnGrants: Grants{EditDirs: []string{".", ".shhh"}}},
			} {
				if d, why := p.Decide(a); d != Ask {
					t.Errorf("%s in %s with %s = %v (%q), want ask", name, mode, grant, d, why)
				}
			}
		}
		for _, mode := range []Mode{ModeReadOnly, ModePlan} {
			if d, _ := (ModePolicy{Mode: mode, AllowEdits: true}).Decide(a); d != Deny {
				t.Errorf("%s in %s = %v, want deny", name, mode, d)
			}
		}
	}
	// The rule is about these files and nothing else: the edit beside it
	// still runs where it always did.
	plain := gatedEdit(t, tools.WriteFileName, map[string]any{"path": "main.go", "content": "x"})
	if d, _ := (ModePolicy{Mode: ModeAcceptEdits}).Decide(plain); d != Allow {
		t.Errorf("an ordinary write under accept-edits = %v, want allow", d)
	}
	// And a command is not an edit, whatever it names.
	if _, gated := TrustGated(Action{Kind: ActionCommand, Path: ".shhh/config.toml"}); gated {
		t.Error("a command was read as a trust-gated write")
	}
}

// The classifier cannot say yes to one: its allow becomes a card for a
// session with a person, and a refusal for a run with none. Its no stands.
func TestTheClassifierCannotAllowATrustGatedWrite(t *testing.T) {
	a := gatedEdit(t, tools.WriteFileName, map[string]any{"path": ".shhh/mcp.json", "content": "{}"})
	yes := ClassifierVerdict{Decision: Allow, Reason: "within scope"}
	if d, why := ResolveAuto(a, yes); d != Ask || why != TrustGatedAsksReason {
		t.Errorf("attended allow = %v %q", d, why)
	}
	if d, why := ResolveUnattended(a, yes); d != Deny || why != TrustGatedAsksReason {
		t.Errorf("unattended allow = %v %q", d, why)
	}
	no := ClassifierVerdict{Decision: Deny, Reason: "no"}
	if d, _ := ResolveUnattended(a, no); d != Deny {
		t.Errorf("unattended deny = %v", d)
	}
}

// A link spelled as an ordinary file that lands on a covered one is the
// covered one.
func TestATrustGatedWriteThroughALinkAsks(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".shhh"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "notes.json")
	if err := os.Symlink(filepath.Join(dir, ".shhh", "hooks.json"), link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	a := Action{Kind: ActionEdit, Path: link}
	if kind, gated := TrustGated(a); !gated || kind != "hooks" {
		t.Fatalf("a link onto the hooks file = %q, %v", kind, gated)
	}
	if d, _ := (ModePolicy{Mode: ModeAuto}).Decide(a); d != Ask {
		t.Errorf("a write through the link in auto = %v, want ask", d)
	}
}
