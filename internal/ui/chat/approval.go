package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/rfizzle/agentcore/agent"
	"github.com/rfizzle/agentcore/repeat"
	"github.com/rfizzle/agentcore/secret"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/ask"
	"github.com/rfizzle/shhh/internal/changeset"
	"github.com/rfizzle/shhh/internal/diff"
	"github.com/rfizzle/shhh/internal/digest"
	"github.com/rfizzle/shhh/internal/hook"
	"github.com/rfizzle/shhh/internal/memory"
	"github.com/rfizzle/shhh/internal/observe"
	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/process"
	"github.com/rfizzle/shhh/internal/receipt"
	"github.com/rfizzle/shhh/internal/structural"
	"github.com/rfizzle/shhh/internal/subagent"
	"github.com/rfizzle/shhh/internal/tools"
	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/rfizzle/shhh/internal/ui/keys"
	"github.com/rfizzle/shhh/internal/web"
)

// GatedPreview describes what an approval-gated tool call is about to do, for
// the confirm prompt. When Path is set, OldText/NewText are shown as a
// colored unified diff; otherwise Summary is shown as a generic preview.
type GatedPreview struct {
	Action  string // short verb for the title, e.g. "write", "edit"
	Path    string
	OldText string
	NewText string
	Summary string
	// Fields is the tool's own blast-radius block — a fetch states
	// its domain and what it sends, a spawn states the scope it claims. shhh
	// cannot resolve these from the arguments the way it resolves a shell
	// command's paths, so the tool that owns them supplies them.
	Fields []GatedField
	// Title is the card's act row where the tool's name is not the act —
	// `commit 3 files` rather than `use git_write`. Empty keeps the name.
	Title string
	// DenyLine is the command line this call stands for, matched against the
	// deny list before anything can allow it. A tool with a closed verb set
	// stands for a line the person may already have refused, and a tool that
	// did not say so would be the way around the list.
	DenyLine string
	// Host is the host an outbound request leaves for, exactly as the card's
	// own field states it. It is what [a] grants and what the two host lists
	// are matched against, so the thing granted is the thing the reader read.
	// See docs/capabilities/approvals-and-safety.md#a-host-is-granted-once.
	Host string
	// Spawn is the child this call would start, on the one gated call that
	// is not a single act: a round asking for three agents is one decision
	// with a row per child, and only the tool that owns the roles can say
	// what a row says (docs/capabilities/subagents.md#spawning-is-a-decision).
	// Nil on every other call.
	Spawn *components.SpawnRow
	// Claims are the paths a git add asks for that the session's record does
	// not hold, read for this card. Answering yes is what puts them in the
	// record, which is the only thing the stager admits; no mode, grant or
	// batch answer says yes to one (claim.go).
	// See docs/capabilities/approvals-and-safety.md#the-writing-half-of-git-is-a-tool-too.
	Claims []structural.Claim
}

// GatedField is one row of a tool's blast-radius block.
type GatedField struct {
	Label  string
	Value  string
	Detail string
	// Open marks a value that leaves something open — an outbound request, a
	// writable scope — so the card can colour it and rate the card by it.
	Open bool
}

// GatedPreviewFunc builds the confirm-prompt preview for one tool call's
// arguments. An error skips the call with an error tool result, mirroring how
// invalid execute_command arguments are handled.
type GatedPreviewFunc func(args json.RawMessage) (GatedPreview, error)

// approvalKind selects which preview the confirm prompt renders for a queued
// approval-gated tool call.
type approvalKind int

const (
	approvalExec    approvalKind = iota // one-line command + safety warnings
	approvalDiff                        // colored unified diff of a file write/edit
	approvalGeneric                     // one-line summary of the tool call
	approvalMemory                      // memory proposal: scope selector with optional note
	// approvalQuestion is the model's own question, which is a decision
	// rather than an approval: it stops the turn and it is put to the
	// person, but nothing about the machine changes either way
	// (question.go).
	approvalQuestion
)

// approvalRequest is the head of the approval queue: one tool call awaiting
// the user's decision, with everything needed to preview and execute it.
type approvalRequest struct {
	call llm.ToolCall
	// class is the call's classification, with the host a fetch leaves for
	// filled in from its preview: what the standing rules read it as
	// (ruleCall).
	class   permission.Classified
	kind    approvalKind
	command string      // approvalExec: the command handed to the runner; also set for a process start so mode policy treats it as a command
	title   string      // the act, e.g. "edit main.go"
	verb    string      // approvalDiff: the action verb, e.g. "edit"
	path    string      // approvalDiff: the file being modified
	hunks   []diff.Hunk // approvalDiff: the change to show
	// files is an edit across several files, one entry per file the call
	// listed, in its order, with the change it would make there; path and
	// hunks are then empty, because no one file is what the card is about.
	// Every reader that answers for the request's file answers for each of
	// these (editPaths).
	files   []editFileChange
	summary string // one-line description for transcript entries
	// fields is a gated tool's own blast-radius block, from its
	// GatedPreview.
	fields []GatedField
	// write marks a generic approval that sits at the write tier, from the
	// classifier: mode policy answers it the way it answers an edit.
	write bool
	// host is the host a generic approval's outbound request leaves for,
	// from its GatedPreview: what [a] grants and what the host lists answer.
	host string
	// hostWarns is set when the host lists warn about host, read once when
	// the request is built because the card is rebuilt every frame and the
	// reading searches the lists on disk. It is what withholds [a].
	hostWarns bool
	// spawn is the child a spawn_agent call would start, from its
	// GatedPreview: the card's own row, the role [a] grants, and what marks
	// this decision as one a round's other spawns are answered with.
	spawn *components.SpawnRow
	// autoRule names what approved this call on the reader's behalf — the
	// mode or grant that allowed it, "classifier", or the batch — and is
	// empty on a call the reader answered at the card. It rides the request
	// to the act's own row, which is where the account is stated, and it is
	// what the changeset record's origin is taken from.
	autoRule string
	// autoCost is what that judgement took, where it took anything, which is
	// the classifier and nothing else.
	autoCost time.Duration
	// judged is the classifier's sentence on a call it would have refused
	// and a person is being asked about instead. It rides the request rather
	// than the blast-radius block, which is resolved again whenever the card
	// is rebuilt from scratch, and it is what puts the `classifier:` row on
	// the card and the safe answer at its end
	// (docs/capabilities/approvals-and-safety.md#a-judged-denial-carries-its-reason).
	judged string
	// scratch is whether the command is a delete of untracked scratch
	// inside the workspace (scratchDelete), read once where the decision is
	// armed because it asks git and walks the targets. It is what lets auto
	// mode's classifier judge a flagged command at all.
	scratch bool
	// memoryDraft is the proposed entry for approvalMemory.
	memoryDraft memory.Draft
	// question is the parsed question for approvalQuestion — the call's first
	// where it carried several, which is the one the card opens on.
	question ask.Question
	// sheet is the rest of them, where an approvalQuestion carried more than
	// one: the tabs, the answers gathered so far, and which tab has the
	// keyboard (question.go). It rides the request for the reason the dry
	// run's own two fields do — it is a fact about this call — and because it
	// has to outlive the card, which esc puts down with the answers already
	// on it. Nil is a call that asked one question.
	sheet *questionSheet
	// secret is what the lines an edit adds hold of credential shapes, as the
	// card's warning row reads it (addedSecrets). It out-ranks the mode and
	// the grants as a hook's ask does, and is empty on a clean edit.
	secret string
	// shown is the whole content a single-file write or edit leaves, as the
	// card's diff showed it, and shownSet whether there is one. A yes on the
	// card is an answer about exactly these bytes, which is what lets it
	// accept a change to a file the checkout's trust covers (trust.go).
	shown    string
	shownSet bool
	// typed is what a card for text typed into a process draws: the lines as
	// typed, where command is the lines the rules judge.
	typed string
	// mustAsk is a hook in front of this call having asked for it, or having
	// failed on a call there is somebody to ask about. It out-ranks the batch
	// approval, the mode and the classifier, all of which answer the question
	// the hook has just declined to (hooks.go).
	mustAsk bool
	// hookContext is what a hook in front of this call wanted the model to
	// read. It leads the result, where every other notice goes.
	hookContext string
	// trustAsked is the paths of the call the checkout's trust covers, read
	// when the card was built, which the write is held to.
	trustAsked []string
	// dryCommand is the harmless form of an exec card's command, for the
	// commands that have one, and dryRunning whether it is running right now
	// (run.go). Both ride the request rather than the model because they are
	// facts about this call: the next decision in the queue is a different
	// command with a different answer, and one left behind on the model
	// would be advertised over it.
	dryCommand string
	dryRunning bool
	// amendedFrom is the line the call carried, on a request whose command
	// the reader has rewritten (amend.go). It is what the card's `was` row
	// prints, what the model is told ran in place of what it asked for, and
	// what marks the transcript row as the reader's line rather than the
	// model's. Empty on every request nobody amended.
	amendedFrom string
	// explaining is whether a paragraph about this command is being read
	// right now, and explained is the paragraph once it is back, with the
	// line it was asked about (run.go). They ride the request for the reason
	// the dry run's two fields do: the answer is about this call, and one
	// left behind on the model would be shown over the next decision in the
	// queue.
	explaining bool
	explained  *explainDoneMsg
	// claims are the paths a git add asks for that the record does not hold
	// (GatedPreview.Claims). Non-empty, nothing standing answers the call:
	// the mode and the grants ask instead of allowing (permission.Action.Claims),
	// a batch answer is not carried out for it, and a yes records them.
	claims []structural.Claim
}

// editFileChange is one file of an edit across several, as the card and the
// record read it.
type editFileChange struct {
	path  string
	hunks []diff.Hunk
}

// editPaths is every file an edit request names: its list, or its one path.
// It is empty for a request that names no file.
func (r *approvalRequest) editPaths() []string {
	if len(r.files) > 0 {
		out := make([]string, len(r.files))
		for i, f := range r.files {
			out[i] = f.path
		}
		return out
	}
	if r.path == "" {
		return nil
	}
	return []string{r.path}
}

// approvedToolDoneMsg carries the executor result of an approved non-exec
// tool call.
type approvedToolDoneMsg struct {
	runID    int
	result   string
	duration time.Duration
	// evicted names the turns the changeset write dropped to stay inside its
	// bound, so the session can say so rather than losing them silently.
	evicted []int64
}

// MutationHook post-processes an applied file-modification tool result before
// it is reduced and recorded — the LSP integration uses it to append
// fresh diagnostics for the touched file so the model can self-correct in the
// same round. It runs off the UI goroutine and must return promptly (its own
// waits are bounded).
type MutationHook func(name string, args json.RawMessage, result string) string

// GatedCheckFunc is a gated tool's refusal ahead of its card: it answers for
// a call's arguments with an error where no answer the person gives could make
// the call good. It may wait on the network, so the queue runs it off the
// screen's goroutine and builds the card from what comes back
// (docs/capabilities/subagents.md#the-model-is-offered-the-models-it-can-name).
type GatedCheckFunc func(args json.RawMessage) error

// answers reports whether this session has an answer for a call to name: the
// runner where it has one, the editor's diff card for the two file tools
// whatever the toolset offered, the memory card, the question card where the
// session handed the model the tool, the process tool where it manages
// processes, and every tool that registered a preview. It is this surface's
// statement of what it holds and nothing more; the tier each call sits at is
// the classifier's.
// See docs/capabilities/approvals-and-safety.md#one-classifier-names-a-calls-tier.
func (m Model) answers(name string) bool {
	switch {
	case name == tools.ExecCommandName && m.wiring.Runner != nil,
		tools.IsMutating(name),
		// remember is always gated: agent-proposed memories persist only
		// after explicit user confirmation.
		name == memory.RememberToolName,
		// And a question always stops the turn, because a question that
		// ran without stopping would be a question nobody answered
		// (question.go). Only where the session handed the model the tool:
		// a call to a tool this run does not have is answered as one and
		// never put on a card.
		name == ask.ToolName && m.wiring.Ask,
		m.wiring.Processes.Manage != nil && name == process.ToolName:
		return true
	}
	_, ok := m.gatedTools[name]
	return ok
}

// buildInputRequest is the card for text typed into a running process: the
// act names the process, the summary is the first line as written, quoted so
// a control byte and a trailing newline are seen, and the command is the whole
// text, which the rules and the classifier read as a line. A process this
// session does not hold is the supervisor's own refusal, not a card about
// something that cannot happen.
// See docs/capabilities/approvals-and-safety.md#a-deny-list-is-answered-before-anything-can-allow.
func (m Model) buildInputRequest(tc llm.ToolCall, call permission.Classified) (*approvalRequest, error) {
	name, text, err := process.InputSummary(json.RawMessage(tc.Arguments))
	if err != nil {
		return nil, err
	}
	if snapshot := m.wiring.Processes.Snapshot; snapshot != nil {
		held, running := false, false
		for _, p := range snapshot() {
			if p.Name == name {
				held, running = true, p.Running
			}
		}
		switch {
		case !held:
			return nil, fmt.Errorf("no process named %q this session", name)
		case !running:
			return nil, fmt.Errorf("process %q has exited; its stdin is closed", name)
		}
	}
	// Two strings from one text, both formed by the process package: the
	// lines the rules judge (command, which the policy and the standing rules
	// read, and which may hold a joined reading after the typed one) and the
	// lines as typed (typed, which the card and its full view draw once).
	line := call.Action.Command
	typed := process.TypedLines(call.Action.Earlier + text)
	title := "type into process " + name
	// Where an earlier call left a line open with a backslash, the first line
	// as typed is that earlier text alone and hides this call's. The summary
	// is then the line the shell will read, the joined one, which the judged
	// reading carries after the typed one. A call that opens and continues
	// its own line is shown as typed.
	first := typed
	if call.Action.Earlier != "" {
		if joined, ok := strings.CutPrefix(process.JudgedLines(call.Action.Earlier+text), typed+"\n"); ok {
			first = joined
		}
	}
	if i := strings.IndexByte(first, '\n'); i >= 0 {
		first = first[:i+1]
	}
	return &approvalRequest{
		call:    tc,
		class:   call,
		kind:    approvalGeneric,
		title:   title,
		command: line,
		typed:   typed,
		summary: strconv.Quote(first),
	}, nil
}

// holds is what this session holds, as the classifier is handed it. The
// process tool gates on its arguments — a start launches a command and an
// input types into one, and both need approval; status, read and stop
// auto-run — so its reading goes with it where the session manages processes.
func (m Model) holds() permission.Answers {
	h := permission.Answers{Has: m.answers, Redirects: m.approval.redirects}
	if m.wiring.Processes.Manage != nil {
		h.Command = m.wiring.Processes.Command
	}
	return h
}

// requiresApproval reports whether a tool call must go through the approval
// queue instead of the auto-run executor path: the classifier puts it above
// the read tier, and this session has an answer for it.
func (m Model) requiresApproval(tc llm.ToolCall) bool {
	call, _ := permission.ClassifyCall(tc.Name, json.RawMessage(tc.Arguments), m.holds())
	return call.Gated
}

// buildApprovalRequest turns a queued tool call into its confirm prompt. What
// the call is — its tier, the command it runs — is the classifier's; which
// card shows it is this session's.
func (m Model) buildApprovalRequest(tc llm.ToolCall) (*approvalRequest, error) {
	req, err := m.buildRequest(tc)
	if req != nil {
		// What the card is asked about, as it reads now: the write refuses a
		// covered file the card did not name (tools.WithTrustAsked).
		req.trustAsked = tools.TrustAskedPaths(tc.Name, tc.Arguments)
	}
	return req, err
}

func (m Model) buildRequest(tc llm.ToolCall) (*approvalRequest, error) {
	call, callErr := permission.ClassifyCall(tc.Name, json.RawMessage(tc.Arguments), m.holds())
	if tc.Name == tools.ExecCommandName {
		if callErr != nil {
			// The classifier's own words: "invalid command arguments", or the
			// redirect a command that cannot finish is answered with.
			return nil, callErr
		}
		return &approvalRequest{
			call:    tc,
			class:   call,
			kind:    approvalExec,
			command: call.Action.Command,
			summary: firstLine(call.Action.Command),
			// The harmless form of the command, where there is one. It is
			// derived here with everything else the card states about the
			// call, not at render: the derivation reads the whole command
			// line, and the card is rebuilt every frame.
			dryCommand: dryRunForm(call.Action.Command),
		}, nil
	}

	// Memory proposals get the scope-selector prompt, never a generic card.
	if tc.Name == memory.RememberToolName {
		return m.buildMemoryApproval(tc)
	}

	// A question gets the question card, never a generic one: the card is
	// the question and its answers, and "use ask" would be a card about the
	// mechanism (question.go).
	if tc.Name == ask.ToolName {
		return m.buildQuestionApproval(tc)
	}

	// A process start is approved like a command: the card shows the
	// command text, and mode policy treats it as one (allowlist, safety).
	if m.wiring.Processes.Manage != nil && tc.Name == process.ToolName {
		if callErr != nil {
			return nil, callErr
		}
		if call.Action.Typed {
			return m.buildInputRequest(tc, call)
		}
		name, _, _ := process.StartSummary(json.RawMessage(tc.Arguments))
		title := "start process " + name
		return &approvalRequest{
			call:    tc,
			class:   call,
			kind:    approvalGeneric,
			title:   title,
			command: call.Action.Command,
			summary: title + ": " + firstLine(call.Action.Command),
		}, nil
	}

	// A registered preview overrides the built-in mutating-tool handling.
	preview, ok := m.gatedTools[tc.Name]
	if !ok {
		if !tools.IsMutating(tc.Name) {
			return nil, fmt.Errorf("tool %s cannot be approved in this session", tc.Name)
		}
		mut, err := tools.PreviewMutation(tc.Name, json.RawMessage(tc.Arguments))
		if errors.Is(err, tools.ErrGitProgramPath) {
			// No preview is drawn for a path no card can allow; the request
			// carries the classification so the standing rules refuse it
			// before any card is built.
			path := strings.Join(tools.WrittenPaths(tc.Name, tc.Arguments), ", ")
			return &approvalRequest{call: tc, class: call, kind: approvalDiff, title: "write " + path, path: path, summary: "write " + path}, nil
		}
		if err != nil {
			return nil, fmt.Errorf("invalid arguments: %w", err)
		}
		if len(mut.Files) > 0 {
			return filesApproval(tc, call, mut), nil
		}
		title := mut.Action + " " + mut.Path
		return &approvalRequest{
			call:     tc,
			class:    call,
			kind:     approvalDiff,
			title:    title,
			verb:     mut.Action,
			path:     mut.Path,
			hunks:    diff.Compute(mut.OldText, mut.NewText),
			summary:  title,
			fields:   append(executableField(mut.Executable), patternFields(mut)...),
			secret:   secret.AddedNote(mut.OldText, mut.NewText),
			shown:    mut.NewText,
			shownSet: true,
		}, nil
	}
	p, err := preview(json.RawMessage(tc.Arguments))
	if err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	if p.Path != "" {
		action := p.Action
		if action == "" {
			action = "modify"
		}
		title := action + " " + p.Path
		return &approvalRequest{
			call:    tc,
			class:   call,
			kind:    approvalDiff,
			title:   title,
			verb:    action,
			path:    p.Path,
			hunks:   diff.Compute(p.OldText, p.NewText),
			summary: title,
			fields:  p.Fields,
			secret:  secret.AddedNote(p.OldText, p.NewText),
		}, nil
	}
	summary := p.Summary
	if summary == "" {
		summary = digest.FormatArgs(tc.Arguments)
	}
	// The tool's own act where it wrote one: `use git_write` names the
	// mechanism, and a card asks about an act.
	title := "use " + tc.Name
	switch {
	case p.Title != "":
		title = p.Title
	case p.Action != "" && p.Summary != "":
		// A preview that named the act *and* wrote a one-line form of it has
		// already said what the card's first row is for — `GET
		// pkg.go.dev/context`, `call github create_issue` — so the row says
		// that instead of the tool that carries it. The card draws the line
		// once: the summary row below is dropped when it repeats this one
		// (components/approval.go).
		//
		// A tool that gave a summary and no action keeps its name, because a
		// sentence somebody wrote about a call is not reliably a statement of
		// the call, and a card that dropped the tool's name for one would
		// leave the reader nothing to check the sentence against.
		title = firstLine(p.Summary)
	}
	call.Action.Host = p.Host
	return &approvalRequest{
		call:      tc,
		class:     call,
		kind:      approvalGeneric,
		title:     title,
		command:   p.DenyLine,
		summary:   summary,
		fields:    p.Fields,
		write:     call.Tier == permission.TierWrite,
		host:      p.Host,
		hostWarns: p.Host != "" && web.ReadFetch(json.RawMessage(tc.Arguments)).Warns(),
		spawn:     p.Spawn,
		claims:    p.Claims,
	}, nil
}

// advanceApprovalQueue shows the confirm prompt for the next queued
// approval-gated tool call, or resumes the model stream once the queue is
// empty.
func (m Model) advanceApprovalQueue() (tea.Model, tea.Cmd) {
	tc, ok := m.agent.NextApproval()
	if !ok {
		return m.resumeToolLoop()
	}
	if m.approval.checks[tc.Name] != nil {
		return m.startGateCheck(tc, nil)
	}
	return m.admitApproval(tc)
}

// skipApproval answers a queued call that cannot be carded: the model reads
// the error as the call's result, the transcript files the skipped row, and
// the queue moves to the next call.
func (m Model) skipApproval(tc llm.ToolCall, err error) (tea.Model, tea.Cmd) {
	m.approval.redirects.Spent(err)
	m.agent.ResolveApproval(m.refusedResult(tc, "error: "+err.Error()))
	m.appendCallRow(tc.ID, m.skippedCallEntry(tc, err))
	m.viewport.SetLines(m.renderHistoryLines())
	m.viewport.GotoBottom()
	return m.advanceApprovalQueue()
}

// startGateCheck runs a gated tool's check in the background; what it came to
// arrives as gateCheckMsg. The session holds the decision while it runs, in
// the state a hook in front of the call holds it in, so the screen keeps
// drawing and the queue does not move: the next call is not taken until this
// one is answered. after is the hook answer that asked for the check again
// because it rewrote the arguments, nil for the call as the model made it.
func (m Model) startGateCheck(tc llm.ToolCall, after *preToolHookMsg) (tea.Model, tea.Cmd) {
	m.setTurnState(stateRunningCmd)
	m.syncViewport()
	check := m.approval.checks[tc.Name]
	runID := m.agent.RunID()
	return m, func() tea.Msg {
		return gateCheckMsg{runID: runID, call: tc, after: after, err: check(json.RawMessage(tc.Arguments))}
	}
}

// finishGateCheck applies the check's answer: a refusal is the skipped call,
// raised once, and anything else carries on to the card the queue was always
// going to build, or to the hook answer that was waiting on it.
func (m Model) finishGateCheck(msg gateCheckMsg) (tea.Model, tea.Cmd) {
	// An answer for a run that was cancelled is somebody else's.
	if msg.runID != m.agent.RunID() {
		return m, nil
	}
	if msg.err != nil {
		return m.skipApproval(msg.call, fmt.Errorf("invalid arguments: %w", msg.err))
	}
	if msg.after != nil {
		msg.after.checked = true
		return m.finishPreToolHook(*msg.after)
	}
	return m.admitApproval(msg.call)
}

// admitApproval builds the card for a queued call and puts it through the
// standing answers: everything the queue does once a call has passed its
// check.
func (m Model) admitApproval(tc llm.ToolCall) (tea.Model, tea.Cmd) {
	req, err := m.buildApprovalRequest(tc)
	if err != nil {
		return m.skipApproval(tc, err)
	}
	// A session that requires containment answers a command here, before
	// anything is drawn: the card exists to put a decision to the reader, and
	// there is no decision left when the answer is the same whichever key
	// they press. The model reads the refusal as the call's result, which is
	// where it can act on it.
	if refusal := m.containmentRefusal(req); refusal != "" {
		m.agent.ResolveApproval(m.refusedResult(req.call, refusal))
		m.appendCallRow(req.call.ID, entry{
			kind: entrySystem,
			text: "refused — nothing is containing commands in this session: " + req.summary,
			// The expansion is what the model was told, verbatim, including
			// the fix for this host: the reader is the one who can act on it.
			toolResult: refusal,
		})
		m.viewport.SetLines(m.renderHistoryLines())
		m.viewport.GotoBottom()
		return m.advanceApprovalQueue()
	}
	// A command the deny list names is answered here too, and for the same
	// reason: the list is the user's standing answer, so there is no card to
	// draw, no earlier queue list that reaches it and no classifier round to spend.
	// The row is the rule-denial row rather than a notice, because a denial
	// is a moment that mattered and the reader's next act depends on knowing
	// a rule and not a person refused it.
	if refusal, why, refused := m.ruleRefusal(req); refused {
		m.recordDecision(observe.DecisionDeny, refusal.Code)
		m.lastDenial = req.summary + " — " + why
		// Surfaces on the notice rail until the next user turn.
		m.denialNotice = req.summary
		m.agent.ResolveApproval(m.refusedResult(req.call, refusal.Result))
		m.appendCallRow(req.call.ID, deniedEntry(req, decidedByAuto, refusal.Reason, 0))
		m.viewport.SetLines(m.renderHistoryLines())
		m.viewport.GotoBottom()
		return m.advanceApprovalQueue()
	}
	// And the person's own commands, at the seam in front of the decision.
	// They run off the UI goroutine like the classifier and for the same
	// reason: a hook is a command, and a card that froze while one ran would
	// be the session stopping for something nobody is watching.
	if m.wiring.Hooks.Has(hook.PreTool, req.call.Name) {
		return m.startPreToolHook(req)
	}
	return m.armApprovalDecision(req)
}

// armApprovalDecision is everything the queue does once the standing answers
// have had their say: the card's own reading of the call, then the decision.
// It is its own function because the hook seam above is asynchronous, and the
// answer that comes back has to re-enter the queue exactly where it left —
// not at the top, where the containment refusal and the deny list would be
// asked a second time about a call they have already passed.
func (m Model) armApprovalDecision(req *approvalRequest) (tea.Model, tea.Cmd) {
	m.approval.request = req
	if req.kind == approvalExec {
		m.pendingRun = req.command
	}
	// What the decision reaches outside the working scope: resolved
	// before the blast radius because the radius block carries it as a row —
	// the card names it, the policy asks about it, and approving the call
	// grants it.
	m.approval.scope = m.scopeReachFor(req)
	// The blast radius is resolved once here, not inside View: it stats the
	// filesystem and asks git about the paths it found.
	m.approval.blast = m.resolveRadius(req)
	// A question is put to the person in every mode, because every gate
	// below this one exists to decide which *acts* stop to ask — and a
	// question is not an act. A --yes, a session grant, accept-edits and the
	// classifier would each be answering "which of these three designs" at
	// random, so none of them is given the chance
	// (docs/capabilities/coding-agent.md#the-model-can-ask). Plan mode is no
	// exception: asking changes nothing, so there is nothing to refuse. The
	// turn's own budget for questions is the one thing that answers one, and
	// it is spent here where the question is asked (question.go).
	if req.kind == approvalQuestion {
		return m.armQuestion(req)
	}
	// Agent-proposed memories always require explicit user
	// confirmation: no mode, session grant, or classifier can wave one
	// through. A read-only mode falls through to the policy below, which
	// refuses the write like any other.
	if req.kind == approvalMemory && !m.turnMode().ReadOnly() {
		if m.memoryDeclinedBefore(req) {
			return m.refuseDeclinedMemory(req)
		}
		m.recordDecision(observe.DecisionAsk, observe.ReasonMemory)
		m.openMemoryAsk(req)
		m.armConfirm(req)
		return m, nil
	}
	// A hook that asked is a card and nothing else. It sits above the batch
	// approval for the reason the deny list sits above it: an answer given
	// earlier to a different call is not an answer to this one, and a hook
	// that wanted this call seen is asking for exactly that.
	if req.mustAsk {
		m.recordDecision(observe.DecisionAsk, observe.ReasonHook)
		m.armConfirm(req)
		return m, nil
	}
	// A decision the queue list already answered is carried out when its turn
	// comes, without asking again: allowed, it runs; denied, it takes the
	// path the reader's own no takes on a card of its own (queue.go).
	if allow, answered := m.takeQueueAnswer(req); answered {
		if !allow {
			return m.declineApproval()
		}
		m.recordDecision(observe.DecisionAllow, observe.ReasonUserBatch)
		req.autoRule = batchRule
		if req.kind == approvalExec {
			return m.executeRun()
		}
		return m.executeApprovedTool()
	}
	// Mode policy: the permissive modes and session
	// grants skip the prompt, plan mode refuses the call outright, and
	// safety-flagged commands always prompt.
	decision, reason := m.policyDecision(req)
	// A write that adds a credential shape is asked in every mode and under
	// every grant, as a classifier that failed is: the plan and read-only
	// refusals stand, but nothing that would have run unasked does. An Ask
	// stays an ask too, so the classifier is never consulted about one
	// (docs/capabilities/approvals-and-safety.md#a-write-that-adds-a-secret-is-always-asked).
	//
	// A write to a file the checkout's trust covers is asked the same way and
	// for the same reason the policy asks it: the classifier is not the one
	// to accept a change to what the next session runs
	// (docs/capabilities/approvals-and-safety.md#a-write-to-what-trust-covers-is-always-asked).
	//
	// And a command whose last run auto mode's network refused a host the
	// person can grant: run again unasked it would meet the same refusal,
	// and only the person can move it (autonet.go).
	if _, gated := permission.TrustGated(m.approvalAction(req)); (req.secret != "" || gated || m.netAsk(req)) && decision != permission.Deny {
		m.recordDecision(observe.DecisionAsk, observe.ReasonSafety)
		m.armConfirm(req)
		return m, nil
	}
	switch decision {
	case permission.Allow:
		m.recordDecision(observe.DecisionAllow, observe.ReasonCode(reason))
		req.autoRule = reason
		if req.kind == approvalExec {
			return m.executeRun()
		}
		return m.executeApprovedTool()
	case permission.Deny:
		m.recordDecision(observe.DecisionDeny, observe.ReasonCode(reason))
		m.approval.request = nil
		m.pendingRun = ""
		m.approval.scope = scopeReach{}
		m.agent.ResolveApproval(m.refusedResult(req.call, denialResult(reason, req.command, m.policy.readOnlyExtra)))
		m.appendCallRow(req.call.ID, deniedEntry(req, decidedByAuto, reason, 0))
		m.viewport.SetLines(m.renderHistoryLines())
		m.viewport.GotoBottom()
		return m.advanceApprovalQueue()
	}
	// A role the reader granted at a spawn card starts without one, the way a
	// granted host fetches without one
	// (docs/capabilities/approvals-and-safety.md#a-read-only-role-is-granted-once).
	//
	// It is read after the mode and not before it: a grant answers a question
	// the mode left open, never one the mode has closed, so plan mode still
	// refuses a spawn the session waved through in some earlier mode.
	if req.spawn != nil && m.roleGranted(req.spawn.Role) {
		m.recordDecision(observe.DecisionAllow, observe.ReasonUserAlways)
		req.autoRule = observe.ReasonUserAlways
		return m.executeApprovedTool()
	}
	// In auto mode the classifier judges what the static policy would
	// ask about — except safety-flagged actions, which always prompt the
	// human, short of the one the rules prove is a clean-up of untracked
	// scratch inside the workspace
	// (docs/capabilities/approvals-and-safety.md#severity-moves-the-default).
	if m.turnMode() == permission.ModeAuto && m.classifier.judge != nil {
		if act := m.approvalAction(req); act.SafetyFlagged && !act.ScopeSensitive {
			req.scratch = m.rules().Scratch(ruleCall(req))
		}
	}
	if act := m.approvalAction(req); m.turnMode() == permission.ModeAuto && m.classifier.judge != nil &&
		(!act.SafetyFlagged || permission.ClassifierClearsScratch(act)) && !act.ScopeSensitive {
		return m.startClassifierCheck(req)
	}
	m.recordDecision(observe.DecisionAsk, observe.AskReason(m.approvalAction(req)))
	m.armConfirm(req)
	return m, nil
}

// startPreToolHook runs the hooks in front of a gated call in the
// background; what they came to arrives as preToolHookMsg.
//
// The state is the one a running command wears, because that is what this is:
// the session is holding a decision while a command of the person's own runs.
func (m Model) startPreToolHook(req *approvalRequest) (tea.Model, tea.Cmd) {
	m.setTurnState(stateRunningCmd)
	m.syncViewport()
	hooks := m.wiring.Hooks
	runID := m.agent.RunID()
	at := m.hookPos()
	call := hook.Call{ID: req.call.ID, Name: req.call.Name, Arguments: req.call.Arguments}
	return m, func() tea.Msg {
		return preToolHookMsg{runID: runID, req: req,
			verdict: hooks.PreTool(context.Background(), at, call, true)}
	}
}

// finishPreToolHook applies what the hooks said to the pending decision: a
// refusal is the rule-denial row, a rewrite rebuilds the card from the
// arguments that will actually run, and everything else carries on to the
// decision that was always going to be made.
func (m Model) finishPreToolHook(msg preToolHookMsg) (tea.Model, tea.Cmd) {
	req, v := msg.req, msg.verdict
	if !msg.checked {
		m.hookNotes(v)
	}
	if v.Denied() {
		m.recordDecision(observe.DecisionDeny, observe.ReasonHook)
		m.lastDenial = req.summary + " — " + hookWhy(v.Reason)
		// Surfaces on the notice rail until the next user turn.
		m.denialNotice = req.summary
		m.agent.ResolveApproval(m.refusedResult(req.call, hook.DeniedResult(v.Reason)))
		m.appendCallRow(req.call.ID, deniedEntry(req, decidedByAuto, hook.DenyRule(v.Reason), 0))
		m.viewport.SetLines(m.renderHistoryLines())
		m.viewport.GotoBottom()
		return m.advanceApprovalQueue()
	}
	if v.Input != nil {
		// The card is built again from the arguments that will run, so what
		// the reader is shown is what will happen and not what was asked
		// for. A rewrite the preview cannot read is the call skipped with
		// the error, exactly as invalid arguments from the model are.
		call := req.call
		call.Arguments = string(v.Input)
		// The rewrite is a call the check has not seen, so it is asked
		// again, off the screen as the first was.
		if !msg.checked && m.approval.checks[call.Name] != nil {
			return m.startGateCheck(call, &msg)
		}
		rebuilt, err := m.buildApprovalRequest(call)
		if err != nil {
			m.approval.redirects.Spent(err)
			m.agent.ResolveApproval(m.refusedResult(call, "error: "+err.Error()))
			m.appendCallRow(call.ID, m.skippedCallEntry(call, err))
			m.viewport.SetLines(m.renderHistoryLines())
			m.viewport.GotoBottom()
			return m.advanceApprovalQueue()
		}
		req = rebuilt
	}
	// Both are the hooks' to set and nothing else's: a request reaches this
	// function straight from the queue, so there is nothing here to carry
	// over from.
	req.mustAsk, req.hookContext = v.Asked(), v.Context
	m.viewport.SetLines(m.renderHistoryLines())
	m.viewport.GotoBottom()
	return m.armApprovalDecision(req)
}

// startClassifierCheck sends the pending approval to the auto-mode permission
// classifier in the background; the verdict arrives as
// classifierDoneMsg.
func (m Model) startClassifierCheck(req *approvalRequest) (tea.Model, tea.Cmd) {
	m.setTurnState(stateClassifying)
	m.syncViewport()
	ctx, cancel := context.WithCancel(context.Background())
	m.classifier.cancel = cancel
	classifier := m.classifier.judge
	runID := m.agent.RunID()
	cwd, _ := os.Getwd()
	act := m.approvalAction(req)
	creq := permission.ClassifierRequest{
		Tool:      req.call.Name,
		Arguments: req.call.Arguments,
		CWD:       cwd,
		Recent:    m.agent.RequestMessages(),
		Reading:   act.Reading,
		Claims:    act.Claims,
	}
	return m, func() tea.Msg {
		return classifierDoneMsg{runID: runID, verdict: classifier.Judge(ctx, creq)}
	}
}

// finishClassifierCheck applies the classifier's verdict to the pending
// approval: allow executes it, a no is put to the person with its reason,
// and a failed check falls back to asking the user (fail closed). A refusal
// here is a backstop's, never the classifier's.
func (m Model) finishClassifierCheck(v permission.ClassifierVerdict) (tea.Model, tea.Cmd) {
	// The verdict was billed at the provider gate as it streamed, so there is
	// nothing to add here — only the observer to nudge, because a judgement
	// the session paid for is a change to what the session has spent.
	m.notifyUsage()

	req := m.approval.request
	act := m.approvalAction(req)
	switch decision, reason := permission.ResolveAuto(act, v); decision {
	case permission.Allow:
		m.recordVerdict(observe.DecisionAllow, observe.ReasonClassifier, v.Elapsed)
		if reason != permission.ScratchReason {
			if m.approval.classifierAllowed == nil {
				m.approval.classifierAllowed = map[string]struct{}{}
			}
			m.approval.classifierAllowed[req.call.ID] = struct{}{}
		}
		req.autoRule, req.autoCost = classifierRule, v.Elapsed
		if reason == permission.ScratchReason {
			// A flagged command ran without a card, so the row says what
			// let it: the proof, which is what stood in for the card, and
			// not the judgement, which any unflagged command also gets.
			req.autoRule, req.autoCost = reason, 0
		}
		if req.kind == approvalExec {
			return m.executeRun()
		}
		return m.executeApprovedTool()
	case permission.Deny:
		m.recordVerdict(observe.DecisionDeny, observe.ReasonClassifier, v.Elapsed)
		why := req.summary + " — " + reason
		m.lastDenial = why
		m.approval.request = nil
		m.pendingRun = ""
		m.approval.scope = scopeReach{}
		m.agent.ResolveApproval(m.refusedResult(req.call, denialResult(reason, req.command, m.policy.readOnlyExtra)))
		// The outcome column names the rule, not the judgement: it is a
		// closed vocabulary and the classifier's sentence is prose
		// (docs/interface/principles.md#closed-vocabularies). The sentence
		// goes under the row instead, whole, where the call it judged is —
		// and nothing is left on the frame, which says what the session is
		// doing now and not what it did three rounds ago
		// (docs/capabilities/approvals-and-safety.md#a-judged-denial-carries-its-reason).
		m.appendCallRow(req.call.ID, deniedEntry(req, decidedByAuto, classifierRule, v.Elapsed).withDenyWhy(why))
		m.viewport.SetLines(m.renderHistoryLines())
		m.viewport.GotoBottom()
		return m.advanceApprovalQueue()
	}
	// Ask: the classifier said no, failed closed, the safety backstop fired,
	// or the host's standing overruled a yes — the user decides, never a
	// silent allow.
	resolved, why := permission.ResolveAuto(act, v)
	if permission.JudgedDenialAsks(act, v) {
		// The classifier's verdict is recorded as the verdict it was, and
		// the person's answer as a row of its own when the card is answered,
		// so the record can say how often the two disagreed. The card carries
		// the sentence the reader is answering, and its safe answer last
		// (docs/capabilities/approvals-and-safety.md#the-classifier-fails-closed).
		m.recordVerdict(observe.DecisionDeny, observe.ReasonClassifier, v.Elapsed)
		req.judged = why
		m.armConfirm(req)
		return m, nil
	}
	if code := observe.HostReason(web.StandingOf(why)); resolved == permission.Ask && code != "" && !v.Failed {
		// The card says so, because this is the one card a person would not
		// otherwise expect: the classifier said yes, and the lists said the
		// host is theirs to answer for
		// (docs/capabilities/approvals-and-safety.md#a-host-is-read-against-the-world-before-it-is-judged).
		m.recordVerdict(observe.DecisionAsk, code, v.Elapsed)
		standing := GatedField{Label: "standing", Value: why,
			Detail: "the classifier would have allowed it; the lists put it to you", Open: true}
		req.fields = append(req.fields, standing)
		// The block the card draws was resolved from the fields when the
		// decision was armed, before the classifier was asked, so the row
		// joins that block here rather than waiting on a second resolution
		// that nothing would make.
		m.approval.blast.addStanding(standing)
		m.armConfirm(req)
		return m, nil
	}
	if v.Failed {
		m.recordVerdict(observe.DecisionAsk, observe.ReasonClassifierFailed, v.Elapsed)
		// The notice is about this call, so it goes where the call's row
		// will: in the call's place in its round, just in front of the row
		// the card's answer files there, rather than at the end of the feed
		// under the calls that ran while this one waited (queue.go).
		m.appendCallRow(req.call.ID, entry{kind: entrySystem, text: "classifier unavailable (" + v.Reason + "); asking you instead"})
		m.viewport.SetLines(m.renderHistoryLines())
		m.viewport.GotoBottom()
	} else {
		m.recordDecision(observe.DecisionAsk, observe.ReasonSafety)
	}
	m.armConfirm(req)
	return m, nil
}

// refusedResult is a gated call that never ran, as the model reads it. Every
// way this session refuses one goes through it, so the repeat detector sees
// the whole tier the way the unattended drivers' single wrapped approver does
// — an edit refused for the same reason twice is told it has been refused
// before, rather than proposed a third time. That includes a decline the
// reader typed: the row that says so is on their screen and not in the
// conversation, and the model reads only the result (repeat.go).
func (m *Model) refusedResult(tc llm.ToolCall, content string) string {
	out := m.wiring.Repeats.Notice(tc.Name, json.RawMessage(tc.Arguments), content)
	if repeat.IsRepeatNotice(out) {
		m.signal(observe.SignalRepeat, tc.Name)
	}
	return out
}

// denialResult is the tool result for a call the session refused without
// asking: the refusing mode's own sentence, the scope's when the path is one
// no grant can reach, and the classifier's reason otherwise.
func denialResult(reason, command string, extra []string) string {
	switch {
	case reason == permission.DenyReasonDenylist, permission.IsIrreplaceable(reason):
		return permission.RuleRefusedResult(reason)
	case reason == permission.DenyReasonHost:
		return permission.DeniedHostResult
	case reason == permission.ModePlan.String()+" mode", reason == permission.ModeReadOnly.String()+" mode":
		return permission.ModeRefusedResult(reason, command, extra)
	case strings.HasPrefix(reason, "outside the working scope"):
		return permission.ScopeRefusedResult(reason)
	}
	return "error: auto mode denied this tool call: " + reason
}

// applyScopeGrant records the pending decision's out-of-scope directories in
// the working scope and says so in the transcript. It runs on the one path
// every approval takes on its way to executing, so no key has to remember to
// call it and none of them can widen the scope without saying so.
func (m *Model) applyScopeGrant() {
	reach := m.approval.scope
	m.approval.scope = scopeReach{}
	if note := m.grantScope(reach); note != "" {
		m.noteGrant(note)
	}
}

// takeDraftNote is the note an answer goes out with: whatever the draft
// holds at the moment of the key, which is then the answer's and leaves the
// box (docs/capabilities/approvals-and-safety.md#a-no-can-say-why-and-a-yes-can-say-what-next).
//
// The note costs no key and no field of its own. A card that lands on a
// sentence waits for the handover, so the sentence under it is the one the
// reader was writing when the question arrived — usually about the very act
// it asks about — and the answer they give next is what it was for. A reader
// who wants to say why without having been typing types it, hands the
// keyboard over, and answers.
//
// It is the session's own decision only. A /run the reader typed has no model
// to correct, a memory proposal answers on its own surface, and a child's
// routed request answers over a channel that carries a boolean; on all three
// the draft is left alone. So is the draft while the reader is attached to
// a child, where what is typed is that child's steer and not the session's
// note. And so is a draft with something staged on it — an image or a folded
// paste is a message, and a note is a sentence the model reads in place of a
// refusal, so taking the words without what they fold would send half of it
// and drop the rest.
func (m *Model) takeDraftNote() string {
	if m.approval.request == nil || m.memoryAsk != nil || m.attachedTo != "" || len(m.attachments) > 0 {
		return ""
	}
	note := strings.TrimSpace(m.input.Value())
	if note == "" {
		return ""
	}
	m.clearDraft()
	return note
}

// approvePending is the allow, with the reader's sentence if they wrote one.
//
// The sentence goes out through the steering channel a message typed while
// the turn works already uses (stream.go): it has the gutter mark, it has the
// notice-rail count, and it is already understood as "change what you are
// doing", so a second channel spelled differently would be a second answer to
// the same question. It is not machine-authored — the reader wrote it — so it
// resets the round count and joins the conversation as their own words, which
// is what a steer typed into the draft a second later would have done.
func (m Model) approvePending(note string) (tea.Model, tea.Cmd) {
	if note != "" {
		m.steering = append(m.steering, steeringItem{text: note, id: m.queue.next(), kind: queuedNote})
	}
	if m.approval.request != nil {
		m.recordDecision(observe.DecisionAllow, observe.ReasonUser)
	}
	if m.approval.request != nil && m.approval.request.kind != approvalExec {
		return m.executeApprovedTool()
	}
	return m.executeRun()
}

// declineApproval records an error tool result for the pending call and moves
// on to the next queued approval.
func (m Model) declineApproval() (tea.Model, tea.Cmd) { return m.declineApprovalWith("") }

// declineApprovalWith is the same decline carrying the reader's own sentence,
// which is the whole of what the model is told
// (docs/capabilities/approvals-and-safety.md#a-no-can-say-why-and-a-yes-can-say-what-next).
//
// The three fixed sentences below say only that the call was refused, which
// the reader's sentence says better and more usefully: a result carrying both
// would make the model read past the boilerplate to reach the correction, and
// the exec and memory variants would each add a second way of saying no. What
// stays is the tier marker every refusal in the product carries, so a refusal
// is still a refusal on the wire and not output the call produced.
//
// An empty sentence is not a sentence, and takes the fixed one unchanged: a
// reader who answered over an empty draft meant the plain answer, and the
// model must not be able to tell the two paths apart.
func (m Model) declineApprovalWith(note string) (tea.Model, tea.Cmd) {
	m.recordDecision(observe.DecisionDeny, observe.ReasonUser)
	req := m.approval.request
	m.approval.request = nil
	m.pendingRun = ""
	m.approval.scope = scopeReach{}
	content := "error: the user declined this tool call"
	switch req.kind {
	case approvalExec:
		content = "error: the user declined to run this command"
	case approvalMemory:
		content = "error: the user declined to save this memory; do not re-propose it this session"
		// Every way of saying no to a memory ends here — the card's own
		// row, Esc, a queue answer — so this is the one place the no is
		// written down for the sessions after this one.
		m.recordMemoryDecline(req)
	}
	// A claim refused is refused by name, so the model reads which paths
	// stay out of the record rather than a no it has to guess the reach of.
	if len(req.claims) > 0 {
		content = "error: the user declined the claim on " + claimPaths(req.claims) + "; it is not this session's to stage"
	}
	if note != "" {
		content = "error: " + note
	}
	m.agent.ResolveApproval(m.refusedResult(req.call, content))
	m.appendCallRow(req.call.ID, deniedEntry(req, decidedByYou, "", 0).withDenyNote(note))
	m.viewport.SetLines(m.renderHistoryLines())
	m.viewport.GotoBottom()
	return m.advanceApprovalQueue()
}

// deniedEntry is the transcript row for a refused call: the same activity row
// every other call gets, with ⊘, the decider's name and a duration field
// saying it never ran (docs/interface/principles.md#closed-vocabularies). A
// denial is a moment that mattered, so the row keeps its mutation rail —
// which is why it is a row and not a system notice
// (docs/interface/principles.md#weight-tracks-risk).
func deniedEntry(req *approvalRequest, decider, rule string, elapsed time.Duration) entry {
	return entry{
		kind:     entryTool,
		toolName: req.call.Name,
		toolArgs: req.call.Arguments,
		deniedBy: decider,
		denyRule: rule,
		duration: elapsed,
	}
}

// withDenyNote folds the reader's sentence under the denied row rather than
// into its outcome field: the outcome column states who refused, in the
// closed vocabulary every row's outcome comes from, and a sentence clipped
// into it would be a reason nobody could read
// (docs/interface/principles.md#fold-never-hide). It is the row's body, so it
// opens with the row and is carried verbatim.
//
// Only a reader's denial can have one. A rule that matched has nothing to say
// beyond which rule it was; a rule that judged says it through withDenyWhy
// (docs/capabilities/approvals-and-safety.md#denials-are-two-different-facts).
func (e entry) withDenyNote(note string) entry {
	e.denyNote = note
	return e
}

// withDenyWhy folds a judgement's account under the row it refused: the call
// and the sentence the judge gave for it, in the shape `/permissions why`
// prints, because the two are the same fact asked in two places. The session
// summary answers "what was the last one"; the row answers "why was this
// one", which is the question a reader scrolling back to a refusal has
// (docs/capabilities/approvals-and-safety.md#a-judged-denial-carries-its-reason).
func (e entry) withDenyWhy(why string) entry {
	e.denyWhy = why
	return e
}

// executeApprovedTool runs an approved non-exec tool call through the tool
// executor in the background; the result arrives as approvedToolDoneMsg.
func (m Model) executeApprovedTool() (tea.Model, tea.Cmd) {
	// An approved call that reaches outside the working scope puts what it
	// reaches into the scope: the approval is the answer to "is this
	// directory part of the work", and an answer the scope did not record is
	// one the next call would ask again.
	m.applyScopeGrant()
	m.setTurnState(stateRunningCmd)
	m.syncViewport()
	a := m.agent
	runID := a.RunID()
	call := m.approval.request.call
	// A spawn may hand the child this conversation's last turns. They are
	// copied here, on the goroutine that owns the conversation, because the
	// call runs on another one and a cancel pressed meanwhile appends to the
	// conversation it would be reading
	// (docs/capabilities/subagents.md#what-they-share).
	if call.Name == subagent.SpawnToolName && m.wiring.Subagents != nil {
		turns := append([]llm.Message(nil), a.Messages()...)
		m.wiring.Subagents.SetConversation(func() []llm.Message { return turns })
	}
	// Built-in mutating tools run through their own dispatcher; the session
	// executor (the auto-run read-only path) never learns them. A registered
	// gated tool keeps the session executor. The session executor is already
	// wrapped by the reduction pipeline, so only the direct mutating
	// dispatch reduces here.
	_, registered := m.gatedTools[call.Name]
	mutating := !registered && tools.IsMutating(call.Name)
	reduce := m.wiring.Evidence.Reduce
	mutated := m.wiring.MutationHook
	// A registered gated tool goes back through the session executor, which
	// the detector already wraps, so only the direct mutating dispatch is
	// noted here — the same reason the reduction is applied only here.
	// It is applied last, where the executor's wrapper sits: outside the
	// reduction, so the notice leads the result the model is really handed.
	repeats := m.wiring.Repeats
	if !mutating {
		repeats = nil
	}
	// The changeset record is taken around the call, on this goroutine: the
	// file as it is now, then the file the call leaves behind. Both
	// reads happen next to the write, so a file that changed underneath the
	// approval preview is recorded as it really was, not as it was previewed.
	record := m.changeRecorder()
	// A claim answered yes becomes the session's record of the path here,
	// before the call runs, because the record is what the stager admits
	// (claim.go).
	m.recordClaims(m.approval.request)
	// What a hook in front of this call wanted the model to read leads the
	// result, where every other notice goes (hooks.go).
	lead := m.approval.request.hookContext
	// A yes the reader gave on this card to a write the checkout's trust
	// covers is their acceptance of what the card showed; nil for any other
	// call (trust.go).
	accept := m.trustCardWrite(m.approval.request)
	// The call runs under the context the screen holds, so a stop reaches it
	// where it runs rather than only drawing its row
	// (docs/capabilities/coding-agent.md#a-tool-stops-with-the-turn).
	trustAsked := m.approval.request.trustAsked
	m.endToolRound()
	ctx, cancel := context.WithCancel(context.Background())
	m.calls = &callTable{}
	m.calls.put(ctx, call, cancel, nil, "host")
	return m, func() tea.Msg {
		// Ended once it has returned, so the manager stops listing it.
		defer cancel()
		var result string
		before := record.before()
		start := time.Now()
		if mutating {
			write := func() {
				result = agent.ExecuteWith(tools.WithTrustAsked(ctx, trustAsked), tools.ExecuteMutating, call)
			}
			if accept != nil {
				accept(write)
			} else {
				write()
			}
			if mutated != nil {
				result = mutated(call.Name, json.RawMessage(call.Arguments), result)
			}
			if reduce != nil {
				result = reduce(call.Name, result)
			}
			result = repeats.Notice(call.Name, json.RawMessage(call.Arguments), result)
		} else {
			result = a.ExecuteCall(ctx, call)
		}
		if lead != "" {
			result = lead + "\n" + result
		}
		evicted := record.after(before)
		return approvedToolDoneMsg{runID: runID, result: result, duration: time.Since(start), evicted: evicted}
	}
}

// changeRecording captures one approved file modification for the changeset
// store. It is built on the UI goroutine and used on the executor's, which is
// why it carries plain values and a store that locks.
type changeRecording struct {
	store   *changeset.Store
	tracker *changeset.Tracker
	turn    int64
	// paths is every file the call names: one for an ordinary edit or write,
	// each of the list for an edit across files. Each is read either side of
	// the call and recorded as a record of its own, so review and undo take
	// them one file at a time.
	paths  []string
	origin changeset.Origin
}

// changeRecorder describes what this approval would record. A call with no
// file behind it (a command, a memory, a generic tool) records nothing.
func (m Model) changeRecorder() changeRecording {
	req := m.approval.request
	if req == nil || req.kind != approvalDiff || len(req.editPaths()) == 0 {
		return changeRecording{}
	}
	origin := changeset.Approved
	if req.autoRule != "" {
		origin = changeset.AutoApproved
	}
	return changeRecording{
		store:   m.changes,
		tracker: m.wiring.Tracker,
		turn:    m.turnCount,
		paths:   req.editPaths(),
		origin:  origin,
	}
}

// fileState is a file as it was at one moment: content, permissions, and
// whether it was there at all.
type fileState struct {
	text   string
	exists bool
	track  changeset.Tracking
	// mode is zero where there was no file to have permissions. The record
	// keeps it so undo can put a file the turn deleted back the way it found
	// it, executable bit included.
	mode os.FileMode
}

// before reads the file the approved call is about to modify, along with
// whether git knew about it — the input to the reversibility line elsewhere
// in the UI.
func (c changeRecording) before() []fileState {
	states := make([]fileState, len(c.paths))
	for i, p := range c.paths {
		states[i] = readFileState(p, c.origin == changeset.ByPerson)
		states[i].track = c.tracker.Track(p)
	}
	return states
}

// after records what the call actually left behind and returns the turns
// evicted by the write. The gate is the content, not the tool's own account
// of itself: a call that changed nothing records nothing, and a call that
// changed a file records it whatever it went on to report. Undo depends on
// the store knowing everything the workspace lost.
//
// An edit across files is recorded the same way, file by file: a list whose
// third write failed left the first two changed and the rest as they were,
// and reading each file is what records exactly the two — the tool's own
// account of how far it got is not what undo trusts.
func (c changeRecording) after(before []fileState) []int64 {
	var evicted []int64
	for i, p := range c.paths {
		evicted = append(evicted, c.record(p, before[i])...)
	}
	return evicted
}

// record files one path's change in the turn.
func (c changeRecording) record(path string, before fileState) []int64 {
	now := readFileState(path, c.origin == changeset.ByPerson)
	return c.store.Add(c.turn, changeset.Record{
		Path:         path,
		Before:       before.text,
		After:        now.text,
		BeforeExists: before.exists,
		AfterExists:  now.exists,
		BeforeMode:   before.mode,
		// The after side is read for the same reason the before side is: a
		// change of permissions and nothing else is still a change. The
		// tools here do not make one — an existing file keeps the mode it
		// has — so this records nothing today and records it the day one
		// does, rather than being the seam where a mode is lost again.
		AfterMode: now.mode,
		Agent:     changeset.MainAgent,
		Origin:    c.origin,
		Track:     before.track,
	})
}

// readFileState reads a file, reporting a missing one as absent rather than
// as an error: a write that creates a file has no before-content, and that is
// the fact the record needs.
//
// A change the model made is read through the file the guard judged, the same
// open its write used, so a link re-pointed into the deny mask puts none of
// the masked file's bytes in the record. The person's own save is read by its
// name, as it is written.
func readFileState(path string, byPerson bool) fileState {
	var f *os.File
	var err error
	if byPerson {
		f, err = os.Open(path)
	} else {
		f, err = tools.OpenJudged(path)
	}
	if err != nil {
		return fileState{}
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		return fileState{}
	}
	st := fileState{text: string(data), exists: true}
	if fi, err := f.Stat(); err == nil {
		// Permission bits only. Ownership and times are not the session's to
		// give back: no edit here ever changed them.
		st.mode = fi.Mode().Perm()
	}
	return st
}

// approvalCard assembles the components.ApprovalCard
// (docs/interface/surfaces.md#the-approval-card) for the pending approval or
// /run confirmation. Both the confirm prompt's rendering and its key handling
// flow through this one card. While the user is attached to a child, the
// orchestrator's own card is labeled so it is never mistaken for the focused
// agent's.
func (m Model) approvalCard() *components.ApprovalCard {
	card := m.buildApprovalCard()
	if m.attachedTo != "" {
		card.Title = "orchestrator · " + card.Title
	}
	// Whether the card's keys are live at all is not the card's to decide
	// (invariant 5): it depends on which surface holds the keyboard.
	m.applyNotYetLive(card)
	m.applyCommandEdit(card)
	m.applyGrantChoice(card)
	// The card offers `?` wherever the register row answers it (keylist.go).
	_, card.KeyList = m.confirmKeyList()
	return card
}

// applyCommandEdit puts the open command field on the card. The field is the
// model's because the card is rebuilt every frame and what is being typed is
// not (amend.go).
func (m Model) applyCommandEdit(card *components.ApprovalCard) {
	e := m.approval.edit
	if e == nil {
		return
	}
	card.AmendOpen, card.AmendRefused = true, e.refused
	card.AmendField = e.drawn(m.contentWidth()).View()
}

// actGlyph is the glyph a card's first body row opens with: the one the
// activity row this call is about to become will carry, so the decision and
// the record of it are read by the same mark. The kinds that never reach a
// card — a thought, a summary, a published report — fall to the read glyph
// with every other call that touched nothing of the workspace.
func actGlyph(kind components.ActivityKind) string {
	switch kind {
	case components.ActivityCommand, components.ActivityEdit,
		components.ActivityRemote, components.ActivitySubagent:
		return components.KindGlyph(kind)
	}
	return components.KindGlyph(components.ActivityTool)
}

func (m Model) buildApprovalCard() *components.ApprovalCard {
	card := &components.ApprovalCard{
		MaxLines: m.maxConfirmPanelHeight(),
		// The card is rebuilt every frame, so its scroll rides the model
		// and is reset whenever the card changes (armConfirm).
		BodyOffset: m.approval.scroll,
		PanOffset:  m.approval.pan,
	}
	req := m.approval.request
	// Where this decision sits in the round, and the row of [a]'s list that
	// answers the rest of its category along with it.
	card.QueuePos = m.queuePosition()
	if card.Batch = len(m.approval.batch) > 0; card.Batch {
		card.BatchHint = fmt.Sprintf("answer all %d in one list", len(m.approval.batch)+1)
	}
	// The blast-radius block, resolved when the decision was armed.
	// It also carries the safety risks, so the card states severity and
	// warnings from one source rather than two.
	m.approval.blast.applyTo(card)
	// Deferred, because the variants below decide the grant key and a
	// judged card withdraws it once they have.
	if req != nil {
		defer judgedBy(card, req.judged)
	}

	if req == nil || req.kind == approvalExec {
		card.Variant = components.ApprovalCommand
		card.Title = "Approve command"
		card.Answer = "run it once"
		// Enter opens the command card's own full view — the whole command,
		// the warnings and the blast radius, unclipped, and what it does
		// where a model is configured to say — the way it opens an edit's
		// diff (docs/interface/surfaces.md#the-approval-card).
		card.FullDiff = true
		card.FullLabel = "full view"
		if m.explains(req) {
			card.FullLabel += ", and " + explainHeading
		}
		// The line, and the `$` that says it is a line. Who asked for it is
		// not on the row: a card the model raised and a card `/run` raised
		// are the same decision about the same command, and the reader is
		// answering the command either way.
		card.ActGlyph, card.Act = "$", firstLine(m.pendingRun)
		// A line the reader wrote says so on the rail and prints the line it
		// replaced under the act row: the card is about their command now,
		// and a card that looked identical to the one the model asked for
		// would be the one thing this key must never leave behind
		// (docs/capabilities/approvals-and-safety.md#an-amended-command-is-a-new-command).
		if req != nil && req.amendedFrom != "" {
			card.Amended = true
			card.Was = firstLine(req.amendedFrom)
		}
		// [a] is offered only for assistant commands without safety warnings:
		// flagged actions can never be pre-approved, and /run stays manual.
		// The card says why it is missing rather than omitting it silently.
		//
		// What it leads to is named on the card, because a key whose scope is
		// not stated is a key pressed on a guess: the reader sees `go test`
		// before they widen anything, not `commands` after they have. How
		// long the grant lasts is the list's own to say, one press later, on
		// the row that makes it (grant.go).
		if req != nil && len(card.Warnings) == 0 {
			if prefix := permission.GrantPrefix(req.command); prefix != "" {
				card.AllowAlways = true
				card.AlwaysHint = "allow " + strconv.Quote(prefix) + " without asking"
				// A command that writes outside the working scope is granting
				// two things at once, and the key says both: [y]
				// would add the directory for this session, [a] adds it and
				// stops asking about this shape of command as well.
				if m.approval.scope.any() {
					card.AlwaysHint += ", and " + displayDir(m.approval.scope.first()) + " with it"
				}
			}
		}
		m.netHint(req, card)
		card.ExtraHints = append(dryRunOffer(req), amendOffer(req)...)
		return card
	}

	card.ActGlyph, card.Act = actGlyph(m.toolKind(req.call.Name)), req.title
	// A spawn is read off the request rather than off the kind: it arrives as
	// a generic gated call like every other tool, and what makes it its own
	// variant is the child it would start.
	switch {
	case req.kind == approvalDiff:
		card.Variant = components.ApprovalEdit
		card.Title = "Approve edit"
		card.Hunks = req.hunks
		card.Syntax = diffSyntax(req.path)
		card.FullDiff = len(req.hunks) > 0
		card.FullLabel = "full diff"
		card.Answer = "apply the change"
		if len(req.files) > 0 {
			// One card for an edit across files: each file under its own row
			// with its counts, scrolled as one body. There is no single diff
			// to open full screen, and no grant: [a] is offered over a
			// file's directory, and a list can span several, so a grant
			// from this card would be a reach nobody read
			// (docs/capabilities/coding-agent.md#the-built-in-tools-come-before-the-shell).
			card.Files = make([]components.EditFile, len(req.files))
			for i, f := range req.files {
				card.Files[i] = components.EditFile{Path: f.path, Hunks: f.hunks, Syntax: diffSyntax(f.path)}
			}
			card.Hunks, card.FullDiff = nil, false
			if len(card.Warnings) == 0 && card.Footnote == "" {
				card.Footnote = keys.Bracket(keys.Decision.Always) + " always — not offered: an edit across files is answered once"
			}
			break
		}
		// No grant of any length on a flagged card, here as on the command
		// card above: "only for a minute" is still blanket, and a flagged
		// action is never blanket-approved
		// (docs/capabilities/approvals-and-safety.md#a-grant-says-when-it-ends).
		if len(card.Warnings) == 0 {
			card.AllowAlways = true
			card.AlwaysHint = "allow edits in " + displayDir(filepath.Dir(req.path)) + " without asking"
			if m.approval.scope.any() {
				card.AlwaysHint += " and add it to the working scope"
			}
		}
	case req.spawn != nil:
		m.applySpawnCard(card, req)
	default:
		card.Variant = components.ApprovalGeneric
		card.Title, card.Answer = receipt.ApprovalWords(req.call.Name)
		// The card shows the first line of typed text and a count, so enter
		// opens all of it: the reader answers for what they were shown.
		if req.class.Action.Typed {
			card.FullDiff, card.FullLabel = true, "full text"
		} else if len(req.class.Action.Env) > 0 {
			// A row clips a long value, and a pair the reader could not read
			// to its end is a pair they did not approve.
			card.FullDiff, card.FullLabel = true, "full environment"
		}
		// The row the card would draw, against the row it already has: a
		// summary of several lines is compared by the line the card would
		// take from it, because the act above was taken from that same line
		// and a comparison against the whole would say they differ and print
		// it twice.
		if line := firstLine(req.summary); line != req.title {
			card.Summary = line
		}
		// A request that names a host offers [a], and the key says the host
		// rather than the category: what the reader read on the card's own
		// domain row is exactly what pressing it grants, and a page from the
		// same site is then not a card at all.
		//
		// Not on a host the lists warn about, at any width or in any mode: a
		// grant is a standing yes, and a warning asks for each fetch to be
		// answered on its own, so the card says why the key is missing.
		// web.allow_hosts is still the person's way to vouch for it
		// (docs/capabilities/approvals-and-safety.md#a-host-is-granted-once).
		switch {
		case req.host == "" || len(card.Warnings) > 0:
		case req.hostWarns:
			if card.Footnote == "" {
				card.Footnote = keys.Bracket(keys.Decision.Always) + " always — not offered: the lists warn about it"
			}
		default:
			card.AllowAlways = true
			card.AlwaysHint = "allow " + req.host + " without asking"
		}
	}
	return card
}

// SpawnTouchesLabel is the label a spawn preview gives its scope field. The
// field is what rates the decision — an open scope is what makes a spawn
// medium — and it is also the field a card asking about several children
// takes off the block and puts on each child's own row, so the tool that
// writes it and the card that moves it name it from one place.
const SpawnTouchesLabel = "touches"

// withArticle puts `a` or `an` in front of a role's name. A role can be a
// profile somebody wrote, so the article is read off the name's first letter
// rather than assumed.
func withArticle(role string) string {
	if role != "" && strings.ContainsRune("aeiouAEIOU", rune(role[0])) {
		return "an " + role
	}
	return "a " + role
}

// applySpawnCard is the fan-out's card: the children the round asked for, one
// row each, under a title naming the role rather than the tool that carries
// it (docs/capabilities/subagents.md#spawning-is-a-decision).
//
// The rows were resolved when the decision was armed, for the reason the
// queue strip's were: the card is rebuilt every frame, and reading every
// queued spawn's arguments on each of them is work no frame changes.
func (m Model) applySpawnCard(card *components.ApprovalCard, req *approvalRequest) {
	rows := m.approval.spawns
	if len(rows) == 0 {
		rows = []components.SpawnRow{*req.spawn}
	}
	card.Variant = components.ApprovalSpawn
	card.Spawns = rows
	card.Title = "Start " + withArticle(req.spawn.Role)
	card.Answer = "start it"
	// A card that is the whole of what is waiting says no position: `(1 of
	// 3)` over three rows counts the same children a second time, and the
	// number a reader takes from it is the one thing on the card that is not
	// true (docs/interface/surfaces.md#the-approval-card).
	if len(rows) >= m.agent.QueuedApprovals() {
		card.QueuePos = ""
	}
	if n := len(rows); n > 1 {
		card.Title = "Start " + plural(n, req.spawn.Role)
		// One [y] for the set and one [n] against it, because the card is one
		// decision: the round asked for these children together and the
		// reader is answering the fan-out, not the first of it. The refusal
		// says the count too — `start all 3 · deny` reads as a no to the one
		// child the other key would have started three of.
		card.Answer = "start all " + strconv.Itoa(n)
		card.Decline = "deny all " + strconv.Itoa(n)
		card.BatchHint = "pick which of the " + strconv.Itoa(n) + " to start"
		// The block has one slot per question and there are now several
		// answers to the first of them, so each child's scope goes on its own
		// row and the block stops stating one child's for all of them
		// (docs/interface/principles.md#a-stat-that-cannot-be-reported-is-left-out).
		card.Fields = withoutField(card.Fields, SpawnTouchesLabel)
	}
	// A role that changes nothing can be waved through for the session, on
	// the host grant's precedent: what the reader answered for is what a
	// child of that role is, and the next fan-out of them is the same
	// question again
	// (docs/capabilities/approvals-and-safety.md#a-read-only-role-is-granted-once).
	// A writer's spawn never carries it — a writer's patch is the decision
	// that matters, and this card is where the person learns what it claims.
	if !req.spawn.Writer && len(card.Warnings) == 0 {
		card.AllowAlways = true
		card.AlwaysHint = "allow " + rolePlural(req.spawn.Role) + " for this session"
	}
}

// withoutField drops one row from a blast-radius block, returning a new slice
// so the block the decision was armed with is not rewritten by the card that
// happens to be drawing it this frame.
func withoutField(fields []components.CardField, label string) []components.CardField {
	out := make([]components.CardField, 0, len(fields))
	for _, f := range fields {
		if f.Label != label {
			out = append(out, f)
		}
	}
	return out
}

// addStanding puts a host's standing on a block already resolved, open the way
// genericRadius draws any field a tool declared open, and states the level
// with it: the standing is the reason this call is a card at all.
func (b *blastRadius) addStanding(f GatedField) {
	b.fields = append(b.fields, components.CardField{
		Label: f.Label, Value: f.Value, Detail: f.Detail, Tone: components.ToneOpen,
	})
	if b.severity < components.SeverityMedium {
		b.severity = components.SeverityMedium
	}
	b.reason = "the host lists warn about it"
}

// applyTo puts the resolved block onto the card: the severity, the reading
// that makes it that and the border which reinforces both, the risks, the
// fields — the containment row among them — the footnote naming the key that
// is not offered, and, on a card whose answer is worth naming, the words esc
// is offered under.
func (b blastRadius) applyTo(card *components.ApprovalCard) {
	card.Severity, card.SeverityReason = b.severity, b.reason
	card.Fields = b.fields
	card.Uncontained = b.uncontained
	card.Footnote = b.footnote
	if b.safe != "" {
		card.Return = b.safe
	}
	card.Reversibility = b.reversibility
	if len(b.risks) > 0 {
		card.Warnings = []string{strings.Join(b.risks, "; ")}
	}
}

// judgedBy puts a classifier's no on the card it turned into: the sentence,
// and the safe answer named at the end of the run, as a flagged card names it
// — the card is up because something judged this call should not run, and
// the key that costs nothing is the one to offer last and plainest
// (docs/capabilities/approvals-and-safety.md#severity-moves-the-default).
//
// And no grant, as a flagged card offers none: a grant answers before the
// classifier, so [a] here would wave through every later call of the shape
// the classifier just said no to, none of them put to anyone. This one is
// the reader's to answer; the next is the classifier's to judge again.
// An empty reason is every other card, and changes nothing.
func judgedBy(card *components.ApprovalCard, reason string) {
	if reason == "" {
		return
	}
	card.Judged = reason
	card.Return = components.EscWaits
	if card.AllowAlways {
		card.AllowAlways, card.AlwaysHint = false, ""
		if card.Footnote == "" {
			card.Footnote = keys.Bracket(keys.Decision.Always) + " always — not offered: the classifier would refuse this"
		}
	}
}

// cardPanStep is how far one press of the card's pan chords moves a wide
// body. Five columns, the step the horizontal-scroll convention settled on:
// one column reads as sticking, a screenful loses the reader's place.
const cardPanStep = 5

// scrollCard answers the card's scroll chords: a row of body per press, five
// columns of pan, clamped against what the card can actually show so fifty
// presses past the end cost one press back.
//
// It is handed the card rather than fetching one, because the session's own
// decision and a child's routed request are two cards with one pair of
// offsets between them, and bounds taken off the wrong card would clamp the
// scroll against a body nobody is reading (subagents.go).
func (m Model) scrollCard(msg tea.KeyPressMsg, card *components.ApprovalCard) (tea.Model, tea.Cmd) {
	maxBody, maxPan := card.ScrollBounds(m.contentWidth())
	switch {
	case keys.Match(msg, keys.Decision.ScrollUp):
		m.approval.scroll = max(m.approval.scroll-1, 0)
	case keys.Match(msg, keys.Decision.ScrollDown):
		m.approval.scroll = min(m.approval.scroll+1, maxBody)
	case keys.Match(msg, keys.Decision.PanLeft):
		m.approval.pan = max(m.approval.pan-cardPanStep, 0)
	case keys.Match(msg, keys.Decision.PanRight):
		m.approval.pan = min(m.approval.pan+cardPanStep, maxPan)
	}
	return m, nil
}

// commandCardView is the command card's [enter]: the whole command, the warnings
// and the blast radius as one full-screen page, wrapped rather than clipped
// — the card's body clips wide lines behind the pan; this view is where the
// whole of a long command is read before it is answered.
func (m Model) commandCardView() *components.OutputView {
	card := m.buildApprovalCard()
	lines := strings.Split(strings.TrimRight(m.pendingRun, "\n"), "\n")
	if req := m.approval.request; req != nil && req.class.Action.Typed {
		// Text typed into a program, a line to a row and each quoted as the
		// card quotes the first, so a control byte and a trailing newline are
		// seen. It is the string the rules judged.
		lines = lines[:0]
		for _, l := range strings.SplitAfter(req.typed, "\n") {
			if l != "" {
				lines = append(lines, strconv.Quote(l))
			}
		}
	}
	if req := m.approval.request; req != nil && !req.class.Action.Typed && len(req.class.Action.Env) > 0 {
		// A start: the command, then the pairs whole in the rows below.
		lines = []string{req.command}
	}
	if word := card.Severity.Word(); word != "" || len(card.Warnings) > 0 {
		lines = append(lines, "")
		if word != "" {
			lines = append(lines, word)
		}
		for _, w := range card.Warnings {
			lines = append(lines, "⚠ "+w)
		}
	}
	if card.Judged != "" {
		lines = append(lines, "classifier: "+card.Judged)
	}
	if len(card.Fields) > 0 {
		lines = append(lines, "")
		for _, f := range card.Fields {
			row := f.Label + "  " + f.Value
			if f.Detail != "" {
				row += " — " + f.Detail
			}
			lines = append(lines, row)
		}
	}
	if req := m.approval.request; m.explains(req) {
		lines = append(append(lines, ""), explainLines(req)...)
	}
	return &components.OutputView{Title: card.Title, Lines: lines, Wrap: true}
}

// confirmLines renders the approval card — or the memory prompt when
// one is showing — one row per element.
func (m Model) confirmLines() []string {
	width := m.contentWidth()
	// The queue strip sits above whichever surface is asking.
	strip := m.approval.strip.View(width)
	if o := m.overRow(overCard); o != nil {
		return append(strip, o.Lines(m, width, 0)...)
	}
	if l := m.approval.list; l != nil {
		// The list replaces both the card and the strip above it: it is that
		// strip opened, and drawing the two together would put every row on
		// the screen twice — once as context and once as the decision — in a
		// panel bounded to two fifths of the terminal.
		return strings.Split(l.sel.View(width), "\n")
	}
	return append(strip, strings.Split(m.approvalCard().View(width), "\n")...)
}

// confirmCursor is where the terminal's cursor stands in the confirm panel:
// inside the card's field when it is open, and nowhere otherwise —
// a card that is read rather than written into places none, and the terminal
// hides its cursor over it (the register's cursor column, overlay.go).
//
// The card says where it drew the field and the field says where its caret is
// inside it; what this adds is the rows confirmPanelLines puts above the
// card, which is the same two things in the same order dressDecision leads
// with.
//
// The panel's own width is passed in and deliberately not used: the card is
// rendered at the content width (confirmPanelLines), and a cursor counted at
// any other width would describe a card nobody drew. The two are the same
// number today, and this is the one that stays right if they stop being.
func (m Model) confirmCursor(int) *tea.Cursor {
	width := m.contentWidth()
	var field textinput.Model
	switch {
	case m.approval.edit != nil:
		field = m.approval.edit.drawn(width)
	default:
		return nil
	}
	x, y, ok := m.approvalCard().FieldOrigin(width)
	if !ok {
		return nil
	}
	cur := field.Cursor()
	if cur == nil {
		return nil
	}
	cur.X += x
	cur.Y += y + len(m.approval.strip.View(width))
	if m.decisionGated() {
		// The rail that names the keyboard's owner leads the panel.
		cur.Y++
	}
	return cur
}

// confirmPanelLines is the whole bottom panel a gated confirm occupies: the
// card, the rail that names the keyboard's owner, and the draft it is holding
// while it does. confirmLines stays the card alone, because that
// is what the rest of the surface asks it for.
func (m Model) confirmPanelLines() []string {
	return m.dressDecision(m.confirmLines(), m.contentWidth())
}

// panel is the bottom panel this frame is showing, resolved once (layout.go):
// the rows the surface that owns the panel drew, and how many rows the
// vertical split gives them. The two used to be separate answers — one switch
// rendering a surface to count its rows, another rendering it again to draw
// it — so every takeover surface was rendered twice per frame.
func (m Model) panel() panelBody {
	if m.framed == nil {
		return m.resolvePanel()
	}
	if m.framed.panel == nil {
		p := m.resolvePanel()
		m.framed.panel = &p
	}
	return *m.framed.panel
}

// panelView is the panel's rows fitted to the rows they were given: what the
// bottom of the surface draws when the draft box is not what is showing.
func (m Model) panelView() string { return m.panel().view() }

// bottomPanelHeight is how many rows the bottom panel currently occupies; the
// confirm and plan-approval prompts may grow beyond the input's fixed height.
func (m Model) bottomPanelHeight() int { return m.panel().height }

// resolvePanel renders whichever surface owns the bottom panel and sizes it.
func (m Model) resolvePanel() panelBody {
	if testHookRenderPanel != nil {
		testHookRenderPanel()
	}
	// The agent manager and a routed child ask cover whatever surface the
	// state was showing (overRow, overlay.go), so they are rendered here
	// once and both the row count and the draw read the same rows. Neither
	// can cover the prompt frame — the frame yields the panel to them — so a
	// frame that is showing renders neither.
	showingFrame := m.frameShowing()
	var cover []string
	if !showingFrame {
		if c := m.overRow(overPanel); c != nil {
			cover = c.Lines(m, m.contentWidth(), 0)
		}
	}

	var lines []string
	bound := m.maxConfirmPanelHeight()
	// The register says which mode owns the panel and how tall it may grow,
	// and it is the register that says a floating decision owns none of it
	// while there is a frame for it to ride above: panelOverlay reads the
	// placement, so the rule is stated once there rather than restated here
	// (overlay.go).
	o := m.panelOverlay()
	switch {
	case o != nil:
		lines, bound = o.Lines(m, m.contentWidth(), 0), o.Bound(m)
	case m.panelCovered():
		lines = cover
	case m.historySearching():
		// The history search extends the input area the way the menu does.
		return panelBody{lines: cover, height: min(m.input.Height()+len(m.historySearchLines()), m.maxConfirmPanelHeight())}
	case m.completionActive() && m.attachedTo == "":
		// The completion menu extends the input area.
		return panelBody{lines: cover, height: min(m.input.Height()+len(m.completionMenuLines()), m.maxConfirmPanelHeight())}
	}
	// The cover takes the rows whatever was under it was given: it replaces
	// the panel's content and never its accounting.
	body := lines
	if cover != nil {
		body = cover
	}
	if n := len(lines); n > minPanelHeight {
		return panelBody{lines: body, height: min(n, bound)}
	}
	if lines == nil {
		if o := overlayFor(m.state); o != nil && o.place == placePane {
			// A pane overlay replaces the input with a one-line hint, and the
			// hint costs what the box at rest costs (frame.go, minDraftRows):
			// a surface opened over an idle draft would otherwise push the
			// panel two rows open and let it shut again on the way out, which
			// is the compact frame jumping on every diff, review and
			// /sources. A grown draft comes back with the input, so its rows
			// are not paid for here either. A hint wider than the terminal
			// wraps, and the rows it wraps onto are paid for here, under the
			// same ceiling every panel grows to.
			rows := minDraftRows
			if o.hint != nil {
				rows = max(rows, lipgloss.Height(m.paneHintRows(o)))
			}
			return panelBody{lines: cover, height: min(rows, m.maxConfirmPanelHeight())}
		}
		// The bare draft box: its height follows its content (frame.go,
		// syncInputHeight), so the panel reads the box rather than a
		// constant. This is the one branch the terminal's own height never
		// reaches — an empty draft costs minDraftRows on a 24-row terminal
		// and on an 80-row one, and every row it does not take is a row of
		// transcript.
		return panelBody{lines: cover, height: m.input.Height()}
	}
	return panelBody{lines: body, height: minPanelHeight}
}

// testHookRenderPanel, when non-nil, observes every render of the bottom
// panel. It exists to hold the property this function's memo buys: a frame
// resolves the panel once, and a second render in one paint is the frame
// having been bypassed — which nothing else on the surface can see, because
// both renders produce the same rows.
var testHookRenderPanel func()

// maxConfirmPanelHeight bounds how far the confirm panel may grow into the
// viewport (docs/interface/principles.md#the-grammar: at most 40% of terminal
// height).
func (m Model) maxConfirmPanelHeight() int {
	return max(m.height*2/5, minPanelHeight)
}

// syncViewportHeight resizes the viewport when the bottom panel grows or
// shrinks (e.g. a diff preview replacing the input area).
func (m *Model) syncViewport() {
	if !m.ready {
		return
	}
	// Both dimensions can move without a resize: the chrome takes rows as
	// surfaces open and close, and the inspector rail takes columns whenever
	// the pane split toggles.
	h, w := m.viewportHeight(), m.transcriptWidth()
	if h == m.viewport.Height() && w == m.viewport.Width() {
		return
	}
	// The pane split can take columns without a terminal resize, and
	// a selection's coordinates were taken at the old width.
	m.resizeSelection(w)
	m.viewport.SetHeight(h)
	m.viewport.SetWidth(w)
	m.redrawTranscript()
}

// executableField is the card's row for a write that also makes the file
// executable, so the person approving the diff sees the mode it carries.
func executableField(executable bool) []GatedField {
	if !executable {
		return nil
	}
	return []GatedField{{Label: "mode", Value: "executable"}}
}

// filesApproval is the request for an edit across several files: one card for
// the whole call, because the call is one decision — the same replacement in
// every file — and a card per file would ask the same question N times and
// invite answering the first and waving the rest through. What the card says
// is how many files, how much in each, and the replacement as it was written,
// so the reader judges the rule and can check its every application.
// See docs/capabilities/coding-agent.md#the-built-in-tools-come-before-the-shell.
func filesApproval(tc llm.ToolCall, call permission.Classified, mut tools.Mutation) *approvalRequest {
	files := make([]editFileChange, len(mut.Files))
	var notes []string
	for i, f := range mut.Files {
		files[i] = editFileChange{path: f.Path, hunks: diff.Compute(f.OldText, f.NewText)}
		// A credential shape added to any file of the list is the card's
		// warning, as it is on a card about that file alone.
		if n := secret.AddedNote(f.OldText, f.NewText); n != "" && !slices.Contains(notes, n) {
			notes = append(notes, n)
		}
	}
	title := fmt.Sprintf("%s %d files", mut.Action, len(files))
	return &approvalRequest{
		call:    tc,
		class:   call,
		kind:    approvalDiff,
		title:   title,
		verb:    mut.Action,
		files:   files,
		summary: title,
		fields:  patternFields(mut),
		secret:  strings.Join(notes, "; "),
	}
}

// patternFields are the rows that state an edit's rule as the call wrote it —
// what it finds, what it puts there, and whether the first is a pattern —
// on the two cards whose change is not read off one diff alone: an edit
// across files, and a pattern edit, whose replacement depends on what each
// place matched. Nil on every other edit.
func patternFields(mut tools.Mutation) []GatedField {
	if len(mut.Files) == 0 && !mut.Regex {
		return nil
	}
	var out []GatedField
	if mut.Pattern != "" {
		out = append(out, GatedField{Label: "find", Value: asWritten(mut.Pattern)},
			GatedField{Label: "replace", Value: asWritten(mut.Replacement)})
	}
	if mut.Regex {
		return append(out, GatedField{Label: "match", Value: "regular expression", Detail: "RE2, case-sensitive; $1 and ${name} are its groups"})
	}
	return append(out, GatedField{Label: "match", Value: "exact text"})
}

// asWritten is a pattern or replacement on one row, as the call wrote it: a
// line break is drawn as `\n`, the spelling a pattern would match it by,
// rather than breaking the row, and nothing else is escaped, so a backslash
// in a pattern reads as the one the pattern holds. An empty replacement says
// so rather than drawing nothing.
func asWritten(s string) string {
	if s == "" {
		return "(nothing)"
	}
	return strings.ReplaceAll(s, "\n", `\n`)
}
