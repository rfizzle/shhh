package approval

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/scope"
)

// A relative path after a cd that may not have run, or that moved a shell of
// its own, is read from every directory the line could be in, so every line
// the rules refused when such a cd left the directory unproven is still
// refused, and the lines that were read from one directory only are now read
// from each. Each row is a shape (CD is a cd, X the path the line names after
// it) and the paths it is refused for, as they were and as they are:
//
//	H a git hook write, protected in any directory
//	M a masked key reached by a relative path, protected in the home only
//	S a masked key reached by a relative path, protected where the line began
//
// A path that is harmless in every directory (the ordinary row) is refused in
// none of them, so a line like `(cd sub && make); cat README.md` is decided as
// it was. A construct opened on one line and a cd on the next is the same.
func TestRouterMasked_APathAfterAnUncertainCdIsNeverReadLessThanItWas(t *testing.T) {
	testUncertainCd(t)
}

// A line that could be in more directories than a line is read from is
// refused, not read from some of them.
func TestRouterMasked_ALineInTooManyDirectoriesIsRefused(t *testing.T) {
	base := realDir(t)
	var line strings.Builder
	for i := 0; i < 40; i++ {
		d := filepath.Join(base, "d"+strings.Repeat("x", i))
		mkdirs(t, d)
		line.WriteString("a && cd " + d + "; ")
	}
	line.WriteString("cat README.md")
	got, refused := Router{Workspace: base}.Masked(Call{Command: line.String(), InDir: true, Runs: true})
	if !refused || !strings.Contains(got.Result, "more than thirty-two directories") {
		t.Errorf("got %+v refused=%v, want the line refused for its directories", got, refused)
	}
}

func testUncertainCd(t *testing.T) {
	base := realDir(t)
	home, ws, out := filepath.Join(base, "home"), filepath.Join(base, "ws"), filepath.Join(base, "out")
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(base, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "config"))
	mkdirs(t, filepath.Join(ws, ".git", "hooks"), filepath.Join(ws, "sub"), filepath.Join(home, ".ssh"), out)
	if err := os.WriteFile(filepath.Join(home, ".ssh", "id_rsa"), []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sc, problems := scope.New(ws)
	if sc == nil {
		t.Fatal(problems)
	}
	r := Router{Scope: sc, Workspace: ws}
	kinds := []struct {
		code string
		cd   string
		path string
	}{
		{"H", out, "cp x .git/hooks/pre-commit"},
		{"M", home, "cat .ssh/id_rsa"},
		{"S", filepath.Join(ws, "sub"), "cat ../home/.ssh/id_rsa"},
		{"O", filepath.Join(ws, "sub"), "cat README.md"},
	}
	for _, c := range []struct {
		name, shape string
		// was and now are the kinds refused on the line before and after.
		was, now string
	}{
		// A cd that surely ran is followed, as it was.
		{"a cd, then the path", "CD; X", "HM", "HM"},
		{"a cd with its errors dropped", "CD 2>/dev/null; X", "", "HM"},
		{"a cd joined by &&", "CD && X", "HM", "HM"},
		{"two cds", "CD && cd . ; X", "HM", "HM"},
		{"a cd with no operand", "cd; X", "HMS", "HMS"},
		{"a cd with a flag", "cd -P CD_DIR; X", "", "HM"},
		{"pushd", "PUSH; X", "HM", "HM"},
		// A cd that may not have run.
		{"behind a command that may fail", "a && CD; X", "HM", "HMS"},
		{"behind two", "a && b && CD; X", "HM", "HMS"},
		{"before a command that may fail", "a && CD && b; X", "HM", "HMS"},
		{"behind ||", "a || CD; X", "", "HMS"},
		{"behind || and &&", "a || b && CD; X", "HM", "HMS"},
		{"before ||", "a || CD || b; X", "", "HMS"},
		{"behind || to a variable", "a || cd $V; X", "", "HMS"},
		// In a shell of its own.
		{"a subshell", "(CD); X", "", "HMS"},
		{"a subshell that runs a command", "(CD && make); X", "", "HMS"},
		{"a path inside a subshell", "(CD; X)", "", "HMS"},
		{"a pipeline", "CD | cat; X", "", "HMS"},
		{"after a pipe", "a | CD; X", "", "HMS"},
		{"the background", "CD & wait; X", "", "HMS"},
		{"a background subshell", "(CD; X) &", "", "HMS"},
		{"a background list", "CD && make & wait; X", "", "HMS"},
		// In a body or a group.
		{"an if", "if a; then CD; fi; X", "HM", "HMS"},
		{"a path inside an if", "if a; then CD; X; fi", "HM", "HMS"},
		{"a while", "while a; do CD; done; X", "HM", "HMS"},
		{"a function", "f() { CD; }; f; X", "", "HMS"},
		{"a brace group", "{ CD; }; X", "", "HMS"},
		{"inside a brace group", "{ CD; X; }", "", "HMS"},
		// Opened on one line, the cd on another.
		{"a subshell over lines", "(\nCD\n)\nX", "HM", "HMS"},
		{"an if over lines", "if a; then\nCD\nfi\nX", "HM", "HMS"},
		{"a while over lines", "while a; do\nCD\ndone\nX", "HM", "HMS"},
		{"a function over lines", "f() {\nCD\n}\nf\nX", "HM", "HMS"},
		{"a brace group over lines", "{\nCD\n}\nX", "HM", "HMS"},
		{"a case over lines", "case x in\n x)\n CD\n ;;\nesac\nX", "HM", "HMS"},
		{"text that closes what was not opened", "fi\nCD\nX", "HM", "HMS"},
		// A target the line does not name, and a way back.
		{"a variable", "cd $V; X", "", "HMS"},
		{"a substitution", "cd $(echo CD_DIR); X", "", "HMS"},
		{"a directory that is not there", "cd nosuch; X", "", "HS"},
		{"cd -", "CD; cd -; X", "", "HMS"},
		{"pushd and popd", "PUSH; popd; X", "", "HMS"},
		// No cd at all.
		{"no cd", "X", "HS", "HS"},
		{"a command first", "true; X", "HS", "HS"},
	} {
		for _, k := range kinds {
			t.Run(c.name+"/"+k.code, func(t *testing.T) {
				line := strings.NewReplacer("CD_DIR", k.cd, "CD", "cd "+k.cd, "PUSH", "pushd "+k.cd, "X", k.path).Replace(c.shape)
				_, refused := r.Masked(Call{Command: line, InDir: true, Runs: true})
				if want := strings.Contains(c.now, k.code); refused != want {
					t.Errorf("%q: refused = %v, want %v", line, refused, want)
				}
				if was := strings.Contains(c.was, k.code); was && !refused {
					t.Errorf("%q was refused and is not", line)
				}
			})
		}
	}
}
