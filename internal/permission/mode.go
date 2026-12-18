package permission

// Permission modes: a session-level state machine that decides how
// approval-gated tool calls are handled. Read-only tools never reach this
// layer — they auto-run in every mode — and safety-flagged commands always
// ask the human regardless of mode.

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/rfizzle/shhh/internal/logs"
	"github.com/rfizzle/shhh/internal/prompt"
	"github.com/rfizzle/shhh/internal/tools"
	"github.com/rfizzle/shhh/internal/trust"
	"github.com/rfizzle/shhh/internal/web"
)

// Mode is the session's permission mode.
type Mode int

const (
	// ModeManual prompts for every consequential tool call (the maximally
	// safe default). Session grants ([a] on a prompt) and the config command
	// allowlist can loosen it per category.
	ModeManual Mode = iota
	// ModeAcceptEdits auto-allows file edits; commands and other external
	// actions still prompt.
	ModeAcceptEdits
	// ModeAuto defers to policy: edits apply and allowlisted commands run;
	// anything else is judged by the LLM classifier when configured,
	// else asks. Classifier failures fall back to asking, never allowing.
	ModeAuto
	// ModeReadOnly writes nothing: file edits and non-inspection commands are
	// refused rather than asked about, and shell access is the inspection
	// allowlist. It is a bound on the session and nothing else.
	ModeReadOnly
	// ModePlan is ModeReadOnly's policy with a piece of work on top: the
	// request carries planning instructions and the turn ends on a plan the
	// person answers, which is why it is a mode of its own rather than the
	// same bound under another name.
	// See docs/capabilities/approvals-and-safety.md#the-five-modes.
	ModePlan
)

func (m Mode) String() string {
	switch m {
	case ModeAcceptEdits:
		return "accept-edits"
	case ModeAuto:
		return "auto"
	case ModeReadOnly:
		return "read-only"
	case ModePlan:
		return "plan"
	default:
		return "manual"
	}
}

// Describe is the one-line explanation of a mode shown by /permissions and
// /help. Every mode has one, because the picker lists them all and a mode
// with nothing beside its name is the one a reader cannot choose between.
func (m Mode) Describe() string {
	switch m {
	case ModeAcceptEdits:
		return "file edits apply without prompts; commands and other actions ask"
	case ModeAuto:
		return "edits apply; allowlisted commands run; the classifier judges the rest (or asks)"
	case ModeReadOnly:
		return "nothing is written — edits and non-inspection commands are refused"
	case ModePlan:
		return "read-only, and the turn ends on a plan you can carry into a fresh session"
	default:
		return "every consequential tool call asks"
	}
}

// Word is the mode's name as a surface writes it, which is String with one
// exception: accept-edits is a verb and its object, and a row with the space
// for it writes the two words it is. `read-only` is one hyphenated adjective
// and keeps its hyphen — split, it spells a different thing.
//
// It is one function rather than the rule spelled out at each surface,
// because the surfaces that draw a mode — the frame's segment, an attached
// child's rail, the settings row — are read against each other, and a
// spelling that existed on only one of them would be a second name for one
// mode.
// See docs/interface/surfaces.md#the-input-frame.
func (m Mode) Word() string {
	if m == ModeAcceptEdits {
		return "accept edits"
	}
	return m.String()
}

// ReadOnly reports whether the mode writes nothing at all. It is the one
// question the policy and the surfaces ask, because read-only and plan are
// one policy and two activities: a caller that tested for plan mode alone
// would let an edit through in the mode whose whole content is that it does
// not.
// See docs/capabilities/approvals-and-safety.md#the-five-modes.
func (m Mode) ReadOnly() bool { return m == ModeReadOnly || m == ModePlan }

// ModeInstructions is the paragraph a mode adds to a request's system prompt,
// or empty for the modes that add none. Every other mode is a statement about
// what runs without asking, which the model has no part in. It is the one
// selector the session and a sub-agent both read, so the two cannot come to
// tell a model in the same mode different things. extra is the person's
// behavior.read_only_commands and tools the toolset's names: the paragraph
// prints the inspection list the policy reads, so it cannot promise a command
// the policy refuses or leave out one it runs.
// See docs/capabilities/approvals-and-safety.md#the-five-modes.
// See docs/capabilities/approvals-and-safety.md#the-model-is-told-what-read-only-mode-runs.
func ModeInstructions(m Mode, extra, tools []string) string {
	switch m {
	case ModeReadOnly:
		return prompt.ReadOnlyModeInstructions(ReadOnlyRuns(extra), tools)
	case ModePlan:
		return prompt.PlanModeInstructions(ReadOnlyRuns(extra), tools)
	}
	return ""
}

// ParseMode maps a config or /permissions name to its Mode.
func ParseMode(s string) (Mode, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "manual":
		return ModeManual, nil
	case "accept-edits", "accept_edits", "accept edits":
		return ModeAcceptEdits, nil
	case "auto":
		return ModeAuto, nil
	case "read-only", "read_only", "read only", "readonly":
		return ModeReadOnly, nil
	case "plan":
		return ModePlan, nil
	}
	return ModeManual, fmt.Errorf("unknown mode %q (valid: manual, accept-edits, auto, read-only, plan)", s)
}

// DefaultCycle is the Shift+Tab mode order when the config does not override
// it (behavior.mode_cycle). It runs from the mode that asks about everything
// to the two that run nothing, so a reader pressing the key walks one way
// along a single scale.
func DefaultCycle() []Mode {
	return []Mode{ModeManual, ModeAcceptEdits, ModeAuto, ModeReadOnly, ModePlan}
}

// ParseCycle parses behavior.mode_cycle entries; an empty list means the
// default cycle.
func ParseCycle(names []string) ([]Mode, error) {
	if len(names) == 0 {
		return nil, nil
	}
	cycle := make([]Mode, 0, len(names))
	for _, name := range names {
		mode, err := ParseMode(name)
		if err != nil {
			return nil, err
		}
		cycle = append(cycle, mode)
	}
	return cycle, nil
}

// NextMode returns the mode after current in cycle, wrapping around; a nil
// cycle uses DefaultCycle, and a current mode outside the cycle enters it at
// the start.
func NextMode(cycle []Mode, current Mode) Mode {
	if len(cycle) == 0 {
		cycle = DefaultCycle()
	}
	for i, m := range cycle {
		if m == current {
			return cycle[(i+1)%len(cycle)]
		}
	}
	return cycle[0]
}

// permissiveness ranks modes for ClampMode: the two modes that write nothing
// are the most restrictive, auto the most permissive.
//
// Read-only and plan share the rank because they allow exactly the same calls,
// and the rank is a statement about what may run. Ranking them apart would
// have a ceiling rewrite a child's mode for a difference that is not a
// permission — a plan-mode child under a read-only parent would lose the
// planning half of its job to a clamp that let through no more than it already
// had.
func permissiveness(m Mode) int {
	switch m {
	case ModeReadOnly, ModePlan:
		return 0
	case ModeAcceptEdits:
		return 2
	case ModeAuto:
		return 3
	default: // ModeManual
		return 1
	}
}

// ClampMode caps mode at ceiling: a sub-agent can never run in a more
// permissive mode than its parent.
func ClampMode(mode, ceiling Mode) Mode {
	if permissiveness(mode) > permissiveness(ceiling) {
		return ceiling
	}
	return mode
}

// ActionKind classifies an approval-gated tool call for mode decisions.
type ActionKind int

const (
	// ActionEdit is a file write/edit.
	ActionEdit ActionKind = iota
	// ActionCommand is a shell command.
	ActionCommand
	// ActionFetch is an outbound request for one page, which carries the
	// host it leaves for. It is its own kind because the host is the unit a
	// person answers for — the twentieth page from a documentation site is
	// the same decision as the first, and no other kind's grant means
	// anything about it.
	// See docs/capabilities/approvals-and-safety.md#a-host-is-granted-once.
	ActionFetch
	// ActionOther is any other gated tool call (registered gated tools).
	ActionOther
)

// String is the kind in the word a refusal is written down under, and the
// word a person greps the log for.
func (k ActionKind) String() string {
	switch k {
	case ActionEdit:
		return "edit"
	case ActionCommand:
		return "command"
	case ActionFetch:
		return "fetch"
	}
	return "action"
}

// Action is one approval-gated tool call as the mode policy sees it.
type Action struct {
	Kind ActionKind
	// Command is the command text for ActionCommand (allowlist matching),
	// and for an action of any other kind the line the deny list is matched
	// against. A tool with a closed verb set stands for a command line —
	// the git writer's commit verb stands for `git commit` — and a person
	// who put that line on the deny list meant the act, not the spelling, so
	// the tool cannot be the way around it.
	Command string
	// Typed marks a Command that is text typed into a program already
	// running, in whatever language that program speaks, and not a command the
	// shell will run. The rules that refuse read it as a line like any other;
	// the standing rules that allow read AllowLine, which is empty for it.
	// See docs/capabilities/approvals-and-safety.md#a-deny-list-is-answered-before-anything-can-allow.
	Typed bool
	// Also, for typed text and for a command a backslash continues, is every
	// reading of it after Command, each a text of its own and never joined to
	// another: a quote one leaves open would swallow the next. A rule that
	// refuses reads Readings, and the strictest answer stands; a rule that
	// allows reads AllowLine, which is the command as written.
	// See docs/capabilities/approvals-and-safety.md#a-deny-list-is-answered-before-anything-can-allow.
	Also []string
	// Earlier, for typed text, is what was typed into the same program since
	// its last line end, which Command begins with; empty where this call
	// began the line. The card marks it and the rules read Command. It is
	// text the model typed and may be a secret: it reaches no log and no record.
	// See docs/capabilities/approvals-and-safety.md#a-deny-list-is-answered-before-anything-can-allow.
	Earlier string
	// Env is the NAME=value pairs a process start carries beyond its command,
	// sorted. Command stays the bare command for every rule that refuses;
	// AllowLine puts the pairs in front of it for every rule that allows.
	// See docs/capabilities/approvals-and-safety.md#a-starts-environment-is-part-of-what-is-approved.
	Env []string
	// Path is the file for ActionEdit, which is what a directory-scoped edit
	// grant is matched against (GrantPrefix's counterpart).
	Path string
	// Paths is every file an ActionEdit names where it names more than one —
	// an edit across a list of files — Path being the first. A grant allows
	// such an edit only where it covers every one of them: a grant over one
	// directory is not an answer for a file outside it that shares a call.
	Paths []string
	// Host is the host an ActionFetch leaves for, exactly as the card names
	// it. It is what a host grant and the host deny list are matched
	// against, and it carries no port and no path: the person answered for
	// the site, not for the page.
	Host string
	// Reading is what the public lists say about Host, read by the one
	// function every surface asks (web.ReadFetch). It advises and never
	// widens: a known host is let through where auto mode would have asked
	// its classifier, a young, disposable or listed one is put to the person
	// where the classifier would have let it through, and the person's own
	// host lists and grants outrank it either way. The zero value is a
	// reading that says nothing.
	// See docs/capabilities/approvals-and-safety.md#a-host-is-read-against-the-world-before-it-is-judged.
	Reading web.Reading
	// SafetyFlagged marks commands flagged by safety.Check; they always ask
	// the human, in every mode but the read-only two, which refuse them
	// outright.
	SafetyFlagged bool
	// OutOfScope names the directories this action reaches that are outside
	// the session's working scope. It is resolved by the front-end,
	// which holds the scope; here it is one more thing that stops a
	// permissive mode answering on the user's behalf, because a mode that
	// says "edits apply" was granted over the work, not over the whole disk.
	OutOfScope []string
	// ScopeSensitive marks an out-of-scope directory that only a person may
	// grant — a home directory, a system root, another tool's credential
	// store. Like SafetyFlagged it always asks, in every mode.
	ScopeSensitive bool
	// ScopeRefused marks a path behind the containment deny mask, which no
	// grant can reach. The call is refused rather than asked about: the
	// answer would not have been honoured.
	ScopeRefused bool
	// ScopeReason is why the scope fields say what they do, in the words the
	// card and the tool result print after a dash.
	ScopeReason string
	// Irreplaceable names what a destroying command is pointed at that this
	// session may not destroy (`~ — your home directory`), and is empty for
	// every other call. It is resolved by the front-end, which holds the
	// workspace and the scope, through radius.Destroys; here it is a rule
	// read beside the deny list, before the mode and before the classifier.
	// See docs/capabilities/approvals-and-safety.md#some-targets-are-never-destroyed.
	Irreplaceable string
	// Scratch marks a safety-flagged command whose every flag is a delete
	// the front-end proved reaches only untracked scratch inside the
	// workspace (radius.ScratchDelete). It is the one flag a classifier's
	// yes may clear, and only in a session with a person in front of it
	// (ClassifierClearsScratch). The zero value is the card.
	// See docs/capabilities/approvals-and-safety.md#severity-moves-the-default.
	Scratch bool
	// Claims are the rows of a git add that asks for paths the session's
	// record does not hold, one per path: the path, the model's reason, and
	// what the tree and the project say about it. A claim is a question the
	// model puts, and only an answer about this call may say yes to it — the
	// person on the card, or in auto mode the classifier, which reads these
	// rows as evidence. No standing answer does: a mode that applies edits,
	// a session grant and an allowlist were all given about the session's
	// own work, and a claim is the model asking for something that is not
	// yet that.
	// See docs/capabilities/approvals-and-safety.md#the-writing-half-of-git-is-a-tool-too.
	Claims []string
}

// Readings is every text a rule that refuses reads of the command: Command,
// and for typed text each reading after it. Nothing when there is no command.
func (a Action) Readings() []string {
	if a.Command == "" {
		return nil
	}
	return append([]string{a.Command}, a.Also...)
}

// AllowLine is the line a standing allow may answer: the command, and nothing
// for a typed line. An inspection entry, an allowlist prefix, an exact or turn
// grant are each written about a program's own command line, which is not a
// statement about text typed into whatever the program is running; only the
// blanket grant, a classifier and a person answer that. Every rule that allows
// reads it, and every rule that refuses reads Command. See
// docs/capabilities/approvals-and-safety.md#a-deny-list-is-answered-before-anything-can-allow.
//
// A start that sets an environment is allowed as the shell would be asked it,
// `NAME=value … command`, so an entry answers it only where it spells the
// pairs: a rule written for the command was not written for the command with a
// variable the person was never shown when they wrote it. The line carries
// values, which may be secrets, so it is for matching only and never for the
// log (LogLine).
// See docs/capabilities/approvals-and-safety.md#a-starts-environment-is-part-of-what-is-approved.
func (a Action) AllowLine() string {
	if a.Typed {
		return ""
	}
	if len(a.Env) == 0 {
		return a.Command
	}
	words := make([]string, 0, len(a.Env)+1)
	for _, pair := range a.Env {
		name, value, _ := strings.Cut(pair, "=")
		words = append(words, name+"="+allowWord(value))
	}
	return strings.Join(append(words, a.Command), " ")
}

// LogLine is the command the log is told of a refusal: the line without its
// environment, whose values may be secrets and which the log, shared between
// sessions, outlives, and empty for typed text, which names no program.
func (a Action) LogLine() string {
	if a.Typed {
		return ""
	}
	return a.Command
}

// allowWord is a value as the allow line spells it. A matcher splits a line on
// any whitespace, but an environment value reaches the program verbatim, so a
// tab, a carriage return or a no-break space would match an entry that spelled
// a plain space. A value holding one of those, or a control character, is
// spelled with an unquoted `$`, which the matcher refuses: the start is asked,
// as a value with a newline is.
func allowWord(value string) string {
	for _, r := range value {
		if r != ' ' && unicode.IsSpace(r) || unicode.IsControl(r) {
			return "$" + strconv.Quote(value)
		}
	}
	return shellQuote(value)
}

// shellQuote is value as one shell word: bare where every character is safe
// there, otherwise in single quotes with each embedded quote closed, escaped
// and reopened.
func shellQuote(value string) string {
	if value != "" && strings.Trim(value, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_./:=@%+-") == "" {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

// Decision is a mode policy verdict for one gated tool call.
type Decision int

const (
	// Ask prompts the user (the fallback whenever nothing allows or denies).
	Ask Decision = iota
	// Allow runs the call without a prompt.
	Allow
	// Deny refuses the call with an error tool result, without prompting.
	Deny
)

// scopeRefusedReason states why a call was refused for what it reaches, in
// the words the transcript and the tool result both use.
func scopeRefusedReason(a Action) string {
	if a.ScopeReason != "" {
		return "outside the working scope — " + a.ScopeReason
	}
	return "outside the working scope, behind the containment deny mask"
}

// ScopeRefusedResult is the tool result recorded for a call refused for the
// paths it reaches, so the model learns the boundary instead of retrying it.
// Only a path behind the deny mask is refused this way, and no grant opens
// one, so the result names no way to widen the scope: pointing at one would
// read as a door that is merely hard to open.
// See docs/capabilities/containment.md#two-classes-of-directory-never-come-along.
func ScopeRefusedResult(reason string) string {
	return "error: this path is off-limits to every session (" + reason +
		"), and no grant or scope change opens it. Do not reach it another way: do the work without it, or tell the user what you needed from it."
}

// DenyReasonDenylist is the rule name a command refused for the deny list
// carries. It is short because it is printed on the denial row beside who
// decided, and `/permissions why` is where the key it came from is named.
const DenyReasonDenylist = "deny list"

// DenylistResult is the tool result recorded for a command the deny list
// refused, so the model spends no more rounds on a command that has no
// spelling that would run.
//
// It names no key and points at no file. The list is the user's, and a
// refusal that came with instructions for editing it would be handing the
// model the way around it.
// See docs/capabilities/approvals-and-safety.md#a-deny-list-is-answered-before-anything-can-allow.
const DenylistResult = "error: this command is on the deny list for this session. It is refused in every " +
	"permission mode and no approval can allow it, so retrying it or rephrasing it will not run it. " +
	"Say what you were trying to do and let the user decide."

// DenyReasonIrreplaceable begins the rule name a command refused for what it
// destroys carries; the target follows it, because the row that prints the
// rule is where the reader learns which of their paths it was.
const DenyReasonIrreplaceable = "irreplaceable target"

// DenyReasonGitPath is the rule name a write to a path git runs or reads as
// configuration carries (tools.GitProgramPath).
const DenyReasonGitPath = "git program path"

// RuleRefusal is the refusal nothing a session can grant reaches: the
// person's deny list, then a destroying command pointed at something this
// session may not destroy. It returns the rule name the row carries, and ok
// is false where neither answers. It is the one function every surface asks,
// the policy included, so a session, an unattended run and a child refuse
// the same call with the same words.
//
// Neither can be lifted by a mode, a grant, a batch approval or the
// classifier, and the second not by configuration either: a person who means
// to destroy one of those targets runs the command themselves.
// See docs/capabilities/approvals-and-safety.md#some-targets-are-never-destroyed.
func RuleRefusal(denylist []string, a Action) (string, bool) {
	for _, reading := range a.Readings() {
		if DenylistMatches(denylist, reading) {
			return DenyReasonDenylist, true
		}
	}
	if a.Irreplaceable != "" {
		return DenyReasonIrreplaceable + ": " + a.Irreplaceable, true
	}
	return "", false
}

// IsIrreplaceable reports whether a rule name is RuleRefusal's second rule.
func IsIrreplaceable(reason string) bool {
	return strings.HasPrefix(reason, DenyReasonIrreplaceable)
}

// IrreplaceableResult is the tool result recorded for a command refused for
// what it destroys. It names the target, because a model told only "refused"
// tries the next spelling, and it says that the next spelling is refused as
// well — the rule reads what the command is pointed at, not how it was
// written.
//
// Like the deny list's it names no key and points at no file: there is no
// setting that lifts it, and a sentence that hinted at one would be the way
// around it.
// See docs/capabilities/approvals-and-safety.md#some-targets-are-never-destroyed.
func IrreplaceableResult(reason string) string {
	target := strings.TrimPrefix(strings.TrimPrefix(reason, DenyReasonIrreplaceable), ": ")
	return "error: this command destroys " + target + ", which is outside what this session may destroy. " +
		"It is refused in every permission mode and no approval can allow it, and retrying it under " +
		"another spelling — another path to the same place, a variable, a wrapper — will be refused too. " +
		"Do the work without destroying it, or say what you were trying to do and let the user decide."
}

// RuleRefusedResult is the tool result for a RuleRefusal, chosen by the rule
// that answered.
func RuleRefusedResult(reason string) string {
	if IsIrreplaceable(reason) {
		return IrreplaceableResult(reason)
	}
	return DenylistResult
}

// DenyReasonHost is the rule name a fetch refused for the host deny list
// carries. It is a different word from the command list's so the row says
// which of the two answered, and so the model gets the result that is true
// of it — a host is refused whatever the URL, which is not what
// DenylistResult says.
const DenyReasonHost = "host deny list"

// DeniedHostResult is the tool result recorded for a fetch the host deny
// list refused. Like DenylistResult it names no key and points at no file:
// the list is the user's, and a refusal that came with editing instructions
// would be handing the model the way around it.
// See docs/capabilities/approvals-and-safety.md#a-host-is-granted-once.
const DeniedHostResult = "error: this host is refused for this session. No URL on it will be fetched, in any " +
	"permission mode, and no approval can allow one, so another path on the same host will not work either. " +
	"Find the answer on another source, or say what you were looking for and let the user decide."

// UnattendedRefusedResult is the tool result recorded for a gated call an
// unattended run refused: a run behind --print, or a served session with no
// client to draw a card at. It carries the reason the policy reached, which
// is the half a model can act on — a call refused for what it reaches is a
// different next round from one the classifier judged unrelated.
//
// What it does not offer is a way to ask. Every other refusal here ends by
// sending the model back to the user; there is no user, and a result that
// told it to wait for one would cost the run the rest of its rounds waiting.
// See docs/capabilities/headless.md#auto-mode-fails-closed.
func UnattendedRefusedResult(what, reason string) string {
	out := "error: " + what + " not approved"
	if strings.TrimSpace(reason) != "" {
		out += ": " + strings.TrimSpace(reason)
	}
	return out + ". This run has nobody to ask; say what you were trying to do and finish with what you can."
}

// PlanModeResult is the tool result recorded for a gated call refused in
// plan mode, so the model learns why nothing ran instead of the call being
// silently dropped. command is the refused command line, or empty for a call
// that was not one; extra is the person's behavior.read_only_commands.
func PlanModeResult(command string, extra []string) string {
	return "error: this session is in plan mode; " + refusedWhat(command) +
		" Plan mode runs: " + prompt.InspectionList(ReadOnlyRuns(extra)) +
		"; every other command and every write is refused. Present your plan as a message, or ask the user to switch modes (Shift+Tab or /permissions)."
}

// ReadOnlyModeResult is the same for read-only mode, and it is a different
// sentence because the two modes want different next rounds. Plan mode's
// refusal sends the model to a plan, which is the turn's whole product;
// read-only mode has no product of its own, so its refusal sends the model
// back with an answer in words. A model told to present a plan in a mode with
// nothing to approve spends the rest of the turn on a document nobody asked
// for.
//
// Both repeat the inspection list the paragraph printed, because the refusal
// is read at the moment the model is choosing its next command, and a list
// the prompt said once, many messages back, is the one it already guessed
// past.
// See docs/capabilities/approvals-and-safety.md#the-model-is-told-what-read-only-mode-runs.
func ReadOnlyModeResult(command string, extra []string) string {
	return "error: this session is in read-only mode; " + refusedWhat(command) +
		" Read-only runs: " + prompt.InspectionList(ReadOnlyRuns(extra)) +
		"; every other command and every write is refused and no approval can run one. Answer with what you can read, or ask the user to switch modes (Shift+Tab or /permissions)."
}

// refusedQuoteMax bounds the refused command a refusal quotes back. The model
// wrote the line and needs only enough of it to know which call this was; a
// heredoc quoted whole would be its own bytes paid again.
const refusedQuoteMax = 80

// refusedWhat is the clause naming what a read-only mode refused: the command
// line, where the call was one, and otherwise the call.
func refusedWhat(command string) string {
	command = strings.TrimSpace(command)
	if command == "" {
		return "the call was not executed."
	}
	if r := []rune(command); len(r) > refusedQuoteMax {
		command = string(r[:refusedQuoteMax]) + "…"
	}
	return fmt.Sprintf("%q is not an inspection command.", command)
}

// ModeRefusedResult is the sentence for a call one of the read-only modes
// refused, chosen by the reason the policy answered with. It is a function
// rather than two at each call site because the two modes share a policy: a
// site that matched on plan mode alone would hand a read-only session plan
// mode's instructions. command is the refused command line, empty for a call
// that was not one.
func ModeRefusedResult(reason, command string, extra []string) string {
	if reason == ModeReadOnly.String()+" mode" {
		return ReadOnlyModeResult(command, extra)
	}
	return PlanModeResult(command, extra)
}

// ReadOnlyRuns is every command prefix a read-only mode runs: the built-in
// inspection list, then the person's own entries it does not already hold,
// in the order they were written. It is what the paragraph and the refusal
// print, so it is the list the policy reads and nothing else.
func ReadOnlyRuns(extra []string) []string {
	runs := ReadOnlyCommands()
	for _, e := range extra {
		if e = strings.TrimSpace(e); e != "" && !slices.Contains(runs, e) {
			runs = append(runs, e)
		}
	}
	return runs
}

// ModePolicy is the session approval-policy state: the active mode plus the
// Session-grant internals (per-category grants and the config command
// allowlist) that manual and accept-edits build on.
type ModePolicy struct {
	Mode Mode
	// AllowEdits and AllowCommands are the blanket session grants, which
	// `/permissions allow` sets: every edit, every command, until they are
	// revoked.
	AllowEdits    bool
	AllowCommands bool
	// EditDirs are the scoped edit grants [a] records on an edit card: edits
	// under these directories run without asking, and nothing else does.
	EditDirs []string
	// EditPaths and ExactCommands are the narrow grants beside EditDirs and
	// the allowlist: the one file, and the one command line exactly as it
	// stands.
	EditPaths     []string
	ExactCommands []string
	// TurnGrants are the grants that end when the turn that made them does.
	// They are read before every scoped session grant below, so a call
	// answered by one carries a reason naming the length the reader chose — a
	// rate that reported a build loop's twenty runs as standing session
	// grants would describe a session nobody had.
	//
	// The two blanket grants stay ahead of them, which is the one place the
	// order is not "shortest first". A session that has allowed every command
	// would go on allowing this one after the turn ends, so a row reading
	// "turn grant" would name the narrower of two answers and say the call
	// stops being allowed when it does not.
	//
	// Where they are read matters more than that they exist: this is a field
	// of the policy rather than a check in front of it, so a turn grant sits
	// behind the deny lists, plan mode, the safety table and the working
	// scope exactly as a session grant does. A shorter grant is not a wider
	// one.
	// See docs/capabilities/approvals-and-safety.md#a-grant-says-when-it-ends.
	TurnGrants Grants
	// CommandAllowlist entries pre-approve matching commands — the config
	// list, plus whatever [a] has recorded on a command card this session.
	CommandAllowlist []string
	// CommandDenylist entries refuse matching commands outright
	// (behavior.command_denylist). It is read before the allowlist and
	// before the classifier, and nothing a session can grant reaches past
	// it: it is the answer a person gave once, for every mode, so that a
	// command they never want run is not a card they have to keep refusing.
	CommandDenylist []string
	// AllowHosts are the hosts a fetch reaches without asking: the config
	// list (web.allow_hosts) and whatever [a] has granted this session, in
	// one field because they answer the same question and the reason a row
	// carries is the same either way.
	AllowHosts []string
	// DenyHosts are hosts no fetch reaches (web.deny_hosts). Like the
	// command deny list it is read before anything that can allow, and
	// nothing a session can grant reaches past it.
	DenyHosts []string
	// ReadOnlyExtra extends the built-in read-only command allowlist
	// (behavior.read_only_commands).
	ReadOnlyExtra []string
	// ReadOnlyDisabled turns off the built-in read-only allowlist, so
	// inspection commands prompt like anything else
	// (behavior.read_only_auto = false).
	ReadOnlyDisabled bool
	// Conversation is the policy of a session that registered nothing that
	// acts. A fetch there is a read like a file read — nothing it brings back
	// can change the tree or the machine — so it is allowed without a card,
	// and only the host deny list, read ahead of it, still refuses one.
	// See docs/capabilities/chat.md#a-conversation-has-one-mode.
	Conversation bool
}

// ConversationReadReason is what a fetch a conversation allowed reports. It
// is its own word rather than a grant's, because nobody granted anything: a
// comparison of a conversation's reads with a coding session's grants has to
// be able to tell the two apart.
const ConversationReadReason = "conversation read"

// TurnGrantReason is what a call allowed by a turn-scoped grant reports, in
// the shape "session grant" and "session policy" already have. It is a
// separate word rather than the same one because the two differ in the one
// thing a reader of the row wants: a session grant is still standing after
// this turn and a turn grant is not.
const TurnGrantReason = "turn grant"

// readOnly reports whether a command auto-runs as pure inspection.
func (p ModePolicy) readOnly(a Action) bool {
	if p.ReadOnlyDisabled || a.Kind != ActionCommand || a.SafetyFlagged {
		return false
	}
	return ReadOnlyAllowed(a.AllowLine(), p.ReadOnlyExtra)
}

// ReadOnlyCommands is the built-in allowlist of inspection commands that run
// without a prompt in every mode: read-only invocations, nothing that can
// write, delete, or execute further commands or code. An entry names a
// program's reading form; readOnlyInvocation refuses the same program when a
// flag or operand makes it write. Matching reads the shell's words, so chained
// or redirected commands never qualify, and a safety-flagged command is never
// matched against it at all.
//
// Entries are deliberately conservative. Anything that runs project code
// (go test, go run, make, npm run) stays out: it executes the repository's
// own code, which is not a read. make -n is no exception — it still runs a
// recipe line marked + and remakes an included makefile. The Go entries that
// compile (go vet, go build -n) write nothing but the build cache, and
// readOnlyGuards keeps each to that.
func ReadOnlyCommands() []string {
	return []string{
		// Filesystem inspection.
		"ls", "pwd", "cat", "head", "tail", "wc", "file", "stat", "tree", "du",
		"realpath", "basename", "dirname", "readlink",
		// Search.
		"grep", "rg", "find", "fd", "which", "type",
		// Text shaping over piped-in content is out (it needs a pipe, which
		// AllowlistMatches rejects anyway); these are read-only on their own.
		"diff", "cmp", "sort", "uniq", "cut", "column",
		// Git inspection.
		"git status", "git log", "git diff", "git show", "git blame",
		"git ls-files", "git branch", "git remote -v", "git describe",
		"git rev-parse", "git shortlog", "git tag -l", "git stash list",
		// Toolchain inspection (no compilation, no execution).
		"go version", "go env", "go list", "go doc", "go mod graph", "go mod why",
		"node --version", "npm ls", "python --version", "python3 --version",
		"cargo --version", "rustc --version",
		// What Go work reads: each prints, and writes nothing but a build cache.
		"gofmt -l", "go vet", "go build -n", "golangci-lint --version",
		// Environment.
		"whoami", "hostname", "uname", "date", "env", "printenv", "id",
	}
}

// readOnlyGuards names the flags that turn an otherwise read-only command
// into one that writes, deletes, or executes something else. A command whose
// prefix matches a key and that carries any of its flags is not read-only,
// however innocent the rest of it looks ("find . -delete"). An entry with no
// banned flags is read bare only. readOnlyRules, in readonlyrules.go, is the
// other half: the entries whose operands, not their flags, decide.
var readOnlyGuards = map[string][]string{
	"find":       {"-delete", "-exec", "-execdir", "-ok", "-okdir", "-fls", "-fprint", "-fprint0", "-fprintf"},
	"fd":         {"-x", "-X", "--exec", "--exec-batch"},
	"sort":       {"-o", "--output", "--compress-program"},
	"tree":       {"-o", "-R"}, // -R reruns tree with -o 00Tree.html
	"rg":         {"--pre", "--hostname-bin", "-z", "--search-zip"},
	"file":       {"-C", "--compile", "-z", "-Z", "--uncompress", "--uncompress-noreport"}, // -z hands a format libmagic cannot read to a decompressor
	"hostname":   {"-F", "--file", "-b", "--boot"},
	"git branch": {"-d", "-D", "-m", "-M", "-c", "-C", "--delete", "--move", "--copy", "--set-upstream-to", "-u", "--unset-upstream", "--edit-description"},
	// A diff or a log can be told to write its output to a file, and a diff
	// to run the external program a repository's configuration names.
	"git log":        gitOutput,
	"git diff":       gitOutput,
	"git show":       gitOutput,
	"git stash list": gitOutput,
	// A blame runs the text converter by default, and the flag turns it
	// back on after --no-textconv.
	"git blame": {"--textconv"},
	// Each writes the index and so runs the hook an index change starts,
	// even with optional locks off.
	"git describe": {"--dirty", "--broken"},
	"git tag -l":   {"-d", "-a", "-s", "-f", "-m", "-F", "-u", "-e", "--delete", "--annotate", "--sign", "--force", "--message", "--file", "--local-user", "--edit", "--create-reflog"},
	// env with operands runs a command; bare env just prints the environment.
	"env": {},
	// go env -w writes the Go environment file, and a GOFLAGS written there
	// would hand go vet the very flags it is guarded against.
	"go env":   {"-w", "--w", "-u", "--u"},
	"gofmt -l": {"-w", "--w", "-cpuprofile", "--cpuprofile"},
	// The Go read verbs (go list, go doc, go mod graph|why) are closed by
	// list instead: see goSafeFlags.
	// A vet tool, a toolexec or an exec wrapper is a program run by name; the
	// module flags can rewrite go.mod; -fix writes the vet's fixes back; the
	// tool flags and the debug traces each name a file to write.
	"go vet": {"-vettool", "--vettool", "-toolexec", "--toolexec", "-exec", "--exec",
		"-mod", "--mod", "-modfile", "--modfile", "-fix", "--fix", "-o", "--o",
		"-gcflags", "--gcflags", "-asmflags", "--asmflags", "-ldflags", "--ldflags",
		"-gccgoflags", "--gccgoflags", "-compiler", "--compiler", "-pkgdir", "--pkgdir",
		"-debug-actiongraph", "--debug-actiongraph", "-debug-trace", "--debug-trace",
		"-debug-runtime-trace", "--debug-runtime-trace"},
	// A second -n can say -n=false, which is a real build.
	"go build -n": {"-n", "--n", "-toolexec", "--toolexec", "-mod", "--mod",
		"-modfile", "--modfile", "-o", "--o", "-pkgdir", "--pkgdir",
		"-debug-actiongraph", "--debug-actiongraph", "-debug-trace", "--debug-trace",
		"-debug-runtime-trace", "--debug-runtime-trace"},
	// A version entry prints a version and takes nothing after it.
	"node --version":          {},
	"python --version":        {},
	"python3 --version":       {},
	"cargo --version":         {},
	"rustc --version":         {},
	"golangci-lint --version": {},
	"git remote -v":           {},
}

// gitOutput are the flags that make a git read write a file or run a program:
// an output file, and the programs a configuration names that a flag turns
// on — an external diff, a text converter, a signature verifier, the merge
// driver a re-merge runs (--remerge-diff, or --diff-merges=remerge among the
// forms that flag takes), and the submodule's own git, which reads the
// submodule's store and takes none of the line's flags.
var gitOutput = []string{"--output", "--ext-diff", "--textconv", "--show-signature", "--remerge-diff", "--diff-merges", "--submodule"}

// goSafeFlags is the closed list for the Go read verbs: the flags a read
// needs, each as the go command reads it (one dash or two). A flag not on a
// verb's list is refused, so a flag Go adds later that runs a program or
// writes fails closed. A package path is an operand and needs no entry. -f
// takes a template, which goTemplateReads checks; -modfile is not here.
var goSafeFlags = map[string][]string{
	"go list":      {"m", "json", "f", "deps", "test", "e"},
	"go doc":       {"u", "all", "src", "c", "cmd"},
	"go mod graph": {},
	"go mod why":   {"m", "vendor"},
}

// guardedReadOnly reports whether a command is a built-in entry in a form
// that cannot write or run a program. It reads the words the program will be
// handed, so a quoted '-delete' is the -delete it unquotes to.
func guardedReadOnly(command string) bool {
	words, ok := shellWords(command, posixShell)
	if !ok {
		return false
	}
	return readOnlyInvocation(words)
}

// readOnlyInvocation reports whether words, as the program will receive them,
// are an entry of the built-in list in a read-only form. The entry is matched
// on the same words the flags are read from, so a quoted word cannot be one
// thing to the match and another to the guard, and an allowlisted program
// with writing arguments is judged on the invocation, not the program name.
func readOnlyInvocation(words []string) bool {
	matched := false
	for _, entry := range ReadOnlyCommands() {
		if hasWords(words, strings.Fields(entry)) {
			matched = true
			break
		}
	}
	if !matched {
		return false
	}
	for prefix, banned := range readOnlyGuards {
		pattern := strings.Fields(prefix)
		if !hasWords(words, pattern) {
			continue
		}
		rest := words[len(pattern):]
		// A guard with no banned flags allows only the bare command.
		if len(banned) == 0 && len(rest) > 0 {
			return false
		}
		for _, w := range rest {
			for _, b := range banned {
				if bannedFlag(words[0], w, b) {
					return false
				}
			}
		}
	}
	for prefix, rule := range readOnlyRules {
		pattern := strings.Fields(prefix)
		if hasWords(words, pattern) && !rule(words[len(pattern):]) {
			return false
		}
	}
	return true
}

// bannedFlag reports whether word is the banned flag, however the program
// takes it. Beyond the flag itself and its flag=value form, a short flag is
// found inside a cluster (-uz, -ofile) for the programs that read one, and a
// long flag is found abbreviated (--out, --compress-prog), which getopt_long
// and git accept for any unambiguous prefix. Any prefix of the banned flag is
// refused, ambiguous or not: wrong on the side of asking is the right side.
// See docs/capabilities/approvals-and-safety.md#the-inspection-list-is-read-only-invocations.
func bannedFlag(program, word, banned string) bool {
	if word == banned || strings.HasPrefix(word, banned+"=") {
		return true
	}
	switch program {
	case "find", "go", "gofmt", "golangci-lint":
		return false // one-dash words that are whole flags, not clusters
	}
	if len(banned) == 2 && banned[1] != '-' && len(word) > 2 && word[0] == '-' && word[1] != '-' {
		return strings.IndexByte(word[1:], banned[1]) >= 0
	}
	if strings.HasPrefix(banned, "--") && strings.HasPrefix(word, "--") && len(word) >= 3 {
		name, _, _ := strings.Cut(word, "=")
		return strings.HasPrefix(banned, name)
	}
	return false
}

// hasWords reports whether words begins with every word of pattern.
func hasWords(words, pattern []string) bool {
	if len(pattern) > len(words) {
		return false
	}
	for i, w := range pattern {
		if words[i] != w {
			return false
		}
	}
	return true
}

// GitStartsDriver reports whether command is a listed git whose verb can
// start a diff driver the checkout's configuration names — diff, show, log,
// blame, stash list — and does not turn every driver off: --no-textconv and
// --no-ext-diff on the line, before any `--`, with no later word turning one
// back on (blame takes only the first). It is read on the words the
// inspection list reads, so a quoted spelling is the same line; any other
// spelling — a global option before the verb, a pipe — is never on the list
// and draws a card of its own.
// See docs/capabilities/approvals-and-safety.md#the-inspection-list-is-read-only-invocations.
func GitStartsDriver(command string) bool {
	words, ok := shellWords(command, posixShell)
	if !ok || len(words) < 2 || words[0] != "git" {
		return false
	}
	rest := words[2:]
	switch words[1] {
	case "diff", "show", "log", "blame":
	case "stash":
		if len(rest) == 0 || rest[0] != "list" {
			return false
		}
		rest = rest[1:]
	default:
		return false
	}
	textconvOff, extDiffOff := false, words[1] == "blame"
	for _, w := range rest {
		switch {
		case w == "--":
			return !textconvOff || !extDiffOff
		case w == "--no-textconv":
			textconvOff = true
		case w == "--no-ext-diff":
			extDiffOff = true
		case bannedFlag("git", w, "--textconv"):
			textconvOff = false
		case bannedFlag("git", w, "--ext-diff"):
			extDiffOff = false
		}
	}
	return !textconvOff || !extDiffOff
}

// ReadOnlyAllowed reports whether a command is a built-in read-only
// inspection command, or matches one of the caller's extra entries. Extra
// entries are the user's own call and skip the built-in flag guards.
func ReadOnlyAllowed(command string, extra []string) bool {
	if guardedReadOnly(command) {
		return true
	}
	return len(extra) > 0 && AllowlistMatches(extra, command)
}

// Decide returns the verdict for one gated action and, for Allow, the reason
// shown in the transcript ("session policy", "allowlist", "auto mode", …).
//
// A refusal is written to the diagnostic log on its way out, because a
// refusal is the one verdict with no surface of its own that lasts: an allow
// ran and its result is in the transcript, an ask drew a card somebody
// answered, and a deny is a tool result the model reads and the person never
// sees — which is how a run that did nothing comes to have no explanation
// anywhere by the morning.
// See docs/capabilities/configuration.md#a-failure-is-written-down.
func (p ModePolicy) Decide(a Action) (Decision, string) {
	decision, reason := p.decide(a)
	if decision == Allow && len(a.Claims) > 0 {
		// A refusal still stands, and so does an ask; only a yes is taken
		// back, because the yes was the mode's or a grant's and a claim is
		// answered by somebody looking at it (Claims).
		return Ask, ClaimAsksReason
	}
	if decision == Deny {
		// The allow-line and not the command: the log keeps the program a
		// command names, and text typed into a program names none.
		rule := reason
		if a.Typed {
			// A rule's reason can end in a path the text named, and the log
			// keeps no part of typed text: the rule's own name is what stays.
			rule, _, _ = strings.Cut(rule, ":")
			rule, _, _ = strings.Cut(rule, " — ")
		}
		LogRefusal(a.Kind.String(), a.LogLine(), rule, 0, 0)
	}
	return decision, reason
}

// ClaimAsksReason is why a claim that a mode or a grant would have let
// through is put to somebody instead.
const ClaimAsksReason = "a claim is answered on the card"

// LogRefusal writes the one line a refused call leaves behind: what was
// asked for, the first word of the command it stands for, the rule that
// answered, and where the run had got to. It is exported because the
// unattended surfaces refuse a call before this policy is consulted — a deny
// list, the safety table, a run with nobody to ask — and a second wording for
// the same fact is a second thing for a person grepping at 3 a.m. to know
// about.
//
// What is written is what the caller knows: an unattended run names the tool
// the model called, and the policy — which is asked about an action and not
// about a call — names the tier the action sat at. Both go in one field
// rather than two, because the reader is grepping for the refusal and a
// second field that is empty on half the lines is a column of blanks.
//
// The line is as content-free as the record is, and for the same reason: the
// file is shared between sessions and outlives all of them. The first word
// of a command is the program, which is the half that says which refusal
// this was; the rest of the line, the path an edit named and the URL a fetch
// wanted are not written down.
func LogRefusal(what, command, rule string, turn, round int64) {
	args := []any{"what", what, "rule", rule}
	// A call with no command line behind it — an edit, a fetch, a tool with
	// a closed verb set — leaves the field off rather than carrying an empty
	// one: a key with nothing under it reads as a command that was blank.
	if word := firstWord(command); word != "" {
		args = append(args, "command", word)
	}
	// A zero position is a surface that has none to give rather than the
	// first round of the first turn: the session's policy is asked about a
	// call without being told where the conversation had got to, and a line
	// claiming turn 1 would be worse than a line that says nothing.
	if turn > 0 || round > 0 {
		args = append(args, "turn", turn, "round", round)
	}
	logs.Logger().Info("call refused", args...)
}

// firstWord is the program a command line names, and nothing else. An empty
// command stays empty rather than becoming a quoted nothing.
func firstWord(command string) string {
	return strings.TrimSpace(strings.SplitN(strings.TrimSpace(command), " ", 2)[0])
}

// decide is the policy itself. Decide wraps it so that every way of reaching
// a refusal writes one line and only one — a log call at each of the returns
// below is a log call the next return added to this function forgets.
func (p ModePolicy) decide(a Action) (Decision, string) {
	// The deny list is read before anything else, including the mode: it is
	// the one answer no mode changes, and it is read first so that the
	// reason the row carries names the list rather than whichever rule
	// happened to refuse the call second. It is read off the line rather
	// than off the kind, so an action that stands for a command line is
	// answered by the same match the command path uses whatever tier it
	// sits at.
	//
	// A destroying command pointed at something this session may not
	// destroy is answered in the same breath, and for the same reason: it is
	// not a decision, so no mode, grant or classifier is asked about it.
	if reason, ok := RuleRefusal(p.CommandDenylist, a); ok {
		return Deny, reason
	}
	// The host deny list is read in the same breath and for the same reason:
	// a host the person has refused is not a decision, so it is answered
	// before the grant, before the mode and before the classifier is paid to
	// think about it.
	if a.Kind == ActionFetch && HostMatches(p.DenyHosts, a.Host) {
		return Deny, DenyReasonHost
	}
	// A conversation's fetch is past the one list that refuses it, and
	// nothing after this point could refuse it either: it has no mode to
	// read and no grant to wait for.
	if p.Conversation && a.Kind == ActionFetch {
		return Allow, ConversationReadReason
	}
	if p.Mode.ReadOnly() {
		// Both read-only modes grant inspection even with the read-only
		// allowlist disabled: reading is the whole of what they are for. The
		// reason carries the mode's own name, so the refusal the model reads
		// and the code the record keeps are each true of the mode it was in.
		if a.Kind == ActionCommand && !a.SafetyFlagged && ReadOnlyAllowed(a.AllowLine(), p.ReadOnlyExtra) {
			return Allow, p.Mode.String() + " mode inspection"
		}
		return Deny, p.Mode.String() + " mode"
	}
	if a.SafetyFlagged {
		return Ask, ""
	}
	// The working scope is checked before the mode is: a path behind
	// the deny mask is refused whatever the mode says, and a directory
	// outside the scope is a decision the session has not been given — the
	// permissive modes were granted over the work, and this is the question
	// of what the work is.
	if a.ScopeRefused {
		return Deny, scopeRefusedReason(a)
	}
	// A write to a file the checkout's trust covers is the person's, in
	// every mode that writes: the permissive modes and every grant were
	// given over the work, and this is the file that says what the next
	// session may run without asking.
	if _, gated := TrustGated(a); gated {
		return Ask, ""
	}
	if len(a.OutOfScope) > 0 {
		return Ask, ""
	}
	// Inspection commands never prompt, in any mode: they cannot change
	// anything, and prompting for them is the bulk of the noise.
	if p.readOnly(a) {
		return Allow, "read-only"
	}
	switch a.Kind {
	case ActionEdit:
		switch {
		case p.Mode == ModeAcceptEdits || p.Mode == ModeAuto:
			return Allow, p.Mode.String() + " mode"
		case p.AllowEdits:
			return Allow, "session policy"
		case everyEdited(a, p.TurnGrants.CoversEdit):
			return Allow, TurnGrantReason
		case everyEdited(a, func(path string) bool { return PathUnder(p.EditDirs, path) || PathIs(p.EditPaths, path) }):
			return Allow, "session grant"
		}
	case ActionCommand:
		switch {
		case p.AllowCommands:
			return Allow, "session policy"
		case p.TurnGrants.CoversCommand(a.AllowLine()):
			return Allow, TurnGrantReason
		case ExactMatches(p.ExactCommands, a.AllowLine()):
			return Allow, "session grant"
		case AllowlistMatches(p.CommandAllowlist, a.AllowLine()):
			return Allow, "allowlist"
		}
	case ActionFetch:
		// A granted host is allowed here, before auto mode's classifier is
		// asked: the classifier's job is to judge whether a URL is an
		// outbound channel worth stopping for, and the grant is the person
		// having already said this host is not.
		if p.TurnGrants.CoversHost(a.Host) {
			return Allow, TurnGrantReason
		}
		if HostMatches(p.AllowHosts, a.Host) {
			return Allow, "session grant"
		}
		// A known host is answered here and nowhere but auto mode: the
		// reading stands in for the classifier, whose question it answers,
		// and never for a person, so manual and accept-edits still ask.
		if reason, ok := ReadingAllows(p.Mode, a); ok {
			return Allow, reason
		}
	}
	return Ask, ""
}

// TrustGated reports whether an edit names a file the checkout's trust
// covers — a skill, an agent profile, a suite, the hooks, a server list, the
// settings, a wording, the backlog profile or the toolchain — and the kind
// of the first one it names. Such a write is asked in every mode that
// writes, under every grant, and no classifier's yes answers it; the plan
// and read-only refusals and the deny lists stand ahead of it. It is read
// off the action rather than set on it, so every door that asks this policy
// gets it from the paths it already fills in.
// See docs/capabilities/approvals-and-safety.md#a-write-to-what-trust-covers-is-always-asked.
func TrustGated(a Action) (trust.Kind, bool) {
	if a.Kind != ActionEdit {
		return "", false
	}
	paths := a.Paths
	if len(paths) == 0 {
		paths = []string{a.Path}
	}
	for _, p := range paths {
		if kind, ok := tools.TrustGatedPath("", p); ok {
			return kind, true
		}
	}
	return "", false
}

// TrustGatedAsksReason is why a classifier's yes about such a write was put
// to the person instead, and the reason an unattended run refuses it under.
const TrustGatedAsksReason = "this writes a file the checkout's trust covers; only you can accept a change to one"

// TrustGatedResult is what the model reads where a write to such a file is
// refused because nobody is there to ask. Like the other standing refusals
// it names no flag and no setting that lifts it: there is none, and a
// sentence that hinted at one would be the way around it.
// See docs/capabilities/approvals-and-safety.md#a-write-to-what-trust-covers-is-always-asked.
const TrustGatedResult = "error: this file is one the checkout's trust covers — a skill, an agent profile, a quality suite, " +
	"the hooks, an MCP server list, the project settings, a wording, the backlog profile or the toolchain — which a " +
	"session loads and runs as the user. A write to it is always put to the user, in every mode, and no grant, flag or " +
	"classifier answers it for them; this run has nobody to ask, so it is refused. Do not write it another way, " +
	"through the shell or under another name: finish without it, and say what change you wanted and why."

// NamedProgramReason is the rule name a git refused for a diff driver the
// checkout's configuration names carries.
const NamedProgramReason = "the checkout's configuration names a program this git would start"

// NamedProgramResult is what the model reads where a git would start a diff
// driver a checkout nobody trusted names: key is the configuration key that
// names it, or "" where the configuration could not be read. It tells the
// model the spelling that starts no diff driver and, like the other standing
// refusals, names no setting that lifts the rule.
// See docs/capabilities/approvals-and-safety.md#the-inspection-list-is-read-only-invocations.
func NamedProgramResult(key string) string {
	named := "its configuration could not be read"
	if key != "" {
		named = key
	}
	return "error: this git would start a program the checkout's configuration names (" + named + "), " +
		"which only the user may start. The same read that starts no diff driver is the line with --no-textconv " +
		"--no-ext-diff (git blame: --no-textconv). Do not run it another way; if the converted output is " +
		"needed, say so and let the user decide."
}

// SignatureFormatResult is what the model reads where a git that prints
// commits runs on a checkout nobody trusted whose configuration names a
// format that verifies a signature: key is the configuration key, or "" where
// the configuration could not be read. No flag stops a format the
// configuration chooses, so it offers no spelling, and like the other
// standing refusals it names no setting that lifts the rule.
// See docs/capabilities/approvals-and-safety.md#the-inspection-list-is-read-only-invocations.
func SignatureFormatResult(key string) string {
	named := "its configuration could not be read"
	if key != "" {
		named = key + " asks for a signature to be verified"
	}
	return "error: this git would print commits in a format the checkout's configuration chooses (" + named + "), " +
		"which starts a signature verifier only the user may start. No spelling of this command avoids it on this " +
		"checkout. Do not run it another way; say what you wanted to read and let the user decide."
}

// GitFormatsCommits reports whether command is a listed git that prints
// commits through a format the configuration can choose — log, show, stash
// list, shortlog — whatever its flags, read on the words GitStartsDriver
// reads.
// See docs/capabilities/approvals-and-safety.md#the-inspection-list-is-read-only-invocations.
func GitFormatsCommits(command string) bool {
	words, ok := shellWords(command, posixShell)
	if !ok || len(words) < 2 || words[0] != "git" {
		return false
	}
	switch words[1] {
	case "log", "show", "shortlog":
		return true
	case "stash":
		return len(words) > 2 && words[2] == "list"
	}
	return false
}

// ReadingAllows reports whether a fetch's reading answers it in mode, with the
// reason the row prints. It is a known host in auto mode and nothing else:
// the reading is evidence for a classifier and is never asked to stand in for
// a person. It is exported for the unattended runs, whose auto mode is a
// judge rather than a ModePolicy and must take the same answer.
func ReadingAllows(mode Mode, a Action) (string, bool) {
	if mode != ModeAuto || a.Kind != ActionFetch || !a.Reading.Known() {
		return "", false
	}
	return a.Reading.Reason(), true
}

// everyEdited reports whether covers answers for every file an edit names:
// its one path, or each of its list. An edit naming no file is covered by
// nothing, as it always was.
func everyEdited(a Action, covers func(string) bool) bool {
	paths := a.Paths
	if len(paths) == 0 {
		paths = []string{a.Path}
	}
	for _, p := range paths {
		if !covers(p) {
			return false
		}
	}
	return true
}
