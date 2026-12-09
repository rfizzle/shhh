package worktree

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A header names its file only when its two halves are the one path; a name
// that holds " b/" or is quoted is read whole, and a header that cannot be
// read as one file comes back as itself, which no claim reaches.
func TestParseGitDiffPath(t *testing.T) {
	for _, tc := range []struct{ line, want string }{
		{"diff --git a/pkg/x.go b/pkg/x.go", "pkg/x.go"},
		{"diff --git a/evil b/pkg/x.go b/evil b/pkg/x.go", "evil b/pkg/x.go"},
		{"diff --git a/[n].md b/[n].md", "[n].md"},
		{`diff --git "a/caf\303\251.go" "b/caf\303\251.go"`, "café.go"},
		{`diff --git "a/x\ty" "b/x\ty"`, "x\ty"},
		{"diff --git a/main.go b/pkg/main.go", "diff --git a/main.go b/pkg/main.go"},
		{"diff --git a/x b/y z b/y z", "diff --git a/x b/y z b/y z"},
	} {
		if got := ParseGitDiffPath(tc.line); got != tc.want {
			t.Errorf("ParseGitDiffPath(%q) = %q, want %q", tc.line, got, tc.want)
		}
	}
}

// A file moved is read as a deletion and an addition, so both paths are named
// and a claim over one of them does not cover the other.
func TestWorktreePatch_ARenameNamesBothPaths(t *testing.T) {
	repo := mergeRepo(t)
	if err := os.MkdirAll(filepath.Join(repo, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(repo, "main.go"), filepath.Join(repo, "pkg", "main.go")); err != nil {
		t.Fatal(err)
	}
	patch, err := WorktreePatch(repo)
	if err != nil {
		t.Fatal(err)
	}
	if got := PatchFiles(patch); !slices.Equal(got, []string{"main.go", "pkg/main.go"}) {
		t.Fatalf("a rename should name both paths, got %q:\n%s", got, patch)
	}
}
