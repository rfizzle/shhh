package runner

// What happens to a captured command when its ceiling arrives.
//
// The ceiling exists because a command that will not finish holds whatever
// was waiting on it — a headless run, a sub-agent, a turn. Killing it is the
// right answer for a command that is never going to finish. It is the wrong
// answer for the mistake that is far more common, which is a dev server or a
// watcher started in the foreground, or a long build whose pipeline ends in a
// filter that prints nothing until its input closes. That command is working;
// it is only not returning, and killing it throws away a running server or
// ten minutes of work and teaches the model nothing it can act on. Output is
// no test of that: a command that is hung and one that is working look the
// same from here.
//
// So the ceiling is a choice and not a kill, and it is made here because this
// is the only code holding the running command. A command still running is
// offered to whoever can keep it running, whether or not it has printed; what
// bounds it then is the supervisor's slots and the session's end. One with
// nobody to take it, or whose taker declines, is stopped. Either way the
// reason is appended to the output in words, because output and an exit code cannot
// tell a command that was stopped from one that broke, and a model given only
// those debugs a command that was working fine.
// See docs/capabilities/containment.md#a-command-that-will-not-finish-is-not-waited-on-forever.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/rfizzle/shhh/internal/tools"
)

// Handover is a command that is still running, offered to whatever can keep
// it running. Taking it transfers ownership: the taker decides when it stops,
// and nothing here signals it again.
type Handover struct {
	// Command is what was asked to run, for the surfaces that list it. It is
	// the text the model wrote and not the argv that was spawned, which for a
	// contained command is mostly the mechanism's own flags.
	Command string
	// PID leads the command's process group, which is what a stop has to
	// signal: the shell holding it is not the work.
	PID int
	// Started is when it was spawned, so an uptime counts from the command
	// and not from the moment it changed hands.
	Started time.Time
	// Wait blocks until the command exits and reports how, exactly once. The
	// run already has a wait in flight — os/exec allows only one — so the
	// taker must use this rather than waiting on the command itself.
	Wait func() error
}

// AdoptFunc takes a handover and returns the name the command is known by
// from now on, plus the writer its remaining output belongs in. An error
// declines it, and a declined command is stopped as if nothing had offered.
type AdoptFunc func(Handover) (name string, output io.Writer, err error)

// The adopter is package state for the reason the session environment above
// is: a session runs commands through half a dozen paths — plain, tailed,
// contained, in a sub-agent's worktree — and a ceiling that backgrounded a
// command on some of them and killed it on the others would be a dev server
// that survives or dies depending on whether containment happened to be
// available on the machine.
var (
	adopterMu sync.RWMutex
	adopter   AdoptFunc
)

// SetAdopter installs what a command still running at its ceiling is handed
// to. nil is a session with nowhere to put one, which is the default and
// stops such a command as it always did.
func SetAdopter(fn AdoptFunc) {
	adopterMu.Lock()
	adopter = fn
	adopterMu.Unlock()
}

func currentAdopter() AdoptFunc {
	adopterMu.RLock()
	defer adopterMu.RUnlock()
	return adopter
}

type handedOffExitKey struct{}

// OnHandedOffExit returns ctx carrying exited, which a command run under it
// calls once if it is handed over at its ceiling and then exits in its
// taker's hands. A command that returns without being handed over never
// calls it. It is how something held for the length of a command — a check
// slot — is kept for as long as the command actually runs, when the command
// outlives the call that started it.
func OnHandedOffExit(ctx context.Context, exited func()) context.Context {
	return context.WithValue(ctx, handedOffExitKey{}, exited)
}

func handedOffExit(ctx context.Context) func() {
	fn, _ := ctx.Value(handedOffExitKey{}).(func())
	return fn
}

// captureWriter is where a captured command's combined output goes: bounded
// in memory, reported line by line for a live tail, and redirectable in one
// step when the command changes hands.
type captureWriter struct {
	mu     sync.Mutex
	buf    *tools.CaptureBuffer
	line   []byte
	onLine func(string)
	// mirror is set when the command has been handed on. From then on the
	// output belongs to whoever took it, and neither the buffer nor the tail
	// is fed again — the row that was showing it is closed.
	mirror io.Writer
}

func newCaptureWriter(onLine func(string)) *captureWriter {
	return &captureWriter{buf: tools.NewCaptureBuffer(tools.MaxCapturedOutputBytes), onLine: onLine}
}

func (w *captureWriter) Write(p []byte) (int, error) {
	wrote := len(p)
	w.mu.Lock()
	if w.mirror != nil {
		mirror := w.mirror
		w.mu.Unlock()
		// The taker's own bound applies from here; a short write there is
		// still not this command's problem.
		_, _ = mirror.Write(p)
		return wrote, nil
	}
	_, _ = w.buf.Write(p)
	onLine := w.onLine
	if onLine == nil {
		// Nobody is showing a live tail, so nothing here has to find the
		// line breaks — and holding a partial line for a command printing
		// megabytes without one would put back the memory the buffer above
		// is there to bound.
		w.mu.Unlock()
		return wrote, nil
	}
	var lines []string
	rest := p
	for {
		i := bytes.IndexByte(rest, '\n')
		if i < 0 {
			w.line = appendBounded(w.line, rest)
			break
		}
		lines = append(lines, string(appendBounded(w.line, rest[:i])))
		w.line = w.line[:0]
		rest = rest[i+1:]
	}
	w.mu.Unlock()
	for _, l := range lines {
		onLine(l)
	}
	return wrote, nil
}

// maxTailLine bounds the line held for the live tail. The tail is one row on
// a terminal, so nothing past this was going to be drawn — and a command that
// prints a megabyte without a newline would otherwise hold all of it here,
// beside the buffer that exists to stop exactly that.
const maxTailLine = 4096

func appendBounded(line, p []byte) []byte {
	if room := maxTailLine - len(line); room > 0 {
		if len(p) > room {
			p = p[:room]
		}
		return append(line, p...)
	}
	return line
}

func (w *captureWriter) output() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

// handOff seeds dst with everything printed so far and sends everything after
// it there too, under one lock so that no byte is written twice and none is
// lost between the two. It returns what it seeded, which is what the result
// still has to show.
func (w *captureWriter) handOff(dst io.Writer) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	// One assembly for both: the taker is seeded with exactly what the result
	// shows, drop notice included, so the bytes it goes on appending to are
	// not a head and a tail glued together with no sign of the gap between.
	kept := w.buf.Bytes()
	_, _ = dst.Write(kept)
	w.mirror = dst
	w.onLine = nil
	return string(kept)
}

// capture runs one invocation with its combined output captured and its
// ceiling — the deadline on ctx, when there is one — answered here.
//
// The command's own context carries no deadline of its own: reaching the
// ceiling is a decision this function makes, and os/exec would otherwise have
// killed the command before there was anything to decide. The caller's
// cancellation still travels, through the watch below, and stops the command
// the way it always did.
//
// stop is an attached command's second exec (attached.go), nil for every
// other form.
func capture(ctx context.Context, dir, command string, argv []string, kind spawnKind, stop []string, onLine func(string)) tools.ExecResult {
	if len(argv) == 0 {
		return tools.ExecResult{Output: "empty command", ExitCode: -1, Outcome: tools.ExecDidNotStart}
	}
	if dir == "" {
		// The command inherits this process's directory, which the spawn
		// itself will not refuse even when it is gone (prereq.go).
		if result, gone := inheritedDirFailure(); gone {
			return result
		}
	}
	inner, cancel := context.WithCancel(context.WithoutCancel(ctx))
	g := prepare(exec.CommandContext(inner, argv[0], argv[1:]...), dir)
	cmd := g.cmd
	w := newCaptureWriter(onLine)
	cmd.Stdout, cmd.Stderr = w, w
	var held *os.File
	if kind == spawnAttached {
		var err error
		if held, err = holdStdin(g, stop); err != nil {
			cancel()
			return startFailure(dir, kind, err)
		}
	}
	started := time.Now()
	err := g.start()
	if held != nil {
		// The child has its own copy now; this one would keep the stream
		// open from this end after the write end is closed.
		_ = held.Close()
	}
	if err != nil {
		g.hangUp()
		cancel()
		// Nothing was spawned, so what failed is the machine and not the
		// command: it is classified here, where what was being attempted is
		// still known (prereq.go).
		return startFailure(dir, kind, err)
	}
	done := make(chan error, 1)
	// The wait goes through the group so that the moment this command's pid
	// stops meaning this command is recorded, which is what keeps a pending
	// kill off a number the machine has since reused (group.go).
	go func() { done <- g.wait() }()

	watch := ctx.Done()
	for {
		select {
		case err := <-done:
			cancel()
			result := completedExecResult(w.output(), err)
			if ctx.Err() != nil && !errors.Is(ctx.Err(), context.DeadlineExceeded) {
				result.Outcome = tools.ExecStopped
			}
			return result
		case <-watch:
			// Done fires once; a nil channel parks this arm for the wait that
			// follows rather than spinning on a context that stays done.
			watch = nil
			if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
				// A reader's cancel, or a caller giving up: stopped, and not
				// at any limit, so nothing is appended and nothing is kept.
				cancel()
				continue
			}
			// A command that finished in the instant the ceiling arrived is
			// finished, not late: select picks either arm when both are
			// ready, and the pid of a command already waited on is a number
			// the machine is free to hand to something else. Ask once,
			// without blocking, before anything is decided about it.
			select {
			case err := <-done:
				cancel()
				return completedExecResult(w.output(), err)
			default:
			}
			limit := ceilingOf(ctx, started)
			if name, out, ok := handOver(w, g, command, started, done, cancel, handedOffExit(ctx)); ok {
				return tools.ExecResult{Output: appendNotice(out, backgroundedNotice(name, limit, out != "")), Outcome: tools.ExecHandedOff}
			}
			cancel()
			result := completedExecResult(stoppedOutput(w.output(), limit), <-done)
			result.Outcome = tools.ExecTimedOut
			return result
		}
	}
}

// completedExecResult turns the operating system's result into the closed
// command-ending vocabulary before output reaches any tool-result consumer.
// It is the answer for a command that was spawned; one that never was is
// startFailure's, which has a prerequisite to name.
//
// A wait that failed with anything other than an exit status is the one
// ending with no number behind it — a grandchild holding the output pipe past
// the wait's delay is what it usually is. The start already succeeded, so the
// command ran: the error is appended to what it printed and the ending is
// left at that, and never filed as a command that did not start. Saying that
// of a command that ran sends a reader to look at the machine, when the whole
// of what went wrong is here and the output above is real.
func completedExecResult(output string, err error) tools.ExecResult {
	result := tools.InferExecResult(output, resultCode(err))
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) {
		result.Output = strings.TrimSpace(output + "\n" + err.Error())
		result.Outcome = tools.ExecDidNotComplete
	}
	return result
}

// handOver offers a command that is still running to the session's adopter.
// It reports false when there is nobody to take it, when it has no process,
// or when the taker declines — each of which leaves the command to be
// stopped.
func handOver(w *captureWriter, g *group, command string, started time.Time, done chan error, cancel context.CancelFunc, exited func()) (string, string, bool) {
	adopt := currentAdopter()
	if adopt == nil || g.cmd.Process == nil {
		return "", "", false
	}
	name, sink, err := adopt(Handover{
		Command: command,
		PID:     g.cmd.Process.Pid,
		Started: started,
		// The run's own wait is already in flight and os/exec allows only
		// one, so the taker is handed that one. Releasing the command's
		// context afterwards is what keeps a handed-on command from holding
		// it for the life of the process. The wait returning is the command
		// exiting, so it is where the caller's exit hook is answered.
		Wait: func() error {
			err := <-done
			cancel()
			if exited != nil {
				exited()
			}
			return err
		},
	})
	if err != nil || sink == nil {
		return "", "", false
	}
	// Ownership went with it, so it comes off the list a leaving session
	// drains: the taker decides when this command stops now.
	g.release()
	return name, w.handOff(sink), true
}

// stoppedOutput is what a killed command comes back as: what it printed, and
// the reason, because the exit code cannot carry one.
func stoppedOutput(out string, limit time.Duration) string {
	return appendNotice(out, fmt.Sprintf(
		"… command stopped after %s: it reached the time limit for one command and was cancelled, along with everything it had started. "+
			"It did not fail — it did not finish. Run it in a way that completes (narrow the work, or start it as a background process), "+
			"or raise behavior.command_timeout_seconds.",
		limit))
}

// backgroundedNotice names the process the command became, so that the verbs
// the model already has for a process — status, read, input, stop — apply to
// the thing it accidentally started in the foreground.
//
// A command that had printed nothing says so, with the usual reason: a
// pipeline's last stage such as tail or sort holds its output until its input
// ends, so silence at the limit is not evidence that nothing is happening.
func backgroundedNotice(name string, limit time.Duration, printed bool) string {
	quiet := ""
	if !printed {
		quiet = "It had printed nothing by then, which is likely if its last stage is a filter such as tail, grep -c, sort or wc: " +
			"that holds its output until its input ends, so the work may be well along. "
	}
	return fmt.Sprintf(
		"… command reached the %s time limit and was still running, so it was moved to the background instead of being stopped: "+
			"it is the process %q from now on, and everything it prints is captured there. It did not fail and it has not finished. "+
			"%s"+
			"Read it with the process tool (status, read), end it with stop, and expect the session's end to stop it either way. "+
			"Next time start it with the process tool (action start) and not as a command. "+
			"Raise behavior.command_timeout_seconds to give a command like this longer in the foreground.",
		limit, name, quiet)
}

// ceilingOf is the limit the ceiling was set at, rounded to the second: the
// deadline the caller put on the context, measured from the spawn rather than
// from now, so the notice says the number the setting holds and not however
// long it took to notice.
//
// The notices below render it with the standard library's own duration format
// rather than the shared wall-clock one the rail and the status rows use. That
// one belongs to the screen, and this is prose a model reads; reaching up into
// the interface layer from the code that runs commands would be a worse trade
// than two audiences having their own rendering of "ten minutes".
func ceilingOf(ctx context.Context, started time.Time) time.Duration {
	deadline, ok := ctx.Deadline()
	if !ok {
		return time.Since(started).Round(time.Second)
	}
	return deadline.Sub(started).Round(time.Second)
}

func appendNotice(out, notice string) string {
	if trimmed := strings.TrimRight(out, "\r\n"); trimmed != "" {
		return trimmed + "\n" + notice
	}
	return notice
}
