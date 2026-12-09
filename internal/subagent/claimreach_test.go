package subagent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rfizzle/agentcore/meter"
)

// A claim reaches a file by containment, not by the generous reading two
// claims are ordered by: a sibling whose name merely begins with the claim's
// text is outside it, and a file's own name is never read as a pattern.
func TestClaimReaches(t *testing.T) {
	for _, tc := range []struct {
		claim, file string
		want        bool
	}{
		{"internal/web", "internal/web/x.go", true},
		{"internal/web", "internal/web", true},
		{"internal/web/", "internal/web/a/b.go", true},
		{"./internal/web", "internal/web/x.go", true},
		{"internal/web", "internal/webhook/x.go", false},
		{"a", "ab/c", false},
		{"docs", "docs-old/x", false},
		{"cmd/x.go", "cmd/x.go.bak", false},
		{"internal/u*", "internal/ui/x.go", true},
		{"internal/u*", "internal/x.go", false},
		{"internal/ui/**", "internal/ui/a/b.go", true},
		{"internal/ui/**", "internal/x.go", false},
		{"*.go", "main.go", true},
		{"*.go", "pkg/main.go", false},
		{"**", "pkg/x.go", true},
		{".", "pkg/x.go", true},
		{"internal/web/**", "[notes].md", false},
		{"internal/web/**", "?.go", false},
		{"internal/web/**", "internal/[notes].md", false},
		{"internal/web/**", "internal/web?/evil.go", false},
		{"pkg/**", "main.go", false},
	} {
		if got := claimReaches(tc.claim, tc.file); got != tc.want {
			t.Errorf("claimReaches(%q, %q) = %v, want %v", tc.claim, tc.file, got, tc.want)
		}
	}
}

// A claim made of many `**` segments is matched in time bounded by the claim
// and the path, not by the ways the segments can share the path out: the
// claim comes from the model and is read once per file on the check that
// gates an unattended landing.
func TestClaimReaches_ManyWildcardsReturnPromptly(t *testing.T) {
	claim := strings.Repeat("**/", 9) + "z"
	file := strings.Repeat("d/", 39) + "y"
	done := make(chan bool, 1)
	go func() { done <- claimReaches(claim, file) }()
	select {
	case got := <-done:
		if got {
			t.Fatal("a claim ending in z does not reach a file ending in y")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("claimReaches did not return in two seconds")
	}
}

// The files of the patch an integration writer reconciles are literal names:
// one that reads as a pattern neither fails to reach itself nor widens the
// claim.
func TestAnIntegrationWritersKeptFilesAreLiteralNames(t *testing.T) {
	repo := mergeRepo(t)
	sup := New(context.Background(), Options{Root: repo, NewEnv: mergeFactory(nil)})
	t.Cleanup(sup.Close)
	added := func(name string) string {
		return "diff --git a/" + name + " b/" + name + "\nnew file mode 100644\n--- /dev/null\n+++ b/" + name + "\n@@ -0,0 +1 @@\n+x\n"
	}
	for _, tc := range []struct {
		name, kept string
		files      []string
		want       string
	}{
		{"a class-like name", "[notes].md", []string{"[notes].md", "outside.go"}, "outside.go"},
		{"a wildcard name", "*", []string{"*", "outside.go"}, "outside.go"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &child{name: "integrator-1", role: RoleWriter, profile: BuiltinProfiles()[RoleWriter], repoTop: repo,
				paths: []string{"main.go"}, spend: meter.New(nil),
				integrates: &integration{source: "writer-2", kept: &keptPatch{patch: added("main.go") + added(tc.kept)}}}
			patch := added("main.go")
			for _, f := range tc.files {
				patch += added(f)
			}
			ask, _ := sup.patchAsk(c, repo, patch, nil)
			if len(ask.Warnings) != 1 || !strings.Contains(ask.Warnings[0], tc.want) || strings.Contains(ask.Warnings[0], tc.kept) {
				t.Fatalf("only %s should be warned of, got %q", tc.want, ask.Warnings)
			}
		})
	}
}

// A file moved out of the claim is a deletion there and is named, though the
// move arrives in a new path inside it.
func TestARenameOutOfTheClaimIsWarnedOf(t *testing.T) {
	repo := mergeRepo(t)
	ask := writerAsk(t, repo, nil, `{"role":"writer","task":"t","paths":["pkg/**"]}`, func(root string) {
		put(root, "pkg/main.go", mergeBase)
		_ = os.Remove(filepath.Join(root, "main.go"))
	})
	if len(ask.Warnings) != 1 || !strings.Contains(ask.Warnings[0], "main.go") || strings.Contains(ask.Warnings[0], "pkg/main.go") {
		t.Fatalf("the card should warn of main.go alone, got %q (files %q)", ask.Warnings, ask.Files)
	}
}

// A file whose name holds a space and a path of its own is the file it is,
// not one inside the claim.
func TestAFileNamedLikeAPathInsideTheClaimIsWarnedOf(t *testing.T) {
	repo := mergeRepo(t)
	ask := writerAsk(t, repo, nil, `{"role":"writer","task":"t","paths":["pkg/**"]}`, func(root string) {
		put(root, "evil b/pkg/x.go", "package pkg\n")
		put(root, "[notes].md", "x\n")
	})
	if len(ask.Warnings) != 1 || !strings.Contains(ask.Warnings[0], "evil b/pkg/x.go") || !strings.Contains(ask.Warnings[0], "[notes].md") {
		t.Fatalf("the card should warn of both files, got %q (files %q)", ask.Warnings, ask.Files)
	}
}

// An integration writer is held to the files it reconciles and the rest of
// the patch it was seeded with, and no more.
func TestAnIntegrationWritersClaimIncludesTheKeptPatchItReconciles(t *testing.T) {
	repo := mergeRepo(t)
	sup := New(context.Background(), Options{Root: repo, NewEnv: mergeFactory(nil)})
	t.Cleanup(sup.Close)
	kept := "diff --git a/main.go b/main.go\n--- a/main.go\n+++ b/main.go\n@@ -1 +1 @@\n-a\n+b\n" +
		"diff --git a/other.go b/other.go\nnew file mode 100644\n--- /dev/null\n+++ b/other.go\n@@ -0,0 +1 @@\n+x\n"
	c := &child{name: "integrator-1", role: RoleWriter, profile: BuiltinProfiles()[RoleWriter], repoTop: repo,
		paths: []string{"main.go"}, spend: meter.New(nil),
		integrates: &integration{source: "writer-2", kept: &keptPatch{patch: kept}}}
	patch := "diff --git a/main.go b/main.go\n--- a/main.go\n+++ b/main.go\n@@ -1 +1 @@\n-a\n+b\n" +
		"diff --git a/other.go b/other.go\nnew file mode 100644\n--- /dev/null\n+++ b/other.go\n@@ -0,0 +1 @@\n+x\n" +
		"diff --git a/third.go b/third.go\nnew file mode 100644\n--- /dev/null\n+++ b/third.go\n@@ -0,0 +1 @@\n+x\n"
	ask, _ := sup.patchAsk(c, repo, patch, nil)
	if len(ask.Warnings) != 1 || !strings.Contains(ask.Warnings[0], "third.go") || strings.Contains(ask.Warnings[0], "other.go") {
		t.Fatalf("only the file outside both should be warned of, got %q", ask.Warnings)
	}
}
