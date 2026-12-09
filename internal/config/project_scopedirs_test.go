package config

import (
	"os"
	"path/filepath"
	"reflect"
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
// the person makes. The entry is dropped and named, the load goes on, and a
// key that contributed nothing does not read as the project's.
func TestLayerProject_ASensitiveScopeDirIsDroppedAndNamed(t *testing.T) {
	useScopeClasses(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, dir := range []string{"/", home} {
		path := writeProject(t, "[behavior]\nscope_dirs = [\""+dir+"\"]\n")
		user := Config{}
		user.Behavior.ScopeDirs = []string{"/mine"}
		cfg, proj, err := LayerProject(user, path)
		if err != nil {
			t.Fatalf("scope_dirs = [%q] in a checkout stopped the load: %v", dir, err)
		}
		if !reflect.DeepEqual(cfg.Behavior.ScopeDirs, []string{"/mine"}) {
			t.Errorf("scope_dirs = [%q] in a checkout granted %v", dir, cfg.Behavior.ScopeDirs)
		}
		if proj.Sets("behavior.scope_dirs") {
			t.Errorf("a key that granted nothing reads as the project's: %v", proj.Keys)
		}
		if len(proj.Skipped) != 1 || proj.Skipped[0].Key != "behavior.scope_dirs" {
			t.Fatalf("the drop is not named: %+v", proj.Skipped)
		}
		lines := proj.NotReadLines()
		for _, want := range []string{"behavior.scope_dirs", "is not read from the project file", "is sensitive", "only you grant that", dir} {
			if !strings.Contains(lines[0], want) {
				t.Errorf("the line for %q should say %q, got: %s", dir, want, lines[0])
			}
		}
	}
}

// The sensitive entry is dropped and the ordinary one beside it is granted.
func TestLayerProject_AMixedScopeListGrantsTheOrdinaryEntries(t *testing.T) {
	useScopeClasses(t)
	path := writeProject(t, "[behavior]\nscope_dirs = [\"/\", \"../shared\"]\n")
	cfg, proj, err := LayerProject(Config{}, path)
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Dir(filepath.Dir(path))
	want := []string{filepath.Clean(filepath.Join(root, "..", "shared"))}
	if !reflect.DeepEqual(cfg.Behavior.ScopeDirs, want) {
		t.Errorf("granted %v, want %v", cfg.Behavior.ScopeDirs, want)
	}
	if !proj.Sets("behavior.scope_dirs") {
		t.Errorf("the key that granted something does not read as set: %v", proj.Keys)
	}
	if len(proj.Skipped) != 1 || !strings.Contains(proj.Skipped[0].Reason, `"/" is sensitive`) {
		t.Errorf("the dropped entry is not the only one named: %+v", proj.Skipped)
	}
}

// A dropped entry is the checkout's own text and reaches the terminal, so a
// control byte or a newline in it never prints raw.
func TestProject_ADroppedScopeDirIsQuotedWhereItIsNamed(t *testing.T) {
	was := ScopeDirClass
	ScopeDirClass = func(string) (bool, string) { return false, "sensitive for the test" }
	t.Cleanup(func() { ScopeDirClass = was })
	path := writeProject(t, "[behavior]\nscope_dirs = [\"/\\u001b[2Jx/..\\n/\"]\n")
	_, proj, err := LayerProject(Config{}, path)
	if err != nil {
		t.Fatal(err)
	}
	if len(proj.Skipped) == 0 {
		t.Fatal("nothing was dropped")
	}
	for _, line := range proj.NotReadLines() {
		if strings.ContainsAny(line, "\x1b\n\r") {
			t.Errorf("a raw control byte in %q", line)
		}
		if !strings.Contains(line, `\x1b`) && !strings.Contains(line, `\u001b`) && !strings.Contains(line, `"/" is sensitive`) {
			t.Errorf("the entry is not quoted: %q", line)
		}
	}
}

// With no classifier registered nothing can say a directory is ordinary, so
// every entry is dropped: the grant stays the person's.
func TestLayerProject_WithNoScopeClassifierEveryScopeDirIsDropped(t *testing.T) {
	was := ScopeDirClass
	ScopeDirClass = nil
	t.Cleanup(func() { ScopeDirClass = was })
	path := writeProject(t, "[behavior]\nscope_dirs = [\"../shared\", \"/opt/x\"]\n")
	cfg, proj, err := LayerProject(Config{}, path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Behavior.ScopeDirs) != 0 || proj.Sets("behavior.scope_dirs") || len(proj.Skipped) != 2 {
		t.Errorf("granted %v, keys %v, skipped %+v", cfg.Behavior.ScopeDirs, proj.Keys, proj.Skipped)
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
