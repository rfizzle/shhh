// Package process implements the long-running process supervisor:
// the agent manages named processes (dev servers, watchers, test runners)
// through one `process` tool — start (approval-gated like any command, and
// contained by the same mechanism), status, read, input, and stop. Output is
// captured into bounded per-stream ring buffers for paged reads, with the
// full log (bounded) stored in the evidence store when the process ends.
// Every process runs in its own process group so stop, session end, cancel,
// and quit terminate the full tree — no orphans. A start is not the only way
// in: a command that reaches its ceiling still printing is handed over as it
// is (adopt.go), and from then on it is one of these.
package process

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rfizzle/shhh/internal/hostgit"
	"github.com/rfizzle/shhh/internal/shell"
)

const (
	// MaxProcesses bounds how many processes (running or exited) the
	// supervisor tracks at once; a replaced exited entry frees its slot.
	MaxProcesses = 8

	// RingBytes bounds each stream's in-memory ring buffer; reads page over
	// this window, and bytes evicted from it survive only in the spool.
	RingBytes = 256 << 10

	// MaxSpoolBytes bounds the full-log spool kept for the evidence store
	// (matching evidence.MaxStoredBytes); output past it is dropped and the
	// stored log marked truncated.
	MaxSpoolBytes = 4 << 20

	// DefaultReadBytes and MaxReadBytes clamp one read action's page.
	DefaultReadBytes = 4096
	MaxReadBytes     = 16 << 10

	// startProbe is how long start waits to catch a command that dies
	// immediately, so the model sees the failure in the start result.
	startProbe = 700 * time.Millisecond

	// stopGrace is how long a stopped process group gets to exit after
	// SIGTERM before it is SIGKILLed.
	stopGrace = 2 * time.Second

	// drainGrace bounds how long the reaper waits for the last of a
	// terminal-backed process's output after the process itself has gone.
	// A terminal that has already been read to its end returns immediately;
	// this is only the bound on one that has not.
	drainGrace = 500 * time.Millisecond

	// waitDelay bounds how long the wait for a process lasts once the
	// process itself has exited: a child it started that still holds its
	// output open would otherwise keep the wait, and the slot or the quit
	// behind it, open for as long as the child lives.
	// See docs/capabilities/subagents.md.
	waitDelay = 2 * time.Second

	// farGrace and stopExecTimeout are the attached stop's two bounds, the
	// runner's own (internal/runner/attached.go): how long a hung-up
	// container client is left to end by itself — the helper's grace and a
	// margin — and how long its second exec may take. They are the runner's
	// values because the helper at the far end stops the group with the
	// runner's sequence; the two packages share no code, since the runner's
	// tests already import this one.
	farGrace        = 5 * time.Second
	stopExecTimeout = 8 * time.Second
)

var (
	nameRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	envRe  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// StoreFunc persists one full process log into the evidence store and
// returns its opaque id; nil disables retention (ring buffers only).
type StoreFunc func(tool string, content []byte) (string, error)

// Supervisor owns one session's named long-running processes. Close must run
// when the session ends so no process tree outlives it.
type Supervisor struct {
	root  string
	store StoreFunc

	// ringBytes/spoolBytes are the per-stream capture bounds, and probe the
	// immediate-exit wait after a start; fields so tests can shrink them.
	ringBytes  int
	spoolBytes int
	probe      time.Duration

	mu     sync.Mutex
	procs  map[string]*proc
	closed bool
	// env is the session's NAME=value pairs every process gets after the
	// caller's own, so the model's `env` argument cannot shadow a secret.
	env []string
	// path is the PATH a start is handed; nil is this process's own.
	path func() string
	// scrub rewrites captured output as it arrives; nil captures it raw.
	// Each stream takes a copy at start, so changing it affects processes
	// started afterwards.
	scrub func(string) string
	// contain is the mechanism a start runs under; the zero value is a
	// session where nothing contains commands either.
	contain Containment
}

// Containment is the session's containment mechanism as the supervisor needs
// it: the name a refusal states, and the wrap that turns a command's argv
// into the argv that runs it contained.
type Containment struct {
	// Mechanism names what is doing the containing — the word every surface
	// reporting this session says, and the word a refusal has to name so the
	// reader knows which thing said no.
	Mechanism string
	// Wrap returns argv wrapped to run in dir under the mechanism, carrying
	// env — the start's own NAME=value extras. Both travel with the argv
	// rather than being left to the spawn's own, for the same reason: a
	// mechanism rebuilds the process's world and drops whatever the spawn
	// set beside it. A chdir would put the process in shhh's working
	// directory instead of the cwd the start asked for, and a cleared
	// environment takes the extras with it — a server told PORT=3001 comes
	// up on 3000, and the model debugs a server that is running fine.
	//
	// stop is the second exec that reaches the program where the wrapped
	// argv is a client of something that forwards no signal — a container
	// engine's exec — and nil where the wrapped argv is the program's own
	// group on this machine. A process with one is stopped the attached way
	// (terminateAttached).
	Wrap func(dir string, argv, env []string) (wrapped, stop []string, err error)
	// WrapTTY is Wrap for a start that asked for a terminal, for a mechanism
	// whose wrapper has to be told: a container's exec gives the program a
	// terminal of its own only when it is asked with -t, and the pseudo-
	// terminal this supervisor puts on the wrapper's client would otherwise
	// end at the client. Nil means Wrap serves both, as it does where the
	// wrapper runs the program on the terminal it is given.
	WrapTTY func(dir string, argv, env []string) (wrapped, stop []string, err error)
	// InterruptEndsWrapper says the wrapper is a process of its own, in the
	// program's group, that a signal to the group also ends, and that takes
	// the program with it when it goes. An interrupt cannot be delivered there
	// without ending what it was meant to interrupt, so it is refused.
	InterruptEndsWrapper bool
}

// inForce reports whether this containment can actually wrap a start. A
// mechanism named with no wrap behind it would be a session that reports
// containment and does not have it, so the pair decides together.
func (c Containment) inForce() bool { return c.Mechanism != "" && c.Wrap != nil }

// SetEnv sets the session pairs every started process carries beyond
// PATH, HOME and the model's own extras. The process tool builds a
// deliberately bare environment, so the secrets a foreground command sees
// through the inherited one have to be handed to it here.
// See docs/capabilities/secrets.md#a-secret-is-an-environment-variable.
func (s *Supervisor) SetEnv(env []string) {
	s.mu.Lock()
	s.env = append([]string(nil), env...)
	s.mu.Unlock()
}

// SetPath installs where a start's PATH comes from, asked at each start. The
// session hands it the PATH a captured command is handed rather than shhh's
// own, so the directory the toolchain declaration's tools are installed into
// is on its end here too: a server started bare after an install would
// otherwise not find the linter a command beside it runs. It is a function
// and not a value because the session can add that directory mid-session,
// and a function and not an import because the runner's own tests use this
// package.
// See docs/capabilities/containment.md#a-checkout-declares-the-toolchain-its-work-needs.
func (s *Supervisor) SetPath(path func() string) {
	s.mu.Lock()
	s.path = path
	s.mu.Unlock()
}

// SetScrub installs the rewrite every byte of captured output goes through
// on its way into the buffers. A process is handed the session's secrets as
// environment variables, so its output is where one is most likely to be
// printed, and the spool is a copy that reaches the evidence store and
// outlives the process by a week. Scrubbing on the way in rather than on
// the way out is what keeps the two agreeing: a read pages the ring by
// absolute stream offset, and a scrub applied at read time would return
// bytes that are not the ones the offsets count.
//
// It is a function and not a vault so this package needs to know nothing
// about what a secret is; nil captures raw, which is a session with no
// secrets.
// See docs/capabilities/secrets.md#the-value-is-scrubbed-at-every-door.
func (s *Supervisor) SetScrub(scrub func(string) string) {
	s.mu.Lock()
	s.scrub = scrub
	s.mu.Unlock()
}

// SetContainment installs the mechanism every process started afterwards
// runs under. A start is a second command path — it spawns exactly what
// execute_command would have spawned, and then outlives the call that made
// it — so it takes the session's wrap for the same reasons the ordinary path
// does, and a start the wrap refuses is refused rather than run bare.
//
// It is a wrap and not a policy so this package needs to know nothing about
// mechanisms, profiles or masks; the zero value is a session where nothing
// contains a command either.
// See docs/capabilities/containment.md#a-started-process-is-contained-too.
func (s *Supervisor) SetContainment(c Containment) {
	s.mu.Lock()
	s.contain = c
	s.mu.Unlock()
}

// Contained names the mechanism started processes run under, empty when none
// is in force. The surfaces that report containment ask the supervisor
// rather than the runner: the two paths are wired from one policy but are
// not the same code, and a card reading the other one would be describing a
// process that is not the one about to run.
// containment copies the wrap out from under the lock, so a start can
// resolve a policy against the filesystem without holding the one mutex
// every status, read and stop in the session goes through.
func (s *Supervisor) containment() Containment {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.contain
}

func (s *Supervisor) Contained() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.contain.inForce() {
		return ""
	}
	return s.contain.Mechanism
}

// Running counts the processes this session started that are still alive. A
// command is over by the time its result is read; a started process is what
// is still running when a report is asked for, so it is what a report of
// what containment holds has to count.
func (s *Supervisor) Running() int {
	s.mu.Lock()
	procs := make([]*proc, 0, len(s.procs))
	for _, p := range s.procs {
		procs = append(procs, p)
	}
	s.mu.Unlock()
	n := 0
	for _, p := range procs {
		if !p.isDone() {
			n++
		}
	}
	return n
}

// New builds a supervisor whose processes are contained to root (cwd-wise).
// It returns an error when root cannot be resolved: no root means no
// containment check, so no supervisor.
func New(root string, store StoreFunc) (*Supervisor, error) {
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, fmt.Errorf("cannot resolve workspace root: %w", err)
	}
	return &Supervisor{
		root:       resolved,
		store:      store,
		ringBytes:  RingBytes,
		spoolBytes: MaxSpoolBytes,
		probe:      startProbe,
		procs:      map[string]*proc{},
	}, nil
}

// proc is one supervised process.
type proc struct {
	name    string
	command string
	pid     int
	started time.Time

	stdin  io.WriteCloser
	stdout *streamBuf
	stderr *streamBuf

	// stopExec is the second exec of a process whose wrap made it a
	// container engine's client (Containment.Wrap), nil for every other;
	// tty says its stdin is a terminal rather than a stream it can hang up.
	stopExec []string
	stopEnv  []string
	tty      bool
	// wrapper names the mechanism whose wrapper an interrupt would end, empty
	// where it would not (Containment.InterruptEndsWrapper).
	wrapper string
	// stopOnce runs the attached stop once when a stop and the session's
	// end both ask for it.
	stopOnce sync.Once

	// exited is closed by the reaper once the process is gone and its exit
	// state below is recorded.
	exited chan struct{}
	// drained is closed when a terminal-backed process's output has been
	// read to its end; nil for a process on pipes, whose output os/exec
	// finishes copying before its wait returns. Without it the reaper's
	// close of the master would cut off whatever the terminal still held.
	drained chan struct{}

	// inputMu serialises a write to stdin with the commit of what it wrote.
	inputMu sync.Mutex

	mu   sync.Mutex
	done bool
	// pieces is the text typed into the process since its last line end, read
	// as a terminal reads it, one piece for each call that left the line open.
	// It is memory only: it is in no Info, no status, no list and no log, and
	// it dies with the process.
	pieces   []string
	exitCode int
	ended    time.Time
	// stopped says the end was asked for — a stop or a kill, by the tool or
	// by a person — rather than the process ending by itself.
	stopped bool
	// evidence maps stream name to the stored full-log id, once stored.
	evidence map[string]string
}

// markStopped records that the process's end was asked for.
// A process that ended by itself before the ask is left as it ended.
func (p *proc) markStopped() {
	p.mu.Lock()
	if !p.done {
		p.stopped = true
	}
	p.mu.Unlock()
}

func (p *proc) isDone() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.done
}

// streamBuf captures one output stream: a ring of the most recent ringMax
// bytes for paged reads (offsets are absolute stream offsets), plus a spool
// of the first spoolMax bytes kept for the evidence store. Both hold what
// scrub returned, so the two never disagree about what the process printed.
type streamBuf struct {
	ringMax  int
	spoolMax int
	scrub    func(string) string

	mu             sync.Mutex
	ring           []byte
	ringStart      int64 // absolute offset of ring[0]
	total          int64 // bytes ever written
	spool          []byte
	spoolTruncated bool
}

func newStreamBuf(ringMax, spoolMax int, scrub func(string) string) *streamBuf {
	return &streamBuf{ringMax: ringMax, spoolMax: spoolMax, scrub: scrub}
}

func (b *streamBuf) Write(p []byte) (int, error) {
	// What the caller is told it wrote is always what it handed over: this
	// is os/exec's copier, which reads a short count as a failed write and
	// tears the pipe down, and a session with secrets would then be one
	// that captures no process output at all.
	wrote := len(p)
	if b.scrub != nil {
		// One chunk at a time, so a value straddling two writes is left to
		// the fragment rule rather than the whole-value one — the same
		// trade the live command tail on screen already makes.
		p = []byte(b.scrub(string(p)))
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.total += int64(len(p))
	if keep := b.spoolMax - len(b.spool); keep > 0 {
		if len(p) > keep {
			b.spool = append(b.spool, p[:keep]...)
		} else {
			b.spool = append(b.spool, p...)
		}
	}
	b.spoolTruncated = b.total > int64(len(b.spool))
	b.ring = append(b.ring, p...)
	if over := len(b.ring) - b.ringMax; over > 0 {
		b.ring = append(b.ring[:0], b.ring[over:]...)
		b.ringStart += int64(over)
	}
	return wrote, nil
}

// readAt returns the ring bytes at absolute offset (clamped into the ring
// window), the clamped start offset, the total stream size, and whether bytes
// before the window were evicted from memory.
func (b *streamBuf) readAt(offset int64, limit int) (data []byte, start, total int64, evicted bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	evicted = offset < b.ringStart
	if evicted {
		offset = b.ringStart
	}
	if offset > b.total {
		offset = b.total
	}
	i := offset - b.ringStart
	end := i + int64(limit)
	if end > int64(len(b.ring)) {
		end = int64(len(b.ring))
	}
	out := make([]byte, end-i)
	copy(out, b.ring[i:end])
	return out, offset, b.total, evicted
}

// tailOffset is the absolute offset that puts a limit-sized page at the
// stream's end.
func (b *streamBuf) tailOffset(limit int) int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	off := b.total - int64(limit)
	if off < b.ringStart {
		off = b.ringStart
	}
	if off < 0 {
		off = 0
	}
	return off
}

func (b *streamBuf) size() int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.total
}

// spoolCopy is the full log on its way to the evidence store, and the last
// point before it becomes a file that outlives the session by a week. The
// scrub runs over it once more here because the writes it arrived in were
// whatever the pipe delivered: a value split across two of them is only
// caught by the fragment rule, and this is the one copy where the seven
// bytes that rule can leave behind are worth a second pass. The ring gets
// no second pass — its offsets are the stream's, and rewriting it after the
// fact would move bytes a read has already been told the position of.
func (b *streamBuf) spoolCopy() ([]byte, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.scrub != nil {
		return []byte(b.scrub(string(b.spool))), b.spoolTruncated
	}
	out := make([]byte, len(b.spool))
	copy(out, b.spool)
	return out, b.spoolTruncated
}

// resolveCwd resolves a start cwd against the workspace root and confirms it
// stays inside it, symlinks resolved. Empty means the root itself.
func (s *Supervisor) resolveCwd(p string) (string, error) {
	if p == "" || p == "." {
		return s.root, nil
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(s.root, p)
	}
	resolved, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", fmt.Errorf("cannot access cwd: %w", err)
	}
	if resolved != s.root && !strings.HasPrefix(resolved, s.root+string(os.PathSeparator)) {
		return "", fmt.Errorf("cwd %q is outside the workspace", p)
	}
	return resolved, nil
}

// buildEnv is the restricted child environment: PATH and HOME from the
// session, plus the start's own pairs — which extraPairs has already refused
// to let shadow those two.
//
// Naming the two variables rather than filtering shhh's own environment is
// what masks the credentials nobody declared here: a captured command
// inherits everything and has the names it must not carry taken away, and a
// process starts from nothing and is handed the session's secrets back by
// SetEnv. Widening this to os.Environ would put every token on the machine
// into a process whose spool outlives the session by a week, and nothing on
// screen would say so.
// See docs/capabilities/secrets.md#the-names-that-do-not-travel.
func buildEnv(path string, extra []string) []string {
	env := []string{"PATH=" + path, "HOME=" + os.Getenv("HOME")}
	return append(env, extra...)
}

// pathValue is the PATH a start is handed: the session's (SetPath), or this
// process's own where none was installed.
func (s *Supervisor) pathValue() string {
	s.mu.Lock()
	path := s.path
	s.mu.Unlock()
	if path == nil {
		return os.Getenv("PATH")
	}
	return path()
}

// extraPairs validates the start's own env argument and renders it as sorted
// NAME=value pairs. It is separate from buildEnv because the extras are
// needed twice: once in the environment of the spawn, and once by the
// containment wrap, which rebuilds the environment from its policy and never
// sees what the spawn was given.
func extraPairs(extra map[string]string) ([]string, error) {
	keys := make([]string, 0, len(extra))
	for k := range extra {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	pairs := make([]string, 0, len(keys))
	for _, k := range keys {
		if !envRe.MatchString(k) {
			return nil, fmt.Errorf("invalid environment variable name %q", k)
		}
		if err := refuseEnvName(k); err != nil {
			return nil, err
		}
		pairs = append(pairs, k+"="+extra[k])
	}
	return pairs, nil
}

// start spawns a named process in its own process group and probes briefly
// for an immediate exit so the model sees instant failures. tty gives it a
// pseudo-terminal instead of pipes, for the commands that behave differently
// when nobody appears to be watching.
func (s *Supervisor) start(name, command, cwd string, extraEnv map[string]string, tty bool) (string, error) {
	if !nameRe.MatchString(name) {
		return "", fmt.Errorf("invalid process name %q (letters, digits, . _ -, max 64 chars)", name)
	}
	if strings.TrimSpace(command) == "" {
		return "", fmt.Errorf("command is required")
	}
	dir, err := s.resolveCwd(cwd)
	if err != nil {
		return "", err
	}
	extras, err := extraPairs(extraEnv)
	if err != nil {
		return "", err
	}
	env := buildEnv(s.pathValue(), extras)

	// The wrap runs outside the lock, because resolving a policy stats the
	// filesystem and the supervisor's one mutex is what every status, read
	// and stop in the session waits on. It also runs before anything is
	// mutated, so a refused start leaves the supervisor exactly as it found
	// it — including the exited entry a restart under the same name is
	// about to replace.
	argv := shell.Execution().Argv(command)
	var stopExec []string
	var wrapper string
	if contain := s.containment(); contain.inForce() {
		if contain.InterruptEndsWrapper {
			wrapper = contain.Mechanism
		}
		wrap := contain.Wrap
		if tty && contain.WrapTTY != nil {
			wrap = contain.WrapTTY
		}
		wrapped, stop, err := wrap(dir, argv, extras)
		if err != nil {
			// Refused, never started bare. Every surface in this session
			// says the mechanism is containing what the assistant runs, and
			// one process quietly outside it makes all of them wrong for as
			// long as it lives.
			// See docs/capabilities/containment.md#what-is-reported-is-what-is-in-force.
			return "", fmt.Errorf("cannot start %q under %s containment: %w (it was not started)",
				name, contain.Mechanism, err)
		}
		argv, stopExec = wrapped, stop
		// What is spawned is now the wrapper, a host program outside the
		// containment, and the wrap already carries the pairs to the program
		// inside by the mechanism's own means. A container engine's client
		// reads its own environment for where it connects and what it runs,
		// so a pair left on it would steer a host program the model chose.
		// The session's declared secrets stay: the engine takes those by name
		// from the client's environment.
		// See docs/capabilities/approvals-and-safety.md#a-starts-environment-is-part-of-what-is-approved.
		env = buildEnv(s.pathValue(), nil)
	}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return "", fmt.Errorf("the process supervisor is shut down")
	}
	if existing, ok := s.procs[name]; ok {
		if !existing.isDone() {
			s.mu.Unlock()
			return "", fmt.Errorf("a process named %q is already running (stop it first, or pick another name)", name)
		}
		delete(s.procs, name) // replacing an exited entry frees its slot
	}
	if len(s.procs) >= MaxProcesses {
		s.mu.Unlock()
		return "", fmt.Errorf("too many processes (max %d); stop one first", MaxProcesses)
	}

	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = dir
	// A started process is a command the session runs too, and is handed the
	// git switches every one gets.
	// See docs/capabilities/containment.md#a-contained-command-carries-almost-no-environment.
	cmd.Env = hostgit.SessionEnv(append(env, s.env...))
	cmd.SysProcAttr = sysProcAttr(tty)
	cmd.WaitDelay = waitDelay

	p := &proc{
		name:     name,
		command:  command,
		started:  time.Now(),
		stopExec: stopExec,
		stopEnv:  cmd.Env,
		tty:      tty,
		wrapper:  wrapper,
		stdout:   newStreamBuf(s.ringBytes, s.spoolBytes, s.scrub),
		stderr:   newStreamBuf(s.ringBytes, s.spoolBytes, s.scrub),
		exited:   make(chan struct{}),
		evidence: map[string]string{},
	}
	if tty {
		// A terminal is one stream in both directions, so the master is
		// both this process's input and the whole of its output; stderr
		// stays empty because the terminal never had two.
		f, err := startPTY(cmd)
		if err != nil {
			s.mu.Unlock()
			return "", err
		}
		p.stdin = f
		p.drained = make(chan struct{})
		go func() {
			defer close(p.drained)
			// A master whose child has gone reports EIO rather than EOF on
			// Linux, so the end of the copy is the end of the process and
			// not an error worth reporting.
			_, _ = io.Copy(p.stdout, f)
		}()
	} else {
		cmd.Stdout = p.stdout
		cmd.Stderr = p.stderr
		stdin, err := cmd.StdinPipe()
		if err != nil {
			s.mu.Unlock()
			return "", fmt.Errorf("cannot open stdin: %w", err)
		}
		p.stdin = stdin
		if err := cmd.Start(); err != nil {
			s.mu.Unlock()
			_ = stdin.Close()
			return "", fmt.Errorf("cannot start process: %w", err)
		}
	}
	p.pid = cmd.Process.Pid
	s.procs[name] = p
	s.mu.Unlock()

	go s.reap(p, cmd.Wait)

	select {
	case <-p.exited:
	case <-time.After(s.probe):
	}
	return s.startStatus(p), nil
}

// startStatus is the status block a start answers with: statusOf, plus what
// the process printed when it is already gone by the time the probe window
// closes.
//
// A start that dies in its first few hundred milliseconds is nearly always a
// mistake in the command itself — a typo, a missing binary, a port something
// else is already bound to — and the exit code says only that it failed. The
// block without this says "exited (code 1)" and "43 bytes captured", which is
// the count and not the bytes, so reading the one line that names the mistake
// costs a second call to the same tool. It is appended only for the process
// that is already gone: a running one has not finished saying anything yet,
// and `status` and the /ps list answer about processes that are mostly still
// running.
//
// stderr is where a failing command says why, and stdout is the fallback for
// the process given a terminal — a terminal has one stream, so everything it
// printed is on stdout and stderr is empty by construction.
func (s *Supervisor) startStatus(p *proc) string {
	block := s.statusOf(p)
	if !p.isDone() {
		return block
	}
	stream, buf := "stderr", p.stderr
	if buf.size() == 0 {
		stream, buf = "stdout", p.stdout
	}
	if buf.size() == 0 {
		return block
	}
	data, _, _, _ := buf.readAt(buf.tailOffset(DefaultReadBytes), DefaultReadBytes)
	tail := strings.TrimRight(string(data), "\n")
	if tail == "" {
		return block
	}
	return fmt.Sprintf("%s\n  last %s:\n%s", block, stream, tail)
}

// reap waits for a process, records its exit state, and stores the full log
// spools as evidence. It takes the wait rather than the command because a
// process the supervisor did not spawn arrives with one already in flight,
// and os/exec allows only one.
func (s *Supervisor) reap(p *proc, wait func() error) {
	err := wait()
	if errors.Is(err, exec.ErrWaitDelay) {
		// It exited cleanly; only a child's hold on its output outlasted
		// the bound, and that is not the process failing.
		err = nil
	}
	code := 0
	if err != nil {
		code = -1
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		}
	}
	if p.drained != nil {
		select {
		case <-p.drained:
		case <-time.After(drainGrace):
		}
	}
	if p.stdin != nil {
		_ = p.stdin.Close()
	}

	evidence := map[string]string{}
	if s.store != nil {
		for stream, buf := range map[string]*streamBuf{"stdout": p.stdout, "stderr": p.stderr} {
			spool, _ := buf.spoolCopy()
			if len(spool) == 0 {
				continue
			}
			if id, err := s.store("process:"+p.name+":"+stream, spool); err == nil {
				evidence[stream] = id
			}
		}
	}

	p.mu.Lock()
	p.done = true
	p.exitCode = code
	p.ended = time.Now()
	p.evidence = evidence
	p.mu.Unlock()
	close(p.exited)
}

// stop terminates a process tree: SIGTERM to the group, SIGKILL after the
// grace period. Stopping an already-exited process just reports its state.
func (s *Supervisor) stop(name string) (string, error) {
	p, err := s.get(name)
	if err != nil {
		return "", err
	}
	s.terminate(p)
	return s.statusOf(p), nil
}

// signal sends an interrupt or a terminate to a process this session started,
// and nothing else: the target is the group the supervisor recorded at the
// start, the one a stop addresses, never a pid read from anywhere else. It
// waits for nothing; the program's reaction is read with read.
//
// A process with a terminal is interrupted as a person interrupts it, by the
// character a terminal turns into the signal for whatever is in its
// foreground, so a shell on it is returned to its prompt and the program it
// was running is the one that is interrupted; a program that has taken the
// terminal's own keys receives the character as it would from a person. It
// is written to the terminal directly and not through input, which judges
// typed text and remembers the line: a signal is not typed text, so what was
// typed before it stays as it was, since a program may not have discarded it.
// A process in a container is not reached by a signal to its client, and the
// second exec that stop uses does not carry one, so it is refused. Where the
// wrapper is a process of its own in the program's group (bubblewrap), an
// interrupt also ends the wrapper and its die-with-parent takes the program, so
// the interrupt is refused there and a terminate, which ends it anyway, is not.
// See docs/capabilities/containment.md#a-started-process-is-contained-too.
func (s *Supervisor) signal(name, sig string) (string, error) {
	which, err := parseSignal(sig)
	if err != nil {
		return "", err
	}
	p, err := s.get(name)
	if err != nil {
		return "", err
	}
	if p.isDone() {
		return "", fmt.Errorf("process %q has exited; there is nothing to signal", name)
	}
	if p.stopExec != nil {
		return "", fmt.Errorf("signal is not available under the container mechanism (process %q runs there); stop it instead", name)
	}
	if which == sigInterrupt && p.wrapper != "" {
		return "", fmt.Errorf("interrupt is not available under the %s mechanism (process %q runs there): "+
			"the signal would also end its wrapper, and the program with it; stop it instead", p.wrapper, name)
	}
	if which == sigInterrupt && p.tty && p.stdin != nil {
		if _, err := io.WriteString(p.stdin, interruptChar); err != nil {
			return "", fmt.Errorf("cannot interrupt %q: %w", name, err)
		}
	} else if err := sendSignal(p.pid, which); err != nil {
		return "", fmt.Errorf("cannot signal %q: %w", name, err)
	}
	if which == sigTerminate {
		p.markStopped()
	}
	return fmt.Sprintf("sent %s to %s", sig, name), nil
}

// terminate runs the TERM → grace → KILL sequence and waits for the reaper,
// or the attached stop for a container engine's client.
func (s *Supervisor) terminate(p *proc) {
	if p.isDone() {
		return
	}
	p.markStopped()
	if p.stopExec != nil {
		p.stopOnce.Do(func() { terminateAttached(p) })
		<-p.exited
		return
	}
	signalGroup(p.pid, signalTerm)
	select {
	case <-p.exited:
		return
	case <-time.After(stopGrace):
	}
	signalGroup(p.pid, signalKill)
	<-p.exited
}

// terminateAttached stops a process whose client is a container engine's
// exec the way a cancelled command in the container is stopped: the client
// is not signalled first, because an engine ends the exec's one process —
// the helper — when its client goes, and a helper ended that way has not
// stopped what the program started. So the stream is hung up, which is the
// helper's cue, and the client is left the far end's grace to end by
// itself; a client still there then gets the second exec, the helper's own
// stop of the group it recorded, and only then the kill. A terminal cannot
// be hung up without hanging up the client with it, so a process given one
// goes straight to the second exec. Each step is bounded: the far end's
// grace, the second exec's timeout, the kill.
// See docs/capabilities/containment.md#a-cancelled-command-takes-its-children-with-it.
func terminateAttached(p *proc) {
	if !p.tty && p.stdin != nil {
		_ = p.stdin.Close()
		select {
		case <-p.exited:
			return
		case <-time.After(farGrace):
		}
	}
	runStopExec(p.stopExec, p.stopEnv)
	// A second exec that worked ends the client while it runs, and once
	// the reaper has it the number is free for something else: no kill
	// goes to a client already gone.
	select {
	case <-p.exited:
	default:
		signalGroup(p.pid, signalKill)
	}
}

// runStopExec runs the second exec, in a group of its own, to its end or its
// timeout, with the environment the client had: the engine it reaches is
// the one the client did. What it says is not the process's output, and a
// failure of it leaves nothing to do but the kill that follows.
func runStopExec(stop, env []string) {
	ctx, cancel := context.WithTimeout(context.Background(), stopExecTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, stop[0], stop[1:]...)
	cmd.Env = env
	cmd.SysProcAttr = sysProcAttr(false)
	cmd.WaitDelay = drainGrace
	cmd.Cancel = func() error {
		signalGroup(cmd.Process.Pid, signalKill)
		return nil
	}
	_ = cmd.Run()
}

// input writes text to a running process's stdin, verbatim.
func (s *Supervisor) input(name, text string) (string, error) {
	p, err := s.get(name)
	if err != nil {
		return "", err
	}
	if p.isDone() {
		return "", fmt.Errorf("process %q has exited; its stdin is closed", name)
	}
	if p.stdin == nil {
		return "", fmt.Errorf("process %q was moved here from a foreground command and has no input to write to; "+
			"stop it and start it again with the process tool if it needs one", name)
	}
	if text == "" {
		return "", fmt.Errorf("text is required (include a trailing newline to submit a line)")
	}
	// One write at a time, the commit with it, so the order the bytes reach
	// the program is the order its line is remembered in. Neither s.mu nor
	// p.mu is held across the write: a program that is not reading its stdin
	// blocks it, and those are what every status and read waits on.
	p.inputMu.Lock()
	defer p.inputMu.Unlock()
	p.mu.Lock()
	pieces := slices.Clone(p.pieces)
	p.mu.Unlock()
	if _, err := settle(name, pieces, text); err != nil {
		return "", err
	}
	n, err := io.WriteString(p.stdin, text)
	if n > 0 {
		// What was written is what the program may have read, a partial
		// write included, as one piece; a refused or failed call leaves the
		// pieces as they were.
		p.mu.Lock()
		p.pieces = pendingPieces(pieces, text[:n])
		p.mu.Unlock()
	}
	if err != nil {
		return "", fmt.Errorf("cannot write to stdin: %w", err)
	}
	return fmt.Sprintf("wrote %d bytes to %s stdin", len(text), name), nil
}

// remainder is the pieces typed so far, for a call being read. A process that
// is gone or cannot be typed into has none.
func (p *proc) remainder() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.done || p.stdin == nil {
		return nil
	}
	return slices.Clone(p.pieces)
}

// read returns one byte-clamped page of a stream. A negative offset (or an
// omitted one) means the tail.
func (s *Supervisor) read(name, stream string, offset int64, limit int) (string, error) {
	p, err := s.get(name)
	if err != nil {
		return "", err
	}
	var buf *streamBuf
	switch stream {
	case "", "stdout":
		stream = "stdout"
		buf = p.stdout
	case "stderr":
		buf = p.stderr
	default:
		return "", fmt.Errorf("unknown stream %q (valid: stdout, stderr)", stream)
	}
	if limit <= 0 {
		limit = DefaultReadBytes
	}
	if limit > MaxReadBytes {
		limit = MaxReadBytes
	}
	if offset < 0 {
		offset = buf.tailOffset(limit)
	}
	data, start, total, evicted := buf.readAt(offset, limit)

	var b strings.Builder
	end := start + int64(len(data))
	fmt.Fprintf(&b, "process %s (%s): bytes %d-%d of %d", name, stream, start, end, total)
	if p.isDone() {
		b.WriteString(" (exited)")
	} else {
		b.WriteString(" (running)")
	}
	b.WriteString("\n")
	if evicted {
		fmt.Fprintf(&b, "[older output was evicted from the %d-byte buffer; the full log (bounded) is stored as evidence once the process ends]\n", buf.ringMax)
	}
	b.Write(data)
	if end < total {
		fmt.Fprintf(&b, "\n… (more output: read again with offset=%d)", end)
	}
	return b.String(), nil
}

// status reports one process, or all of them when name is empty.
func (s *Supervisor) status(name string) (string, error) {
	if name == "" {
		return s.List(), nil
	}
	p, err := s.get(name)
	if err != nil {
		return "", err
	}
	return s.statusOf(p), nil
}

// statusOf renders one process's full status block.
func (s *Supervisor) statusOf(p *proc) string {
	p.mu.Lock()
	done, code, ended, evidence := p.done, p.exitCode, p.ended, p.evidence
	p.mu.Unlock()

	var b strings.Builder
	if done {
		fmt.Fprintf(&b, "process %s: exited (code %d) after %s\n", p.name, code, roundDuration(ended.Sub(p.started)))
	} else {
		fmt.Fprintf(&b, "process %s: running (pid %d, up %s)\n", p.name, p.pid, roundDuration(time.Since(p.started)))
	}
	fmt.Fprintf(&b, "  command: %s\n", firstLine(p.command))
	fmt.Fprintf(&b, "  stdout: %d bytes captured", p.stdout.size())
	if id, ok := evidence["stdout"]; ok {
		fmt.Fprintf(&b, " (full log: evidence %s)", id)
	}
	b.WriteString("\n")
	fmt.Fprintf(&b, "  stderr: %d bytes captured", p.stderr.size())
	if id, ok := evidence["stderr"]; ok {
		fmt.Fprintf(&b, " (full log: evidence %s)", id)
	}
	return b.String()
}

// List renders the /ps view: every process the session owns.
func (s *Supervisor) List() string {
	s.mu.Lock()
	procs := make([]*proc, 0, len(s.procs))
	for _, p := range s.procs {
		procs = append(procs, p)
	}
	s.mu.Unlock()
	if len(procs) == 0 {
		return "No processes started this session."
	}
	sort.Slice(procs, func(i, j int) bool { return procs[i].started.Before(procs[j].started) })

	var b strings.Builder
	b.WriteString("Processes this session owns:\n")
	for _, p := range procs {
		p.mu.Lock()
		done, code, ended := p.done, p.exitCode, p.ended
		p.mu.Unlock()
		state := fmt.Sprintf("running (pid %d, up %s)", p.pid, roundDuration(time.Since(p.started)))
		if done {
			state = fmt.Sprintf("exited (code %d) after %s", code, roundDuration(ended.Sub(p.started)))
		}
		fmt.Fprintf(&b, "  %-16s %-32s %s\n", p.name, state, firstLine(p.command))
	}
	b.WriteString("Manage with the process tool; stop everything by ending the session.")
	return b.String()
}

// Info is one process as a surface that lists them reads it: the manager a
// person stops a process from, and the rail's block that counts them. It is a
// copy taken under the process's lock, so a surface can hold it across a
// paint without holding the process.
type Info struct {
	Name    string
	Command string
	// Running is whether the process is still alive; ExitCode and Ended say
	// how it ended once it is not.
	Running  bool
	ExitCode int
	Started  time.Time
	Ended    time.Time
	// Stopped says the end was asked for, by the tool or by a person, so a
	// list can say stopped rather than read the signal's code as a failure.
	Stopped bool
	// Container reports a process whose wrap made it a container engine's
	// client: it runs in the sandbox's container rather than on this
	// machine, which is where a person looking for it has to look.
	Container bool
}

// Snapshot is every process the session owns, oldest first, as Info.
func (s *Supervisor) Snapshot() []Info {
	s.mu.Lock()
	procs := make([]*proc, 0, len(s.procs))
	for _, p := range s.procs {
		procs = append(procs, p)
	}
	s.mu.Unlock()
	sort.Slice(procs, func(i, j int) bool { return procs[i].started.Before(procs[j].started) })
	out := make([]Info, 0, len(procs))
	for _, p := range procs {
		p.mu.Lock()
		out = append(out, Info{
			Name: p.name, Command: p.command, Running: !p.done, ExitCode: p.exitCode,
			Started: p.started, Ended: p.ended, Stopped: p.stopped && p.done, Container: p.stopExec != nil,
		})
		p.mu.Unlock()
	}
	return out
}

// ActiveSince names the processes that were running at any point since t: the
// ones running now, and the ones that ended at or after it. A reading of the
// tree asks it, because a process writes long after the call that started it
// returned.
func (s *Supervisor) ActiveSince(t time.Time) []string {
	var names []string
	for _, in := range s.Snapshot() {
		if in.Running || !in.Ended.Before(t) {
			names = append(names, in.Name)
		}
	}
	return names
}

// Tail is what the process tool's read returns for the end of each stream:
// the last page of stdout and of stderr, each under the read's own header
// line, so a person opening a process reads what the model would.
func (s *Supervisor) Tail(name string) (stdout, stderr string, err error) {
	if stdout, err = s.read(name, "stdout", -1, DefaultReadBytes); err != nil {
		return "", "", err
	}
	stderr, err = s.read(name, "stderr", -1, DefaultReadBytes)
	return stdout, stderr, err
}

// Stop ends a process the way the tool's stop does — the gentle signal, the
// grace, then the kill, or the two-leg stop for a process in a container —
// and reports its status after. It blocks until the process is gone.
func (s *Supervisor) Stop(name string) (string, error) { return s.stop(name) }

// Kill ends a process without the grace: the group is killed at once, and a
// process in a container gets the second exec first, since a kill of its
// client alone does not reach the program there. It blocks until the
// process is gone.
func (s *Supervisor) Kill(name string) (string, error) {
	p, err := s.get(name)
	if err != nil {
		return "", err
	}
	if !p.isDone() {
		p.markStopped()
		if p.stopExec != nil {
			// Not through stopOnce: a stop already sitting out the far
			// end's grace holds it, and a kill does not wait for a grace.
			// A second exec beside the stop's own is harmless.
			runStopExec(p.stopExec, p.stopEnv)
			select {
			case <-p.exited:
			default:
				signalGroup(p.pid, signalKill)
			}
		} else {
			signalGroup(p.pid, signalKill)
		}
		<-p.exited
	}
	return s.statusOf(p), nil
}

// Close terminates every owned process tree. It is how session end, cancel,
// and quit guarantee no orphans; the supervisor is unusable afterwards.
func (s *Supervisor) Close() {
	s.mu.Lock()
	s.closed = true
	procs := make([]*proc, 0, len(s.procs))
	for _, p := range s.procs {
		procs = append(procs, p)
	}
	s.mu.Unlock()

	var wg sync.WaitGroup
	for _, p := range procs {
		if p.isDone() {
			continue
		}
		wg.Add(1)
		go func(p *proc) {
			defer wg.Done()
			s.terminate(p)
		}(p)
	}
	wg.Wait()
}

// get looks up a named process.
func (s *Supervisor) get(name string) (*proc, error) {
	if name == "" {
		return nil, fmt.Errorf("name is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.procs[name]
	if !ok {
		return nil, fmt.Errorf("no process named %q this session", name)
	}
	return p, nil
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i] + " …"
	}
	return s
}

func roundDuration(d time.Duration) time.Duration {
	if d >= time.Minute {
		return d.Round(time.Second)
	}
	return d.Round(10 * time.Millisecond)
}
