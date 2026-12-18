package cli

// The unattended approver: how a run with nobody in front of it answers
// approval-gated tool calls from its flags and lists, and the verdict and
// written-path records that ride along with each answer.

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/rfizzle/agentcore/agent"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/approval"
	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/evidence"
	"github.com/rfizzle/shhh/internal/mcp"
	"github.com/rfizzle/shhh/internal/observe"
	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/process"
	"github.com/rfizzle/shhh/internal/quality"
	"github.com/rfizzle/shhh/internal/radius"
	"github.com/rfizzle/shhh/internal/receipt"
	"github.com/rfizzle/shhh/internal/scope"
	"github.com/rfizzle/shhh/internal/structural"
	"github.com/rfizzle/shhh/internal/subagent"
	"github.com/rfizzle/shhh/internal/tools"
	"github.com/rfizzle/shhh/internal/ui/chat"
	"github.com/rfizzle/shhh/internal/web"
)

// lastVerdict is the policy's most recent answer, which is what says whether
// a refusal is why the turn ended.
//
// The last one and not any one. A run that was denied a command, found
// another way and finished was not refused — it did the work — and reporting
// it as refused would teach a script to ignore the code. A denial that is
// still standing when the model stops is the one that ended the turn.
type lastVerdict struct {
	mu   sync.Mutex
	code string
}

// wrap is the reporter the approver is handed: every verdict reaches the
// record through next and is remembered here on its way past, so there is no
// second place a decision has to be reported to and could be forgotten.
func (l *lastVerdict) wrap(next func(decision, reason string)) func(string, string) {
	return func(decision, reason string) {
		l.mu.Lock()
		l.code = decision
		l.mu.Unlock()
		next(decision, reason)
	}
}

// wrapTook is wrap for the reporter that carries how long the classifier
// took.
func (l *lastVerdict) wrapTook(next func(decision, reason string, took time.Duration)) func(string, string, time.Duration) {
	return func(decision, reason string, took time.Duration) {
		l.mu.Lock()
		l.code = decision
		l.mu.Unlock()
		next(decision, reason, took)
	}
}

func (l *lastVerdict) refused() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.code == observe.DecisionDeny
}

// writtenByCalls is the paths a headless run's mutating calls wrote: the
// subtrahend the tree reading needs, where a session would hand in its
// changeset. A call that came back as an error wrote nothing.
type writtenByCalls struct {
	mu   sync.Mutex
	list []string
}

func (w *writtenByCalls) wrap(resolve func(llm.ToolCall) string) func(llm.ToolCall) string {
	return func(tc llm.ToolCall) string {
		result := resolve(tc)
		w.note(tc, result)
		return result
	}
}

func (w *writtenByCalls) note(tc llm.ToolCall, result string) {
	paths := tools.WrittenPaths(tc.Name, tc.Arguments)
	if len(paths) == 0 || strings.HasPrefix(result, "error:") {
		return
	}
	w.mu.Lock()
	w.list = append(w.list, paths...)
	w.mu.Unlock()
}

// wrote adds paths a call did not make: a child's patch landing on the tree
// is this run changing files, and nothing in the call log says so — the
// writer edited a copy of the checkout and the parent only applied it.
func (w *writtenByCalls) wrote(paths ...string) {
	if len(paths) == 0 {
		return
	}
	w.mu.Lock()
	w.list = append(w.list, paths...)
	w.mu.Unlock()
}

func (w *writtenByCalls) paths() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.list...)
}

// changed is this run's changeset for the digest its readings are made of, in
// the three numbers a session's changeset answers with: the files, and no
// lines. Nothing here reads a file either side of a write — the list is the
// calls that were made, not a record of what they did — and a count of files
// is what the reading needs to tell a run that has started acting from one
// that is still reading (sidejobs.SummaryChanges takes both shapes). A file
// written twice is one file, as it is on the rail.
func (w *writtenByCalls) changed() (files, added, removed int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	seen := make(map[string]bool, len(w.list))
	for _, p := range w.list {
		seen[p] = true
	}
	return len(seen), 0, 0
}

// headlessGate is what a run with nobody in front of it always holds an
// answer for: the command, the two file tools and git's writing half. Which
// calls are put to a decision, and at which tier, is the classifier's.
func headlessGate(name string) bool {
	return name == tools.ExecCommandName || tools.IsMutating(name) || receipt.IsGitWrite(name)
}

// headlessWrites is what a run with nobody in front of it hands the git
// stager. A conversation gets nothing: it has no editor, so it has no work of
// its own to stage. Everything else stages exactly the paths its own calls
// wrote, which is the rule a session states with its changeset. ignore is
// commit.secret_ignore, the fixtures a commit may carry a credential shape in.
func headlessWrites(session chatSession, own *writtenByCalls, ignore []string) *structural.Writes {
	if session.conversation {
		return nil
	}
	return &structural.Writes{Files: own.paths, Hooks: projectTrust().RunsOwnPrograms(), SecretIgnore: ignore,
		Generated: (&quality.Runner{Workspace: "."}).Generated}
}

// headlessApproval is what the unattended approver answers a call with: the
// run's flags and its allowlist, the standing rules, the runner, the reducer
// and the record, the toolsets whose calls it runs, and what the run has
// beyond its flags. It is one value because three surfaces build the
// approver — a scripted run, and a served session twice over — and a
// signature with a parameter per toolset was one where two nils swapped in a
// call still compiled. A zero field is a run that was not handed that thing.
type headlessApproval struct {
	opts      printOpts
	allowlist []string
	// rules is the standing rules — the deny lists, the containment's
	// refusal, the working scope — in the one assembly the screen answers
	// its calls from too (unattendedRules).
	rules        approval.Router
	run          func(context.Context, string) tools.ExecResult
	red          *evidence.Reducer
	record       func(decision, reason string)
	webTools     *web.Toolset
	procSup      *process.Supervisor
	mutationHook chat.MutationHook
	mcpTools     *mcp.Toolset
	structTools  *structural.Toolset
	un           unattended
	// redirects is the run's memory of the commands it answered with the
	// editor; nil answers none.
	redirects *permission.Redirects
	// claimed is where an answered claim's paths join what this run wrote,
	// which is the list the git stager admits from (headlessclaim.go). Nil
	// refuses every claim: a run with nowhere to record one cannot stage it.
	claimed func(paths ...string)
	// perCall says the yes this approver holds was given about the one call
	// in front of it — a served client answering that call — rather than a
	// blanket --yes given before the run began. Only an answer about the
	// call answers a claim.
	perCall bool

	// recordTook is record for a verdict the classifier reached, with how
	// long it took; nil sends those through record untimed.
	recordTook func(decision, reason string, took time.Duration)
}

// headlessApprover resolves approval-gated tool calls without a prompt:
// policy decides. Safety-flagged commands are denied — there is no human to
// confirm them in a headless run — unless the run says its machine is
// disposable, and then only the rows that reach past it are. Approved results run through the
// reduction pipeline (red is nil-safe) like every other tool result. Each
// verdict is reported to record (nil-safe) as a content-free decision event.
//
// The standing rules are read before anything that can approve, --yes
// included: a headless run is the surface with nobody to ask, so a list the
// user wrote to mean "never" has to mean it here most of all. They are the
// screen's rules, asked through the same assembly; what this approver adds
// after them — the flags, the judge, a refusal where nobody can be asked — is
// its own.
//
// The containment's refusal, when the run has one, is the answer every
// command gets before policy is consulted at all: a run told to require
// containment on a host with none has nothing left to decide.
//
// un is what this run has beyond its flags: the supervisor a spawn is handed
// to, and the judge a call the flags did not answer is put to (approvals.go).
// A zero value is the surface exactly as it was — flags, or a refusal.
func headlessApprover(ctx context.Context, r headlessApproval) func(llm.ToolCall) string {
	holds := permission.Answers{Has: r.answers, Redirects: r.redirects}
	if r.procSup != nil {
		holds.Command = r.procSup.CommandOf
	}
	// The two ways of running a command differ only here: what the refusal
	// calls the call, what a malformed call is told, and what runs once it
	// is admitted.
	start := commandAdmission{
		noun:     "process start",
		denied:   "error: process start denied (",
		parseErr: func(err error) string { return "error: " + err.Error() },
		exec: func(tc llm.ToolCall, _ string) string {
			exec := func(_ context.Context, _ string, args json.RawMessage) (string, error) {
				return r.procSup.Execute(args)
			}
			return r.red.Process(tc.Name, agent.ExecuteWith(ctx, exec, tc))
		},
	}
	// Text typed into a running process is judged as a command is, and the
	// flags that answer a command's shape answer nothing about it: --yes does,
	// as it answers every command, and nothing narrower does.
	// See docs/capabilities/headless.md#auto-mode-fails-closed.
	input := commandAdmission{
		noun:     "process input",
		denied:   "error: process input denied (",
		without:  "input to a running process by default (run with --yes)",
		parseErr: func(err error) string { return "error: " + err.Error() },
		exec:     start.exec,
	}
	foreground := commandAdmission{
		noun:     "command",
		denied:   "error: command denied (",
		parseErr: func(err error) string { return "error: " + err.Error() },
		exec: func(_ llm.ToolCall, command string) string {
			// The typed result, not an output/status pair: a command that
			// never started keeps its category and one whose ending nobody
			// read keeps that, on the status line the transcript, the stream
			// and the record all read.
			// See docs/capabilities/headless.md#the-stream-is-the-record-as-it-happens.
			result := r.run(ctx, command)
			result.Output = r.red.Process(tools.ExecCommandName, result.Output)
			// The store is handed to the formatter as well as to the
			// reduction: the pipeline fails open on a result it would barely
			// shrink, and the cap below it still has a middle to put
			// somewhere the model can ask for it.
			return tools.FormatExecResultKeeping(result, r.red.Keep)
		},
	}
	return func(tc llm.ToolCall) string {
		call, callErr := permission.ClassifyCall(tc.Name, json.RawMessage(tc.Arguments), holds)
		switch {
		case !r.answers(tc.Name):
			// A call this run holds nothing for is refused below, whatever
			// its tier.
		case call.Action.Kind == permission.ActionOther && tc.Name == subagent.SpawnToolName:
			return r.approveSpawn(ctx, tc, call)
		case call.Action.Kind == permission.ActionOther:
			return r.approveServerCall(ctx, tc, call)
		case call.Action.Kind == permission.ActionFetch:
			return r.approveFetch(ctx, tc, call)
		// A process start is approved like a command: safety-flagged
		// commands are always denied headless; --yes or an allowlist match
		// opts in.
		case call.Action.Kind == permission.ActionCommand && receipt.IsProcess(tc.Name) && call.Action.Typed:
			return r.admitCommand(tc, call, callErr, input)
		case call.Action.Kind == permission.ActionCommand && receipt.IsProcess(tc.Name):
			return r.admitCommand(tc, call, callErr, start)
		case call.Action.Kind == permission.ActionCommand:
			return r.admitCommand(tc, call, callErr, foreground)
		case call.Tier == permission.TierWrite && receipt.IsGitWrite(tc.Name):
			return r.approveGitWrite(ctx, tc, call)
		case call.Tier == permission.TierWrite:
			return r.approveWrite(ctx, tc, call)
		}
		return "error: tool " + tc.Name + " cannot be approved in this session"
	}
}

// note reports a verdict to the record, which a run may not have been
// handed.
func (r headlessApproval) note(decision, reason string) {
	r.noteTook(decision, reason, 0)
}

// noteTook is note for a verdict the classifier reached, with how long it
// took.
func (r headlessApproval) noteTook(decision, reason string, took time.Duration) {
	switch {
	case took > 0 && r.recordTook != nil:
		r.recordTook(decision, reason, took)
	case r.record != nil:
		r.record(decision, reason)
	}
}

// refuse is where every one of this approver's refusals goes. The record
// takes the content-free event, and the diagnostic log takes the line a
// person reads at 3 a.m. when the run did nothing and stderr went to
// wherever the scheduler sends it. One place for both, because a refusal
// that reached one of them and not the other is a run whose record and
// whose log disagree about what happened to it.
func (r headlessApproval) refuse(tc llm.ToolCall, command, rule string) {
	r.refuseTook(tc, command, rule, 0)
}

// refuseTook is refuse for a refusal the classifier reached, with how long it
// took.
func (r headlessApproval) refuseTook(tc llm.ToolCall, command, rule string, took time.Duration) {
	r.noteTook(observe.DecisionDeny, rule, took)
	at := r.un.pos()
	permission.LogRefusal(tc.Name, command, rule, at.Turn, at.Round)
}

// answer is what a gated call gets once every standing refusal — the
// containment requirement, the deny list, the safety table — has had its
// say: the flags, then the classifier where --mode auto asked for one,
// then a refusal. ok is false with the refusal to hand back; ok is true
// with the reason code the allow is recorded under, which the caller
// notes after its own scope check, since a call refused for what it
// reaches was never allowed.
//
// The action it builds the verdict on carries no scope fields, and it is
// the caller's headlessScopeCheck rather than ResolveUnattended's own
// backstop that holds the boundary here. The two are the same rule read
// at different moments: a session resolves what a call reaches before
// the classifier sees it, so its verdict can be overruled in one place;
// an unattended run resolves it after, because the check it already had
// answers with the sentence the model reads and adds an ordinary
// directory to the scope as it goes. Whichever runs, an Allow that
// reaches somewhere the run was not given is refused before it runs.
//
// It is one method and not a branch written out at each tier because
// that order is the whole permission policy of an unattended run, and a
// tier that spelled it out again is a tier that can come to disagree.
//
// took is how long the classifier took where it was asked, and zero where a
// flag answered, for the row the caller notes the allow under.
func (r headlessApproval) answer(tc llm.ToolCall, action permission.Action, byFlag bool, flagReason, what, without string) (string, time.Duration, bool) {
	if byFlag {
		return flagReason, 0, true
	}
	decision, why, code, took := r.un.judge.judge(tc, action)
	if decision == permission.Allow {
		return code, took, true
	}
	r.refuseTook(tc, action.LogLine(), code, took)
	if r.un.judge == nil {
		return "error: " + what + " not approved: headless mode denies " + without, 0, false
	}
	return permission.UnattendedRefusedResult(what, why), 0, false
}

// answers is which calls this run has an answer for: the tools it was
// handed, and the command and the two file tools, which it always answers
// for. It is this surface's statement of what it holds and nothing more:
// the tier each call sits at, and the action the verdict is built on, are
// the classifier's, so this run cannot come to read a call's tier
// differently from the session beside it.
// See docs/capabilities/approvals-and-safety.md#one-classifier-names-a-calls-tier.
func (r headlessApproval) answers(name string) bool {
	switch {
	case r.un.sup != nil && name == subagent.SpawnToolName,
		r.mcpTools != nil && r.mcpTools.Has(name),
		r.webTools != nil && receipt.IsFetch(name),
		r.procSup != nil && receipt.IsProcess(name),
		r.structTools != nil && receipt.IsGitWrite(name),
		name == tools.ExecCommandName,
		tools.IsMutating(name):
		return true
	}
	return false
}

// approveSpawn answers a call starting a child. Starting a child is a gated
// call and is answered like the rest: --yes is the blanket yes a person gave
// the whole run, auto mode puts it to the classifier, and a run given neither
// refuses it.
//
// That one answer covers the child as well as the spawn. A child works under
// this run's policy (print.go, serve.go) and there is no second card to draw
// for the calls it goes on to make, so this is the decision — and the only
// one.
// See docs/capabilities/subagents.md#spawning-is-a-decision.
func (r headlessApproval) approveSpawn(ctx context.Context, tc llm.ToolCall, call permission.Classified) string {
	// A model the session cannot run is refused ahead of the verdict, as
	// the session refuses it ahead of its card: no classifier round is spent
	// on a spawn that cannot start.
	// See docs/capabilities/subagents.md#the-model-is-offered-the-models-it-can-name.
	if _, err := r.un.sup.CheckModel(json.RawMessage(tc.Arguments)); err != nil {
		return "error: " + err.Error()
	}
	reason, took, ok := r.answer(tc, call.Action,
		r.opts.yes, observe.ReasonHeadlessYes, "spawning an agent", "sub-agents by default (run with --yes)")
	if !ok {
		return reason
	}
	r.noteTook(observe.DecisionAllow, reason, took)
	return r.red.Process(tc.Name, agent.ExecuteWith(ctx, func(_ context.Context, _ string, args json.RawMessage) (string, error) {
		return r.un.sup.Spawn(args)
	}, tc))
}

// approveServerCall answers a server call, an external action like a fetch:
// --yes opts in, the default denies.
func (r headlessApproval) approveServerCall(ctx context.Context, tc llm.ToolCall, call permission.Classified) string {
	reason, took, ok := r.answer(tc, call.Action,
		r.opts.yes, observe.ReasonHeadlessYes, tc.Name, "external actions by default (run with --yes)")
	if !ok {
		return reason
	}
	r.noteTook(observe.DecisionAllow, reason, took)
	return r.red.Process(tc.Name, agent.ExecuteWith(ctx, r.mcpTools.Execute, tc))
}

// approveFetch answers web_fetch, an external action: --yes opts in to any
// host the deny list does not name, the default denies like every other
// gated call.
func (r headlessApproval) approveFetch(ctx context.Context, tc llm.ToolCall, call permission.Classified) string {
	// The host is on the action because it is the unit a fetch is judged
	// on: the classifier is being asked whether this page is an outbound
	// channel worth stopping for, and where the request goes is most of that
	// question.
	// The reading comes from the function every surface asks, so an
	// unattended run judges a host the way the session beside it does.
	fetchAction := call.Action
	if plan, err := r.webTools.FetchPlan(json.RawMessage(tc.Arguments)); err == nil {
		fetchAction.Host = plan.Host
	}
	var reason string
	var took time.Duration
	if r.un.conversation != nil {
		// The conversation's policy is the whole answer: it refuses a host
		// on the deny list and allows every other read, so no flag and no
		// classifier is asked. It writes its own refusal line, which is why
		// this does not go through refuse.
		decision, why := r.un.conversation.Decide(fetchAction)
		if decision != permission.Allow {
			r.note(observe.DecisionDeny, observe.ReasonCode(why))
			return permission.DeniedHostResult
		}
		reason = observe.ReasonCode(why)
	} else {
		// --yes is a yes to every gated call and never to a host the person
		// refused: the host deny list is read here, through the rules the
		// screen asks, before the flag answers and before the fetcher is
		// handed the call, so the model reads the screen's sentence. The
		// plan leaves the host off where the fetcher's own copy of the list
		// refused it, and that is the host the rules have to read.
		// See docs/capabilities/approvals-and-safety.md#a-deny-list-is-answered-before-anything-can-allow.
		if r.opts.yes {
			ruled := call
			ruled.Action = fetchAction
			if ruled.Action.Host == "" {
				ruled.Action.Host = web.FetchHost(json.RawMessage(tc.Arguments))
			}
			if refusal, refused := r.rules.Rule(approval.CallOf(tc.Name, ruled)); refused {
				r.refuse(tc, "", refusal.Code)
				return refusal.Result
			}
		}
		var ok bool
		reason, took, ok = r.answer(tc, fetchAction,
			r.opts.yes, observe.ReasonHeadlessYes, "web fetch", "external actions by default (run with --yes)")
		if !ok {
			return reason
		}
	}
	r.noteTook(observe.DecisionAllow, reason, took)
	fetch := func(c context.Context, name string, args json.RawMessage) (string, error) {
		return r.webTools.Execute(c, web.Orchestrator, name, args)
	}
	return r.red.Process(tc.Name, agent.ExecuteWith(ctx, fetch, tc))
}

// commandAdmission is what sets one way of running a command apart from the
// other, for admitCommand: the noun its refusals use and the opening of its
// safety refusal, what a call whose arguments did not parse is told, and what
// runs once it is admitted. Whether a destroying command is read against the
// directory the call names is the classification's (approval.CallOf).
type commandAdmission struct {
	noun   string
	denied string
	// without finishes the refusal a run with no judge gives: what it denies
	// by default, and the flag that opts in.
	without  string
	parseErr func(error) string
	exec     func(tc llm.ToolCall, command string) string
}

// admitCommand is the one ladder a command climbs before it runs unattended,
// whether it starts a process or runs in the foreground: the containment
// requirement, the arguments, the deny list, the safety table, the flags and
// the classifier, then the working scope. The order is the policy, so it is
// written once.
func (r headlessApproval) admitCommand(tc llm.ToolCall, call permission.Classified, callErr error, how commandAdmission) string {
	// Refused before the approval it would otherwise be given: a run that
	// requires containment has nothing to approve where none is in force,
	// and the refusal is the result the model reads.
	//
	// It is read off the rules before the arguments are, so a command whose
	// arguments did not parse is still told the one thing that would have
	// stopped it anyway.
	if r.rules.Containment != "" {
		return r.rules.Containment
	}
	if callErr != nil {
		r.redirects.Spent(callErr)
		return how.parseErr(callErr)
	}
	command := call.Action.Command
	// What the log is told of a refusal: the program a command names, and
	// nothing of text typed into one, which names none, nor of the
	// environment a start sets, whose values may be secrets.
	logged := call.Action.LogLine()
	// Before --yes and before the allowlist: a deny list that a flag could
	// out-rank would be a preference and not a rule. A destroying command
	// pointed at something this run may not destroy is answered in the same
	// place, through the function the session's policy asks, and so is a
	// line naming a path the read tools refuse.
	ruled := approval.CallOf(tc.Name, call)
	refusal, refused := r.rules.Rule(ruled)
	if !refused {
		refusal, refused = r.rules.Masked(ruled)
	}
	if !refused {
		refusal, refused = r.rules.NamedProgram(ruled)
	}
	if refused {
		r.refuse(tc, logged, refusal.Code)
		return refusal.Result
	}
	// A run that says its machine is disposable has the rows that stay on
	// it answered by --yes or the judge, and not by the allowlist: a shape
	// a person wrote down never covered a flagged command.
	// See docs/capabilities/headless.md#a-throwaway-machine-can-be-said-so.
	safe := permission.UnattendedSafety(command, r.opts.disposable)
	if call.Action.Typed {
		safe = permission.UnattendedReadingsSafety(call.Action.Readings(), r.opts.disposable)
	} else if len(call.Action.Also) > 0 {
		safe = permission.UnattendedCommandSafety(call.Action.Readings(), r.opts.disposable)
	}
	if len(safe.Risks) > 0 {
		r.refuse(tc, logged, observe.ReasonSafety)
		return how.denied + strings.Join(safe.Risks, "; ") + "); " + safe.Refusal
	}
	if r.opts.disposable {
		if why, refused := r.rules.Disposable(approval.CallOf(tc.Name, call)); refused {
			r.refuse(tc, logged, observe.ReasonSafety)
			return how.denied + why
		}
	}
	// What the allowlist and --allow answer is the command line; typed text
	// has none (Action.AllowLine), so only --yes answers it.
	byFlag, flagReason := headlessCommandFlags(r.opts, r.allowlist, call.Action.AllowLine())
	action := call.Action
	if safe.Lifted {
		byFlag, flagReason = r.opts.yes, observe.ReasonHeadlessDisposable
		action.SafetyFlagged = false
	}
	without := how.without
	if without == "" {
		without = "commands by default (run with --yes or --allow)"
	}
	reason, took, ok := r.answer(tc, action, byFlag, flagReason, how.noun, without)
	if !ok {
		return reason
	}
	// The working scope is checked before the grant is spent: an
	// allowlisted command shape is not a licence to write outside the
	// directories this run was given, and a process start is a command as
	// much as a foreground one.
	// Every reading of typed text names its own paths, each read on its own.
	writes := radius.WritePaths(command)
	for _, also := range call.Action.Also {
		writes = append(writes, radius.WritePaths(also)...)
	}
	if deny, ok := headlessScopeCheck(r.rules.Scope, r.opts.yes, writes); !ok {
		r.refuse(tc, logged, observe.ReasonOutOfScope)
		return deny
	}
	r.noteTook(observe.DecisionAllow, reason, took)
	return how.exec(tc, command)
}

// approveGitWrite answers a git write. It sits at the write tier, so it is
// answered where a file modification is answered — after the deny list,
// which reads the command line the call stands for, because a person who
// refused `git commit` refused the act and not the spelling.
func (r headlessApproval) approveGitWrite(ctx context.Context, tc llm.ToolCall, call permission.Classified) string {
	line := call.Action.Command
	if refusal, refused := r.rules.Rule(approval.CallOf(tc.Name, call)); refused {
		r.refuse(tc, line, refusal.Code)
		return refusal.Result
	}
	// A claim is read before any answer: one the tree shows unchanged is
	// refused as the screen refuses it before its card, and the rows go to
	// the judge as evidence (headlessclaim.go).
	claims, refusal := r.readClaims(tc)
	if refusal != "" {
		return refusal
	}
	action, byFlag := call.Action, r.opts.yes
	if len(claims) > 0 {
		action.Claims = structural.ClaimRows(claims)
		// --yes was given before the run and about the run's own work; a
		// claim is the model asking for a path that is not yet that, so
		// only an answer about this call — a client's, or the classifier's
		// over the claim rows — says yes to it.
		// See docs/capabilities/approvals-and-safety.md#the-writing-half-of-git-is-a-tool-too.
		byFlag = r.opts.yes && r.perCall
		if !byFlag && r.un.judge == nil {
			r.refuse(tc, line, observe.ReasonHeadlessDefault)
			return "error: a claim is answered by somebody looking at it, and this run has nobody: --yes does not answer one; run with --mode auto for the classifier to judge it, or stage only what this run recorded"
		}
	}
	// The line the call stands for travels with it, so the judge reads
	// `git commit` rather than a tool name and a blob of arguments — the
	// same reading the deny list just took.
	reason, took, ok := r.answer(tc, action,
		byFlag, observe.ReasonHeadlessYes, "git write", "writes by default (run with --yes)")
	if !ok {
		return reason
	}
	r.noteTook(observe.DecisionAllow, reason, took)
	r.recordClaims(claims)
	return r.red.Process(tc.Name, agent.ExecuteWith(ctx, r.structTools.Execute, tc))
}

// approveWrite answers a file modification.
func (r headlessApproval) approveWrite(ctx context.Context, tc llm.ToolCall, call permission.Classified) string {
	// Before --yes and before the judge, as the screen reads it before its
	// card: a path git runs is no grant's to write.
	if refusal, refused := r.rules.Rule(approval.CallOf(tc.Name, call)); refused {
		r.refuse(tc, "", refusal.Code)
		return refusal.Result
	}
	mut, mutErr := r.un.seen.PreviewMutation(tc.Name, json.RawMessage(tc.Arguments))
	edit := call.Action
	// Every file the write names: its one path, or each of an edit's list,
	// all of which the scope is asked about below.
	var touched []string
	if mutErr == nil {
		touched = []string{mut.Path}
		if len(mut.Files) > 0 {
			touched = touched[:0]
			for _, f := range mut.Files {
				touched = append(touched, f.Path)
			}
		} else {
			edit.Path = mut.Path
		}
	}
	// A file the checkout's trust covers is answered by somebody looking at
	// this call, as a claim is: --yes was given before the run, about its
	// work, and the classifier may not accept a change to what the next
	// session runs. A run with nobody to ask refuses it.
	// See docs/capabilities/approvals-and-safety.md#a-write-to-what-trust-covers-is-always-asked.
	// What the answer below is about is what the write is held to
	// (tools.WithTrustAsked).
	asked := tools.TrustAskedPaths(tc.Name, tc.Arguments)
	if _, gated := permission.TrustGated(edit); gated && (!r.opts.yes || !r.perCall) {
		r.refuse(tc, "", observe.ReasonSafety)
		return permission.TrustGatedResult
	}
	reason, took, ok := r.answer(tc, edit, r.opts.yes, observe.ReasonHeadlessYes,
		"file modification", "edits by default (run with --yes)")
	if !ok {
		return reason
	}
	if mutErr == nil {
		if deny, ok := headlessScopeCheck(r.rules.Scope, r.opts.yes, touched); !ok {
			// No command on the line, and the path is not put on one: a
			// refusal for what a call reaches is a refusal about a path, and
			// this file is shared and outlives every session that writes to
			// it.
			r.refuse(tc, "", observe.ReasonOutOfScope)
			return deny
		}
	}
	r.noteTook(observe.DecisionAllow, reason, took)
	result := agent.ExecuteWith(tools.WithTrustAsked(ctx, asked), r.un.seen.ExecuteMutating, tc)
	if r.mutationHook != nil {
		result = r.mutationHook(tc.Name, json.RawMessage(tc.Arguments), result)
	}
	return r.red.Process(tc.Name, result)
}

// headlessCommandFlags is what the run's own flags say about one command:
// --yes is the blanket answer and --allow is the list, and the reason code
// says which of the two answered so the record can tell a run that was waved
// through from one that matched a shape the person wrote down.
func headlessCommandFlags(opts printOpts, allowlist []string, command string) (bool, string) {
	switch {
	case opts.yes:
		return true, observe.ReasonHeadlessYes
	case permission.AllowlistMatches(allowlist, command):
		return true, observe.ReasonAllowlist
	}
	return false, ""
}

// unattendedRules is the standing rules of a run with nobody in front of it:
// the two deny lists from the configuration, and the run's containment — its
// working scope and the refusal it gives every command where it was told to
// contain them and cannot. It is the screen's assembly, built from the same
// facts the screen's policy is built from, so a rule added for one door is
// answered at the other. A scripted run and a served session both build their
// approvers on it, and a surface added beside them starts here.
// See docs/capabilities/approvals-and-safety.md#a-deny-list-is-answered-before-anything-can-allow.
func unattendedRules(cfg config.Config, sc *scope.Scope, containment string) approval.Router {
	return approval.Router{
		Denylist:    cfg.Behavior.CommandDenylist,
		DenyHosts:   cfg.Web.DenyHosts,
		Scope:       sc,
		Containment: containment,
		OwnPrograms: projectTrust().RunsOwnPrograms(),
	}
}

// headlessAllowlist is the commands a run's flags pre-approve: the
// configuration's allowlist, and what --allow added to it for this run.
func headlessAllowlist(cfg config.Config, opts printOpts) []string {
	return append(append([]string{}, cfg.Behavior.CommandAllowlist...), opts.allow...)
}

// onlyRegistered answers a call naming a tool this run never offered the way
// the dispatch chain answers one, rather than letting the approver behind it
// decide.
//
// The approver decides by tier: a name that mutates is a mutation and a
// command is a command, wherever the name came from and whether or not
// anything registered it. That is the right rule for a surface that
// registered the whole toolset and the wrong one for a surface that
// registered part of it — a conversation has no editor and no runner, and a
// run of one with --yes would otherwise write a file through a name it never
// offered. The model is told what it has (prompt.Toolbox), so a call to
// something else is a mistake either way; this decides which mistake it is,
// and the answer is the one the dispatch chain gives a name it does not know,
// so the model reads the same sentence whichever side of the gate the name
// fell on. That sentence names what this surface did register, which is the
// half the model cannot work out for itself: told only that `write_file` is
// unknown, a conversation's model reaches for `edit_file` next.
// See docs/capabilities/chat.md#chat-changes-nothing.
func onlyRegistered(defs []llm.Tool, next func(llm.ToolCall) string) func(llm.ToolCall) string {
	offered := make(map[string]bool, len(defs))
	names := make([]string, 0, len(defs))
	for _, d := range defs {
		offered[d.Name] = true
		names = append(names, d.Name)
	}
	return func(tc llm.ToolCall) string {
		if !offered[tc.Name] {
			return "error: " + tools.UnknownTool(tc.Name, names).Error()
		}
		return next(tc)
	}
}
