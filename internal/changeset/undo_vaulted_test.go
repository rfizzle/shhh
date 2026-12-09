package changeset

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/rfizzle/agentcore/secret"
)

// The changeset keeps each changed file whole, never through the secret
// scrub, because undo writes the stored content back: a scrubbed copy would
// put a placeholder in the person's file. A file holding a value the vault
// knows therefore comes back byte for byte.
// See docs/capabilities/secrets.md#the-value-is-scrubbed-at-every-door.
func TestUndo_AFileHoldingAVaultedValueComesBackByteForByte(t *testing.T) {
	const value = "sk-live-0f1e2d3c4b5a69788796a5b4c3d2e1f0"
	v := secret.New()
	if err := v.Add("API_KEY", value); err != nil {
		t.Fatal(err)
	}
	before := "API_KEY=" + value + "\nMODE=dev\n"
	after := "API_KEY=" + value + "\nMODE=prod\n"
	if v.Scrub(before) == before {
		t.Fatal("the vault should know the value, or the test pins nothing")
	}

	dir := t.TempDir()
	turn := turnOf(t, wrote(t, dir, ".env", before, after))
	if got := turn.Records[0].Before; got != before {
		t.Fatalf("the stored before-content should be the original bytes, got %q", got)
	}

	out := PlanUndo(turn, nil).Apply(false)
	if len(out.Records) != 1 || len(out.Skipped) != 0 || len(out.Failed) != 0 {
		t.Fatalf("a clean undo restores the file, got %+v", out)
	}
	got, _ := read(t, filepath.Join(dir, ".env"))
	if got != before || !strings.Contains(got, value) {
		t.Fatalf("the file should come back exactly as it was, got %q", got)
	}
}
