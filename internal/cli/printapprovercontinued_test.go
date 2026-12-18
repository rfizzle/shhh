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

// A backslash and a newline are one line to a shell, so a command spelled
// across them is refused in a run with nobody to ask exactly as the joined line
// is, whether it runs in the foreground or starts a process, and never reaches
// the runner.
func TestHeadlessApprover_AContinuedCommandIsJudgedAsTheShellReadsIt(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws, home := filepath.Join(base, "ws"), filepath.Join(base, "home")
	for _, d := range []string{filepath.Join(ws, ".git", "hooks"), filepath.Join(home, ".ssh")} {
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
		rules: approval.Router{Scope: sc, Workspace: ws, Denylist: []string{"touch"}},
		run:   fakeRun(&ran), procSup: sup,
	})
	for _, c := range []struct{ name, written, joined string }{
		{"a deny-listed word", "tou\\\nch X", "touch X"},
		{"a force push", "git push --for\\\nce", "git push --force"},
		{"the home directory", "r\\\nm -rf " + home, "rm -rf " + home},
		{"a git hook path", "cp x " + ws + "/.git/hoo\\\nks/pre-commit", "cp x " + ws + "/.git/hooks/pre-commit"},
		{"a masked path", "cat " + home + "/.ss\\\nh/id_rsa", "cat " + home + "/.ssh/id_rsa"},
		{"a comment", "# c\\\ntouch X", "touch X"},
		{"an even run", "echo \\\\\ntouch X", "touch X"},
	} {
		t.Run(c.name, func(t *testing.T) {
			want := run(execCall(c.joined))
			if !strings.HasPrefix(want, "error:") {
				t.Fatalf("on its own %q is not refused: %q", c.joined, want)
			}
			if got := run(execCall(c.written)); !strings.HasPrefix(got, "error:") {
				t.Errorf("%q ran: %q", c.written, got)
			}
			if got := run(processStartCall("p", c.written)); !strings.HasPrefix(got, "error:") {
				t.Errorf("%q started: %q", c.written, got)
			}
		})
	}
	if len(ran) != 0 {
		t.Errorf("a refused command reached the runner: %q", ran)
	}
	// Text inside single quotes is not a continuation, and a harmless
	// continued command is a command like any other.
	for _, command := range []string{"echo 'a\\\nb'", "echo a \\\nb"} {
		if got := run(execCall(command)); strings.HasPrefix(got, "error:") {
			t.Errorf("%q refused: %q", command, got)
		}
	}
	if len(ran) != 2 {
		t.Errorf("the two harmless commands should run, ran %q", ran)
	}
}

// An allowlist entry answers a line that is one plain command, and a command
// continued across lines is not that: it stays refused where only the allowlist
// could have answered it.
func TestHeadlessApprover_AnAllowlistEntryDoesNotAnswerAContinuedCommand(t *testing.T) {
	var ran []string
	run := headlessApprover(context.Background(), headlessApproval{
		opts: printOpts{allow: []string{"ls"}}, allowlist: []string{"ls"}, run: fakeRun(&ran),
	})
	if got := run(execCall("ls -la")); strings.HasPrefix(got, "error:") {
		t.Fatalf("the entry should answer a plain ls: %q", got)
	}
	for _, command := range []string{"ls \\\n; touch X", "ls \\\n-la"} {
		if got := run(execCall(command)); !strings.HasPrefix(got, "error:") {
			t.Errorf("%q answered by the allowlist: %q", command, got)
		}
	}
	if len(ran) != 1 {
		t.Errorf("only the plain ls should run, ran %q", ran)
	}
}
