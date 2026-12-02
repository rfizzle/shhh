package sandbox

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/rfizzle/shhh/internal/config"
)

// An entry the person wrote as ~/x is in the sandbox's mask as the home
// directory's own path, because the config load expands it.
func TestResolve_AHomeRelativeDenyExtraIsMaskedAfterTheLoad(t *testing.T) {
	home := testHome(t)
	private := mkdir(t, filepath.Join(home, "private"))
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[sandbox]\ndeny_extra = [\"~/private\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	policy, _ := workspacePolicy(t)
	policy.DenyExtra = cfg.Sandbox.DenyExtra
	s, err := resolvePolicy(policy, "bwrap")
	if err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(private)
	if !slices.Contains(s.denyDirs, real) {
		t.Errorf("denyDirs = %v, want it to hold %s", s.denyDirs, real)
	}
}
