package tools

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/scope/mask"
)

// An entry the person wrote as ~/x reaches the readers as the home directory's
// own path, because the config load expands it once for every consumer.
func TestDenyMask_AHomeRelativeDenyExtraIsMaskedAfterTheLoad(t *testing.T) {
	home, _, _ := denyHome(t)
	private := filepath.Join(home, "private")
	must(t, os.MkdirAll(private, 0o700))
	file := filepath.Join(private, "token")
	must(t, os.WriteFile(file, []byte(denyMarker), 0o600))

	path := filepath.Join(t.TempDir(), "config.toml")
	must(t, os.WriteFile(path, []byte("[sandbox]\ndeny_extra = [\"~/private\"]\n"), 0o600))
	cfg, err := config.LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	mask.SetDenyExtra(cfg.Sandbox.DenyExtra)
	if err := RefuseSecret(file); err == nil {
		t.Errorf("a file under deny_extra = ~/private was readable (entries %q)", cfg.Sandbox.DenyExtra)
	}
}
