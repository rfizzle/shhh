package cli

// `shhh serve` is the agent behind a protocol rather than behind a screen.
// Everything a session does is assembled exactly as an unattended run's is —
// the same toolset, the same containment, the same hooks at the same seams,
// the same event stream — and the only thing that differs is who answers an
// approval: a client on the other end of a socket rather than a flag decided
// before the run started.
//
// It exists because the loop is passive and has always been drivable by
// something that is not this program's terminal
// (docs/architecture.md#one-agent-several-front-ends); until now nothing but
// this program could reach it.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/rfizzle/shhh/internal/sidejobs"
	"github.com/rfizzle/shhh/internal/spend"

	"github.com/rfizzle/agentcore/agent"
	"github.com/rfizzle/agentcore/meter"
	"github.com/rfizzle/agentcore/reading"
	"github.com/rfizzle/agentcore/repeat"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/ask"
	"github.com/rfizzle/shhh/internal/attachment"
	"github.com/rfizzle/shhh/internal/digest"
	"github.com/rfizzle/shhh/internal/hook"
	"github.com/rfizzle/shhh/internal/mcp"
	"github.com/rfizzle/shhh/internal/nudge"
	"github.com/rfizzle/shhh/internal/observe"
	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/prompt"
	"github.com/rfizzle/shhh/internal/resolve"
	"github.com/rfizzle/shhh/internal/rpc"
	"github.com/rfizzle/shhh/internal/sandbox"
	"github.com/rfizzle/shhh/internal/scope"
	"github.com/rfizzle/shhh/internal/storage"
	"github.com/rfizzle/shhh/internal/structural"
	"github.com/rfizzle/shhh/internal/subagent"
	"github.com/rfizzle/shhh/internal/tools"
	"github.com/rfizzle/shhh/internal/tree"
	"github.com/rfizzle/shhh/internal/trust"
	"github.com/rfizzle/shhh/internal/ui/chat"
	"github.com/spf13/cobra"
)

// serveOpts is what a served session is configured with. There is no --yes
// and no auto-approval of any kind on this command, deliberately: the whole
// point of the surface is that there is somebody to ask, and a flag that
// answered in advance would be the client pre-approving a tier through the
// back door.
// See docs/capabilities/headless.md#a-client-answers-one-call-at-a-time.
type serveOpts struct {
	socket string
	flags  resolve.Opts

	addDirs        []string
	secretFlags    []string
	requireSandbox bool
	maxRounds      int
	maxRoundsSet   bool
	// autoMode is `--mode auto`: the server answers its own gated calls
	// through the permission classifier and draws no card at a client, which
	// is how a session is served to something that is not watching it
	// (approvals.go).
	autoMode bool
	mode     string
	// startups gives each session its own startup holder (startup.go).
	startups *serveStartups
}

// newServeCmd is the protocol entry point: the coding agent's loop with a
// JSON-RPC surface in front of it instead of a terminal.
func newServeCmd() *cobra.Command {
	var opts serveOpts
	var stdio bool

	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Serve the coding agent over JSON-RPC for another client to drive (experimental)",
		Long: "Experimental: the protocol may change in any release. Speak JSON-RPC over stdio or a unix socket so a client that is not shhh's own terminal " +
			"can open a session, run a turn, answer its approvals, end the session and read the same " +
			"events `shhh code -p --output jsonl` prints. One JSON object per line, in both directions.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			opts.maxRoundsSet = cmd.Flags().Changed("max-rounds")
			if opts.maxRoundsSet && opts.maxRounds < 0 {
				return fmt.Errorf("--max-rounds cannot be negative (0 removes the cap)")
			}
			var err error
			if opts.autoMode, err = parseUnattendedMode(opts.mode); err != nil {
				return err
			}
			if stdio && opts.socket != "" {
				return fmt.Errorf("--stdio speaks to the process that started this one and --socket listens for clients: pass one of them")
			}
			return runServe(cmd, opts)
		},
	}

	cmd.Flags().BoolVar(&stdio, "stdio", false, "speak the protocol on stdin and stdout (the default when --socket is not given)")
	cmd.Flags().StringVar(&opts.socket, "socket", "", "listen for clients on this unix socket instead of stdio")
	addModelFlags(cmd, &opts.flags)
	cmd.Flags().StringVar(&opts.mode, "mode", "", "the permission mode: `auto` answers gated calls with the permission classifier — refusing whatever it cannot approve — instead of putting each one to a client (the only mode a server takes)")
	cmd.Flags().BoolVar(&opts.requireSandbox, "require-sandbox", false, "refuse the assistant's commands outright where no containment mechanism is in force, rather than running them unconfined")
	cmd.Flags().IntVar(&opts.maxRounds, "max-rounds", 0, "cap consecutive tool-call rounds per turn (0 removes the cap; default: behavior.max_tool_rounds)")
	addDirFlag(cmd, &opts.addDirs)
	addSecretFlag(cmd, &opts.secretFlags)

	return cmd
}

// runServe opens the store every session on this server shares and then
// speaks the protocol on whichever transport was asked for.
//
// One store and not one per session: the file takes exactly one connection by
// design (docs/architecture.md#state-is-local-single-connection-and-boring),
// and a server holding several would trade that for a class of lock
// contention nobody can reproduce.
func runServe(cmd *cobra.Command, opts serveOpts) error {
	// Opened as a startup phase, held until the first session's record
	// opens to take it (startup.go).
	db, _ := openSessionStore(cmd.Context())
	if db != nil {
		defer db.Close()
	}
	opts.startups = &serveStartups{command: startupFrom(cmd.Context())}
	srv := rpc.NewServer(func(ctx context.Context, p rpc.StartParams, seams rpc.Seams) (rpc.Loop, error) {
		return openServeLoop(cmd, opts, db, p, seams, nil)
	})
	defer srv.Close()

	return serveUntilSignal(cmd.Context(), srv, opts.socket)
}

// serveUntilSignal serves on stdio, or on the socket when one is named, until
// the context ends or the process is asked to stop with SIGINT or SIGTERM.
//
// The signal ends the serving the way the context does, so the socket is
// unlinked by its own deferred remove and the sessions drain through the
// server's close, rather than the process dying with the file left behind
// for the next start to refuse.
func serveUntilSignal(ctx context.Context, srv *rpc.Server, socket string) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	if socket == "" {
		return srv.ServeConn(ctx, os.Stdin, os.Stdout)
	}
	return serveOnSocket(ctx, srv, socket)
}

// serveOnSocket listens on a unix socket and serves it until the context ends.
//
// A socket that is already there is refused rather than replaced. It is
// either a server that is still running — whose clients would silently stop
// being served — or the remains of one that died, and only the person who
// knows which can say. Unlinking on their behalf is how the first case
// becomes the second.
func serveOnSocket(ctx context.Context, srv *rpc.Server, path string) error {
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s already exists: another server may be listening on it; remove it if not", path)
	}
	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	// Anyone who can open this socket can run commands as this user in this
	// checkout, so nobody else may open it. The socket is created under a
	// tight umask so it never exists with a wider mode, and the chmod below
	// is the belt for a platform that ignores the umask for sockets. The
	// umask is process-wide, so it is held for the one listen and put back at
	// once: leaving it tightened would change the mode of every file the
	// session creates afterwards.
	restore := tightenUmask()
	l, err := net.Listen("unix", path)
	restore()
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(path) }()
	if err := os.Chmod(path, 0o600); err != nil {
		_ = l.Close()
		return err
	}
	// A command the session contains must not be able to open this socket and
	// answer its own approvals, so the containment wrap masks it for as long
	// as it is listening
	// (docs/capabilities/headless.md#something-else-can-drive-it).
	sandbox.SetMaskedSockets(path)
	defer sandbox.SetMaskedSockets()
	return srv.Serve(ctx, l)
}

// serveLoop is one session's agent and everything assembled around it. It is
// the unattended run's assembly with the two seams the protocol supplies
// wired into it, so a client driving a turn gets the run's own behaviour and
// not an imitation of it.
type serveLoop struct {
	agent *agent.Agent
	// retake reads the file again at a turn's start and sets the loop's
	// live keys from it (retakeLoop).
	retake   func()
	headless *agent.Headless
	saved    *headlessChat
	recorder *observeRecorder
	ledger   *meter.Ledger
	events   *jsonlStream
	obs      headlessObserver
	// gate is the quality suite this turn closes on, or nil where the
	// workspace names none, and newCloseGate is what opens one. It is
	// replaced at each turn because its hand-back budget and its verdict are
	// the turn's, not the session's.
	gate         *headlessCloseGate
	newCloseGate func() *headlessCloseGate
	// summarizer takes the periodic readings of a turn. The run over it is
	// built per turn because what a reading is judged against is that turn's
	// instruction, and a session has one per turn.
	summarizer *reading.Summarizer
	// account keeps the slot's standing account for this session, revised
	// at a turn's close on the interval a session on a screen uses and once
	// more where the session ends.
	account servedAccount
	// repeats is the session's circling detector, held so each turn's reading
	// can ask it what ground has been swept. It is the session's rather than
	// the turn's for the reason the window is: a session that asked one
	// question and went round in circles answering it is circling on the
	// second turn too.
	repeats *repeat.RepeatDetector
	// seen is what this session has been shown, which is what its writes are
	// checked against. It is the session's and not the process's: a server
	// holds several sessions over one checkout, and a file one of them read
	// and another then rewrote would otherwise be recorded as freshly shown
	// to the first — whose full overwrite would match, and silently discard
	// the other's work. A child this session spawns is not covered by it: a
	// child dispatches its calls through an executor of its own, which is on
	// the process-wide record — so a file only a child has read is one this
	// session has not been shown, and its own full overwrite of that file is
	// refused until it reads it. A writer child works in a worktree of its
	// own and its paths are not these anyway.
	// See docs/capabilities/approvals-and-safety.md#a-file-is-changed-from-what-was-read.
	seen *tools.Recorder
	// own is the paths this session's calls have written, where a session on
	// a screen hands in its changeset. It is the session's rather than the
	// turn's — a client asks a second question of a workspace its first
	// question changed, and the reading of that turn should see the files as
	// the person driving it does.
	own *writtenByCalls
	// verdict is the policy's last answer within the current turn, for the
	// same reason: a denial the turn before ended on says nothing about this
	// one. The approver reports through whichever is loaded when it fires.
	verdict atomic.Pointer[lastVerdict]
	// fork opens a second loop over a copy of this one's conversation. It is
	// a closure rather than a method because forking is re-running the whole
	// assembly, and only the command that built this one holds what that
	// takes.
	fork func(rpc.Seams, []llm.Message) (rpc.Loop, error)
	// hooks is the person's own commands at this session's seams, and
	// hookCtx what a firing of one is bounded by. Three of the five seams are
	// wired where they happen and these two are held here, because they fire
	// after the assembly has returned: the turn closing, which is the end of
	// Run, and the session stopping, which is the release. They are set only
	// once the assembly has finished, so a session that never opened fires no
	// stop for a start it never got past.
	hooks   *hook.Runner
	hookCtx context.Context
	// stopOnce keeps the session's end to one firing. release runs on the way
	// out of a failed assembly and again from Close, and a stop hook that ran
	// twice is the person's own command run twice for one sitting.
	stopOnce sync.Once
	// closers end what the assembly opened, in the order they were given.
	closers []func()
	// mcp is the session's servers, held for the one thing a served loop
	// asks of them between turns: taking whatever they have re-listed at
	// the boundary a turn starts on. Nil where the session opened none.
	mcp *mcp.Toolset
	// agents is this session's children, held for the two calls a client
	// makes about one. A served session always builds a supervisor, so this
	// is never nil once the assembly has finished; the methods that read it
	// still say what a client gets if it arrives before that.
	agents *subagent.Supervisor

	mu sync.Mutex
	// steering is what a client has said to a running turn and the loop has
	// not read yet. It is drained at the round boundary the way a session's
	// typed steering is.
	steering []string
	// turn is which turn is running, and conversation the message list as
	// the last one left it. Both are read from the connection's goroutine
	// while the turn's own is writing, which is why they are behind the lock
	// and the message list is copied rather than shared.
	turn int64
	// asked is how many questions this turn has put to the client, against
	// the budget one turn has. It is the turn's and is cleared where the turn
	// opens, so a session on a screen and a session on the wire spend the
	// same allowance the same way (internal/ui/chat/question.go).
	asked        int
	conversation []llm.Message
	transcript   json.RawMessage
	usage        llm.Usage
	usageCost    *float64
	// final is the answer the last turn ended on, for the seam that ends the
	// session: a stop hook is told what the session came out with, the way an
	// unattended run's is told the one answer that run had.
	final string
	// timing is the running turn's clock. Only the turn's own goroutine
	// touches it: the run marks it, and so do the calls it resolves where
	// one waits on the client.
	timing turnTimer
}

// openServeLoop assembles one session. initial, when set, is the conversation
// the session begins from — a fork's copy of its parent's — and takes the
// place of both the fresh system prompt and anything the start parameters
// asked to resume.
// serveSessionTrust is the trust answer a served session opens on, read as
// the tree is when it opens: a served process opens many sessions, and a
// covered file changed since the process's last reading is a change this
// session holds, not one its hooks, servers, profiles, skills and wordings
// load under an older answer.
// See docs/capabilities/approvals-and-safety.md#a-change-waits-for-you-to-accept-it.
func serveSessionTrust() trust.Trust {
	forgetProjectTrust()
	return projectTrust()
}

func openServeLoop(cmd *cobra.Command, opts serveOpts, db *storage.DB, p rpc.StartParams, seams rpc.Seams, initial []llm.Message) (rpc.Loop, error) {
	serveSessionTrust()
	l := &serveLoop{}
	// A fork opens its own session from the command, not from this copy,
	// so it gets a holder of its own too.
	served := cmd
	if opts.startups != nil {
		cmd = opts.startups.forSession(cmd)
	}
	// Anything opened before the assembly finishes has to be closed if it
	// does not, which is what this defer is: on the way out with an error,
	// nothing is left running with nobody holding it.
	ok := false
	defer func() {
		if !ok {
			l.release()
		}
	}()

	cfg := ConfigFrom(cmd.Context())
	// Each session resolves its own provider and model, so the flags cannot
	// be the command's own value: buildSessionEnv writes the resolution back
	// through the pointer, and one shared between sessions would leave the
	// second reading the first's answer.
	flags := opts.flags
	servers, withheldServers := openSessionLSP(cmd.Context())
	session := chatSession{
		title:          "shhh serve",
		kind:           "code",
		buildPrompt:    prompt.BuildAgent,
		toolDefs:       tools.DefinitionsFull(),
		flags:          &flags,
		continueLast:   p.Continue,
		resumeName:     p.Resume,
		web:            openWebTools(cfg),
		lsp:            servers,
		lspWithheld:    withheldServers,
		structural:     structural.Detect(),
		gate:           true,
		processes:      true,
		maxRounds:      opts.maxRounds,
		maxRoundsSet:   opts.maxRoundsSet,
		addDirs:        opts.addDirs,
		skills:         loadSkills(),
		secretFlags:    opts.secretFlags,
		mcp:            true,
		requireSandbox: opts.requireSandbox,
		// A client attached to a served session can answer the spawn card,
		// which is the whole of what a scripted run lacked; and where
		// --mode auto says there is no client to ask, the classifier
		// answers it the way it answers every other gated call.
		// See docs/capabilities/headless.md#a-run-can-delegate.
		agents: true,
		// And the question tool, wherever there is a client to put its card
		// to. --mode auto is the operator saying nobody is attached, and it
		// is the one flag that answers this by registration rather than by
		// deciding: the classifier answers the gated calls, and it has no
		// standing to answer which of two designs the person prefers, so the
		// model is not offered a tool whose answer would be invented
		// (docs/capabilities/coding-agent.md#nobody-to-ask).
		ask: !opts.autoMode,
	}

	// The store is the server's, handed to every session it serves, so this
	// one neither opens nor closes it.
	var own *writtenByCalls
	asm, err := assembleSession(cmd, &session, assemblyOpts{
		kind: "serve",
		db:   db,
		toolset: func(sc *scope.Scope) toolsetOpts {
			// The paths this session's own calls write, named before the
			// toolset because the git stager may stage nothing else.
			own = &writtenByCalls{}
			l.own = own
			l.seen = tools.NewRecorder()
			if session.lsp != nil {
				// The language server's own staleness guard asks the same
				// record a write asks: a line number is a coordinate in the
				// file as it was read, and read from the process-wide record
				// the guard would be answering about what another session was
				// shown.
				session.lsp.UseReadRecord(l.seen)
			}
			return toolsetOpts{scope: sc, resident: true, seen: l.seen, gitWrites: headlessWrites(session, own, cfg.Commit.SecretIgnore)}
		},
		register: unattendedRegistration(false, false),
	})
	if err != nil {
		return nil, err
	}
	l.closers = append(l.closers, asm.close)
	l.mcp = session.mcpTools
	sc, ts, prices, env := asm.sc, asm.ts, asm.prices, asm.env
	l.ledger = asm.ledger
	red, qgate, procSup := ts.evidence, ts.gate, ts.proc
	cfg = env.cfg

	// The containment, and then what it contains, in the order a scripted
	// run takes them too. A served session is a long-lived process and has
	// no disposable container of its own: a sandbox is created for one run
	// and torn down with it, which is not what a session that outlives every
	// one of its turns is.
	//
	// A mode and a classifier only where --mode auto put them there. Left
	// alone, approvals here are answered by a client one call at a time and
	// neither of those two settings is what decided them.
	recordedMode := ""
	if opts.autoMode {
		recordedMode = permission.ModeAuto.String()
	}
	tail, err := finishUnattended(cmd, asm, &session, tailOpts{
		kind:        "serve",
		sayCommands: true,
		autoNet:     opts.autoMode,
		initial:     initial,
		settings: runSettings{
			mode:       recordedMode,
			rounds:     roundCapFor(maxRoundsFor(cfg, opts.maxRounds, opts.maxRoundsSet)),
			classifier: opts.autoMode,
		},
	})
	if err != nil {
		return nil, err
	}
	// Released with everything else this session opened: the record, then
	// the slot, ahead of the assembly.
	l.closers = append(l.closers, tail.close)
	run, hooks, hookCwd, messages := tail.run, tail.hooks, tail.hookCwd, tail.messages
	l.recorder, l.saved = tail.recorder, tail.saved
	// What the conversation this session begins from says it read, recorded
	// as read-with-unknown-content. A fork's parent read those files into a
	// record of its own and a resumed conversation read them in a process
	// that has since exited, so this session holds none of them: without
	// this, an edit quoting a snippet from a reading nobody here made would
	// go through on that quote alone. Refused once and re-read instead, which
	// is the answer every other door gives a conversation that comes back.
	// See docs/capabilities/approvals-and-safety.md#a-file-is-changed-from-what-was-read.
	l.seen.NoteRestoredReads(messages)

	a := agent.New(messages, env.stream)
	a.SetResultParts(attachment.TakeResult)
	l.saved.adopt(a)
	l.agent = a

	// The events a client reads are the run's own, written by the same
	// encoder to a writer that hands each finished line to the protocol
	// instead of to stdout.
	l.events = newJSONLStream(&eventLines{emit: seams.Emit})
	l.events.spend = spendOf(l.ledger, boundedUnpriced(cfg, env, prices))
	l.obs = headlessObserver{rec: l.recorder, rounds: a.Rounds, turn: l.turnNow, stream: l.events, sources: newSourceFeed(session.sources)}
	l.verdict.Store(&lastVerdict{})
	record := func(decision, reason string) { l.verdict.Load().wrap(l.obs.decision)(decision, reason) }

	// Sub-agent orchestration: a served session spawns children the way a
	// terminal session does, and its client answers the spawn card. Close
	// cancels the child tree and removes the worktrees its writers were
	// given, on the same path everything else this session opened is
	// released on, so a client that walks away leaves none behind.
	//
	// The children work under this session's own policy. Auto mode where the
	// server was put in it, and the blanket grants of a client that has been
	// answering the parent's cards where it was not: a child that inherited
	// neither would block on a request the protocol cannot carry.
	// See docs/capabilities/subagents.md#a-child-answers-to-the-session.
	//
	// A session whose delegation policy is off builds none, so a spawn the
	// model names anyway is an unknown tool rather than a card.
	classifier := buildClassifier(cfg, env, l.ledger)
	var sup *subagent.Supervisor
	exec := ts.executor(session)
	if session.agents {
		sup = buildSupervisor(cmd.Context(), asm, session, l.recorder, classifier, hooks, nil)
		sup.SetParentMode(permission.ModeAuto)
		sup.SetParentGrants(permission.Grants{AllEdits: true, AllCommands: true})
		sup.SetConversation(a.Messages)
		l.closers = append(l.closers, sup.Close)
		l.agents = sup
		exec = sup.WrapExecutor("", exec)
	}

	// The same line between the tier that runs on its own and the tier that
	// has to be answered for that a scripted run draws (approvals.go).
	gate := unattendedGate(session.web, procSup, session.mcpTools, sup)
	// One detector for the session, on both tiers: the resolver below is
	// wrapped with this same one, so a command a client has answered for and
	// a search the chain ran are one history rather than two.
	repeats := repeat.NewRepeatDetector(repeatShapes())
	l.repeats = repeats
	// The loop's settings, written by the applier the screen's constructor
	// uses; a served turn recovers its window at every round boundary, which
	// is why the trim's archive is among them.
	loop := headlessLoop(cfg, env, session, ts,
		maxRoundsFor(cfg, opts.maxRounds, opts.maxRoundsSet),
		agent.ToolExecutor(hooks.WrapExecutor(l.hookPos,
			func(name string, args json.RawMessage) bool {
				return gate(llm.ToolCall{Name: name, Arguments: string(args)})
			},
			hook.Executor(repeats.WrapExecutor(exec)))))
	chat.ApplyLoop(a, loop)
	// And again at every turn's start, from the file as it is then, for the
	// keys a session takes at a turn boundary (headlessloop.go).
	l.retake = retakeLoop(a, loop, env, workingDir(), opts.maxRounds, opts.maxRoundsSet)
	scopeGateToWrites(qgate, own.paths)

	// The unattended run's approver, opted in, is what a call the client
	// allowed is run through — so the deny list, the containment refusal, the
	// safety table and the working scope answer it exactly as they answer a
	// `--yes` run. An answer is a decision, and a decision cannot outrank a
	// standing refusal, which is why the answer chooses an approver rather
	// than replacing one.
	//
	// Both approvers run commands through a runner that tells the resolver
	// around them a command ran, so the line naming the built-in tool that
	// answers a shell read follows a command and never a refusal.
	nudges := &nudge.Turn{}
	rules := unattendedRules(cfg, sc, tail.refusal)
	allowed := headlessApprover(cmd.Context(), headlessApproval{
		opts:         printOpts{yes: true},
		allowlist:    headlessAllowlist(cfg, printOpts{}),
		rules:        rules,
		run:          nudges.Ran(bracketRun(".", run, own.wrote)),
		claimed:      own.wrote,
		perCall:      true,
		red:          red,
		record:       answeredByClient(record),
		webTools:     session.web,
		procSup:      procSup,
		mutationHook: chainMutation(lspMutationHook(session.lsp), hookPostMutation(hooks)),
		mcpTools:     session.mcpTools,
		structTools:  session.structural,
		un:           unattended{sup: sup, at: l.obs.pos, seen: l.seen},
	})
	// And the approver of a server told there is nobody to ask: the same
	// standing refusals in front, the classifier where the client would have
	// been, and a refusal wherever it cannot approve.
	var judged func(llm.ToolCall) string
	if opts.autoMode {
		judged = headlessApprover(cmd.Context(), headlessApproval{
			allowlist:    headlessAllowlist(cfg, printOpts{}),
			rules:        rules,
			run:          nudges.Ran(bracketRun(".", run, own.wrote)),
			claimed:      own.wrote,
			red:          red,
			record:       record,
			recordTook:   l.recordTook,
			webTools:     session.web,
			procSup:      procSup,
			mutationHook: chainMutation(lspMutationHook(session.lsp), hookPostMutation(hooks)),
			mcpTools:     session.mcpTools,
			structTools:  session.structural,
			un: unattended{sup: sup, at: l.obs.pos, seen: l.seen,
				judge: newAutoJudge(cmd.Context(), cfg, classifier, a.Messages, hookCwd)},
		})
	}
	// A request a child routes up, put to the client the way the turn's own
	// gated calls are and naming the child that raised it, so a card for a
	// writer's command is not read as one this turn asked for. Where the
	// operator has said nobody is attached, the scripted run's rule answers
	// it instead — putting a card to a client that is not there would park
	// the child rather than reach a decision, which is the reason auto mode
	// answers the turn's own calls itself.
	//
	// A client that walks away mid-turn is not that case and is not treated
	// as it: its child's request is refused, exactly as the turn's own calls
	// are refused from the moment there is nobody left to answer them. A
	// patch landing on the checkout after the person watching had gone would
	// be the one act a session takes with nobody at the other end.
	// See docs/capabilities/headless.md#a-run-can-delegate.
	answerChild := func(as *subagent.Ask) bool {
		if opts.autoMode {
			return answerChildAsk(as, true)
		}
		return seams.Ask(rpc.Call{Agent: as.Agent, Tool: as.Tool, Arguments: as.Arguments,
			Title: as.Title, Warnings: as.Warnings, Turn: l.turnNow()})
	}
	// And every child state change on the event stream, which is the surface
	// a served session has: a client cannot see the progress rows this
	// process would draw on a terminal, and a fan-out it is not told about is
	// one it can neither read nor steer.
	// See docs/capabilities/headless.md#something-else-can-drive-it.
	childState := func(st subagent.Status) {
		parent, _ := sup.Parent(st.Name)
		l.events.agent(childPos(l.turnNow()), agentLine(st, parent))
	}
	// A supervisor blocks on its event channel, so a session that spawned a
	// child and read nothing would stop the child at its first routed
	// request and the turn behind it. What this session's own calls wrote is
	// where a landed patch is added (subagents.go).
	answerChildAsks(sup, true, own.wrote, answerChild, childState)
	// A question the model put to the person, put to whoever is watching and
	// answered in the reader's own vocabulary. An unreadable one is the call
	// skipped with the error, the way every other malformed call is answered.
	askClient := func(tc llm.ToolCall) string {
		qs, err := ask.Parse(json.RawMessage(tc.Arguments))
		if err != nil {
			return "error: invalid arguments: " + err.Error()
		}
		// The question goes into the detector's window whether or not the
		// turn has room to put it, because what the window counts is the
		// asking. The sentence comes back rather than leading the result: a
		// notice in front of this one would be a line to skip past before
		// finding the JSON the answer is read out of (internal/agent/repeat.go).
		notice := repeats.AskedBefore(tc.Name, json.RawMessage(tc.Arguments))
		if !l.spendQuestion() {
			// Nothing is put to the client at all, so nothing is recorded as
			// put to them: the budget answered this one. A call that asked
			// several is one asking and gets one answer for each of them, the
			// way the card's own budget answers a whole card.
			over := make([]ask.Answer, len(qs))
			for i := range over {
				over[i] = ask.OverBudget()
			}
			return ask.Reply(qs, over)
		}
		record(observe.DecisionAsk, observe.ReasonUser)
		// Several questions in one call are one card of tabs on the TUI and
		// one question after another here, because the protocol's window
		// answers one at a time
		// (docs/capabilities/headless.md#a-client-answers-one-call-at-a-time).
		// They go out in the order they were sent and the answers come back in
		// it, which is the same promise the card makes: a client that answers
		// two and then goes away leaves the third answered `nobody to ask`
		// rather than leaving the turn parked.
		answers := make([]ask.Answer, 0, len(qs))
		l.timing.person()
		for _, q := range qs {
			answers = append(answers, seams.Question(rpc.Question{Ask: q, Turn: l.turnNow(), Round: int64(a.Rounds())}))
		}
		l.timing.working()
		if answers[0].Notice == "" {
			answers[0].Notice = notice
		}
		return ask.Reply(qs, answers)
	}
	resolveCall := func(tc llm.ToolCall) string {
		// A server in auto mode draws no card at all. The flag is the
		// operator saying nobody is attached to answer one, and putting the
		// call to a client that is not there would hang the turn until it
		// detached rather than reach a decision.
		if judged != nil {
			return judged(tc)
		}
		if l.putToClient(seams.Ask, rpc.Call{Tool: tc.Name, Arguments: tc.Arguments, Turn: l.turnNow(), Round: int64(a.Rounds())}) {
			return allowed(tc)
		}
		// Nothing behind a refusal can turn it into a yes, so it is stated
		// here rather than handed to an approver that would still consult the
		// allowlist and run the call the client had just declined.
		record(observe.DecisionDeny, observe.ReasonUser)
		return declinedByClient(tc)
	}
	// Innermost, so what it keys on is what the tier produced: a client that
	// declines the same call twice is told so, and so is a command that comes
	// back with the same failure round after round.
	resolveCall = repeats.WrapResolver(resolveCall)
	// Outside the detector, which keys on the result, and under this
	// session's own turn numbering.
	// See docs/capabilities/coding-agent.md#the-built-in-tools-come-before-the-shell.
	resolveCall = nudges.WrapResolver(l.turnNow, resolveCall)
	if session.ask {
		// The question goes round every answer under it, because those exist
		// to decide which *acts* stop to ask and a question is not an act: a
		// standing yes, the allowlist and the classifier would each be
		// settling "which of these three designs" at random
		// (docs/capabilities/coding-agent.md#the-model-can-ask).
		//
		// It goes round the repeat detector's wrapper with them, and for a
		// reason of its own: a notice leads the result it is put on, and this
		// result is the JSON the model reads its answer out of. The question
		// is still counted — askClient hands it to the detector itself and
		// puts what comes back in a field of that JSON — and the session's
		// own card does the same, because two front-ends of one agent have to
		// answer one question alike
		// (docs/architecture.md#one-agent-several-front-ends).
		//
		// Only where this session handed the model the tool. A call to a tool
		// the session does not have falls through and is answered as one,
		// rather than drawing a card the run never offered.
		gated := resolveCall
		resolveCall = func(tc llm.ToolCall) string {
			if tc.Name == ask.ToolName {
				return askClient(tc)
			}
			return gated(tc)
		}
	}
	resolveCall = own.wrap(resolveCall)
	resolveCall = unattendedHooks(hooks, l.hookPos, hookNoteLine, record, tail.refusal, procSup, resolveCall)
	treeCfg := headlessTree(cfg, session.sibling, own)
	if treeCfg != nil {
		// The boundary re-check asks the same question the write asks, so it
		// has to ask it of the same record: read from the process-wide one it
		// would name every file some other session had been shown and none of
		// this session's own.
		treeCfg.ReadChanged = l.seen.SeenChanged
	}
	treeBoundary := watchTree(a, treeCfg, func(n tree.TreeNotice) { l.obs.tree(n) })
	// The same record is the one a search names a file in, for the turn
	// that asked it.
	a.SetTurnStart(func() {
		l.seen.NewTurn()
		// The session's children search and edit through the process's
		// record rather than this one, so a turn of the session ends their
		// searches' word too. A second session served by this process
		// resets it as well, which can only refuse a list, never admit one.
		tools.NewTurn()
	})

	// The compaction seams sit on the recovery step itself, where a served
	// turn's window is recovered (hooks.go).
	compact := headlessCompactor(cmd.Context(), cfg, env, l.ledger, prices, session.toolDefs, l.own.paths)
	hookCompaction(compact, hooks, l.hookPos, nil, l.hookNote)
	l.headless = &agent.Headless{
		Agent:        a,
		Compact:      compact,
		Gate:         gate,
		Resolve:      resolveCall,
		Steer:        l.drainSteering,
		OnText:       l.obs.text,
		OnProgress:   l.obs.progress,
		OnToolCall:   l.obs.call,
		OnIntervene:  l.obs.intervene,
		OnWithheld:   l.obs.withheld,
		OnCompact:    l.obs.compact,
		Boundary:     treeBoundary,
		OnRetry:      l.obs.retry,
		OnToolResult: l.obs.toolResult,
		OnUsage: func(*llm.Usage) {
			// Read back off the ledger rather than summed here, so anything
			// billed at the gate that this callback never hears about is
			// still in the figure a client reads.
			t := l.ledger.Total()
			u := llm.Usage{
				PromptTokens:     int(t.In),
				CompletionTokens: int(t.Out),
				CachedTokens:     int(t.Cached),
			}
			l.mu.Lock()
			l.usage, l.usageCost = u, billedCost(t)
			l.mu.Unlock()
			l.recorder.usagePriced(l.turnNow(), t.In, t.Out, t.Cost, t.Priced)
			l.recorder.classifierSpend(l.ledger.SourceTotal(spend.SourceClassifier).Cost)
			l.obs.usage(u, billedCost(t))
		},
	}
	l.headless.SetRetryLimit(cfg.Behavior.ProviderRetries)
	l.summarizer = newSummarizer(cfg, env, l.ledger, cfg.HeadlessSummaryEnabled())
	l.account = servedAccount{writer: newAccountant(cfg, env, l.ledger), every: cfg.AccountInterval()}
	if suite, retries, ok := onCloseGate(qgate); ok {
		l.newCloseGate = func() *headlessCloseGate {
			return &headlessCloseGate{ctx: cmd.Context(), gate: qgate, suite: suite, retries: retries, written: own.paths}
		}
	}
	l.fork = func(s rpc.Seams, msgs []llm.Message) (rpc.Loop, error) {
		return openServeLoop(served, opts, db, rpc.StartParams{}, s, msgs)
	}
	// The two seams that close are armed last, so the failure path above
	// releases a half-built session without firing a stop for it.
	l.hooks, l.hookCtx = hooks, cmd.Context()
	l.snapshot()

	ok = true
	return l, nil
}

// putToClient puts a call to the client. The wait for its answer is the
// person's time on the turn's clock, and what follows it the call's own.
func (l *serveLoop) putToClient(ask func(rpc.Call) bool, call rpc.Call) bool {
	l.timing.person()
	defer l.timing.working()
	return ask(call)
}

// recordTook is record for a verdict the classifier reached: the same row,
// carrying how long the judgement took, which the chat session and a `-p` run
// record the same way.
func (l *serveLoop) recordTook(decision, reason string, took time.Duration) {
	l.verdict.Load().wrapTook(l.obs.decisionTook)(decision, reason, took)
}

// answeredByClient rewrites the one verdict the unattended approver spells
// for itself. Everything else it reports — the deny list, the safety table,
// the scope — is the same fact whoever is driving and goes through untouched.
// Its opt-in is not: nothing here was decided by a flag before the run
// started, the call was put to whoever is driving, and the record has a word
// for a call answered that way.
func answeredByClient(next func(decision, reason string)) func(string, string) {
	return func(decision, reason string) {
		if reason == observe.ReasonHeadlessYes {
			reason = observe.ReasonUser
		}
		next(decision, reason)
	}
}

// errServeRefused is a refused turn stated in words for a client, on the
// close line and under the same status an unattended run would exit with.
//
// It is the unattended run's fact without the unattended run's advice: that
// sentence says to re-run with --yes or --allow, and neither flag exists on
// this command. What to do about a refusal the client itself made is the
// client's, and one it did not make came from the deny list, the safety table
// or an uncontained host, none of which is meant to be worked around.
var errServeRefused = errors.New("a tool call was refused and the turn ended on that refusal")

// declinedByClient is the tool result a call the client refused is recorded
// as, in the words every other surface declines one in.
func declinedByClient(tc llm.ToolCall) string {
	if tc.Name == tools.ExecCommandName {
		return "error: the user declined to run this command"
	}
	return "error: the user declined this tool call"
}

// eventLines turns the bytes the run's event stream writes back into the
// events a client is sent. The stream writes one JSON object per line and
// this reads exactly that, so what reaches a client over the protocol is the
// line `--output jsonl` would have printed rather than a second encoding of
// the same event that could disagree with it.
// See docs/capabilities/headless.md#the-stream-is-the-record-as-it-happens.
type eventLines struct {
	emit func(json.RawMessage)
	rest []byte
}

func (e *eventLines) Write(p []byte) (int, error) {
	e.rest = append(e.rest, p...)
	for {
		i := bytes.IndexByte(e.rest, '\n')
		if i < 0 {
			return len(p), nil
		}
		line := bytes.TrimSpace(e.rest[:i])
		e.rest = append([]byte(nil), e.rest[i+1:]...)
		if len(line) > 0 {
			e.emit(append(json.RawMessage(nil), line...))
		}
	}
}

// childPos is where a line about a child is filed: the turn that owns it, and
// no round.
//
// A child does not act in a round of its parent's turn. It runs beside the
// loop on a goroutine of its own, from the round that spawned it until it
// finishes, and the number the loop's counter happens to hold when the child
// changes state says nothing about the child — a fan-out of four reporting
// four different rounds for one moment would be reporting the parent's
// progress under the children's names. It is also the parent's own goroutine
// that writes that counter, and everything about a child arrives on a
// goroutine that is not it.
func childPos(turn int64) observe.Pos { return observe.Pos{Turn: turn} }

// agentLine is one child's live status as the event stream carries it. The
// supervisor's record is copied field for field rather than summarised: what
// a client draws from it is what shhh's own lane and map draw, and a line that
// chose for them would be deciding which surface a client is allowed to build.
//
// The parent is passed in because it is not on the status. It is what nests a
// fan-out, and the supervisor is the only thing that knows it.
func agentLine(st subagent.Status, parent string) jsonAgent {
	return jsonAgent{
		Name:      st.Name,
		Parent:    parent,
		Role:      string(st.Role),
		State:     st.State.String(),
		Task:      st.Task,
		Model:     st.Model,
		Detail:    st.Detail,
		Handoff:   st.Handoff,
		Paths:     st.Paths,
		Batch:     st.Batch,
		Step:      st.Steps.Done,
		Steps:     st.Steps.Total,
		ToolCalls: st.ToolCalls,
		ElapsedMS: st.Elapsed.Milliseconds(),
		Budget:    st.Budget,
		Tokens:    st.Tokens.Fresh,
		Summary:   st.Summary,
		Verdict:   st.Verdict,
		End:       st.End,
		Steers:    st.Steers,
		SteerFrom: string(st.SteerFrom),
		Held:      st.Held,

		LaneSteers:   st.LaneSteers,
		ParentSteers: st.ParentSteers,

		// The child's own position, beside the line's turn, which is the
		// parent's (childPos).
		ChildTurn:  st.Turn,
		ChildRound: st.Round,
	}
}

// hookPos is where this session is now, for the hooks at the tool seams. It
// is the run's own reading with the turn filled in, because a served session
// has as many turns as a client asks for.
func (l *serveLoop) hookPos() hook.Pos {
	return hook.Pos{Turn: l.turnNow(), Round: int64(l.agent.Rounds())}
}

// hookNote puts what a hook said where the person driving this session can
// read it. An unattended run says it on stderr beside its other activity and
// stops there; a client on the other end of a socket cannot see this
// process's stderr at all, so the note goes on the event stream as well,
// which is the surface a served session has. It reaches the stream and never
// the record: a note is the person's own text, and the record is content-free
// by construction.
// See docs/capabilities/hooks.md#what-the-surfaces-say.
func (l *serveLoop) hookNote(v hook.Verdict) {
	hookNoteLine(v)
	for _, note := range v.Notes {
		l.events.signal(l.obs.pos(), observe.SignalHook, note)
	}
}

func (l *serveLoop) turnNow() int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.turn
}

// spendQuestion takes one off this turn's question budget and reports whether
// there was one to take. The budget is spent by the asking and not by the
// answering, so a client that left three questions is not offered a fourth
// (docs/capabilities/coding-agent.md#the-model-can-ask).
func (l *serveLoop) spendQuestion() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.asked >= ask.PerTurnBudget {
		return false
	}
	l.asked++
	return true
}

// Steer queues text for the running turn.
func (l *serveLoop) Steer(text string) {
	l.mu.Lock()
	l.steering = append(l.steering, text)
	queued := len(l.steering)
	l.mu.Unlock()
	// A turn waiting on its children comes out of the wait for this, so
	// the client's redirect is read at the next round.
	if l.agents != nil {
		l.agents.SessionSteering(queued)
	}
}

// drainSteering is the loop's half of that: everything said since the last
// round boundary, taken in one go.
func (l *serveLoop) drainSteering() []string {
	l.mu.Lock()
	queued := l.steering
	l.steering = nil
	l.mu.Unlock()
	if l.agents != nil {
		l.agents.SessionSteering(0)
	}
	return queued
}

// SteerAgent puts a message in front of one of this session's children. It is
// the verb the person at the child's lane calls, from the same source: a
// client driving a session is the person, and a redirect it sends has the
// consequences for the turn it lands in that a typed one has.
// See docs/capabilities/subagents.md#three-can-steer-a-child-and-none-of-them-can-end-it.
func (l *serveLoop) SteerAgent(name, text string) error {
	if l.agents == nil {
		return fmt.Errorf("this session has no agents")
	}
	return l.agents.Steer(name, text, subagent.SteerFromLane)
}

// KillAgent ends one of this session's children and the agents under it.
//
// Nothing hands the model this: the session's own toolset has a spawn, a
// report, a steer and a retry, and no verb that ends a child. A stop is not
// cheap to be wrong about and a run's only evidence is a roster line, which is
// the same reason shhh's own screen keeps the key on the lane and not in the
// orchestrator's hands.
func (l *serveLoop) KillAgent(name string) error {
	if l.agents == nil {
		return fmt.Errorf("this session has no agents")
	}
	return l.agents.Kill(name)
}

// Interrupt stops the running turn at its next checkpoint.
func (l *serveLoop) Interrupt() { l.headless.Interrupt() }

// Transcript is the conversation as the last turn left it.
func (l *serveLoop) Transcript() json.RawMessage {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.transcript
}

// Fork opens a session over a copy of this conversation.
func (l *serveLoop) Fork(s rpc.Seams) (rpc.Loop, error) {
	l.mu.Lock()
	msgs := append([]llm.Message(nil), l.conversation...)
	l.mu.Unlock()
	return l.fork(s, msgs)
}

// Run carries out one turn and reports it the way an unattended run reports
// its own: the turn's outcome to the record, the conversation to the slot a
// `--continue` will find it in, and a close line on the stream carrying the
// outcome, the answer and the status the same turn would have exited with.
//
// The code is on the line even though nothing here is about to exit. It is
// the projection of the outcome the record kept
// (docs/capabilities/headless.md#the-exit-code-is-the-contract), and a client
// reading the stream should not have to learn a second way to ask how a turn
// went depending on which surface produced it.
//
// One turn is one call and one close line, however many times the model is
// asked inside it: a steer that arrives too late for the loop's own drain is
// carried out here, under the number the client was given when it started
// this turn.
func (l *serveLoop) Run(turn int64, prompt string) (string, error) {
	// A served session has nobody to answer the draft's card, and the words
	// would otherwise reach the model as an instruction (toolchaindraft.go).
	if err := toolchainCommandRefusal(prompt); err != nil {
		return "", err
	}
	// A turn starting is this loop's round boundary, the one the TUI reads
	// a submitted line at: whatever the servers have re-listed since the
	// last turn is applied here, where nothing is in flight to move under,
	// and a server the turn before lost is said
	// (docs/capabilities/mcp.md#a-server-may-change-what-it-offers).
	mcpTurnBoundary(l.mcp)
	if l.retake != nil {
		l.retake()
	}
	l.mu.Lock()
	l.turn = turn
	l.steering = nil
	// And this turn's allowance of questions, cleared where the turn opens
	// rather than where one closes: a question the last turn left outstanding
	// was asked by the turn that asked it, and must not be charged to the
	// instruction that follows it.
	l.asked = 0
	l.mu.Unlock()
	// The conversation is told the number the events are filed under, so a
	// recorded round can be read back against what was said in it
	// (docs/capabilities/sessions-and-memory.md#a-round-can-be-read-back).
	l.agent.SetTurn(turn)
	// This turn's own readings. A hand-back budget and a standing refusal
	// both belong to the turn that produced them; carried over, the first
	// would be spent before the turn started and the second would report a
	// turn as refused for something the turn before it was told.
	l.verdict.Store(&lastVerdict{})
	l.gate = nil
	if l.newCloseGate != nil {
		l.gate = l.newCloseGate()
		l.headless.OnClose = l.gate.close
	}
	// The readings this turn takes are judged against this turn's
	// instruction: a session's second question is not a drift from its first.
	// The gate they read the standing bad news off is this turn's too, held
	// in a local rather than read back off the loop: a reading still in
	// flight when the next turn replaces the gate would otherwise be reading
	// the field as it is written.
	gate := l.gate
	l.headless.Summary = agent.NewSummaryRun(l.summarizer, agent.NewRecorder(0, agent.Digest{Arg: digest.Arg, Outcome: digest.Outcome, FirstLine: digest.FirstLine}), prompt).
		WithChanges(l.own.changed).
		WithAlerts(gate.alerts).
		WithSweeps(l.repeats.Sweeps)
	// Its readings are filed under this turn, and the hook is set here with
	// the run rather than once with the loop for the reason the gate is held
	// in a local: the closing reading lands on the summariser's goroutine
	// after Run has returned, by which time a client may have started the
	// next turn, and an observer asking the loop which turn is running would
	// file this turn's reading beside the next one's interruptions.
	l.headless.OnSummary = l.obs.inTurn(turn).summary

	// The turn's clock spans every pass below, as its duration does: one
	// protocol turn is one row, split once.
	l.timing.begin()
	l.timing.drive(l.headless)
	final, runErr := l.headless.Run(prompt)
	rounds := int64(l.agent.Rounds())
	// A steer that landed while the model was writing its final answer never
	// met a round boundary: the loop drains the queue at the end of a tool
	// round, and the round a turn ends on ran no tools. Carried out here it
	// is still the turn the client sent it to. Left queued it would be read
	// at a round boundary of whatever turn came next, where the readings
	// would take it for an extension of an instruction it was never about —
	// and a client that steered turn 3 would see the answer under turn 5.
	for runErr == nil {
		queued := l.drainSteering()
		if len(queued) == 0 {
			break
		}
		said := strings.Join(queued, "\n\n")
		// The instruction the readings judge this turn against grows by what
		// was said, exactly as it does when the same words arrive one round
		// earlier and the loop's own drain takes them.
		l.headless.Summary.Extend(said)
		final, runErr = l.headless.Run(said)
		// A fresh turn starts the round counter again, so what the record is
		// told is the passes added up. A child files a row per pass and keeps
		// the whole count that way; one protocol turn is one row, and reading
		// the counter once would file the rounds before the steer under
		// nothing at all.
		rounds += int64(l.agent.Rounds())
	}
	outcome := headlessTurnOutcome(runErr)
	l.timing.close(l.recorder, turn, rounds, outcome)
	// The standing account rides the save, so a slot a person later opens
	// with --resume says how far this session got
	// (docs/capabilities/headless.md#something-else-can-drive-it).
	l.account.turnClosed(l.saved, l.agent.Messages())
	l.saveConversation()
	// What the session read goes with its conversation, bound once the save
	// has settled the slot and again wherever a save moved it. The feed does
	// the binding so the rows a resumed slot already held are not streamed to
	// the client as this turn's.
	l.saved.keepFed(l.obs.sources)
	l.snapshot()

	gateErr := l.gate.err()
	refused := l.verdict.Load().refused()
	out := runErr
	switch {
	case out != nil:
	case gateErr != nil:
		out = gateErr
	case refused:
		out = errServeRefused
	}
	l.mu.Lock()
	usage, usageCost := l.usage, l.usageCost
	l.final = final
	l.mu.Unlock()
	// The turn's own seam, in front of the line that states the turn is over,
	// because that is the order the two happen in: a hook told about a turn
	// after the close line had gone out would be closing nothing.
	l.hookNote(l.hooks.TurnClose(l.hookCtx, l.hookPos(), final))
	l.obs.sourcesRead()
	l.events.closed(l.obs.pos(), outcome, headlessExitCode(outcome, gateErr != nil, refused), final, nil, usage, usageCost,
		l.saved.handles(l.recorder), out)
	return final, out
}

// saveConversation writes the session's conversation to its slot, with the
// turns a compaction has folded out of it, and tells the record which slot.
func (l *serveLoop) saveConversation() {
	l.saved.keepFolded(l.agent.Folded())
	l.saved.save(l.agent.Messages())
	l.recorder.link(l.saved.slot)
}

// snapshot takes the conversation as it stands, which is what a client
// attaching later is shown and what a fork begins from. It is taken between
// turns and never during one: the message list belongs to the goroutine
// running the turn, and a reader crossing it mid-round would be reading a
// conversation that is missing the results it is about to owe.
func (l *serveLoop) snapshot() {
	msgs := append([]llm.Message(nil), l.agent.Messages()...)
	encoded, err := json.Marshal(jsonMessages(msgs))
	l.mu.Lock()
	defer l.mu.Unlock()
	l.conversation = msgs
	if err == nil {
		l.transcript = encoded
	}
}

// Close releases what the assembly opened.
func (l *serveLoop) Close() error {
	l.release()
	return nil
}

// release runs the closers in the reverse of the order they were added, the
// way the toolset's own do: what was opened last was opened over what came
// before it.
func (l *serveLoop) release() {
	// The session ending is a seam of its own, and it fires before what the
	// session was assembled over goes away: a stop hook running after the
	// toolset and the record had been torn down would be a person's command
	// firing in a session that no longer exists.
	l.stopOnce.Do(func() {
		if l.hooks == nil {
			return
		}
		l.mu.Lock()
		final := l.final
		l.mu.Unlock()
		l.hookNote(l.hooks.Stop(l.hookCtx, l.hookPos(), final))
	})
	// The turns closed since the last reading are accounted for before the
	// store goes, and the save carries it: a session ended after two turns
	// would otherwise leave its slot with no account at all.
	if l.agent != nil && l.account.leaving(l.saved, l.agent.Messages()) {
		l.saveConversation()
	}
	for i := len(l.closers) - 1; i >= 0; i-- {
		l.closers[i]()
	}
	l.closers = nil
}

// servedAccount is a served session's standing account, kept the way a
// session on a screen keeps it: a reading at a turn's close no more often
// than every summary.resume_interval_turns turns, and one more where the
// session ends when a turn has closed since the last. Each is taken before
// the save that carries it, as the headless run's is, because a served
// turn's close is where its conversation is written down.
type servedAccount struct {
	writer *sidejobs.Accountant
	// every is how many closed turns pass between two readings; zero is off.
	every int
	// turns counts the turns closed since the last reading.
	turns int
}

// turnClosed counts a closed turn and revises the account when enough have
// closed since the last reading.
func (s *servedAccount) turnClosed(c *headlessChat, msgs []llm.Message) {
	if s.every <= 0 {
		return
	}
	s.turns++
	if s.turns >= s.every {
		s.revise(c, msgs)
	}
}

// leaving revises the account for the turns closed since the last reading,
// and reports whether it asked, so the caller knows a save is owed.
func (s *servedAccount) leaving(c *headlessChat, msgs []llm.Message) bool {
	if s.every <= 0 || s.turns == 0 {
		return false
	}
	s.revise(c, msgs)
	return true
}

func (s *servedAccount) revise(c *headlessChat, msgs []llm.Message) {
	s.turns = 0
	c.reviseAccount(s.writer, msgs)
}
