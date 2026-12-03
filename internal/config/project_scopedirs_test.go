package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// useScopeClasses stands in for the scope package, which this one cannot
// import: the filesystem root and the home directory are sensitive, and
// anything else is ordinary.
func useScopeClasses(t *testing.T) {
	t.Helper()
	was := ScopeDirClass
	ScopeDirClass = func(dir string) (bool, string) {
		if home, err := os.UserHomeDir(); dir == "/" || (err == nil && dir == home) {
			return false, "granting " + dir + " puts everything under it in scope"
		}
		return true, ""
	}
	t.Cleanup(func() { ScopeDirClass = was })
}

// A checkout's scope directories are the checkout's word, so one the scope
// calls sensitive (the filesystem root, the home directory) is a grant only
// the person makes. The load is refused the way any refused project key is.
func TestLayerProject_ASensitiveScopeDirIsRefused(t *testing.T) {
	useScopeClasses(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, dir := range []string{"/", home} {
		path := writeProject(t, "[behavior]\nscope_dirs = [\""+dir+"\"]\n")
		cfg, _, err := LayerProject(Config{}, path)
		var pe *ProjectKeyError
		if !errors.As(err, &pe) {
			t.Fatalf("scope_dirs = [%q] in a checkout: err = %v, want a refused key", dir, err)
		}
		if len(cfg.Behavior.ScopeDirs) != 0 {
			t.Errorf("scope_dirs = [%q] in a checkout granted %v", dir, cfg.Behavior.ScopeDirs)
		}
		msg := err.Error()
		for _, want := range []string{"behavior.scope_dirs", "not read from the project file", "sensitive"} {
			if !strings.Contains(msg, want) {
				t.Errorf("the refusal for %q should say %q, got: %s", dir, want, msg)
			}
		}
	}
}

// An ordinary directory beside the checkout is granted as it always was, and
// so is any directory the person's own file names.
func TestLayerProject_AnOrdinaryScopeDirStillGrants(t *testing.T) {
	useScopeClasses(t)
	path := writeProject(t, "[behavior]\nscope_dirs = [\"../shared\"]\n")
	cfg, _, err := LayerProject(Config{}, path)
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Dir(filepath.Dir(path))
	if want := filepath.Clean(filepath.Join(root, "..", "shared")); len(cfg.Behavior.ScopeDirs) != 1 || cfg.Behavior.ScopeDirs[0] != want {
		t.Errorf("an ordinary sibling directory was not granted: %v", cfg.Behavior.ScopeDirs)
	}
}

func TestLoadFrom_TheUsersOwnScopeDirsMayBeTheRoot(t *testing.T) {
	useScopeClasses(t)
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[behavior]\nscope_dirs = [\"/\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Behavior.ScopeDirs) != 1 || cfg.Behavior.ScopeDirs[0] != "/" {
		t.Errorf("the person's own scope_dirs = [/] was not kept: %v", cfg.Behavior.ScopeDirs)
	}
}
