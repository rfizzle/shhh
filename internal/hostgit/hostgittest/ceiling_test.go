package hostgittest

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// gitIn runs git in dir with the ceiling given, and nothing else of the
// caller's git environment, reporting whether git found a repository.
func gitIn(t *testing.T, dir, ceiling string) bool {
	t.Helper()
	cmd := exec.Command("git", "rev-parse", "--git-dir")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CEILING_DIRECTORIES="+ceiling)
	return cmd.Run() == nil
}

// A temp root inside a checkout must not lead git from a directory under it
// up to that checkout, however the root is spelled.
func TestCeiling_StopsGitAtTheTempRoot(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not on PATH")
	}
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "init", "-q", base).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(base, link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}

	for name, root := range map[string]string{
		"plain":    filepath.Join(base, "tmp"),
		"resolved": filepath.Join(link, "tmp"),
	} {
		t.Run(name, func(t *testing.T) {
			sub := filepath.Join(root, "x", "y")
			if err := os.MkdirAll(sub, 0o755); err != nil {
				t.Fatal(err)
			}
			if !gitIn(t, sub, "") {
				t.Fatal("control: git should find the enclosing repository without a ceiling")
			}
			if gitIn(t, sub, Ceiling(root, "")) {
				t.Fatal("git found the enclosing repository through the ceiling")
			}
			// The same directory reached by the other spelling.
			other := filepath.Join(base, "tmp", "x", "y")
			if name == "plain" {
				other = filepath.Join(link, "tmp", "x", "y")
			}
			if gitIn(t, other, Ceiling(root, "")) {
				t.Fatal("git found the enclosing repository through the other spelling")
			}
		})
	}
}

func TestCeiling_KeepsWhatWasThereAndListsEachEntryOnce(t *testing.T) {
	root := t.TempDir()
	got := filepath.SplitList(Ceiling(root, "/keep"+string(filepath.ListSeparator)+root))
	if got[len(got)-1] != "/keep" {
		t.Fatalf("existing entry lost: %v", got)
	}
	seen := map[string]bool{}
	for _, e := range got {
		if seen[e] {
			t.Fatalf("%q listed twice: %v", e, got)
		}
		seen[e] = true
	}
}

// What makes a test file run git: a literal "git" argument, or the hostgit
// package. A package with such a file must import this one, or its tests
// run with no ceiling under a bare go test.
var runsGit = regexp.MustCompile(`exec\.Command(Context)?\([^)]*"git"|internal/(hostgit|structural|todo/run)"|"git",\s*"init"|\bgit init\b`)

// A named import adopts it as well as a blank one: the ceiling is set when
// the package initialises, whatever the importer does with the name.
const importLine = `"github.com/rfizzle/shhh/internal/hostgit/hostgittest"`

func TestEveryPackageThatRunsGitInATestAdoptsTheCeiling(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	runs, adopts := map[string]string{}, map[string]bool{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); n != "." && n != ".." && (strings.HasPrefix(n, ".") || n == "vendor" || n == "testdata") {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		dir, text := filepath.Dir(path), string(b)
		if strings.Contains(text, importLine) {
			adopts[dir] = true
		}
		// This package's own tests name the pattern; they are not a git run.
		if filepath.Base(path) != "ceiling_test.go" && runsGit.MatchString(text) {
			runs[dir] = path
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for dir, file := range runs {
		if !adopts[dir] {
			t.Errorf("%s runs git but no test file in %s imports %s", file, dir, importLine)
		}
	}
}
