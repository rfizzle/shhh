package cli

// MCP servers: the catalog a session reads, the connect that turns it into
// tools, and the surfaces that show what happened. `shhh mcp` is the doctor
// screen re-cut over servers — a connect is a check, with the same seven
// fields and the fix on the row that failed — and `/mcp` is the same
// listing as text inside a session. Trusting a project server is the one
// thing either surface changes, and it asks first
// (docs/capabilities/mcp.md#a-checkout-cannot-start-a-process).

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rfizzle/shhh/internal/cli/doctor"

	"github.com/charmbracelet/x/term"
	"github.com/rfizzle/agentcore/secret"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/cli/report"
	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/mcp"
	"github.com/rfizzle/shhh/internal/project"
	"github.com/rfizzle/shhh/internal/prompt"
	"github.com/rfizzle/shhh/internal/storage"
	"github.com/rfizzle/shhh/internal/trust"
	"github.com/rfizzle/shhh/internal/ui/chat"
	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/spf13/cobra"
)

// mcpDefinitions turns the config file's servers into definitions.
func mcpDefinitions(cfg config.Config) []mcp.Definition {
	names := make([]string, 0, len(cfg.MCP.Servers))
	for name := range cfg.MCP.Servers {
		names = append(names, name)
	}
	sort.Strings(names)
	defs := make([]mcp.Definition, 0, len(names))
	for _, name := range names {
		s := cfg.MCP.Servers[name]
		d := mcp.Definition{
			Name: name, Scope: mcp.ScopeUser, Source: config.WritePath(),
			Command: s.Command, Args: s.Args, Env: s.Env,
			URL: s.URL, Headers: s.Headers, Tools: s.Tools,
			ReadOnly: s.ReadOnly, Disabled: s.Disabled,
		}
		d.Transport = mcp.TransportFor(s.Type, s.Command, s.URL)
		if s.TimeoutSeconds > 0 {
			d.Timeout = time.Duration(s.TimeoutSeconds) * time.Second
		}
		if s.CallTimeoutSeconds > 0 {
			d.CallTimeout = time.Duration(s.CallTimeoutSeconds) * time.Second
		}
		defs = append(defs, d)
	}
	return defs
}

// loadMCPCatalog is every server a session opened here can see.
func loadMCPCatalog(cfg config.Config) *mcp.Catalog {
	var dirs []string
	for _, p := range config.Paths() {
		dirs = append(dirs, filepath.Dir(p))
	}
	return mcp.Discover(mcpRoot(), mcpDefinitions(cfg), dirs)
}

// mcpRoot is the checkout root a project server is defined under: the one
// the trust answer is keyed on, so the files read are the files it digested.
// Only a marked checkout carries project servers: a directory nothing marks
// would read a catalog out of wherever the session was opened.
func mcpRoot() string {
	dir := workingDir()
	if dir == "" {
		return ""
	}
	if root, found := project.RootFound(dir); found {
		return root
	}
	return ""
}

// mcpOptions are a session's connect options: the checkout's standing, the
// timeout the config sets, and the mask a stdio server's environment is
// built through. The trust is the whole checkout's rather than this
// server's, so a definition file the person has not read is one answer
// away from starting and not one per server
// (docs/capabilities/mcp.md#a-checkout-cannot-start-a-process).
//
// The mask is resolved here rather than in the mcp package for the reason
// the runner's is resolved in secrets.go: the package that starts the
// process is told what to withhold and never asks the configuration what it
// wants (docs/capabilities/mcp.md#a-server-sees-the-masked-environment).
func mcpOptions(cfg config.Config, readOnlyOnly bool) mcp.Options {
	t := projectTrust()
	opts := mcp.Options{
		Project:      mcp.ProjectTrust{Granted: t.Loads(trust.KindServers)},
		ReadOnlyOnly: readOnlyOnly,
	}
	if cfg.MCPEnvMaskEnabled() {
		opts.EnvMask = secret.MaskedEnvName
	}
	if cfg.MCP.StartupTimeoutSeconds > 0 {
		opts.Timeout = time.Duration(cfg.MCP.StartupTimeoutSeconds) * time.Second
	}
	if cfg.MCP.CallTimeoutSeconds > 0 {
		opts.CallTimeout = time.Duration(cfg.MCP.CallTimeoutSeconds) * time.Second
	}
	return opts
}

// openMCP connects a session's servers: waiting for every connect where
// wait is set, and starting them in the background where it is not. Nil
// when nothing is defined or the section is disabled, so the session
// registers nothing and the prompt says nothing — a toolset with no tools
// is not a thing to describe.
func openMCP(ctx context.Context, cfg config.Config, readOnlyOnly, wait bool) (*mcp.Toolset, *mcp.Catalog) {
	if cfg.MCP.Disabled {
		return nil, nil
	}
	cat := loadMCPCatalog(cfg)
	if cat.Len() == 0 && len(cat.Diagnostics) == 0 {
		return nil, nil
	}
	mcp.SetVersion(version)
	return connectMCP(ctx, cat, mcpOptions(cfg, readOnlyOnly), wait), cat
}

// connectMCP is openMCP over a catalog already read. Each server's connect
// is a startup phase of its own: one slow server is the usual cause of a
// slow start, and a sum would hide which.
func connectMCP(ctx context.Context, cat *mcp.Catalog, opts mcp.Options, wait bool) *mcp.Toolset {
	opts.Observe = serverStartup(startupFrom(ctx))
	if wait {
		return mcp.Connect(ctx, cat, opts)
	}
	return mcp.Start(ctx, cat, opts)
}

// mcpStartupNotes are the lines a session prints before it starts: every
// server that did not connect, and why, so a missing tool is never a
// silent one, and a server that connected but took long enough to be felt
// (mcpSlowConnectNote). Nothing for a server that connected promptly — the prompt block and
// /mcp carry those — and nothing for one still starting, whose outcome is
// a line at the turn boundary after it ends (mcpJoinNotes).
func mcpStartupNotes(ts *mcp.Toolset, cat *mcp.Catalog) []string {
	var out []string
	if cat != nil {
		for _, d := range cat.Diagnostics {
			out = append(out, "mcp: "+d)
		}
	}
	if ts == nil {
		return out
	}
	for _, r := range ts.Reports() {
		if note := mcpSlowConnectNote(r); note != "" {
			out = append(out, note)
		}
		switch r.Status {
		case mcp.StatusConnected, mcp.StatusDisabled, mcp.StatusExcluded, mcp.StatusStarting:
			continue
		}
		out = append(out, "mcp: "+r.Definition.Name+": "+mcpOutcome(r)+" — "+mcpConsequence(r))
	}
	return out
}

// mcpSlowConnect is how long a connect may take before it is said. A server
// that answers inside it costs a start nothing worth a line; past it, the
// person is waiting on that server before every prompt.
const mcpSlowConnect = 5 * time.Second

// mcpSlowConnectNote is the line for a connect that succeeded but took longer
// than mcpSlowConnect: the server, its time and the keys that bound it, so
// the cost is said when it is paid and not found in a table later. It reads
// only a settled report, so any surface that has one can say it, whenever it
// has one (docs/capabilities/mcp.md#a-slow-connect-is-said-when-it-is-paid).
// Empty for every other report.
func mcpSlowConnectNote(r mcp.Report) string {
	if r.Status != mcp.StatusConnected || r.Took <= mcpSlowConnect {
		return ""
	}
	return fmt.Sprintf("mcp: %s: connected in %s of its %s bound — set `mcp.startup_timeout_seconds`, or `timeout_seconds` under `[mcp.servers.%s]`",
		r.Definition.Name, r.Took.Round(100*time.Millisecond), r.Definition.StartupTimeout(), r.Definition.Name)
}

// mcpOutcome is the right-hand word for a report: what became of it.
func mcpOutcome(r mcp.Report) string {
	switch r.Status {
	case mcp.StatusConnected:
		return mcpOffering(r.Server)
	case mcp.StatusFailed:
		return "failed"
	case mcp.StatusDisabled:
		return "disabled"
	case mcp.StatusUntrusted:
		return "untrusted"
	case mcp.StatusMissingEnv:
		return "unset: " + strings.Join(r.Missing, ", ")
	case mcp.StatusExcluded:
		return "not read-only"
	case mcp.StatusStarting:
		return components.ToolSourceWord(components.ToolSourceStarting)
	}
	return string(r.Status)
}

// mcpOffering is what a connected server brought, in the outcome column's
// one line: its tools, and the prompts and resources beside them when it has
// any. A server with no tools and three prompts reads as empty without
// this, which is the failure the field exists to prevent.
//
// The count is the tools this session registered, and the ones a definition
// left out are said beside it rather than dropped: a person who wrote a
// selection is owed the size of what they are not carrying, and a person
// who mistyped one name sees the whole catalog sitting outside the session
// (docs/capabilities/mcp.md#a-large-server-is-taken-in-part).
func mcpOffering(s *mcp.Server) string {
	registered := len(s.RegisteredTools())
	parts := []string{countOf(registered, "tool", "tools")}
	if n := len(s.Tools) - registered; n > 0 {
		parts = append(parts, fmt.Sprintf("%d not registered", n))
	}
	if n := len(s.Prompts); n > 0 {
		parts = append(parts, countOf(n, "prompt", "prompts"))
	}
	if n := len(s.Resources); n > 0 {
		parts = append(parts, countOf(n, "resource", "resources"))
	}
	return strings.Join(parts, ", ")
}

// mcpToolSources is the session's servers as the chat surface names them:
// the five states the rail draws a glyph for, each with the detail the
// listing's outcome column already carries. A failure is the one report whose
// outcome word is the state itself, so its detail is why it failed. It is
// one read of the reports, so a connect that ends while the rows are built
// cannot leave two of them disagreeing about the moment they describe.
func mcpToolSources(ts *mcp.Toolset) []components.InspectorToolSource {
	if ts == nil {
		return nil
	}
	return mcpSourcesOf(ts.Reports())
}

// mcpSourcesOf is mcpToolSources over reports already read.
func mcpSourcesOf(reps []mcp.Report) []components.InspectorToolSource {
	out := make([]components.InspectorToolSource, 0, len(reps))
	for _, r := range reps {
		src := components.InspectorToolSource{Name: r.Definition.Name, Note: mcpOutcome(r)}
		switch r.Status {
		case mcp.StatusConnected:
			src.State = components.ToolSourceUp
			// A server that answered the handshake and then died is drawn
			// as the failure it now is. The report is left alone: it is what
			// the connect found, and the server itself is the one thing that
			// knows it has gone
			// (docs/capabilities/mcp.md#a-server-that-dies-is-noticed).
			if why := r.Server.Dead(); why != "" {
				src.State, src.Note = components.ToolSourceFailed, mcpDeadNote
			}
		case mcp.StatusStarting:
			// The note is the seconds since the connect began, which only
			// the surface drawing it can count: it reads its own clock at
			// each paint.
			src.State, src.Note, src.Since = components.ToolSourceStarting, "", r.Began
		case mcp.StatusFailed:
			src.State, src.Note = components.ToolSourceFailed, mcpFailReason(r)
		case mcp.StatusDisabled:
			src.State, src.Note = components.ToolSourceOff, ""
		case mcp.StatusExcluded:
			src.State = components.ToolSourceOff
		default:
			src.State = components.ToolSourceBlocked
		}
		out = append(out, src)
	}
	return out
}

// safetyServers is /safety's reading of the servers: the rail's own reading
// of each, beside the person's read-only word for it, which is the one fact
// that decides whether its calls ask. It reads the reports again on every
// call, so a server that died since the start is read as dead. Nil is a
// session with no servers.
func safetyServers(ts *mcp.Toolset) func() []chat.SafetyServer {
	if ts == nil {
		return nil
	}
	return func() []chat.SafetyServer {
		reps := ts.Reports()
		sources := mcpSourcesOf(reps)
		out := make([]chat.SafetyServer, 0, len(sources))
		for i, src := range sources {
			status := src.Note
			switch {
			case src.State == components.ToolSourceStarting:
				status = components.ToolSourceWord(src.State)
			case src.State == components.ToolSourceFailed && status != mcpDeadNote:
				status = "failed: " + status
			}
			out = append(out, chat.SafetyServer{
				Name: src.Name, ReadOnly: reps[i].Definition.ReadOnly, Status: status,
			})
		}
		return out
	}
}

// mcpFailReason is why a connect failed, in the few words a row has: the
// bound running out is the one reason worth a word of its own, since what
// fixes it is a number and not the server.
func mcpFailReason(r mcp.Report) string {
	if r.TimedOut {
		return "timeout"
	}
	return firstLine(r.Error)
}

// mcpBoundKey is the key that sets the bound a starting server has: the
// session's own where it set it, else the one under the server's table.
func mcpBoundKey(r mcp.Report) string {
	if r.BoundBySession {
		return "mcp.startup_timeout_seconds"
	}
	return "timeout_seconds"
}

// mcpJoinReason is mcpFailReason for the transcript, where a reader has
// nowhere to click: a bound that ran out carries the bound and the key that
// raises it, as the fix line on /mcp's row does.
func mcpJoinReason(r mcp.Report) string {
	if r.TimedOut && r.Bound > 0 {
		return "no answer within " + components.FormatElapsed(r.Bound) + " — " + mcpBoundKey(r)
	}
	return mcpFailReason(r)
}

// mcpJoinNotes are the lines a session owes the reader at the turn boundary
// that took connects which ended since the last one, in the shape of the
// death note: a server that answered joins the model's tools from this turn,
// and one that did not start says so here, since nothing printed it before
// the screen opened (docs/capabilities/mcp.md#a-server-that-did-not-answer-is-a-row).
func mcpJoinNotes(settled []mcp.Report) []string {
	out := make([]string, 0, len(settled))
	for _, r := range settled {
		switch r.Status {
		case mcp.StatusConnected:
			n := len(r.Server.RegisteredTools())
			out = append(out, "mcp: "+r.Definition.Name+": up — "+countOf(n, "tool", "tools")+", from this turn")
		case mcp.StatusFailed:
			out = append(out, "mcp: "+r.Definition.Name+": did not start ("+mcpJoinReason(r)+") — "+mcpConsequence(r))
		}
	}
	return out
}

// mcpDeadNote is the rail's word for a server that stopped answering. It is
// the state rather than the reason because the reason is a transport's, and
// what the reader of a four-row block needs is that the tools have gone.
const mcpDeadNote = "stopped answering"

// mcpDeathNotes are the lines a session owes the reader about servers that
// died since the last round boundary, in the shape mcpStartupNotes uses for
// one that never started: what became of it, then what it costs. Draining
// is the toolset's, so a note appears at the boundary after the death and
// not at every boundary after that.
func mcpDeathNotes(deaths []mcp.Death) []string {
	if len(deaths) == 0 {
		return nil
	}
	out := make([]string, 0, len(deaths))
	for _, d := range deaths {
		out = append(out, "mcp: "+d.Name+": "+mcpDeadNote+" ("+firstLine(d.Reason)+") — its tools are not in this session any more")
	}
	return out
}

// mcpTurnBoundary is what a driver with no rail does with its servers at a
// turn boundary: take whatever they have re-listed, and say what died since
// the last one on the stream a headless run's other diagnostics go to. It is
// the pair of halves the TUI does at a submitted line, in the one place both
// drivers can call — without the second half a run whose server went is left
// to infer that from a tool result, which is the one place it is not said.
func mcpTurnBoundary(ts *mcp.Toolset) {
	if !ts.Refresh() {
		return
	}
	for _, note := range mcpDeathNotes(ts.Deaths()) {
		_ = report.Fprintln(os.Stderr, report.Row{State: report.Warn, Subject: note})
	}
}

// firstLine bounds a note to the row it will be drawn in: a server's error can
// be a paragraph, and the rail has one line for it.
func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return strings.TrimSpace(s)
}

// mcpConsequence is what a report that is not a connect costs the reader,
// in the words of the surface they will meet it on.
func mcpConsequence(r mcp.Report) string {
	switch r.Status {
	case mcp.StatusFailed:
		return "its tools are not in this session"
	case mcp.StatusDisabled:
		return "its tools are not in any session until it is enabled"
	case mcp.StatusUntrusted:
		return "a project server does not start until you trust the checkout"
	case mcp.StatusMissingEnv:
		return "its tools are not in this session until the variable is set"
	case mcp.StatusExcluded:
		return "a conversation connects only servers marked read-only"
	case mcp.StatusStarting:
		return "its tools are not in this session yet; they join at the first turn after it answers"
	}
	return ""
}

// mcpFix is what would make a report connect, as the lines a fix key
// reveals.
func mcpFix(r mcp.Report, root string) []string {
	d := r.Definition
	switch r.Status {
	case mcp.StatusFailed:
		lines := []string{"the server's own output is above; check the command or the url", "shhh mcp show " + d.Name + " connects it alone and prints what it says"}
		return lines
	case mcp.StatusDisabled:
		if d.Scope == mcp.ScopeUser && strings.HasSuffix(d.Source, ".toml") {
			return []string{"[mcp.servers." + d.Name + "]", "disabled = false"}
		}
		return []string{"in " + d.Source + ": set \"disabled\": false"}
	case mcp.StatusUntrusted:
		return []string{"shhh mcp show " + d.Name + "   # what it is, before you trust the checkout", "shhh trust   # or [a] on this row"}
	case mcp.StatusMissingEnv:
		var lines []string
		for _, name := range r.Missing {
			lines = append(lines, "export "+name+"=...")
		}
		return lines
	case mcp.StatusExcluded:
		if d.Scope == mcp.ScopeProject {
			return []string{"read-only is your word, not the checkout's: define the server under another name in your own config with read_only = true"}
		}
		return []string{"[mcp.servers." + d.Name + "]", "read_only = true   # only if nothing it does needs an answer"}
	case mcp.StatusStarting:
		// Nothing a person can do yet: the line says when it stops being a
		// question, and which key the bound it is waiting out came from.
		return []string{"nothing yet: it has until " + components.FormatElapsed(r.Bound) + " (" + mcpBoundKey(r) +
			") to answer, and reads error if it does not"}
	}
	return nil
}

// mcpDetail is the dim half of the target field: transport target, scope,
// and the read-only mark.
func mcpDetail(d mcp.Definition) string {
	parts := []string{d.Target()}
	if d.Scope == mcp.ScopeProject {
		parts = append(parts, "project")
	}
	if d.ReadOnly {
		parts = append(parts, "read-only")
	}
	return strings.Join(parts, " · ")
}

// mcpListing is the /mcp answer and the text `shhh mcp --table` falls
// back to: every server with what became of it, the tools of the ones that
// connected, then the diagnostics.
func mcpListing(ts *mcp.Toolset, cat *mcp.Catalog, root string) string {
	return mcpListingReport(ts, cat, root).String()
}

// mcpListingReport is that listing as a report. A server that would not start
// carries its consequence and its fix on the lines under its own row, the way
// a doctor check does, rather than as a second block after the table.
func mcpListingReport(ts *mcp.Toolset, cat *mcp.Catalog, root string) report.Report {
	r := report.Report{Title: "shhh mcp"}
	if cat != nil {
		for _, d := range cat.Diagnostics {
			r.Notes = append(r.Notes, report.Note{State: report.Fail, Text: d})
		}
	}
	reps := ts.Reports()
	if len(reps) == 0 {
		// The way out is a command rather than a path, so a narrow terminal
		// cannot clip away the thing the reader came here to be told; the
		// files it writes to go on the lines under it.
		empty := report.Empty("no MCP servers defined", "shhh mcp add <name> -- <command>")
		empty.Body = []string{
			config.WritePath() + " under [mcp.servers.<name>]",
			mcp.JSONFileName + " beside it, or .shhh/mcp.json in the project",
		}
		r.Sections = append(r.Sections, report.Section{Rows: []report.Row{empty}})
		return r
	}

	servers := report.Section{Header: "SERVERS", NameWidth: doctor.NameWidth}
	tools := report.Section{Header: "TOOLS"}
	// Prompts and resources are sections of their own rather than more rows
	// under TOOLS: they are reached differently — one is typed, one is read
	// — and a reader scanning for what they can type should not have to
	// filter a tool list to find it.
	prompts := report.Section{Header: "PROMPTS"}
	resources := report.Section{Header: "RESOURCES"}
	connected := 0
	for _, rep := range reps {
		row, up := mcpServerRow(rep, root)
		servers.Rows = append(servers.Rows, row)
		if rep.Status != mcp.StatusConnected {
			continue
		}
		if up {
			connected++
		}
		// The tools of this session and not of that server: a definition
		// that named its tools left the rest outside, and a listing that
		// answers "what can I call" must not print them
		// (docs/capabilities/mcp.md#a-large-server-is-taken-in-part).
		for _, t := range rep.Server.RegisteredTools() {
			tool := report.Row{State: report.Pass, Name: rep.Definition.Name, Subject: t.Name}
			if t.ReadOnlyHint {
				tool.Detail = "says read-only"
			}
			tools.Rows = append(tools.Rows, tool)
		}
		for _, p := range rep.Server.Prompts {
			prompts.Rows = append(prompts.Rows, report.Row{
				State: report.Pass, Name: rep.Definition.Name,
				Subject: "/" + p.Name, Detail: mcpPromptDetail(p),
			})
		}
		for _, res := range rep.Server.Resources {
			resources.Rows = append(resources.Rows, report.Row{
				State: report.Pass, Name: rep.Definition.Name,
				Subject: res.URI, Detail: firstLine(res.Description),
			})
		}
	}
	r.Subject = countOf(len(reps), "server", "servers")
	r.Sections = []report.Section{servers}
	for _, section := range []report.Section{tools, prompts, resources} {
		if len(section.Rows) > 0 {
			r.Sections = append(r.Sections, section)
		}
	}
	r.Tally = countOf(connected, "server", "servers") + " connected; a server marked read-only " +
		"runs without asking, every other server's calls ask like a command"
	return r
}

// mcpServerRow is one server as the listing reads it: the row, what not
// connecting costs and what would fix it, and whether it is up now. The tools
// screen reads a server's words from here too, so the two say one thing.
func mcpServerRow(rep mcp.Report, root string) (report.Row, bool) {
	row := report.Row{
		State:   report.StateOf(mcpState(rep.Status)),
		Name:    rep.Definition.Name,
		Subject: mcpDetail(rep.Definition),
		Outcome: mcpOutcome(rep),
	}
	if rep.Status != mcp.StatusConnected {
		row.Consequence = mcpConsequence(rep)
		row.Fix = mcpFix(rep, root)
		if rep.Error != "" {
			row.Fix = append(strings.Split(rep.Error, "\n"), row.Fix...)
		}
		return row, false
	}
	row.Detail = mcpOffering(rep.Server)
	// A server that answered the handshake and then went is a connect in the
	// report and a failure to the reader, who is looking at this to find out
	// what they can still call. Its tools stay listed because the model still
	// has their names; what they answer with now is this row.
	if why := rep.Server.Dead(); why != "" {
		row.State, row.Outcome = report.Fail, mcpDeadNote
		row.Consequence = "its tools are not in this session any more"
		row.Fix = []string{firstLine(why), "start a new session to reach it again"}
		return row, false
	}
	return row, true
}

// mcpPromptDetail is what a prompt's row says beside its command: how it is
// typed, or — for a prompt that takes nothing, where there is no usage to
// print — what it is for.
func mcpPromptDetail(p mcp.Prompt) string {
	if usage := p.Usage(); usage != "" {
		return usage
	}
	return p.Description
}

func mcpState(s mcp.Status) components.DoctorState {
	switch s {
	case mcp.StatusConnected:
		return components.DoctorPassed
	case mcp.StatusFailed:
		return components.DoctorFailed
	case mcp.StatusDisabled, mcp.StatusExcluded:
		return components.DoctorSkipped
	case mcp.StatusStarting:
		return components.DoctorRunning
	}
	return components.DoctorWarned
}

// mcpManager backs /mcp in a session: the listing, and a pointer to the one
// place trust is answered now. A server is no longer trusted by name — the
// checkout is — so `/mcp trust <name>` would either lie about what it did or
// grant four other kinds of thing under a server's name.
func mcpManager(ts *mcp.Toolset, cat *mcp.Catalog) func(args []string) string {
	root := mcpRoot()
	return func(args []string) string {
		if len(args) == 0 {
			return mcpListing(ts, cat, root)
		}
		switch args[0] {
		case "trust", "distrust":
			return "trust is the checkout's, not one server's: /trust answers for its servers, skills, agent profiles and quality suites together"
		}
		return "usage: /mcp"
	}
}

// mcpProbes is `shhh mcp` as doctor probes: one per server, each a connect
// and a tool listing, then closed — the screen is a reading, not a
// session. The verb field is the transport, which is a closed vocabulary
// of three words and fits the column; the server's name leads the target.
//
// The runner is sequential and a dead server costs its whole timeout, so
// every dial is started when the probes are built and each probe waits for
// its own: five unreachable servers cost one timeout, not five. A re-run
// dials again.
func mcpProbes(ctx context.Context, cat *mcp.Catalog, db *storage.DB, cfg config.Config) []doctor.Probe {
	root := mcpRoot()
	dial := func(def mcp.Definition) <-chan mcp.Report {
		ch := make(chan mcp.Report, 1)
		go func() {
			ts := mcp.Connect(ctx, &mcp.Catalog{Servers: []mcp.Definition{def}}, mcpOptions(cfg, false))
			ts.Close()
			ch <- ts.Reports()[0]
		}()
		return ch
	}
	probes := make([]doctor.Probe, 0, cat.Len())
	for _, def := range cat.Servers {
		def := def
		pending := dial(def)
		probes = append(probes, doctor.Probe{
			Name:   string(def.Transport),
			Queued: def.Name + " · " + def.Target(),
			Run: func(context.Context, config.Config) doctor.Finding {
				if pending == nil {
					pending = dial(def)
				}
				r := <-pending
				pending = nil
				return mcpFinding(r, root, db)
			},
		})
	}
	return probes
}

// mcpFinding is the reading of one report: the row, its consequence, its
// fix, and — for a project server waiting on the person — the offer.
func mcpFinding(r mcp.Report, root string, db *storage.DB) doctor.Finding {
	d := r.Definition
	f := doctor.Finding{
		Subject: d.Name, Detail: mcpDetail(d),
		Outcome: mcpOutcome(r), State: mcpState(r.Status),
		Consequence: mcpConsequence(r),
	}
	if r.Status == mcp.StatusConnected {
		if lines := mcpOffered(r.Server); len(lines) > 0 {
			f.Fix = lines
			f.FixLabel = "list what it offers"
		}
		if title := r.Server.Info.Name; title != "" && !strings.EqualFold(title, d.Name) {
			f.Detail += " · " + title
			if r.Server.Info.Version != "" {
				f.Detail += " " + r.Server.Info.Version
			}
		}
		return f
	}
	f.Fix = mcpFix(r, root)
	if r.Error != "" {
		f.Fix = append(strings.Split(r.Error, "\n"), f.Fix...)
	}
	if len(f.Fix) > 0 {
		f.FixLabel = fmt.Sprintf("show the %s", countOf(len(f.Fix), "line", "lines"))
	}
	if r.Status == mcp.StatusUntrusted && db != nil && root != "" {
		t := projectTrust()
		f.Action = "trust this checkout"
		f.ActionPrompt = mcpTrustPrompt(t, d)
		f.Apply = func() ([]string, error) {
			row, err := setProjectTrust(db, t, true)
			if err != nil {
				return nil, err
			}
			return []string{trustLine(row)}, nil
		}
	}
	return f
}

// mcpTrustPrompt is the question put before a project server's checkout is
// trusted: what that one server would run, and that the answer covers the
// rest of what the checkout declares. The `shhh mcp` row and the session's
// tools screen both ask it.
func mcpTrustPrompt(t trust.Trust, d mcp.Definition) string {
	return "Trust " + shortPath(t.Root) + "? " + d.Name + " starts from " + d.Source +
		" and runs " + d.Target() + " as you, along with everything else the checkout declares."
}

// mcpOffered is what one connected server holds, as the lines a fix key
// reveals: the tools by their remote names, the prompts as the commands
// they became, and the resources by uri. Three labelled lines rather than
// one run-on list, because the three are reached three different ways —
// and the tools a definition left out get a fourth, since a reader looking
// for a name that is not working needs to see it under the label that says
// why (docs/capabilities/mcp.md#a-large-server-is-taken-in-part).
func mcpOffered(s *mcp.Server) []string {
	var lines []string
	if len(s.Tools) > 0 {
		var registered, rest []string
		for _, t := range s.Tools {
			if s.Definition.Registers(t.Remote) {
				registered = append(registered, t.Remote)
				continue
			}
			rest = append(rest, t.Remote)
		}
		if len(registered) > 0 {
			lines = append(lines, "tools: "+strings.Join(registered, ", "))
		}
		if len(rest) > 0 {
			lines = append(lines, "not registered: "+strings.Join(rest, ", "))
		}
	}
	if len(s.Prompts) > 0 {
		names := make([]string, 0, len(s.Prompts))
		for _, p := range s.Prompts {
			names = append(names, "/"+p.Name)
		}
		lines = append(lines, "prompts: "+strings.Join(names, ", "))
	}
	if len(s.Resources) > 0 {
		names := make([]string, 0, len(s.Resources))
		for _, r := range s.Resources {
			names = append(names, r.URI)
		}
		lines = append(lines, "resources: "+strings.Join(names, ", "))
	}
	return lines
}

func newMCPCmd() *cobra.Command {
	var table bool
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Connect each MCP server a session here would use, and report it",
		Long: "Read every MCP server definition visible from the current directory — your config file, mcp.json beside it, " +
			"and the project's .shhh/mcp.json or .mcp.json — connect each one, and report it as a row: what it reaches, " +
			"how many tools it offers, and, for one that did not connect, why and what would fix it. " +
			"A project server does not start until you trust the checkout it came with; [a] on its row, or `shhh trust`, does that.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := ConfigFrom(cmd.Context())
			cat := loadMCPCatalog(cfg)
			db, _ := openStore()
			if db != nil {
				defer db.Close()
			}
			mcp.SetVersion(version)
			if cat.Len() == 0 {
				return report.Fprint(cmd.OutOrStdout(), mcpListingReport(nil, cat, mcpRoot()))
			}
			probes := mcpProbes(cmd.Context(), cat, db, cfg)
			if table || !term.IsTerminal(os.Stdout.Fd()) {
				checks := doctor.RunChecks(cmd.Context(), cfg, probes)
				r := doctor.ReportOf("shhh mcp", "server", "servers", checks)
				// A definition that would not load is a note on the report
				// rather than a line printed after it: the same voice as the
				// rows, which is the whole point of there being one shape.
				for _, d := range cat.Diagnostics {
					r.Notes = append(r.Notes, report.Note{State: report.Warn, Text: d})
				}
				return report.Fprint(cmd.OutOrStdout(), r)
			}
			return runDoctorScreenTitled(cfg, probes, "shhh mcp", [2]string{"server", "servers"})
		},
	}
	cmd.Flags().BoolVar(&table, "table", false, "print the report as text instead of the surface")

	cmd.AddCommand(&cobra.Command{
		Use:   "show <name>",
		Short: "Connect one server alone and print what it says and offers",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := ConfigFrom(cmd.Context())
			cat := loadMCPCatalog(cfg)
			d, ok := cat.Find(args[0])
			if !ok {
				return fmt.Errorf("no server named %q; `shhh mcp` lists them", args[0])
			}
			db, _ := openStore()
			if db != nil {
				defer db.Close()
			}
			mcp.SetVersion(version)
			ts := mcp.Connect(cmd.Context(), &mcp.Catalog{Servers: []mcp.Definition{d}}, mcpOptions(cfg, false))
			defer ts.Close()
			fmt.Fprintln(cmd.OutOrStdout(), mcpShow(ts.Reports()[0], mcpRoot()))
			return nil
		},
	})

	cmd.AddCommand(newMCPAddCmd())
	cmd.AddCommand(&cobra.Command{
		Use:   "remove <name>",
		Short: "Remove a server from your config file",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := ConfigFrom(cmd.Context())
			if _, ok := cfg.MCP.Servers[args[0]]; !ok {
				if d, found := loadMCPCatalog(cfg).Find(args[0]); found {
					return fmt.Errorf("%s is defined in %s, not in the config file; edit that file", args[0], d.Source)
				}
				return fmt.Errorf("no server named %q in %s", args[0], config.WritePath())
			}
			if err := config.RemoveServer(config.WritePath(), args[0]); err != nil {
				return err
			}
			return report.Fprintln(cmd.OutOrStdout(),
				report.Done("removed", args[0]+" from "+config.WritePath()))
		},
	})
	return cmd
}

// mcpShow is `shhh mcp show <name>`: the definition as written, secrets by
// name only, then what the server said and every tool with its
// description and its own hints, quoted as hints.
func mcpShow(r mcp.Report, root string) string {
	d := r.Definition
	out := report.Report{Title: "shhh mcp " + d.Name, Subject: mcpOutcome(r)}
	pairs := []report.Pair{
		{Key: "scope", Value: string(d.Scope)},
		{Key: "source", Value: d.Source},
		{Key: "transport", Value: string(d.Transport)},
		{Key: "target", Value: d.Target()},
	}
	if names := d.SecretNames(); len(names) > 0 {
		pairs = append(pairs, report.Pair{Key: "reads env", Value: strings.Join(names, ", ")})
	}
	if keys := sortedKeys(d.Env); len(keys) > 0 {
		pairs = append(pairs, report.Pair{Key: "sets env", Value: strings.Join(keys, ", ")})
	}
	// The names the mask took away, so a server that starts here and not in
	// a shell is one look rather than a bisect. The values were never here
	// to print; the names are the whole of what the reader needs
	// (docs/capabilities/mcp.md#a-server-sees-the-masked-environment).
	if len(r.Withheld) > 0 {
		pairs = append(pairs, report.Pair{Key: "withheld env",
			Value: strings.Join(r.Withheld, ", ") + " (mcp.env_mask)"})
	}
	if keys := sortedKeys(d.Headers); len(keys) > 0 {
		pairs = append(pairs, report.Pair{Key: "headers", Value: strings.Join(keys, ", ")})
	}
	// The selection sits above the tool list it selects from, so a name
	// that matches nothing is one look rather than a count to work back
	// from (docs/capabilities/mcp.md#a-large-server-is-taken-in-part).
	if len(d.Tools) > 0 {
		pairs = append(pairs, report.Pair{Key: "registers",
			Value: strings.Join(d.Tools, ", ") + " — the rest are listed below and not registered"})
	}
	if d.ReadOnly {
		pairs = append(pairs, report.Pair{Key: "read-only", Value: "yes — its calls run without asking"})
	}
	out.Sections = []report.Section{{Pairs: pairs}}

	if r.Status != mcp.StatusConnected {
		row := report.Row{State: report.StateOf(mcpState(r.Status)), Subject: mcpOutcome(r),
			Consequence: mcpConsequence(r), Fix: mcpFix(r, root)}
		if r.Error != "" {
			row.Fix = append(strings.Split(r.Error, "\n"), row.Fix...)
		}
		out.Sections = append(out.Sections, report.Section{Rows: []report.Row{row}})
		return out.String()
	}

	s := r.Server
	if s.Info.Name != "" || s.Protocol != "" {
		out.Sections[0].Pairs = append(out.Sections[0].Pairs,
			report.Pair{Key: "server", Value: doctor.JoinDetail(strings.TrimSpace(s.Info.Name+" "+s.Info.Version), s.Protocol)})
	}
	if s.Instructions != "" {
		out.Sections = append(out.Sections, report.Section{
			Header: "INSTRUCTIONS (SENT TO THE MODEL)", Body: s.Instructions})
	}
	tools := report.Section{Header: "TOOLS"}
	for _, t := range s.Tools {
		row := report.Row{State: report.Pass, Name: t.Name}
		if !d.Registers(t.Remote) {
			// Still listed, with its description: this screen is where a
			// person reads a big catalog to decide what to name in the
			// selection. The mark is shhh's own word and goes beside the
			// hints rather than among them, which are the server's
			// (docs/capabilities/mcp.md#a-large-server-is-taken-in-part).
			row.State, row.Subject = report.Skip, "not registered"
		}
		var hints []string
		if t.ReadOnlyHint {
			hints = append(hints, "says read-only")
		}
		if !t.Destructive {
			hints = append(hints, "says non-destructive")
		}
		if len(hints) > 0 {
			// The server's own words about itself, which shhh reports and
			// does not act on (docs/capabilities/mcp.md).
			row.Outcome = strings.Join(hints, ", ") + "; hints, not grants"
		}
		if t.Description != "" {
			row.Body = []string{clipRunes(strings.ReplaceAll(t.Description, "\n", " "), 200)}
		}
		tools.Rows = append(tools.Rows, row)
	}
	if len(tools.Rows) > 0 {
		out.Sections = append(out.Sections, tools)
	}
	if len(s.Prompts) > 0 {
		prompts := report.Section{Header: "PROMPTS"}
		for _, p := range s.Prompts {
			// The command is the subject because it is the thing the reader
			// will type; the arguments are the dim half beside it.
			row := report.Row{State: report.Pass, Name: "/" + p.Name, Subject: mcpPromptDetail(p)}
			if p.Description != "" && len(p.Arguments) > 0 {
				row.Body = []string{clipRunes(strings.ReplaceAll(p.Description, "\n", " "), 200)}
			}
			prompts.Rows = append(prompts.Rows, row)
		}
		out.Sections = append(out.Sections, prompts)
	}
	if len(s.Resources) > 0 {
		resources := report.Section{Header: "RESOURCES"}
		for _, r := range s.Resources {
			row := report.Row{State: report.Pass, Name: r.URI, Subject: r.Title, Outcome: r.MIMEType}
			if r.Description != "" {
				row.Body = []string{clipRunes(strings.ReplaceAll(r.Description, "\n", " "), 200)}
			}
			resources.Rows = append(resources.Rows, row)
		}
		out.Sections = append(out.Sections, resources)
	}
	out.Tally = mcpOffering(s)
	return out.String()
}

// sortedKeys is a map's keys in a stable order, so a listing of headers or
// environment names reads the same twice.
func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// newMCPAddCmd writes one server to the config file: `shhh mcp add docs
// --url https://... --header "Authorization=Bearer ${DOCS_TOKEN}"`, or
// `shhh mcp add github -- npx -y mcp-remote https://...`. It writes what
// was said and nothing it inferred: read-only is a flag the person passes.
func newMCPAddCmd() *cobra.Command {
	var (
		url, kind        string
		headers, envs    []string
		readOnly, disabl bool
		timeout          int
	)
	cmd := &cobra.Command{
		Use:   "add <name> [--url <url>] [-- <command> [args...]]",
		Short: "Add a server to your config file",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			if err := mcp.ValidName(name); err != nil {
				return err
			}
			s := config.MCPServer{URL: url, Type: kind, ReadOnly: readOnly, Disabled: disabl, TimeoutSeconds: timeout}
			if len(args) > 1 {
				s.Command, s.Args = args[1], args[2:]
			}
			var err error
			if s.Headers, err = pairs(headers); err != nil {
				return fmt.Errorf("--header: %w", err)
			}
			if s.Env, err = pairs(envs); err != nil {
				return fmt.Errorf("--env: %w", err)
			}
			for _, v := range append(append([]string{url}, headers...), envs...) {
				if looksLikeToken(v) {
					return fmt.Errorf("%q looks like a credential; write it as ${NAME} and export NAME instead, so the value stays out of the file", clipRunes(v, 24))
				}
			}
			cfg := ConfigFrom(cmd.Context())
			probe := config.Config{MCP: config.MCPConfig{Servers: map[string]config.MCPServer{name: s}}}
			if err := mcpDefinitions(probe)[0].Validate(); err != nil {
				return err
			}
			if _, exists := cfg.MCP.Servers[name]; exists {
				return fmt.Errorf("%s is already defined in %s; `shhh mcp remove %s` first", name, config.WritePath(), name)
			}
			if err := config.WriteServer(config.WritePath(), name, s); err != nil {
				return err
			}
			_ = report.Fprint(cmd.OutOrStdout(), report.Report{Sections: []report.Section{{Rows: []report.Row{
				report.Done("added", name+" to "+config.WritePath()),
				{State: report.Run, Subject: "shhh mcp", Detail: "connects it and lists its tools"},
			}}}})
			return nil
		},
	}
	cmd.Flags().StringVar(&url, "url", "", "a remote server's endpoint (streamable HTTP unless --type sse)")
	cmd.Flags().StringVar(&kind, "type", "", "stdio, http or sse (inferred from the command or url)")
	cmd.Flags().StringArrayVar(&headers, "header", nil, "NAME=VALUE sent on every request; reference a token as ${VAR}")
	cmd.Flags().StringArrayVar(&envs, "env", nil, "NAME=VALUE added to a stdio server's environment")
	cmd.Flags().BoolVar(&readOnly, "read-only", false, "your statement that nothing this server does needs an answer")
	cmd.Flags().BoolVar(&disabl, "disabled", false, "write it, start nothing")
	cmd.Flags().IntVar(&timeout, "timeout", 0, "startup timeout in seconds for this server")
	return cmd
}

// pairs parses NAME=VALUE flags.
func pairs(kvs []string) (map[string]string, error) {
	if len(kvs) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(kvs))
	for _, kv := range kvs {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || strings.TrimSpace(k) == "" {
			return nil, fmt.Errorf("%q is not NAME=VALUE", kv)
		}
		out[strings.TrimSpace(k)] = v
	}
	return out, nil
}

// looksLikeToken is the guard against writing a credential into the config
// file: a long run of key-shaped characters after a bearer word or a
// key-shaped prefix. It errs toward asking for a reference; a false
// positive costs one retry with ${NAME}.
func looksLikeToken(v string) bool {
	v = strings.TrimSpace(v)
	if strings.Contains(v, "${") {
		return false
	}
	lower := strings.ToLower(v)
	for _, prefix := range []string{"sk-", "sk_", "ghp_", "gho_", "github_pat_", "xoxb-", "xoxp-", "ya29.", "AKIA"} {
		if strings.HasPrefix(v, prefix) || strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	if _, rest, ok := strings.Cut(lower, "bearer "); ok {
		return len(strings.TrimSpace(rest)) >= 16
	}
	return false
}

// mcpGatedPreview is the approval card for a server call: where it goes,
// what leaves with it, what comes back — the fetch card's three fields,
// because a server call is the same kind of act.
func mcpGatedPreview(ts *mcp.Toolset, name string, args json.RawMessage) (chat.GatedPreview, error) {
	p, err := ts.Preview(name, args)
	if err != nil {
		return chat.GatedPreview{}, err
	}
	where := chat.GatedField{Label: "server", Value: p.Server, Detail: "a process on this machine: " + p.Target}
	if p.Transport != mcp.TransportStdio {
		where = chat.GatedField{Label: "server", Value: p.Server, Detail: "the request leaves this machine for " + p.Target, Open: true}
	}
	sends := p.Args
	if sends == "" {
		sends = "no arguments"
	}
	receives := "the tool's result, into context"
	if p.ReadOnlyHint {
		receives += " · the server says this tool changes nothing (a hint, not a grant)"
	}
	return chat.GatedPreview{Action: "call", Summary: p.Summary, Fields: []chat.GatedField{
		where,
		{Label: "sends", Value: sends, Detail: "the arguments, as the model wrote them"},
		{Label: "receives", Value: receives, Detail: "it counts against the context window"},
	}}, nil
}

// attachMCP connects the session's servers and returns what ends them. It is
// one function for the interactive and the headless session because the
// two differ in two words — whether only read-only servers join, and
// whether the session waits for them — and a second copy of the rest would
// drift.
//
// A surface somebody watches does not wait: it opens with every server
// starting, its rail says so, and each server's tools join at the first turn
// boundary after it answers. A surface nobody watches — a scripted run, a
// served session — waits, and its servers' tools and block are in the prompt
// from the first round, because a first round without them is a worse
// answer nobody can see was worse
// (docs/capabilities/mcp.md#a-server-that-did-not-answer-is-a-row).
//
// The store is taken and not used by the connect any more: whether a
// project server may start is the checkout's answer, read once for the
// process (trust.go), rather than a row this call goes and looks up.
func (s *chatSession) attachMCP(ctx context.Context, _ *storage.DB, readOnlyOnly, wait bool) func() {
	ts, cat := openMCP(ctx, ConfigFrom(ctx), readOnlyOnly, wait)
	return s.useMCP(ts, cat, wait)
}

// useMCP puts a toolset connectMCP returned on the session: what did not
// start at all is said on stderr, and where the session waited, the tools of
// every server that answered join the toolset and their block the prompt.
// Where it did not wait nothing is said to the model yet: the request reads
// the servers' tools from the toolset (requestTools), and the block is said
// as each one joins (mcpJoin).
func (s *chatSession) useMCP(ts *mcp.Toolset, cat *mcp.Catalog, wait bool) func() {
	s.mcpTools, s.mcpCatalog = ts, cat
	if ts == nil {
		return func() {}
	}
	for _, note := range mcpStartupNotes(ts, cat) {
		_ = report.Fprintln(os.Stderr, report.Row{State: report.Warn, Subject: note})
	}
	if !wait {
		s.mcpJoins = true
		return func() { _ = ts.Close() }
	}
	if ts.Len() > 0 {
		s.toolDefs = append(append([]llm.Tool{}, s.toolDefs...), ts.Definitions()...)
		s.promptExtra = prompt.CombineExtra(s.promptExtra, mcp.PromptBlock(ts))
	}
	return func() { _ = ts.Close() }
}

// requestTools is the tool list one request carries: the session's own, and
// where its servers join at a boundary, the servers' tools as the last join
// left them. Only Join moves that list, and a turn boundary calls it, so a
// request reads either the list before a server joined or the list after it
// — never one halfway through, and never one a server's re-listing moved
// inside a turn.
func (s chatSession) requestTools(registered []llm.Tool) []llm.Tool {
	if !s.mcpJoins {
		return registered
	}
	served := s.mcpTools.Offered()
	if len(served) == 0 {
		return registered
	}
	return append(append(make([]llm.Tool, 0, len(registered)+len(served)), registered...), served...)
}

// mcpJoin is the interactive session's half of a server joining at a turn
// boundary: what the conversation's system prompt says about the servers
// and the toolbox now, so that a join says them again over the new set and a
// new session's prompt says them from its start. The toolbox is rebuilt with
// the block because it is written after the last registration, and a server
// is a registration (docs/architecture.md#a-session-is-assembled-in-one-place).
type mcpJoin struct {
	ts *mcp.Toolset
	// registered is the session's own tools, which the toolbox is built over
	// beside the servers'; proactive is the spawn line's lean.
	registered []llm.Tool
	proactive  bool
	// launchToolbox is the toolbox a prompt built from the standing extra
	// carries.
	launchToolbox string

	// sent is told the system prompt a join rewrote, so the session's record
	// fingerprints the prompt as it is sent from here on and not as it was
	// launched. nil is a session that keeps no record.
	sent func(system string)

	mu sync.Mutex
	// block and toolbox are what the conversation says now.
	block, toolbox string
}

func newMCPJoin(session chatSession) *mcpJoin {
	return &mcpJoin{
		ts: session.mcpTools, registered: session.toolDefs, proactive: session.proactive,
		launchToolbox: session.toolboxSaid, toolbox: session.toolboxSaid,
	}
}

// take is the boundary: the connects that ended since the last one join, and
// the session is handed what moved — the lines for the transcript, the rows
// as they stand, and, where a server answered, the system prompt with the
// servers' block and the toolbox said again, the servers' tools as the
// request now carries them, and the approval card of each that asks.
// Nothing moved is false.
func (j *mcpJoin) take(system string) (chat.MCPJoin, bool) {
	settled := j.ts.Join()
	if len(settled) == 0 {
		return chat.MCPJoin{}, false
	}
	out := chat.MCPJoin{Notes: mcpJoinNotes(settled), Sources: mcpToolSources(j.ts)}
	joined := false
	for _, r := range settled {
		joined = joined || r.Status == mcp.StatusConnected
	}
	if !joined {
		return out, true
	}
	served := j.ts.Offered()
	all := append(append([]llm.Tool{}, j.registered...), served...)
	block, toolbox := mcp.PromptBlock(j.ts), prompt.Toolbox(all, j.proactive)
	j.mu.Lock()
	out.System = resayMCP(system, j.block, block, j.toolbox, toolbox)
	j.block, j.toolbox = block, toolbox
	j.mu.Unlock()
	// The conversation takes the rewritten prompt only where it had one to
	// rewrite (joinMCP), and a record that hashed the other would not match
	// any request.
	if j.sent != nil && system != "" && out.System != system {
		j.sent(out.System)
	}
	out.ServerTools = toolDefTokens(served)
	out.Gated = map[string]chat.GatedPreviewFunc{}
	for _, name := range j.ts.Gated() {
		name := name
		out.Gated[name] = func(args json.RawMessage) (chat.GatedPreview, error) {
			return mcpGatedPreview(j.ts, name, args)
		}
	}
	return out, true
}

// fresh brings a prompt built from the standing extra — a new session's, at
// a session boundary — up to the servers that have joined since the launch.
func (j *mcpJoin) fresh(text string) string {
	if j == nil {
		return text
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	return resayMCP(text, "", j.block, j.launchToolbox, j.toolbox)
}

// resayMCP replaces the servers' block and the toolbox a prompt said with
// what they say now. A block said for the first time goes ahead of the
// toolbox, where the standing extra would have put it; a prompt with no
// toolbox to stand before — one resumed from a session that carried another
// — has it at its end, which is late but said.
func resayMCP(text, saidBlock, block, saidToolbox, toolbox string) string {
	text = resayOrAppend(text, saidToolbox, toolbox, "")
	return resayOrAppend(text, saidBlock, block, toolbox)
}

// resayOrAppend is resayBlock for a block that may have been empty at launch
// with nothing to stand before: it goes at the end rather than nowhere.
func resayOrAppend(text, said, now, next string) string {
	if said == "" && now != "" && (next == "" || !strings.Contains(text, next)) {
		return strings.TrimRight(text, "\n") + "\n\n" + now
	}
	return resayBlock(text, said, now, next)
}
