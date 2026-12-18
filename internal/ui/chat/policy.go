package chat

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/approval"
	"github.com/rfizzle/shhh/internal/observe"
	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/safety"
	"github.com/rfizzle/shhh/internal/scope"
	"github.com/rfizzle/shhh/internal/structural"
	"github.com/rfizzle/shhh/internal/todo/run"
	"github.com/rfizzle/shhh/internal/web"
)

// Session approval policy: the permission mode decides how each
// approval-gated tool call is handled — manual prompts for everything,
// accept-edits auto-allows file edits, auto defers to policy (allowlist
// rules, then the LLM classifier), and plan is read-only. The session-grant
// internals still apply inside the prompting modes: [a] on a confirm prompt
// offers the grants that call can make — for the turn or for the session,
// over the pattern the card printed or over the thing exactly as it stands —
// and a config allowlist (behavior.command_allowlist) pre-approves specific
// commands.
// Commands flagged by safety.Check always prompt, in every mode except plan
// (which refuses them like everything else).

// flowPolicy is the policy a flow holds over the session's mode while it
// runs, and the flow's name for the sentences that say so; ok is false when
// none does. A backlog run holds its current step's policy, and a grooming
// reading and a sprint plan hold plan. It is read off the flows' own state
// rather than stored, so a flow that ends by any path — its natural end,
// `/todo stop`, a cancel, a displaced turn, the session boundary — leaves
// nothing behind to clear: a stored policy whose release was missed would
// be auto left standing, which is failing open.
// See docs/capabilities/approvals-and-safety.md#a-flow-runs-under-its-own-policy.
func (m Model) flowPolicy() (mode permission.Mode, flow string, ok bool) {
	if st := m.todo.runner.state; st != nil && !st.Over() {
		if st.Mode() == run.ModeAuto {
			return permission.ModeAuto, "the backlog run", true
		}
		return permission.ModePlan, "the backlog run", true
	}
	if m.todo.groomer.going() {
		return permission.ModePlan, "the reading", true
	}
	if m.todo.planner.going {
		return permission.ModePlan, "the sprint plan", true
	}
	return 0, "", false
}

// gateMode is the mode every door reads — the verdict on a call, the
// containment refusal, the paragraph the model is sent, the classifier, the
// batch and the inbound hold: a flow's policy while one holds, the session's
// mode otherwise. The session's mode is the person's, and only the surfaces
// that show or move it read it. A flow's policy stands in for the mode
// rather than being ranked against it, because the reading flows are
// narrower than an auto session as often as a build is broader than a
// manual one. What it may not do is widen a session the person bounded to
// read-only: such a session is not let start a writing flow, and one put
// there while a flow is going reads its own bound.
// See docs/capabilities/approvals-and-safety.md#a-flow-runs-under-its-own-policy.
func (m Model) gateMode() permission.Mode {
	flow, _, ok := m.flowPolicy()
	if !ok || (m.policy.mode.ReadOnly() && !flow.ReadOnly()) {
		return m.policy.mode
	}
	return flow
}

// personsTurn reports a turn in flight that the person started while a
// backlog run holds a policy: a skill activation, a compaction, an MCP
// prompt. A steer is not one: it joins the stage turn it steers, which is
// why this reads runFrom, the turn opened, and not turnCount. The run's own
// stage turn is the one opened under the number the run recorded when it
// sent it (todoRunStep); any other turn the
// run did not send, and the run's policy was granted to its stages, not to
// whatever happens to be talking while it waits. Between turns nothing is in
// flight and this is false, so the children's ceiling and the frame go on
// reading the run's policy.
func (m Model) personsTurn() bool {
	st := m.todo.runner.state
	return st != nil && !st.Over() && m.turnInFlight() && int(m.runFrom) != m.todo.runner.turn
}

// turnMode is the mode the calls of the turn in flight are answered under,
// and so the mode the model is told: the session's mode on a turn the person
// started, the gate's otherwise. It is the verdict's reader and the
// paragraph's, and they read the same value because the model has to be told
// the mode its calls are answered under. The children's ceiling is not one of
// them: it reads gateMode, the run's policy, so that a writer a lane spawned
// is not clamped to manual mid-build by a skill turn.
// See docs/capabilities/approvals-and-safety.md#a-flow-runs-under-its-own-policy.
func (m Model) turnMode() permission.Mode {
	if m.personsTurn() {
		return m.policy.mode
	}
	return m.gateMode()
}

// flowPolicyLine is the sentence `/permissions` and the help's policy
// section add under the mode while a flow answers in another one, and empty
// while none does: the mode those lines name is the person's, and without
// it a reader told "manual" would be watching edits apply unasked.
func (m Model) flowPolicyLine() string {
	_, flow, ok := m.flowPolicy()
	if gate := m.gateMode(); ok && gate != m.policy.mode {
		return fmt.Sprintf("While %s is going it answers under %s; the mode above is yours, and it is what stands when the flow ends.", flow, gate)
	}
	return ""
}

// modePolicy assembles the agent-level policy state the mode machine decides
// with. The session's own command grants join the config allowlist, because
// they are the same kind of thing — leading words that pre-approve a command
// — and the only difference is that one of them can be revoked. The deny
// lists are the standing rules' and come from them, so the policy the mode
// reads and the rules the queue asks first are the same lists.
func (m Model) modePolicy() permission.ModePolicy {
	return m.rules().Policy(permission.ModePolicy{
		Mode:             m.turnMode(),
		AllowEdits:       m.policy.allEdits,
		AllowCommands:    m.policy.allCommands,
		EditDirs:         m.policy.editDirs,
		EditPaths:        m.policy.editPaths,
		ExactCommands:    m.policy.exactCommands,
		TurnGrants:       m.policy.turn,
		CommandAllowlist: m.allowlist(),
		AllowHosts:       m.hostAllowlist(),
		ReadOnlyExtra:    m.policy.readOnlyExtra,
		ReadOnlyDisabled: m.policy.readOnlyDisabled,
		Conversation:     m.wiring.Conversation,
	})
}

// rules is this session's standing rules: the two deny lists, the working
// scope and the directory commands run in, and the containment's refusal —
// the same assembly an unattended run answers its calls from, built here from
// what this screen was handed.
// See docs/capabilities/approvals-and-safety.md#a-deny-list-is-answered-before-anything-can-allow.
func (m Model) rules() approval.Router {
	refusal := m.containment.Refusal
	if refusal == "" && m.turnMode().ReadOnly() {
		refusal = m.containment.ReadOnlyRefusal
	}
	return approval.Router{
		Denylist:    m.policy.denylist,
		DenyHosts:   m.policy.denyHosts,
		Scope:       m.wiring.Scope,
		Workspace:   m.wiring.Workspace,
		Containment: refusal,
		OwnPrograms: m.wiring.OwnPrograms,
	}
}

// ruleCall is a request as the standing rules read it: its classification,
// built into a Call the way an unattended run builds one.
func ruleCall(req *approvalRequest) approval.Call {
	if req == nil {
		return approval.Call{}
	}
	return approval.CallOf(req.call.Name, req.class)
}

// allowlist is the config's command allowlist and the session's own, in that
// order. It allocates only where the session has added something, so the
// common case hands the config slice straight through.
func (m Model) allowlist() []string {
	if len(m.policy.commands) == 0 {
		return m.policy.allowlist
	}
	out := make([]string, 0, len(m.policy.allowlist)+len(m.policy.commands))
	return append(append(out, m.policy.allowlist...), m.policy.commands...)
}

// hostAllowlist is the config's allowed hosts and the session's own grants,
// in that order and by the same rule the command allowlist follows: it
// allocates only where the session has granted something.
func (m Model) hostAllowlist() []string {
	if len(m.policy.hosts) == 0 {
		return m.policy.allowHosts
	}
	out := make([]string, 0, len(m.policy.allowHosts)+len(m.policy.hosts))
	return append(append(out, m.policy.allowHosts...), m.policy.hosts...)
}

// ruleRefusal is the standing rules' answer to a request, asked before a
// card is built rather than after: a command the user has refused in
// advance is not a decision, so there is nothing to draw, nothing to
// batch-approve and nothing to send to the classifier. why is the sentence
// `/permissions why` prints under it, which is this screen's own: the reader
// is told the list and the key, and the model is told neither.
//
// The command lists are asked of the actions that run a command or stand
// for one, and the host list of the one action that leaves the machine. An
// edit is a different question and neither list answers it.
// See docs/capabilities/approvals-and-safety.md#a-deny-list-is-answered-before-anything-can-allow.
func (m Model) ruleRefusal(req *approvalRequest) (r approval.Refusal, why string, ok bool) {
	if req == nil {
		return approval.Refusal{}, "", false
	}
	r, ok = m.rules().Rule(ruleCall(req))
	if !ok {
		if r, ok = m.rules().Masked(ruleCall(req)); ok {
			if r.Reason == permission.DenyReasonGitPath {
				return r, gitPathWhy, true
			}
			return r, maskedWhy, true
		}
		if r, ok = m.rules().NamedProgram(ruleCall(req)); ok {
			return r, namedProgramWhy, true
		}
		return r, "", false
	}
	switch {
	case r.Reason == permission.DenyReasonHost:
		why = denyHostWhy
	case permission.IsIrreplaceable(r.Reason):
		why = irreplaceableWhy
	case r.Reason == permission.DenyReasonGitPath:
		why = gitPathWhy
	default:
		why = denylistWhy
	}
	return r, why, true
}

// irreplaceableWhy is the sentence `/permissions why` prints under a command
// refused for what it destroys. Unlike the model, the reader is told the way
// through, because it is theirs: a command typed after `!` is their own and
// nothing refuses it.
const irreplaceableWhy = "refused by rule: it destroys something no session may destroy, in any mode, " +
	"and nothing lifts that; run it yourself with ! if you mean it"

// maskedWhy is the sentence `/permissions why` prints under a command refused
// for a path it names, in the shape of irreplaceableWhy and for its reason.
const maskedWhy = "refused by rule: it names a path behind the deny mask or one of shhh's own files, in any mode, " +
	"and nothing lifts that; run it yourself with ! if you mean it"

// namedProgramWhy is the sentence `/permissions why` prints under a git
// refused for a diff driver the checkout's configuration names. The reader is
// told what lifts it, because trusting the checkout is theirs to do.
const namedProgramWhy = "refused by rule: the checkout is not trusted and its configuration names a program this git would start; " +
	"trust the checkout (/trust) if that is what you mean, or run it yourself with !"

// gitPathWhy is the sentence `/permissions why` prints under a write refused
// for the path it names: git runs or reads it as configuration on the host.
const gitPathWhy = "refused by rule: git runs or reads that path as configuration, in any mode, " +
	"and nothing lifts that; edit it yourself if you mean it"

// denylistWhy is the sentence `/permissions why` prints under a deny-list
// refusal. "A rule said no" is only actionable when the reader is told which
// rule, so it names the list and the key it is written in — the reader is the
// one person who can edit it, and the model is deliberately told neither.
const denylistWhy = "refused by the command deny list (behavior.command_denylist), " +
	"which is read before the allowlist and before the classifier"

// denyHostWhy is the sentence `/permissions why` prints under a refused
// fetch, in denylistWhy's shape and for its reason: the reader is the one
// person who can edit the list, and the model is deliberately told neither
// the key nor the file.
const denyHostWhy = "refused by the host deny list (web.deny_hosts), " +
	"which is read before a grant, before the mode and before the classifier"

// scopeSuffix qualifies an "ask" with the scoped grants that already answer
// some of it. "ask" and "ask, except in 2 directories" are different states,
// and the second one is what [a] leaves behind.
func scopeSuffix(n int, one, many string) string {
	if n == 0 {
		return ""
	}
	if n == 1 {
		return ", except in 1 " + one
	}
	return fmt.Sprintf(", except in %d %s", n, many)
}

// displayDir is how a granted directory is named on a card and in the status
// lines: the name a reader would recognise, not the one the tool call
// happened to carry.
//
// A path inside the workspace is shown relative to it, because that is how
// every other path in this product is written and because the absolute form
// pushes the rest of the key line off the card. One outside it keeps its
// absolute form — that it is somewhere else is the fact worth seeing — but is
// abbreviated from the left if it is long, since the tail is what identifies
// a directory and the head is what a reader already knows.
func displayDir(dir string) string {
	if dir == "." || dir == "" {
		return "./"
	}
	dir = strings.TrimSuffix(dir, string(filepath.Separator))
	if wd, err := os.Getwd(); err == nil {
		if rel, err := filepath.Rel(wd, dir); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			if rel == "." {
				return "./"
			}
			dir = rel
		}
	}
	return shortenDir(dir) + "/"
}

// maxDirDisplay is how wide a directory may be written before it is
// abbreviated. It is the width that leaves the rest of an 80-column card's
// key line intact, which is the line the name shares.
const maxDirDisplay = 28

func shortenDir(dir string) string {
	if len(dir) <= maxDirDisplay {
		return dir
	}
	parts := strings.Split(dir, string(filepath.Separator))
	for i := 1; i < len(parts); i++ {
		if tail := strings.Join(parts[i:], string(filepath.Separator)); len(tail)+2 <= maxDirDisplay {
			return "…/" + tail
		}
	}
	return "…/" + parts[len(parts)-1]
}

// approvalAction classifies an approval request for mode and classifier
// decisions. The working scope rides along: what the action reaches
// outside it is as much a part of the decision as what kind of action it is,
// and resolving it here means every surface that asks the policy a question
// asks it with the same facts.
func (m Model) approvalAction(req *approvalRequest) permission.Action {
	a := baseAction(req)
	reach := m.scopeReachFor(req)
	a.OutOfScope = reach.dirs
	a.ScopeSensitive = reach.class == scope.Sensitive
	a.ScopeRefused = reach.class == scope.Refused
	a.ScopeReason = reach.reason
	if a.Kind == permission.ActionCommand {
		// The action is rebuilt from the request, so a field the classifier
		// adds to what a call contributes must be copied back here too, or
		// the screen drops it. Text typed into a running process is read as a
		// line by every rule that refuses and answers to no standing rule that
		// allows.
		a.Typed = req.class.Action.Typed
		a.Earlier = req.class.Action.Earlier
		a.Also = req.class.Action.Also
		// A start's environment is part of what a standing rule answers.
		a.Env = req.class.Action.Env
		a.Irreplaceable = m.rules().Irreplaceable(ruleCall(req))
		a.Scratch = req.scratch
	}
	a.Claims = structural.ClaimRows(req.claims)
	return a
}

// baseAction is the action without the scope reading — what the request is,
// on its own terms.
func baseAction(req *approvalRequest) permission.Action {
	switch req.kind {
	case approvalExec:
		return permission.Action{
			Kind:          permission.ActionCommand,
			Command:       req.command,
			SafetyFlagged: permission.Flagged(append([]string{req.command}, req.class.Action.Also...)),
		}
	case approvalDiff:
		a := permission.Action{Kind: permission.ActionEdit, Path: req.path}
		if paths := req.editPaths(); len(req.files) > 0 && len(paths) > 0 {
			a.Path, a.Paths = paths[0], paths
		}
		return a
	}
	// A generic approval that said it sits at the write tier is judged as an
	// edit, and carries its deny line so a person's refusal of the command
	// spelling still answers first. It is read before the command fallback
	// below: the line is what the deny list matches, not what the tier is.
	if req.write {
		return permission.Action{Kind: permission.ActionEdit, Path: req.path, Command: req.command}
	}
	// A generic approval that named a host is a fetch: the host is what the
	// two host lists and a session grant are matched against, and it is read
	// before the command fallback for the reason the write tier is — what
	// the call is, not what tier it sits at, decides which rule answers it.
	//
	// The host's reading rides along, read from the call's own URL by the
	// function every surface asks, so the policy and the classifier judge
	// the fetch on what the lists say as well as on where it goes.
	if req.host != "" {
		return permission.Action{Kind: permission.ActionFetch, Host: req.host, Command: req.command,
			Reading: web.ReadFetch(json.RawMessage(req.call.Arguments))}
	}
	// A generic approval carrying a command — a process start — is
	// judged as a command: allowlist entries apply and safety flags stick.
	if req.command != "" {
		warnings := safety.Check(req.command)
		for _, also := range req.class.Action.Also {
			warnings = append(warnings, safety.Check(also)...)
		}
		if req.class.Action.Typed {
			// Each reading of the text on its own, as the classification read
			// them: a quote one leaves open must not hide the next.
			warnings = nil
			for _, reading := range req.class.Action.Readings() {
				warnings = append(warnings, safety.CheckTyped(reading)...)
			}
		}
		return permission.Action{
			Kind:          permission.ActionCommand,
			Command:       req.command,
			SafetyFlagged: len(warnings) > 0,
		}
	}
	return permission.Action{Kind: permission.ActionOther}
}

// policyDecision returns the mode verdict for an approval request and, when
// allowed, the reason shown in the transcript.
func (m Model) policyDecision(req *approvalRequest) (permission.Decision, string) {
	return m.modePolicy().Decide(m.approvalAction(req))
}

// StandingAnswer is what this screen answers a gated call with before
// anybody is asked, read through the same steps the queue takes: the
// containment requirement, the standing rules, then the mode policy. A call
// the screen cannot card at all is a refusal carrying the error the model
// reads. decision is Ask where the screen would draw a card or ask its
// classifier; result and code are what a refusal tells the model and files
// under, and code is empty for the containment's, which the record does not
// keep.
//
// It is how a reader outside the screen — the unattended surfaces' tests,
// and a client the screen's decisions move behind — reads the screen's
// answer without driving a terminal. It reads no hook, no batch answer and
// no person, which come after it on the screen and have no counterpart
// anywhere else.
func (m Model) StandingAnswer(tc llm.ToolCall) (decision permission.Decision, result, code string) {
	req, err := m.buildApprovalRequest(tc)
	if err != nil {
		m.approval.redirects.Spent(err)
		return permission.Deny, "error: " + err.Error(), ""
	}
	if refusal := m.containmentRefusal(req); refusal != "" {
		return permission.Deny, refusal, ""
	}
	if refusal, _, refused := m.ruleRefusal(req); refused {
		return permission.Deny, refusal.Result, refusal.Code
	}
	d, reason := m.policyDecision(req)
	switch d {
	case permission.Deny:
		return d, denialResult(reason, req.command, m.policy.readOnlyExtra), observe.ReasonCode(reason)
	case permission.Allow:
		return d, "", observe.ReasonCode(reason)
	}
	return permission.Ask, "", ""
}

// modeStatus describes the active mode and cycle for /permissions with no
// argument.
func (m Model) modeStatus() string {
	if m.wiring.Conversation {
		return conversationModeNote
	}
	cycle := m.policy.cycle
	if len(cycle) == 0 {
		cycle = permission.DefaultCycle()
	}
	names := make([]string, len(cycle))
	for i, mode := range cycle {
		names[i] = mode.String()
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "Mode: %s — %s.\n", m.policy.mode, m.policy.mode.Describe())
	if line := m.flowPolicyLine(); line != "" {
		sb.WriteString(line + "\n")
	}
	sb.WriteString("Cycle (Shift+Tab): " + strings.Join(names, " → ") + "\n")
	sb.WriteString("Set with /permissions <manual|accept-edits|auto|read-only|plan>; /permissions why shows the latest auto-mode denial.\n")
	sb.WriteString("/permissions grants lists what this session has stopped asking about; /permissions revoke takes it back.")
	return sb.String()
}

// policyLabel is the status bar segment for the session grants; empty
// in the default everything-prompts state.
// The turn's grants are counted here with the session's rather than in a
// segment of their own. The chip is read at a glance and answers one question
// — is anything running without asking right now — and a grant that ends with
// the turn is running without asking right now. When it ends it leaves the
// count, which is the chip saying the same thing again.
func (m Model) policyLabel() string {
	var parts []string
	live := m.liveGrants()
	switch {
	case live.AllEdits:
		parts = append(parts, "edits")
	default:
		// A scoped grant counts what it covers rather than claiming the
		// category: "edits" and "2 dirs" are different states, and the chip
		// is the only place the difference is visible at a glance. A file and
		// a directory are counted apart for the same reason — the narrow
		// grant is the one whose whole point is that it is not the directory.
		if n := len(live.EditDirs); n > 0 {
			parts = append(parts, plural(n, "dir"))
		}
		if n := len(live.EditPaths); n > 0 {
			parts = append(parts, plural(n, "file"))
		}
	}
	switch {
	case live.AllCommands:
		parts = append(parts, "commands")
	case len(live.Commands)+len(live.ExactCommands) > 0:
		parts = append(parts, plural(len(live.Commands)+len(live.ExactCommands), "command"))
	}
	if n := len(live.Hosts); n > 0 {
		parts = append(parts, plural(n, "host"))
	}
	// The role grants are counted from the session's own field rather than
	// from live grants: they have no turn-length half to fold in, which is
	// what liveGrants exists to do (policyState).
	if n := len(m.policy.roles); n > 0 {
		parts = append(parts, plural(n, "role"))
	}
	if len(m.policy.allowlist) > 0 {
		parts = append(parts, "allowlist")
	}
	if len(parts) == 0 {
		return ""
	}
	return "granted: " + strings.Join(parts, ", ")
}

// policyHelp is the approval policy as text, the way /help lays it out.
func (m Model) policyHelp() string { return helpSheet{m.policySection()}.text() }

// policySection describes the active approval policy, the last section of
// /help: a field a row, in the head column, with what it is set to beside
// it.
func (m Model) policySection() helpSection {
	status := func(on bool) string {
		if on {
			return "auto-allow (this session)"
		}
		return "ask"
	}
	s := helpSection{title: "approval policy", head: policyHeadWidth}
	row := func(head, text string) {
		r := helpRow{paras: []string{text}}
		if head != "" {
			r.head = []string{head}
		}
		s.rows = append(s.rows, r)
	}
	row("mode", fmt.Sprintf("%s (%s)", m.policy.mode, m.policy.mode.Describe()))
	if line := m.flowPolicyLine(); line != "" {
		row("", line)
	}
	live := m.liveGrants()
	row("edits", status(live.AllEdits)+scopeSuffix(len(live.EditDirs)+len(live.EditPaths), "place", "places"))
	row("commands", status(live.AllCommands)+scopeSuffix(len(live.Commands)+len(live.ExactCommands), "command shape", "command shapes"))
	if n := len(live.Hosts); n > 0 || len(m.policy.allowHosts) > 0 {
		row("hosts", fmt.Sprintf("%s fetched without asking (%d granted, %d from config)",
			plural(n+len(m.policy.allowHosts), "host"), n, len(m.policy.allowHosts)))
	}
	if n := len(m.policy.allowlist); n > 0 {
		row("allowlist", plural(n, "command pattern")+" from config auto-approve")
	}
	if n := len(m.policy.denylist); n > 0 {
		row("denylist", plural(n, "command pattern")+" from config are refused in every mode")
	}
	if live.Any() {
		row("", "/permissions grants names them; /permissions revoke takes them back")
	}
	if m.policy.readOnlyDisabled {
		row("read-only", "prompts (behavior.read_only_auto = false)")
	} else {
		row("read-only", plural(len(permission.ReadOnlyCommands())+len(m.policy.readOnlyExtra), "inspection command")+
			" run without asking (ls, cat, grep, git status, …)")
	}
	if n := len(m.scopeDirs()); n > 0 {
		row("scope", fmt.Sprintf("the session directory and %d added %s (/add-dir)", n, plural2(n, "directory", "directories")))
	} else if m.wiring.Scope != nil {
		row("scope", "the session directory; anything outside it asks (/add-dir)")
	}
	if n := len(m.writerDirs()); n > 0 {
		row("", fmt.Sprintf("%d %s inside it granted for writers (/add-dir)", n, plural2(n, "directory", "directories")))
	}
	if m.wiring.Subagents != nil {
		row("", "sub-agents inherit this mode, these grants, and the classifier")
	}
	row("", "safety-flagged commands, and anything outside the working scope, always ask")
	return s
}

// policyHeadWidth is the policy's field column: its longest name,
// `allowlist`, and the gap after it.
const policyHeadWidth = 11

// scopeDirs is what the session has added to its working scope, or nothing
// when the session has no scope wired (older tests, `shhh chat` without one).
// It is Beyond, the set the session's containment writes to: a grant of the
// checkout widens only a writer's scope and is writerDirs instead.
// See docs/capabilities/subagents.md#a-child-inherits-its-scope-not-more.
func (m Model) scopeDirs() []string {
	if m.wiring.Scope == nil {
		return nil
	}
	return m.wiring.Scope.Beyond()
}

// writerDirs are the granted directories inside the session's own checkout:
// recorded for writers, and nothing the session did not already have.
func (m Model) writerDirs() []string {
	var out []string
	for _, d := range m.wiring.Scope.Dirs() {
		if m.wiring.Scope.InRoot(d) {
			out = append(out, d)
		}
	}
	return out
}

// plural2 picks between two spellings for a count, where "dir"/"dirs" will
// not do because the word is being read in a sentence.
func plural2(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// allowlistMatches reports whether command's leading words exactly match all
// words of some allowlist entry ("go test" matches "go test ./..."). The
// matching lives in internal/agent so headless print mode applies the same
// policy.
func allowlistMatches(allowlist []string, command string) bool {
	return permission.AllowlistMatches(allowlist, command)
}

// policyState is what the session has stopped asking about, and the mode that
// frames it. allowlist comes from config; everything below it is what [a] and
// /permissions allow have granted this session. The zero value is manual mode
// with nothing granted, which is the default: everything prompts.
//
// It is one struct because a grant is only ever read against the mode it was
// made under — a directory edits are allowed in says nothing on its own — and
// because /permissions revoke has to be able to clear the whole of it.
type policyState struct {
	mode      permission.Mode
	cycle     []permission.Mode
	allowlist []string
	// denylist is the config's refusals. It is not a grant and nothing in
	// this struct can revoke it: it sits here because it is read against the
	// mode in the same breath the allowlist is, and a reader looking for
	// what answers a command should find both in one place.
	denylist []string
	// allowHosts and denyHosts are the config's two host lists
	// (web.allow_hosts, web.deny_hosts), which stand to a fetch as the two
	// command lists stand to a command.
	allowHosts []string
	denyHosts  []string
	// secretIgnore is commit.secret_ignore, the fixtures a commit made from
	// this session may carry a credential shape in (commit.go). It is no
	// grant either: it is the checkout's word on which files are fixtures.
	secretIgnore []string
	// trailers is commit.trailers, the lines a commit made from this screen
	// ends with and the card shows on its message row.
	trailers []string
	// timeout bounds one assistant-run command; zero means no ceiling.
	timeout time.Duration
	// The blanket grants: every edit, every command, until revoked. They are
	// what /permissions allow sets, and nothing else — [a] used to set them,
	// which made one keystroke on one `go test` the last time the session
	// asked about anything.
	allEdits    bool
	allCommands bool
	// The scoped grants [a] records instead: directories edits are allowed
	// under, and allowlist entries in agent.GrantPrefix's shape. /permissions
	// revoke clears all four, which is the way back that a session grant
	// never had.
	editDirs []string
	commands []string
	// The narrow widths the always-allow list offers beside those two: this
	// one file, and this one command line exactly as it stands.
	editPaths     []string
	exactCommands []string
	// turn is every grant made for the length of the open turn, which is a
	// value of its own beside the fields above rather than five more fields
	// beside them: it is read before all of them and cleared whole at the
	// turn's close, and a grant that outlived its turn because one of five
	// resets was forgotten is the failure the whole thing exists to prevent
	// (grant.go, close.go).
	// See docs/capabilities/approvals-and-safety.md#a-grant-says-when-it-ends.
	turn permission.Grants
	// hosts are the hosts [a] has granted on a fetch card, exact and never a
	// suffix. There is no blanket counterpart: "every host" is the whole of
	// the outbound channel.
	hosts []string
	// roles are the sub-agent profiles [a] has granted on a spawn card:
	// spawning one of these starts without a card. Only a role that changes
	// nothing is ever offered, so there is no blanket counterpart either —
	// "every role" would include the ones that hand back a patch, and a
	// patch is the decision the card exists for
	// (docs/capabilities/subagents.md#spawning-is-a-decision).
	//
	// They are the session's alone and have no turn-length half beside them,
	// which is why they sit here rather than in the turn's Grants: a fan-out
	// happens once in a turn, so a role granted for the turn would cover the
	// card in front of the reader and nothing after it.
	roles []string
	// Read-only inspection commands auto-run in every mode; config can
	// extend the built-in list or turn it off entirely.
	readOnlyExtra    []string
	readOnlyDisabled bool
	// netRefused is the last assistant command auto mode's network refused a
	// host, which the same line's next run is put to the person about
	// (autonet.go).
	netRefused *netRefusal
	// netDeclined are hosts the person saw refused and ran without granting.
	netDeclined []string
}
