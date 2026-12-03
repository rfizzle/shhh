package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/approval"
	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/scope"
	"github.com/rfizzle/shhh/internal/tools"
	"github.com/spf13/cobra"
)

// A checkout's behavior.scope_dirs may name an ordinary directory and never a
// sensitive one; the config package cannot import the scope that says which.
// See docs/capabilities/containment.md#two-classes-of-directory-never-come-along.
func init() {
	config.ScopeDirClass = func(dir string) (bool, string) {
		class, reason := scope.Classify(dir)
		return class == scope.Ordinary, reason
	}
}

// sessionScope builds a session's working scope: the directory the
// session was opened in, plus the directories config and --add-dir put beside
// it. A directory named on the command line that cannot be granted fails the
// session — the user typed it and is waiting for it to be in scope — while a
// stale entry in the config file is reported and skipped, because a directory
// that moved months ago should not stop a session starting.
func sessionScope(cfg config.Config, flagged []string) (*scope.Scope, error) {
	ws, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	sc, problems := scope.New(ws)
	if len(problems) > 0 {
		return nil, problems[0]
	}
	for _, dir := range cfg.Behavior.ScopeDirs {
		if _, err := sc.Add(dir); err != nil && !errors.Is(err, scope.ErrAlreadyInScope) {
			fmt.Fprintf(os.Stderr, "warning: behavior.scope_dirs: %v\n", err)
		}
	}
	for _, dir := range flagged {
		if _, err := sc.Add(dir); err != nil && !errors.Is(err, scope.ErrAlreadyInScope) {
			return nil, fmt.Errorf("--add-dir: %w", err)
		}
	}
	return sc, nil
}

// addDirFlag registers --add-dir on a command that opens a session. It is the
// start-up form of /add-dir: the same grant, made before there is a session
// to make it in.
func addDirFlag(cmd *cobra.Command, target *[]string) {
	cmd.Flags().StringArrayVar(target, "add-dir", nil,
		"add a directory to the session's working scope (repeatable; extends behavior.scope_dirs)")
}

// headlessScopeCheck answers what a headless run may do about the paths a
// call reaches outside its working scope. There is nobody to ask, so
// the answer is the same one the interactive card would get from a permissive
// mode: an ordinary directory comes into scope under --yes, a sensitive one
// never does, and a directory behind the containment deny mask is refused
// whatever the flags say. Everything granted here is added to the scope, so
// the contained command that follows can actually write there.
func headlessScopeCheck(sc *scope.Scope, yes bool, paths []string) (deny string, ok bool) {
	if sc == nil || len(paths) == 0 {
		return "", true
	}
	// What each directory is comes from the standing rules, which the
	// screen reads the same directories through before its card.
	reached := approval.Router{Scope: sc}.Outside(paths...)
	if len(reached) == 0 {
		return "", true
	}
	for _, r := range reached {
		switch dir := r.Dir; r.Class {
		case scope.Refused:
			return "error: " + dir + " is outside the working scope and cannot be granted (" + r.Reason + ")", false
		case scope.Sensitive:
			return "error: " + dir + " is outside the working scope and is sensitive (" + r.Reason +
				"); a headless run never adds one — pass --add-dir " + dir + " if that is what you want", false
		}
	}
	if !yes {
		return "error: " + reached[0].Dir + " is outside the working scope; headless runs stay inside it (pass --add-dir " +
			reached[0].Dir + ", or --yes to let the run add ordinary directories itself)", false
	}
	for _, r := range reached {
		if _, err := sc.Add(r.Dir); err != nil && !errors.Is(err, scope.ErrAlreadyInScope) {
			return "error: " + err.Error(), false
		}
	}
	return "", true
}

// scopePromptBlock tells the model where the work is. A model that
// does not know the boundary spends its rounds proposing calls the user has
// to refuse one at a time, or routing around a refusal it reads as a broken
// tool; one that does asks for the directory instead, which is a sentence the
// user can answer with /add-dir. grantable is whether anybody can answer
// that sentence during the session: a -p run and a served session have their
// scope fixed at launch, so they are told to name the directory for the next
// run instead of asking for a command they cannot receive.
// See docs/capabilities/containment.md#asking-for-a-directory-is-the-way-through.
func scopePromptBlock(sc *scope.Scope, grantable bool) string {
	if sc == nil {
		return ""
	}
	var b strings.Builder
	if slices.Contains(sc.All(), string(filepath.Separator)) {
		// Nothing is outside the scope, so there is no directory to ask for.
		return "# Working scope\nThis session works in " + sc.Root() + ", and the whole filesystem is in scope: " +
			"nothing on this machine is outside it, so no directory needs to be asked for. " +
			"The filesystem root, the home directory, the workspace root itself, any repository's git store " +
			"and the stores behind the deny mask are still never destroyed."
	}
	b.WriteString("# Working scope\nThis session works in " + sc.Root())
	for _, d := range sc.Beyond() {
		b.WriteString(", " + d)
	}
	b.WriteString(".\n")
	const refused = "When the work needs a directory outside it — an edit there is refused, or a contained command fails on a path there — "
	const around = "do not work around the boundary by copying files into the scope, pointing HOME or a cache somewhere else, or reaching the path through another tool"
	if grantable {
		b.WriteString("Paths outside it need the user's approval before anything writes to them, whatever the permission mode says, and a sensitive directory is granted only by the user's own /add-dir.\n")
		b.WriteString(refused + "ask the user to run /add-dir <path>, naming the directory and why the task needs it. ")
		b.WriteString("That is the expected way through, not a failure to report: " + around + ". ")
		b.WriteString("If the path was only somewhere to put scratch output, put it inside the scope instead and ask for nothing.")
		return b.String()
	}
	b.WriteString("Paths outside it need approval before anything writes to them, and nothing can add a directory during this run.\n")
	b.WriteString(refused + around + ": finish what the scope allows, and say which directory the work needs and why, so the run can be started again with --add-dir <path>.")
	return b.String()
}

// rescopePrompt puts the working scope as it stands into a system prompt
// built at a session boundary, in place of the block said at launch. The
// block is folded into the session's standing extra once, and a grant made
// since was announced to the conversation the boundary drops, so a new
// session that still said the old set would never hear of it.
// See docs/capabilities/containment.md#scope-is-the-set-of-directories-the-work-may-reach.
func rescopePrompt(text, said string, sc *scope.Scope) string {
	if said == "" {
		return text
	}
	return resayBlock(text, said, scopePromptBlock(sc, true), "")
}

// resayBlock replaces a block said at launch with what it says now, in a
// system prompt built again at a session boundary. The last occurrence is
// replaced because these blocks follow the instruction files, which are free
// to quote them. A block that was empty at launch left no text to replace,
// so it goes where the join of the standing extra would have put it: ahead
// of next, the block that followed it, with the separator between them. A
// block that is empty now takes its separator with it.
func resayBlock(text, said, now, next string) string {
	if now == said {
		return text
	}
	if said == "" {
		i := strings.LastIndex(text, next)
		if next == "" || i < 0 {
			return text
		}
		return text[:i] + now + "\n\n" + text[i:]
	}
	i := strings.LastIndex(text, said)
	if i < 0 {
		return text
	}
	end := i + len(said)
	if now == "" && strings.HasPrefix(text[end:], "\n\n") {
		end += 2
	}
	return text[:i] + now + text[end:]
}

// commandEnvironment is what a session resolved about the commands it will
// run, in the pieces the model has to be told: what wraps one, what that
// wrap allows, and how long one may take. It is resolved once, where the
// containment is built, so the prompt cannot say one thing in the first round
// and another in the fortieth.
type commandEnvironment struct {
	// Mechanism is what contains a command; empty is a session whose
	// commands run bare, which is a fact in its own right and not an absence
	// to leave unsaid.
	Mechanism string
	// Profile is the mechanism's named policy, and Network the one question
	// about it a command can fail on without any sign of why.
	Profile string
	Network bool
	// Hosts narrows an open network to the hosts the mechanism holds it
	// to; empty is the network the profile gives.
	Hosts []string
	// AutoNet is auto mode's host allowlist where it holds the network: "auto"
	// while the session is in auto mode, "always" for a run that is in it
	// throughout, empty where it does not apply (autoNetSaid).
	AutoNet string
	// Refused is a session that requires containment on a host with none:
	// nothing it asks for will run, so the block says that instead.
	Refused bool
	// Ceiling is how long one command may take. Zero is a session that does
	// not bound one.
	Ceiling time.Duration
	// Backgrounds says a command still printing when the ceiling arrives is
	// handed to the process supervisor rather than stopped. A surface with no
	// supervisor has nowhere to put one, so the two say different things
	// about the same number.
	Backgrounds bool
	// Disposable is a run that said its machine is a throwaway container.
	Disposable bool
}

// offersCommands reports whether a surface registered the tool the command
// environment describes. A conversation has no runner, and telling it what a
// command of its would run under describes an action it cannot take — which
// is the failure prompt.Toolbox exists to avoid, in the other direction.
func offersCommands(defs []llm.Tool) bool {
	for _, d := range defs {
		if d.Name == tools.ExecCommandName {
			return true
		}
	}
	return false
}

// commandEnvironmentBlock states what a command this session runs can
// actually reach, beside the block that states where it may write.
//
// The netless profile pays for the block on its own: a contained session's
// package install fails on the name lookup, which reads exactly like a broken
// resolver, and a model that has not been told there is no network spends
// rounds on a proxy setting and a second registry before it gives up. Told
// plainly, it says what it needed and works with what is in the checkout.
// See docs/capabilities/containment.md#the-model-is-told-what-its-commands-run-under.
func commandEnvironmentBlock(e commandEnvironment) string {
	var b strings.Builder
	b.WriteString("# Command environment\n")
	switch {
	case e.Refused:
		b.WriteString("This session was told to run its commands contained and this machine has no mechanism to contain them, so every command is refused before it runs. " +
			"Work with the file tools, and say what you would have run rather than trying it a second way.")
		return b.String()
	case e.Mechanism == "":
		b.WriteString("Nothing contains the commands you run: they run on this machine as the user, with the user's filesystem and the user's network. " +
			"The working scope above is the only boundary, and it is enforced when the call is approved rather than by the machine.")
		if e.Disposable {
			// See docs/capabilities/headless.md#a-throwaway-machine-can-be-said-so.
			b.WriteString(" This machine is disposable: it exists for this run and is discarded after it, so a recursive delete or another command " +
				"the safety rules flag is put to this run's approval like any other command rather than refused for want of a person. " +
				"A force push is still refused, because a remote is not this machine. " +
				"The task's own files are still the work; destroy only what the task needs destroyed.")
		}
	default:
		fmt.Fprintf(&b, "Commands you run are contained by %s", e.Mechanism)
		if e.Profile != "" {
			fmt.Fprintf(&b, " under the %s profile", e.Profile)
		}
		b.WriteString(": a write lands inside the working scope above and is refused outside it")
		switch {
		case e.Network && e.AutoNet != "":
			b.WriteString(autoNetSentence(e.AutoNet == "always"))
		case e.Network && len(e.Hosts) > 0:
			// The same wall as the netless one with a door in it, and the
			// same waste if it is not stated: a refused host reads as a
			// proxy fault to a model that was not told there is a list.
			// See docs/capabilities/containment.md#a-contained-commands-network-can-be-a-list-of-hosts.
			fmt.Fprintf(&b, ", and the network reaches only %s: HTTP_PROXY and HTTPS_PROXY point at a proxy that carries a connection to those hosts and refuses every other with a 403. "+
				"A tool that ignores the proxy variables cannot connect at all — that is this session's host list and not a broken network or a bad resolver, so do not debug it as one. "+
				"Say which host you needed and carry on with what the list allows.", strings.Join(e.Hosts, ", "))
		case e.Network:
			b.WriteString(", and the network is open.")
		default:
			b.WriteString(", and there is no network at all. A download, a package install or an API call fails on the connection itself — that is this profile and not a broken proxy or a bad resolver, so do not debug it as one. Say what you needed and carry on with what is already here.")
		}
		// The same failure as the netless one, from the filesystem's side: a
		// refusal is not labelled, so it arrives as whatever the program that
		// met it calls an unreadable path.
		// See docs/capabilities/containment.md#a-denial-arrives-as-the-commands-own-error.
		b.WriteString(" A refused read or write comes back as the program's own error and never says sandbox — a missing file, an unreadable store, a cache it could not create. A command failing that way on a path outside the scope above is the containment and not a broken tool, so check the path before you debug the tool.")
	}
	switch {
	case e.Ceiling <= 0:
		// A session that bounds nothing says nothing: a ceiling stated as
		// absent is one more sentence for the model to reason about, and the
		// only surface with no ceiling is the one with a reader at the
		// keyboard who is the ceiling.
	case e.Backgrounds:
		fmt.Fprintf(&b, "\nA command still running after %s is moved to the background as a named process rather than killed, and the result says so; start anything meant to keep running — a server, a watcher — as a process from the outset.", ceilingWords(e.Ceiling))
	default:
		fmt.Fprintf(&b, "\nA command still running after %s is stopped, and the result says it was stopped rather than that it failed.", ceilingWords(e.Ceiling))
	}
	return b.String()
}

// ceilingWords spells a command ceiling the way a sentence needs it: the
// default prints as "10m0s", which is a duration literal and not an English
// one.
func ceilingWords(d time.Duration) string {
	d = d.Round(time.Second)
	if d%time.Minute == 0 {
		if m := int(d / time.Minute); m != 1 {
			return fmt.Sprintf("%d minutes", m)
		}
		return "1 minute"
	}
	return d.String()
}
