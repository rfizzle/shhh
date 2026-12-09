package runner

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/rfizzle/shhh/internal/process"
	"github.com/rfizzle/shhh/internal/tools"
)

// withSupervisor installs a process supervisor as the ceiling's adopter, the
// way a session does, and takes it away again.
func withSupervisor(t *testing.T) *process.Supervisor {
	t.Helper()
	t.Setenv("SHELL", "/bin/sh")
	sup, err := process.New(t.TempDir(), nil)
	if err != nil {
		t.Fatalf("process.New: %v", err)
	}
	SetAdopter(func(h Handover) (string, io.Writer, error) {
		return sup.Adopt(process.Adoption{Command: h.Command, PID: h.PID, Started: h.Started, Wait: h.Wait})
	})
	t.Cleanup(func() {
		SetAdopter(nil)
		sup.Close()
	})
	return sup
}

// onDemandCeiling is a context whose deadline is reported as 300 ms out and
// whose expiry is the caller's to trigger: it ends as a deadline does, at the
// moment a fact is true instead of after a guess at how long the fact takes.
type onDemandCeiling struct {
	context.Context
	at time.Time
}

func (c onDemandCeiling) Deadline() (time.Time, bool) { return c.at, true }

func (c onDemandCeiling) Err() error {
	if c.Context.Err() != nil {
		return context.DeadlineExceeded
	}
	return nil
}

func ceilingOnDemand(after time.Duration) (context.Context, context.CancelFunc) {
	inner, cancel := context.WithCancel(context.Background())
	return onDemandCeiling{Context: inner, at: time.Now().Add(after)}, cancel
}

func needShell(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no shell")
	}
}

// The common mistake: a server started in the foreground. It is working and
// it will never return, so the ceiling moves it rather than killing it, and
// what comes back names the process so the model's existing verbs apply.
func TestACommandStillPrintingAtItsCeilingIsMovedNotKilled(t *testing.T) {
	needShell(t)
	sup := withSupervisor(t)

	// The ceiling arrives once the capture has read the line: onLine runs after
	// the line is in the capture's buffer, the fact the product reads. A marker
	// the shell touched is not that fact; the pipe read lags the write.
	ctx, arrive := ceilingOnDemand(300 * time.Millisecond)
	defer arrive()
	out, code := RunCaptureTail(ctx, "echo listening; sleep 1; echo later; sleep 30", func(line string) {
		if strings.Contains(line, "listening") {
			arrive()
		}
	})

	if !strings.Contains(out, "listening") {
		t.Errorf("what it printed before the ceiling has to come back: %q", out)
	}
	if !strings.Contains(out, "moved to the background") || !strings.Contains(out, `"echo"`) {
		t.Errorf("the result has to name the process it became: %q", out)
	}
	if !strings.Contains(out, "Next time start it with the process tool") {
		t.Errorf("the hand-over has to teach the next attempt where a server belongs: %q", out)
	}
	if !strings.Contains(out, "has not finished") {
		t.Errorf("a backgrounded command has neither failed nor finished, and must say so: %q", out)
	}
	if code != 0 {
		t.Errorf("a command that was moved did not fail, and an exit code that says it did sends the model debugging: %d", code)
	}

	// It is still running, and what it prints after the handover is captured
	// where a read will find it.
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(read(t, sup, "echo"), "later") {
		if time.Now().After(deadline) {
			t.Fatalf("output after the handover was lost: %q", read(t, sup, "echo"))
		}
		time.Sleep(20 * time.Millisecond)
	}
	if stopped := execute(t, sup, `{"action":"stop","name":"echo"}`); !strings.Contains(stopped, "exited") {
		t.Errorf("stop should end it: %q", stopped)
	}
}

// A pipeline whose last stage holds its output until its input ends prints
// nothing for as long as the work lasts, and it is working. Silence is not a
// reason to stop it, so it is moved like any other, and the notice says it had
// printed nothing and why that is likely.
func TestAPipelineHoldingItsOutputAtItsCeilingIsMovedNotKilled(t *testing.T) {
	needShell(t)
	sup := withSupervisor(t)

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	result := RunCaptureResult(ctx, "sleep 30 | tail -1")

	if result.Outcome != tools.ExecHandedOff {
		t.Fatalf("a command still running at the limit is handed over whether or not it has printed: %+v", result)
	}
	if !strings.Contains(result.Output, "moved to the background") || !strings.Contains(result.Output, "has not finished") {
		t.Errorf("the result has to say what happened: %q", result.Output)
	}
	if !strings.Contains(result.Output, "printed nothing") || !strings.Contains(result.Output, "until its input ends") {
		t.Errorf("a command that printed nothing has to be told so, and why that is likely: %q", result.Output)
	}
	if list := sup.List(); strings.Contains(list, "No processes") {
		t.Errorf("the command should be kept as a process: %q", list)
	}
}

// A command that has printed is not told it printed nothing.
func TestAMovedCommandThatPrintedIsNotToldItPrintedNothing(t *testing.T) {
	needShell(t)
	withSupervisor(t)

	ctx, arrive := ceilingOnDemand(300 * time.Millisecond)
	defer arrive()
	out, _ := RunCaptureTail(ctx, "echo listening; sleep 30", func(line string) {
		if strings.Contains(line, "listening") {
			arrive()
		}
	})
	if strings.Contains(out, "printed nothing") {
		t.Errorf("it printed a line: %q", out)
	}
}

// With an adopter that declines — its slots are full, its supervisor closed —
// a silent command is stopped as if nothing had offered.
func TestACommandTheAdopterDeclinesIsStopped(t *testing.T) {
	needShell(t)
	t.Setenv("SHELL", "/bin/sh")
	SetAdopter(func(Handover) (string, io.Writer, error) {
		return "", nil, errors.New("too many processes")
	})
	t.Cleanup(func() { SetAdopter(nil) })

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	result := RunCaptureResult(ctx, "sleep 30")

	if result.Outcome != tools.ExecTimedOut {
		t.Errorf("outcome is %q, want %q", result.Outcome, tools.ExecTimedOut)
	}
	if !strings.Contains(result.Output, "did not finish") || !strings.Contains(result.Output, "command_timeout_seconds") {
		t.Errorf("the notice must distinguish stopped from failed and name the way out: %q", result.Output)
	}
	if result.ExitCode == 0 {
		t.Error("a command that was killed did not exit cleanly")
	}
}

// With nowhere to put one — every session before the supervisor is open, and
// every surface that has none — the ceiling behaves as it always did.
func TestWithNoAdopterTheCeilingStillStops(t *testing.T) {
	needShell(t)
	t.Setenv("SHELL", "/bin/sh")
	SetAdopter(nil)

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	out, code := RunCapture(ctx, "echo started; sleep 30")
	if !strings.Contains(out, "started") || !strings.Contains(out, "did not finish") {
		t.Errorf("got %q", out)
	}
	if code == 0 {
		t.Error("a command that was killed did not exit cleanly")
	}
}

// A reader's cancel is not the ceiling, and must not be reported as one.
func TestACancelledCommandIsNotToldItHitALimit(t *testing.T) {
	needShell(t)
	withSupervisor(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Cancelled once it is running: the line it prints is the moment.
	out, _ := RunCaptureTail(ctx, "echo running; sleep 30", func(line string) {
		if line == "running" {
			cancel()
		}
	})
	if strings.Contains(out, "time limit") || strings.Contains(out, "moved to the background") {
		t.Errorf("a cancellation is neither a ceiling nor a handover: %q", out)
	}
}

// One command's output cannot take the turn's memory with it: the burst is
// bounded as it arrives, far above anything a reader or a model would see.
func TestAChattyCommandIsBoundedWhileItRuns(t *testing.T) {
	needShell(t)
	t.Setenv("SHELL", "/bin/sh")
	if _, err := exec.LookPath("tr"); err != nil {
		t.Skip("no tr")
	}
	SetAdopter(nil)

	out, code := RunCapture(context.Background(), "head -c 4194304 /dev/zero | tr '\\0' 'x'")
	if code != 0 {
		t.Fatalf("the command itself should succeed: %d %q", code, out[:min(len(out), 200)])
	}
	if len(out) > tools.MaxCapturedOutputBytes+1024 {
		t.Errorf("held %d bytes, want the bound %d", len(out), tools.MaxCapturedOutputBytes)
	}
	if !strings.Contains(out, "bytes from the middle omitted") {
		t.Error("the output has to say bytes went missing, or the gap reads as silence")
	}
}

// A wait can fail long after a perfectly good start, and then there is no
// exit status and no signal to report the command by. It still ran, and the
// result has to say so: `did not start` sends a reader to look at the machine
// — at a shell that is missing, a directory that has gone — when the command
// ran, printed, and the only thing left over is a relative of its own holding
// the pipe open. The one below is exactly that: the shell exits at once and
// the `sleep` it started in the background inherits the output pipe, so the
// wait spends its delay on a pipe nobody will close and gives up on it.
func TestAWaitThatFailedIsNotACommandThatNeverStarted(t *testing.T) {
	needShell(t)
	t.Setenv("SHELL", "/bin/sh")
	SetAdopter(nil)

	result := RunCaptureResult(context.Background(), "echo ran; sleep 10 & exit 0")

	if result.Outcome == tools.ExecDidNotStart {
		t.Fatalf("a command that printed is a command that started: %+v", result)
	}
	if result.Outcome != tools.ExecDidNotComplete {
		t.Errorf("outcome is %q, want %q", result.Outcome, tools.ExecDidNotComplete)
	}
	if !strings.Contains(result.Output, "ran") {
		t.Errorf("what it printed before the wait broke is evidence: %q", result.Output)
	}
	if !strings.Contains(result.Output, exec.ErrWaitDelay.Error()) {
		t.Errorf("the wait's own words are kept verbatim: %q", result.Output)
	}

	formatted := tools.FormatExecResult(result)
	line, _, _ := strings.Cut(formatted, "\n")
	if line != "error: command ran but did not report how it ended" {
		t.Errorf("status line is %q", line)
	}
	if prereq := tools.ExecPrereqOf(formatted); prereq != "" {
		t.Errorf("nothing the machine owed the command was missing, but it is filed under %q", prereq)
	}
}

func read(t *testing.T, sup *process.Supervisor, name string) string {
	t.Helper()
	return execute(t, sup, `{"action":"read","name":"`+name+`"}`)
}

func execute(t *testing.T, sup *process.Supervisor, args string) string {
	t.Helper()
	out, err := sup.Execute(json.RawMessage(args))
	if err != nil {
		t.Fatalf("process %s: %v", args, err)
	}
	return out
}
