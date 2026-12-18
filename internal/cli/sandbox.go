package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/rfizzle/shhh/internal/cli/doctor"

	"github.com/rfizzle/shhh/internal/cli/report"
	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/logs"
	"github.com/rfizzle/shhh/internal/observe"
	"github.com/rfizzle/shhh/internal/process"
	"github.com/rfizzle/shhh/internal/project"
	"github.com/rfizzle/shhh/internal/quality"
	"github.com/rfizzle/shhh/internal/runner"
	"github.com/rfizzle/shhh/internal/sandbox"
	"github.com/rfizzle/shhh/internal/scope"
	"github.com/rfizzle/shhh/internal/scope/mask"
	"github.com/rfizzle/shhh/internal/tools"
	"github.com/rfizzle/shhh/internal/ui/chat"
)

// sandboxPolicy builds the session containment policy: workspace is
// the current directory, profile and extensions come from config, and the
// working scope's directories join the write grants — a directory the
// user has said is part of the work is one contained commands may write to,
// which is the whole point of having said so.
func sandboxPolicy(cfg config.Config, scopeDirs ...string) (sandbox.Policy, error) {
	profile, err := sandbox.ParseProfile(cfg.Sandbox.Profile)
	if err != nil {
		return sandbox.Policy{}, fmt.Errorf("config sandbox.profile: %w", err)
	}
	hosts, err := sandbox.ParseHosts(cfg.Sandbox.AllowHosts)
	if err != nil {
		return sandbox.Policy{}, fmt.Errorf("config sandbox.allow_hosts: %w", err)
	}
	ws, err := os.Getwd()
	if err != nil {
		return sandbox.Policy{}, err
	}
	// The in-process readers refuse the same mask a contained command is
	// given, the person's additions included, so the setting is handed to
	// the one place both read.
	mask.SetDenyExtra(cfg.Sandbox.DenyExtra)
	write := append(append([]string{}, cfg.Sandbox.WriteExtra...), scopeDirs...)
	return sandbox.Policy{
		Workspace:  ws,
		Profile:    profile,
		AllowHosts: hosts,
		DenyExtra:  cfg.Sandbox.DenyExtra,
		WriteExtra: write,
		// The environment goes in with the paths, from the one place that
		// builds a policy, because every command path resolves through here:
		// a sub-agent's command, the quality gate's check and a process
		// start would each otherwise decide separately what a contained
		// command may carry, which is how they come to disagree. What a
		// command gets is the session's own set — the vault's values
		// included — narrowed by the sandbox's allowlist, and the vault's
		// names are on that allowlist because the person named them.
		Env:         runner.Environ(),
		SecretNames: runner.SessionEnvNames(),
	}, nil
}

// logUnconfined writes down a session whose commands are not contained. The
// status line and the approval card both say so at the time, and neither is
// there afterwards: a run left alone overnight, or a headless one in CI, ends
// with the profile named in a config file and nothing anywhere saying it was
// never in force
// (docs/capabilities/configuration.md#a-failure-is-written-down).
//
// What is written is the profile that was asked for, which is a word from a
// closed set. The reason containment is unavailable is a sentence about this
// host — often naming the binary it looked for and where — and it is on the
// status line and in `shhh doctor`, where it is read by the person who can
// act on it rather than accumulated in a file two sessions share.
func logUnconfined(profile sandbox.Profile) {
	logs.Logger().Warn("commands run unconfined", "profile", string(profile))
}

// withRequiredContainment folds --require-sandbox into the resolved config,
// which is where every command path reads it afterwards: the session's own,
// a sub-agent's, and the headless approver's. It is the config rather than a
// value passed down because they are three different builders, and a flag
// carried to two of them is a flag the third silently ignores.
//
// The flag can only turn the setting on. There is no spelling of it that
// takes containment away, because a machine where nothing wraps a command is
// not a decision a command line should be able to make quietly.
func withRequiredContainment(cfg config.Config, flag bool) config.Config {
	if flag {
		on := true
		cfg.Sandbox.Require = &on
	}
	return cfg
}

// uncontainedRefusal is what a session that requires containment answers an
// assistant command with on a host that has none: why nothing is containing
// it, and the doctor's own fix for this platform. It is the doctor's wording
// rather than a second one because the reader is being told to go and install
// something, and two spellings of that instruction are two things to keep
// true.
//
// It reads as a tool result because that is where it lands: the model is the
// one that asked, and it can say what it was going to do instead.
// See docs/capabilities/containment.md#containment-can-be-required.
func uncontainedRefusal(avail sandbox.Availability) string {
	return refusalFor("this session requires", avail)
}

// writerUncontainedRefusal is the same refusal for a writer whose commands
// must be contained where the session's own need not be: the fix is the
// doctor's, and only the first sentence says whose requirement it is, so a
// session that runs its own commands unconfined is not told it required
// anything.
// See docs/capabilities/containment.md#containment-can-be-required.
func writerUncontainedRefusal(avail sandbox.Availability) string {
	return refusalFor("a writer's commands require", avail)
}

// refusalFor is a refusal's lead — whose requirement it is, then the clause
// the record files it by — with the host's reason and the doctor's fix under
// it. It is the one function that words a containment refusal, so the clause
// cannot fall out of one surface's refusals and leave them filed as
// something else.
func refusalFor(whose string, avail sandbox.Availability) string {
	var b strings.Builder
	b.WriteString("error: " + whose + " " + observe.ContainmentRequired + ": ")
	b.WriteString(avail.Detail)
	for _, line := range doctorSandbox(avail, sandbox.Policy{}, runtime.GOOS).Fix {
		b.WriteString("\n  " + line)
	}
	return b.String()
}

// buildContainment assembles the containment setup agent sessions run
// commands through: a wrapped runner when a mechanism is available, plus the
// status line and doctor report either way. A wrap or spawn failure surfaces
// as the command's error result — a contained command never falls back to
// running bare. Session start also reconciles container-sandbox ownership
// records so crashed sessions' containers get reaped.
//
// The process supervisor is handed the same mechanism here rather than
// wiring its own: a start is the session's other way of spawning a command,
// and one command path deciding containment separately from the other is how
// they come to disagree. sup may be nil — a session without the process
// tool.
func buildContainment(cfg config.Config, sc *scope.Scope, sup *process.Supervisor) (chat.Containment, error) {
	return buildContainmentFor(cfg, sc, sup, true)
}

// buildContainmentFor is buildContainment for a session with a person at a
// card or without one (person false: a scripted or served run), which is
// what a refused host's sentence tells the model it can do about it.
func buildContainmentFor(cfg config.Config, sc *scope.Scope, sup *process.Supervisor, person bool) (chat.Containment, error) {
	// The policy is rebuilt per command rather than captured once: the
	// working scope grows mid-session, and a closure holding the
	// policy it was built with would keep refusing writes to a directory the
	// user has since granted.
	policyNow := func() (sandbox.Policy, error) { return sandboxPolicy(cfg, sc.Beyond()...) }
	policy, err := policyNow()
	if err != nil {
		return chat.Containment{}, err
	}
	reconcileOwnedSandboxes()
	avail := sandbox.Detect()
	c := chat.Containment{
		Report:  sandbox.Report(avail, withAutoNet(cfg, policy), runningProcesses(sup)),
		Manage:  sandboxManage(cfg, sc, sup),
		Writers: writerContainment(cfg, avail).line(),
		Now:     func() string { return sandboxReportOn(avail, cfg, sc, sup) },
	}
	if !avail.OK {
		c.Status = "unconfined — " + avail.Detail
		c.Detail = avail.Detail
		// Nothing wraps the command, so nothing restricts what it reaches:
		// the approval card says so rather than reporting the profile's
		// answer, which is not in force.
		c.Network = true
		if cfg.SandboxRequired() {
			c.Refusal = uncontainedRefusal(avail)
		}
		// The read-only modes require it unless the file says false, and a
		// session changes mode, so this is held beside Refusal and chosen by
		// the mode at the time of the call.
		if cfg.SandboxRequiredIn(true) {
			c.ReadOnlyRefusal = uncontainedRefusal(avail)
		}
		logUnconfined(policy.Profile)
		c.Toolchain = toolchainCard(openToolchain(), cfg, avail, c.Refusal)
		return c, nil
	}
	c.Status = fmt.Sprintf("contained: %s (%s profile)", avail.Mechanism, policy.Profile)
	c.Mechanism, c.Profile, c.Required = avail.Mechanism, string(policy.Profile), cfg.SandboxRequired()
	c.Network = policy.Profile != sandbox.ProfileWorkspaceNetless
	c.GitStore = sandbox.GitStoreWords(avail, policy)
	if c.Network && sandbox.HoldsHosts(avail.Mechanism) {
		// The list the wrap will hold, so the card and the prompt name the
		// hosts in force rather than calling the network open.
		c.Hosts = policy.AllowHosts
	}
	wrap := func(command string) ([]string, error) {
		p, err := policyNow()
		if err != nil {
			return nil, err
		}
		return sandbox.Wrap(avail, p, command)
	}
	// A start runs the same argv the runner would have run, in a directory
	// the supervisor has already contained to the workspace, so the wrap is
	// WrapArgv with that directory as the policy's cwd — a mechanism that
	// chdirs uses it, and a policy resolved against shhh's own working
	// directory would put the process somewhere the model did not ask for.
	//
	// The start's own env goes into the policy for the same reason the
	// directory does: the mechanism rebuilds the environment from the
	// allowlist, so a pair left on the spawn is cleared before the command
	// sees it. The extras widen that allowlist by name, which is the
	// mechanism a declared secret already uses.
	if sup != nil {
		sup.SetContainment(process.Containment{
			Mechanism:            avail.Mechanism,
			InterruptEndsWrapper: avail.InterruptEndsWrapper(),
			Wrap: func(dir string, argv, env []string) ([]string, []string, error) {
				p, err := policyNow()
				if err != nil {
					return nil, nil, err
				}
				p.Cwd = dir
				// A start is the assistant's command too, so it takes auto
				// mode's network; it carries no token, since nothing reads
				// a result of it the way a command's is read.
				wrapped, err := sandbox.WrapArgv(avail, withAutoNet(cfg, p).WithEnv(env), argv)
				return wrapped, nil, err
			},
		})
	}
	c.Wrap = wrap
	// A wrap that cannot be built is a command that never started, and the
	// result says which prerequisite it was missing rather than composing a
	// prefix into the output: the row reads the category off the result, and
	// an exit code of -1 is not one (runner.WrapFailure). The session's
	// commands run in this process's own directory, which is the one "" asks
	// after.
	// See docs/capabilities/containment.md#a-command-that-never-started-names-what-it-needed.
	//
	// The assistant's commands take auto mode's network (autonet.go); a hook
	// through Wrap is the person's own command and does not.
	if sandbox.AutoListed(avail, withAutoNet(cfg, policy)) {
		c.Net = commandNet
	}
	c.Run = func(ctx context.Context, command string) tools.ExecResult {
		p, err := policyNow()
		if err != nil {
			return runner.WrapFailure("", err)
		}
		return runAutoNet(cfg, avail, p, "", command, person, func(argv []string) tools.ExecResult {
			return runner.RunCaptureArgvInResult(ctx, "", command, argv)
		})
	}
	c.TailRun = func(ctx context.Context, command string, onLine func(string)) tools.ExecResult {
		p, err := policyNow()
		if err != nil {
			return runner.WrapFailure("", err)
		}
		return runAutoNet(cfg, avail, p, "", command, person, func(argv []string) tools.ExecResult {
			return runner.RunCaptureArgvTailResult(ctx, command, argv, onLine)
		})
	}
	// The checkout's declared tools, and the install behind the card that
	// offers them, under the containment just resolved (toolchain.go).
	c.Toolchain = toolchainCard(openToolchain(), cfg, avail, c.Refusal)
	return c, nil
}

// readContained reads a contained command's ending for the one failure that
// is the mechanism's rather than the command's: a shell it could not exec
// inside the sandbox. The mechanism started, so the result is a process that
// exited, and without this a missing shell is a command that ran and failed
// the moment containment is on — where the bare spawn names it.
// See docs/capabilities/containment.md#a-command-that-never-started-names-what-it-needed.
func readContained(mechanism string, result tools.ExecResult) tools.ExecResult {
	if result.Outcome != tools.ExecExited {
		return result
	}
	if detail, ok := sandbox.ShellNotStarted(mechanism, result.Output, result.ExitCode); ok {
		return runner.ShellUnstarted(detail)
	}
	return result
}

// reconcileOwnedSandboxes reaps expired sandbox containers and drops records
// for vanished ones. Best-effort and quiet: it only does work when ownership
// records exist, and problems stay visible through /sandbox rather than
// blocking session start.
func reconcileOwnedSandboxes() {
	store, err := sandbox.OpenStore()
	if err != nil {
		return
	}
	if recs, err := store.List(); err != nil || len(recs) == 0 {
		return
	}
	sandbox.Reconcile(context.Background(), store, time.Now().UTC())
}

// sandboxImageFor is the image a container sandbox runs: the one the person
// configured, else the one released with this binary. The binary's image is a
// fallback and never a rewrite, so a configured image and an allowlist keep
// meaning exactly what they said — an allowlist that does not list the
// released image refuses it like any other.
// See docs/capabilities/containment.md#the-sandbox-image-ships-with-the-binary.
func sandboxImageFor(cfg config.Config) string {
	if cfg.Sandbox.ContainerImage != "" {
		return cfg.Sandbox.ContainerImage
	}
	if sandboxImage != "" {
		return sandboxImage
	}
	// A go install build has no linked digest; its version tag names the
	// image the release pushed. A tag is not digest-pinned, so the image
	// policy still refuses it and the doctor says so.
	return fallbackImage()
}

// containerSpec builds the sandbox-container spec from config over
// workspace, the one directory the container mounts; the netless
// containment profile also removes the container's network.
func containerSpec(cfg config.Config, workspace string) (sandbox.ContainerSpec, error) {
	profile, err := sandbox.ParseProfile(cfg.Sandbox.Profile)
	if err != nil {
		return sandbox.ContainerSpec{}, fmt.Errorf("config sandbox.profile: %w", err)
	}
	return sandbox.ContainerSpec{
		Image:     sandboxImageFor(cfg),
		Workspace: workspace,
		Network:   profile != sandbox.ProfileWorkspaceNetless,
		Memory:    cfg.Sandbox.ContainerMemory,
		CPUs:      cfg.Sandbox.ContainerCPUs,
		PidsLimit: cfg.Sandbox.ContainerPids,
		TTL:       time.Duration(cfg.Sandbox.ContainerTTLHours) * time.Hour,
	}, nil
}

// sandboxMechanism is what the chip, the card and /status call a container
// sandbox, and sandboxSaid what the model is told it is.
const (
	sandboxMechanism = chat.ContainerSandbox
	sandboxSaid      = "a disposable container"
)

// sandboxContainment creates the disposable container a sandbox session's
// commands run in, and answers the session's containment backed by it, with
// the cleanup that destroys it. `shhh code --sandbox` and `shhh code -p
// --sandbox` are both built on it.
//
// Any requirement it cannot verify — no engine, an unpinned or unlisted
// image, a required isolation level that cannot be met, a declaration that
// does not prepare, an image without the command helper — fails the build,
// and the session does not open: there is no falling back to the host's
// mechanism or to nothing. A person who asked for a container and was handed
// Seatbelt would be told one thing and given another.
// See docs/capabilities/containment.md#a-session-can-run-in-the-sandbox.
//
// What goes in is the session's commands, through the helper, attached so a
// cancel reaches them (runner.RunCaptureArgvInAttached), and a started
// process, through the same helper with the stream as its stdin, and the
// quality gate's checks, through the same helper too (containGate), and a hook,
// whose payload rides the stream and whose ceiling is the helper's (Wrap). A command at its ceiling goes to the supervisor as
// anywhere: what it holds is the exec client, and stopping the client stops
// the command through the stream.
// See docs/capabilities/containment.md#a-started-process-is-contained-too.
//
// What comes back beside the containment is its writers' half: a writer's
// copy of the checkout is outside the container's one mount, so each writer
// gets a container of its own from the same image and profile, and the
// cleanup removes those too.
// See docs/capabilities/containment.md#a-sandbox-writer-works-in-a-container-of-its-own.
func sandboxContainment(ctx context.Context, cfg config.Config, workspace string, sc *scope.Scope, sup *process.Supervisor, gate *quality.Runner) (_ chat.Containment, writers *writerBoxes, cleanup func(), err error) {
	profile, err := sandbox.ParseProfile(cfg.Sandbox.Profile)
	if err != nil {
		return chat.Containment{}, nil, nil, fmt.Errorf("config sandbox.profile: %w", err)
	}
	store, err := sandbox.OpenStore()
	if err != nil {
		return chat.Containment{}, nil, nil, err
	}
	sandbox.Reconcile(ctx, store, time.Now().UTC())

	eng := sandbox.DetectEngine(cfg.Sandbox.ContainerEngine)
	required := sandbox.IsolationContainer
	if s := cfg.Sandbox.RequireIsolation; s != "" {
		configured, err := sandbox.ParseIsolation(s)
		if err != nil {
			return chat.Containment{}, nil, nil, fmt.Errorf("config sandbox.require_isolation: %w", err)
		}
		if configured.Rank() > required.Rank() {
			required = configured
		}
	}
	if err := sandbox.VerifyIsolation(required, sandbox.Detect(), eng); err != nil {
		return chat.Containment{}, nil, nil, err
	}

	spec, err := containerSpec(cfg, workspace)
	if err != nil {
		return chat.Containment{}, nil, nil, err
	}
	if spec.Prepared, err = preparedImage(ctx, eng, spec, cfg.Sandbox.ImageAllowlist, store); err != nil {
		return chat.Containment{}, nil, nil, err
	}
	c, err := sandbox.CreateContainer(ctx, eng, spec, cfg.Sandbox.ImageAllowlist, store)
	if err != nil {
		return chat.Containment{}, nil, nil, err
	}
	writers = newWriterBoxes(cfg, eng, spec, store, profile, sup != nil)
	cleanup = func() {
		// The writers' containers go with the session's, by the same path:
		// a quit and a hang-up or termination both come here. They go side
		// by side with it rather than ahead of it, so a slow removal of a
		// writer's does not spend the bound a signal allows the session's.
		done := make(chan struct{})
		go func() {
			defer close(done)
			writers.close()
		}()
		defer func() { <-done }()
		// The parent ctx is usually done by cleanup time; destruction gets
		// its own bounded lifetime so the container never outlives the
		// session by accident (and the TTL reaper backstops a failure here).
		dctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		if err := sandbox.DestroyContainer(dctx, eng.Path, store, c.Record); err != nil {
			fmt.Fprintf(os.Stderr, "warning: sandbox %s not destroyed: %v (TTL reaping will retry)\n", c.Record.ID, err)
		}
	}
	// The helper is asked once, before anything runs: a container without
	// it would run a command whose cancel never reaches it, which is the
	// one thing a sandbox session is not allowed to be.
	if err := c.ProbeHelper(ctx); err != nil {
		cleanup()
		return chat.Containment{}, nil, nil, fmt.Errorf("the sandbox image %s cannot run this session's commands: %v; "+
			"use the image released with this shhh (leave sandbox.container_image unset), or an image built FROM it", spec.Image, err)
	}

	// The session's secrets cross by name, read when the command runs, as
	// the host's mechanisms read them: the vault can be answered mid-session.
	run := func(ctx context.Context, command string, onLine func(string)) tools.ExecResult {
		argv, err := c.HelperCommand(sandbox.HelperExec{Secrets: runner.SessionEnvNames()}, command)
		if err != nil {
			return runner.WrapFailure("", err)
		}
		if onLine == nil {
			return runner.RunCaptureArgvInAttached(ctx, "", command, argv, sandbox.StopArgv(argv))
		}
		return runner.RunCaptureArgvTailAttached(ctx, command, argv, sandbox.StopArgv(argv), onLine)
	}
	report := func() string { return sandboxSessionReport(c, spec, profile) }
	cont := chat.Containment{
		Run:     func(ctx context.Context, command string) tools.ExecResult { return run(ctx, command, nil) },
		TailRun: run,
		Status:  fmt.Sprintf("contained: %s (%s profile)", sandboxMechanism, profile),
		Report:  report(),
		Now:     report,
		// The container's network is the profile's switch and nothing
		// narrower: it holds no host list, so none is named.
		Mechanism: sandboxMechanism,
		Profile:   string(profile),
		Network:   spec.Network,
		Required:  cfg.SandboxRequired(),
		GitStore:  c.GitStoreWords(),
		Engine:    eng.Name,
		Image:     imageDigestWords(spec.Image),
		Detail:    doctor.JoinDetail(eng.Detail, "image "+shortImage(spec.Image)),
		Manage:    sandboxManage(cfg, sc, sup),
		Writers:   writers.words.line(),
		Toolchain: sandboxToolchain(ctx, c),
		// A hook is one more exec through the helper, with its payload on the
		// stream (--stdin=inherit). Its stdin is closed on purpose once the
		// payload is written, so the hang-up is ignored, and the ceiling is the
		// helper's own: a hook that outruns it does not outlive the client.
		// The second exec comes from the argv (hookExec).
		// See docs/capabilities/hooks.md#a-hook-is-a-command-like-any-other.
		Wrap: func(command string) ([]string, error) {
			wrapped, _, err := containedExec(c, sandbox.HelperExec{
				Secrets:      runner.SessionEnvNames(),
				Inherit:      true,
				IgnoreHangup: true,
				Timeout:      cfg.HookCeiling(),
			}, []string{"/bin/sh", "-c", command})
			return wrapped, err
		},
	}
	containGate(gate, c)
	if sup != nil {
		// A process is one more exec through the helper, with its stdin the
		// stream (--stdin=inherit): the supervisor's pipes are the client's,
		// so read and input work as they do for any process. Its wrap comes
		// with the second exec beside it, so the supervisor stops it as a
		// cancelled command is stopped: the stream hung up, the far end's
		// grace, then the second exec and the kill. Nothing names a pid in
		// the container.
		// See docs/capabilities/containment.md#a-started-process-is-contained-too.
		start := func(tty bool) func(dir string, argv, env []string) ([]string, []string, error) {
			return func(dir string, argv, env []string) ([]string, []string, error) {
				if len(argv) == 0 {
					return nil, nil, errors.New("nothing to run in the sandbox")
				}
				// The supervisor composed the host's shell around the
				// command, and the host's shell is not the image's: the
				// command text rides under /bin/sh, as every command of the
				// session does.
				return containedExec(c, sandbox.HelperExec{
					Dir:     dir,
					TTY:     tty,
					Secrets: runner.SessionEnvNames(),
					Env:     env,
					Inherit: true,
				}, []string{"/bin/sh", "-c", argv[len(argv)-1]})
			}
		}
		sup.SetContainment(process.Containment{
			Mechanism: sandboxMechanism,
			Wrap:      start(false),
			WrapTTY:   start(true),
		})
	}
	return cont, writers, cleanup, nil
}

// containedExec is the one path that runs a program through the session's
// containment: the engine argv that execs argv in the container under the
// helper, and the second exec that stops it where the stream's hang-up does
// not arrive (nil for an argv that is not one). A caller whose program is
// not a command line — a quality check, a hook — takes both from here and
// spawns the first attached (runner.RunGroupedAttached, or the capture forms
// with the stop), so no caller builds the helper's argv, or forgets its
// stop, a second way.
// See docs/capabilities/containment.md#a-cancelled-command-takes-its-children-with-it.
func containedExec(c sandbox.Container, e sandbox.HelperExec, argv []string) (wrapped, stop []string, err error) {
	wrapped, err = c.HelperArgv(e, argv)
	if err != nil {
		return nil, nil, err
	}
	return wrapped, sandbox.StopArgv(wrapped), nil
}

// gateGeneratorRefusal is what a generator the gate would run in a tree of
// its own is told in a sandbox session: the tree is outside the container's
// one mount, and an engine cannot add a mount to a container that is running.
const gateGeneratorRefusal = "a generator's tree is outside this session's container, which mounts only the workspace"

// containGate points the session's quality gate at the container, so a check
// execs where the session's commands do. Every check is wrapped through
// containedExec with the session's secrets crossing by name, and the runner
// is told its wrap is attached (StopArgv), which makes it hold the check's
// stdin open and stop it through the stream.
//
// The container mounts the workspace writable, and an exec cannot narrow a
// mount, so the allow_write a suite declares changes nothing here and the
// result says so (quality.Runner). A generator runs in a tree of its own,
// outside the one mount, and is refused rather than run on the host.
// See docs/capabilities/containment.md#a-sandboxs-checks-run-in-its-container.
func containGate(gate *quality.Runner, c sandbox.Container) {
	if gate == nil {
		return
	}
	gate.Mechanism = sandboxMechanism
	gate.Wrap = func(argv []string, _ bool) ([]string, error) {
		wrapped, _, err := containedExec(c, sandbox.HelperExec{Secrets: runner.SessionEnvNames()}, argv)
		return wrapped, err
	}
	gate.StopArgv = sandbox.StopArgv
	gate.WrapIn = func(string, []string) ([]string, error) {
		return nil, errors.New(gateGeneratorRefusal)
	}
}

// sandboxChildRefusal is what a sub-agent's command gets in a sandbox session
// where no container holds it: a child that changes nothing, which is given
// none, and a writer whose container was not made. Running it on the host
// instead would put the work nobody watches outside the containment the
// person asked for.
// See docs/capabilities/containment.md#a-sandbox-writer-works-in-a-container-of-its-own.
const sandboxChildRefusal = "error: this sub-agent's commands are refused in a sandbox session: only the session's own commands and a writer's run in a container, " +
	"and they do not run anywhere else. Leave the commands to the session or a writer, or run without --sandbox."

// sandboxCommandEnvironment is what the model is told its commands run under
// in a sandbox session: a disposable container, its profile and its network.
// A command at the ceiling is moved to the supervisor's processes, which run
// in the container too, wherever the session has a supervisor (backgrounds).
// See docs/capabilities/containment.md#the-model-is-told-what-its-commands-run-under.
func sandboxCommandEnvironment(c chat.Containment, cfg config.Config, backgrounds bool) commandEnvironment {
	return commandEnvironment{
		Mechanism:   sandboxSaid,
		Profile:     c.Profile,
		Network:     c.Network,
		Ceiling:     cfg.CommandTimeout(),
		Backgrounds: backgrounds,
	}
}

// sandboxSessionReport is the session's own container, for /sandbox and
// /safety: which one it is, what it started from and what it holds the
// commands to.
func sandboxSessionReport(c sandbox.Container, spec sandbox.ContainerSpec, profile sandbox.Profile) string {
	network := "none"
	if spec.Network {
		network = "open"
	}
	return "Command containment: " + sandboxMechanism + " " + c.Record.ID + " (" + c.Engine.Name + ")\n" +
		"  image:     " + shortImage(spec.Image) + "\n" +
		"  workspace: " + c.Record.Workspace + " (the one mount)\n" +
		"  profile:   " + string(profile) + " · network " + network
}

// sandboxToolchain is the checkout's declaration as a sandbox session holds
// it: what the container lacks, asked of the container, since its commands
// find what the prepared image holds and not what this machine's PATH does.
// Nothing is offered to install: the image is where a sandbox's tools come
// from, and the declaration is what prepares it.
// See docs/capabilities/containment.md#a-sandbox-starts-from-an-image-prepared-from-it.
func sandboxToolchain(ctx context.Context, c sandbox.Container) chat.Toolchain {
	t := chat.Toolchain{Moved: toolchainMoved}
	tc, declared, _ := loadToolchain(projectTrust())
	if !declared || len(tc.Check) == 0 {
		return t
	}
	t.Declared = tc.Check
	t.Missing = containerMissing(ctx, c, tc.Check)
	t.Where = "in the sandbox image"
	t.Refusal = "this session's commands run in its sandbox container, whose tools come from the image the declaration prepares"
	t.Reread = func() chat.Toolchain { return t }
	return t
}

// containerMissing asks the container which of the declared tools its PATH
// lacks. A container that cannot say leaves the list empty rather than
// claiming every tool is missing.
func containerMissing(ctx context.Context, c sandbox.Container, check []string) []string {
	script := `for t in "$@"; do command -v "$t" >/dev/null 2>&1 || echo "$t"; done`
	argv, stop, err := containedExec(c, sandbox.HelperExec{}, append([]string{"/bin/sh", "-c", script, "sh"}, check...))
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	result := runner.RunCaptureArgvInAttached(ctx, "", "toolchain check", argv, stop)
	if result.Outcome != tools.ExecSucceeded {
		return nil
	}
	var missing []string
	for _, line := range strings.Split(strings.TrimSpace(result.Output), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			missing = append(missing, line)
		}
	}
	return missing
}

// preparedImage is the image the run's container starts from when the
// checkout declares a toolchain: the one prepared from the declaration and
// the base, reused while both stand and prepared first where they have
// moved. It answers "" where nothing is declared, or nothing declared needs
// installing, and the base is then what runs.
//
// A declaration that does not load, and a preparation that fails, stop the
// run rather than starting it on the bare base: a run started without the
// tools its checks need would only fail those checks, inside the container,
// far from the line that was meant to install them.
// See docs/capabilities/containment.md#a-sandbox-starts-from-an-image-prepared-from-it.
func preparedImage(ctx context.Context, eng sandbox.Engine, spec sandbox.ContainerSpec, allowlist []string, store *sandbox.Store) (string, error) {
	tc, declared, err := loadToolchain(projectTrust())
	if err != nil {
		return "", err
	}
	if !declared || !sandbox.NeedsPreparing(tc) {
		return "", nil
	}
	// The policy is asked before the engine is: a base the allowlist
	// refuses has no prepared image worth looking for.
	if err := sandbox.ValidateImage(spec.Image, allowlist); err != nil {
		return "", err
	}
	id, found, err := sandbox.LookupPrepared(ctx, eng, spec.Image, tc.Digest)
	if err != nil || found {
		return id, err
	}
	// Preparing runs the declaration's installs, which is minutes rather
	// than seconds, and the reader of a headless run is owed a reason for
	// the wait before it starts rather than after.
	_ = report.Fprintln(os.Stderr, report.Row{State: report.Run,
		Subject: "toolchain: preparing the sandbox image from " + project.ToolchainFile + ", once"})
	start := time.Now()
	if id, err = sandbox.PrepareImage(ctx, eng, spec, tc, allowlist, store); err != nil {
		return "", err
	}
	_ = report.Fprintln(os.Stderr, report.Row{State: report.Pass,
		Subject: "toolchain: prepared " + shortPrepared(id) + " in " + time.Since(start).Round(time.Second).String()})
	return id, nil
}

// shortPrepared is a prepared image's ID cut the way shortImage cuts a
// digest, in docker's spelling whichever engine reported it.
func shortPrepared(id string) string {
	id = strings.TrimPrefix(id, "sha256:")
	if len(id) > 12 {
		id = id[:12] + "…"
	}
	return "sha256:" + id
}

// containerReport is the container-sandbox half of the doctor output: engine
// discovery, the isolation-level ladder, image policy, and owned containers.
func containerReport(cfg config.Config) string {
	eng := sandbox.DetectEngine(cfg.Sandbox.ContainerEngine)
	engine := eng.Detail
	if !eng.OK {
		engine = "unavailable — " + eng.Detail
	}
	image := sandboxImageFor(cfg)
	if err := sandbox.ValidateImage(image, cfg.Sandbox.ImageAllowlist); err != nil {
		image = err.Error()
	}
	r := report.Report{Title: "/sandbox status", Sections: []report.Section{{Pairs: []report.Pair{
		{Key: "engine", Value: engine},
		{Key: "image", Value: image},
		{Key: "owned", Value: ownedSummary()},
	}}}}
	return r.String() + "\n\n" + sandbox.IsolationReport(sandbox.Detect(), eng)
}

func ownedSummary() string {
	store, err := sandbox.OpenStore()
	if err != nil {
		return fmt.Sprintf("unknown (%v)", err)
	}
	recs, err := store.List()
	if err != nil {
		return fmt.Sprintf("unknown (%v)", err)
	}
	if len(recs) == 0 {
		return "no sandbox containers"
	}
	return fmt.Sprintf("%d sandbox container(s) — /sandbox list", len(recs))
}

// sandboxReportNow re-resolves the containment report against the working
// scope as it stands now, so `/sandbox doctor` names the directories a
// command may write to at the moment it is asked rather than at session
// start — and counts the processes running at that moment for the same
// reason: at session start there are none, and the interesting number is the
// one the reader is asking about.
func sandboxReportNow(cfg config.Config, sc *scope.Scope, sup *process.Supervisor) string {
	return sandboxReportOn(sandbox.Detect(), cfg, sc, sup)
}

// sandboxReportOn is that report on a mechanism already found, which is what
// /safety reads: the session's own containment as it stands, without asking
// the machine again what it has (chat.Containment.Now).
func sandboxReportOn(avail sandbox.Availability, cfg config.Config, sc *scope.Scope, sup *process.Supervisor) string {
	policy, err := sandboxPolicy(cfg, sc.Beyond()...)
	if err != nil {
		return "Command containment: policy unreadable — " + err.Error()
	}
	return sandbox.Report(avail, withAutoNet(cfg, policy), runningProcesses(sup))
}

// runningProcesses is the supervisor's count for the surfaces that report
// containment; a session without the process tool has none to report.
func runningProcesses(sup *process.Supervisor) int {
	if sup == nil {
		return 0
	}
	return sup.Running()
}

// scopeReport is `/sandbox scope`: the working scope as containment sees it.
// The session's own /add-dir says the same thing in the session's words; this
// is the sandbox's answer, next to the mechanism that enforces it.
func scopeReport(sc *scope.Scope) string {
	r := report.Report{Title: "/sandbox scope", Sections: []report.Section{{
		Pairs: []report.Pair{{Key: "root", Value: sc.Root()}},
	}}}
	// The added list is what the session's containment writes to, which is
	// Beyond: a grant of the checkout was always in the session's scope and
	// is recorded for writers, so it is named on a line of its own rather
	// than as a widening of this session's.
	// See docs/capabilities/subagents.md#a-child-inherits-its-scope-not-more.
	dirs := sc.Beyond()
	var writers []report.Row
	for _, dir := range sc.Dirs() {
		if sc.InRoot(dir) {
			writers = append(writers, report.Row{State: report.Pass, Subject: dir, Detail: "the session already had it"})
		}
	}
	if len(dirs) == 0 {
		r.Sections = append(r.Sections, report.Section{Rows: []report.Row{
			report.Empty("nothing added to the scope", "/add-dir <path> puts a directory in it")}})
	} else {
		rows := make([]report.Row, 0, len(dirs))
		for _, dir := range dirs {
			rows = append(rows, report.Row{State: report.Pass, Subject: dir})
		}
		r.Sections = append(r.Sections, report.Section{Header: "ADDED", Rows: rows})
	}
	if len(writers) > 0 {
		r.Sections = append(r.Sections, report.Section{Header: "FOR WRITERS", Rows: writers})
	}
	return r.String()
}

// sandboxManage handles the /sandbox subcommands (doctor, scope, list,
// status, destroy, prune) against the durable ownership records. Engine
// probes run on demand here, never eagerly at session start.
func sandboxManage(cfg config.Config, sc *scope.Scope, sup *process.Supervisor) func(args []string) string {
	return func(args []string) string {
		if len(args) == 0 {
			return "usage: /sandbox doctor · /sandbox scope · /sandbox list · /sandbox status · /sandbox destroy <id> · /sandbox prune"
		}
		ctx := context.Background()
		switch args[0] {
		case "doctor":
			return sandboxReportNow(cfg, sc, sup) + "\n\n" + containerReport(cfg)
		case "status":
			return containerReport(cfg)
		case "scope":
			return scopeReport(sc)
		case "list":
			return sandboxList(ctx)
		case "destroy":
			if len(args) != 2 {
				return "usage: /sandbox destroy <id>"
			}
			return sandboxDestroy(ctx, args[1])
		case "prune":
			return sandboxPrune(ctx)
		}
		return "usage: /sandbox doctor · /sandbox scope · /sandbox list · /sandbox status · /sandbox destroy <id> · /sandbox prune"
	}
}

func sandboxList(ctx context.Context) string {
	store, err := sandbox.OpenStore()
	if err != nil {
		return "✗ sandbox  " + err.Error()
	}
	recs, err := store.List()
	if err != nil {
		return "✗ sandbox  " + err.Error()
	}
	out := report.Report{Title: "/sandbox list", Subject: countOf(len(recs), "container", "containers")}
	if len(recs) == 0 {
		return emptyInto(out, "no sandbox containers", "/sandbox doctor").String()
	}
	now := time.Now().UTC()
	rows := make([]report.Row, 0, len(recs))
	for _, rec := range recs {
		state, live := "unknown", report.Skip
		if path, err := exec.LookPath(rec.Engine); err != nil {
			state = "engine missing"
			live = report.Fail
		} else if s, gone, err := sandbox.ContainerState(ctx, path, rec.Name); gone {
			state = "vanished"
		} else if err == nil {
			state, live = s, report.Pass
		}
		expiry := "expires " + rec.ExpiresAt.Local().Format("Jan 2 15:04")
		if rec.Expired(now) {
			expiry, live = "expired", report.Skip
		}
		rows = append(rows, report.Row{
			State: live, Name: rec.ID, Subject: rec.Engine,
			Detail: doctor.JoinDetail(rec.Workspace, expiry), Outcome: state,
			Body: []string{rec.Image},
		})
	}
	out.Sections = []report.Section{{Rows: rows}}
	return out.String()
}

func sandboxDestroy(ctx context.Context, id string) string {
	store, err := sandbox.OpenStore()
	if err != nil {
		return "✗ sandbox  " + err.Error()
	}
	rec, err := store.Get(id)
	if err != nil {
		return "✗ sandbox  " + err.Error()
	}
	path, err := exec.LookPath(rec.Engine)
	if err != nil {
		return fmt.Sprintf("✗ sandbox  engine %s not found for sandbox %s", rec.Engine, id)
	}
	if err := sandbox.DestroyContainer(ctx, path, store, rec); err != nil {
		return "✗ sandbox  " + err.Error()
	}
	return report.Report{Sections: []report.Section{{Rows: []report.Row{
		report.Done("destroyed sandbox", id)}}}}.String()
}

func sandboxPrune(ctx context.Context) string {
	store, err := sandbox.OpenStore()
	if err != nil {
		return "✗ sandbox  " + err.Error()
	}
	res := sandbox.Reconcile(ctx, store, time.Now().UTC())
	out := report.Report{Sections: []report.Section{{Rows: []report.Row{
		report.Done("pruned", fmt.Sprintf("%d reaped (TTL) · %d dropped (vanished) · %d kept",
			len(res.Reaped), len(res.Dropped), len(res.Kept)))}}}}
	for _, e := range res.Errors {
		out.Notes = append(out.Notes, report.Note{State: report.Warn, Text: e})
	}
	return out.String()
}
