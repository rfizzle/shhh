// Package structural exposes best-in-class external code tools — fd,
// ast-grep, sd, tokei, and git — as first-class agent tools, so the model
// searches structurally, reads history, writes to the repository and
// previews transforms instead of improvising shell pipelines. Each tool is
// registered only when its binary is found on PATH; git additionally only
// inside a repository, and the writing half of git additionally only where a
// surface asked for it. Structured data files are not read here: that is
// the query tool's, which is built in and needs no binary.
//
// The safety invariants are ported from pi tool-runtime, several of them
// empirically load-bearing there:
//
//   - Injection-safe argv construction throughout: model-supplied values ride
//     attached as --flag=value or after a literal "--" delimiter, so a leading
//     "-" can never become an option (sd otherwise silently consumes a
//     flag-shaped pattern as a flag value and blocks on stdin).
//   - Search paths are resolved against the workspace root, symlinks and all,
//     and containment-checked before any spawn.
//   - No tool that auto-runs here writes anything, ever: sd always runs with
//     --preview (it writes in place by default), ast-grep never sees
//     -U/--update-all, and git reaches five reading verbs with no field a
//     sixth could arrive in. Rewrites and replacements return preview diffs
//     the model applies via edit_file through the approval queue.
//   - The writing half of git is the one tool here that changes anything, and
//     it is not an auto-run tool: it reaches four verbs, it exists only where
//     a surface asked for it (AllowWrites), and it is approved at the write
//     tier like an edit.
//   - Every spawn has a timeout and output bounds; a missing binary, timeout,
//     or cancellation degrades to a clean tool error, never a hang.
package structural

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/calltier"
	"github.com/rfizzle/shhh/internal/hostgit"
	"github.com/rfizzle/shhh/internal/receipt/describe"
	"github.com/rfizzle/shhh/internal/tools"
)

// Model-facing tool names.
const (
	FdToolName       = "fd"
	AstGrepToolName  = "ast_grep"
	SdToolName       = "sd"
	TokeiToolName    = "tokei"
	GitToolName      = "git"
	GitWriteToolName = "git_write"
)

const (
	// SpawnTimeout bounds one external tool run.
	SpawnTimeout = 30 * time.Second

	// MaxOutputBytes caps captured stdout; the process is killed once the cap
	// is hit, and the result carries a truncation notice. That notice is the
	// bound the model reads: a surface declares these tools self-bounding as
	// it registers them, so the evidence pipeline does not cut a head and a
	// tail out of a match set on top of it. git's show and diff are the
	// exception and are reduced, because their size is the commit's — and
	// where a surface says a pipeline takes them (ReducedBy), their cap is
	// what the store keeps rather than this.
	MaxOutputBytes = 64 << 10

	// MaxStderrBytes caps captured stderr embedded in error results.
	MaxStderrBytes = 4 << 10

	// MaxFindResults caps how many entries the fd tool asks for.
	MaxFindResults = 500
)

// lookPath resolves a binary on PATH; a variable so tests can control which
// binaries exist.
var lookPath = func(name string) (string, bool) {
	path, err := exec.LookPath(name)
	return path, err == nil
}

// binaryNames maps each tool to the binary it wraps.
var binaryNames = map[string]string{
	FdToolName:       "fd",
	AstGrepToolName:  "ast-grep",
	SdToolName:       "sd",
	TokeiToolName:    "tokei",
	GitToolName:      "git",
	GitWriteToolName: "git",
}

// toolOrder fixes the registration order of the wrapped tools. git is not in
// it: the four here are optional installs, and git is registered by a
// different question — whether this is a repository — which is why
// Definitions and ToolBinaries treat it separately.
var toolOrder = []string{FdToolName, AstGrepToolName, SdToolName, TokeiToolName}

// ToolBinaries are the binaries the wrapped tools need, in registration
// order. `shhh doctor` reads them to say which of the four this machine has
// ; nothing else needs the list, because every other caller asks a
// built toolset what it found rather than what it looked for. git is absent
// deliberately: doctor already reports the repository, and listing git among
// the optional installs would report a missing one as an optional tool the
// user could go and install.
func ToolBinaries() []string {
	out := make([]string, 0, len(toolOrder))
	for _, name := range toolOrder {
		out = append(out, binaryNames[name])
	}
	return out
}

// Toolset is the per-session set of wrapped external tools: the workspace
// root every path argument is contained to, and the binaries that were
// actually found on PATH.
type Toolset struct {
	root    string
	bins    map[string]string
	timeout time.Duration
	// writes is what the write tool needs and only a session can supply:
	// the record of what this session changed, and the checkout's trust
	// answer. Nil is a toolset that reads git and cannot write it, which is
	// every toolset until a surface says otherwise (AllowWrites).
	writes *Writes
	// reducedCap is the spawn cap for the git calls a reduction pipeline
	// takes, set by ReducedBy; zero leaves them at MaxOutputBytes.
	reducedCap int
}

// ReducedBy declares that a reduction pipeline takes every git call
// GitCallBounded does not answer for, and keeps up to stored bytes of each.
// Those calls' spawn cap becomes stored, so the one cut a large patch meets
// is the store's own and the id the reduction notice names holds the whole
// of it; a cap below the store's would drop the tail before anything could
// keep it, and the notice would promise bytes nobody has.
//
// It is a declaration a surface makes and not a default, because the cap is
// only safe with a pipeline behind it: without one, a patch of this size
// would land in the conversation as it came. The calls that bound themselves
// keep MaxOutputBytes, since their size is set by their arguments. Safe on a
// nil toolset.
// See docs/capabilities/evidence.md#reduction-is-for-unbounded-output.
func (t *Toolset) ReducedBy(stored int) {
	if t != nil {
		t.reducedCap = stored
	}
}

// Detect probes PATH for the wrapped binaries and returns the session
// toolset, rooted at the current directory. It returns nil when the workspace
// root cannot be established (no root means no containment check, so no
// tools).
func Detect() *Toolset {
	cwd, err := os.Getwd()
	if err != nil {
		return nil
	}
	return NewToolset(cwd)
}

// NewToolset builds a toolset rooted at root, probing PATH for each binary.
// It returns nil when root cannot be resolved.
func NewToolset(root string) *Toolset {
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil
	}
	t := &Toolset{root: resolved, bins: map[string]string{}, timeout: SpawnTimeout}
	for _, tool := range toolOrder {
		path, ok := lookPath(binaryNames[tool])
		if !ok {
			continue
		}
		t.bins[tool] = path
	}
	// The history tool needs a history. Outside a repository every verb it
	// has would answer "not a git repository", so it is not registered at
	// all rather than registered and useless.
	if path, ok := lookPath(binaryNames[GitToolName]); ok && insideRepo(resolved) {
		t.bins[GitToolName] = path
	}
	return t
}

// Rooted is this toolset contained to another directory: the same binaries,
// found once at session start, and never the writing half of git. nil when
// root cannot be resolved, and nil on a nil toolset.
//
// A sub-agent is what it is for. A child stands somewhere else — a writer in
// an isolated copy of the checkout — and every path argument here is resolved
// against the root the toolset was built with, so a child handed the
// session's own toolset would be searching the tree it is not working in.
// Probing PATH again per child would spend four lookups and a git subprocess
// on every spawn, every retry and every handoff to learn what this session
// already knows; what differs between the two is the root and nothing else.
//
// The repository question is not re-asked either. A writer's root is a git
// worktree and a reader's is this very directory, so the answer is the one
// already in hand; a root that turned out not to be in a repository would
// have git registered and git itself would say so, which is the same refusal
// by a different route.
//
// The write half is dropped rather than carried: it is registered by a
// surface calling AllowWrites, and a child is not a surface — its work comes
// back to its parent as a patch, and a child that could commit would be
// writing history nobody approved.
func (t *Toolset) Rooted(root string) *Toolset {
	if t == nil {
		return nil
	}
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil
	}
	bins := make(map[string]string, len(t.bins))
	for name, path := range t.bins {
		if name == GitWriteToolName {
			continue
		}
		bins[name] = path
	}
	return &Toolset{root: resolved, bins: bins, timeout: t.timeout, reducedCap: t.reducedCap}
}

// insideRepo reports whether root is inside a git working tree; a variable so
// tests can decide without building one.
var insideRepo = func(root string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), repoProbeTimeout)
	defer cancel()
	out, err := hostgit.Command(ctx, root, "rev-parse", "--is-inside-work-tree").Output()
	return err == nil && strings.TrimSpace(string(out)) == "true"
}

// repoProbeTimeout bounds the one probe NewToolset makes. It is short because
// the probe runs at session start, where a git hung on a slow network mount
// would otherwise hold the whole startup.
const repoProbeTimeout = 5 * time.Second

// Definitions returns the provider tool definitions to register: only the
// tools whose binaries were found.
func (t *Toolset) Definitions() []llm.Tool {
	var defs []llm.Tool
	for _, name := range toolOrder {
		if _, ok := t.bins[name]; !ok {
			continue
		}
		switch name {
		case FdToolName:
			defs = append(defs, fdTool)
		case AstGrepToolName:
			defs = append(defs, astGrepTool)
		case SdToolName:
			defs = append(defs, sdTool)
		case TokeiToolName:
			defs = append(defs, tokeiTool)
		}
	}
	if _, ok := t.bins[GitToolName]; ok {
		defs = append(defs, gitTool)
	}
	if _, ok := t.bins[GitWriteToolName]; ok {
		defs = append(defs, gitWriteTool)
	}
	return defs
}

// Registrable is every definition a toolset can register, whichever binaries
// this machine has and whether or not this is a repository: what a toolset
// that found everything would offer, the writing half of git included. It
// spawns and probes nothing, which is what lets a test hold every one of
// them to what the model is told about it.
func Registrable() []llm.Tool {
	bins := map[string]string{GitToolName: "", GitWriteToolName: ""}
	for _, name := range toolOrder {
		bins[name] = ""
	}
	return (&Toolset{bins: bins}).Definitions()
}

// Describers is what every tool this package defines declares about how its
// calls read, by tool name, whichever of them this machine has.
func Describers() map[string]describe.Describer {
	return map[string]describe.Describer{
		FdToolName:       fdReceipt,
		AstGrepToolName:  astGrepReceipt,
		SdToolName:       sdReceipt,
		TokeiToolName:    tokeiReceipt,
		GitToolName:      gitReceipt,
		GitWriteToolName: gitWriteReceipt,
	}
}

// Tiers is the tier each structural tool declares for its calls, by tool
// name: the writing half of git sits at the write tier and carries the line
// it stands for. The readers declare nothing.
func Tiers() map[string]calltier.Declaration {
	return map[string]calltier.Declaration{
		GitWriteToolName: {
			Tier: calltier.Write,
			Kind: calltier.Edit,
			Contribute: func(_ string, args json.RawMessage) calltier.Contribution {
				return calltier.Contribution{Line: WriteLine(args)}
			},
		},
	}
}

// Has reports whether name is a structural tool this session registered.
func (t *Toolset) Has(name string) bool {
	_, ok := t.bins[name]
	return ok
}

// Binary is one binary a toolset found on PATH: its name, where it is, and
// the tools this toolset registered over it.
type Binary struct {
	Name  string
	Path  string
	Tools []string
}

// Binaries is what the PATH probe came to: every binary found, in
// registration order with git last, and the optional ones it did not find.
// git is never among the missing, for ToolBinaries' reason. Safe on a nil
// toolset, which found nothing and looked for nothing.
func (t *Toolset) Binaries() (found []Binary, missing []string) {
	if t == nil {
		return nil, nil
	}
	for _, tool := range toolOrder {
		path, ok := t.bins[tool]
		if !ok {
			missing = append(missing, binaryNames[tool])
			continue
		}
		found = append(found, Binary{Name: binaryNames[tool], Path: path, Tools: []string{tool}})
	}
	if path, ok := t.bins[GitToolName]; ok {
		repo := Binary{Name: binaryNames[GitToolName], Path: path, Tools: []string{GitToolName}}
		if t.Has(GitWriteToolName) {
			repo.Tools = append(repo.Tools, GitWriteToolName)
		}
		found = append(found, repo)
	}
	return found, missing
}

// Execute dispatches a structural tool call.
func (t *Toolset) Execute(ctx context.Context, name string, args json.RawMessage) (string, error) {
	if _, ok := t.bins[name]; !ok {
		if name == GitToolName {
			return "", fmt.Errorf("git is not available: this workspace is not inside a git repository, or the %q binary was not found on PATH", binaryNames[name])
		}
		if name == GitWriteToolName {
			return "", fmt.Errorf("%s is not available: this surface does not write to git", name)
		}
		if _, known := binaryNames[name]; known {
			return "", fmt.Errorf("%s is not available: the %q binary was not found on PATH", name, binaryNames[name])
		}
		return "", fmt.Errorf("unknown structural tool: %s", name)
	}
	switch name {
	case FdToolName:
		return t.executeFd(ctx, args)
	case AstGrepToolName:
		return t.executeAstGrep(ctx, args)
	case SdToolName:
		return t.executeSd(ctx, args)
	case TokeiToolName:
		return t.executeTokei(ctx, args)
	case GitToolName:
		return t.executeGit(ctx, args)
	case GitWriteToolName:
		return t.executeGitWrite(ctx, args)
	}
	return "", fmt.Errorf("unknown structural tool: %s", name)
}

// WrapExecutor returns an executor that dispatches structural tools and hands
// everything else to next.
func (t *Toolset) WrapExecutor(next func(ctx context.Context, name string, args json.RawMessage) (string, error)) func(context.Context, string, json.RawMessage) (string, error) {
	return func(ctx context.Context, name string, args json.RawMessage) (string, error) {
		if t.Has(name) {
			return t.Execute(ctx, name, args)
		}
		return next(ctx, name, args)
	}
}

// resolvePath resolves a model-supplied path against the workspace root and
// confirms it stays inside it, symlinks resolved, before any spawn sees it.
// An empty path means the root itself.
//
// The deny mask is judged here too, as written and as resolved, with the
// readers' sentence: a path at or inside it is refused before any spawn, and
// so is a workspace root that is inside it.
func (t *Toolset) resolvePath(p string) (string, error) {
	if p == "" || p == "." {
		if err := tools.RefuseSecret(t.root); err != nil {
			return "", err
		}
		return t.root, nil
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(t.root, p)
	}
	// Before the path is resolved, so a name under the mask answers the same
	// whether or not the file is there.
	if err := tools.RefuseSecret(p); err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", fmt.Errorf("cannot access path: %w", err)
	}
	if resolved != t.root && !strings.HasPrefix(resolved, t.root+string(os.PathSeparator)) {
		return "", fmt.Errorf("path %q is outside the workspace", p)
	}
	if err := tools.RefuseSecret(resolved); err != nil {
		return "", err
	}
	return resolved, nil
}

// resolvePaths resolves every entry, requiring at least one.
func (t *Toolset) resolvePaths(paths []string) ([]string, error) {
	if len(paths) == 0 {
		return nil, fmt.Errorf("paths is required: name at least one file")
	}
	resolved := make([]string, 0, len(paths))
	for _, p := range paths {
		if p == "" {
			return nil, fmt.Errorf("paths entries must not be empty")
		}
		r, err := t.resolvePath(p)
		if err != nil {
			return nil, err
		}
		resolved = append(resolved, r)
	}
	return resolved, nil
}

// capWriter buffers up to limit bytes and cancels the process once more than
// that arrives, so a flooding tool is killed instead of filling memory.
// Writes always report success; overflow is recorded, not surfaced as a write
// error.
type capWriter struct {
	buf    bytes.Buffer
	limit  int
	total  int
	cancel context.CancelFunc
}

func (w *capWriter) Write(p []byte) (int, error) {
	n := len(p)
	w.total += n
	if remaining := w.limit - w.buf.Len(); remaining > 0 {
		if len(p) > remaining {
			p = p[:remaining]
		}
		w.buf.Write(p)
	}
	if w.total > w.limit && w.cancel != nil {
		w.cancel()
	}
	return n, nil
}

// overflowed reports whether output beyond the cap was dropped.
func (w *capWriter) overflowed() bool { return w.total > w.limit }

// run spawns the tool's binary with the prebuilt argv, bounded by the
// toolset's timeout and output caps. Timeouts, cancellation, and non-zero
// exits all come back as clean errors.
func (t *Toolset) run(ctx context.Context, name string, argv []string) (string, error) {
	return t.runCapped(ctx, name, argv, MaxOutputBytes)
}

// runCapped is run with the stdout cap stated by the caller, which is how a
// git call the pipeline reduces is spawned under the store's cap.
func (t *Toolset) runCapped(ctx context.Context, name string, argv []string, limit int) (string, error) {
	return t.runCappedIn(ctx, name, t.root, argv, limit)
}

// runCappedIn is runCapped started in dir.
func (t *Toolset) runCappedIn(ctx context.Context, name, dir string, argv []string, limit int) (string, error) {
	out, overflowed, err := t.spawnIn(ctx, name, dir, argv, limit)
	if overflowed {
		// The process was killed for flooding; what we kept is the result.
		return truncated(out, limit), nil
	}
	return out, err
}

// truncated is the notice a result cut at limit carries, so every cut this
// package makes reads the same to the model.
func truncated(out string, limit int) string {
	return fmt.Sprintf("%s\n… (output truncated at %d bytes; narrow the query to see more)", out, limit)
}

// spawn is runCapped without the notice: it reports whether stdout ran past
// limit, for a caller that reads the output as data rather than showing it.
func (t *Toolset) spawn(ctx context.Context, name string, argv []string, limit int) (string, bool, error) {
	return t.spawnIn(ctx, name, t.root, argv, limit)
}

// spawnIn is spawn with the directory the binary starts in stated by the
// caller, for a tool that must not start in the checkout.
func (t *Toolset) spawnIn(ctx context.Context, name, dir string, argv []string, limit int) (string, bool, error) {
	bin, ok := t.bins[name]
	if !ok {
		return "", false, fmt.Errorf("%s is not available: the %q binary was not found on PATH", name, binaryNames[name])
	}

	// Under the call's context, so a stop kills the binary the way the
	// time limit does (docs/capabilities/coding-agent.md#a-tool-stops-with-the-turn).
	ctx, cancel := context.WithTimeout(ctx, t.timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, argv...)
	cmd.Dir = dir
	cmd.Env = spawnEnv(name)
	stdout := &capWriter{limit: limit, cancel: cancel}
	stderr := &capWriter{limit: MaxStderrBytes}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.WaitDelay = 2 * time.Second

	err := cmd.Run()
	if stdout.overflowed() {
		return stdout.buf.String(), true, nil
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "", false, fmt.Errorf("%s timed out after %s", name, t.timeout)
	}
	if ctx.Err() != nil {
		return "", false, fmt.Errorf("%s was cancelled", name)
	}
	if err != nil {
		detail := strings.TrimSpace(stderr.buf.String())
		if detail == "" {
			detail = strings.TrimSpace(stdout.buf.String())
		}
		if detail == "" {
			return "", false, fmt.Errorf("%s failed: %w", name, err)
		}
		detail, _ = tools.TruncateOutput(detail, MaxStderrBytes)
		return "", false, fmt.Errorf("%s failed: %w: %s", name, err, detail)
	}
	return stdout.buf.String(), false, nil
}
