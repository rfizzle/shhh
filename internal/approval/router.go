// Package approval is the standing rules every door a gated call comes
// through asks before it answers: the person's deny lists, what a command
// destroys that no session may, the containment requirement, and what a call
// reaches outside the working scope.
//
// There are two doors. The screen puts a call it cannot answer to a person on
// a card; a run with nobody in front of it — a scripted run, a served session
// — answers from its flags, its judge, or a refusal. What each door answers
// once the rules have had their say is its own: grants, the mode and the card
// on the screen; --yes, --allow, the judge and the flat refusal on the other.
// What the rules answer is not, and it is written here once so a rule added
// for one door cannot be missing at the other.
// See docs/capabilities/approvals-and-safety.md#a-deny-list-is-answered-before-anything-can-allow.
package approval

import (
	"context"
	"os"
	"time"

	"github.com/rfizzle/shhh/internal/hostgit"
	"github.com/rfizzle/shhh/internal/observe"
	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/radius"
	"github.com/rfizzle/shhh/internal/scope"
	"github.com/rfizzle/shhh/internal/tools"
)

// Router is the standing rules of one session, built from what the session
// was given: the two deny lists from its configuration, and its containment —
// the working scope, the directory it runs in, and the refusal it gives every
// command where it was told to contain them and cannot. The zero value is a
// session with no rules, which refuses nothing.
//
// It holds no grant and no mode. Those answer a question the rules have left
// open, and only the screen has anybody to make one.
type Router struct {
	// Denylist is behavior.command_denylist: command prefixes refused in
	// every mode, under every flag.
	Denylist []string
	// DenyHosts is web.deny_hosts: hosts no fetch reaches.
	DenyHosts []string
	// Scope is the session's working scope; nil is a surface with none.
	Scope *scope.Scope
	// Workspace is the directory the session's commands run in where it is
	// not the scope's root. Empty is the scope's root.
	Workspace string
	// Containment is the refusal every command gets where the session was
	// told to contain its commands and nothing can; empty where it can.
	Containment string
	// OwnPrograms is the checkout's trust answer to whether a program it
	// carries may be run by something shhh starts — the one a commit takes
	// for its hooks, taken here for a diff driver its configuration names.
	// The zero value withholds.
	OwnPrograms bool
}

// Call is one gated call as the rules read it. Each door builds it with
// CallOf from the call's classification; nothing here reads a tool's
// arguments.
type Call struct {
	// Command is the line the deny list is matched against: the command a
	// command runs, a process start's, and the line a tool with a closed
	// verb set stands for (a git write's `git commit`).
	Command string
	// Also is every further reading of typed text, each a text of its own and
	// never joined to Command or to one another, since a quote one leaves open
	// would swallow the next. Every rule below that reads a line reads each of
	// them, and the first refusal stands.
	// See docs/capabilities/approvals-and-safety.md#a-deny-list-is-answered-before-anything-can-allow.
	Also []string
	// Host is the host a fetch leaves for, matched against the host deny
	// list. A call with a host is a fetch, and the command lists do not
	// answer it.
	Host string
	// Write marks a call at the write tier: its line is matched against the
	// deny list, and what it destroys is not read, because it is not a
	// command the model wrote.
	Write bool
	// Path is the file a write names, as the model wrote it: the target the
	// git-program-path rule reads, cleaned and resolved against the
	// session's directory. Empty for a call that names no file.
	Path string
	// Paths is every file an edit across a list names, Path the first; nil
	// for a call naming one. The rule refuses the call when any of them is
	// refused.
	Paths []string
	// InDir marks a command run in the session's own directory. A process
	// start names a directory of its own, so its relative paths prove
	// nothing and only its absolute ones are read.
	InDir bool
	// Runs marks a call that runs a command — the command tool and a
	// process start — which is the whole of what the containment
	// requirement is about.
	Runs bool
}

// CallOf is a classified call as the rules read it, and the one place a Call
// is filled in. Each door classifies the call it holds, adds what only it
// can read — the host a fetch leaves for — and asks here, so a field added
// to Call is filled at both doors or at neither.
//
// A command typed for the command tool runs in the session's own directory;
// a process start names one of its own; a call at the write tier carries its
// line for the deny list alone.
func CallOf(name string, c permission.Classified) Call {
	runs := c.Tier == permission.TierCommand && c.Action.Kind == permission.ActionCommand
	return Call{
		Command: c.Action.Command,
		Also:    c.Action.Also,
		Host:    c.Action.Host,
		Write:   c.Tier == permission.TierWrite,
		Path:    c.Action.Path,
		Paths:   c.Action.Paths,
		InDir:   runs && name == tools.ExecCommandName,
		Runs:    runs,
	}
}

// readings is each reading of the call as a call of its own, so a rule that
// answers for one line answers for every one and a quote left open in a
// reading hides nothing from the next.
func (c Call) readings() []Call {
	if len(c.Also) == 0 {
		return []Call{c}
	}
	first := c
	first.Also = nil
	out := []Call{first}
	for _, line := range c.Also {
		next := first
		next.Command = line
		out = append(out, next)
	}
	return out
}

// firstRefusal is the first refusal a rule gives to any reading of the call.
func firstRefusal(c Call, rule func(Call) (Refusal, bool)) (Refusal, bool) {
	for _, one := range c.readings() {
		if refusal, ok := rule(one); ok {
			return refusal, true
		}
	}
	return Refusal{}, false
}

// Refusal is a rule's answer: what the model is told, the rule name the row
// carries, and the code the record files it under.
type Refusal struct {
	Result string
	Reason string
	Code   string
}

// Contained is the refusal a call gets because the session cannot contain
// the command it runs, or "" where it runs. A git write carries a line only
// for the deny list to match, and it is not a command the assistant wrote, so
// it is never refused here.
// See docs/capabilities/containment.md#a-git-write-is-not-a-command.
func (r Router) Contained(c Call) string {
	if r.Containment == "" || c.Command == "" || !c.Runs {
		return ""
	}
	return r.Containment
}

// Rule is the refusal no mode, grant, flag or judge reaches: the host deny
// list for a fetch; for a command line, the deny list and then a destroying
// command pointed at something this session may not destroy. ok is false
// where none of them answers.
//
// A refused host and a refused command are the same act and told apart only
// in what the model reads: a host is refused whatever the URL, and a retry
// with another path is the loop that wording exists to stop.
// See docs/capabilities/approvals-and-safety.md#some-targets-are-never-destroyed.
func (r Router) Rule(c Call) (Refusal, bool) {
	if c.Host != "" {
		if permission.HostMatches(r.DenyHosts, c.Host) {
			return Refusal{Result: permission.DeniedHostResult, Reason: permission.DenyReasonHost, Code: observe.ReasonDenylist}, true
		}
		return Refusal{}, false
	}
	// A write names a file in the session's own directory; the config read
	// for the paths it points git at is that directory's repository's.
	for _, p := range append([]string{c.Path}, c.Paths...) {
		if p != "" && tools.GitProgramPath(r.where(true).Dir, p) {
			return Refusal{Result: tools.GitProgramPathResult, Reason: permission.DenyReasonGitPath, Code: observe.ReasonSafety}, true
		}
	}
	return firstRefusal(c, r.ruleLine)
}

// ruleLine is Rule's reading of one line: the deny list, then what it destroys.
func (r Router) ruleLine(c Call) (Refusal, bool) {
	if c.Command == "" {
		return Refusal{}, false
	}
	reason, ok := permission.RuleRefusal(r.Denylist, permission.Action{Command: c.Command, Irreplaceable: r.Irreplaceable(c)})
	if !ok {
		return Refusal{}, false
	}
	code := observe.ReasonDenylist
	if permission.IsIrreplaceable(reason) {
		// Filed with the safety table's refusals: it is that table's
		// destroying rows, read against where they point.
		code = observe.ReasonSafety
	}
	return Refusal{Result: permission.RuleRefusedResult(reason), Reason: reason, Code: code}, true
}

// Irreplaceable is what a call's command destroys that this session may not,
// in the words the refusal names it with, or "": the first any reading names.
func (r Router) Irreplaceable(c Call) string {
	if c.Write || c.Host != "" {
		return ""
	}
	for _, one := range c.readings() {
		if one.Command == "" {
			continue
		}
		if what := radius.Destroys(one.Command, r.where(one.InDir)).Refusal(); what != "" {
			return what
		}
	}
	return ""
}

// MaskedReason is the rule name a command refused by Masked carries.
const MaskedReason = "protected path"

// Masked is the refusal a call's command gets for naming a path the read
// tools refuse — a store behind the deny mask, or one of shhh's own files —
// by any spelling the line resolves: the read tools' own sentence for that
// path, which names no way around it, filed with the safety table's
// refusals. Like Rule it is answered before any mode, grant, flag, allowlist
// or judge, on every host, contained or not, because the check is the one the
// readers make and they make it whatever the containment. A child agent's
// command is asked here too, from its own directory. A path the line
// does not resolve is refused by nothing here, and neither is a here-document's
// body, which is text and not a path the line names.
// See docs/capabilities/approvals-and-safety.md#a-command-that-names-a-protected-path-is-refused.
func (r Router) Masked(c Call) (Refusal, bool) {
	return firstRefusal(c, r.maskedLine)
}

// maskedLine is Masked's reading of one line.
func (r Router) maskedLine(c Call) (Refusal, bool) {
	if c.Command == "" || c.Write || c.Host != "" {
		return Refusal{}, false
	}
	body := tools.WithoutHeredocBodies(c.Command)
	err := radius.NamesMasked(body, r.where(c.InDir), tools.RefuseSecret)
	if err == nil {
		return r.writesGitPath(body, c)
	}
	return Refusal{Result: "error: " + err.Error(), Reason: MaskedReason, Code: observe.ReasonSafety}, true
}

// writesGitPath is the refusal for a command that writes a path git runs or
// reads as configuration, or sets a git configuration key that names a
// program or an include: the file tools' rule and their sentence, put to the
// paths a command line writes. Reading such a path is not refused. A path
// the line builds is refused by nothing here, and containment is what answers
// it; one relative to a directory the line may be in is read from each.
// See docs/capabilities/approvals-and-safety.md#a-command-that-writes-where-git-runs-it-is-refused.
func (r Router) writesGitPath(body string, c Call) (Refusal, bool) {
	root := r.where(true).Dir
	err := radius.NamesWritten(body, r.where(c.InDir), func(p string) error {
		if tools.GitProgramPath(root, p) {
			return tools.ErrGitProgramPath
		}
		return nil
	})
	if err == nil {
		return Refusal{}, false
	}
	return Refusal{Result: tools.GitProgramPathResult, Reason: permission.DenyReasonGitPath, Code: observe.ReasonSafety}, true
}

// namedProgramWait is how long the configuration read NamedProgram makes may
// take; one that takes longer is one that could not be read.
const namedProgramWait = 5 * time.Second

// NamedProgram refuses a git line that would start a program an untrusted
// checkout's own configuration names. A diff driver — an external diff, a
// driver's command, a text converter — only a flag turns off, and the line
// the model typed is what runs, so a line that would start one is refused
// with the spelling that starts no driver. A format that verifies a
// signature no flag turns off, so a line that prints commits on a checkout
// naming one is refused whatever it says, and offered no spelling. A
// configuration that cannot be read is one that names both. Like Masked it is
// answered before any mode, grant, flag, allowlist or judge; a trusted
// checkout runs the line as typed, as its commits run its hooks.
// See docs/capabilities/approvals-and-safety.md#the-inspection-list-is-read-only-invocations.
func (r Router) NamedProgram(c Call) (Refusal, bool) {
	return firstRefusal(c, r.namedProgramLine)
}

// namedProgramLine is NamedProgram's reading of one line.
func (r Router) namedProgramLine(c Call) (Refusal, bool) {
	if c.Command == "" || c.Write || c.Host != "" || r.OwnPrograms {
		return Refusal{}, false
	}
	drivers, formats := permission.GitStartsDriver(c.Command), permission.GitFormatsCommits(c.Command)
	if !drivers && !formats {
		return Refusal{}, false
	}
	w := r.where(c.InDir)
	dir := w.Dir
	if dir == "" {
		dir = w.Root
	}
	ctx, cancel := context.WithTimeout(context.Background(), namedProgramWait)
	defer cancel()
	keys, err := hostgit.NamedPrograms(ctx, dir)
	refuse := func(result string) (Refusal, bool) {
		return Refusal{Result: result, Reason: permission.NamedProgramReason, Code: observe.ReasonSafety}, true
	}
	if err != nil {
		if formats {
			return refuse(permission.SignatureFormatResult(""))
		}
		return refuse(permission.NamedProgramResult(""))
	}
	if formats {
		for _, key := range keys {
			if hostgit.FormatKey(key) {
				return refuse(permission.SignatureFormatResult(key))
			}
		}
	}
	if drivers {
		for _, key := range keys {
			if !hostgit.FormatKey(key) {
				return refuse(permission.NamedProgramResult(key))
			}
		}
	}
	return Refusal{}, false
}

// Disposable is what a run whose machine is disposable still refuses a
// call's command for, beyond the rules every surface asks: the clause after
// "command denied (", and true, or false where nothing does. The run's scope
// holds the root, so nothing else keeps a command off these:
//   - a write or delete under shhh's own files or the deny mask, held to the
//     check the editor is held to (tools.RefuseSecret);
//   - a delete whose target the destroy rule could not resolve — a variable,
//     a substitution, a glob, targets fed on stdin — since that rule refuses
//     only what it can prove;
//   - a write whose path the shell builds, or that is relative to a
//     directory an earlier command moved to.
//
// See docs/capabilities/headless.md#a-throwaway-machine-can-be-said-so.
func (r Router) Disposable(c Call) (string, bool) {
	for _, one := range c.readings() {
		if why, ok := r.disposableLine(one); ok {
			return why, true
		}
	}
	return "", false
}

// disposableLine is Disposable's reading of one line.
func (r Router) disposableLine(c Call) (string, bool) {
	if c.Command == "" || c.Write || c.Host != "" {
		return "", false
	}
	// The reading has already put the home directory's spellings into the
	// path, and left every other expansion to UnprovenWrites below.
	for _, p := range radius.WritePaths(c.Command) {
		if tools.RefuseSecret(p) != nil {
			return "reaches " + p + "); shhh's own files and the stores behind the deny mask stay refused on a disposable machine", true
		}
	}
	if u := radius.Destroys(c.Command, r.where(c.InDir)).Unresolved; len(u) > 0 {
		return "destroys " + u[0] + "); a target that cannot be read from the command stays refused on a disposable machine: name it as an absolute path", true
	}
	if u := radius.UnprovenWrites(c.Command); len(u) > 0 {
		return "writes " + u[0] + "); a path that cannot be read from the command stays refused on a disposable machine: name it as an absolute path", true
	}
	return "", false
}

// Scratch reports whether a call's command is a delete of untracked scratch
// inside the workspace, read against the same place Irreplaceable reads it.
// See docs/capabilities/approvals-and-safety.md#severity-moves-the-default.
//
// Scratch lifts a flag, so it is the one answer that must hold for every
// reading: a call with a reading that is not a scratch delete is not one.
func (r Router) Scratch(c Call) bool {
	for _, one := range c.readings() {
		if one.Command == "" || one.Write || one.Host != "" ||
			!radius.ScratchDelete(one.Command, r.where(one.InDir)) {
			return false
		}
	}
	return true
}

// where is where a command is read for what it destroys: the working scope,
// its root, the directory the command runs in where the call says, and the
// home directory. A session with no scope and no workspace reads from the
// directory shhh runs in.
func (r Router) where(inDir bool) radius.Where {
	w := radius.Where{Scope: r.Scope, Root: r.Workspace}
	if r.Scope != nil {
		w.Root = r.Scope.Root()
	}
	if w.Root == "" {
		w.Root, _ = os.Getwd()
	}
	if inDir {
		w.Dir = w.Root
		if r.Workspace != "" {
			w.Dir = r.Workspace
		}
	}
	w.Home, _ = os.UserHomeDir()
	return w
}

// Reached is one directory a call reaches outside the working scope, and what
// it is: an ordinary directory, one only a person may grant, or one behind the
// containment deny mask that nothing grants.
type Reached struct {
	Dir    string
	Class  scope.Class
	Reason string
}

// Outside is what these paths reach outside the working scope, in the order
// they named it, each with its class. Each door reads it at its own moment —
// the screen before its card, an unattended run after its flags — and the
// refusal of a directory behind the deny mask is the same refusal either way.
// See docs/capabilities/containment.md#two-classes-of-directory-never-come-along.
func (r Router) Outside(paths ...string) []Reached {
	if r.Scope == nil || len(paths) == 0 {
		return nil
	}
	dirs := r.Scope.Outside(paths...)
	if len(dirs) == 0 {
		return nil
	}
	out := make([]Reached, len(dirs))
	for i, d := range dirs {
		class, reason := scope.Classify(d)
		out[i] = Reached{Dir: d, Class: class, Reason: reason}
	}
	return out
}

// Policy is a mode policy with these rules in it: the two deny lists the
// policy reads before its mode, filled from here rather than by each caller,
// so a policy built for a door cannot be missing a list the door holds.
func (r Router) Policy(p permission.ModePolicy) permission.ModePolicy {
	p.CommandDenylist = r.Denylist
	p.DenyHosts = r.DenyHosts
	return p
}
