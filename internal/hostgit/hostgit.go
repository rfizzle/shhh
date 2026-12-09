// Package hostgit is how shhh runs git itself, on the host and uncontained:
// the tree reading between rounds, the workspace survey, the quality
// fingerprint, the changeset tracker, a writer's worktree, the backlog
// runner's commit and the git tool. Every one of those runs in a checkout a
// contained command may have written, and git reads programs out of a
// checkout — so every one of them takes its environment from here, and all
// but the tool, whose argv is a closed vocabulary of its own, its command too,
// rather than each keeping a copy of the hygiene and the next call site
// keeping none.
// See docs/capabilities/containment.md#the-hosts-own-git-runs-nothing-a-command-wrote.
package hostgit

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// IgnoreSubmodules is the flag every call that compares the working tree
// passes — status, diff, diff-files, diff-index. Without it git asks each
// submodule whether it is dirty by running `git status` inside it, which
// reads that submodule's own store: its config, and so its clean filters.
// A contained command can make a repository, stage it as a gitlink and write
// its store, and the mask over the superproject's store names none of that;
// the host's next status would run the filter it wrote, as the person. The
// flag and not the configuration key below, because a submodule's
// `submodule.<name>.ignore` in `.gitmodules` — a working-tree file — outranks
// the key and loses to the flag.
const IgnoreSubmodules = "--ignore-submodules=all"

// overrides is the configuration every host-side git call is given, through
// the environment rather than -c so the git tool's argv stays a closed
// vocabulary.
//
//   - core.fsmonitor names a program git execs on status, diff and blame, and
//     no flag turns it off.
//   - diff.ignoreSubmodules is IgnoreSubmodules for the verbs that take no
//     such flag: a commit whose index adds a `.gitmodules` asks the
//     submodule whether it is dirty otherwise. It costs a history reading
//     the lines that say a submodule's pointer moved.
//   - submodule.recurse would have a switch check a submodule out, running
//     that submodule's filters and hooks, when somebody's global
//     configuration turns it on.
var overrides = [][2]string{
	{"core.fsmonitor", ""},
	{"diff.ignoreSubmodules", "all"},
	{"submodule.recurse", "false"},
}

// Env is base with shhh's configuration overrides in place; a nil base is
// this process's environment. Whatever GIT_CONFIG_* base carried is dropped
// first: the variables are numbered, so appending to an inherited set would
// renumber it or be renumbered by it, and either way the override this exists
// for is the one that goes missing. GIT_CONFIG_PARAMETERS — what `git -c`
// hands its children — goes too, because git reads it after the numbered set
// and it would win. The session's switches (SessionEnv) go as well: an index
// read without its refresh reports a file whose stat moved as changed.
func Env(base []string) []string {
	if base == nil {
		base = os.Environ()
	}
	kept := withoutGitSwitches(base)
	kept = append(kept, "GIT_CONFIG_COUNT="+strconv.Itoa(len(overrides)))
	for i, o := range overrides {
		n := strconv.Itoa(i)
		kept = append(kept, "GIT_CONFIG_KEY_"+n+"="+o[0], "GIT_CONFIG_VALUE_"+n+"="+o[1])
	}
	return kept
}

// sessionOverrides is what every command the session runs is told, contained
// or not, through the same numbered variables: the configuration keys whose
// program a reading can do without and that git lets the environment turn
// off. The file watcher is a program git execs on a status, a diff and a
// blame, and a contained command cannot reach the daemon one names anyway, so
// it prints an error on every call; the signature verifier is one a log runs
// when the configuration asks it to show signatures. An external diff and a
// text converter are not here: they are keyed by driver name, and an empty
// value makes git run an empty program and fail, so the inspection list's
// rule answers those. diff.submodule is held to its short form because the
// diff form runs the submodule's own git, under the submodule's own store,
// which the line's flags never reach; a `--submodule=` on an approved line
// still outranks it. log.diffMerges is held to the separate form a bare -m
// shows, because the remerge form runs the merge driver the configuration
// names. The submodule keys overrides carries are not here: they would change
// what an approved commit or pull does.
// See docs/capabilities/containment.md#the-hosts-own-git-runs-nothing-a-command-wrote.
var sessionOverrides = [][2]string{
	{"core.fsmonitor", ""},
	{"log.showSignature", "false"},
	{"diff.submodule", "short"},
	{"log.diffMerges", "separate"},
}

// SessionPairs is the NAME=value pairs SessionEnv lays over an environment:
// sessionOverrides as numbered variables, no optional lock — the index a
// status would rewrite, and the hook that rewrite runs — and `cat` for the
// pager. A mechanism that rebuilds a command's environment from names of its
// own hands these on by value.
func SessionPairs() []string {
	pairs := make([]string, 0, 3+2*len(sessionOverrides))
	pairs = append(pairs, "GIT_CONFIG_COUNT="+strconv.Itoa(len(sessionOverrides)))
	for i, o := range sessionOverrides {
		n := strconv.Itoa(i)
		pairs = append(pairs, "GIT_CONFIG_KEY_"+n+"="+o[0], "GIT_CONFIG_VALUE_"+n+"="+o[1])
	}
	return append(pairs, "GIT_OPTIONAL_LOCKS=0", "GIT_PAGER=cat")
}

// SessionEnv is base with the git switches every command the session runs
// gets (SessionPairs) in place of whatever base carried under those names,
// for the reason Env drops an inherited set; a nil base is this process's
// environment. It changes an approved command only in what a reading can do
// without: `--show-signature` on a line still outranks it.
func SessionEnv(base []string) []string {
	if base == nil {
		base = os.Environ()
	}
	return append(withoutGitSwitches(base), SessionPairs()...)
}

// withoutGitSwitches is base without the variables Env and SessionEnv set:
// the numbered configuration, GIT_CONFIG_PARAMETERS, the optional-lock switch
// and the pager. Both drop all of them, so shhh's own git handed a session's
// environment keeps exactly its own overrides and still refreshes the index.
func withoutGitSwitches(base []string) []string {
	kept := make([]string, 0, len(base)+3+2*len(overrides))
	for _, pair := range base {
		if strings.HasPrefix(pair, "GIT_CONFIG_COUNT=") ||
			strings.HasPrefix(pair, "GIT_CONFIG_KEY_") ||
			strings.HasPrefix(pair, "GIT_CONFIG_VALUE_") ||
			strings.HasPrefix(pair, "GIT_CONFIG_PARAMETERS=") ||
			strings.HasPrefix(pair, "GIT_OPTIONAL_LOCKS=") ||
			strings.HasPrefix(pair, "GIT_PAGER=") {
			continue
		}
		kept = append(kept, pair)
	}
	return kept
}

// NamedPrograms is the keys of dir's checkout's own configuration — local and
// worktree scope, and whatever those include — that name a program a reading
// starts: a diff driver (diff.external, diff.<driver>.command,
// diff.<driver>.textconv), and a format that verifies a signature (a
// pretty.<name> or format.pretty whose value holds %G), which starts the
// verifier whatever the line says. A global or system key is the person's
// own and is not reported, and the command-scope rows are Env's. Outside a
// repository git lists no local scope, so the answer is none; a
// configuration git cannot read is an error, which a caller reads as one that
// names a program.
// See docs/capabilities/approvals-and-safety.md#the-inspection-list-is-read-only-invocations.
func NamedPrograms(ctx context.Context, dir string) ([]string, error) {
	out, err := Output(ctx, dir, "config", "--list", "-z", "--show-scope")
	if err != nil {
		return nil, err
	}
	// Each record is scope NUL key LF value NUL; a key with no value has no
	// LF, which reads the same here.
	fields := strings.Split(out, "\x00")
	var keys []string
	for i := 0; i+1 < len(fields); i += 2 {
		scope, record := fields[i], fields[i+1]
		if scope != "local" && scope != "worktree" {
			continue
		}
		key, value, _ := strings.Cut(record, "\n")
		if diffDriverKey(key) || FormatKey(key) && strings.Contains(value, "%G") {
			keys = append(keys, key)
		}
	}
	return keys, nil
}

// FormatKey reports whether a key, as git lists it, is one that names a
// commit format: a pretty.<name> alias or format.pretty. NamedPrograms
// reports one only where its value verifies a signature.
func FormatKey(key string) bool {
	return key == "format.pretty" || strings.HasPrefix(key, "pretty.")
}

// diffDriverKey reports whether a key, as git lists it (section and name
// lower-cased, a subsection as written), names a program a diff starts.
func diffDriverKey(key string) bool {
	if key == "diff.external" {
		return true
	}
	rest, ok := strings.CutPrefix(key, "diff.")
	if !ok {
		return false
	}
	i := strings.LastIndexByte(rest, '.')
	if i <= 0 {
		return false
	}
	name := rest[i+1:]
	return name == "textconv" || name == "command"
}

// verbFlags are the flags Command puts after a verb that takes them. Each
// shuts a program the configuration or the working tree can name: an external
// diff and a textconv driver on anything that prints a patch, a signature
// verifier on anything that prints a commit, and the submodule's own git for
// anything that compares the working tree (IgnoreSubmodules). They are put in
// by verb rather than left to each caller because the caller that forgets one
// is the one nobody reviews. diff-tree takes none: it compares two commits,
// starts no driver unless asked to, and has no working tree to ask a
// submodule about.
var verbFlags = map[string][]string{
	"status":     {IgnoreSubmodules},
	"diff":       {"--no-ext-diff", "--no-textconv", IgnoreSubmodules},
	"diff-files": {IgnoreSubmodules},
	"diff-index": {IgnoreSubmodules},
	"log":        {"--no-ext-diff", "--no-textconv", "--no-show-signature"},
	"show":       {"--no-ext-diff", "--no-textconv", "--no-show-signature"},
}

// Command is git run in dir with args, under Env, with --no-pager in front —
// a pager is a program the configuration names, and that is the one global
// flag that shuts it for every verb — and with verbFlags after the verb. An
// empty dir passes no -C, for a caller that sets the command's directory
// itself. The verb is the first argument that is not an option, a `-c`'s
// value skipped; a caller passing any other global option with a value of its
// own would have that value read as the verb, and none does.
func Command(ctx context.Context, dir string, args ...string) *exec.Cmd {
	argv := make([]string, 0, len(args)+6)
	argv = append(argv, "--no-pager")
	if dir != "" {
		argv = append(argv, "-C", dir)
	}
	verb := -1
	for i := 0; i < len(args); i++ {
		if args[i] == "-c" {
			i++
			continue
		}
		if !strings.HasPrefix(args[i], "-") {
			verb = i
			break
		}
	}
	if verb < 0 {
		argv = append(argv, args...)
	} else {
		argv = append(argv, args[:verb+1]...)
		argv = append(argv, verbFlags[args[verb]]...)
		argv = append(argv, args[verb+1:]...)
	}
	cmd := exec.CommandContext(ctx, "git", argv...)
	cmd.Env = Env(nil)
	return cmd
}

// Output is Command run for its standard output alone, untrimmed: a patch
// read with the error stream folded into it is a patch that will not apply,
// and porcelain read by column loses its first column to a trim. A failure
// answers no output and an *Error naming the arguments and what git wrote to
// its error stream, which os/exec keeps on the exit error since nothing else
// asked for it; a git that never started has no stream to quote.
func Output(ctx context.Context, dir string, args ...string) (string, error) {
	return OutputWith(ctx, dir, Options{}, args...)
}

// Options are what a call hands git beyond its arguments.
type Options struct {
	// Env is variables laid over this process's environment, under Env's
	// overrides like the rest of it: a scratch index named by
	// GIT_INDEX_FILE, so a tree can be built without touching the index a
	// checkout's owner may have staged into.
	Env []string
	// Stdin is text for git's standard input, where it is not empty: a
	// patch to apply, a blob to hash, an index to update.
	Stdin string
}

// OutputWith is Output with opts applied.
func OutputWith(ctx context.Context, dir string, opts Options, args ...string) (string, error) {
	cmd := Command(ctx, dir, args...)
	if len(opts.Env) > 0 {
		cmd.Env = Env(append(os.Environ(), opts.Env...))
	}
	if opts.Stdin != "" {
		cmd.Stdin = strings.NewReader(opts.Stdin)
	}
	out, err := cmd.Output()
	if err != nil {
		var stderr []byte
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			stderr = exit.Stderr
		}
		return "", &Error{Args: args, Stderr: strings.TrimSpace(string(stderr))}
	}
	return string(out), nil
}

// Error is a git call that failed: the arguments it was given and what it
// wrote to its error stream, trimmed. A caller whose reader is shown git's own
// words, and not which command said them, takes Stderr.
type Error struct {
	Args   []string
	Stderr string
}

func (e *Error) Error() string {
	return "git " + strings.Join(e.Args, " ") + ": " + e.Stderr
}

// CheckIgnore is which of these paths the checkout at dir's ignore rules
// cover, from one check-ignore call for the whole list: it answers a list,
// and asking per path would pay a process for each. The paths are as the
// caller holds them and come back the same way.
//
// The index is consulted, which is the behaviour to want and is stated here
// once for every caller: a tracked file that also matches a pattern is not
// ignored, because git is keeping it. Exit status 1 is check-ignore saying
// none of them, so it is an answer (an empty set) and not a failure; any
// other failure is returned and the caller reads it as "nothing ignored".
func CheckIgnore(ctx context.Context, dir string, paths []string) (map[string]bool, error) {
	set := map[string]bool{}
	if len(paths) == 0 {
		return set, nil
	}
	cmd := Command(ctx, dir, "check-ignore", "-z", "--stdin")
	cmd.Stdin = strings.NewReader(strings.Join(paths, "\x00") + "\x00")
	out, err := cmd.Output()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == 1 {
		return set, nil
	}
	if err != nil {
		return nil, err
	}
	for _, p := range strings.Split(strings.TrimRight(string(out), "\x00"), "\x00") {
		if p != "" {
			set[p] = true
		}
	}
	return set, nil
}
