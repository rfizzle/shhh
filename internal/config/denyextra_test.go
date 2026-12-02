package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func loadDenyExtra(t *testing.T, entries string) (Config, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[sandbox]\ndeny_extra = "+entries+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return LoadFrom(path)
}

func TestDenyExtra_HomeEntriesAreExpandedAndCleanedAtLoad(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	abs := filepath.Join(t.TempDir(), "keep")
	cfg, err := loadDenyExtra(t, `["~", "~/x/", "~/a/../b", "`+abs+`/"]`)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{home, filepath.Join(home, "x"), filepath.Join(home, "b"), abs}
	if !slices.Equal(cfg.Sandbox.DenyExtra, want) {
		t.Errorf("deny_extra = %q, want %q", cfg.Sandbox.DenyExtra, want)
	}
}

func TestDenyExtra_ARelativeOrEmptyEntryFailsTheLoadNamingTheKeyAndTheEntry(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, entry := range []string{"secrets", "./secrets", "../secrets", "~other/x", ""} {
		_, err := loadDenyExtra(t, `["`+entry+`"]`)
		if err == nil {
			t.Errorf("entry %q: load succeeded", entry)
			continue
		}
		if !strings.Contains(err.Error(), "sandbox.deny_extra") || !strings.Contains(err.Error(), `"`+entry+`"`) {
			t.Errorf("entry %q: error %q does not name the key and the entry", entry, err)
		}
	}
}

func TestDenyExtra_AProjectFileCannotSetIt(t *testing.T) {
	if reason := RefusedInProject("sandbox.deny_extra"); reason == "" {
		t.Error("a checkout may set sandbox.deny_extra")
	}
}
