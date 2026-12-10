package datadirtest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rfizzle/shhh/internal/storage/datadir"
)

// The rule: a test binary never takes the person's data directory for its
// own. Reproduce a contained session without one, from the checkout root:
//
//	D=$(mktemp -d); mkdir -p $D/shhh/tmp/1
//	XDG_DATA_HOME=$D TMPDIR=$D/shhh/tmp/1 go test ./...
func TestPin(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "shhh", "tmp", "1")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(base, link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	other := filepath.Join(base, "elsewhere")

	cases := []struct {
		name, root, current string
		wantKept            bool
	}{
		{"unset", root, "", false},
		{"the data directory holds the root", root, base, false},
		{"the data directory is the root", filepath.Join(base, "shhh"), base, false},
		{"the data directory holds it by a link", root, link, false},
		{"pinned elsewhere", root, other, true},
		{"pinned under the root", root, filepath.Join(root, "mine"), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, changed := Pin(c.root, c.current)
			if changed == c.wantKept {
				t.Fatalf("Pin(%q, %q) = %q, changed %v", c.root, c.current, got, changed)
			}
			if c.wantKept {
				if got != c.current {
					t.Fatalf("a pin already elsewhere was changed to %q", got)
				}
				return
			}
			if rel, err := filepath.Rel(c.root, got); err != nil || rel == "." || rel == ".." || filepath.IsAbs(rel) || len(rel) >= 2 && rel[:2] == ".." {
				t.Fatalf("%q is not under the temp root %q", got, c.root)
			}
			if ancestor(filepath.Join(got, "shhh"), spellings(c.root)) {
				t.Fatalf("the data directory under %q holds the temp root", got)
			}
		})
	}
}

// Importing the package for effect must leave this binary's data directory
// away from its temp root, whatever the environment was.
func TestInitLeavesTheDataDirectoryAwayFromTheTempRoot(t *testing.T) {
	dir, err := datadir.Dir()
	if err != nil {
		t.Skipf("no data directory: %v", err)
	}
	if ancestor(dir, spellings(os.TempDir())) {
		t.Fatalf("the data directory %q holds the temp root %q", dir, os.TempDir())
	}
}
