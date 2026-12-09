package quality

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rfizzle/llm/toolvalue"
	_ "github.com/rfizzle/shhh/internal/hostgit/hostgittest"
	"github.com/rfizzle/shhh/internal/tools"
)

func writeConfig(t *testing.T, ws, content string) {
	t.Helper()
	dir := filepath.Join(ws, ".shhh")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "quality.json"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// shSuite is a one-suite config whose single check runs `sh -c script`.
func shSuite(script string) string {
	b, _ := json.Marshal(script)
	return fmt.Sprintf(`{"suites": {"default": {"checks": [{"name": "check", "exe": "sh", "args": ["-c", %s]}]}}}`, b)
}

func gitFixture(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	ws := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", ws}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
			"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@test",
			"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@test")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	if err := os.WriteFile(filepath.Join(ws, "a.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", ".")
	git("commit", "-q", "-m", "init")
	return ws
}

func mustRun(t *testing.T, r *Runner, suite string) *Result {
	t.Helper()
	res, err := r.Run(context.Background(), suite)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestLoadConfig(t *testing.T) {
	ws := t.TempDir()
	if _, err := LoadConfig(ws); !os.IsNotExist(err) {
		t.Fatalf("missing config should surface IsNotExist, got %v", err)
	}

	writeConfig(t, ws, `not json`)
	if _, err := LoadConfig(ws); err == nil || os.IsNotExist(err) {
		t.Fatalf("invalid JSON should error, got %v", err)
	}

	writeConfig(t, ws, `{"suites": {}}`)
	if _, err := LoadConfig(ws); err == nil || !strings.Contains(err.Error(), "no suites") {
		t.Fatalf("empty suites should be rejected, got %v", err)
	}

	writeConfig(t, ws, `{"suites": {"default": {"checks": []}}}`)
	if _, err := LoadConfig(ws); err == nil || !strings.Contains(err.Error(), "no checks") {
		t.Fatalf("empty checks should be rejected, got %v", err)
	}

	writeConfig(t, ws, `{"suites": {"default": {"checks": [{"name": "x"}]}}}`)
	if _, err := LoadConfig(ws); err == nil || !strings.Contains(err.Error(), "no exe") {
		t.Fatalf("missing exe should be rejected, got %v", err)
	}

	writeConfig(t, ws, `{"typo_field": 1, "suites": {"default": {"checks": [{"name": "x", "exe": "true"}]}}}`)
	if _, err := LoadConfig(ws); err == nil {
		t.Fatal("unknown fields should be rejected — the config is trusted and typos must not silently weaken it")
	}

	writeConfig(t, ws, `{"max_parallel": 9, "suites": {"b": {"checks": [{"name": "x", "exe": "true"}]}, "a": {"checks": [{"name": "y", "exe": "true"}]}}}`)
	cfg, err := LoadConfig(ws)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.SuiteNames(); strings.Join(got, ",") != "a,b" {
		t.Fatalf("SuiteNames = %v", got)
	}
	if cfg.effectiveParallel() != MaxParallelChecks {
		t.Fatalf("effectiveParallel = %d, want clamp to %d", cfg.effectiveParallel(), MaxParallelChecks)
	}
	if (Config{}).effectiveParallel() != 1 {
		t.Fatal("default parallelism must be 1")
	}
}

func TestRun_NoConfigBlocked(t *testing.T) {
	r := &Runner{Workspace: t.TempDir()}
	res := mustRun(t, r, "")
	if res.Verdict != VerdictBlocked || !strings.Contains(res.Reason, ConfigRelPath) {
		t.Fatalf("verdict = %s, reason = %q", res.Verdict, res.Reason)
	}
	// The refusal keeps its leading words for the callers that read them,
	// and names the skill that carries the file's shape.
	if want := "no quality config: define named suites in .shhh/quality.json — the shhh-quality-gate skill has the shape and a starter"; res.Reason != want {
		t.Fatalf("reason = %q, want %q", res.Reason, want)
	}
	if !strings.Contains(res.Format(res.Fingerprint), "Blocked is never a pass") {
		t.Fatal("blocked result must say it is not a pass")
	}
	// It is separated from every other block because it says nothing about
	// the work: a caller that answers a failing gate by asking a model to fix
	// what it found would spend the rounds it has on a file only a person
	// writes.
	if !res.Unconfigured {
		t.Fatal("a workspace with no config must be told apart from a gate that found something")
	}
}

func TestRun_UnknownSuiteBlocked(t *testing.T) {
	ws := t.TempDir()
	writeConfig(t, ws, shSuite("exit 0"))
	r := &Runner{Workspace: ws}
	res := mustRun(t, r, "nope")
	if res.Verdict != VerdictBlocked || !strings.Contains(res.Reason, `unknown suite "nope"`) || !strings.Contains(res.Reason, "default") {
		t.Fatalf("verdict = %s, reason = %q", res.Verdict, res.Reason)
	}
	// A config that is present and wrong about a suite is about this
	// workspace's own words, which is not the same absence.
	if res.Unconfigured {
		t.Fatal("a config that exists must not be reported as none")
	}
}

func TestRun_MissingExecutableBlocked(t *testing.T) {
	ws := t.TempDir()
	writeConfig(t, ws, `{"suites": {"default": {"checks": [
		{"name": "gone", "exe": "definitely-not-a-real-binary-shhh"},
		{"name": "mark", "exe": "sh", "args": ["-c", "touch ran.txt"]}
	]}}}`)
	r := &Runner{Workspace: ws}
	res := mustRun(t, r, "default")
	if res.Verdict != VerdictBlocked || !strings.Contains(res.Reason, "not found on PATH") {
		t.Fatalf("verdict = %s, reason = %q", res.Verdict, res.Reason)
	}
	if _, err := os.Stat(filepath.Join(ws, "ran.txt")); err == nil {
		t.Fatal("a blocked run must not execute any check")
	}
}

func TestRun_PassAndFail(t *testing.T) {
	ws := t.TempDir()
	writeConfig(t, ws, `{"suites": {
		"good": {"checks": [{"name": "ok", "exe": "sh", "args": ["-c", "echo fine"]}]},
		"bad": {"checks": [
			{"name": "ok", "exe": "sh", "args": ["-c", "echo fine"]},
			{"name": "boom", "exe": "sh", "args": ["-c", "echo kaboom >&2; exit 3"]}
		]}
	}}`)
	r := &Runner{Workspace: ws}

	res := mustRun(t, r, "good")
	if res.Verdict != VerdictPass {
		t.Fatalf("good suite verdict = %s: %s", res.Verdict, res.Format(res.Fingerprint))
	}

	res = mustRun(t, r, "bad")
	if res.Verdict != VerdictFail {
		t.Fatalf("bad suite verdict = %s", res.Verdict)
	}
	if res.Checks[1].ExitCode != 3 || !strings.Contains(res.Checks[1].Output, "kaboom") {
		t.Fatalf("failing check = %+v", res.Checks[1])
	}
	out := res.Format(res.Fingerprint)
	if !strings.Contains(out, "FAIL — 1/2 checks passed") {
		t.Fatalf("summary missing: %s", out)
	}
	if !strings.Contains(out, "✓ ok") || !strings.Contains(out, "✗ boom") || !strings.Contains(out, "exit 3") {
		t.Fatalf("check lines missing: %s", out)
	}
	if !strings.Contains(out, "    kaboom") {
		t.Fatalf("failing output excerpt missing: %s", out)
	}
}

func TestRun_TimeoutFails(t *testing.T) {
	ws := t.TempDir()
	writeConfig(t, ws, `{"suites": {"default": {"timeout_seconds": 1, "checks": [
		{"name": "slow", "exe": "sh", "args": ["-c", "sleep 30"]}
	]}}}`)
	r := &Runner{Workspace: ws}
	res := mustRun(t, r, "default")
	if res.Verdict != VerdictFail || !res.Checks[0].TimedOut {
		t.Fatalf("verdict = %s, check = %+v", res.Verdict, res.Checks[0])
	}
	if !strings.Contains(res.Format(res.Fingerprint), "timed out") {
		t.Fatal("timeout must be reported")
	}
}

func TestRun_CancelledNeverPass(t *testing.T) {
	ws := t.TempDir()
	writeConfig(t, ws, shSuite("echo fine"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := &Runner{Workspace: ws}
	res, err := r.Run(ctx, "default")
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != VerdictCancelled {
		t.Fatalf("verdict = %s", res.Verdict)
	}
	if !strings.Contains(res.Format(res.Fingerprint), "Cancelled is never a pass") {
		t.Fatal("cancelled result must say it is not a pass")
	}
}

func TestRun_WrapFailureBlocksInsteadOfRunningBare(t *testing.T) {
	ws := t.TempDir()
	writeConfig(t, ws, shSuite("touch ran.txt"))
	r := &Runner{
		Workspace: ws,
		Wrap:      func([]string, bool) ([]string, error) { return nil, fmt.Errorf("wrap unsupported: gone") },
	}
	res := mustRun(t, r, "default")
	if res.Verdict != VerdictBlocked || !strings.Contains(res.Reason, "wrap unsupported") {
		t.Fatalf("verdict = %s, reason = %q", res.Verdict, res.Reason)
	}
	if _, err := os.Stat(filepath.Join(ws, "ran.txt")); err == nil {
		t.Fatal("a wrap failure must never run the check bare")
	}
}

func TestRun_WrapReceivesAllowWrite(t *testing.T) {
	ws := t.TempDir()
	writeConfig(t, ws, `{"suites": {"default": {"allow_write": true, "checks": [
		{"name": "ok", "exe": "sh", "args": ["-c", "true"]}
	]}}}`)
	var gotAllow bool
	r := &Runner{
		Workspace: ws,
		Mechanism: "bwrap",
		Wrap: func(argv []string, allowWrite bool) ([]string, error) {
			gotAllow = allowWrite
			return argv, nil
		},
	}
	res := mustRun(t, r, "default")
	if !gotAllow {
		t.Fatal("allow_write suites must request a writable workspace")
	}
	if !strings.Contains(res.Contained, "workspace writable") {
		t.Fatalf("Contained = %q", res.Contained)
	}
}

func TestRun_ContainmentReportedHonestly(t *testing.T) {
	ws := t.TempDir()
	writeConfig(t, ws, shSuite("true"))
	res := mustRun(t, &Runner{Workspace: ws}, "default")
	if !strings.Contains(res.Contained, "unconfined") {
		t.Fatalf("bare runs must report unconfined, got %q", res.Contained)
	}
	r := &Runner{Workspace: ws, Mechanism: "bwrap", Wrap: func(argv []string, _ bool) ([]string, error) { return argv, nil }}
	res = mustRun(t, r, "default")
	if !strings.Contains(res.Contained, "bwrap, read-only workspace") {
		t.Fatalf("Contained = %q", res.Contained)
	}
}

func TestRun_RequiredContainmentFailsClosed(t *testing.T) {
	ws := t.TempDir()
	writeConfig(t, ws, `{"suites": {"default": {"require_containment": true, "checks": [{"name": "check", "exe": "sh", "args": ["-c", "touch ran"]}]}}}`)

	res := mustRun(t, &Runner{Workspace: ws}, "default")
	if res.Verdict != VerdictBlocked || !strings.Contains(res.Reason, "requires containment") {
		t.Fatalf("verdict = %s, reason = %q", res.Verdict, res.Reason)
	}
	if _, err := os.Stat(filepath.Join(ws, "ran")); !os.IsNotExist(err) {
		t.Fatalf("a required-contained check must not run bare: %v", err)
	}

	res = mustRun(t, &Runner{Workspace: ws, Mechanism: "fixture", Wrap: func(argv []string, _ bool) ([]string, error) {
		return argv, nil
	}}, "default")
	if res.Verdict != VerdictPass {
		t.Fatalf("contained verdict = %s: %s", res.Verdict, res.Format(res.Fingerprint))
	}
}

func TestRun_EvidenceStoredAndCited(t *testing.T) {
	ws := t.TempDir()
	writeConfig(t, ws, shSuite("echo kept-output; exit 1"))
	var storedTool, storedContent string
	r := &Runner{
		Workspace: ws,
		Evidence: func(tool string, content []byte) (string, error) {
			storedTool, storedContent = tool, string(content)
			return "ev-0011223344556677", nil
		},
	}
	res := mustRun(t, r, "default")
	if storedTool != "quality_gate:default:check" || !strings.Contains(storedContent, "kept-output") {
		t.Fatalf("evidence stored = %q %q", storedTool, storedContent)
	}
	if res.Checks[0].EvidenceID != "ev-0011223344556677" {
		t.Fatalf("check evidence id = %q", res.Checks[0].EvidenceID)
	}
	if !strings.Contains(res.Format(res.Fingerprint), "evidence ev-0011223344556677") {
		t.Fatal("formatted result must cite the evidence id")
	}
}

// A check runs with shhh's own environment — that is how it finds its
// toolchain — so a linter that echoes its configuration prints the session's
// secrets with it, and the gate hands that straight to the evidence hook
// without a tool result going past the executor chain on the way.
func TestRun_ScrubRunsBeforeTheEvidenceHookAndTheExcerpt(t *testing.T) {
	// The value reaches the check the way a real one does: it is in the
	// environment the run inherits, never in the argv the trusted config
	// wrote.
	t.Setenv("GATE_FIXTURE_PW", "hunter2")
	ws := t.TempDir()
	writeConfig(t, ws, shSuite(`i=0; while [ $i -lt 2000 ]; do echo "line $i says $GATE_FIXTURE_PW"; i=$((i+1)); done; exit 1`))
	var stored string
	r := &Runner{
		Workspace: ws,
		Evidence: func(_ string, content []byte) (string, error) {
			stored = string(content)
			return "ev-0011223344556677", nil
		},
	}
	r.SetScrub(func(s string) string { return strings.ReplaceAll(s, "hunter2", "[secret:PW]") })

	res := mustRun(t, r, "default")
	if strings.Contains(stored, "hunter2") || !strings.Contains(stored, "[secret:PW]") {
		t.Fatalf("the stored capture must have passed the scrub: %.80q", stored)
	}
	out := res.Checks[0].Output
	if strings.Contains(out, "hunter2") || !strings.Contains(out, "[secret:PW]") {
		t.Fatalf("the inline excerpt must have passed the scrub: %.80q", out)
	}
	// The excerpt is a cut of the same text the store kept, so a reader
	// cannot tell the two apart and page the store expecting the value.
	if len(out) >= len(stored) {
		t.Fatal("the output must be long enough that the excerpt is a cut of it")
	}
	head, tail, cut := strings.Cut(out, "\n… (")
	if !cut || !strings.HasPrefix(stored, head) {
		t.Fatalf("excerpt %.40q is not the head of the stored capture", out)
	}
	if _, tail, _ = strings.Cut(tail, ") …\n"); !strings.HasSuffix(stored, tail) {
		t.Fatalf("excerpt %.40q is not the tail of the stored capture", out)
	}
	if status := r.Status(); strings.Contains(status, "hunter2") {
		t.Fatal("/gate result must not print the value")
	}
}

func TestRun_NoScrubStoresWhatTheCheckPrinted(t *testing.T) {
	t.Setenv("GATE_FIXTURE_PW", "hunter2")
	ws := t.TempDir()
	writeConfig(t, ws, shSuite(`echo "line says $GATE_FIXTURE_PW"; exit 1`))
	var stored string
	r := &Runner{
		Workspace: ws,
		Evidence: func(_ string, content []byte) (string, error) {
			stored = string(content)
			return "ev-0011223344556677", nil
		},
	}
	res := mustRun(t, r, "default")
	if stored != "line says hunter2\n" {
		t.Fatalf("a session with no vault stores what the check printed, got %q", stored)
	}
	if !strings.Contains(res.Checks[0].Output, "hunter2") {
		t.Fatal("and shows it inline as before")
	}
}

// A workspace that would not resolve leaves the session holding no runner
// at all, so the setter is nil-safe like the reducer's: a caller that hands
// the scrub over without asking first must not panic.
func TestSetScrub_NilRunnerIsSafe(t *testing.T) {
	var r *Runner
	r.SetScrub(strings.ToUpper)
}

func TestRun_InlineOutputBounded(t *testing.T) {
	ws := t.TempDir()
	writeConfig(t, ws, shSuite(`i=0; while [ $i -lt 2000 ]; do echo "line $i is filler"; i=$((i+1)); done; exit 1`))
	r := &Runner{Workspace: ws}
	res := mustRun(t, r, "default")
	if len(res.Checks[0].Output) > MaxInlineBytes {
		t.Fatalf("inline excerpt = %d bytes, cap %d", len(res.Checks[0].Output), MaxInlineBytes)
	}
	if !strings.Contains(res.Checks[0].Output, "line 1999") {
		t.Fatal("excerpt must keep the tail, where failures land")
	}
	if !strings.Contains(res.Checks[0].Output, "line 0 is filler") {
		t.Fatal("and the head, where the first failure is")
	}
}

func TestRun_SingleFlight(t *testing.T) {
	ws := t.TempDir()
	writeConfig(t, ws, shSuite("true"))
	r := &Runner{Workspace: ws}
	if err := r.begin("default"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Run(context.Background(), "default"); err == nil || !strings.Contains(err.Error(), "already in progress") {
		t.Fatalf("concurrent run should be refused, got %v", err)
	}
	if got := r.Start("default"); !strings.Contains(got, "already in progress") {
		t.Fatalf("Start during a run = %q", got)
	}
	if got := r.Status(); !strings.Contains(got, "in progress") {
		t.Fatalf("Status during a run = %q", got)
	}
	r.finish(&Result{Suite: "default", Verdict: VerdictPass})
}

func TestStatus_NoRunsYet(t *testing.T) {
	r := &Runner{Workspace: t.TempDir()}
	if got := r.Status(); !strings.Contains(got, "No gate runs") || !strings.Contains(got, ConfigRelPath) {
		t.Fatalf("Status = %q", got)
	}
}

func TestStart_BackgroundRunLandsInStatus(t *testing.T) {
	ws := t.TempDir()
	writeConfig(t, ws, shSuite("echo done"))
	r := &Runner{Workspace: ws}
	if got := r.Start(""); !strings.Contains(got, `suite "default"`) {
		t.Fatalf("Start = %q", got)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		got := r.Status()
		if strings.Contains(got, "PASS") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("background run never finished: %q", got)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestFingerprint_NonRepoUnverified(t *testing.T) {
	fp := TakeFingerprint(t.TempDir())
	if fp.Repo {
		t.Fatal("a plain directory must not fingerprint as a repo")
	}
	if !strings.Contains(fp.Describe(), "not a git repository") {
		t.Fatalf("Describe = %q", fp.Describe())
	}
}

func TestFingerprint_TracksHeadAndDirt(t *testing.T) {
	ws := gitFixture(t)
	clean := TakeFingerprint(ws)
	if !clean.Repo || clean.Head == "" || clean.DirtyPaths != 0 {
		t.Fatalf("clean fingerprint = %+v", clean)
	}
	if err := os.WriteFile(filepath.Join(ws, "b.txt"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dirty := TakeFingerprint(ws)
	if dirty == clean || dirty.DirtyPaths != 1 {
		t.Fatalf("dirty fingerprint = %+v", dirty)
	}
	if !strings.Contains(dirty.Describe(), "dirty tree (1") {
		t.Fatalf("Describe = %q", dirty.Describe())
	}
}

func TestResult_StaleOverChangedTree(t *testing.T) {
	ws := gitFixture(t)
	writeConfig(t, ws, shSuite("true"))
	r := &Runner{Workspace: ws}
	res := mustRun(t, r, "default")
	if res.Verdict != VerdictPass {
		t.Fatalf("verdict = %s", res.Verdict)
	}
	if strings.Contains(res.Format(res.Fingerprint), "STALE") {
		t.Fatal("an untouched tree must not report stale")
	}
	if err := os.WriteFile(filepath.Join(ws, "changed.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := r.Status()
	if !strings.Contains(out, "PASS") || !strings.Contains(out, "STALE") {
		t.Fatalf("a pass over a changed tree must report stale, got: %s", out)
	}
}

func TestResult_TreeChangedDuringRunIsStale(t *testing.T) {
	ws := gitFixture(t)
	writeConfig(t, ws, shSuite("echo mid-run >> a.txt"))
	r := &Runner{Workspace: ws}
	res := mustRun(t, r, "default")
	if !res.ChangedDuringRun {
		t.Fatal("a check that mutates the tree must mark the result changed-during-run")
	}
	if !strings.Contains(res.Format(res.Fingerprint), "STALE") {
		t.Fatal("changed-during-run must render stale")
	}
}

func TestFingerprint_ContentOfAnAlreadyDirtyPath(t *testing.T) {
	ws := gitFixture(t)
	a := filepath.Join(ws, "a.txt")
	if err := os.WriteFile(a, []byte("first edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dirty := TakeFingerprint(ws)
	if dirty.DirtyPaths != 1 || dirty.Unhashed {
		t.Fatalf("one edited file = %+v", dirty)
	}
	if again := TakeFingerprint(ws); again != dirty {
		t.Fatalf("an untouched tree must fingerprint the same: %+v vs %+v", again, dirty)
	}
	if err := os.WriteFile(a, []byte("second edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	edited := TakeFingerprint(ws)
	if edited == dirty {
		t.Fatal("editing a path that was already dirty must change the fingerprint")
	}
	if edited.DirtyPaths != 1 {
		t.Fatalf("the path set did not move, only its content = %+v", edited)
	}
}

func TestFingerprint_DeletedPathIsAbsentNotAnError(t *testing.T) {
	ws := gitFixture(t)
	clean := TakeFingerprint(ws)
	if err := os.Remove(filepath.Join(ws, "a.txt")); err != nil {
		t.Fatal(err)
	}
	deleted := TakeFingerprint(ws)
	if !deleted.Repo || deleted.Unhashed {
		t.Fatalf("a deleted path is a state, not a failure to hash: %+v", deleted)
	}
	if deleted.DirtyPaths != 1 || deleted == clean {
		t.Fatalf("deleted fingerprint = %+v", deleted)
	}
}

func TestFingerprint_WorkspaceBelowTheRepoRoot(t *testing.T) {
	ws := gitFixture(t)
	sub := filepath.Join(ws, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	a := filepath.Join(ws, "a.txt")
	if err := os.WriteFile(a, []byte("first edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Porcelain reports "a.txt" from the repository root even when git is
	// run inside sub, so a fingerprint taken here must still find the file.
	dirty := TakeFingerprint(sub)
	if !dirty.Repo || dirty.Unhashed {
		t.Fatalf("fingerprint from a subdirectory = %+v", dirty)
	}
	if err := os.WriteFile(a, []byte("second edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if TakeFingerprint(sub) == dirty {
		t.Fatal("a session rooted below the repo root must still see content change")
	}
}

func TestFingerprint_SymlinkTargetIsItsContent(t *testing.T) {
	ws := gitFixture(t)
	link := filepath.Join(ws, "link")
	if err := os.Symlink("a.txt", link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	before := TakeFingerprint(ws)
	if before.DirtyPaths != 1 || before.Unhashed {
		t.Fatalf("an untracked symlink = %+v", before)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("elsewhere.txt", link); err != nil {
		t.Fatal(err)
	}
	// git stores the target text as the link's content, so a relink is a
	// content change even though the path list did not move.
	if after := TakeFingerprint(ws); after == before {
		t.Fatal("retargeting a symlink must change the fingerprint")
	}
}

func TestFingerprint_UnhashedPastTheByteBound(t *testing.T) {
	ws := gitFixture(t)
	// Sparse files: the bound is checked against the reported size before
	// anything is read, so this costs no disk and still crosses it.
	for i := 0; i < 4; i++ {
		name := filepath.Join(ws, fmt.Sprintf("big%d.bin", i))
		f, err := os.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Truncate(maxHashedBytes/3 + 1); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	fp := TakeFingerprint(ws)
	if fp.DirtyPaths != 4 {
		t.Fatalf("four dirty paths expected, got %+v", fp)
	}
	if !fp.Unhashed {
		t.Fatal("more content than the byte bound must go unhashed")
	}
	if !strings.Contains(fp.Describe(), "unhashed") {
		t.Fatalf("Describe = %q", fp.Describe())
	}
}

func TestResult_StaleAfterEditingAnAlreadyDirtyFile(t *testing.T) {
	ws := gitFixture(t)
	writeConfig(t, ws, shSuite("true"))
	a := filepath.Join(ws, "a.txt")
	if err := os.WriteFile(a, []byte("what the gate saw\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := &Runner{Workspace: ws}
	res := mustRun(t, r, "default")
	if res.Verdict != VerdictPass {
		t.Fatalf("verdict = %s", res.Verdict)
	}
	if strings.Contains(r.Status(), "STALE") {
		t.Fatalf("no edit since the run must read current, got: %s", r.Status())
	}
	if err := os.WriteFile(a, []byte("what the gate never saw\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := r.Status()
	if !strings.Contains(out, "PASS") || !strings.Contains(out, "STALE") {
		t.Fatalf("editing an already-dirty file must report stale, got: %s", out)
	}
}

func TestResult_UnhashablyLargeTreeIsStaleWithTheReason(t *testing.T) {
	ws := gitFixture(t)
	writeConfig(t, ws, shSuite("true"))
	for i := 0; i < 1000; i++ {
		name := filepath.Join(ws, fmt.Sprintf("f%04d.txt", i))
		if err := os.WriteFile(name, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r := &Runner{Workspace: ws}
	res := mustRun(t, r, "default")
	if !res.Fingerprint.Unhashed {
		t.Fatalf("a thousand dirty paths must go past the bound: %+v", res.Fingerprint)
	}
	if !strings.Contains(res.Fingerprint.Describe(), "unhashed") {
		t.Fatalf("Describe = %q", res.Fingerprint.Describe())
	}
	out := res.Format(res.Fingerprint)
	if !strings.Contains(out, "PASS") || !strings.Contains(out, "STALE") {
		t.Fatalf("an unhashed tree must report stale even against itself, got: %s", out)
	}
	if !strings.Contains(out, "too many changed paths to hash their content") {
		t.Fatalf("the stale line must say why it could not vouch, got: %s", out)
	}
}

func TestTool_RunAndResult(t *testing.T) {
	ws := t.TempDir()
	writeConfig(t, ws, shSuite("echo fine"))
	r := &Runner{Workspace: ws}

	out, err := r.ExecuteTool(json.RawMessage(`{"action": "run"}`))
	if err != nil || !strings.Contains(out, "PASS") {
		t.Fatalf("run = %q, %v", out, err)
	}
	out, err = r.ExecuteTool(json.RawMessage(`{"action": "result"}`))
	if err != nil || !strings.Contains(out, "PASS") {
		t.Fatalf("result = %q, %v", out, err)
	}
	if _, err := r.ExecuteTool(json.RawMessage(`{"action": "install"}`)); err == nil {
		t.Fatal("unknown actions must error")
	}
	if _, err := r.ExecuteTool(json.RawMessage(`nope`)); err == nil {
		t.Fatal("invalid arguments must error")
	}
}

func TestTool_WrapExecutorDispatch(t *testing.T) {
	ws := t.TempDir()
	writeConfig(t, ws, shSuite("true"))
	r := &Runner{Workspace: ws}
	executor := r.WrapExecutor(func(_ context.Context, name string, _ json.RawMessage) (string, error) { return "next:" + name, nil })
	out, err := executor(context.Background(), ToolName, json.RawMessage(`{"action": "result"}`))
	if err != nil || !strings.Contains(out, "No gate runs") {
		t.Fatalf("gate dispatch = %q, %v", out, err)
	}
	out, err = executor(context.Background(), "read_file", nil)
	if err != nil || out != "next:read_file" {
		t.Fatalf("passthrough = %q, %v", out, err)
	}
}

func TestBoundedWriter(t *testing.T) {
	w := &boundedWriter{limit: 100}
	if _, err := w.Write([]byte("short")); err != nil {
		t.Fatal(err)
	}
	if w.String() != "short" {
		t.Fatalf("small writes must pass through, got %q", w.String())
	}

	w = &boundedWriter{limit: 100}
	for i := 0; i < 100; i++ {
		if _, err := fmt.Fprintf(w, "chunk-%03d\n", i); err != nil {
			t.Fatal(err)
		}
	}
	out := w.String()
	if len(out) > 200 {
		t.Fatalf("bounded output = %d bytes", len(out))
	}
	if !strings.Contains(out, "chunk-000") || !strings.Contains(out, "chunk-099") || !strings.Contains(out, "bytes from the middle omitted") {
		t.Fatalf("head/tail/elision missing: %q", out)
	}
}

// TestExcerpt is the promise a remediation turn rests on: what it is handed
// holds both ends of the output, not the tail alone, and says how much fell
// out between them.
func TestExcerpt(t *testing.T) {
	if got := Excerpt("small", 100); got != "small" {
		t.Fatalf("Excerpt small = %q", got)
	}
	long := "first failure\n" + strings.Repeat("aaaa\n", 500) + "FAIL 3 tests"
	got := Excerpt(long, 200)
	if len(got) > 260 {
		t.Fatalf("Excerpt = %d bytes: %q", len(got), got)
	}
	if !strings.HasPrefix(got, "first failure\n") {
		t.Fatalf("the head is missing: %q", got)
	}
	if !strings.HasSuffix(got, "FAIL 3 tests") {
		t.Fatalf("the tail is missing: %q", got)
	}
	// The cut is stated in the sentence a command's output is cut with, and
	// counts what the two ends do not hold.
	head, tail, ok := strings.Cut(got, "\n… (")
	if !ok {
		t.Fatalf("the cut is not stated: %q", got)
	}
	notice, tail, _ := strings.Cut("… ("+tail, "\n")
	if want := tools.OmissionNotice(int64(len(long)-len(head)-len(tail)), ""); notice != want {
		t.Fatalf("the cut reads %q, want %q", notice, want)
	}
	// A cut that lands mid-line keeps whole lines on both sides of it.
	for _, line := range strings.Split(got, "\n") {
		if line != "" && !strings.HasPrefix(line, "…") && line != "first failure" &&
			line != "aaaa" && line != "FAIL 3 tests" {
			t.Fatalf("partial line %q in %q", line, got)
		}
	}
}

// The summary a real run holds, and the value it travels as: the fixtures
// here are real runs rather than hand-typed results.
func TestSummary_OfARealRunSurvivesItsValue(t *testing.T) {
	ws := t.TempDir()
	writeConfig(t, ws, `{"suites": {
		"good": {"checks": [{"name": "ok", "exe": "sh", "args": ["-c", "echo fine"]}]},
		"bad": {"checks": [
			{"name": "ok", "exe": "sh", "args": ["-c", "echo fine"]},
			{"name": "boom", "exe": "sh", "args": ["-c", "exit 3"]}
		]}
	}}`)
	r := &Runner{Workspace: ws}

	res := mustRun(t, r, "good")
	s, ok := SummaryOf(res.Summary(res.Fingerprint).Value())
	if !ok {
		t.Fatal("a pass should summarize")
	}
	if s.Suite != "good" || s.Verdict != VerdictPass || !s.OK() {
		t.Fatalf("pass summary = %+v", s)
	}
	if s.Passed != 1 || s.Total != 1 || s.Duration == "" {
		t.Fatalf("the tally and duration should survive the value: %+v", s)
	}

	res = mustRun(t, r, "bad")
	if s, _ = SummaryOf(res.Summary(res.Fingerprint).Value()); s.Verdict != VerdictFail || s.Passed != 1 || s.Total != 2 || s.OK() {
		t.Fatalf("fail summary = %+v", s)
	}
}

func TestSummary_AStalePassIsNotAPass(t *testing.T) {
	res := &Result{
		Suite: "default", Verdict: VerdictPass, ChangedDuringRun: true,
		Checks: []CheckResult{{Name: "ok"}},
	}
	s, ok := SummaryOf(res.Summary(res.Fingerprint).Value())
	if !ok || !s.Stale {
		t.Fatalf("a verdict the run disowned is stale, got %+v (ok=%v)", s, ok)
	}
	if s.OK() {
		t.Fatal("a stale pass must not read as green")
	}
}

func TestSummaryOf_RejectsAnythingElse(t *testing.T) {
	for _, in := range []string{"", "null", "{}", `"text"`, "not json", `{"Suite":"x"}`} {
		if s, ok := SummaryOf(json.RawMessage(in)); ok {
			t.Errorf("SummaryOf(%q) should report false, got %+v", in, s)
		}
	}
}

// A gate call's result leaves its summary beside the text for the loop that
// records it, under the text it was written in, whichever action asked.
func TestExecuteTool_LeavesTheSummaryBesideTheText(t *testing.T) {
	ws := t.TempDir()
	writeConfig(t, ws, `{"suites": {"good": {"checks": [{"name": "ok", "exe": "sh", "args": ["-c", "echo fine"]}]}}}`)
	r := &Runner{Workspace: ws}
	for _, action := range []string{`{"action":"run","suite":"good"}`, `{"action":"result"}`} {
		_, err := r.ExecuteTool(json.RawMessage(action))
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		s, ok := SummaryOf(toolvalue.Take(ToolName, action))
		if !ok || s.Suite != "good" || s.Verdict != VerdictPass || s.Total != 1 {
			t.Errorf("%s: value = %+v, %v; want the good suite's pass", action, s, ok)
		}
	}
	_, _ = (&Runner{Workspace: t.TempDir()}).ExecuteTool(json.RawMessage(`{"action":"result"}`))
	if toolvalue.Take(ToolName, `{"action":"result"}`) != nil {
		t.Error("a sentence that is not a gate result carries no value")
	}
}

// TestRepositoryOwnConfig checks the config this repository ships for itself.
// The gate is only registered when a workspace has one, so a config that stops
// loading takes the quality_gate tool out of every session on this tree
// without failing anything else — the kind of silence a test is for.
//
// The config is tracked, so its absence is a deletion rather than a machine
// that never had one, and this fails instead of skipping.
func TestRepositoryOwnConfig(t *testing.T) {
	root := filepath.Join("..", "..")
	cfg, err := LoadConfig(root)
	if err != nil {
		t.Fatalf("the repository's own %s must load: %v", ConfigRelPath, err)
	}
	if _, ok := cfg.Suites[DefaultSuite]; !ok {
		t.Fatalf("suite %q is the one a bare /gate run uses; suites are %v",
			DefaultSuite, cfg.SuiteNames())
	}
	// Every check is named as a bare executable so it resolves wherever the
	// repository is cloned. An absolute path would be right on one machine
	// and blocked on the next, and this tree is worked on from two.
	for _, name := range cfg.SuiteNames() {
		for _, check := range cfg.Suites[name].Checks {
			if filepath.IsAbs(check.Exe) || strings.ContainsAny(check.Exe, `/\`) {
				t.Errorf("suite %q check %q: exe %q is a path, not a bare name",
					name, check.Name, check.Exe)
			}
			if _, err := exec.LookPath(check.Exe); err != nil {
				t.Logf("suite %q check %q: %q is not on this PATH — the gate "+
					"reports it blocked, which is not a failure", name, check.Name, check.Exe)
			}
		}
	}
}

// gateRun is one verdict as the record received it.
type gateRun struct {
	suite   string
	verdict Verdict
}

// Every verdict the gate can reach reaches the record, and each keeps its own
// word: blocked and cancelled are never reported as a failure, which is the
// distinction the gate exists to make.
func TestRun_ObserveSeesEveryVerdict(t *testing.T) {
	ws := t.TempDir()
	writeConfig(t, ws, `{"suites": {
		"good": {"checks": [{"name": "ok", "exe": "sh", "args": ["-c", "echo fine"]}]},
		"bad":  {"checks": [{"name": "boom", "exe": "sh", "args": ["-c", "exit 3"]}]}
	}}`)
	var seen []gateRun
	r := &Runner{Workspace: ws, Observe: func(suite string, v Verdict) {
		seen = append(seen, gateRun{suite, v})
	}}

	mustRun(t, r, "good")
	mustRun(t, r, "bad")
	mustRun(t, r, "nonesuch")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.Run(ctx, "good"); err != nil {
		t.Fatal(err)
	}

	want := []gateRun{
		{"good", VerdictPass},
		{"bad", VerdictFail},
		// An unknown suite is a broken setup, not a failing test — and its
		// name is not handed over at all. The model names the suite on the
		// tool path and nobody approves the call, so a name that resolved
		// against nothing is the model's own text.
		{"", VerdictBlocked},
		{"good", VerdictCancelled},
	}
	if len(seen) != len(want) {
		t.Fatalf("recorded %d verdicts, want %d: %+v", len(seen), len(want), seen)
	}
	for i := range want {
		if seen[i] != want[i] {
			t.Errorf("verdict %d = %+v, want %+v", i, seen[i], want[i])
		}
	}
}

// A run nobody is waiting on lands in the record too: /gate run is the one
// path a person starts by hand, and a gate rate drawn only from the model's
// own runs would be a rate over half the runs.
func TestStart_ObserveSeesABackgroundRun(t *testing.T) {
	ws := t.TempDir()
	writeConfig(t, ws, shSuite("echo fine"))
	done := make(chan gateRun, 1)
	r := &Runner{Workspace: ws, Observe: func(suite string, v Verdict) {
		done <- gateRun{suite, v}
	}}
	r.Start("")

	select {
	case got := <-done:
		if got.suite != DefaultSuite || got.verdict != VerdictPass {
			t.Fatalf("background run recorded %+v", got)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("a background run never reached the record")
	}
}

// A runner with nothing wired records nothing and runs anyway: observability
// is never what a gate run depends on.
func TestRun_ObserveIsOptional(t *testing.T) {
	ws := t.TempDir()
	writeConfig(t, ws, shSuite("echo fine"))
	if res := mustRun(t, &Runner{Workspace: ws}, "default"); res.Verdict != VerdictPass {
		t.Fatalf("verdict = %s", res.Verdict)
	}
}

// The result still says which suite the caller asked for, because the
// message going back has to name what it could not find. Only the record is
// denied it.
func TestRun_UnknownSuiteIsNamedToTheCallerAndNotToTheRecord(t *testing.T) {
	ws := t.TempDir()
	writeConfig(t, ws, shSuite("echo fine"))
	var recorded string
	seen := false
	r := &Runner{Workspace: ws, Observe: func(suite string, _ Verdict) {
		recorded, seen = suite, true
	}}

	res := mustRun(t, r, "/Users/someone/private/notes.md")
	if res.Trusted {
		t.Fatal("a suite that resolved against nothing must not be trusted")
	}
	if !strings.Contains(res.Reason, "notes.md") {
		t.Fatalf("the caller must be told what it asked for: %q", res.Reason)
	}
	if !seen || recorded != "" {
		t.Fatalf("the record was handed %q", recorded)
	}

	// A name that does resolve is trusted and does reach the record.
	if res = mustRun(t, r, "default"); !res.Trusted {
		t.Fatal("a suite read out of the config must be trusted")
	}
	if recorded != DefaultSuite {
		t.Fatalf("the record was handed %q, want %q", recorded, DefaultSuite)
	}
}

// Every blocked path before the suite resolves is untrusted, not only the
// unknown-suite one: a missing config and an unreadable one carry the
// caller's name just as much.
func TestRun_NothingBeforeTheSuiteResolvesIsTrusted(t *testing.T) {
	bare := t.TempDir()
	if res := mustRun(t, &Runner{Workspace: bare}, "whatever"); res.Trusted {
		t.Fatal("a run with no config at all must not be trusted")
	}
	broken := t.TempDir()
	writeConfig(t, broken, "{not json")
	if res := mustRun(t, &Runner{Workspace: broken}, "whatever"); res.Trusted {
		t.Fatal("a run over an unreadable config must not be trusted")
	}
}

func TestLoadConfig_AcceptsAnOnCloseSuite(t *testing.T) {
	ws := t.TempDir()
	writeConfig(t, ws, `{"on_close": "fast", "suites": {
		"default": {"checks": [{"name": "c", "exe": "sh", "args": ["-c", "true"]}]},
		"fast": {"checks": [{"name": "c", "exe": "sh", "args": ["-c", "true"]}]}}}`)
	cfg, err := LoadConfig(ws)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.OnClose != "fast" {
		t.Errorf("OnClose = %q, want fast", cfg.OnClose)
	}
	if got := cfg.CloseRetries(); got != DefaultCloseRetries {
		t.Errorf("CloseRetries() = %d, want %d", got, DefaultCloseRetries)
	}
}

func TestLoadConfig_RejectsAnOnCloseSuiteThatIsNotDefined(t *testing.T) {
	ws := t.TempDir()
	writeConfig(t, ws, `{"on_close": "quick", "suites": {
		"fast": {"checks": [{"name": "c", "exe": "sh", "args": ["-c", "true"]}]}}}`)
	_, err := LoadConfig(ws)
	if err == nil {
		t.Fatal("want an error naming the missing suite")
	}
	// Both halves: the name that was asked for and the names that exist.
	if !strings.Contains(err.Error(), `"quick"`) || !strings.Contains(err.Error(), "fast") {
		t.Errorf("error names both? %v", err)
	}
}

func TestConfig_CloseRetriesTakesZeroAsAnAnswer(t *testing.T) {
	ws := t.TempDir()
	writeConfig(t, ws, `{"on_close": "fast", "on_close_retries": 0, "suites": {
		"fast": {"checks": [{"name": "c", "exe": "sh", "args": ["-c", "true"]}]}}}`)
	cfg, err := LoadConfig(ws)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if got := cfg.CloseRetries(); got != 0 {
		t.Errorf("CloseRetries() = %d, want 0", got)
	}
	neg := -3
	if got := (Config{OnCloseRetries: &neg}).CloseRetries(); got != 0 {
		t.Errorf("a negative budget reads as %d, want 0", got)
	}
}

// A run takes the session's check slot before its checks start and gives it
// back once they have finished; a run under a caller that already holds one —
// a child, which takes its own in front of the tool — takes none; and a run
// given up while it waited is cancelled, never a pass.
// See docs/capabilities/subagents.md#what-they-share.
func TestRun_TakesTheSessionsCheckSlot(t *testing.T) {
	ws := t.TempDir()
	writeConfig(t, ws, shSuite("echo fine"))
	var taken, given int
	r := &Runner{Workspace: ws, Slot: func(ctx context.Context) (func(), bool) {
		if ctx.Err() != nil {
			return nil, false
		}
		taken++
		return func() { given++ }, true
	}}
	if res := mustRun(t, r, "default"); res.Verdict != VerdictPass || taken != 1 || given != 1 {
		t.Fatalf("verdict %s, slot taken %d and given back %d times", res.Verdict, taken, given)
	}
	held := r.WrapExecutorHolding(func(context.Context, string, json.RawMessage) (string, error) { return "", nil })
	if out, err := held(context.Background(), ToolName, json.RawMessage(`{"action": "run"}`)); err != nil || !strings.Contains(out, "PASS") {
		t.Fatalf("held run = %q, %v", out, err)
	}
	if taken != 1 {
		t.Fatalf("a run whose caller holds a slot took another: %d", taken)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res, err := r.Run(ctx, "default")
	if err != nil || res.Verdict != VerdictCancelled {
		t.Fatalf("a run given up waiting = %v, %v", res, err)
	}
}

// A suite's checks are the project's word for which command lines are
// checks, in the order the suites are named.
func TestConfig_CommandsAreEveryChecksLine(t *testing.T) {
	cfg := Config{Suites: map[string]Suite{
		"quick":   {Checks: []Check{{Exe: "make", Args: []string{"vet"}}}},
		"default": {Checks: []Check{{Exe: "make", Args: []string{"test"}}, {Exe: "golangci-lint"}}},
	}}
	if got, want := cfg.Commands(), []string{"make test", "golangci-lint", "make vet"}; !slices.Equal(got, want) {
		t.Fatalf("commands = %v, want %v", got, want)
	}
}

// Stop kills the checks of a run /gate run started, so a leaving session does
// not leave the suite running behind it.
func TestStop_CancelsABackgroundRun(t *testing.T) {
	ws := t.TempDir()
	marker := filepath.Join(ws, "survived")
	writeConfig(t, ws, shSuite("sleep 3; touch "+marker))
	r := &Runner{Workspace: ws}
	r.Start("")
	time.Sleep(300 * time.Millisecond)
	r.Stop()
	if got := r.Status(); strings.Contains(got, "in progress") {
		t.Fatalf("Stop returned with the run still going: %q", got)
	}
	time.Sleep(3500 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the check ran on after Stop")
	}
}
