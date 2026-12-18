// Package sandbox wraps agent-executed shell commands in OS-level process
// containment: bubblewrap on Linux, Seatbelt on macOS. A fixed deny
// mask hides credential and shhh state directories from contained commands,
// writes are limited to the workspace and scratch/cache paths, and any
// configuration the mechanism cannot express honestly is refused ("wrap
// unsupported") instead of silently weakened.
package sandbox

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/hostgit"
	"github.com/rfizzle/shhh/internal/sandbox/hostnet"
	"github.com/rfizzle/shhh/internal/scope/mask"
	"github.com/rfizzle/shhh/internal/shell"
	"github.com/rfizzle/shhh/internal/storage/datadir"
)

// Profile selects how much the contained command may reach. There are exactly
// two profiles: both limit writes to the workspace/scratch/cache set, and
// they differ only in network access.
type Profile string

const (
	// ProfileWorkspace preserves network access (the default).
	ProfileWorkspace Profile = "workspace"
	// ProfileWorkspaceNetless additionally removes network access.
	ProfileWorkspaceNetless Profile = "workspace-netless"
)

// ParseProfile maps a config value to its Profile; empty means the default
// workspace profile.
func ParseProfile(s string) (Profile, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", string(ProfileWorkspace):
		return ProfileWorkspace, nil
	case string(ProfileWorkspaceNetless):
		return ProfileWorkspaceNetless, nil
	}
	return ProfileWorkspace, fmt.Errorf("unknown sandbox profile %q (valid: workspace, workspace-netless)", s)
}

// Policy is the containment configuration for one session: the workspace
// root, the profile, and the config-provided extensions. The built-in deny
// mask is not part of the policy on purpose — it cannot be disabled.
type Policy struct {
	Workspace  string
	Profile    Profile
	DenyExtra  []string
	WriteExtra []string
	// Cwd is the directory the contained command starts in; empty means the
	// current process directory (sub-agents run in their own worktree,
	// sub-agents).
	Cwd string
	// ReadOnlyWorkspace withholds the workspace write grant, for callers that
	// must run commands read-only (the quality gate). Scratch and
	// toolchain-cache paths stay writable so builds and test runners keep
	// working.
	ReadOnlyWorkspace bool
	// PrivateGoCache puts Go's build cache in the session's own scratch
	// directory under the state dir — one directory for every contained
	// command of the session that asks for it, so the quality gate's checks
	// and every writer's builds compile the standard library once between
	// them rather than once each. Quality gates use it so a read-only
	// workspace never needs a writable host build cache merely to compile
	// tests.
	// See docs/capabilities/subagents.md#what-they-share.
	PrivateGoCache bool
	// Env is the NAME=value set the contained command's environment is
	// drawn from before the allowlist narrows it — the session's own, which
	// carries the values the vault added and this package has no way to
	// learn. Empty draws from this process's environment.
	Env []string
	// SecretNames are the variables the person declared as this session's
	// secrets. They join the allowlist because declaring one is asking for
	// it to reach the command; nothing about the shape of a name is
	// consulted, only what the vault was told.
	SecretNames []string
	// AllowHosts narrows the workspace profile's network to these hosts,
	// matched exactly; empty is the profile's own answer, and the netless
	// profile does not read it. A mechanism that cannot hold a list runs
	// the profile's switch instead (HoldsHosts).
	// See docs/capabilities/containment.md#a-contained-commands-network-can-be-a-list-of-hosts.
	AllowHosts []string
	// Net is the session's auto-mode network, set only where the person left
	// sandbox.profile unset: while it says auto, the workspace profile's
	// network is AllowHosts and the session's grants through the proxy, even
	// where both are empty. Nil, or not auto, is the profile's own answer.
	// See docs/capabilities/containment.md#auto-modes-commands-reach-only-the-hosts-you-allowed.
	Net *hostnet.Net
	// NetToken is the token (Net.Begin) this command's refusals are filed
	// under; empty files none.
	NetToken string
}

// WithEnv returns the policy widened by pairs the caller is handing this one
// command directly — the `env` argument of a process start. The mechanism
// rebuilds the environment from the policy and clears whatever the spawn set
// beside it, so a pair that is not in the policy never reaches the command:
// a server told PORT=3001 comes up on 3000 and the model debugs a server
// that is running fine.
//
// It widens by name and nothing else. Each pair's name joins the allowlist
// the way a declared secret's does — there is no shape a name can have that
// gets it in — and a name the person already declared as a session secret is
// dropped rather than applied, so the session's value still wins. That is
// the precedence the uncontained spawn has, where the session's pairs are
// appended after the caller's, and the two paths agreeing is the whole
// reason this is one function rather than a rule each of them remembers.
func (p Policy) WithEnv(pairs []string) Policy {
	if len(pairs) == 0 {
		return p
	}
	declared := make(map[string]bool, len(p.SecretNames))
	for _, name := range p.SecretNames {
		declared[name] = true
	}
	// An empty Env means "this process's own", and appending to it would
	// quietly turn that into "these pairs and nothing else" — a
	// contained command with no PATH, which fails as "not found" rather than
	// as anything about the environment. Materialise it first.
	base := p.Env
	if base == nil {
		base = os.Environ()
	}
	// Fresh slices: a policy is handed out by value but its slices are
	// shared, and appending in place would let one start's extras survive
	// into the next command's environment.
	env := make([]string, 0, len(base)+len(pairs))
	env = append(env, base...)
	names := make([]string, 0, len(p.SecretNames)+len(pairs))
	names = append(names, p.SecretNames...)
	for _, pair := range pairs {
		name, _, ok := strings.Cut(pair, "=")
		if !ok || declared[name] {
			continue
		}
		// After p.Env, whose last pairs are the session's own: containedEnv
		// keeps the later of two pairs with one name, so an extra outranks
		// the inherited variable it shares a name with.
		env = append(env, pair)
		names = append(names, name)
	}
	p.Env, p.SecretNames = env, names
	return p
}

// Availability reports whether a containment mechanism can wrap commands on
// this host. Detail is honest either way: the mechanism's note when OK, or
// exactly why containment is unavailable when not.
type Availability struct {
	Mechanism string // "bwrap", "sandbox-exec", or "" when the platform has none
	OK        bool
	Detail    string
}

// InterruptEndsWrapper says the mechanism's wrapper stays a process of its own
// in the program's group: bubblewrap does, and dies with an interrupt sent to
// the group, taking the program with it (--die-with-parent). Seatbelt's
// sandbox-exec and env each exec the next program in place (seatbelt.go,
// seatbeltPrefix), so the recorded process is the program itself.
func (a Availability) InterruptEndsWrapper() bool { return a.Mechanism == "bwrap" }

// Detect probes for a containment mechanism: bubblewrap with unprivileged
// user namespaces on Linux, Seatbelt (sandbox-exec) on macOS. Anything else
// reports honestly unavailable.
func Detect() Availability {
	switch runtime.GOOS {
	case "linux":
		return detectBwrap()
	case "darwin":
		return detectSeatbelt()
	}
	return Availability{Detail: fmt.Sprintf("no containment mechanism for %s", runtime.GOOS)}
}

// Wrap builds the full argv that runs command contained under the detected
// mechanism. The command text rides as one argv element after `sh -c` — it is
// never parsed or re-quoted. A policy the mechanism cannot express is refused
// with a "wrap unsupported" error rather than weakened.
func Wrap(avail Availability, p Policy, command string) ([]string, error) {
	if !avail.OK {
		return nil, fmt.Errorf("wrap unsupported: %s", avail.Detail)
	}
	s, err := resolvePolicyFor(p, avail.Mechanism, true)
	if err != nil {
		return nil, err
	}
	if err := s.attachProxy(avail.Mechanism); err != nil {
		return nil, err
	}
	switch avail.Mechanism {
	case "bwrap":
		return bwrapArgv(s, command), nil
	case "sandbox-exec":
		return seatbeltArgv(s, command), nil
	}
	return nil, fmt.Errorf("wrap unsupported: unknown mechanism %q", avail.Mechanism)
}

// WrapArgv is Wrap for callers that already hold a resolved argv (the quality
// gate's trusted checks): the argv runs directly under containment
// with no shell in between, so its elements are never parsed or re-quoted.
func WrapArgv(avail Availability, p Policy, argv []string) ([]string, error) {
	if len(argv) == 0 {
		return nil, fmt.Errorf("wrap unsupported: empty argv")
	}
	if !avail.OK {
		return nil, fmt.Errorf("wrap unsupported: %s", avail.Detail)
	}
	s, err := resolvePolicyFor(p, avail.Mechanism, true)
	if err != nil {
		return nil, err
	}
	if err := s.attachProxy(avail.Mechanism); err != nil {
		return nil, err
	}
	switch avail.Mechanism {
	case "bwrap":
		return append(bwrapPrefix(s), argv...), nil
	case "sandbox-exec":
		return append(seatbeltPrefix(s), s.argvWithAppleGit(argv)...), nil
	}
	return nil, fmt.Errorf("wrap unsupported: unknown mechanism %q", avail.Mechanism)
}

// spec is a Policy resolved against the real filesystem: symlinks followed,
// missing paths dropped, conflicts refused.
type spec struct {
	workspace string
	cwd       string
	shell     string
	write     []string // writable grants, in mount order
	denyDirs  []string // existing directories to mask (read as empty)
	denyFiles []string // existing regular files to mask (read as empty)
	env       []string // the whole environment the command gets, allowlisted
	// sockets are the unix sockets masked rather than left reachable: the ssh
	// agent's, and every socket shhh itself listens on. Resolved, and only
	// ones something is listening on.
	sockets []string
	// socketDirs are the directories no connection to a socket inside may be
	// made from the command, whether or not this process listens there: a
	// sibling session's socket is one this process cannot name. Held only by
	// Seatbelt, which reads a directory mask as reads and writes alone.
	socketDirs []string
	// appleGit is the developer-toolchain git resolved before Seatbelt
	// starts. /usr/bin/git is an xcrun shim whose private cache sits outside
	// the contained process's temporary directory.
	appleGit string
	// tmpHidden are the host's shared temporary directories, made private to
	// the session; empty when no mechanism is named, because nothing is
	// hiding anything then either.
	tmpHidden []string
	// tmpdir is the scratch directory TMPDIR points at, spelled the way the
	// contained command will see it.
	tmpdir string
	// tmpVisible are the paths inside a hidden temporary directory that have
	// to stay readable anyway: a workspace or a working directory that is not
	// also a write grant. A grant needs no entry here — it is rebound over the
	// privatised tmpdir on its own.
	tmpVisible []string
	// gitReadOnly are the paths in the workspace's repository that git
	// reads a program from, read-only to a contained command; gitPinned are
	// the directories above them that may not be renamed, so none can be
	// moved aside, written into and moved back; gitUnheld are the ones this
	// mechanism cannot hold, named by the report rather than claimed.
	// See docs/capabilities/containment.md#the-repositorys-own-programs-are-read-only.
	gitReadOnly    []string
	gitPinned      []string
	gitUnheld      []string
	privateGoCache bool
	// goCacheHost is the session's build cache as the host names it, bound
	// over the private tmpfs's go-build directory under bubblewrap, where
	// the tmpfs is new for every command; empty where the tmpdir already is
	// the session's own directory, or where that directory could not be
	// made, which leaves the command a cache of its own.
	goCacheHost string
	network     bool
	// hosts are the only hosts the command may reach, through the proxy;
	// empty is the network switch alone. network is false whenever they
	// are set, because the proxy is then the command's whole network.
	hosts []string
	// listed is a command whose whole network is the proxy, which hosts may
	// be empty for: auto mode's default with nothing allowed yet. net and
	// token are what that proxy reads grants from and files refusals under.
	listed bool
	net    *hostnet.Net
	token  string
	// proxy is where the running proxy listens — a loopback address under
	// Seatbelt, a socket file under bubblewrap — and bridgeExe the program
	// bubblewrap binds in to carry a port to that socket. Both are filled
	// when a command is wrapped, never when a policy is only reported.
	proxy     string
	bridgeExe string
}

// DenyPaths is the deny mask that cannot be disabled, for the callers that
// have to know what it covers before they offer to widen anything: the
// working scope refuses to hold a directory behind this mask, because
// a grant it cannot honour is a promise the sandbox would break.
func DenyPaths() []string { return fixedDenyPaths() }

// fixedDenyPaths is the deny mask that cannot be disabled: stores whose
// contents no session has honest business reading or writing.
//
// What is here rather than in CredentialPaths is decided by whether a
// session could ever have honest business writing to it. Nothing legitimate
// writes to the user's keyring, their GPG home, their password store, or the
// file curl and git read plaintext passwords out of, so those need no way
// back and get none: the working scope refuses to hold them at all.
//
// The list itself is internal/scope/mask's Fixed, so the in-process readers
// refuse the same paths without importing this package.
func fixedDenyPaths() []string { return mask.Fixed() }

// ShhhPaths are shhh's own configuration and state directories. They begin
// masked, but are grantable as sensitive working-scope directories when the
// checkout itself is the work under review.
func ShhhPaths() []string {
	var out []string
	for _, p := range config.Paths() {
		out = append(out, filepath.Dir(p))
	}
	if dir, err := datadir.Dir(); err == nil {
		out = append(out, dir)
	}
	return out
}

// CredentialPaths are the credential stores a contained command may read
// only while the session's working scope holds them. They are another tool's
// keys — a kubeconfig, a registry login, a cloud SDK's cached token — and
// unlike the fixed mask's entries a working session sometimes has honest
// business with one: `kubectl get pods` is a command a person asks for.
//
// So they are read the way they are written. The grant is the whole
// mechanism: masked by default, unmasked for the session by the same person
// answering the same card that makes the directory writable, and never by a
// permissive mode or the classifier — the working scope classifies each of
// these sensitive for exactly that reason. There is no setting that
// subtracts one from the mask, because a mask with a subtraction in it is a
// mask that gets configured away.
// See docs/capabilities/containment.md#the-deny-mask-is-not-configurable.
func CredentialPaths() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return []string{
		filepath.Join(home, ".kube"),
		filepath.Join(home, ".docker"),
		filepath.Join(home, ".azure"),
		filepath.Join(home, ".config", "gcloud"),
		filepath.Join(home, ".gem"),
	}
}

// ungrantedCredentialPaths are the CredentialPaths this policy's grants do
// not cover, which is what the mask has to hide. A grant counts when it is
// the store itself or something inside it: a grant of ~/.docker/buildx says
// nothing about the registry login beside it, but masking the parent of a
// writable path is a configuration resolvePolicy refuses outright, so the
// narrower grant unmasks the store rather than failing every command in the
// session.
//
// The workspace counts as a grant for the same reason it is writable: a
// project that lives under one of these directories is still the directory
// the work is in, and a masked workspace is a session where every command
// reads an empty tree.
func ungrantedCredentialPaths(write []string, workspace string) []string {
	return ungrantedPaths(CredentialPaths(), write, workspace)
}

// ungrantedShhhPaths keeps shhh's own configuration and state out of a
// contained command by default. They use the same grant shape as another
// tool's credentials because developing shhh is the honest reason to reach
// them, but scope still marks that decision sensitive.
func ungrantedShhhPaths(write []string, workspace string) []string {
	return ungrantedPaths(ShhhPaths(), write, workspace)
}

func ungrantedPaths(paths, write []string, workspace string) []string {
	var out []string
	for _, c := range paths {
		rp, err := resolvePath(c)
		if err != nil {
			continue // nothing exists there, nothing to mask
		}
		granted := workspace != "" && within(workspace, rp)
		for _, w := range write {
			granted = granted || within(w, rp)
		}
		if !granted {
			out = append(out, rp)
		}
	}
	return out
}

// defaultWritePaths are the writable grants beyond the workspace: the
// toolchain caches, so builds and package managers keep working.
//
// The host's temporary directory used to be the first entry here and is not
// one any more: it is the session's own now (hostTempDirs), and a grant of it
// would be the two-way channel the privatised tmpdir exists to close. Scratch
// space is still writable — TMPDIR points at somewhere the command may write —
// it is just not somewhere anything else on the machine can read.
func defaultWritePaths() []string {
	var out []string
	if cache, err := os.UserCacheDir(); err == nil {
		out = append(out, cache)
	}
	if mod := os.Getenv("GOMODCACHE"); mod != "" {
		out = append(out, mod)
	} else if gp := os.Getenv("GOPATH"); gp != "" {
		out = append(out, filepath.Join(gp, "pkg", "mod"))
	} else if home, err := os.UserHomeDir(); err == nil {
		out = append(out, filepath.Join(home, "go", "pkg", "mod"))
	}
	return out
}

// ToolchainDir is shhh's own directory for the tools a checkout's
// declaration installs on this machine, and its bin is where the binaries
// land. It is under the user cache directory, which is the first of the
// grants above, so a contained install can write it and a contained command
// can run what it wrote — and nothing else a person keeps is touched, which
// ~/go/bin or a global npm prefix would be: a directory on the person's own
// PATH, where what a checkout declared would shadow what they installed.
// See docs/capabilities/containment.md#a-checkout-declares-the-toolchain-its-work-needs.
func ToolchainDir() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cache, "shhh", "toolchain"), nil
}

// hostTempDirs are the shared temporary directories on this host: /tmp, and
// whatever TMPDIR names when that is somewhere else. They are the one part of
// the filesystem every process on the machine can both read and write, which
// makes a bind of one a channel through the containment wall in both
// directions: a contained command reads what an uncontained one left there,
// and leaves what an uncontained one will read.
//
// /tmp is first because it is the one the command sees under the mechanism
// that can give it a filesystem of its own, and it is where TMPDIR then
// points. A path that is not there is not returned: the mechanisms mask what
// exists, and there is nothing to hide at a path nothing is using.
// See docs/capabilities/containment.md#the-temporary-directory-is-the-sessions-own.
func hostTempDirs() []string {
	var out []string
	for _, p := range hostTempCandidates() {
		rp, err := resolvePath(p)
		if err != nil {
			continue
		}
		// A TMPDIR under /tmp is already hidden by /tmp, and naming it twice
		// would be a second mount of a directory that is not there any more.
		if slices.ContainsFunc(out, func(h string) bool { return within(rp, h) }) {
			continue
		}
		out = append(out, rp)
	}
	return out
}

// hostTempCandidates are the paths hostTempDirs resolves. It is a variable so
// a test can name directories of its own: under an outer Seatbelt profile —
// the quality gate's — the host's /private/tmp cannot even be lstat'd, so a
// test that resolved the literal /tmp would be testing the runner it is in.
var hostTempCandidates = func() []string { return []string{"/tmp", os.TempDir()} }

// sessionTmpDir is the scratch directory TMPDIR points at where the mechanism
// cannot give the command a filesystem of its own — Seatbelt, which says what
// a process may reach and cannot rearrange what is there. It is one directory
// per shhh process under the state dir, which the deny mask already hides
// from every contained command: the session's own scratch is reachable
// because the profile names it after the mask and SBPL gives the later rule
// precedence, and another session's is not reachable at all.
//
// A process that is gone takes its directory with it. Nothing else ever
// deletes one — the wrap is built per command and there is no seam that runs
// when a session ends — so the sweep is here, where the next session is
// already reading the directory it is about to write in.
//
// A new process can be given the number of one that has gone before any sweep
// reached it, and would find that one's files in what the readers may read.
// The first time this process makes its directory it removes what is there.
//
// A contained shhh process can itself start a contained command. Its inherited
// TMPDIR is already a private directory below this base, but the outer profile
// grants it only that directory, not permission to create a sibling for the
// nested process. Reusing the inherited directory keeps the same isolation;
// making another one would fail before the nested command starts.
func sessionTmpDir() (string, error) {
	state, err := datadir.Dir()
	if err != nil {
		return "", err
	}
	base := filepath.Join(state, "tmp")
	if inherited, err := resolvePath(os.TempDir()); err == nil {
		if resolvedBase, err := resolvePath(base); err == nil && within(inherited, resolvedBase) {
			return inherited, nil
		}
	}
	if err := os.MkdirAll(base, 0o700); err != nil {
		return "", err
	}
	sweepSessionTmpDirs(base)
	mine := filepath.Join(base, strconv.Itoa(os.Getpid()))
	scratchMu.Lock()
	defer scratchMu.Unlock()
	if !scratchMade {
		// The first time this process makes its directory, what is there is
		// not this process's: it is a gone process's that had the same number
		// and was not swept (the sweep leaves the live pid's alone). The
		// readers read this directory, so it starts empty.
		if err := os.RemoveAll(mine); err != nil {
			return "", err
		}
	}
	if err := os.MkdirAll(mine, 0o700); err != nil {
		return "", err
	}
	// A contained command can remove its own scratch and put a link of the
	// same name there; MkdirAll takes a link to a directory for the
	// directory, and the link's target would become the scratch. Anything
	// but a real directory is refused.
	if fi, err := os.Lstat(mine); err != nil {
		return "", err
	} else if !fi.IsDir() {
		return "", fmt.Errorf("%s is not the directory this process made", mine)
	}
	// The value returned is what is checked, not only the stat above: the
	// name can be swapped between the two, and resolving follows a link. The
	// directory must resolve to this process's own name below the resolved
	// base.
	got, err := resolveScratch(mine)
	if err != nil {
		return "", err
	}
	resolvedBase, err := resolvePath(base)
	if err != nil {
		return "", err
	}
	if want := filepath.Join(resolvedBase, strconv.Itoa(os.Getpid())); got != want {
		return "", fmt.Errorf("%s resolves to %s, not the directory this process made", mine, got)
	}
	scratchMade = true
	return got, nil
}

// resolveScratch resolves the scratch directory's path. It is a variable so a
// test can stand a different answer in for the swap between the check and the
// resolve, which cannot be arranged without a race.
var resolveScratch = resolvePath

var (
	scratchMu   sync.Mutex
	scratchMade bool
)

// sweepSessionTmpDirs removes the scratch directories of sessions that have
// ended. A name that is not a pid is left alone: this directory is shhh's
// own, and a sweep that deleted what it did not recognise would be one bug
// away from deleting somebody's files.
func sweepSessionTmpDirs(base string) {
	entries, err := os.ReadDir(base)
	if err != nil {
		return
	}
	self := os.Getpid()
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == self || processAlive(pid) {
			continue
		}
		_ = os.RemoveAll(filepath.Join(base, e.Name()))
	}
}

// processAlive reports whether pid is still running. Signal 0 is the ask
// without the signal; a process owned by somebody else answers EPERM, which
// is an answer that it is there.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = p.Signal(syscall.Signal(0))
	return err == nil || errors.Is(err, syscall.EPERM)
}

// envAllowlist is every variable name a contained command keeps. The
// environment is an allowlist rather than a mask because it is the one part
// of a command's world that names things nobody enumerated: a mask has to
// know what to drop, and what leaked before this existed was a variable
// shhh had never heard of. SSH_AUTH_SOCK is the reason it is worth the
// inconvenience — a contained command that inherits it is holding a signing
// oracle, and no file mask can take that back.
//
// What is on it is what a build needs to be a build: where to find programs,
// whose home this is, what language to speak, and the caches that are
// already writable grants. Anything else a command needs, the person adds
// as a session secret, which is the same act of naming it.
// See docs/capabilities/containment.md#a-contained-command-carries-almost-no-environment.
var envAllowlist = []string{
	"PATH", "HOME", "LANG", "TERM",
	"TMPDIR", "XDG_CACHE_HOME",
	"GOPATH", "GOCACHE", "GOMODCACHE",
	"GOLANGCI_LINT_CACHE",
}

// containedEnv applies the allowlist to env, keeping the pairs in the order
// they arrived so a later NAME=value still wins over an earlier one — which
// is what the session's own pairs rely on, appended as they are after the
// inherited environment.
func containedEnv(env, secrets []string) []string {
	if env == nil {
		env = os.Environ()
	}
	allow := make(map[string]bool, len(envAllowlist)+len(secrets))
	for _, name := range envAllowlist {
		allow[name] = true
	}
	for _, name := range secrets {
		allow[name] = true
	}
	at := make(map[string]int, len(allow))
	var out []string
	for _, pair := range env {
		name, _, ok := strings.Cut(pair, "=")
		if !ok || !allow[name] {
			continue
		}
		if i, dup := at[name]; dup {
			out[i] = pair
			continue
		}
		at[name] = len(out)
		out = append(out, pair)
	}
	return out
}

var (
	socketsMu sync.Mutex
	// sockets holds one entry per registration, so a path two holders
	// registered stays masked until both have let go.
	sockets []maskedSocket
	// socketSeq numbers the registrations, so a release removes its own entry
	// and never another's.
	socketSeq int
)

type maskedSocket struct {
	id   int
	path string
}

// MaskSocket records a unix socket shhh itself is listening on, so a command
// it contains cannot connect to it, and returns the call that forgets it. The
// listener registers where it starts listening and releases on the way out;
// a process that listens on two sockets has both masked, and releasing one
// leaves the other.
//
// A client of such a socket is trusted with the session by what it can
// reach, and a contained command is the one thing that must not be able to
// reach it. Seatbelt's directory mask stops reads and writes and not a
// connect, so a socket is named here, and the directory shhh keeps its own
// sockets in is refused for connections as a whole besides (InboxDir)
// (docs/capabilities/containment.md#a-contained-command-carries-almost-no-environment).
func MaskSocket(path string) (release func()) {
	socketsMu.Lock()
	defer socketsMu.Unlock()
	socketSeq++
	id := socketSeq
	sockets = append(sockets, maskedSocket{id: id, path: path})
	return func() {
		socketsMu.Lock()
		defer socketsMu.Unlock()
		sockets = slices.DeleteFunc(sockets, func(m maskedSocket) bool { return m.id == id })
	}
}

// InboxDir is where a terminal session's inbox socket lives, one file per
// process. It is the one directory shhh keeps sockets in that it names itself;
// a served session's socket is wherever its person put it, which the
// per-socket registry covers.
func InboxDir() (string, error) {
	dir, err := datadir.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "inbox"), nil
}

// inboxDirToMask is the resolved directory other sessions' inbox sockets live
// in, which a contained command may neither reach nor connect into, whatever
// the grants or the workspace say about the data directory above it: a person
// who answered for that directory did not answer for another session's door.
// It is made first where a mechanism is about to wrap a command, because a
// mask needs somewhere to land and a sibling can create the directory after
// this command has started. The session's own listener is outside containment
// and is not affected. A report, which wraps nothing, makes nothing and names
// it only where it exists ("" otherwise). A wrap that cannot make it fails
// rather than run with the directory open.
// See docs/capabilities/containment.md#a-contained-command-carries-almost-no-environment.
func inboxDirToMask(wrapping bool) (string, error) {
	dir, err := InboxDir()
	if err != nil {
		if wrapping {
			return "", fmt.Errorf("cannot name the directory other sessions' sockets live in: %w", err)
		}
		return "", nil
	}
	if wrapping {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", fmt.Errorf("cannot make %s, which a contained command must not reach: %w", dir, err)
		}
	}
	resolved, err := resolvePath(dir)
	if err != nil {
		return "", nil
	}
	return resolved, nil
}

// MaskedSockets is the registered sockets that resolve, which drops one nothing
// listens on for the reason agentSocketPath does.
func MaskedSockets() []string {
	socketsMu.Lock()
	paths := make([]string, 0, len(sockets))
	for _, m := range sockets {
		paths = append(paths, m.path)
	}
	socketsMu.Unlock()
	var out []string
	for _, p := range paths {
		if resolved, err := resolvePath(p); err == nil && !slices.Contains(out, resolved) {
			out = append(out, resolved)
		}
	}
	return out
}

// socketsToMask is the agent's socket and then every registered one, each once.
func socketsToMask() []string {
	var out []string
	if agent := agentSocketPath(); agent != "" {
		out = append(out, agent)
	}
	for _, p := range MaskedSockets() {
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// agentSocketPath is where this host's ssh agent listens, or "" when it has
// none. Dropping the variable is most of the answer, but the path is a
// convention as much as an address, so the socket itself is masked too.
//
// A path nothing is listening on answers "" as well, for the same reason the
// deny mask only masks what exists: a mount needs somewhere to land, and the
// mechanisms fail the whole wrap rather than skip a mask they cannot make —
// so an address left over from a dead agent would stop every command in the
// session instead of hiding a socket that is not there.
func agentSocketPath() string {
	path := os.Getenv("SSH_AUTH_SOCK")
	if path == "" {
		return ""
	}
	// Resolved like every other path here: a link that pointed the mask
	// somewhere the mechanism spells differently would be a mask that misses,
	// and resolving is also how a path that is not there answers nothing.
	resolved, err := resolvePath(path)
	if err != nil {
		return ""
	}
	return resolved
}

// resolvePolicy turns a Policy into a mountable spec. Every path has its
// symlinks resolved before grant/mask decisions so a link cannot smuggle a
// masked path into a grant; a configuration that cannot be masked faithfully
// is refused.
//
// The mechanism is a parameter because one part of the answer is not the same
// on both: where the session's temporary directory is. Bubblewrap can give
// the command a filesystem of its own at /tmp and Seatbelt cannot, so the two
// hand TMPDIR different paths, and TMPDIR is in the environment the spec
// already carries. An empty mechanism resolves the paths and privatises
// nothing — that is `shhh doctor` on a host where nothing wraps a command,
// and a report that named a private tmpdir there would be describing a
// containment that is not happening.
func resolvePolicy(p Policy, mechanism string) (spec, error) {
	return resolvePolicyFor(p, mechanism, false)
}

// resolvePolicyFor is resolvePolicy for a caller that is about to wrap a
// command (wrapping), which makes what a mask has to land on, or for one that
// only reports, which leaves the data directory as it found it.
func resolvePolicyFor(p Policy, mechanism string, wrapping bool) (spec, error) {
	s := spec{shell: shellPath(), env: containedEnv(p.Env, p.SecretNames), sockets: socketsToMask(), privateGoCache: p.PrivateGoCache}
	inbox, err := inboxDirToMask(wrapping)
	if err != nil {
		return spec{}, fmt.Errorf("wrap unsupported: %w", err)
	}
	if mechanism == "sandbox-exec" && inbox != "" {
		s.socketDirs = []string{inbox}
	}
	// Past the allowlist, and here rather than in a later mutator, so the
	// report `shhh doctor` prints is what a command is told: a contained git
	// is handed the switches every command the session runs gets, and so no
	// longer reports a file watcher it cannot reach.
	// See docs/capabilities/containment.md#a-contained-command-carries-almost-no-environment.
	s.env = hostgit.SessionEnv(s.env)

	switch p.Profile {
	case "", ProfileWorkspace:
		s.network = true
		hosts, err := ParseHosts(p.AllowHosts)
		if err != nil {
			return spec{}, fmt.Errorf("wrap unsupported: sandbox.allow_hosts: %w", err)
		}
		// A list is held only where the mechanism can hold one; elsewhere
		// the profile's switch is what runs, and NetworkWords says so.
		if len(hosts) > 0 && HoldsHosts(mechanism) {
			s.hosts, s.network, s.listed = hosts, false, true
		}
		// Auto mode's default: the list even where it is empty, because the
		// session's grants are read from it at each request.
		if p.Net.Auto() && HoldsHosts(mechanism) {
			s.hosts, s.network, s.listed = hosts, false, true
			s.net, s.token = p.Net, p.NetToken
		}
	case ProfileWorkspaceNetless:
		s.network = false
	default:
		return spec{}, fmt.Errorf("wrap unsupported: unknown profile %q (valid: workspace, workspace-netless)", p.Profile)
	}

	if p.Workspace == "" {
		return spec{}, fmt.Errorf("wrap unsupported: no workspace path")
	}
	ws, err := resolvePath(p.Workspace)
	if err != nil {
		return spec{}, fmt.Errorf("wrap unsupported: cannot resolve workspace %s: %w", p.Workspace, err)
	}
	s.workspace = ws
	if p.Cwd != "" {
		cwd, err := resolvePath(p.Cwd)
		if err != nil {
			return spec{}, fmt.Errorf("wrap unsupported: cannot resolve cwd %s: %w", p.Cwd, err)
		}
		s.cwd = cwd
	} else if cwd, err := os.Getwd(); err == nil {
		s.cwd = cwd
	}

	seen := map[string]bool{}
	addWrite := func(path string) {
		rp, err := resolvePath(path)
		if err != nil {
			return // a missing grant is just no grant, not a weakening
		}
		if !seen[rp] {
			seen[rp] = true
			s.write = append(s.write, rp)
		}
	}
	if !p.ReadOnlyWorkspace {
		addWrite(ws)
	}
	for _, w := range defaultWritePaths() {
		addWrite(w)
	}
	for _, w := range p.WriteExtra {
		addWrite(w)
	}
	// A bind of the root comes after the private /dev, /proc and tmpfs and
	// puts the host's over them, so it cannot be contained: refused rather
	// than dropped or bound.
	// See docs/capabilities/containment.md#two-classes-of-directory-never-come-along.
	if mechanism == "bwrap" && slices.Contains(s.write, string(filepath.Separator)) {
		return spec{}, fmt.Errorf("wrap unsupported: the working scope holds the filesystem root, and bubblewrap cannot contain a write grant of /: " +
			"it would show the host's /dev and /proc inside the sandbox; grant specific directories, or run without the sandbox")
	}
	if mechanism == "sandbox-exec" {
		s.preferAppleGit()
	}

	if err := s.privatiseTmp(mechanism); err != nil {
		return spec{}, err
	}

	// The mask is resolved after the grants because part of it is decided by
	// them: a credential store the scope holds is one the person asked to
	// work in, and masking it anyway would refuse every command in the
	// session rather than protect anything.
	deny := append(fixedDenyPaths(), p.DenyExtra...)
	deny = append(deny, ungrantedCredentialPaths(s.write, s.workspace)...)
	deny = append(deny, ungrantedShhhPaths(s.write, s.workspace)...)
	// After the data directory's own entry so the mask over the inbox
	// directory lands inside it, and whether or not a grant took that entry
	// out.
	if inbox != "" {
		deny = append(deny, inbox)
	}

	denySeen := map[string]bool{}
	for _, d := range deny {
		rp, err := resolvePath(d)
		if err != nil {
			continue // nothing exists there, nothing to mask
		}
		if denySeen[rp] {
			continue
		}
		denySeen[rp] = true
		info, err := os.Stat(rp)
		if err != nil {
			continue
		}
		switch {
		case info.IsDir():
			s.denyDirs = append(s.denyDirs, rp)
		case info.Mode().IsRegular():
			s.denyFiles = append(s.denyFiles, rp)
		default:
			return spec{}, fmt.Errorf("wrap unsupported: cannot mask %s (not a directory or regular file)", rp)
		}
	}

	s.maskGitStore(mechanism)

	// Masks outrank write grants by mount order; a write grant *inside* a mask
	// would defeat it, so that configuration is refused outright.
	for _, w := range s.write {
		for _, d := range append(s.denyDirs, s.denyFiles...) {
			if within(w, d) {
				return spec{}, fmt.Errorf("wrap unsupported: writable path %s is inside masked path %s", w, d)
			}
		}
	}

	return s, nil
}

// privatiseTmp gives the contained command a temporary directory of its own
// and hides the host's, which is the one place an otherwise closed write
// boundary was open in both directions.
//
// It runs after the write grants because the grant is how a tool that
// legitimately needs the host's /tmp gets it — a socket a language server put
// there, a build cache a person pointed at. Bubblewrap mounts the tmpfs first
// and binds the grants back over it, so a grant is exactly as wide as it was
// asked for; Seatbelt has the deny before the allowances, which SBPL reads
// the same way. Either way nothing new is refused: the grant path already
// existed and this is the only thing it now has to answer for.
func (s *spec) privatiseTmp(mechanism string) error {
	switch mechanism {
	case "bwrap", "sandbox-exec":
	default:
		return nil // nothing is wrapping the command; nothing is private
	}
	s.tmpHidden = hostTempDirs()
	if len(s.tmpHidden) == 0 {
		return nil
	}
	switch mechanism {
	case "bwrap":
		// The tmpfs is mounted over the host's own /tmp, so the path the
		// command writes to is the path it already expects.
		s.tmpdir = s.tmpHidden[0]
	case "sandbox-exec":
		dir, err := sessionTmpDir()
		if err != nil {
			// Nothing stays registered from an earlier good call.
			mask.SetSessionTmpDir("")
			return fmt.Errorf("wrap unsupported: cannot make a private tmpdir: %w", err)
		}
		s.tmpdir = dir
		// Registered here and not in sessionTmpDir: only here is this
		// directory what TMPDIR names. Bubblewrap's copies of it (the Go
		// build cache, the proxy's socket) are not TMPDIR and stay unread.
		// See docs/capabilities/containment.md#the-temporary-directory-is-the-sessions-own.
		mask.SetSessionTmpDir(dir)
	}
	// A workspace or a working directory inside the host's tmpdir is not a
	// place the command may write unless something granted it, but it is
	// still where the work is: hiding it would leave the command chdir'd into
	// a directory that is no longer there.
	for _, path := range []string{s.workspace, s.cwd} {
		if path == "" || !slices.ContainsFunc(s.tmpHidden, func(h string) bool { return within(path, h) }) {
			continue
		}
		if slices.ContainsFunc(s.write, func(w string) bool { return within(path, w) }) {
			continue // a grant is rebound over the tmpdir already
		}
		if !slices.Contains(s.tmpVisible, path) {
			s.tmpVisible = append(s.tmpVisible, path)
		}
	}
	s.env = withTmpdir(s.env, s.tmpdir)
	if s.privateGoCache {
		s.env = withGoCache(s.env, filepath.Join(s.tmpdir, "go-build"))
		if mechanism == "bwrap" {
			if dir, err := sessionTmpDir(); err == nil {
				host := filepath.Join(dir, "go-build")
				if os.MkdirAll(host, 0o700) == nil {
					s.goCacheHost = host
				}
			}
		}
	}
	return nil
}

// attachProxy starts the proxy a host list is read by, or finds the one
// already running, and points the command at it. It is here rather than in
// resolvePolicy because a report resolves the policy too, and a doctor run
// that opened a listener would be a report that changed what it reports.
func (s *spec) attachProxy(mechanism string) error {
	if !s.listed {
		return nil
	}
	// Every failure from here is a command that does not start: a list that
	// could not be held never falls back to the open network.
	if mechanism == "bwrap" && s.tmpdir == "" {
		return fmt.Errorf("wrap unsupported: %s needs a private /tmp to carry the proxy into the namespace, and this host has none", s.listName())
	}
	var exe string
	if mechanism == "bwrap" {
		// Before the proxy starts, so a program that cannot be found leaves
		// no listener behind it.
		found, err := bridgeProgram()
		if err == nil {
			found, err = resolvePath(found)
		}
		if err != nil {
			return fmt.Errorf("wrap unsupported: %s needs the shhh program to bridge the namespace: %w", s.listName(), err)
		}
		exe = found
	}
	p, err := proxyFor(mechanism, s.hosts, s.net)
	if err != nil {
		return err
	}
	s.proxy = p.addr
	// The token rides as the proxy URL's user, so the refusals this command
	// meets are filed under it (Net.Begin).
	user := ""
	if s.token != "" {
		user = s.token + "@"
	}
	switch mechanism {
	case "sandbox-exec":
		s.env = withProxy(s.env, user+p.addr)
	case "bwrap":
		s.bridgeExe = exe
		s.env = withProxy(s.env, user+net.JoinHostPort("127.0.0.1", bridgePort))
	}
	return nil
}

// listName is the list a proxy failure is about, in the words the person
// would look it up by.
func (s *spec) listName() string {
	if s.net != nil {
		return "auto mode's host allowlist"
	}
	return "sandbox.allow_hosts"
}

// proxyVars are the variables a command reads its proxy from. Both cases,
// because tools disagree about which they read: curl takes http_proxy only in
// lower case, and most of the rest take either.
var proxyVars = []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy"}

// noProxyVars keep a command's own loopback off the proxy. Under bubblewrap
// the namespace's loopback is the command's own — a test server it starts is
// there — and the proxy would refuse it as a host nobody listed.
var noProxyVars = []string{"NO_PROXY", "no_proxy"}

// withProxy points the proxy variables at addr, replacing whatever the
// environment said about them: the list is the boundary, and a variable that
// sent a request elsewhere would only send it at the wall.
func withProxy(env []string, addr string) []string {
	out := make([]string, 0, len(env)+len(proxyVars)+len(noProxyVars))
	for _, pair := range env {
		if name, _, ok := strings.Cut(pair, "="); ok && (slices.Contains(proxyVars, name) || slices.Contains(noProxyVars, name)) {
			continue
		}
		out = append(out, pair)
	}
	for _, name := range proxyVars {
		out = append(out, name+"=http://"+addr)
	}
	for _, name := range noProxyVars {
		out = append(out, name+"=localhost,127.0.0.1,::1")
	}
	return out
}

// withTmpdir points TMPDIR at the session's own scratch. The variable is on
// the allowlist because a build needs somewhere to write, and what it said on
// the way in was a directory the whole machine shares.
func withTmpdir(env []string, dir string) []string {
	out := make([]string, 0, len(env)+1)
	for _, pair := range env {
		if name, _, ok := strings.Cut(pair, "="); ok && name == "TMPDIR" {
			continue
		}
		out = append(out, pair)
	}
	return append(out, "TMPDIR="+dir)
}

// withGoCache gives one contained check a build cache inside its private
// scratch directory. The module cache stays where the session granted it:
// it holds downloaded dependencies, while the build cache is disposable.
func withGoCache(env []string, dir string) []string {
	out := make([]string, 0, len(env)+1)
	for _, pair := range env {
		if name, _, ok := strings.Cut(pair, "="); ok && name == "GOCACHE" {
			continue
		}
		out = append(out, pair)
	}
	return append(out, "GOCACHE="+dir)
}

// findAppleGit is a variable so the policy test can hold the developer-tool
// lookup to its contract without depending on an Xcode installation.
var findAppleGit = func() (string, error) {
	out, err := exec.Command("/usr/bin/xcrun", "--find", "git").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// preferAppleGit resolves Apple's git before containment and teaches both a
// shell command and a direct argv to use it. The /usr/bin shim invokes xcrun,
// whose cache is deliberately outside the contained process's private temp
// space; the resolved tool is the same developer selection without reopening
// the host temporary directory.
// See docs/capabilities/containment.md#apple-toolchain-shims-stay-compatible.
func (s *spec) preferAppleGit() {
	git, err := findAppleGit()
	if err != nil || !filepath.IsAbs(git) || filepath.Clean(git) == "/usr/bin/git" {
		return
	}
	s.appleGit = filepath.Clean(git)
	s.env = prependPath(s.env, filepath.Dir(s.appleGit))
}

func prependPath(env []string, dir string) []string {
	out := make([]string, 0, len(env)+1)
	found := false
	for _, pair := range env {
		name, value, ok := strings.Cut(pair, "=")
		if !ok || name != "PATH" {
			out = append(out, pair)
			continue
		}
		out = append(out, "PATH="+dir+string(filepath.ListSeparator)+value)
		found = true
	}
	if !found {
		out = append(out, "PATH="+dir)
	}
	return out
}

func (s spec) argvWithAppleGit(argv []string) []string {
	if s.appleGit == "" || len(argv) == 0 || filepath.Clean(argv[0]) != "/usr/bin/git" {
		return argv
	}
	out := append([]string(nil), argv...)
	out[0] = s.appleGit
	return out
}

// resolvePath makes path absolute and resolves every symlink in it; it errors
// when the path does not exist.
func resolvePath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// within reports whether path is dir or inside it; both must already be
// absolute and symlink-resolved.
func within(path, dir string) bool {
	return path == dir || strings.HasPrefix(path, dir+string(filepath.Separator))
}

// shellPath is the shell that goes inside a bwrap or seatbelt argv.
//
// It is shell.Execution's path, and it has to be: what goes in here is the
// same command, from the same model, that the unsandboxed path runs, and a
// command that changes shell when the user turns containment on is a
// containment bug that reads as a syntax error. The wrapper is Unix-only by
// construction, so the answer is always bash or the POSIX floor.
//
// It was $SHELL once, which is how the user's login shell got inside the
// sandbox — where a config.fish reaching for a path the profile masks fails
// before the command runs at all.
func shellPath() string { return shell.Execution().Path }
