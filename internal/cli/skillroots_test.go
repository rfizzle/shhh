package cli

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/rfizzle/agentcore/skill"
	"github.com/rfizzle/shhh/internal/project"
)

// The project's skill roots are the trust root's three directories, and
// nothing between the working directory and that root: trust digests only
// the root's, so a package's own would load undigested.
func TestProjectRootsAreTheTrustRootsOnly(t *testing.T) {
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	roots := projectSkillRoots(repo)
	if len(roots) != 3 {
		t.Fatalf("got %d roots, want the root's three: %v", len(roots), roots)
	}
	for i, name := range dirNames {
		if roots[i].Path != filepath.Join(repo, name) || roots[i].Scope != skill.ScopeProject {
			t.Errorf("roots[%d] = %+v", i, roots[i])
		}
	}
}

// A session opened in a package that carries its own skills, below the
// checkout root, loads the root's, which trust digested, and not the
// package's: the reading names the package's directory once, as a note that
// refuses no kind.
func TestASubDirectorysSkillsDoNotLoad(t *testing.T) {
	repo := t.TempDir()
	for _, dir := range []string{".git", ".agents/skills/root-skill", "pkg/.agents/skills/pkg-skill"} {
		if err := os.MkdirAll(filepath.Join(repo, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"root-skill", "pkg-skill"} {
		dir := filepath.Join(repo, ".agents/skills", name)
		if name == "pkg-skill" {
			dir = filepath.Join(repo, "pkg/.agents/skills", name)
		}
		body := "---\nname: " + name + "\ndescription: d\n---\n"
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pkg := filepath.Join(repo, "pkg")
	was, wasTrust := workingDir, projectTrust
	t.Cleanup(func() { workingDir, projectTrust = was, wasTrust })
	workingDir = func() string { return pkg }
	read := readProjectTrust()
	read.Granted = true
	projectTrust = func() project.Trust { return read }

	want := project.Refusal{Path: "pkg/.agents/skills",
		Why: "pkg/.agents/skills is below the checkout root, which trust does not cover"}
	if !slices.Contains(read.Refusals, want) || !read.Loads(project.KindSkills) || len(read.Refused()) != 0 {
		t.Errorf("refusals = %+v", read.Refusals)
	}
	cat := loadSkills()
	if _, ok := cat.Find("root-skill"); !ok {
		t.Error("the root's skills did not load")
	}
	if _, ok := cat.Find("pkg-skill"); ok {
		t.Error("the package's skills loaded")
	}
}
