package radius

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rfizzle/shhh/internal/scope"
	"github.com/rfizzle/shhh/internal/scope/mask"
)

// The deny mask is asked of every target a command destroys, not only those
// under the home directory: a sandbox.deny_extra path elsewhere was held by
// the working scope alone, and a scope that holds the filesystem root would
// not hold it at all.
func TestDestroys_AMaskedTargetIsRefusedWhereverItLies(t *testing.T) {
	base := t.TempDir()
	home, ws := filepath.Join(base, "home"), filepath.Join(base, "ws")
	secret, plain := filepath.Join(ws, "vault"), filepath.Join(ws, "build")
	for _, d := range []string{home, secret, plain} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	sc, problems := scope.New(ws)
	if sc == nil {
		t.Fatalf("scope.New: %v", problems)
	}
	w := Where{Dir: ws, Root: ws, Home: home, Scope: sc}
	command := "rm -rf " + secret

	if got := Destroys(command, w).Refusal(); got != "" {
		t.Fatalf("with nothing masked, a target in the scope was refused: %q", got)
	}
	mask.SetDenyExtra([]string{secret})
	t.Cleanup(func() { mask.SetDenyExtra(nil) })
	if got := Destroys(command, w).Refusal(); got == "" {
		t.Error("a masked target outside the home directory was not refused")
	}
	if got := Destroys("rm -rf "+plain, w).Refusal(); got != "" {
		t.Errorf("an unmasked target beside it was refused: %q", got)
	}

	// The same under a scope that holds the root.
	rooted, _ := scope.New(ws, string(filepath.Separator))
	w.Scope = rooted
	if got := Destroys(command, w).Refusal(); got == "" {
		t.Error("a root grant must not lift the deny mask")
	}
	if got := Destroys("rm -rf "+plain, w).Refusal(); got != "" {
		t.Errorf("a root grant refused an ordinary target in the workspace: %q", got)
	}
}

// A grant of the root puts a target in scope; the targets nothing may destroy
// stay refused.
func TestDestroys_AGrantOfTheRootStillRefusesTheIrreplaceable(t *testing.T) {
	base := t.TempDir()
	home, ws, other := filepath.Join(base, "home"), filepath.Join(base, "ws"), filepath.Join(base, "other")
	for _, d := range []string{filepath.Join(ws, "sub"), filepath.Join(home, "x"), other, filepath.Join(ws, "repo", ".git")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	sc, _ := scope.New(ws, string(filepath.Separator))
	w := Where{Dir: ws, Root: ws, Home: home, Scope: sc}
	for _, c := range []string{
		"rm -rf /",
		"rm -rf " + home,
		"rm -rf " + ws,
		"rm -rf .",
		"rm -rf " + filepath.Join(ws, "repo", ".git"),
		"rm -rf " + filepath.Join(ws, "repo"),
	} {
		if Destroys(c, w).Refusal() == "" {
			t.Errorf("%q was not refused under a root grant", c)
		}
	}
	if got := Destroys("rm -rf "+other, w).Refusal(); got != "" {
		t.Errorf("a sibling directory is inside a root grant and must not be refused: %q", got)
	}
	// Without the grant the same sibling is outside the scope.
	w.Scope, _ = scope.New(ws)
	if got := Destroys("rm -rf "+other, w).Refusal(); got == "" {
		t.Error("a sibling outside a non-root scope must stay refused")
	}
}
