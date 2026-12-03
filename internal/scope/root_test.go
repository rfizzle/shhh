package scope

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/rfizzle/shhh/internal/scope/mask"
)

// A grant of the filesystem root holds the whole filesystem. The comparison
// used to be made against "//", which no clean path has, so the grant held
// "/" itself and nothing under it.
func TestAGrantOfTheRootHoldsEveryPath(t *testing.T) {
	root, elsewhere := t.TempDir(), t.TempDir()
	s := newScope(t, root)
	sep := string(filepath.Separator)
	if s.Contains(filepath.Join(elsewhere, "x")) {
		t.Fatal("a path beside the root was in scope before any grant")
	}
	if _, err := s.Add(sep); err != nil {
		t.Fatalf("Add(%q) = %v", sep, err)
	}
	if !s.Contains(filepath.Join(elsewhere, "x")) {
		t.Error("a path anywhere must be inside a grant of the root")
	}
	if out := s.Outside(filepath.Join(elsewhere, "x"), filepath.Join(root, "y")); len(out) != 0 {
		t.Errorf("Outside = %v; a root grant leaves nothing outside", out)
	}
	if _, err := s.Add(t.TempDir()); !errors.Is(err, ErrAlreadyInScope) {
		t.Errorf("adding a directory beneath a root grant = %v, want ErrAlreadyInScope", err)
	}
}

// The deny mask is not a matter of scope: a path behind it is reported, and
// so denied, whatever holds it. Under a root grant, or a session opened in
// the directory that encloses the store, nothing else would catch a write.
func TestOutsideStillReportsAMaskedDirectoryTheScopeHolds(t *testing.T) {
	base := t.TempDir()
	vault := filepath.Join(base, "vault")
	if err := os.MkdirAll(vault, 0o755); err != nil {
		t.Fatal(err)
	}
	mask.SetDenyExtra([]string{vault})
	t.Cleanup(func() { mask.SetDenyExtra(nil) })
	ordinary := filepath.Join(base, "plain", "x")

	for name, s := range map[string]*Scope{
		"a root grant":              newScope(t, t.TempDir(), string(filepath.Separator)),
		"a session rooted above it": newScope(t, base),
		"a session rooted at the /": newScope(t, string(filepath.Separator)),
	} {
		got := s.Outside(filepath.Join(vault, "keys"), ordinary)
		if len(got) != 1 || got[0] != resolved(t, vault) {
			t.Errorf("%s: Outside = %v, want just the masked directory %s", name, got, vault)
			continue
		}
		if class, _ := Classify(got[0]); class != Refused {
			t.Errorf("%s: the reported directory is not refused: %v", name, class)
		}
	}
}

// A session opened at the root is broken the same way: every path was outside
// its own scope.
func TestASessionRootedAtTheRootHoldsEveryPath(t *testing.T) {
	s := newScope(t, string(filepath.Separator))
	dir := t.TempDir()
	if !s.InRoot(dir) {
		t.Error("a directory must be in a session rooted at the filesystem root")
	}
	if !s.Contains(filepath.Join(dir, "x")) {
		t.Error("a path must be in the scope of a session rooted at the filesystem root")
	}
	if out := s.Outside(dir); len(out) != 0 {
		t.Errorf("Outside = %v; nothing is outside a session rooted at the root", out)
	}
}

// Every directory that is not the root compares as it always did.
func TestWithinForADirectoryThatIsNotTheRoot(t *testing.T) {
	if filepath.Separator != '/' {
		t.Skip("these cases are written with the slash separator")
	}
	cases := []struct {
		path, dir string
		want      bool
	}{
		{"/a", "/a", true},
		{"/a/b", "/a", true},
		{"/a/b/c", "/a", true},
		{"/ab", "/a", false},
		{"/", "/a", false},
		{"/b/a", "/a", false},
		// A directory written with a trailing separator is not a resolved
		// path and is no root: it compares exactly as it always did.
		{"/a/b", "/a/", false},
		{"/a", "/a/", false},
		{"/ab", "/a/", false},
		{"/a", "/a/b", false},
		// The root.
		{"/", "/", true},
		{"/a", "/", true},
		{"/a/b", "/", true},
	}
	for _, c := range cases {
		if got := within(c.path, c.dir); got != c.want {
			t.Errorf("within(%q, %q) = %v, want %v", c.path, c.dir, got, c.want)
		}
	}
}
