package structural

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/evidence"
	"github.com/rfizzle/shhh/internal/hostgit"
	"github.com/rfizzle/shhh/internal/hostgit/hostgittest"
	_ "github.com/rfizzle/shhh/internal/storage/datadir/datadirtest"
)

// stubInsideRepo decides the repository question for the duration of a test.
func stubInsideRepo(t *testing.T, inside bool) {
	t.Helper()
	orig := insideRepo
	insideRepo = func(string) bool { return inside }
	t.Cleanup(func() { insideRepo = orig })
}

// gitArgvFor builds one call's argv with its paths already resolved, so a
// test can read the argv a verb produces without a repository or a spawn.
func gitArgvFor(t *testing.T, ts *Toolset, raw string) []string {
	t.Helper()
	var a gitArgs
	if err := json.Unmarshal([]byte(raw), &a); err != nil {
		t.Fatal(err)
	}
	paths, err := ts.resolveGitPaths(a.Paths)
	if err != nil {
		t.Fatalf("resolving paths for %s: %v", raw, err)
	}
	argv, err := buildGitArgv(a, paths)
	if err != nil {
		t.Fatalf("building argv for %s: %v", raw, err)
	}
	return argv
}

func TestGitRegisteredOnlyInsideARepository(t *testing.T) {
	stubLookPath(t, map[string]string{"git": "/usr/bin/git"})

	stubInsideRepo(t, true)
	ts := NewToolset(t.TempDir())
	if ts == nil || !ts.Has(GitToolName) {
		t.Fatal("git should register inside a repository")
	}
	defs := ts.Definitions()
	if len(defs) != 1 || defs[0].Name != GitToolName {
		t.Fatalf("expected the git definition alone, got %v", defs)
	}

	stubInsideRepo(t, false)
	ts = NewToolset(t.TempDir())
	if ts == nil {
		t.Fatal("expected a toolset")
	}
	if ts.Has(GitToolName) {
		t.Fatal("git must not register outside a repository")
	}
	if len(ts.Definitions()) != 0 {
		t.Fatalf("expected no definitions outside a repository, got %v", ts.Definitions())
	}
	if _, err := ts.Execute(context.Background(), GitToolName, json.RawMessage(`{"verb":"status"}`)); err == nil ||
		!strings.Contains(err.Error(), "not inside a git repository") {
		t.Fatalf("expected a clean not-a-repository error, got %v", err)
	}
}

func TestBuildGitArgvPerVerb(t *testing.T) {
	ts := newTestToolset(t, nil)
	file := filepath.Join(ts.root, "main.go")
	if err := os.WriteFile(file, []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		args string
		want []string
	}{
		{
			name: "status",
			args: `{"verb":"status"}`,
			want: []string{"--no-pager", "--no-optional-locks", "status", "--porcelain=v1", "--branch", "--ignore-submodules=all", "--"},
		},
		{
			name: "log",
			args: `{"verb":"log","limit":5,"search":"NewToolset","ref":"main","paths":["main.go"]}`,
			want: []string{
				"--no-pager", "--no-optional-locks", "log", "--no-color", "--no-ext-diff",
				"--no-textconv", "--no-show-signature",
				"--date=short", "--pretty=format:%h %ad %an %s", "--max-count=5",
				"-SNewToolset", "main", "--", file,
			},
		},
		{
			name: "show",
			args: `{"verb":"show","ref":"HEAD~2","stat":true}`,
			want: []string{
				"--no-pager", "--no-optional-locks", "show", "--no-color", "--no-ext-diff",
				"--no-textconv", "--no-show-signature",
				"--unified=3", "--date=short", "--stat", "HEAD~2", "--",
			},
		},
		{
			name: "diff between two refs",
			args: `{"verb":"diff","ref":"main","to_ref":"HEAD"}`,
			want: []string{
				"--no-pager", "--no-optional-locks", "diff", "--no-color", "--no-ext-diff", "--no-textconv",
				"--ignore-submodules=all", "--unified=3", "main", "HEAD", "--",
			},
		},
		{
			name: "diff of the index",
			args: `{"verb":"diff","ref":"main","staged":true,"stat":true}`,
			want: []string{
				"--no-pager", "--no-optional-locks", "diff", "--no-color", "--no-ext-diff", "--no-textconv",
				"--ignore-submodules=all", "--unified=3", "--staged", "--stat", "main", "--",
			},
		},
		{
			name: "blame",
			args: `{"verb":"blame","paths":["main.go"],"start_line":10,"end_line":40,"ref":"v1.2.0"}`,
			want: []string{
				"--no-pager", "--no-optional-locks", "blame", "--no-color-lines", "--no-color-by-age",
				"--no-textconv", "--date=short", "-L10,40", "v1.2.0", "--", file,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := gitArgvFor(t, ts, tc.args)
			if len(got) != len(tc.want) {
				t.Fatalf("argv = %v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("argv[%d] = %q, want %q\nfull: %v", i, got[i], tc.want[i], got)
				}
			}
		})
	}
}

func TestBuildGitArgvAlwaysCarriesTheSafeFlags(t *testing.T) {
	ts := newTestToolset(t, nil)
	if err := os.WriteFile(filepath.Join(ts.root, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The minimal call each verb accepts: nothing optional is set, so a flag
	// missing here is one that rides on an argument rather than every spawn.
	minimal := []string{
		`{"verb":"status"}`,
		`{"verb":"log"}`,
		`{"verb":"show","ref":"HEAD"}`,
		`{"verb":"diff"}`,
		`{"verb":"blame","paths":["main.go"]}`,
	}
	// Every flag that writes a file, runs a program, or reaches configuration
	// that names one. None of them has a field to arrive in, so none may
	// appear in any argv this builder produces — and the match is by prefix,
	// because the attached --flag=value form is how one would arrive.
	forbidden := []string{
		"--output", "-O", "-c", "--config-env", "--exec-path",
		"--upload-pack", "--receive-pack", "--ext-diff", "--textconv",
		"--pager", "--show-signature", "--optional-locks",
	}
	for _, raw := range minimal {
		argv := gitArgvFor(t, ts, raw)
		if argv[0] != "--no-pager" {
			t.Fatalf("%s: every spawn leads with --no-pager, got %v", raw, argv)
		}
		if indexOf(argv, "--") < 0 {
			t.Fatalf("%s: every spawn carries the path delimiter, got %v", raw, argv)
		}
		for _, flag := range forbidden {
			for _, got := range argv {
				if got == flag || strings.HasPrefix(got, flag+"=") {
					t.Fatalf("%s: %s must not be in the vocabulary, got %v", raw, flag, argv)
				}
			}
		}
		// Colour is off on every verb, but git spells it three ways.
		coloured := contains(argv, "--no-color") ||
			contains(argv, "--porcelain=v1") ||
			(contains(argv, "--no-color-lines") && contains(argv, "--no-color-by-age"))
		if !coloured {
			t.Fatalf("%s: colour is not forced off, got %v", raw, argv)
		}
	}
}

// The pickaxe value is the one model-supplied string that rides attached to
// its flag rather than after the delimiter, because a separated one that
// began with a dash would be read as the next option.
func TestGitSearchRidesAttachedToItsFlag(t *testing.T) {
	argv, err := buildGitArgv(gitArgs{Verb: gitLog, Search: "-foo"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(argv, "-S-foo") {
		t.Fatalf("the search value should ride attached to -S, got %v", argv)
	}
	if contains(argv, "-foo") || contains(argv, "-S") {
		t.Fatalf("the search value must not become its own token, got %v", argv)
	}
}

// Pathspec magic is neutralised by resolution rather than by a check: every
// path is made absolute first, and magic is only magic at the start of the
// string. Pinned here so it is not re-derived from scratch.
func TestGitPathspecMagicIsNeutralised(t *testing.T) {
	ts := newTestToolset(t, nil)
	got, err := ts.resolveGitPaths([]string{":(glob)**/*.go"})
	if err != nil {
		t.Fatalf("a path that looks like pathspec magic should resolve as a path, got %v", err)
	}
	if !strings.HasPrefix(got[0], ts.root+string(os.PathSeparator)) {
		t.Fatalf("magic should be neutralised by making the path absolute, got %q", got[0])
	}
	// ":/" means "the root of the repository" as a pathspec, and the
	// repository is not the workspace. Resolution turns it into a literal
	// path under the workspace root, which is the neutralising.
	got, err = ts.resolveGitPaths([]string{":/"})
	if err != nil {
		t.Fatalf("the repository-root pathspec should resolve as a path, got %v", err)
	}
	if got[0] != filepath.Join(ts.root, ":") {
		t.Fatalf("the repository-root pathspec should not survive as magic, got %q", got[0])
	}
}

// The spawn's environment is the only place git configuration is overridden,
// and core.fsmonitor is why: git execs it on status, diff and blame. The
// environment is hostgit's; this holds the tool to taking it.
func TestGitSpawnEnvBlanksTheHookConfig(t *testing.T) {
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "core.fsmonitor")
	t.Setenv("GIT_CONFIG_VALUE_0", "/tmp/attacker")

	for _, name := range []string{GitToolName, GitWriteToolName} {
		env := spawnEnv(name)
		if !slices.Equal(env, hostgit.Env(nil)) {
			t.Fatalf("%s should spawn under hostgit's environment, got %q", name, env)
		}
		if slices.Contains(env, "GIT_CONFIG_VALUE_0=/tmp/attacker") {
			t.Fatalf("%s: an inherited hook path survived", name)
		}
	}
	if spawnEnv(FdToolName) != nil {
		t.Fatal("only git needs an environment; every other tool inherits the session's")
	}
}

func TestBuildGitArgvRefusesFlagShapedRefs(t *testing.T) {
	bad := []string{
		"--output=/tmp/x", "-n1", "--upload-pack=touch x",
		"HEAD;rm -rf /", "main branch", "HEAD:../outside", "$(id)", "..",
		strings.Repeat("a", maxGitRefLen+1),
	}
	for _, ref := range bad {
		a := gitArgs{Verb: gitShow, Ref: ref}
		if _, err := buildGitArgv(a, nil); err == nil {
			t.Fatalf("ref %q should be refused", ref)
		}
		a = gitArgs{Verb: gitDiff, Ref: "HEAD", ToRef: ref}
		if _, err := buildGitArgv(a, nil); err == nil {
			t.Fatalf("to_ref %q should be refused", ref)
		}
	}
	good := []string{"HEAD", "HEAD~3", "main", "v1.2.0", "feature/thing", "a1b2c3d", "main..HEAD", "@{u}", "HEAD^"}
	for _, ref := range good {
		if _, err := buildGitArgv(gitArgs{Verb: gitShow, Ref: ref}, nil); err != nil {
			t.Fatalf("ref %q should be accepted, got %v", ref, err)
		}
	}
}

func TestBuildGitArgvRefusesAVerbOutsideTheSet(t *testing.T) {
	for _, verb := range []string{"push", "checkout", "reset", "clean", "commit", ""} {
		if _, err := buildGitArgv(gitArgs{Verb: verb}, nil); err == nil {
			t.Fatalf("verb %q should be unreachable", verb)
		}
	}
}

func TestBuildGitArgvRefusesFieldsAVerbDoesNotTake(t *testing.T) {
	cases := []struct {
		args gitArgs
		want string
	}{
		{gitArgs{Verb: gitStatus, Ref: "HEAD"}, "ref"},
		{gitArgs{Verb: gitLog, Staged: true}, "staged"},
		{gitArgs{Verb: gitLog, StartLine: 3}, "start_line"},
		{gitArgs{Verb: gitShow, Ref: "HEAD", Limit: 5}, "limit"},
		{gitArgs{Verb: gitDiff, Search: "x"}, "search"},
		{gitArgs{Verb: gitBlame, Stat: true}, "stat"},
	}
	for _, tc := range cases {
		_, err := buildGitArgv(tc.args, []string{"/tmp/x"})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s with %s should be refused by name, got %v", tc.args.Verb, tc.want, err)
		}
	}
}

func TestBuildGitArgvVerbRequirements(t *testing.T) {
	if _, err := buildGitArgv(gitArgs{Verb: gitShow}, nil); err == nil {
		t.Fatal("show without a ref should be refused")
	}
	if _, err := buildGitArgv(gitArgs{Verb: gitDiff, ToRef: "HEAD"}, nil); err == nil {
		t.Fatal("to_ref without a ref should be refused")
	}
	// git takes at most one commit beside --staged; the pair earns a usage
	// dump, so it is refused here rather than spawned.
	if _, err := buildGitArgv(gitArgs{Verb: gitDiff, Ref: "main", ToRef: "HEAD", Staged: true}, nil); err == nil {
		t.Fatal("staged with two refs should be refused")
	}
	if _, err := buildGitArgv(gitArgs{Verb: gitBlame}, nil); err == nil {
		t.Fatal("blame without a path should be refused")
	}
	if _, err := buildGitArgv(gitArgs{Verb: gitBlame}, []string{"/a", "/b"}); err == nil {
		t.Fatal("blame with two paths should be refused")
	}
	if _, err := buildGitArgv(gitArgs{Verb: gitBlame, StartLine: 40, EndLine: 10}, []string{"/a"}); err == nil {
		t.Fatal("an inverted line window should be refused")
	}
	// A limit past the cap is clamped rather than refused: the model asked a
	// reasonable question with an unreasonable number.
	argv, err := buildGitArgv(gitArgs{Verb: gitLog, Limit: MaxGitLogCommits * 10}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(argv, "--max-count=100") {
		t.Fatalf("limit should clamp to the cap, got %v", argv)
	}
}

func TestGitPathsLandAfterTheDelimiter(t *testing.T) {
	ts := newTestToolset(t, nil)
	dashed := filepath.Join(ts.root, "-weird.go")
	if err := os.WriteFile(dashed, []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	argv := gitArgvFor(t, ts, `{"verb":"log","paths":["-weird.go"]}`)
	delim := indexOf(argv, "--")
	at := indexOf(argv, dashed)
	if delim < 0 || at < 0 || at < delim {
		t.Fatalf("a dash-prefixed path must follow the delimiter, got %v", argv)
	}
}

func TestGitPathsContainment(t *testing.T) {
	ts := newTestToolset(t, nil)

	if _, err := ts.resolveGitPaths([]string{".."}); err == nil ||
		!strings.Contains(err.Error(), "outside the workspace") {
		t.Fatalf("expected .. to be refused, got %v", err)
	}
	outside := t.TempDir()
	if _, err := ts.resolveGitPaths([]string{outside}); err == nil {
		t.Fatal("expected an absolute path outside the workspace to be refused")
	}
	if _, err := ts.resolveGitPaths([]string{""}); err == nil {
		t.Fatal("expected an empty path to be refused")
	}

	// A path that no longer exists is the tool's own subject matter: log and
	// show are asked about files deleted commits ago, so containment is
	// decided lexically rather than by resolving something that is gone.
	got, err := ts.resolveGitPaths([]string{"deleted/three/commits/ago.go"})
	if err != nil {
		t.Fatalf("a missing path should still resolve for history, got %v", err)
	}
	if want := filepath.Join(ts.root, "deleted/three/commits/ago.go"); got[0] != want {
		t.Fatalf("resolved %q, want %q", got[0], want)
	}
	if _, err := ts.resolveGitPaths([]string{"gone/../../elsewhere.go"}); err == nil {
		t.Fatal("expected traversal through a missing directory to be refused")
	}
}

// The containment check runs before anything is spawned: the binary here
// does not exist, so a call that reached the spawn would fail saying so.
func TestExecuteGitRefusesAnEscapingPathBeforeTheSpawn(t *testing.T) {
	ts := newTestToolset(t, map[string]string{GitToolName: filepath.Join(t.TempDir(), "no-such-git")})
	outside := t.TempDir()
	_, err := ts.Execute(context.Background(), GitToolName, json.RawMessage(`{"verb":"log","paths":["`+outside+`"]}`))
	if err == nil || !strings.Contains(err.Error(), "outside the workspace") {
		t.Fatalf("expected containment to refuse before the spawn, got %v", err)
	}
}

func TestGitPathsSymlinkEscapeRejected(t *testing.T) {
	ts := newTestToolset(t, nil)
	outside := t.TempDir()
	target := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(target, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(ts.root, "link.txt")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := ts.resolveGitPaths([]string{"link.txt"}); err == nil ||
		!strings.Contains(err.Error(), "outside the workspace") {
		t.Fatalf("a symlink out of the workspace should be refused, got %v", err)
	}
}

func TestShapeGitOutputBoundsTheVerbsWithANarrowerQuestion(t *testing.T) {
	// show and diff have no argument that would return less, so their size is
	// the reduction pipeline's job: a bound here would drop the tail of a
	// patch somewhere nothing can retrieve it.
	long := strings.Repeat("line\n", 5000)
	for _, verb := range []string{gitShow, gitDiff} {
		if got := shapeGitOutput(gitArgs{Verb: verb}, long); got != strings.TrimRight(long, "\n") {
			t.Fatalf("%s should pass its output through whole, got %d bytes of %d",
				verb, len(got), len(long))
		}
	}
	blame := strings.Repeat("a1b2c3d (Someone 2026-01-01 1) x\n", MaxGitBlameLines+10)
	if got := shapeGitOutput(gitArgs{Verb: gitBlame}, blame); !strings.Contains(got, "start_line") {
		t.Fatalf("a long blame should point at its window, got the tail %q", tail(got))
	}
	status := strings.Repeat(" M file\n", MaxGitStatusLines+10)
	if got := shapeGitOutput(gitArgs{Verb: gitStatus}, status); !strings.Contains(got, "truncated at 300 lines") {
		t.Fatalf("a long status should be bounded, got the tail %q", tail(got))
	}
	short := "## main\n M internal/structural/git.go"
	if got := shapeGitOutput(gitArgs{Verb: gitStatus}, short); got != short {
		t.Fatalf("output under the bound should pass through, got %q", got)
	}
	if got := shapeGitOutput(gitArgs{Verb: gitLog}, ""); got != "No commits matched." {
		t.Fatalf("empty log should read as a result, got %q", got)
	}
	if got := shapeGitOutput(gitArgs{Verb: gitDiff}, ""); got != "No changes." {
		t.Fatalf("empty diff should read as a result, got %q", got)
	}
	if got := shapeGitOutput(gitArgs{Verb: gitShow}, ""); got != "(no output)" {
		t.Fatalf("empty show should read as a result, got %q", got)
	}
}

// The reduction pipeline is told which verbs bound themselves, and the answer
// has to be the same split shapeGitOutput makes: a verb bounded in both
// places is cut twice, and one bounded in neither reaches the model whole
// however large the commit was.
func TestGitCallBoundedMatchesTheVerbsWithABound(t *testing.T) {
	for _, verb := range []string{gitStatus, gitLog, gitBlame} {
		if !GitCallBounded(json.RawMessage(`{"verb":"` + verb + `"}`)) {
			t.Errorf("%s bounds its own output; the pipeline must leave it alone", verb)
		}
	}
	for _, verb := range []string{gitShow, gitDiff} {
		if GitCallBounded(json.RawMessage(`{"verb":"` + verb + `"}`)) {
			t.Errorf("%s has no bound of its own; the pipeline is it", verb)
		}
	}
	// Asked for names, show and diff are one line per path like status, so
	// they carry the same kind of bound and the pipeline leaves them alone.
	for _, verb := range []string{gitShow, gitDiff} {
		if !GitCallBounded(json.RawMessage(`{"verb":"` + verb + `","names":true}`)) {
			t.Errorf("%s with names bounds its own output; the pipeline must leave it alone", verb)
		}
	}
	if GitCallBounded(json.RawMessage(`not json`)) {
		t.Error("arguments that do not parse are not a bounded call")
	}
	if GitCallBounded(json.RawMessage(`{"verb":"bisect"}`)) {
		t.Error("a verb this tool does not have is not a bounded call")
	}
}

// names is its own reading, stated in the verb's own branch: the same flag
// in the common prefix would reach status, log and blame, which refuse it.
func TestBuildGitArgvNamesIsPerVerb(t *testing.T) {
	ts := newTestToolset(t, nil)
	cases := []struct {
		args string
		want []string
	}{
		{`{"verb":"diff","ref":"upstream/main...HEAD","names":true}`, []string{
			"--no-pager", "--no-optional-locks", "diff", "--no-color", "--no-ext-diff", "--no-textconv",
			"--ignore-submodules=all", "--unified=3", "--name-status", "-M", "upstream/main...HEAD", "--",
		}},
		{`{"verb":"show","ref":"HEAD","names":true}`, []string{
			"--no-pager", "--no-optional-locks", "show", "--no-color", "--no-ext-diff",
			"--no-textconv", "--no-show-signature", "--unified=3", "--date=short",
			"--name-status", "-M", "HEAD", "--",
		}},
	}
	for _, tc := range cases {
		if got := gitArgvFor(t, ts, tc.args); strings.Join(got, " ") != strings.Join(tc.want, " ") {
			t.Errorf("%s:\n got %v\nwant %v", tc.args, got, tc.want)
		}
	}
	// Nothing names it where it was not asked for, so it cannot have drifted
	// into the prefix every verb shares.
	for _, raw := range []string{`{"verb":"status"}`, `{"verb":"log"}`, `{"verb":"diff"}`, `{"verb":"show","ref":"HEAD"}`} {
		if argv := gitArgvFor(t, ts, raw); contains(argv, "--name-status") || contains(argv, "-M") {
			t.Errorf("%s: names was not asked for, got %v", raw, argv)
		}
	}
	for _, raw := range []string{`{"verb":"log","names":true}`, `{"verb":"status","names":true}`} {
		var a gitArgs
		if err := json.Unmarshal([]byte(raw), &a); err != nil {
			t.Fatal(err)
		}
		if _, err := buildGitArgv(a, nil); err == nil || !strings.Contains(err.Error(), "does not take names") {
			t.Errorf("%s: expected the field to be refused, got %v", raw, err)
		}
	}
	if _, err := buildGitArgv(gitArgs{Verb: gitDiff, Stat: true, Names: true}, nil); err == nil {
		t.Error("stat and names together should be refused rather than one silently winning")
	}
}

func TestShapeGitOutputBoundsANamesReading(t *testing.T) {
	long := strings.Repeat("M\tfile.go\n", MaxGitNameLines+10)
	got := shapeGitOutput(gitArgs{Verb: gitDiff, Names: true}, long)
	if !strings.Contains(got, "truncated at 300 lines; name paths") {
		t.Fatalf("a long names reading should be bounded, got the tail %q", tail(got))
	}
}

func tail(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	return lines[len(lines)-1]
}

func TestExecuteGitEndToEnd(t *testing.T) {
	if _, ok := lookPath("git"); !ok {
		t.Skip("git is not on PATH")
	}
	root := newGitRepo(t)
	ts := &Toolset{root: root, bins: map[string]string{GitToolName: "git"}, timeout: SpawnTimeout}

	out, err := ts.Execute(context.Background(), GitToolName, json.RawMessage(`{"verb":"log","limit":5}`))
	if err != nil {
		t.Fatalf("log: %v", err)
	}
	if lines := strings.Split(out, "\n"); len(lines) != 1 || !strings.Contains(lines[0], "first commit") {
		t.Fatalf("log should be one line per commit, got %q", out)
	}

	out, err = ts.Execute(context.Background(), GitToolName, json.RawMessage(`{"verb":"blame","paths":["main.go"]}`))
	if err != nil {
		t.Fatalf("blame: %v", err)
	}
	if !strings.Contains(out, "package main") {
		t.Fatalf("blame should attribute the file's lines, got %q", out)
	}

	out, err = ts.Execute(context.Background(), GitToolName, json.RawMessage(`{"verb":"status"}`))
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if !strings.HasPrefix(out, "## ") {
		t.Fatalf("status should lead with the branch line, got %q", out)
	}

	out, err = ts.Execute(context.Background(), GitToolName, json.RawMessage(`{"verb":"show","ref":"HEAD"}`))
	if err != nil {
		t.Fatalf("show: %v", err)
	}
	if !strings.Contains(out, "first commit") || !strings.Contains(out, "+package main") {
		t.Fatalf("show should carry the message and the patch, got %q", out)
	}

	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err = ts.Execute(context.Background(), GitToolName, json.RawMessage(`{"verb":"diff","paths":["main.go"]}`))
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	// The unified form is what the rest of the session already speaks, so a
	// patch from here reads like a patch from anywhere else.
	if !strings.Contains(out, "@@ ") || !strings.Contains(out, "+func main() {}") {
		t.Fatalf("diff should be a unified patch, got %q", out)
	}

	// A rename is one R row, on show over one commit and on diff over a range.
	gitIn(t, root, "mv", "main.go", "app.go")
	gitIn(t, root, "commit", "-q", "-m", "rename")
	for _, args := range []string{
		`{"verb":"show","ref":"HEAD","names":true}`,
		`{"verb":"diff","ref":"HEAD~1","to_ref":"HEAD","names":true}`,
	} {
		out, err = ts.Execute(context.Background(), GitToolName, json.RawMessage(args))
		if err != nil {
			t.Fatalf("%s: %v", args, err)
		}
		if !regexp.MustCompile(`(?m)^R\d*\tmain\.go\tapp\.go$`).MatchString(out) {
			t.Fatalf("%s: a rename should be one R row, got %q", args, out)
		}
		if regexp.MustCompile(`(?m)^[AD]\t`).MatchString(out) {
			t.Fatalf("%s: a rename should not read as a delete and an add, got %q", args, out)
		}
	}

	if _, err := ts.Execute(context.Background(), GitToolName, json.RawMessage(`{"verb":"push"}`)); err == nil {
		t.Fatal("a verb outside the set must not reach git")
	}
}

// A repository carries its own configuration, and core.fsmonitor names a
// program git runs. This is the test that the tool cannot be turned into one
// by the repository it is pointed at.
func TestExecuteGitDoesNotRunTheRepositorysHookProgram(t *testing.T) {
	if _, ok := lookPath("git"); !ok {
		t.Skip("git is not on PATH")
	}
	root := newGitRepo(t)
	ran := filepath.Join(t.TempDir(), "ran")
	hook := filepath.Join(t.TempDir(), "hook.sh")
	script := "#!/bin/sh\necho ran >> " + ran + "\nexit 1\n"
	if err := os.WriteFile(hook, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "-C", root, "config", "core.fsmonitor", hook)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("setting the hook: %v: %s", err, out)
	}

	ts := &Toolset{root: root, bins: map[string]string{GitToolName: "git"}, timeout: SpawnTimeout}
	// The three verbs git consults the monitor for.
	for _, args := range []string{
		`{"verb":"status"}`,
		`{"verb":"diff"}`,
		`{"verb":"blame","paths":["main.go"]}`,
	} {
		if _, err := ts.Execute(context.Background(), GitToolName, json.RawMessage(args)); err != nil {
			t.Fatalf("%s: %v", args, err)
		}
	}
	if _, err := os.Stat(ran); !os.IsNotExist(err) {
		data, _ := os.ReadFile(ran)
		t.Fatalf("the repository's hook program ran: %q", data)
	}

	// And the same status without the override does run it, so the assertion
	// above is about the defence rather than about git's mood.
	bare := exec.Command("git", "-C", root, "--no-pager", "--no-optional-locks",
		"status", "--porcelain=v1", "--branch", "--")
	bare.Env = withoutGitConfig(os.Environ())
	if err := bare.Run(); err != nil {
		t.Fatalf("the control run should still succeed: %v", err)
	}
	if _, err := os.Stat(ran); os.IsNotExist(err) {
		t.Fatal("the control run should have run the hook; the fixture proves nothing as it stands")
	}
}

// The definition is where the model learns how to read a large history
// without a pipeline: a stat before the patch, the patch narrowed by paths,
// and a limit instead of a pipe to head. It must not offer a flag the tool
// has no field for, since a model told of one tries to pass it.
func TestGitDefinitionTeachesStagedBoundedReads(t *testing.T) {
	var schema struct {
		Properties map[string]struct {
			Description string `json:"description"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(gitTool.Parameters, &schema); err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{"stat: true first", "narrowed with paths", "stat counts how much moved", "names: true says what moved", "upstream/main...HEAD", "set limit", "separate calls in the same round"} {
		if !strings.Contains(gitTool.Description, want) {
			t.Errorf("the description should say %q:\n%s", want, gitTool.Description)
		}
	}
	for field, want := range map[string]string{
		"stat":  "first on a broad comparison",
		"paths": "After a stat",
		"limit": "default 20, max 100",
		"ref":   "upstream/main...HEAD",
	} {
		if !strings.Contains(schema.Properties[field].Description, want) {
			t.Errorf("%s's description should say %q, got %q", field, want, schema.Properties[field].Description)
		}
	}

	all := gitTool.Description
	for _, p := range schema.Properties {
		all += "\n" + p.Description
	}
	for _, absent := range []string{"name-status", "--graph", "--decorate", "execute_command"} {
		if strings.Contains(all, absent) {
			t.Errorf("the definition names %q, which this tool cannot take or a session may not have", absent)
		}
	}
}

// The comparison a read-only session was refused as a chained and piped
// command is three plain calls here, and each one builds.
func TestGitRangeComparisonIsSeparateCalls(t *testing.T) {
	ts := newTestToolset(t, nil)
	cases := []struct {
		args string
		tail []string
	}{
		{`{"verb":"diff","ref":"upstream/main...HEAD","stat":true}`, []string{"--stat", "upstream/main...HEAD", "--"}},
		{`{"verb":"diff","ref":"upstream/main...HEAD","paths":["main.go"]}`, []string{"upstream/main...HEAD", "--", filepath.Join(ts.root, "main.go")}},
		{`{"verb":"log","ref":"upstream/main...HEAD","limit":50}`, []string{"--max-count=50", "upstream/main...HEAD", "--"}},
	}
	for _, tc := range cases {
		got := gitArgvFor(t, ts, tc.args)
		if !strings.HasSuffix(strings.Join(got, " "), strings.Join(tc.tail, " ")) {
			t.Errorf("%s: argv %v should end with %v", tc.args, got, tc.tail)
		}
	}
}

// reducedGit dispatches one git call through a reduction pipeline over a
// fresh store, the way a session's chain does, and returns what the model
// reads and the whole of what the store kept under the notice's id ("" when
// the result was not reduced).
func reducedGit(t *testing.T, ts *Toolset, raw string) (string, string) {
	t.Helper()
	store, err := evidence.OpenAt(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	red := evidence.NewReducer(store)
	red.ExemptWhen(GitToolName, GitCallBounded)
	out, err := red.WrapExecutor(ts.Execute)(context.Background(), GitToolName, json.RawMessage(raw))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`evidence (ev-[0-9a-f]+)`).FindStringSubmatch(out)
	if m == nil {
		return out, ""
	}
	kept, _, err := store.Read(m[1], 0, evidence.MaxStoredBytes)
	if err != nil {
		t.Fatal(err)
	}
	return out, string(kept)
}

// A diff past the tool's own cap reaches the store whole where the surface
// declared the pipeline, so the id the reduction notice names holds the
// patch's tail; without the declaration the spawn cuts it first and the
// store keeps the cut. The script stands in for git: a 300 KB patch whose
// last line is the only one that says END.
func TestReducedGitDiffReachesTheStoreWhole(t *testing.T) {
	script := writeScript(t, `yes '+	line of a large patch' | head -c 300000
printf '+	END OF PATCH\n'`)

	cut := newTestToolset(t, map[string]string{GitToolName: script})
	if _, kept := reducedGit(t, cut, `{"verb":"diff"}`); kept == "" || strings.Contains(kept, "END OF PATCH") {
		t.Fatalf("with no pipeline declared the spawn should cut the patch before the store, kept %d bytes", len(kept))
	}

	whole := newTestToolset(t, map[string]string{GitToolName: script})
	whole.ReducedBy(evidence.MaxStoredBytes)
	out, kept := reducedGit(t, whole, `{"verb":"diff"}`)
	if !strings.HasPrefix(out, "[output reduced:") {
		t.Fatalf("a patch this size should still be reduced for the model, got %d bytes", len(out))
	}
	if !strings.HasSuffix(kept, "+\tEND OF PATCH") || strings.Contains(kept, "output truncated") {
		t.Fatalf("the store should keep the whole patch, kept %d bytes ending %q", len(kept), kept[max(0, len(kept)-40):])
	}

	// A child's toolset is the session's rooted elsewhere, and the pipeline
	// behind it is the session's, so the declaration travels with it.
	if child := whole.Rooted(whole.root); child.reducedCap != evidence.MaxStoredBytes {
		t.Fatalf("a rooted toolset should keep the reduced cap, got %d", child.reducedCap)
	}
}

// The verbs that bound themselves keep the tool's own cap with a pipeline
// declared: their size is their arguments', and the reducer passes them by.
// Three 100 KB lines, so the line bound leaves the byte cap's notice standing.
func TestSelfBoundedGitCallsKeepTheSpawnCap(t *testing.T) {
	script := writeScript(t, `for i in 1 2 3; do head -c 100000 /dev/zero | tr '\0' x; printf '\n'; done`)
	ts := newTestToolset(t, map[string]string{GitToolName: script})
	ts.ReducedBy(evidence.MaxStoredBytes)
	for _, raw := range []string{`{"verb":"status"}`, `{"verb":"diff","names":true}`} {
		out, kept := reducedGit(t, ts, raw)
		if kept != "" || !strings.Contains(out, fmt.Sprintf("output truncated at %d bytes", MaxOutputBytes)) {
			t.Errorf("%s should be cut at the tool's own cap and not reduced, got %d bytes, stored %d", raw, len(out), len(kept))
		}
	}
}

func withoutGitConfig(env []string) []string {
	kept := env[:0]
	for _, pair := range env {
		if !strings.HasPrefix(pair, "GIT_CONFIG_") {
			kept = append(kept, pair)
		}
	}
	return kept
}

// gitIn runs one git command in a test repository, as the author newGitRepo
// commits as.
func gitIn(t *testing.T, root string, argv ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", root}, argv...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", argv, err, out)
	}
}

// newGitRepo builds a one-commit repository and returns its resolved root.
func newGitRepo(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(),
		"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	for _, argv := range [][]string{
		{"init", "-q", "-b", "main"},
		{"add", "main.go"},
		{"commit", "-q", "-m", "first commit"},
	} {
		cmd := exec.Command("git", append([]string{"-C", root}, argv...)...)
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("git %v failed (%v): %s", argv, err, out)
		}
	}
	return root
}

// The read verbs auto-run in every mode, so a submodule a contained command
// made and staged, with a store it wrote, must not be asked whether it is
// dirty: that runs the store's clean filter, as the person.
func TestExecuteGitRunsNothingFromAPlantedSubmodule(t *testing.T) {
	p := hostgittest.PlantedSubmodule(t)
	p.Control(t, "status", "--porcelain=v1")
	ts := &Toolset{root: p.Root, bins: map[string]string{GitToolName: "git"}, timeout: SpawnTimeout}
	for _, args := range []string{`{"verb":"status"}`, `{"verb":"diff"}`, `{"verb":"diff","ref":"HEAD"}`} {
		p.Stir(t)
		if _, err := ts.Execute(context.Background(), GitToolName, json.RawMessage(args)); err != nil {
			t.Fatalf("%s: %v", args, err)
		}
		if p.Ran() {
			t.Fatalf("%s ran the planted submodule's filter", args)
		}
	}
}
