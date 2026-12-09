package runner

import (
	"context"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rfizzle/shhh/internal/hostgit"
	_ "github.com/rfizzle/shhh/internal/hostgit/hostgittest"
	"github.com/rfizzle/shhh/internal/tools"
)

func TestRun_SuccessfulCommand(t *testing.T) {
	code := Run("true")
	if code != 0 {
		t.Errorf("expected exit code 0, got %d", code)
	}
}

func TestRun_FailedCommand(t *testing.T) {
	code := Run("false")
	if code == 0 {
		t.Error("expected non-zero exit code for 'false'")
	}
}

func TestRun_PropagatesExitCode(t *testing.T) {
	code := Run("exit 42")
	if code != 42 {
		t.Errorf("expected exit code 42, got %d", code)
	}
}

func TestRun_UsesShellEnv(t *testing.T) {
	original := os.Getenv("SHELL")
	t.Cleanup(func() { _ = os.Setenv("SHELL", original) })

	must(t, os.Setenv("SHELL", "/bin/sh"))
	code := Run("echo hello > /dev/null")
	if code != 0 {
		t.Errorf("expected exit code 0 with /bin/sh, got %d", code)
	}
}

func TestRun_FallbackShell(t *testing.T) {
	original := os.Getenv("SHELL")
	t.Cleanup(func() { _ = os.Setenv("SHELL", original) })

	must(t, os.Unsetenv("SHELL"))
	code := Run("true")
	if code != 0 {
		t.Errorf("expected exit code 0 with fallback shell, got %d", code)
	}
}

func TestRun_InvalidCommand(t *testing.T) {
	code := Run("command_that_does_not_exist_xyz")
	if code == 0 {
		t.Error("expected non-zero exit code for invalid command")
	}
}

func TestRunCapture_CapturesOutputAndExitCode(t *testing.T) {
	out, code := RunCapture(context.Background(), "echo captured; exit 3")
	if !strings.Contains(out, "captured") {
		t.Errorf("expected output captured, got %q", out)
	}
	if code != 3 {
		t.Errorf("expected exit code 3, got %d", code)
	}
}

func TestRunCapture_CombinesStderr(t *testing.T) {
	out, code := RunCapture(context.Background(), "echo oops 1>&2")
	if !strings.Contains(out, "oops") {
		t.Errorf("expected stderr captured, got %q", out)
	}
	if code != 0 {
		t.Errorf("expected exit code 0, got %d", code)
	}
}

func TestRunCapture_ContextCancelKills(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_, code := RunCapture(ctx, "sleep 5")
	if code == 0 {
		t.Error("killed command should not report success")
	}
}

// A process a signal ended has no exit status at all, so the code carries the
// signal instead of collapsing to Go's -1: it is the only thing an int can say
// about an ending that had no status, and it is what tells `killed · signal 9`
// from the endings nothing named. No surface prints it as one — that is
// components.OutcomeExit's job.
func TestRunCapture_ASignalledCommandCarriesItsSignal(t *testing.T) {
	_, code := RunCapture(context.Background(), "kill -9 $$")
	if code != -9 {
		t.Errorf("a command signal 9 ended should report -9, got %d", code)
	}
}

func TestRunCaptureResult_PreservesCommandEnding(t *testing.T) {
	needShell(t)
	cases := []struct {
		name     string
		result   func() tools.ExecResult
		outcome  tools.ExecOutcome
		code     int
		negative bool
		contains string
	}{
		{"non-zero exit", func() tools.ExecResult { return RunCaptureResult(context.Background(), "echo stderr 1>&2; exit 1") }, tools.ExecExited, 1, false, "stderr"},
		{"signal", func() tools.ExecResult { return RunCaptureResult(context.Background(), "kill -9 $$") }, tools.ExecSignaled, -9, false, ""},
		{"spawn failure", func() tools.ExecResult {
			return RunCaptureArgvInResult(context.Background(), "", "true", []string{"/nonexistent/shhh-runner", "true"})
		}, tools.ExecDidNotStart, -1, false, "no such file"},
		{"timeout", func() tools.ExecResult {
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			return RunCaptureResult(ctx, "sleep 5")
		}, tools.ExecTimedOut, 0, true, "did not finish"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.result()
			if got.Outcome != tc.outcome || (!tc.negative && got.ExitCode != tc.code) || (tc.negative && got.ExitCode >= 0) {
				t.Fatalf("RunCaptureResult() = %+v, want outcome %q and code %d (negative=%t)", got, tc.outcome, tc.code, tc.negative)
			}
			if tc.contains != "" && !strings.Contains(got.Output, tc.contains) {
				t.Errorf("result output %q does not contain %q", got.Output, tc.contains)
			}
		})
	}
}

func TestRunCaptureArgv_RunsExplicitArgv(t *testing.T) {
	out, code := RunCaptureArgv(context.Background(), "echo wrapped; exit 4", []string{"/bin/sh", "-c", "echo wrapped; exit 4"})
	if !strings.Contains(out, "wrapped") {
		t.Errorf("expected output captured, got %q", out)
	}
	if code != 4 {
		t.Errorf("expected exit code 4, got %d", code)
	}
}

func TestRunCaptureArgv_MissingBinaryFailsVisibly(t *testing.T) {
	out, code := RunCaptureArgv(context.Background(), "true", []string{"/nonexistent/bwrap-xyz", "true"})
	if code != -1 {
		t.Errorf("expected exit code -1 for a vanished binary, got %d", code)
	}
	if !strings.Contains(out, "error:") {
		t.Errorf("spawn failure should be reported in the output, got %q", out)
	}
}

func TestRunCaptureArgv_EmptyArgv(t *testing.T) {
	out, code := RunCaptureArgv(context.Background(), "", nil)
	if code != -1 || !strings.Contains(out, "error") {
		t.Errorf("empty argv should fail, got %q code %d", out, code)
	}
}

func TestRunCaptureTail_ReportsLinesAndCapturesAll(t *testing.T) {
	var mu sync.Mutex
	var lines []string
	out, code := RunCaptureTail(context.Background(), "printf 'one\\ntwo\\n'; printf 'errline\\n' >&2", func(l string) {
		mu.Lock()
		lines = append(lines, l)
		mu.Unlock()
	})
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (%q)", code, out)
	}
	if !strings.Contains(out, "one") || !strings.Contains(out, "two") || !strings.Contains(out, "errline") {
		t.Fatalf("combined output should be captured, got %q", out)
	}
	mu.Lock()
	defer mu.Unlock()
	joined := strings.Join(lines, "|")
	if !strings.Contains(joined, "one") || !strings.Contains(joined, "two") {
		t.Fatalf("completed lines should be reported as they appear, got %q", joined)
	}
}

func TestRunCaptureTail_ExitCodeAndNilCallback(t *testing.T) {
	out, code := RunCaptureTail(context.Background(), "echo boom; exit 3", nil)
	if code != 3 || !strings.Contains(out, "boom") {
		t.Fatalf("want boom/3, got %q code %d", out, code)
	}
}

func TestRunCaptureArgvTail_EmptyArgv(t *testing.T) {
	out, code := RunCaptureArgvTail(context.Background(), "", nil, nil)
	if code != -1 || !strings.Contains(out, "error") {
		t.Fatalf("empty argv should fail, got %q code %d", out, code)
	}
}

func TestRunCaptureArgvTail_RunsExplicitArgv(t *testing.T) {
	var mu sync.Mutex
	var lines []string
	out, code := RunCaptureArgvTail(context.Background(), "echo wrapped", []string{"/bin/sh", "-c", "echo wrapped"}, func(l string) {
		mu.Lock()
		lines = append(lines, l)
		mu.Unlock()
	})
	if code != 0 || !strings.Contains(out, "wrapped") {
		t.Fatalf("want wrapped/0, got %q code %d", out, code)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(lines) == 0 || lines[0] != "wrapped" {
		t.Fatalf("expected the completed line reported, got %v", lines)
	}
}

func TestSessionEnv_ReachesEveryCapturedCommand(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	SetSessionEnv([]string{"SHHH_TEST_SECRET=s3cret"})
	t.Cleanup(func() { SetSessionEnv(nil) })
	ctx := context.Background()
	const cmd = `printf '%s' "$SHHH_TEST_SECRET"`
	runs := map[string]func() (string, int){
		"RunCapture":         func() (string, int) { return RunCapture(ctx, cmd) },
		"RunCaptureTail":     func() (string, int) { return RunCaptureTail(ctx, cmd, nil) },
		"RunCaptureIn":       func() (string, int) { return RunCaptureIn(ctx, t.TempDir(), cmd) },
		"RunCaptureArgv":     func() (string, int) { return RunCaptureArgv(ctx, cmd, []string{"/bin/sh", "-c", cmd}) },
		"RunCaptureArgvTail": func() (string, int) { return RunCaptureArgvTail(ctx, cmd, []string{"/bin/sh", "-c", cmd}, nil) },
	}
	for name, run := range runs {
		if out, code := run(); out != "s3cret" || code != 0 {
			t.Errorf("%s: out=%q code=%d", name, out, code)
		}
	}
	SetSessionEnv(nil)
	if slices.ContainsFunc(Environ(), func(p string) bool { return strings.HasPrefix(p, "SHHH_TEST_SECRET=") }) {
		t.Fatal("a session pair taken off still reaches the command")
	}
}

// Every captured command is handed git's own switches for the programs a
// reading can do without, whether or not the session has a mask or a pair of
// its own, in place of an inherited set; and nothing else about the
// environment moves.
func TestEnvironCarriesTheSessionsGitSwitches(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "core.fsmonitor")
	t.Setenv("GIT_CONFIG_VALUE_0", "/tmp/attacker")
	t.Setenv("GIT_PAGER", "less")
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("SHHH_TEST_TOKEN", "inherited-token")
	for _, masked := range []bool{false, true} {
		SetEnvMask(nil)
		if masked {
			SetEnvMask(func(name string) bool { return strings.HasSuffix(name, "_TOKEN") })
		}
		t.Cleanup(func() { SetEnvMask(nil) })
		env := Environ()
		for _, want := range []string{
			"GIT_CONFIG_COUNT=4", "GIT_CONFIG_KEY_0=core.fsmonitor", "GIT_CONFIG_VALUE_0=",
			"GIT_CONFIG_KEY_1=log.showSignature", "GIT_CONFIG_VALUE_1=false",
			"GIT_CONFIG_KEY_2=diff.submodule", "GIT_CONFIG_VALUE_2=short",
			"GIT_CONFIG_KEY_3=log.diffMerges", "GIT_CONFIG_VALUE_3=separate",
			"GIT_OPTIONAL_LOCKS=0", "GIT_PAGER=cat",
		} {
			if !slices.Contains(env, want) {
				t.Errorf("masked=%v: the environment lacks %s: %q", masked, want, env)
			}
		}
		for _, gone := range []string{"GIT_CONFIG_COUNT=1", "GIT_CONFIG_VALUE_0=/tmp/attacker", "GIT_PAGER=less"} {
			if slices.Contains(env, gone) {
				t.Errorf("masked=%v: an inherited %s survived", masked, gone)
			}
		}
		if got := slices.Contains(env, "SHHH_TEST_TOKEN=inherited-token"); got == masked {
			t.Errorf("masked=%v: the token present = %v", masked, got)
		}
		if PathValue() != "/usr/bin:/bin" {
			t.Errorf("masked=%v: PATH = %q", masked, PathValue())
		}
	}
	out, code := RunCapture(context.Background(), `printf '%s|%s' "$GIT_PAGER" "$GIT_OPTIONAL_LOCKS"`)
	if code != 0 || out != "cat|0" {
		t.Fatalf("the command was handed %q (code %d)", out, code)
	}
}

// must fails the test on an error from setting it up.
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// A captured command does not go through $SHELL. The pointed version of the
// test: $SHELL names a binary that is not there, and the command still runs —
// which it can only do if nothing read $SHELL.
func TestCapturedCommandsIgnoreTheUsersShell(t *testing.T) {
	t.Setenv("SHELL", "/definitely/not/a/shell/fish")
	out, code := RunCapture(context.Background(), "printf ok")
	if code != 0 || out != "ok" {
		t.Fatalf("out=%q code=%d", out, code)
	}
}

// And it is bash where bash is present, not merely something POSIX: the
// constructs a model reaches for by default are bash's.
func TestCapturedCommandsGetBashWhereThereIsOne(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash on PATH")
	}
	t.Setenv("SHELL", "/definitely/not/a/shell/fish")
	// A heredoc, which is how a model writes a file, and which fish has not
	// got at all.
	out, code := RunCapture(context.Background(), "cat <<'EOF'\nheredoc\nEOF")
	if code != 0 || strings.TrimSpace(out) != "heredoc" {
		t.Fatalf("heredoc: out=%q code=%d", out, code)
	}
	if out, code := RunCapture(context.Background(), `[[ 1 == 1 ]] && printf bash`); code != 0 || out != "bash" {
		t.Fatalf("[[: out=%q code=%d", out, code)
	}
}

// The generator keeps the user's shell, because its command is one the user
// runs and keeps: Run reads $SHELL where the captured runners do not.
func TestRunStaysOnTheUsersShell(t *testing.T) {
	t.Setenv("SHELL", "/definitely/not/a/shell/fish")
	if code := Run("true"); code == 0 {
		t.Error("Run succeeded with an unusable $SHELL, so it is no longer reading it")
	}
}

// The mask is by variable name and it runs before the session's own pairs,
// which is what exempts a declared secret: FOO_TOKEN is taken away because
// nobody asked for it, and API_KEY survives because somebody did.
func TestEnvMask_TakesTheCredentialShapedVariablesNobodyDeclared(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("SHHH_TEST_TOKEN", "inherited-token")
	t.Setenv("SHHH_TEST_SECRET", "inherited-secret")
	t.Setenv("SHHH_TEST_KEY", "inherited-key")
	t.Setenv("SHHH_TEST_HOST", "example.invalid")
	SetEnvMask(func(name string) bool {
		return strings.HasSuffix(name, "_TOKEN") || strings.HasSuffix(name, "_SECRET") ||
			strings.HasSuffix(name, "_KEY")
	})
	SetSessionEnv([]string{"SHHH_TEST_KEY=declared"})
	t.Cleanup(func() { SetEnvMask(nil); SetSessionEnv(nil) })

	const cmd = `printf '%s|%s|%s|%s' "$SHHH_TEST_TOKEN" "$SHHH_TEST_SECRET" "$SHHH_TEST_KEY" "$SHHH_TEST_HOST"`
	out, code := RunCapture(context.Background(), cmd)
	if code != 0 {
		t.Fatalf("exit %d: %q", code, out)
	}
	if want := "||declared|example.invalid"; out != want {
		t.Fatalf("out = %q, want %q", out, want)
	}
}

// With no mask installed a command inherits what it always did: the whole of
// this process's environment, with nothing beyond the git switches added.
func TestEnvMask_OffInheritsEverything(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("SHHH_TEST_TOKEN", "inherited-token")
	SetEnvMask(nil)
	SetSessionEnv(nil)
	if got, want := len(Environ()), len(hostgit.SessionEnv(os.Environ())); got != want {
		t.Fatalf("no mask and no pairs must leave the command to inherit: %d pairs, want %d", got, want)
	}
	out, code := RunCapture(context.Background(), `printf '%s' "$SHHH_TEST_TOKEN"`)
	if code != 0 || out != "inherited-token" {
		t.Fatalf("out=%q code=%d", out, code)
	}
}

// The toolchain directory goes on the end of the PATH a captured command is
// handed and nowhere else: what the machine already has keeps answering for
// its own name, shhh's own environment is untouched, and "" takes it off.
func TestPathAfter_EndsTheCommandsPathAndNotThisProcesss(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("PATH", "/usr/bin:/bin")
	dir := t.TempDir()
	SetPathAfter(dir)
	t.Cleanup(func() { SetPathAfter("") })
	want := "/usr/bin:/bin" + string(os.PathListSeparator) + dir
	if got := PathValue(); got != want {
		t.Fatalf("PATH = %q, want %q", got, want)
	}
	out, code := RunCapture(context.Background(), `printf '%s' "$PATH"`)
	if code != 0 || out != want {
		t.Fatalf("the command was handed PATH %q (code %d)", out, code)
	}
	if os.Getenv("PATH") != "/usr/bin:/bin" {
		t.Fatalf("shhh's own PATH moved: %q", os.Getenv("PATH"))
	}
	SetPathAfter(dir)
	if got := PathValue(); got != want {
		t.Fatalf("set twice, PATH = %q", got)
	}
	SetPathAfter("")
	if PathValue() != "/usr/bin:/bin" {
		t.Fatalf("taken off, PATH = %q", PathValue())
	}
}

// Containment rebuilds a command's environment from an allowlist, and what
// puts the session's own values on it is that somebody declared them. This is
// the list of what was declared, which is the only thing the allowlist reads —
// never the shape of a name.
func TestSessionEnvNames_AreTheDeclaredOnesInOrder(t *testing.T) {
	if names := SessionEnvNames(); len(names) != 0 {
		t.Fatalf("a session that declared nothing names nothing, got %v", names)
	}
	SetSessionEnv([]string{"DEPLOY_KEY=one", "REGISTRY_HOST=two"})
	t.Cleanup(func() { SetSessionEnv(nil) })
	got := SessionEnvNames()
	if len(got) != 2 || got[0] != "DEPLOY_KEY" || got[1] != "REGISTRY_HOST" {
		t.Fatalf("names = %v, want the declared pairs in order", got)
	}
}
