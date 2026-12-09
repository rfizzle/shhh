package quality

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rfizzle/shhh/internal/runner"
	"github.com/rfizzle/shhh/internal/tools"
)

// Verdict is a gate run's outcome. Blocked and cancelled are distinct from
// fail so an infrastructure problem or an interrupted run can never be
// mistaken for the checks having passed.
type Verdict string

const (
	VerdictPass      Verdict = "pass"
	VerdictFail      Verdict = "fail"
	VerdictBlocked   Verdict = "blocked"
	VerdictCancelled Verdict = "cancelled"
)

// Closing is what a turn's close did about the project's checks, in the
// three answers a reader of it needs. A turn that changed nothing runs
// nothing, and "the process exited 0" is not one of the three: a turn whose
// change came from `gofmt -w` or a generator exits 0 having checked
// nothing, and a run that read that as a pass would archive the item with
// the gate never having seen the tree.
//
// It lives here rather than at the surface that reports it because two
// surfaces report it — an unattended turn's transcript and the backlog
// runner reading one — and a word each would be two vocabularies for one
// event.
// See docs/capabilities/headless.md#three-shapes-for-the-same-run.
type Closing string

const (
	// ClosingNotRun is a close that ran no checks: none configured, nothing
	// changed for them to have an opinion about, or a suite already in
	// flight.
	ClosingNotRun Closing = "not-run"
	// ClosingPassed is the suite having run over the tree the turn left and
	// passed. It is the only one of the three a later stage may take
	// instead of running the suite again.
	ClosingPassed Closing = "passed"
	// ClosingFailed is the suite having run and not passed, blocked and
	// cancelled among them: neither is a pass.
	ClosingFailed Closing = "failed"
)

// Run ceilings.
const (
	// DefaultCheckTimeout bounds one check when the suite sets no timeout.
	DefaultCheckTimeout = 10 * time.Minute
	// MaxParallelChecks caps the configurable concurrency ceiling.
	MaxParallelChecks = 4
	// MaxCaptureBytes caps how much of one check's output is kept (head and
	// tail) and stored as evidence.
	MaxCaptureBytes = 1 << 20
	// MaxInlineBytes bounds the output excerpt a failing check contributes to
	// the formatted result; the full bounded capture lives in the evidence
	// store when one is wired.
	//
	// It is 16 KB and not the 2 KB it began as because of who reads it. The
	// excerpt is what a remediation turn is handed to fix the failure with,
	// and 2 KB of a Go test run is the last few lines of the summary — the
	// count of failures, and none of the failures. A turn asked to fix what
	// it cannot see spends its round guessing; the store is the way to the
	// rest, and the way there is only taken by a reader who can already see
	// enough to know what to ask for.
	MaxInlineBytes = 16 << 10
)

// WrapFunc builds the containment argv for one check; allowWrite
// grants the workspace write access (suites opt in via allow_write, the
// default is read-only). A wrap error blocks the run — a check never falls
// back to running bare when containment was expected.
type WrapFunc func(argv []string, allowWrite bool) ([]string, error)

// EvidenceFunc stores one check's full bounded output and returns its
// opaque evidence id.
type EvidenceFunc func(tool string, content []byte) (string, error)

// CheckResult is one check's outcome within a run.
type CheckResult struct {
	Name     string
	Command  string
	ExitCode int
	TimedOut bool
	Err      string // spawn or containment failure: the check did not run to completion
	// NotRun is why a check was left out of the run: a scoped check failed
	// and ended the run first. It is not a pass, and it is not the check's
	// failure either.
	NotRun string
	// Scope is the packages a scoped check was run over, as the result
	// words them; empty for a check that is not scoped.
	Scope      []string
	Output     string // bounded excerpt (tail) of combined stdout/stderr
	EvidenceID string
	Duration   time.Duration
	// Skips are the check's skip-reason lines (SkipLine), taken out of
	// Output and carried whatever the verdict: a check that passed with
	// tests skipped has to say so.
	Skips []string
	// Refused is the hosts the session's network policy refused the check's
	// command, from the containment and not from its output.
	Refused []string
	// Flaked marks a check that failed and then passed when it was run
	// again, alone, over the same tree. It counts as passed, and it is
	// never silent: Output and EvidenceID stay the first run's, the failure
	// a reader would want to see, and RerunDuration is the run that passed.
	// See docs/capabilities/testing.md#how-do-quality-gates-stay-repeatable.
	Flaked        bool
	RerunDuration time.Duration
	// FlakedBefore is how many times the checkout's ledger had seen this
	// check flake before this run: what tells a check that needs fixing
	// from a machine that was busy. Zero on a check that did not flake, on
	// its first flake, and wherever no ledger is wired.
	FlakedBefore int
}

// OK reports whether the check ran and passed.
func (c CheckResult) OK() bool {
	return c.NotRun == "" && c.Err == "" && !c.TimedOut && c.ExitCode == 0
}

// Result is one gate run's full outcome, fingerprinted against the tree it
// ran over.
type Result struct {
	Suite       string
	Verdict     Verdict
	Reason      string // blocked/cancelled: why the run has no trustworthy verdict
	Checks      []CheckResult
	Fingerprint Fingerprint
	// Unconfigured marks the one blocked verdict that says nothing about the
	// work: the workspace has no quality config at all. It is separated
	// because a caller that answers a failing gate by asking a model to fix
	// what it found must not answer this one that way — nothing in the tree
	// is wrong, and the file only a person can write is the fix.
	Unconfigured bool
	// Trusted says the suite name resolved in the project's own config,
	// which is what makes the name safe to record. The gate tool takes its
	// suite from the model, and a name that matched nothing is text the
	// model wrote — it must never reach a store that is content-free by
	// construction.
	// See docs/capabilities/sessions-and-memory.md#whether-it-worked.
	Trusted bool
	// ChangedDuringRun marks a tree that changed while the checks ran; the
	// result is stale from birth.
	ChangedDuringRun bool
	Contained        string
	Duration         time.Duration
}

// Flake is one flake as the ledger is told it: the check that failed and
// then passed on its rerun, and the exit code the failing run gave, which
// the result no longer carries once the rerun passed.
type Flake struct {
	Suite, Check, Command string
	FirstExit             int
}

// FlakeFunc records one flake and answers how many times the same check had
// flaked in the checkout before it.
type FlakeFunc func(Flake) (before int)

// Runner owns a session's gate runs: it loads the trusted config fresh per
// run, executes at most one run at a time, and keeps the latest result for
// the "result" action and /gate result.
type Runner struct {
	Workspace string
	// Accept is asked about the config's bytes each time they are read, before
	// any of it is parsed or run, and its error refuses the read. It is how a
	// file that changed since the checkout was trusted is not run in the
	// session that changed it; nil accepts everything, which is a runner with
	// no trust answer to hold it to.
	// See docs/capabilities/approvals-and-safety.md#a-change-waits-for-you-to-accept-it.
	Accept func(path string, data []byte) error
	// Wrap contains each check; nil runs checks bare, reported
	// honestly in the result.
	Wrap WrapFunc
	// WrapIn contains a generator (Regenerate), which runs in a tree that is
	// not the workspace and writes to it; nil runs generators bare, as a nil
	// Wrap runs checks. It is built from the same policy as Wrap.
	WrapIn func(dir string, argv []string) ([]string, error)
	// Refusals is what containment refused a check's wrapped argv — a host
	// the network would not reach — as a sentence added under the check's
	// output, so a red check says why; nil, or "", adds nothing. It answers
	// the sentence and the hosts it names, and a check that was refused a
	// host and then failed is a gate that could not run, not a failing tree.
	// See docs/capabilities/approvals-and-safety.md#a-gate-chooses-one-execution-boundary.
	Refusals func(argv []string) (sentence string, hosts []string)
	// Mechanism names the containment mechanism Wrap uses, for the result's
	// containment line.
	Mechanism string
	// StopArgv marks Wrap as one that runs a check in a container, through a
	// stream (an engine's exec): the argv the runner spawns is a client, and
	// the check is on the far end of it. It answers the second exec that
	// reaches the far end for one wrapped argv, nil where there is none. A
	// check is then spawned with a stdin held open until it is to stop
	// (runner.RunGroupedAttached), its executable is resolved by the
	// container and not by this machine's PATH, and the result says the
	// container mounts the workspace writable, since an exec cannot narrow a
	// mount. Nil is a Wrap that runs the check itself.
	// See docs/capabilities/containment.md#a-sandboxs-checks-run-in-its-container.
	StopArgv func(wrapped []string) []string
	// Evidence stores full check output; nil keeps only the inline excerpt.
	Evidence EvidenceFunc
	// Observe reports one completed run's verdict to the session record,
	// with the suite when the name resolved in the trusted config and an
	// empty string when it did not; nil records nothing. It is set before
	// the first run and never reassigned, which is what makes it safe to
	// read from the goroutine a background run finishes on.
	//
	// It hangs off finish, the one place a run of either kind lands, so a
	// background run started by hand is recorded on the same footing as one
	// the model asked for — and no path can produce a verdict the record
	// does not see.
	//
	// The gate is the only reading of whether the work was right that
	// nobody has to remember to give.
	// See docs/capabilities/sessions-and-memory.md#whether-it-worked.
	Observe func(suite string, v Verdict)
	// Slot, when set, is taken before a run's checks start and given back
	// when they have finished: the session's throttle on checks, which a
	// child's build or test run takes too, so the person's run and a child's
	// never load the machine at once. False is a run given up before a slot
	// came free, which ends cancelled. A run under a context marked by
	// WithSlotHeld takes none, because its caller already holds one. Set
	// before the first run and never reassigned, as Observe is.
	// See docs/capabilities/subagents.md#what-they-share.
	Slot func(ctx context.Context) (release func(), ok bool)
	// Flakes records a flake in the checkout's ledger and answers how many
	// times the same check had flaked there before it, which the check
	// carries as FlakedBefore; nil records nothing. It answers a count and
	// never an error, because a ledger that cannot be written is the
	// ledger's problem and never the verdict's: the hook drops what it
	// could not record. Set before the first run and never reassigned, as
	// Observe is.
	// See docs/capabilities/testing.md#a-flake-is-counted-where-it-happened.
	Flakes FlakeFunc
	// Changed names the files a scoped check is scoped to, from the root of
	// the repository; nil reads the dirty tree, which is what a turn that
	// has not committed has changed.
	Changed func() []string

	mu sync.Mutex
	// scrub rewrites a check's captured output before any of it is kept;
	// nil keeps what the check printed. Guarded because a suite runs its
	// checks on several goroutines at once and this is installed on the
	// one that builds the session.
	scrub   func(string) string
	running string // suite of the in-flight run, "" when idle
	last    *Result
	// stop and landed belong to the background run Start launched: stop
	// cancels it, and landed is closed once its result is kept. Both are nil
	// when no such run is in flight.
	stop   context.CancelFunc
	landed chan struct{}
}

// Config is the workspace's quality config as this runner reads it: fresh
// each time, through Accept.
func (r *Runner) Config() (Config, error) { return loadConfig(r.Workspace, r.Accept) }

// SetScrub installs the rewrite a check's captured output goes through
// before either copy of it is taken: before the evidence hook stores the
// whole capture as a file that outlives the session by a week, and before
// the inline excerpt a failing check contributes to the formatted result.
// Checks run with this process's own environment — that is how a check
// finds its toolchain — so a linter that echoes its configuration or a test
// that dumps the environment prints the session's secrets with it. Nothing
// between the check and the store scrubs them on its behalf: the evidence
// hook writes the store directly, and the excerpt reaches the screen
// without a tool result going past the executor chain.
//
// It is a function and not a vault so this package needs to know nothing
// about what a secret is. Nil is a session with no secrets and keeps what
// the check printed. Safe on a nil Runner.
// See docs/capabilities/secrets.md#the-value-is-scrubbed-at-every-door.
func (r *Runner) SetScrub(scrub func(string) string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.scrub = scrub
	r.mu.Unlock()
}

// Run executes a suite to completion and returns its result. Only the
// returned error means "no result": a second run while one is in flight.
func (r *Runner) Run(ctx context.Context, suite string) (*Result, error) {
	suite = orDefault(suite)
	if err := r.begin(suite); err != nil {
		return nil, err
	}
	res := r.execute(ctx, suite)
	r.finish(res)
	return res, nil
}

// Start launches a suite in the background for /gate run and returns the
// status line to show; /gate result reports the verdict once it lands.
func (r *Runner) Start(suite string) string {
	suite = orDefault(suite)
	if err := r.begin(suite); err != nil {
		return "Error: " + err.Error()
	}
	ctx, cancel := context.WithCancel(context.Background())
	landed := make(chan struct{})
	r.mu.Lock()
	r.stop, r.landed = cancel, landed
	r.mu.Unlock()
	go func() {
		defer close(landed)
		defer cancel()
		r.finish(r.execute(ctx, suite))
	}()
	return fmt.Sprintf("Running quality gate suite %q in the background — check /gate result for the verdict.", suite)
}

// stopGrace bounds how long Stop waits for a cancelled run to land: its
// checks' process groups are killed outright, so this is the wait for the
// kill, never for the suite.
const stopGrace = 5 * time.Second

// Stop cancels the background run /gate run started and waits, bounded by
// stopGrace, for its checks to be killed. A session that is leaving calls it:
// the process exits right after, and a cancel that was only asked for would
// leave the build running on with nobody to see it end. Idle, it does
// nothing. Safe on a nil Runner.
func (r *Runner) Stop() {
	if r == nil {
		return
	}
	r.mu.Lock()
	stop, landed := r.stop, r.landed
	r.mu.Unlock()
	if stop == nil {
		return
	}
	stop()
	select {
	case <-landed:
	case <-time.After(stopGrace):
	}
}

// Status reports the in-flight run or the latest result, re-fingerprinting
// the tree so a result over a changed tree reports stale.
func (r *Runner) Status() string {
	text, _ := r.status()
	return text
}

// status is Status with the value its text carries when it is a gate result:
// nil for the sentences that are not one.
func (r *Runner) status() (string, json.RawMessage) {
	r.mu.Lock()
	running, last := r.running, r.last
	r.mu.Unlock()
	if running != "" {
		return fmt.Sprintf("A gate run (suite %q) is in progress; ask again shortly.", running), nil
	}
	if last == nil {
		return "No gate runs this session yet. Suites are defined in " + ConfigRelPath + ".", nil
	}
	fp := TakeFingerprint(r.Workspace)
	return last.Format(fp), last.Summary(fp).Value()
}

// slotHeldKey marks a context whose caller holds a check slot already.
type slotHeldKey struct{}

// WithSlotHeld marks ctx as belonging to a caller that has already taken one
// of the session's check slots, so a run under it does not wait for a second.
func WithSlotHeld(ctx context.Context) context.Context {
	return context.WithValue(ctx, slotHeldKey{}, true)
}

func slotHeld(ctx context.Context) bool {
	held, _ := ctx.Value(slotHeldKey{}).(bool)
	return held
}

func orDefault(suite string) string {
	if strings.TrimSpace(suite) == "" {
		return DefaultSuite
	}
	return suite
}

func (r *Runner) begin(suite string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.running != "" {
		return fmt.Errorf("a gate run (suite %q) is already in progress", r.running)
	}
	r.running = suite
	return nil
}

func (r *Runner) finish(res *Result) {
	r.mu.Lock()
	r.last = res
	r.running = ""
	r.mu.Unlock()
	// Outside the lock: recording is somebody else's write, and holding the
	// runner's lock across it would let a slow store block the next run.
	if r.Observe != nil {
		// A name that did not resolve in the trusted config is not handed
		// over at all. The result still carries it, because the caller
		// asked for it by that name and the message back has to say so;
		// the record gets nothing rather than the model's own text.
		suite := res.Suite
		if !res.Trusted {
			suite = ""
		}
		r.Observe(suite, res.Verdict)
	}
}

// execute runs one suite: config loaded fresh, every executable and wrap
// resolved before anything runs (so a broken setup blocks instead of half
// running), checks bounded by time/output/concurrency ceilings.
func (r *Runner) execute(ctx context.Context, suiteName string) *Result {
	start := time.Now()
	res := &Result{Suite: suiteName}
	blocked := func(reason string) *Result {
		res.Verdict = VerdictBlocked
		res.Reason = reason
		res.Fingerprint = TakeFingerprint(r.Workspace)
		res.Duration = time.Since(start)
		return res
	}

	cfg, err := r.Config()
	if err != nil {
		if os.IsNotExist(err) {
			res.Unconfigured = true
			// The refusal names the built-in skill that carries the file's
			// shape, so the model asked to add a gate loads it rather than
			// searching the disk for an example. The leading words stay:
			// callers read "no quality config".
			// See docs/capabilities/skills.md#shhh-carries-skills-of-its-own.
			return blocked("no quality config: define named suites in " + ConfigRelPath + " — the " + gateSkill + " skill has the shape and a starter")
		}
		return blocked("invalid quality config: " + err.Error())
	}
	suite, ok := cfg.Suites[suiteName]
	if !ok {
		return blocked(fmt.Sprintf("unknown suite %q (available: %s)", suiteName, strings.Join(cfg.SuiteNames(), ", ")))
	}
	res.Trusted = true
	res.Contained = r.containDescription(suite.AllowWrite)
	if suite.RequireContainment && r.Wrap == nil {
		return blocked("suite requires containment, but no containment mechanism is available")
	}

	timeout := DefaultCheckTimeout
	if suite.TimeoutSeconds > 0 {
		timeout = time.Duration(suite.TimeoutSeconds) * time.Second
	}

	argvs := make([][]string, len(suite.Checks))
	paths := make([]string, len(suite.Checks))
	for i, check := range suite.Checks {
		path, err := r.resolve(r.Workspace, check.Exe)
		if err != nil {
			return blocked(fmt.Sprintf("check %q: %v", check.Name, err))
		}
		paths[i] = path
		// A scoped check is wrapped here over the whole module, which is
		// what proves the wrap works before anything runs; it is wrapped
		// again with its packages once they are known.
		argv := append([]string{path}, wholeModuleScope().expand(check.Args)...)
		if r.Wrap != nil {
			if argv, err = r.Wrap(argv, suite.AllowWrite); err != nil {
				return blocked(fmt.Sprintf("check %q: containment failed: %v", check.Name, err))
			}
		}
		argvs[i] = argv
	}

	if r.Slot != nil && !slotHeld(ctx) {
		release, ok := r.Slot(ctx)
		if !ok {
			res.Verdict = VerdictCancelled
			res.Reason = "the run was cancelled while it waited for a check slot"
			res.Fingerprint = TakeFingerprint(r.Workspace)
			res.Duration = time.Since(start)
			return res
		}
		defer release()
	}

	before := TakeFingerprint(r.Workspace)
	res.Checks = make([]CheckResult, len(suite.Checks))
	var first, rest []int
	for i, check := range suite.Checks {
		if check.scoped() {
			first = append(first, i)
		} else {
			rest = append(rest, i)
		}
	}
	sem := make(chan struct{}, cfg.effectiveParallel())
	scopes := make([]scope, len(suite.Checks))
	run := func(idx []int) {
		var wg sync.WaitGroup
		for _, i := range idx {
			wg.Add(1)
			go func(i int, check Check) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				res.Checks[i] = r.runCheck(ctx, r.Workspace, suiteName, check, argvs[i], timeout)
				res.Checks[i].Scope = scopes[i].label
			}(i, suite.Checks[i])
		}
		wg.Wait()
	}
	if len(first) > 0 {
		// Scoped checks run alone and first: the point of them is a verdict
		// in seconds, which a smaller run beside the whole suite would not
		// give. The scope is read once, so every scoped check is about the
		// same packages.
		sc := r.changedScope(ctx, timeout)
		var runnable []int
		for _, i := range first {
			scopes[i] = sc
			argv := append([]string{paths[i]}, sc.expand(suite.Checks[i].Args)...)
			if r.Wrap != nil {
				var err error
				if argv, err = r.Wrap(argv, suite.AllowWrite); err != nil {
					res.Checks[i] = CheckResult{Name: suite.Checks[i].Name, Command: commandOf(suite.Checks[i]),
						Err: "containment failed: " + err.Error(), Scope: sc.label}
					continue
				}
			}
			argvs[i] = argv
			runnable = append(runnable, i)
		}
		run(runnable)
		r.rerunFailed(ctx, suiteName, suite, argvs, timeout, before, res.Checks)
		if failedAmong(first, res.Checks) {
			reason := NotRunScoped
			if ctx.Err() != nil {
				reason = "the run was cancelled before it started"
			}
			for _, i := range rest {
				res.Checks[i] = CheckResult{Name: suite.Checks[i].Name, Command: commandOf(suite.Checks[i]), NotRun: reason}
			}
			rest = nil
		}
	}
	run(rest)
	r.rerunFailed(ctx, suiteName, suite, argvs, timeout, before, res.Checks)

	res.Fingerprint = TakeFingerprint(r.Workspace)
	res.ChangedDuringRun = before != res.Fingerprint
	res.Duration = time.Since(start)

	switch {
	case ctx.Err() != nil:
		res.Verdict = VerdictCancelled
		res.Reason = "the run was cancelled before completing"
	case anyErrored(res.Checks):
		res.Verdict = VerdictBlocked
		res.Reason = firstError(res.Checks)
	case anyFailed(res.Checks):
		res.Verdict = VerdictFail
		if reason := refusedReason(res.Checks); reason != "" {
			res.Verdict = VerdictBlocked
			res.Reason = reason
		}
	default:
		res.Verdict = VerdictPass
	}
	return res
}

// rerunFailed runs each check that exited non-zero once more, one at a time
// and with nothing else of the suite running, so a check that failed under
// the load of its siblings is given the run it did not get. A pass on the
// rerun marks the first result Flaked and makes it a pass; a second failure
// leaves the first result exactly as it was.
//
// It never lowers the bar. A check that timed out or did not start is not
// rerun. Nothing is rerun when the tree moved while the suite ran, because
// the rerun would then be a verdict about a different tree; the caller
// fingerprints again after this returns, so a tree that moves during a rerun
// still makes the whole result stale.
// See docs/capabilities/testing.md#how-do-quality-gates-stay-repeatable.
func (r *Runner) rerunFailed(ctx context.Context, suiteName string, suite Suite, argvs [][]string, timeout time.Duration, before Fingerprint, checks []CheckResult) {
	if suite.Reruns() < 1 || ctx.Err() != nil {
		return
	}
	var failed []int
	for i, c := range checks {
		if c.Err == "" && !c.TimedOut && c.ExitCode != 0 {
			failed = append(failed, i)
		}
	}
	if len(failed) == 0 || TakeFingerprint(r.Workspace) != before {
		return
	}
	for _, i := range failed {
		if ctx.Err() != nil {
			return
		}
		again := r.spawnCheck(ctx, r.Workspace, suiteName, suite.Checks[i], argvs[i], timeout, false)
		if !again.OK() {
			continue
		}
		c := &checks[i]
		first := c.ExitCode
		c.ExitCode, c.Flaked, c.RerunDuration, c.Skips = 0, true, again.Duration, again.Skips
		if r.Flakes != nil {
			c.FlakedBefore = max(r.Flakes(Flake{Suite: suiteName, Check: c.Name, Command: c.Command, FirstExit: first}), 0)
		}
	}
}

// runCheck spawns one check with its timeout and output ceilings, storing the
// bounded capture as evidence and keeping an inline tail excerpt. dir is where
// it runs: the workspace for a suite's check, and the tree being regenerated
// for a generator.
func (r *Runner) runCheck(ctx context.Context, dir, suite string, check Check, argv []string, timeout time.Duration) CheckResult {
	return r.spawnCheck(ctx, dir, suite, check, argv, timeout, true)
}

// spawnCheck is runCheck, with store false for a rerun: whichever way a
// rerun goes the first run's result is the one kept, evidence included, so
// a capture of the rerun would be an entry nothing points at.
func (r *Runner) spawnCheck(ctx context.Context, dir, suite string, check Check, argv []string, timeout time.Duration, store bool) CheckResult {
	cr := CheckResult{
		Name:    check.Name,
		Command: strings.Join(append([]string{check.Exe}, check.Args...), " "),
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	out := &boundedWriter{limit: MaxCaptureBytes}
	cmd := exec.CommandContext(cctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Stdout = out
	cmd.Stderr = out
	// A killed check can leave children holding the output pipes; give up on
	// them after a grace period instead of wedging the run.
	cmd.WaitDelay = 2 * time.Second

	start := time.Now()
	// The check leads a process group of its own and a timeout kills the
	// group: a check is usually a build or a test runner, and the work is
	// what it started. Killing the leader alone released the slot with that
	// work still running under it. On Windows there is no group, and this
	// stays the single-process kill it always was.
	var err error
	if r.StopArgv != nil {
		err = runner.RunGroupedAttached(cmd, r.StopArgv(argv))
	} else {
		err = runner.RunGrouped(cmd)
	}
	cr.Duration = time.Since(start)

	switch {
	case err == nil:
	case errors.Is(cctx.Err(), context.DeadlineExceeded):
		cr.TimedOut = true
	default:
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			cr.ExitCode = exitErr.ExitCode()
		} else {
			cr.Err = err.Error() // spawn failure: the check never ran
		}
	}

	captured := out.String()
	// One pass over the whole capture, before either copy is taken, so the
	// file in the store and the excerpt /gate result prints say the same
	// thing. It runs here rather than on each of the check's writes
	// because the capture is read once at the end: a value split across two
	// writes is caught whole here, where a per-write scrub would leave it
	// to the fragment rule.
	r.mu.Lock()
	scrub := r.scrub
	r.mu.Unlock()
	if scrub != nil {
		captured = scrub(captured)
	}
	if r.Refusals != nil {
		if s, hosts := r.Refusals(argv); s != "" {
			captured = strings.TrimRight(captured, "\n") + "\n" + s + "\n"
			cr.Refused = hosts
		}
	}
	if store && r.Evidence != nil && captured != "" {
		if id, err := r.Evidence(ToolName+":"+suite+":"+check.Name, []byte(captured)); err == nil {
			cr.EvidenceID = id
		}
	}
	skips, rest := splitSkips(captured)
	cr.Skips = skips
	cr.Output = Excerpt(rest, MaxInlineBytes)
	return cr
}

// commandOf is a check's command line as the result words it: the argv as
// written, placeholder and all, so the line does not change with the change.
func commandOf(c Check) string {
	return strings.Join(append([]string{c.Exe}, c.Args...), " ")
}

// failedAmong reports whether any of the checks at idx did not pass.
func failedAmong(idx []int, checks []CheckResult) bool {
	for _, i := range idx {
		if !checks[i].OK() {
			return true
		}
	}
	return false
}

func anyErrored(checks []CheckResult) bool {
	for _, c := range checks {
		if c.Err != "" {
			return true
		}
	}
	return false
}

func firstError(checks []CheckResult) string {
	for _, c := range checks {
		if c.Err != "" {
			return fmt.Sprintf("check %q did not run: %s", c.Name, c.Err)
		}
	}
	return ""
}

// refusedReason is why a run in which every failed check was refused a host
// is blocked, and "" for any other run: a check that failed without a
// refusal failed on the tree, and the run is then a failure whatever else
// was refused. A check that was refused and still passed does not count.
// Where the host is the Go module proxy, it says what lets the check run.
func refusedReason(checks []CheckResult) string {
	var first *CheckResult
	var hosts []string
	for i, c := range checks {
		if c.OK() || c.NotRun != "" {
			continue
		}
		if len(c.Refused) == 0 {
			return ""
		}
		if first == nil {
			first = &checks[i]
		}
		for _, h := range c.Refused {
			if !slices.Contains(hosts, h) {
				hosts = append(hosts, h)
			}
		}
	}
	if first == nil {
		return ""
	}
	reason := fmt.Sprintf("check %q failed after the session's network policy refused it %s: this says nothing about the tree",
		first.Name, strings.Join(hosts, ", "))
	if slices.ContainsFunc(hosts, func(h string) bool { return strings.HasSuffix(h, "golang.org") }) {
		reason += "; the Go modules it needs are not on this machine, and they are fetched once with the network open (go mod download), by the person or by a command they approve"
	} else {
		reason += "; it needs that host reachable, which the person has to allow"
	}
	return reason
}

func anyFailed(checks []CheckResult) bool {
	for _, c := range checks {
		if !c.OK() {
			return true
		}
	}
	return false
}

func (r *Runner) containDescription(allowWrite bool) string {
	if r.Wrap == nil {
		return "unconfined (no containment mechanism available)"
	}
	mech := r.Mechanism
	if mech == "" {
		mech = "contained"
	}
	if r.StopArgv != nil {
		// An exec cannot narrow the container's one mount, so allow_write
		// changes nothing here and the words do not pretend it does.
		return mech + ", workspace writable (the container mounts it so)"
	}
	if allowWrite {
		return mech + ", workspace writable (suite allow_write)"
	}
	return mech + ", read-only workspace"
}

// resolve is resolveExe for a runner whose checks may run elsewhere. A check
// in a container is found by the container: a bare name stays a name for its
// PATH, which is the image's, and a path stays as written, relative to the
// workspace, the directory the exec starts in. A path is still looked for
// here, since the workspace is the same tree on both sides of the mount.
func (r *Runner) resolve(workspace, exe string) (string, error) {
	if r.StopArgv == nil {
		return resolveExe(workspace, exe)
	}
	if strings.ContainsRune(exe, os.PathSeparator) {
		if _, err := resolveExe(workspace, exe); err != nil {
			return "", err
		}
	}
	return exe, nil
}

// resolveExe resolves a check's executable: a bare name against PATH, a path
// against the workspace root. Resolution happens before any check runs, so a
// missing binary blocks the run cleanly.
func resolveExe(workspace, exe string) (string, error) {
	if strings.ContainsRune(exe, os.PathSeparator) {
		path := exe
		if !filepath.IsAbs(path) {
			path = filepath.Join(workspace, path)
		}
		if _, err := os.Stat(path); err != nil {
			return "", fmt.Errorf("executable %s not found", path)
		}
		return path, nil
	}
	path, err := exec.LookPath(exe)
	if err != nil {
		return "", fmt.Errorf("executable %q not found on PATH", exe)
	}
	return path, nil
}

// Excerpt bounds a whole captured output to max bytes in boundedWriter's
// shape: the head, a line saying how much is missing, and the tail.
//
// Both ends are kept because both ends are where a reader looks. A compiler
// or a linter says what is wrong first and stops; a test run says it first
// and counts it last. An excerpt that keeps only the tail hands a
// remediation turn the count and none of the failures, which is the one
// shape of evidence that reads as complete and is not.
//
// It is the whole-string form of what boundedWriter does as a stream, so a
// check's output and a command's output are cut the same way and say the
// same thing about the cut.
func Excerpt(s string, max int) string {
	if len(s) <= max {
		return s
	}
	if max <= elisionRoom {
		// Too small to say anything about what was cut, but a bound that
		// hands back the whole string is not a bound: what fits, fits.
		return wholeLinesHead(s[:max])
	}
	// The line that says what fell out is part of what the caller asked to
	// be bounded by, so the two ends are cut to leave room for it: a bound
	// that the sentence about the bound pushes past is not one.
	budget := max - elisionRoom
	headMax := budget / 4
	head := wholeLinesHead(s[:headMax])
	tail := wholeLinesTail(s[len(s)-(budget-headMax):])
	return headTail([]byte(head), []byte(tail), int64(len(s)-len(head)-len(tail)))
}

// elisionRoom is what headTail's own line costs at its widest, the two line
// breaks around it included — the count in it is a byte count, and no
// capture this reads is near a petabyte.
const elisionRoom = 64

// wholeLinesHead drops a partial last line, so the head ends where a line
// does; a head with no line break at all is kept as it is rather than
// dropped whole.
func wholeLinesHead(s string) string {
	if i := strings.LastIndexByte(s, '\n'); i > 0 {
		return s[:i]
	}
	return s
}

// wholeLinesTail drops a partial first line, on the same terms.
func wholeLinesTail(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 && i < len(s)-1 {
		return s[i+1:]
	}
	return s
}

// headTail is the two ends with the count of what fell between them, in the
// sentence a command's own output is cut with (tools.OmissionNotice). It
// names nowhere for the middle: the check's line in the verdict already names
// the evidence entry holding the whole capture.
func headTail(head, tail []byte, elided int64) string {
	if elided <= 0 {
		return string(head) + string(tail)
	}
	return string(head) + "\n" + tools.OmissionNotice(elided, "") + "\n" + string(tail)
}

// boundedWriter keeps the head and a rolling tail of a stream within a byte
// budget, so a chatty check cannot balloon memory while the ends — where
// build errors and test summaries live — survive.
type boundedWriter struct {
	mu    sync.Mutex
	limit int
	head  []byte
	tail  []byte
	total int64
}

func (w *boundedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := len(p)
	w.total += int64(n)
	headMax := w.limit / 4
	if len(w.head) < headMax {
		take := min(headMax-len(w.head), len(p))
		w.head = append(w.head, p[:take]...)
		p = p[take:]
	}
	if len(p) > 0 {
		tailMax := w.limit - headMax
		w.tail = append(w.tail, p...)
		if len(w.tail) > 2*tailMax {
			w.tail = append(w.tail[:0], w.tail[len(w.tail)-tailMax:]...)
		}
	}
	return n, nil
}

func (w *boundedWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	tail := w.tail
	if tailMax := w.limit - w.limit/4; len(tail) > tailMax {
		tail = tail[len(tail)-tailMax:]
	}
	return headTail(w.head, tail, w.total-int64(len(w.head)+len(tail)))
}
