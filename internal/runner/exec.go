package runner

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"

	"github.com/rfizzle/shhh/internal/history"
	"github.com/rfizzle/shhh/internal/hostgit"
	"github.com/rfizzle/shhh/internal/shell"
	"github.com/rfizzle/shhh/internal/tools"
)

// sessionEnv is what every captured command's environment carries beyond
// the process's own: the session's secrets, as NAME=value. It is
// package state because the session runs commands through half a dozen
// paths — plain, tailed, contained, in a sub-agent's worktree — and a value
// present in some of them is a bug that surfaces as "the variable is unset"
// only in the one that mattered.
// See docs/capabilities/secrets.md#a-secret-is-an-environment-variable.
var (
	sessionMu   sync.RWMutex
	sessionEnv  []string
	sessionMask func(name string) bool
	sessionPath string
)

// SetPathAfter puts dir on the end of the PATH every captured command gets,
// or takes it off again for "". It is where the tools a checkout's toolchain
// declaration installed are found (sandbox.ToolchainDir).
//
// The end and not the front, because the directory is one every contained
// command may write: at the front, a command that dropped a program there
// under a common name would be answering for that name in every command
// after it. At the end it only supplies what the machine does not already
// have, which is all it is for. And it is this environment and not shhh's
// own: shhh looks programs up for itself — a language server, a structural
// tool — and runs them uncontained, so a directory a contained command can
// write must never be on that PATH.
// See docs/capabilities/containment.md#a-checkout-declares-the-toolchain-its-work-needs.
func SetPathAfter(dir string) {
	sessionMu.Lock()
	sessionPath = dir
	sessionMu.Unlock()
}

// SetSessionEnv replaces the NAME=value pairs every captured command gets
// on top of the inherited environment. Later pairs win over earlier ones
// and over the inherited value of the same name.
func SetSessionEnv(env []string) {
	sessionMu.Lock()
	sessionEnv = append([]string(nil), env...)
	sessionMu.Unlock()
}

// SetEnvMask installs the test an inherited variable's name is put to
// before a captured command sees it: true drops it. nil inherits
// everything, which is a session that turned the mask off.
//
// It is a predicate rather than a list of names or a package that knows
// what a credential looks like, for the same reason the scrub is a
// function: this package runs commands and has no business holding the
// vocabulary of secrets. The session's own pairs are appended after the
// mask has run, so a variable the user declared as a secret reaches the
// command even though its name is one the mask would have dropped.
// See docs/capabilities/secrets.md#the-names-that-do-not-travel.
func SetEnvMask(mask func(name string) bool) {
	sessionMu.Lock()
	sessionMask = mask
	sessionMu.Unlock()
}

// SessionEnvNames names the session's own pairs, in the order SetSessionEnv
// was given them. It is what the containment allowlist asks for: a variable
// the person declared as a secret crosses into a contained command because
// they declared it, and this is the list of what they declared; nothing
// reads the shape of a name.
// See docs/capabilities/containment.md#a-contained-command-carries-almost-no-environment.
func SessionEnvNames() []string {
	sessionMu.RLock()
	defer sessionMu.RUnlock()
	names := make([]string, 0, len(sessionEnv))
	for _, pair := range sessionEnv {
		if name, _, ok := strings.Cut(pair, "="); ok {
			names = append(names, name)
		}
	}
	return names
}

// Environ is the inherited environment, masked, plus the session's pairs,
// with the git switches every command the session runs is given
// (hostgit.SessionEnv) last. It is never nil: a session with neither a mask
// nor a pair still hands every command those switches.
// See docs/capabilities/containment.md#a-contained-command-carries-almost-no-environment.
func Environ() []string {
	return hostgit.SessionEnv(environ())
}

// environ is Environ before the git switches.
func environ() []string {
	sessionMu.RLock()
	env, mask, after := sessionEnv, sessionMask, sessionPath
	sessionMu.RUnlock()
	if len(env) == 0 && mask == nil && after == "" {
		return os.Environ()
	}
	// os.Environ allocates a fresh slice on every call, so filtering it in
	// place cannot reach anything but this command's own copy.
	inherited := os.Environ()
	if mask != nil {
		kept := inherited[:0]
		for _, pair := range inherited {
			if name, _, ok := strings.Cut(pair, "="); ok && mask(name) {
				continue
			}
			kept = append(kept, pair)
		}
		inherited = kept
	}
	out := append(inherited, env...)
	if after == "" {
		return out
	}
	return append(out, "PATH="+pathWith(pathOf(out), after))
}

// PathValue is the PATH a captured command is handed: this process's own,
// with whatever the session put after it.
func PathValue() string {
	return pathOf(environ())
}

// pathOf is the PATH an environment sets, the last pair winning as it does
// for the process that is handed it.
func pathOf(env []string) string {
	path := ""
	for _, pair := range env {
		// Windows names the variable `Path`, and its environment is
		// case-insensitive: matching only `PATH` there reads it as empty
		// and appends a PATH holding nothing but the toolchain directory.
		if len(pair) >= 5 && pair[4] == '=' && (pair[:4] == "PATH" || (runtime.GOOS == "windows" && strings.EqualFold(pair[:4], "PATH"))) {
			path = pair[5:]
		}
	}
	return path
}

// pathWith is path with dir on the end, once.
func pathWith(path, dir string) string {
	if slices.Contains(filepath.SplitList(path), dir) {
		return path
	}
	if path == "" {
		return dir
	}
	return path + string(os.PathListSeparator) + dir
}

// Run executes a command with the terminal inherited, and it is the one
// runner that stays on the user's own shell (shell.Current): its only caller
// is `shhh cmd`, whose output is a command written for that shell, run in
// front of the user and appended to that shell's history below.
func Run(command string) (exitCode int) {
	sh := shell.Current()
	argv := sh.Argv(command)

	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	go func() {
		for sig := range sigCh {
			if cmd.Process != nil {
				// A process that has already exited cannot be signalled, and
				// that is the one failure this can have.
				_ = cmd.Process.Signal(sig)
			}
		}
	}()

	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode()
		}
		return 1
	}

	// Best effort: the shell's history file is a convenience, and a command
	// that ran is not made to fail by a history file that could not be
	// written.
	go func() { _ = history.Append(sh.Name, command) }()

	return 0
}

// RunCapture executes command through the execution shell with stdout and
// stderr captured instead of inherited, for callers that display the output
// themselves (e.g. the chat TUI). It is the compatibility form of
// RunCaptureResult for callers that need only output and status.
func RunCapture(ctx context.Context, command string) (output string, exitCode int) {
	result := RunCaptureResult(ctx, command)
	return legacyResult(result)
}

// RunCaptureResult is RunCapture with the command-ending fact preserved for
// execute_command's result formatter.
func RunCaptureResult(ctx context.Context, command string) tools.ExecResult {
	return capture(ctx, "", command, shellArgv(command), spawnShell, nil, nil)
}

// RunCaptureTail is RunCapture reporting each completed output line to onLine
// as it appears, so callers can show a live tail. onLine runs on the
// command's output goroutine and must be safe to call concurrently.
func RunCaptureTail(ctx context.Context, command string, onLine func(string)) (string, int) {
	result := RunCaptureTailResult(ctx, command, onLine)
	return legacyResult(result)
}

// RunCaptureTailResult is RunCaptureTail with the command-ending fact
// preserved for execute_command's result formatter.
func RunCaptureTailResult(ctx context.Context, command string, onLine func(string)) tools.ExecResult {
	return capture(ctx, "", command, shellArgv(command), spawnShell, nil, onLine)
}

// RunCaptureArgvTail is RunCaptureArgv with the same live-line reporting, for
// pre-built invocations like contained commands. command is the text the argv
// was built from: it is what a surface listing this command shows, and a
// mechanism's own flags are not that.
func RunCaptureArgvTail(ctx context.Context, command string, argv []string, onLine func(string)) (string, int) {
	result := RunCaptureArgvTailResult(ctx, command, argv, onLine)
	return legacyResult(result)
}

// RunCaptureArgvTailResult is RunCaptureArgvTail with the command-ending fact
// preserved for execute_command's result formatter.
func RunCaptureArgvTailResult(ctx context.Context, command string, argv []string, onLine func(string)) tools.ExecResult {
	return capture(ctx, "", command, argv, spawnWrapped, nil, onLine)
}

// RunCaptureIn is RunCapture with an explicit working directory, for
// sub-agent commands that must run inside their own workspace.
func RunCaptureIn(ctx context.Context, dir, command string) (output string, exitCode int) {
	result := RunCaptureInResult(ctx, dir, command)
	return legacyResult(result)
}

// RunCaptureInResult is RunCaptureIn with the command-ending fact preserved.
func RunCaptureInResult(ctx context.Context, dir, command string) tools.ExecResult {
	return capture(ctx, dir, command, shellArgv(command), spawnShell, nil, nil)
}

// RunCaptureArgv executes an explicit argv (no shell) with output captured,
// for pre-built invocations like sandbox-wrapped commands. A spawn failure —
// the containment binary vanished, say — reports the error in the output with
// exit code -1, so the command fails visibly instead of running bare.
// command is the text the argv was built from, for the surfaces that list it.
func RunCaptureArgv(ctx context.Context, command string, argv []string) (output string, exitCode int) {
	return RunCaptureArgvIn(ctx, "", command, argv)
}

// RunCaptureArgvIn is RunCaptureArgv with an explicit working directory
// (empty keeps the process cwd), for sandbox-wrapped sub-agent commands whose
// mechanism does not chdir itself.
func RunCaptureArgvIn(ctx context.Context, dir, command string, argv []string) (output string, exitCode int) {
	result := RunCaptureArgvInResult(ctx, dir, command, argv)
	return legacyResult(result)
}

// RunCaptureArgvInResult is RunCaptureArgvIn with the command-ending fact
// preserved for execute_command's result formatter.
func RunCaptureArgvInResult(ctx context.Context, dir, command string, argv []string) tools.ExecResult {
	return capture(ctx, dir, command, argv, spawnWrapped, nil, nil)
}

// shellArgv is a command line as the execution shell's argv (shell.Execution).
// Every captured form goes through it so that none of them can end up
// spelling the invocation itself (shell.Shell).
//
// Captured means shhh composed it and shhh reads the output back: the agent's
// execute_command, /run, a sub-agent's command. That is the whole of the
// execution shell's case, and the reason Run above is the one function here
// that does not use it.
func shellArgv(command string) []string { return shell.Execution().Argv(command) }

// resultCode is the exit code a captured command reports: its own where it
// ran and exited, and a negative number where it never got one, because a
// process a signal ended has no exit status at all.
//
// The negative half says which signal: -N for signal N, which is the one
// encoding of "no status, and this is why" that fits in the int every caller
// already reads (it is what Python's subprocess.returncode has always meant).
// Go's own ExitCode collapses every one of them to -1, and -1 stays that
// here: a command that could not be spawned, or one ended in a way the
// platform left no signal behind for. A surface must not print any of these
// as an exit status — `exit -9` is not a status any program returned — and
// components.OutcomeExit is where that is enforced.
func resultCode(err error) int {
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if code := exitErr.ExitCode(); code >= 0 {
			return code
		}
		if status, ok := exitErr.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			return -int(status.Signal())
		}
	}
	return -1
}

// legacyResult preserves the older tuple API. A caller that does not have the
// typed command result still sees a spawn failure in its output, as before.
func legacyResult(result tools.ExecResult) (string, int) {
	output := result.Output
	if result.Outcome == tools.ExecDidNotStart {
		output = strings.TrimSpace(output)
		if !strings.HasPrefix(output, "error:") {
			output = "error: " + output
		}
	}
	return output, result.ExitCode
}
