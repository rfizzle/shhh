package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/approval"
	"github.com/rfizzle/shhh/internal/scope"
)

// A path after a cd that may not have run, or that moved a shell of its own,
// is read from every directory the line could be in, so a run with nobody to
// ask refuses a relative path that is protected in one of them, as the screen
// does. A line naming nothing that differs between the directories still runs.
func TestHeadlessApprover_AProtectedPathAfterAnUncertainCdIsRefused(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws, home := filepath.Join(base, "ws"), filepath.Join(base, "home")
	// out holds no store: a relative hook path there is nobody's.
	out := filepath.Join(base, "out")
	for _, d := range []string{filepath.Join(ws, ".git", "hooks"), filepath.Join(ws, "sub"), out, filepath.Join(home, ".ssh")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, ".ssh", "id_rsa"), []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(base, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "config"))
	sc, problems := scope.New(ws)
	if sc == nil {
		t.Fatal(problems)
	}
	sup := newTestProcessSupervisor(t)
	var ran []string
	run := headlessApprover(context.Background(), headlessApproval{
		opts:  printOpts{yes: true},
		rules: approval.Router{Scope: sc, Workspace: ws},
		run:   fakeRun(&ran), procSup: sup,
	})
	// CD is the cd and X the path the line names after it.
	shapes := []struct{ name, line string }{
		{"a subshell", "(CD); X"},
		{"a subshell that runs a command", "(CD && make); X"},
		{"a pipeline", "CD | cat; X"},
		{"the background", "CD & wait; X"},
		{"behind a command that may fail", "make && CD; X"},
		{"behind ||", "a || CD; X"},
		{"behind || and &&", "a || b && CD; X"},
		{"an if", "if a; then CD; fi; X"},
		{"a while", "while a; do CD; done; X"},
		{"a function", "f() { CD; }; f; X"},
		{"a brace group", "{ CD; }; X"},
		{"a list with a new line", "make && CD\nX"},
	}
	kinds := []struct{ name, cd, path string }{
		{"a git hook", "cd " + out, "cp x .git/hooks/pre-commit"},
		{"a masked key", "cd " + home, "cat .ssh/id_rsa"},
	}
	for _, s := range shapes {
		for _, k := range kinds {
			line := strings.NewReplacer("CD", k.cd, "X", k.path).Replace(s.line)
			t.Run(k.name+" after a cd in "+s.name, func(t *testing.T) {
				if got := run(execCall(line)); !strings.HasPrefix(got, "error:") {
					t.Errorf("%q ran: %q", line, got)
				}
				if got := run(processStartCall("p", line)); !strings.HasPrefix(got, "error:") {
					t.Errorf("%q started: %q", line, got)
				}
			})
		}
	}
	if len(ran) != 0 {
		t.Errorf("a refused command reached the runner: %q", ran)
	}
	for _, line := range []string{"(cd sub && make); echo done", "make && cd sub; echo done"} {
		if got := run(execCall(line)); strings.HasPrefix(got, "error:") {
			t.Errorf("%q refused: %q", line, got)
		}
	}
}
