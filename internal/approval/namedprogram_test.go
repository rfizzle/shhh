package approval

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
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
	appendFile(t, filepath.Join(repo, ".git", "config"), text)
}

func appendFile(t *testing.T, path, text string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

func writeIn(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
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
	writeIn(t, repo, ".gitattributes", "*.txt diff=t\n*.bin diff=d\n")
	writeIn(t, repo, "a.txt", "one\n")
	writeIn(t, repo, "b.bin", "one\n")
	gitIn(t, repo, "", "add", "-A")
	gitIn(t, repo, "", "commit", "-q", "-m", "first")
	writeIn(t, repo, "a.txt", "two\n")
	writeIn(t, repo, "b.bin", "two\n")
	gitIn(t, repo, "", "commit", "-q", "-am", "second")
	writeIn(t, repo, "a.txt", "three\n")
	appendConfig(t, repo, config)
	return repo
}

// signHead replaces HEAD with the same commit carrying a signature header, so
// anything that verifies signatures starts the verifier on it.
func signHead(t *testing.T, repo string) {
	t.Helper()
	body := gitIn(t, repo, "", "cat-file", "commit", "HEAD")
	head, rest, _ := strings.Cut(body, "\n\n")
	signed := head + "\ngpgsig -----BEGIN PGP SIGNATURE-----\n \n x\n -----END PGP SIGNATURE-----\n\n" + rest
	sha := strings.TrimSpace(gitIn(t, repo, signed, "hash-object", "-t", "commit", "-w", "--stdin"))
	gitIn(t, repo, "", "update-ref", "HEAD", sha)
}

// markerSet is programs that each leave a file named for them behind when
// anything runs them.
type markerSet struct {
	t   *testing.T
	dir string
	bin string
}

func newMarkers(t *testing.T) markerSet {
	return markerSet{t: t, dir: t.TempDir(), bin: t.TempDir()}
}

// program is a marker program called name, which passes its input through.
func (m markerSet) program(name string) string {
	m.t.Helper()
	path := filepath.Join(m.bin, "mk-"+name)
	script := "#!/bin/sh\necho \"$0 $*\" >> '" + filepath.Join(m.dir, name) + "'\ncat >/dev/null 2>&1\nexit 0\n"
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		m.t.Fatal(err)
	}
	return path
}

// taken is the markers left since the last call, cleared.
func (m markerSet) taken() []string {
	m.t.Helper()
	entries, err := os.ReadDir(m.dir)
	if err != nil {
		m.t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
		_ = os.Remove(filepath.Join(m.dir, e.Name()))
	}
	return names
}

// bareEnv is this process's environment without any git switch it inherited
// — a hermetic make hands every test the file watcher blanked — so a control
// run under it is what git does with nothing of shhh's in the way.
func bareEnv() []string {
	var kept []string
	for _, pair := range os.Environ() {
		name, _, _ := strings.Cut(pair, "=")
		if strings.HasPrefix(name, "GIT_CONFIG_KEY_") || strings.HasPrefix(name, "GIT_CONFIG_VALUE_") ||
			name == "GIT_CONFIG_COUNT" || name == "GIT_CONFIG_PARAMETERS" || name == "GIT_OPTIONAL_LOCKS" || name == "GIT_PAGER" {
			continue
		}
		kept = append(kept, pair)
	}
	return kept
}

// runLine runs line through sh in dir under env, as a command of the
// session's is run.
func runLine(dir, line string, env []string) {
	cmd := exec.Command("/bin/sh", "-c", line)
	cmd.Dir = dir
	cmd.Env = env
	_ = cmd.Run()
}

// verdict is what answers line before it runs: "list" where the inspection
// list refuses it, "rule" where the standing rule does, and "ran" otherwise.
func verdict(r Router, line string) string {
	if !permission.ReadOnlyAllowed(line, nil) {
		return "list"
	}
	if _, refused := r.NamedProgram(namedCall(line)); refused {
		return "rule"
	}
	return "ran"
}

// posixShellForTest is whether lines are read with the POSIX quoting the
// rule's reading takes, and run through sh here.
func posixShellForTest() bool { return runtime.GOOS != "windows" }

func namedCall(line string) Call {
	return Call{Command: line, InDir: true, Runs: true}
}

// A git that would start a diff driver an untrusted checkout's own
// configuration names is refused, with the sentence that names the key and
// the spelling that starts no driver; the spelling, a verb that starts none, a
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
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[diff \"t\"]\n\ttextconv = mine\n[diff]\n\texternal = mine\n[pretty]\n\tsig = %G?\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, ok := (Router{Workspace: plain}).NamedProgram(namedCall("git log -p")); ok {
		t.Errorf("the person's global configuration is theirs and was refused: %+v", got)
	}
	if got, ok := (Router{Workspace: t.TempDir()}).NamedProgram(namedCall("git diff")); ok {
		t.Errorf("outside a repository git says so itself, and the rule refused: %+v", got)
	}
}

// A format the untrusted checkout names that verifies a signature — a pretty
// alias or format.pretty holding %G — refuses every log, show, stash list and
// shortlog, whatever the line says, since no flag stops it; the sentence
// offers no spelling. A diff, a blame and a status are not formats, and a
// trusted checkout runs them all.
func TestNamedProgram_ASignatureFormatTheCheckoutNamesRefusesEveryLog(t *testing.T) {
	if !posixShellForTest() {
		t.Skip("commands run through a shell that does not quote the POSIX way")
	}
	isolateGit(t)
	alias := driverRepo(t, "[pretty]\n\tsig = %h %G?\n")
	format := driverRepo(t, "[format]\n\tpretty = %h %GS\n")
	both := driverRepo(t, "[pretty]\n\tsig = %G?\n[diff \"t\"]\n\ttextconv = /nonexistent/mk\n")
	for repo, key := range map[string]string{alias: "pretty.sig", format: "format.pretty", both: "pretty.sig"} {
		r := Router{Workspace: repo}
		for _, line := range []string{
			"git log", "git log --oneline", "git log --no-textconv --no-ext-diff", "git log --pretty=sig -1",
			"git log -p", "git show -s --no-textconv --no-ext-diff HEAD", "git stash list", "git shortlog -s HEAD",
		} {
			got, ok := r.NamedProgram(namedCall(line))
			want := Refusal{Result: permission.SignatureFormatResult(key), Reason: permission.NamedProgramReason, Code: observe.ReasonSafety}
			if !ok || got != want {
				t.Errorf("%s: %q answered %+v, %v; want %+v", key, line, got, ok, want)
			}
			if strings.Contains(got.Result, "--no-") {
				t.Errorf("%q: the model is offered a spelling that is not safe: %q", line, got.Result)
			}
		}
		if got, ok := (Router{Workspace: repo, OwnPrograms: true}).NamedProgram(namedCall("git log")); ok {
			t.Errorf("a trusted checkout runs its own formats and was refused: %+v", got)
		}
	}
	for _, line := range []string{"git diff", "git blame a.txt", "git status", "git diff --no-textconv --no-ext-diff"} {
		if got, ok := (Router{Workspace: alias}).NamedProgram(namedCall(line)); ok {
			t.Errorf("%q formats no commit and was refused: %+v", line, got)
		}
	}
	if got, _ := (Router{Workspace: both}).NamedProgram(namedCall("git diff")); got.Result != permission.NamedProgramResult("diff.t.textconv") {
		t.Errorf("a diff on a checkout naming both is told of the driver, got %q", got.Result)
	}
}

// Nothing fails open: a configuration git cannot read is one that names a
// program, and the refusal says the configuration could not be read; a line
// that formats commits is offered no spelling, since none is known to be safe.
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
		got, ok = (Router{Workspace: dir}).NamedProgram(namedCall("git log --no-textconv --no-ext-diff"))
		if !ok || got.Result != permission.SignatureFormatResult("") {
			t.Errorf("%s: a log on an unreadable configuration answered %+v, %v", dir, got, ok)
		}
	}
}

// The lines a review ran against a checkout whose configuration names a
// marker-writing program under every key a reading could start: each is
// refused by the list (a flag that turns a program on), refused by the rule
// (a driver the configuration names), or run under the session's environment
// and starts nothing but the residual its case names. A filter is not named:
// it is the accepted class, and a marker it wrote would make the assertion
// lie.
func TestAListedGitStartsNothingAnUntrustedCheckoutNames(t *testing.T) {
	if !posixShellForTest() {
		t.Skip("commands run through a shell that does not quote the POSIX way")
	}
	isolateGit(t)
	m := newMarkers(t)
	hooks := t.TempDir()
	if err := os.WriteFile(filepath.Join(hooks, "post-index-change"), []byte("#!/bin/sh\necho hook >> '"+filepath.Join(m.dir, "hook")+"'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	repo := driverRepo(t, "")
	signHead(t, repo)
	appendConfig(t, repo, "[core]\n\tfsmonitor = "+m.program("fsmonitor")+"\n\tpager = "+m.program("pager")+"\n\thooksPath = "+hooks+"\n"+
		"[diff]\n\texternal = "+m.program("extdiff")+"\n"+
		"[diff \"t\"]\n\ttextconv = "+m.program("textconv")+"\n"+
		"[diff \"d\"]\n\tcommand = "+m.program("drvcmd")+"\n"+
		"[gpg]\n\tprogram = "+m.program("gpg")+"\n"+
		"[log]\n\tshowSignature = true\n")

	// Each run gives b.bin, whose content is unchanged, a modification time
	// in the past that its index entry does not record: never racy, so the
	// answer does not depend on the clock, and stat-dirty every time, so a
	// git that refreshes the index has a reason to write it.
	stirred := 0
	run := func(line string, env []string) {
		t.Helper()
		stirred++
		at := time.Unix(1_600_000_000+int64(stirred), 0)
		if err := os.Chtimes(filepath.Join(repo, "b.bin"), at, at); err != nil {
			t.Fatal(err)
		}
		runLine(repo, line, env)
	}

	// The fixture is live: without the session's environment and the rule,
	// a status starts the file watcher and the index-change hook, and a diff
	// the checkout's drivers.
	m.taken()
	run("git status", bareEnv())
	if got := m.taken(); !slices.Contains(got, "fsmonitor") || !slices.Contains(got, "hook") {
		t.Fatalf("under the inherited environment a status started %v, so this test proves nothing", got)
	}
	run("git diff", bareEnv())
	if got := m.taken(); !slices.Contains(got, "extdiff") {
		t.Fatalf("under the inherited environment a diff started %v, so this test proves nothing", got)
	}

	// A working-tree diff refreshes the index whatever the optional-lock
	// switch says, and so runs the hook an index rewrite starts: the stated
	// residual, the same hook the host's own status between rounds runs.
	// A status honours the switch and must start nothing.
	indexHook := []string{"hook"}
	r := Router{Workspace: repo}
	for _, c := range []struct {
		line     string
		want     string // "list", "rule" or "ran"
		residual []string
	}{
		{"git status", "ran", nil},
		{"git status --porcelain", "ran", nil},
		{"git ls-files", "ran", nil},
		{"git ls-files -m", "ran", nil},
		{"git diff --no-textconv --no-ext-diff", "ran", indexHook},
		{"git diff --cached --no-textconv --no-ext-diff", "ran", nil},
		{"git blame --no-textconv a.txt", "ran", nil},
		{"git log -p --no-textconv --no-ext-diff", "ran", nil},
		{"git show --no-textconv --no-ext-diff HEAD", "ran", nil},
		{"git describe --always", "ran", nil},
		{"git log --format=%G? --no-textconv --no-ext-diff", "list", nil},
		{"git branch --format='%(signature)'", "list", nil},
		{"git tag -l --format='%(signature)'", "list", nil},
		{"git shortlog --format=%G? HEAD", "list", nil},
		{"git branch --format='%(refname)'", "ran", nil},
		{"git shortlog -s HEAD", "ran", nil},
		{"git diff", "rule", nil},
		{"git diff --cached", "rule", nil},
		{"git blame a.txt", "rule", nil},
		{"git log", "rule", nil},
		{"git log -p", "rule", nil},
		{"git show HEAD", "rule", nil},
		{"git show --textconv HEAD", "list", nil},
		{"git log -p --textconv", "list", nil},
		{"git log --show-signature --no-textconv --no-ext-diff", "list", nil},
		{"git describe --dirty", "list", nil},
	} {
		if got := verdict(r, c.line); got != c.want {
			t.Errorf("%q: %s, want %s", c.line, got, c.want)
			continue
		}
		if c.want != "ran" {
			continue
		}
		run(c.line, hostgit.SessionEnv(os.Environ()))
		for _, name := range m.taken() {
			if !slices.Contains(c.residual, name) {
				t.Errorf("%q started %s, which the checkout names", c.line, name)
			}
		}
	}
}

// A format the checkout names that verifies a signature starts the verifier
// under the session's environment and with every diff driver turned off, so
// the rule refuses each line that prints commits on that checkout.
func TestASignatureFormatTheCheckoutNamesIsRefused(t *testing.T) {
	if !posixShellForTest() {
		t.Skip("commands run through a shell that does not quote the POSIX way")
	}
	isolateGit(t)
	m := newMarkers(t)
	repo := driverRepo(t, "")
	signHead(t, repo)
	appendConfig(t, repo, "[gpg]\n\tprogram = "+m.program("gpg")+"\n[pretty]\n\tsig = %h %G? %GS\n[format]\n\tpretty = sig\n")

	m.taken()
	runLine(repo, "git log --no-textconv --no-ext-diff -1", hostgit.SessionEnv(os.Environ()))
	if got := m.taken(); !slices.Contains(got, "gpg") {
		t.Fatalf("the checkout's format started %v under the session's environment, so this test proves nothing", got)
	}
	r := Router{Workspace: repo}
	for _, line := range []string{
		"git log", "git log --no-textconv --no-ext-diff", "git log --pretty=sig -1", "git log --format=sig -1",
		"git show --no-textconv --no-ext-diff -s --pretty=sig HEAD", "git show --no-textconv --no-ext-diff -s HEAD",
		"git shortlog --format=sig HEAD", "git stash list",
	} {
		if got := verdict(r, line); got == "ran" {
			t.Errorf("%q would run and verify a signature", line)
		}
	}
}

// A merge driver the checkout names runs on a log or show that re-merges a
// merge commit, with every diff driver off, so the flag that asks for it is
// not an inspection command.
func TestARemergeDiffIsNotARead(t *testing.T) {
	if !posixShellForTest() {
		t.Skip("commands run through a shell that does not quote the POSIX way")
	}
	isolateGit(t)
	m := newMarkers(t)
	repo := t.TempDir()
	gitIn(t, repo, "", "init", "-q", "-b", "main")
	writeIn(t, repo, ".gitattributes", "m.txt merge=mdrv\n")
	writeIn(t, repo, "m.txt", "base\n")
	gitIn(t, repo, "", "add", "-A")
	gitIn(t, repo, "", "commit", "-q", "-m", "base")
	gitIn(t, repo, "", "checkout", "-q", "-b", "other")
	writeIn(t, repo, "m.txt", "other\n")
	gitIn(t, repo, "", "commit", "-q", "-am", "other")
	gitIn(t, repo, "", "checkout", "-q", "main")
	writeIn(t, repo, "m.txt", "main\n")
	gitIn(t, repo, "", "commit", "-q", "-am", "main")
	gitIn(t, repo, "", "merge", "-q", "-s", "ours", "-m", "merge", "other")
	appendConfig(t, repo, "[merge \"mdrv\"]\n\tdriver = "+m.program("merge")+" %O %A %B\n")

	m.taken()
	runLine(repo, "git log -1 -p --no-textconv --no-ext-diff --remerge-diff", hostgit.SessionEnv(os.Environ()))
	if got := m.taken(); !slices.Contains(got, "merge") {
		t.Fatalf("a re-merge started %v under the session's environment, so this test proves nothing", got)
	}
	runLine(repo, "git log -1 -p --no-textconv --no-ext-diff --diff-merges=remerge", hostgit.SessionEnv(os.Environ()))
	if got := m.taken(); !slices.Contains(got, "merge") {
		t.Fatalf("a re-merge by its other name started %v, so this test proves nothing", got)
	}
	// The configuration can ask for the re-merge too, for any line that says
	// -m: the session's environment overrules it.
	appendConfig(t, repo, "[log]\n\tdiffMerges = remerge\n")
	const split = "git log -1 -p -m --no-textconv --no-ext-diff"
	runLine(repo, split, bareEnv())
	if got := m.taken(); !slices.Contains(got, "merge") {
		t.Fatalf("log.diffMerges started %v under the inherited environment, so this test proves nothing", got)
	}
	if got := verdict(Router{Workspace: repo}, split); got != "ran" {
		t.Fatalf("%q: %s, want ran", split, got)
	}
	runLine(repo, split, hostgit.SessionEnv(os.Environ()))
	if got := m.taken(); slices.Contains(got, "merge") {
		t.Errorf("%q re-merged through the checkout's driver under the session's environment", split)
	}
	r := Router{Workspace: repo}
	for _, line := range []string{
		"git log -1 -p --no-textconv --no-ext-diff --remerge-diff", "git show --no-textconv --no-ext-diff --remerge-diff HEAD",
		"git log -1 -p --no-textconv --no-ext-diff --remerge",
		"git log -1 -p --no-textconv --no-ext-diff --diff-merges=remerge", "git log -1 -p --no-textconv --no-ext-diff --diff-merges=r",
		"git show --no-textconv --no-ext-diff --diff-merges remerge HEAD", "git log -1 -p --no-textconv --no-ext-diff --diff-m=r",
	} {
		if got := verdict(r, line); got != "list" {
			t.Errorf("%q: %s, want list", line, got)
		}
	}
}

// A submodule's own store is read by the submodule's git, which the line's
// flags never reach: a diff that asks for the submodule's diff starts the
// converter it names. The flag that asks is not an inspection command, and a
// superproject whose configuration asks for it is overruled by the
// session's environment.
func TestASubmodulesDiffIsNotRead(t *testing.T) {
	if !posixShellForTest() {
		t.Skip("commands run through a shell that does not quote the POSIX way")
	}
	isolateGit(t)
	m := newMarkers(t)
	repo := t.TempDir()
	gitIn(t, repo, "", "init", "-q")
	writeIn(t, repo, "main.txt", "x\n")
	gitIn(t, repo, "", "add", "main.txt")
	gitIn(t, repo, "", "commit", "-q", "-m", "init")
	sub := filepath.Join(repo, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, sub, "", "init", "-q")
	writeIn(t, sub, ".gitattributes", "*.txt diff=s\n")
	writeIn(t, sub, "s.txt", "one\n")
	gitIn(t, sub, "", "add", "-A")
	gitIn(t, sub, "", "commit", "-q", "-m", "sub")
	writeIn(t, repo, ".gitmodules", "[submodule \"sub\"]\n\tpath = sub\n\turl = ./sub\n")
	gitIn(t, repo, "", "add", "sub", ".gitmodules")
	gitIn(t, repo, "", "commit", "-q", "-m", "gitlink")
	writeIn(t, sub, "s.txt", "two\n")
	appendConfig(t, sub, "[diff \"s\"]\n\ttextconv = "+m.program("subtextconv")+"\n")

	session := hostgit.SessionEnv(os.Environ())
	m.taken()
	runLine(repo, "git diff --no-textconv --no-ext-diff --submodule=diff", session)
	if got := m.taken(); !slices.Contains(got, "subtextconv") {
		t.Fatalf("a submodule diff started %v under the session's environment, so this test proves nothing", got)
	}
	r := Router{Workspace: repo}
	for _, line := range []string{"git diff --no-textconv --no-ext-diff --submodule=diff", "git diff --no-textconv --no-ext-diff --subm=diff"} {
		if got := verdict(r, line); got != "list" {
			t.Errorf("%q: %s, want list", line, got)
		}
	}

	appendConfig(t, repo, "[diff]\n\tsubmodule = diff\n")
	runLine(repo, "git diff --no-textconv --no-ext-diff", bareEnv())
	if got := m.taken(); !slices.Contains(got, "subtextconv") {
		t.Fatalf("the superproject's diff.submodule started %v, so this test proves nothing", got)
	}
	const shielded = "git diff --no-textconv --no-ext-diff"
	if got := verdict(r, shielded); got != "ran" {
		t.Fatalf("%q: %s, want ran", shielded, got)
	}
	runLine(repo, shielded, session)
	if got := m.taken(); slices.Contains(got, "subtextconv") {
		t.Errorf("%q started the submodule's converter under the session's environment: %v", shielded, got)
	}
}
