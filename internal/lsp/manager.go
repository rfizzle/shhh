package lsp

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/rfizzle/shhh/internal/tools"
)

// Default request and diagnostics-wait bounds. Requests cover initialize and
// navigation calls; the diagnostics wait is how long an applied edit waits
// for the server to re-publish before giving up quietly.
const (
	DefaultRequestTimeout     = 15 * time.Second
	DefaultDiagnosticsTimeout = 3 * time.Second
)

// shutdownTimeout bounds the polite shutdown exchange per server (a var so
// tests can shorten it).
var shutdownTimeout = 2 * time.Second

// Bounds on what reaches the model: diagnostics per file, reference results
// per query, symbols per search or outline, and lines of hover text.
//
// MaxSymbols is larger than MaxReferences because an outline's value is being
// complete — a truncated one sends the reader back to the file it was meant to
// replace — and a hundred declarations is about where reading the file becomes
// the cheaper answer anyway.
//
// MaxHoverLines is a signature and the paragraphs after it, which is the part
// of a doc comment that answers what something is. Past that a hover is the
// whole doc comment, and a whole doc comment is what reading the file gives.
const (
	MaxDiagnostics = 20
	MaxReferences  = 50
	MaxSymbols     = 100
	MaxHoverLines  = 25
)

// Options tunes a Manager. Zero values take the defaults; connect is a test
// seam for substituting an in-process fake server.
type Options struct {
	RequestTimeout     time.Duration
	DiagnosticsTimeout time.Duration

	connect func(ServerSpec, string) (*transport, error)
}

// managedServer is one spec's lazily-started instance. The sync.Once makes
// the start race-free; a failed start is remembered so a broken server is a
// no-op for the rest of the session instead of a retry storm.
type managedServer struct {
	spec ServerSpec
	once sync.Once
	srv  *server
	err  error
}

// heldQuestion is an edit whose diagnostics had not arrived when its wait ran
// out: the server that owns the file, and the publish sequence any answer has
// to be newer than for it to be about that edit rather than an earlier one.
type heldQuestion struct {
	srv      *server
	afterSeq int64
}

// Manager owns the session's language servers: lazy start on first use, one
// instance per server, bounded requests, and shutdown with the session.
type Manager struct {
	root string
	opts Options
	// seen is the read record the position guard is asked of, and nil is the
	// process-wide one. A surface holding several conversations over one
	// checkout gives its manager the record of the conversation it belongs
	// to: asked of the process's, the guard would be answering about files
	// another conversation was shown and about none of this one's.
	// See docs/capabilities/approvals-and-safety.md#a-file-is-changed-from-what-was-read.
	seen *tools.Recorder

	mu      sync.Mutex
	servers map[string]*managedServer // spec name → instance
	byExt   map[string]*managedServer
	// running is every server that came up, in start order, so a question
	// with no file to route on can be put to the servers that exist without
	// racing the sync.Once that started them.
	running []startedServer
	// failed is every server whose start was tried and did not come up, with
	// what it said, recorded for the same reason running is: ms.err is only
	// safe to read inside the Once.
	failed []failedServer
	// held is the file → open question left by an edit whose wait ran out.
	// One entry per file: a file edited again replaces its question, because
	// diagnostics for the file as it was are not a report on the file as it
	// is. See docs/capabilities/coding-agent.md#diagnostics-that-arrive-late-still-arrive.
	held map[string]heldQuestion
}

// NewManager builds a manager over the detected specs, rooted at the
// workspace directory. No server starts until a file it owns is touched.
//
// The caller answers for whether the checkout may run programs it carries:
// a server runs what the workspace's build files name, so this package
// builds a manager for whoever asks and the gate sits above it.
// See docs/capabilities/approvals-and-safety.md#a-language-server-starts-only-in-a-trusted-checkout.
func NewManager(root string, specs []ServerSpec, opts Options) *Manager {
	if opts.RequestTimeout <= 0 {
		opts.RequestTimeout = DefaultRequestTimeout
	}
	if opts.DiagnosticsTimeout <= 0 {
		opts.DiagnosticsTimeout = DefaultDiagnosticsTimeout
	}
	if opts.connect == nil {
		opts.connect = spawnTransport
	}
	m := &Manager{
		root:    root,
		opts:    opts,
		servers: make(map[string]*managedServer),
		byExt:   make(map[string]*managedServer),
		held:    make(map[string]heldQuestion),
	}
	for _, spec := range specs {
		ms := &managedServer{spec: spec}
		m.servers[spec.Name] = ms
		for _, ext := range spec.Extensions {
			m.byExt[strings.ToLower(ext)] = ms
		}
	}
	return m
}

// UseReadRecord points the position guard at one conversation's read record,
// for a surface that holds several conversations at once. It is called during
// the assembly, before any question reaches a server.
func (m *Manager) UseReadRecord(r *tools.Recorder) { m.seen = r }

// ServerNames lists the detected (not necessarily started) servers.
func (m *Manager) ServerNames() []string {
	names := make([]string, 0, len(m.servers))
	for name := range m.servers {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// covers reports whether a detected server owns path's extension, without
// starting it.
func (m *Manager) covers(path string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.byExt[strings.ToLower(filepath.Ext(path))] != nil
}

// serverFor lazily starts and returns the server owning path's extension;
// (nil, "") when no detected server covers it or its start failed.
func (m *Manager) serverFor(path string) (*server, string) {
	m.mu.Lock()
	ms := m.byExt[strings.ToLower(filepath.Ext(path))]
	m.mu.Unlock()
	if ms == nil {
		return nil, ""
	}
	if srv := m.start(ms); srv != nil {
		return srv, ms.spec.Name
	}
	return nil, ""
}

// start brings ms up exactly once and returns nil if it never came up.
func (m *Manager) start(ms *managedServer) *server {
	ms.once.Do(func() {
		ms.srv, ms.err = startServer(ms.spec, m.root, m.opts.connect, m.opts.RequestTimeout)
		if ms.err != nil {
			m.mu.Lock()
			m.failed = append(m.failed, failedServer{name: ms.spec.Name, err: ms.err.Error()})
			m.mu.Unlock()
			return
		}
		// Recorded here rather than read off the map later: ms.srv is only
		// safe to read once this Once has run, and a caller asking "which
		// servers are up" has no way to know that of a spec it is not
		// starting itself.
		m.mu.Lock()
		m.running = append(m.running, startedServer{name: ms.spec.Name, srv: ms.srv})
		m.mu.Unlock()
	})
	if ms.err != nil {
		return nil
	}
	return ms.srv
}

// runningServers is every server that has started, by name.
func (m *Manager) runningServers() []startedServer {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := append([]startedServer(nil), m.running...)
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

// failedServer is a server whose start was tried and did not come up.
type failedServer struct {
	name, err string
}

// ServerState is one detected server as the session stands with it: the
// files it owns, and whether it has started, failed to, or not yet been
// asked — a server starts on the first file it owns, so "not yet" is the
// state of every server until something touches one.
type ServerState struct {
	Name       string
	Command    string
	Extensions []string
	// Running says the server came up. Err is why it did not, where its start
	// was tried; both empty is a server nothing has needed yet.
	Running bool
	Err     string
}

// States is every detected server's standing, by name. It starts nothing.
func (m *Manager) States() []ServerState {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]ServerState, 0, len(m.servers))
	for name, ms := range m.servers {
		st := ServerState{Name: name, Command: ms.spec.Command, Extensions: ms.spec.Extensions}
		for _, r := range m.running {
			if r.name == name {
				st.Running = true
			}
		}
		for _, f := range m.failed {
			if f.name == name {
				st.Err = f.err
			}
		}
		out = append(out, st)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// startedServer pairs a running server with the spec name errors are reported
// under.
type startedServer struct {
	name string
	srv  *server
}

// symbolServers starts every detected server and keeps the ones that
// advertised workspace symbol search, ordered by name so a merged result is
// stable. This is the one question with no file to route on, and a checkout
// with two languages keeps half the answer in each server — so it reaches
// past the extension map, at the cost of starting a server this session had
// not otherwise needed, which is the same lazy start any file touch pays.
func (m *Manager) symbolServers() []startedServer {
	m.mu.Lock()
	pending := make([]*managedServer, 0, len(m.servers))
	for _, ms := range m.servers {
		pending = append(pending, ms)
	}
	m.mu.Unlock()
	sort.Slice(pending, func(i, j int) bool { return pending[i].spec.Name < pending[j].spec.Name })

	var out []startedServer
	for _, ms := range pending {
		srv := m.start(ms)
		if srv == nil || !srv.caps.workspaceSymbol {
			continue
		}
		out = append(out, startedServer{name: ms.spec.Name, srv: srv})
	}
	return out
}

// abs resolves path against the workspace root.
func (m *Manager) abs(path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(m.root, path)
}

// rel renders an absolute path workspace-relative when possible, for compact
// file:line references.
func (m *Manager) rel(path string) string {
	if r, err := filepath.Rel(m.root, path); err == nil && !strings.HasPrefix(r, "..") {
		return r
	}
	return path
}

// DiagnosticsAfterChange syncs an applied file change to its server and says
// what the server makes of the file: the bounded, errors-first block when
// something is wrong, a one-line clean bill when nothing is, and a line
// saying the check has not happened yet when the wait ran out. It never
// blocks longer than the configured bounds, so a hung server costs one
// bounded wait, not a wedged loop.
//
// "" means there is nobody to ask — no detected server covers the extension,
// the one that does never came up, or the file cannot be read now. That is
// the only silence, because every other one reads as a verdict and is not.
// A model whose edit came back with nothing has to choose between taking it
// for a clean bill, which is wrong on the round a server is still starting,
// and asking diagnostics after every edit to find out, which is a round spent
// confirming what the last three all said. Neither is a choice it can make
// well, since the four cases are indistinguishable from where it sits — so
// the three that have something to say, say it.
//
// The wait is a deadline for this result, not for the question. A server that
// has just started routinely takes longer than it, so a wait that runs out
// leaves the question open for TakeHeldDiagnostics to collect, and the line it
// returns says which of the two silences this was.
// See docs/capabilities/coding-agent.md#diagnostics-that-arrive-late-still-arrive.
func (m *Manager) DiagnosticsAfterChange(path string) string {
	path = m.abs(path)
	if tools.RefuseSecret(path) != nil {
		return ""
	}
	srv, name := m.serverFor(path)
	if srv == nil {
		return ""
	}
	// The wait runs from the push this content went out on, which is this
	// call's own when the file changed and an earlier one when the server
	// already had it — so a report that arrived while the edit was being
	// written is here immediately, and one still in flight is waited for
	// rather than answered around.
	since, err := srv.syncFile(path)
	if err != nil {
		m.dropHeld(path)
		return ""
	}
	items, ok := srv.waitDiagnostics(path, since, m.opts.DiagnosticsTimeout)
	if !ok {
		m.hold(path, heldQuestion{srv: srv, afterSeq: since})
		return notCheckedYet(name)
	}
	m.dropHeld(path)
	if len(items) == 0 {
		return checkedClean(name)
	}
	return m.formatDiagnostics(name, path, items)
}

// checkedClean and notCheckedYet are the two one-line verdicts an applied
// change comes back with when there is no diagnostic to show. They are one
// line each because they ride on the end of a result about something else and
// their whole job is to be read in a glance and not thought about again.
//
// The unchecked one names the tool to call rather than saying to wait: a
// child works in its own copy of the tree and never collects the late answer
// the session collects, so for that reader asking outright is the only route
// there is.
func checkedClean(server string) string {
	return "Checked by " + server + ": no diagnostics."
}

func notCheckedYet(server string) string {
	return "Not checked yet — " + server + " is still starting; call " + DiagnosticsToolName + " for this file."
}

// hold records — or replaces — the open question for path.
func (m *Manager) hold(path string, q heldQuestion) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.held[path] = q
}

// DropHeld closes the open question about path on behalf of a reader that
// will not be coming back for it.
//
// The held queue is one queue and it is drained by whoever reads next, which
// is right for a session and wrong the moment more than one agent is asking:
// a sub-agent works in an isolated copy of the checkout, so a question it
// left open would be collected by the session and put in front of a result
// about a file the person is not editing. A reader that cannot be the one to
// collect its own late answer closes the question instead, and asks the
// diagnostics tool outright if it wants it.
// See docs/capabilities/subagents.md#a-child-searches-with-what-the-session-searches-with.
func (m *Manager) DropHeld(path string) {
	m.dropHeld(m.abs(path))
}

// dropHeld forgets path's open question, which is what an answer delivered by
// any other route means.
func (m *Manager) dropHeld(path string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.held, path)
}

// settleHeld forgets path's open question when seq — the sequence of the
// publication just reported through some other route — is newer than what
// that question is waiting for. A report built from an older publication
// answers nothing about the edit still outstanding, and closing the question
// on the strength of it would lose the answer on its way.
func (m *Manager) settleHeld(path string, seq int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if q, ok := m.held[path]; ok && seq > q.afterSeq {
		delete(m.held, path)
	}
}

// TakeHeldDiagnostics returns the answers that landed after their edit's wait
// had run out, one bracketed block per file, and forgets them — so they reach
// the model exactly once, in front of the next result it reads. "" when
// nothing is outstanding or nothing has arrived yet.
//
// A question whose answer is a clean file is dropped without a block: the
// point is to say what is wrong, and a paragraph saying an edit two rounds ago
// turned out fine is the noise that gets the useful ones skimmed past.
// See docs/capabilities/coding-agent.md#diagnostics-that-arrive-late-still-arrive.
func (m *Manager) TakeHeldDiagnostics() string {
	type arrival struct {
		path  string
		items []Diagnostic
	}
	m.mu.Lock()
	paths := make([]string, 0, len(m.held))
	for path := range m.held {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	arrived := make([]arrival, 0, len(paths))
	for _, path := range paths {
		q := m.held[path]
		items, ok := q.srv.diagnosticsSince(path, q.afterSeq)
		if !ok {
			continue
		}
		delete(m.held, path)
		if len(items) == 0 {
			continue
		}
		arrived = append(arrived, arrival{path: path, items: items})
	}
	m.mu.Unlock()

	blocks := make([]string, 0, len(arrived))
	for _, a := range arrived {
		blocks = append(blocks, m.heldBlock(a.path, a.items))
	}
	return strings.Join(blocks, "\n\n")
}

// Diagnostics reports what a language server currently says about one file,
// or about every file this session has had checked when path is empty. It is
// the question the model asks outright rather than reading off an edit it
// made several rounds ago.
func (m *Manager) Diagnostics(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return m.workspaceDiagnostics()
	}
	abs := m.abs(path)
	if err := tools.RefuseSecret(abs); err != nil {
		return "", err
	}
	srv, name := m.serverFor(abs)
	if srv == nil {
		return "", fmt.Errorf("no language server available for %s", filepath.Ext(abs))
	}
	// As after a change: the wait is measured from the push that put this
	// content in front of the server, not from now, so a file the server was
	// already given is answered by the report on it rather than by whatever
	// it last said about an older version.
	since, err := srv.syncFile(abs)
	if err != nil {
		return "", fmt.Errorf("cannot read %s: %w", m.rel(abs), err)
	}
	items, ok := srv.waitDiagnostics(abs, since, m.opts.DiagnosticsTimeout)
	current := ok
	if ok {
		// This publication is newer than the sequence any question about this
		// file is waiting on, so answering here answers that too.
		m.dropHeld(abs)
	} else {
		// The re-check did not land inside the wait, so the answer is the
		// last one the server gave for this file — including one that arrived
		// too late for the edit that asked for it. Reporting nothing here
		// would say the file is clean on the strength of never having been
		// told otherwise. An older publication settles nothing, so a question
		// this answer predates stays open.
		var seq int64
		items, seq, ok = srv.latestDiagnostics(abs)
		current = seq > since
		m.settleHeld(abs, seq)
	}
	switch {
	case !ok:
		return fmt.Sprintf("%s has not checked %s yet.", name, m.rel(abs)), nil
	case len(items) == 0 && !current:
		// Problems found in the file as it was are worth reading whenever
		// they were found, and are reported below. Nothing found in the file
		// as it was is not the same fact at all: handed over as "no
		// diagnostics" it is a clean bill for content nothing has looked at,
		// which is the reading this whole result exists to prevent.
		return fmt.Sprintf("%s has not finished checking %s; its last report was on an earlier version of the file.", name, m.rel(abs)), nil
	case len(items) == 0:
		return fmt.Sprintf("No diagnostics for %s.", m.rel(abs)), nil
	}
	return m.formatDiagnostics(name, abs, items), nil
}

// workspaceDiagnostics gathers what every started server has published, over
// the files it published about. Nothing is started to answer this: a server
// brought up for the question would have read no files and so have nothing to
// say, and the honest answer to "what is wrong" is about the files this
// session has actually touched.
func (m *Manager) workspaceDiagnostics() (string, error) {
	m.mu.Lock()
	detected := len(m.servers)
	m.mu.Unlock()
	if detected == 0 {
		return "", fmt.Errorf("no language server is available in this workspace")
	}
	running := m.runningServers()
	if len(running) == 0 {
		return "No file has been checked by a language server in this session yet.", nil
	}

	// One flat list rather than a section per file, because the ordering the
	// reader needs runs across files: an error three files down matters more
	// than a hint in the first one, and grouping by path buries it.
	type located struct {
		path string
		diag Diagnostic
	}
	var all []located
	files := make(map[string]bool)
	for _, entry := range running {
		for path, d := range entry.srv.publishedDiagnostics() {
			// Reporting a file's current set answers whatever question an
			// edit to it left open — including one whose answer is that it is
			// clean. Leaving those open would hand the same diagnostics to
			// the next tool result a second time, through the other door,
			// while closing one this listing predates would lose an answer
			// that has not arrived.
			m.settleHeld(path, d.seq)
			if len(d.items) == 0 {
				continue
			}
			files[path] = true
			for _, item := range d.items {
				all = append(all, located{path: path, diag: item})
			}
		}
	}
	if len(all) == 0 {
		return "No diagnostics in the files this session has had checked.", nil
	}
	sort.SliceStable(all, func(i, j int) bool {
		ri, rj := severityRank(all[i].diag.Severity), severityRank(all[j].diag.Severity)
		if ri != rj {
			return ri < rj
		}
		if all[i].path != all[j].path {
			return all[i].path < all[j].path
		}
		return all[i].diag.Range.Start.Line < all[j].diag.Range.Start.Line
	})

	var sb strings.Builder
	fmt.Fprintf(&sb, "%d %s across %d %s:", len(all), diagnosticNoun(len(all)), len(files), fileNoun(len(files)))
	shown := all
	if len(shown) > MaxDiagnostics {
		shown = shown[:MaxDiagnostics]
	}
	for _, e := range shown {
		sb.WriteString("\n" + m.diagnosticLine(e.path, e.diag))
	}
	if len(all) > len(shown) {
		fmt.Fprintf(&sb, "\n… and %d more (truncated at %d)", len(all)-len(shown), MaxDiagnostics)
	}
	return sb.String(), nil
}

// formatDiagnostics renders diagnostics errors-first, capped at
// MaxDiagnostics with an elision note.
func (m *Manager) formatDiagnostics(serverName, path string, items []Diagnostic) string {
	sorted := sortedBySeverity(items)
	var sb strings.Builder
	fmt.Fprintf(&sb, "Diagnostics (%s) for %s:", serverName, m.rel(path))
	shown := sorted
	if len(shown) > MaxDiagnostics {
		shown = shown[:MaxDiagnostics]
	}
	for _, d := range shown {
		sb.WriteString("\n" + m.diagnosticLine(path, d))
	}
	if len(sorted) > len(shown) {
		fmt.Fprintf(&sb, "\n… and %d more", len(sorted)-len(shown))
	}
	return sb.String()
}

// heldBlock renders a late answer. Its header is bracketed and tallied rather
// than prosed, because this block sits in front of a result about something
// else entirely: the reader has to be able to see at a glance which file it is
// about and whether it needs reading now.
func (m *Manager) heldBlock(path string, items []Diagnostic) string {
	sorted := sortedBySeverity(items)
	var sb strings.Builder
	fmt.Fprintf(&sb, "[diagnostics: %s — %s]", m.rel(path), severityTally(sorted))
	shown := sorted
	if len(shown) > MaxDiagnostics {
		shown = shown[:MaxDiagnostics]
	}
	for _, d := range shown {
		sb.WriteString("\n" + m.diagnosticLine(path, d))
	}
	if len(sorted) > len(shown) {
		fmt.Fprintf(&sb, "\n… and %d more", len(sorted)-len(shown))
	}
	return sb.String()
}

// diagnosticLine renders one diagnostic as a file:line:column reference. The
// message is collapsed onto one line: servers wrap long ones, and a wrapped
// message reads as several diagnostics.
func (m *Manager) diagnosticLine(path string, d Diagnostic) string {
	msg := strings.Join(strings.Fields(d.Message), " ")
	line := fmt.Sprintf("%s:%d:%d %s: %s", m.rel(path), d.Range.Start.Line+1, d.Range.Start.Character+1, severityLabel(d.Severity), msg)
	if d.Source != "" {
		line += fmt.Sprintf(" (%s)", d.Source)
	}
	return line
}

// sortedBySeverity copies items into errors-first order, keeping the server's
// own order within a severity.
func sortedBySeverity(items []Diagnostic) []Diagnostic {
	sorted := make([]Diagnostic, len(items))
	copy(sorted, items)
	sort.SliceStable(sorted, func(i, j int) bool {
		return severityRank(sorted[i].Severity) < severityRank(sorted[j].Severity)
	})
	return sorted
}

// severityTally counts diagnostics by severity, worst first — "2 errors, 1
// warning" — for a header that has to say how bad it is in a few words.
func severityTally(items []Diagnostic) string {
	counts := make(map[int]int, 4)
	for _, d := range items {
		rank := severityRank(d.Severity)
		// A severity outside the spec's range is labelled an error on its own
		// line, so the tally above those lines has to call it one too.
		if rank > 4 {
			rank = 1
		}
		counts[rank]++
	}
	var parts []string
	for rank := 1; rank <= 4; rank++ {
		n := counts[rank]
		if n == 0 {
			continue
		}
		parts = append(parts, fmt.Sprintf("%d %s", n, severityNoun(rank, n)))
	}
	if len(parts) == 0 {
		return "nothing"
	}
	return strings.Join(parts, ", ")
}

// severityNoun agrees a severity's label with its count. "info" is the one
// that does not take an s: it is already a mass noun, and "3 infos" reads as
// a typo in a header meant to be taken at a glance.
func severityNoun(rank, n int) string {
	label := severityLabel(rank)
	if n == 1 || rank == 3 {
		return label
	}
	return label + "s"
}

func diagnosticNoun(n int) string {
	if n == 1 {
		return "diagnostic"
	}
	return "diagnostics"
}

func fileNoun(n int) string {
	if n == 1 {
		return "file"
	}
	return "files"
}

// severityRank orders errors before warnings before the rest; an absent
// severity counts as an error, per the spec's guidance.
func severityRank(severity int) int {
	if severity <= 0 {
		return 1
	}
	return severity
}

func severityLabel(severity int) string {
	switch severity {
	case 2:
		return "warning"
	case 3:
		return "info"
	case 4:
		return "hint"
	default:
		return "error"
	}
}

// resolvePosition locates symbol on the 1-based line of path and returns the
// LSP position it stands at.
//
// Everything downstream is decided by this one position, and the model does
// not get to see it — it names a file, a line and some text, and reads an
// answer about whatever that resolved to. So the three ways of resolving it
// wrongly are refusals rather than guesses, each naming what to send instead:
//
//   - The file moved since the model read it, which makes the line number a
//     coordinate in a file that no longer exists.
//   - The text occurs only inside a longer name — Add inside AddMemory — and
//     the position lands on a symbol the model did not ask about. A wrong
//     definition is worse than no definition, because it is acted on.
//   - The text occurs more than once on the line, where picking the first is
//     picking silently: on `f := f.next` the two are different symbols with
//     different declarations.
//
// See docs/capabilities/coding-agent.md#six-questions-for-the-language-server.
func (m *Manager) resolvePosition(path string, line int, symbol string) (Position, error) {
	if err := tools.RefuseSecret(path); err != nil {
		return Position{}, err
	}
	data, err := readJudged(path)
	if err != nil {
		return Position{}, fmt.Errorf("cannot read file: %w", err)
	}
	if err := m.seen.StaleSinceRead(path, data); err != nil {
		return Position{}, err
	}
	lines := strings.Split(string(data), "\n")
	if line < 1 || line > len(lines) {
		return Position{}, fmt.Errorf("line %d is out of range (file has %d lines)", line, len(lines))
	}
	text := lines[line-1]
	starts := standaloneOccurrences(text, symbol)
	switch {
	case len(starts) == 0:
		if within := enclosingIdentifier(text, symbol); within != "" {
			return Position{}, fmt.Errorf("symbol %q appears on line %d only inside %q; ask about the identifier the line actually writes", symbol, line, within)
		}
		return Position{}, fmt.Errorf("symbol %q not found on line %d", symbol, line)
	case len(starts) > 1:
		cols := make([]string, len(starts))
		for i, at := range starts {
			cols[i] = strconv.Itoa(utf8.RuneCountInString(text[:at]) + 1)
		}
		return Position{}, fmt.Errorf("symbol %q occurs %d times on line %d, at columns %s; which one is meant decides the answer, so ask about a line where it appears once, or extend symbol with enough of the line around it to be unique",
			symbol, len(starts), line, strings.Join(cols, ", "))
	}
	return Position{Line: line - 1, Character: utf16Column(text, starts[0])}, nil
}

// standaloneOccurrences is every place symbol appears on the line as its own
// name rather than inside a longer one. The boundary is only required at an
// end that is itself part of an identifier, so a symbol the model spelled
// with punctuation around it — `foo(`, `.Bar` — is matched as written.
func standaloneOccurrences(text, symbol string) []int {
	// An empty needle is found at every offset and advances none of them, so
	// the walk below would not end. The tools refuse a blank symbol before
	// this, which is why the guard is a return and not an error.
	if symbol == "" {
		return nil
	}
	var starts []int
	for off := 0; ; {
		at := strings.Index(text[off:], symbol)
		if at < 0 {
			return starts
		}
		at += off
		if boundedLeft(text, symbol, at) && boundedRight(text, symbol, at+len(symbol)) {
			starts = append(starts, at)
		}
		off = at + len(symbol)
	}
}

func boundedLeft(text, symbol string, at int) bool {
	if r, _ := utf8.DecodeRuneInString(symbol); !identifierRune(r) {
		return true
	}
	before, size := utf8.DecodeLastRuneInString(text[:at])
	return size == 0 || !identifierRune(before)
}

func boundedRight(text, symbol string, end int) bool {
	if r, _ := utf8.DecodeLastRuneInString(symbol); !identifierRune(r) {
		return true
	}
	after, size := utf8.DecodeRuneInString(text[end:])
	return size == 0 || !identifierRune(after)
}

// identifierRune reports whether r can be part of a name. It is Go's rule
// plus the dollar, which is a name character in JavaScript, PHP and shell —
// the languages a server here is most likely to be indexing after Go, and the
// ones where dropping it would read $count and count as the same symbol.
func identifierRune(r rune) bool {
	return r == '_' || r == '$' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// enclosingIdentifier is the whole name symbol was found buried in, for the
// refusal that has to say what the line actually writes; "" when the text
// does not occur on the line at all.
func enclosingIdentifier(text, symbol string) string {
	if symbol == "" {
		return ""
	}
	at := strings.Index(text, symbol)
	if at < 0 {
		return ""
	}
	start, end := at, at+len(symbol)
	for start > 0 {
		r, size := utf8.DecodeLastRuneInString(text[:start])
		if !identifierRune(r) {
			break
		}
		start -= size
	}
	for end < len(text) {
		r, size := utf8.DecodeRuneInString(text[end:])
		if !identifierRune(r) {
			break
		}
		end += size
	}
	return text[start:end]
}

// Definition resolves symbol at the 1-based line of path to its definition
// locations, formatted as file:line references.
func (m *Manager) Definition(path string, line int, symbol string) (string, error) {
	return m.navigate(path, line, symbol, "definition")
}

// References resolves symbol at the 1-based line of path to its reference
// locations (declaration included), bounded at MaxReferences.
func (m *Manager) References(path string, line int, symbol string) (string, error) {
	return m.navigate(path, line, symbol, "references")
}

func (m *Manager) navigate(path string, line int, symbol string, kind string) (string, error) {
	path = m.abs(path)
	if err := tools.RefuseSecret(path); err != nil {
		return "", err
	}
	srv, name := m.serverFor(path)
	if srv == nil {
		return "", fmt.Errorf("no language server available for %s", filepath.Ext(path))
	}
	pos, err := m.resolvePosition(path, line, symbol)
	if err != nil {
		return "", err
	}
	var locs []Location
	if kind == "definition" {
		locs, err = srv.definition(path, pos)
	} else {
		locs, err = srv.references(path, pos)
	}
	if err != nil {
		return "", fmt.Errorf("%s %s failed: %w", name, kind, err)
	}
	if len(locs) == 0 {
		return fmt.Sprintf("No %s found for %q at %s:%d.", kind, symbol, m.rel(path), line), nil
	}

	truncated := 0
	if len(locs) > MaxReferences {
		truncated = len(locs) - MaxReferences
		locs = locs[:MaxReferences]
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "%d %s for %q:", len(locs)+truncated, kind, symbol)
	for _, loc := range locs {
		fmt.Fprintf(&sb, "\n%s:%d", m.rel(uriToPath(loc.URI)), loc.Range.Start.Line+1)
	}
	if truncated > 0 {
		fmt.Fprintf(&sb, "\n… and %d more (truncated at %d)", truncated, MaxReferences)
	}
	return sb.String(), nil
}

// symbolKinds names the kind numbers a symbol result carries. An unknown
// number renders as "symbol": a kind this client has not heard of comes from a
// newer spec, and a bare integer in an outline reads as a line number.
var symbolKinds = [...]string{
	1: "file", 2: "module", 3: "namespace", 4: "package", 5: "class",
	6: "method", 7: "property", 8: "field", 9: "constructor", 10: "enum",
	11: "interface", 12: "function", 13: "variable", 14: "constant",
	15: "string", 16: "number", 17: "boolean", 18: "array", 19: "object",
	20: "key", 21: "null", 22: "enum member", 23: "struct", 24: "event",
	25: "operator", 26: "type parameter",
}

// symbolNoun agrees a count with its noun, so a single hit does not read as
// "1 symbols".
func symbolNoun(n int) string {
	if n == 1 {
		return "symbol"
	}
	return "symbols"
}

func symbolKind(kind int) string {
	if kind > 0 && kind < len(symbolKinds) && symbolKinds[kind] != "" {
		return symbolKinds[kind]
	}
	return "symbol"
}

// WorkspaceSymbol searches the workspace's symbol index for query and returns
// the matches as bounded file:line references. It asks every started server
// that indexes symbols and merges what they say, since a match may live in any
// of the languages the checkout contains.
func (m *Manager) WorkspaceSymbol(ctx context.Context, query string) (string, error) {
	servers := m.symbolServers()
	if len(servers) == 0 {
		return "", fmt.Errorf("no language server here answers %s", WorkspaceSymbolToolName)
	}
	var found []symbol
	var failures []string
	for _, entry := range servers {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		syms, err := entry.srv.workspaceSymbol(query)
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", entry.name, err))
			continue
		}
		found = append(found, syms...)
	}
	if len(found) == 0 {
		// Every server failing is a broken tool; some failing while others
		// answered nothing is a query that matched nothing.
		if len(failures) == len(servers) {
			return "", fmt.Errorf("%s failed (%s)", WorkspaceSymbolToolName, strings.Join(failures, "; "))
		}
		return fmt.Sprintf("No symbols matching %q.", query), nil
	}

	total := len(found)
	truncated := 0
	if len(found) > MaxSymbols {
		truncated = total - MaxSymbols
		found = found[:MaxSymbols]
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "%d %s matching %q:", total, symbolNoun(total), query)
	for _, sym := range found {
		fmt.Fprintf(&sb, "\n%s:%d %s %s", m.rel(sym.Path), sym.Line, symbolKind(sym.Kind), sym.display())
	}
	if truncated > 0 {
		fmt.Fprintf(&sb, "\n… and %d more (truncated at %d)", truncated, MaxSymbols)
	}
	return sb.String(), nil
}

// DocumentSymbol returns the file's outline: every declaration in it with its
// kind and line, nested as the server nests it.
func (m *Manager) DocumentSymbol(path string) (string, error) {
	path = m.abs(path)
	if err := tools.RefuseSecret(path); err != nil {
		return "", err
	}
	srv, name := m.serverFor(path)
	if srv == nil {
		return "", fmt.Errorf("no language server available for %s", filepath.Ext(path))
	}
	if !srv.caps.documentSymbol {
		return "", fmt.Errorf("%s does not answer %s", name, DocumentSymbolToolName)
	}
	syms, err := srv.documentSymbol(path)
	if err != nil {
		return "", fmt.Errorf("%s %s failed: %w", name, DocumentSymbolToolName, err)
	}
	if len(syms) == 0 {
		return fmt.Sprintf("No symbols in %s.", m.rel(path)), nil
	}

	total := len(syms)
	truncated := 0
	if len(syms) > MaxSymbols {
		truncated = total - MaxSymbols
		syms = syms[:MaxSymbols]
	}
	// Every line is in the file the header names, so the lines carry the line
	// number alone: repeating the path on each one costs most of what an
	// outline saves over reading the file.
	var sb strings.Builder
	fmt.Fprintf(&sb, "Outline of %s (%d %s):", m.rel(path), total, symbolNoun(total))
	for _, sym := range syms {
		fmt.Fprintf(&sb, "\n%d %s%s %s", sym.Line, strings.Repeat("  ", sym.Depth), symbolKind(sym.Kind), sym.display())
	}
	if truncated > 0 {
		fmt.Fprintf(&sb, "\n… and %d more (truncated at %d)", truncated, MaxSymbols)
	}
	return sb.String(), nil
}

// Hover returns the type, signature and documentation of symbol at the 1-based
// line of path, flattened out of the server's markdown and bounded by lines.
func (m *Manager) Hover(path string, line int, name string) (string, error) {
	path = m.abs(path)
	if err := tools.RefuseSecret(path); err != nil {
		return "", err
	}
	srv, serverName := m.serverFor(path)
	if srv == nil {
		return "", fmt.Errorf("no language server available for %s", filepath.Ext(path))
	}
	if !srv.caps.hover {
		return "", fmt.Errorf("%s does not answer %s", serverName, HoverToolName)
	}
	pos, err := m.resolvePosition(path, line, name)
	if err != nil {
		return "", err
	}
	text, err := srv.hover(path, pos)
	if err != nil {
		return "", fmt.Errorf("%s %s failed: %w", serverName, HoverToolName, err)
	}
	if strings.TrimSpace(text) == "" {
		return fmt.Sprintf("No hover information for %q at %s:%d.", name, m.rel(path), line), nil
	}

	lines := strings.Split(text, "\n")
	truncated := 0
	if len(lines) > MaxHoverLines {
		truncated = len(lines) - MaxHoverLines
		lines = lines[:MaxHoverLines]
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s:%d %s\n%s", m.rel(path), line, name, strings.Join(lines, "\n"))
	if truncated > 0 {
		fmt.Fprintf(&sb, "\n… and %d more lines (truncated at %d)", truncated, MaxHoverLines)
	}
	return sb.String(), nil
}

// Shutdown stops every started server, each bounded by shutdownTimeout; it is
// safe to call more than once.
func (m *Manager) Shutdown() {
	var wg sync.WaitGroup
	m.mu.Lock()
	servers := make([]*managedServer, 0, len(m.servers))
	for _, ms := range m.servers {
		servers = append(servers, ms)
	}
	m.mu.Unlock()
	for _, ms := range servers {
		// Mark never-started specs as done so nothing starts after Shutdown.
		ms.once.Do(func() { ms.err = fmt.Errorf("lsp manager shut down") })
		if ms.srv == nil {
			continue
		}
		wg.Add(1)
		go func(s *server) {
			defer wg.Done()
			s.shutdown(shutdownTimeout)
		}(ms.srv)
	}
	wg.Wait()
	// Cleared after the servers are down rather than before: an open question
	// can never be answered once they are gone, and one dropped while a start
	// was still in flight would leave the answer to it in place.
	m.mu.Lock()
	clear(m.held)
	m.running = nil
	m.mu.Unlock()
}
