package scope

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/scope/mask"
)

// A directory under the person's deny_extra, written as ~/x, is one the scope
// refuses to hold, as it refuses one under the fixed mask.
func TestClassify_AHomeRelativeDenyExtraIsRefusedAfterTheLoad(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Cleanup(func() { mask.SetDenyExtra(nil) })
	private := filepath.Join(home, "private")
	if err := os.MkdirAll(private, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[sandbox]\ndeny_extra = [\"~/private\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	mask.SetDenyExtra(cfg.Sandbox.DenyExtra)
	if class, reason := Classify(private); class != Refused || reason == "" {
		t.Errorf("Classify(~/private) = %v, %q; want Refused with a reason (entries %q)", class, reason, cfg.Sandbox.DenyExtra)
	}
}
