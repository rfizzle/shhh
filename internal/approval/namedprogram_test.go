package approval

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/rfizzle/shhh/internal/hostgit"
	"github.com/rfizzle/shhh/internal/observe"
	"github.com/rfizzle/shhh/internal/permission"
)

// isolateGit points git at a home of the test's own and no system file, so
// the person's configuration is never what a test reads.
func isolateGit(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	return home
}

// gitIn runs one setup git in dir, under this process's environment and
// nothing a session adds; a failure fails the test.
func gitIn(t *testing.T, dir string, stdin string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	out, err := cmd.Output()
	if err != nil {
		stderr := ""
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			stderr = string(exit.Stderr)
		}
		t.Fatalf("git %v: %v: %s", args, err, stderr)
	}
	return string(out)
}

// appendConfig adds text to the repository's own configuration file.
func appendConfig(t *testing.T, repo, text string) {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(repo, ".git", "config"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

// driverRepo is a repository with two commits touching a.txt and b.bin, a
// .gitattributes that gives each a diff driver, and a change to a.txt in the
// working tree; config is added to its own configuration last.
func driverRepo(t *testing.T, config string) string {
	t.Helper()
	repo := t.TempDir()
	gitIn(t, repo, "", "init", "-q")
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(".gitattributes", "*.txt diff=t\n*.bin diff=d\n")
	write("a.txt", "one\n")
	write("b.bin", "one\n")
	gitIn(t, repo, "", "add", "-A")
	gitIn(t, repo, "", "commit", "-q", "-m", "first")
	write("a.txt", "two\n")
	write("b.bin", "two\n")
	gitIn(t, repo, "", "commit", "-q", "-am", "second")
	write("a.txt", "three\n")
	appendConfig(t, repo, config)
	return repo
}

// posixShellForTest is whether lines are read with the POSIX quoting the
// rule's reading takes, and run through sh here.
func posixShellForTest() bool { return runtime.GOOS != "windows" }

func namedCall(line string) Call {
	return Call{Command: line, InDir: true, Runs: true}
}

// A git that would start a diff driver an untrusted checkout's own
// configuration names is refused, with the sentence that names the key and
// the spelling that starts nothing; the spelling, a verb that starts none, a
// trusted checkout, a configuration that names none, and the person's own
// global configuration are not.
func TestNamedProgram_RefusesADriverAnUntrustedCheckoutNames(t *testing.T) {
	if !posixShellForTest() {
		t.Skip("commands run through a shell that does not quote the POSIX way")
	}
	home := isolateGit(t)
	repo := driverRepo(t, "[diff \"t\"]\n\ttextconv = /nonexistent/mk\n")
	r := Router{Workspace: repo}

	for _, line := range []string{"git diff", "git show HEAD", "git log", "git log -p", "git blame a.txt", "git stash list -p", "'git' diff"} {
		got, ok := r.NamedProgram(namedCall(line))
		if !ok {
			t.Errorf("%q was not refused", line)
			continue
		}
		want := Refusal{Result: permission.NamedProgramResult("diff.t.textconv"), Reason: permission.NamedProgramReason, Code: observe.ReasonSafety}
		if got != want {
			t.Errorf("%q: refusal = %+v, want %+v", line, got, want)
		}
		if !strings.Contains(got.Result, "(diff.t.textconv)") || !strings.Contains(got.Result, "--no-textconv --no-ext-diff") {
			t.Errorf("%q: the model is not told the key and the spelling: %q", line, got.Result)
		}
	}
	for _, line := range []string{
		"git status", "git ls-files", "git diff --no-textconv --no-ext-diff", "git blame --no-textconv a.txt",
		"git log -p --no-ext-diff --no-textconv", "git rev-parse HEAD", "ls",
	} {
		if got, ok := r.NamedProgram(namedCall(line)); ok {
			t.Errorf("%q starts no driver and was refused: %+v", line, got)
		}
	}
	for _, c := range []Call{
		{Command: "git diff", Write: true},
		{Command: "git diff", Host: "example.com"},
		{Command: ""},
	} {
		if got, ok := r.NamedProgram(c); ok {
			t.Errorf("%+v is not a command the rule reads and was refused: %+v", c, got)
		}
	}
	if got, ok := (Router{Workspace: repo, OwnPrograms: true}).NamedProgram(namedCall("git diff")); ok {
		t.Errorf("a trusted checkout runs its own drivers and was refused: %+v", got)
	}

	plain := driverRepo(t, "")
	if got, ok := (Router{Workspace: plain}).NamedProgram(namedCall("git diff")); ok {
		t.Errorf("a configuration that names no driver was refused: %+v", got)
	}
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[diff \"t\"]\n\ttextconv = mine\n[diff]\n\texternal = mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, ok := (Router{Workspace: plain}).NamedProgram(namedCall("git log -p")); ok {
		t.Errorf("the person's global configuration is theirs and was refused: %+v", got)
	}
	if got, ok := (Router{Workspace: t.TempDir()}).NamedProgram(namedCall("git diff")); ok {
		t.Errorf("outside a repository git says so itself, and the rule refused: %+v", got)
	}
}

// Nothing fails open: a configuration git cannot read is one that names a
// program, and the refusal says the configuration could not be read.
func TestNamedProgram_AConfigurationThatCannotBeReadIsRefused(t *testing.T) {
	isolateGit(t)
	broken := t.TempDir()
	if err := os.WriteFile(filepath.Join(broken, ".git"), []byte("gitdir: "+filepath.Join(broken, "missing")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	unparsed := driverRepo(t, "[diff \"t\"\n\ttextconv = mk\n")
	for _, dir := range []string{broken, unparsed} {
		got, ok := (Router{Workspace: dir}).NamedProgram(namedCall("git diff"))
		if !ok || got.Result != permission.NamedProgramResult("") || !strings.Contains(got.Result, "(its configuration could not be read)") {
			t.Errorf("%s: an unreadable configuration answered %+v, %v", dir, got, ok)
		}
	}
}

// The lines a review ran against a checkout whose configuration names a
// marker-writing program under every key a reading could start: each is
// refused by the list (a flag that turns a driver on), refused by the rule
// (a driver the configuration names), or run under the session's environment
// and starts nothing. A filter is not named: it is the accepted class, and a
// marker it wrote would make the assertion lie.
func TestAListedGitStartsNothingAnUntrustedCheckoutNames(t *testing.T) {
	if !posixShellForTest() {
		t.Skip("commands run through a shell that does not quote the POSIX way")
	}
	isolateGit(t)
	markers := t.TempDir()
	bin := t.TempDir()
	hooks := t.TempDir()
	marker := func(name string) string {
		path := filepath.Join(bin, "mk-"+name)
		script := "#!/bin/sh\necho \"$0 $*\" >> '" + filepath.Join(markers, name) + "'\ncat >/dev/null 2>&1\nexit 0\n"
		if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		return path
	}
	if err := os.WriteFile(filepath.Join(hooks, "post-index-change"), []byte("#!/bin/sh\necho hook >> '"+filepath.Join(markers, "hook")+"'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	repo := driverRepo(t, "")
	// A commit carrying a signature header, so a log that shows signatures
	// starts the verifier.
	body := gitIn(t, repo, "", "cat-file", "commit", "HEAD")
	head, rest, _ := strings.Cut(body, "\n\n")
	signed := head + "\ngpgsig -----BEGIN PGP SIGNATURE-----\n \n x\n -----END PGP SIGNATURE-----\n\n" + rest
	sha := strings.TrimSpace(gitIn(t, repo, signed, "hash-object", "-t", "commit", "-w", "--stdin"))
	gitIn(t, repo, "", "update-ref", "HEAD", sha)
	appendConfig(t, repo, "[core]\n\tfsmonitor = "+marker("fsmonitor")+"\n\tpager = "+marker("pager")+"\n\thooksPath = "+hooks+"\n"+
		"[diff]\n\texternal = "+marker("extdiff")+"\n"+
		"[diff \"t\"]\n\ttextconv = "+marker("textconv")+"\n"+
		"[diff \"d\"]\n\tcommand = "+marker("drvcmd")+"\n"+
		"[gpg]\n\tprogram = "+marker("gpg")+"\n"+
		"[log]\n\tshowSignature = true\n")

	written := func() []string {
		entries, err := os.ReadDir(markers)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
			_ = os.Remove(filepath.Join(markers, e.Name()))
		}
		return names
	}
	run := func(line string, env []string) {
		t.Helper()
		// Touched so the index is stale and a status has a reason to
		// rewrite it.
		now := filepath.Join(repo, "b.bin")
		at := time.Now()
		if err := os.Chtimes(now, at, at); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("/bin/sh", "-c", line)
		cmd.Dir = repo
		cmd.Env = env
		_ = cmd.Run()
	}

	// The fixture is live: without the session's environment and the rule,
	// a status starts the file watcher and a diff the checkout's drivers.
	written()
	run("git status", os.Environ())
	if got := written(); len(got) == 0 {
		t.Fatal("the fixture's file watcher never ran under the inherited environment, so this test proves nothing")
	}
	run("git diff", os.Environ())
	if got := written(); len(got) == 0 {
		t.Fatal("the fixture's diff drivers never ran, so this test proves nothing")
	}

	r := Router{Workspace: repo}
	for _, c := range []struct {
		line string
		want string // "list", "rule" or "ran"
	}{
		{"git status", "ran"},
		{"git status --porcelain", "ran"},
		{"git ls-files", "ran"},
		{"git ls-files -m", "ran"},
		{"git diff --no-textconv --no-ext-diff", "ran"},
		{"git diff --cached --no-textconv --no-ext-diff", "ran"},
		{"git blame --no-textconv a.txt", "ran"},
		{"git log -p --no-textconv --no-ext-diff", "ran"},
		{"git show --no-textconv --no-ext-diff HEAD", "ran"},
		{"git describe --always", "ran"},
		{"git log --format=%G? --no-textconv --no-ext-diff", "list"},
		{"git branch --format='%(signature)'", "list"},
		{"git tag -l --format='%(signature)'", "list"},
		{"git shortlog --format=%G? HEAD", "list"},
		{"git branch --format='%(refname)'", "ran"},
		{"git shortlog -s HEAD", "ran"},
		{"git diff", "rule"},
		{"git diff --cached", "rule"},
		{"git blame a.txt", "rule"},
		{"git log", "rule"},
		{"git log -p", "rule"},
		{"git show HEAD", "rule"},
		{"git show --textconv HEAD", "list"},
		{"git log -p --textconv", "list"},
		{"git log --show-signature --no-textconv --no-ext-diff", "list"},
		{"git describe --dirty", "list"},
	} {
		got := "ran"
		switch {
		case !permission.ReadOnlyAllowed(c.line, nil):
			got = "list"
		default:
			if _, refused := r.NamedProgram(namedCall(c.line)); refused {
				got = "rule"
			}
		}
		if got != c.want {
			t.Errorf("%q: %s, want %s", c.line, got, c.want)
			continue
		}
		if got != "ran" {
			continue
		}
		run(c.line, hostgit.SessionEnv(os.Environ()))
		if names := written(); len(names) > 0 {
			t.Errorf("%q started what the checkout names: %v", c.line, names)
		}
	}
}
