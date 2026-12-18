package chat

// The blast-radius block on approval cards (
// docs/interface/surfaces.md#the-approval-card). An approval that only says
// what the action *is* asks the reader to do the risk assessment themselves,
// at speed, twenty times a session. Every card states three things before the
// keys: what it touches, whether shhh can put it back, and whether the
// network is open.
//
// The block is resolved once, when the decision is armed, and stashed on the
// model — resolving it inside View would stat the filesystem and shell out to
// git on every frame. internal/radius does the reading; this file turns what
// it found into the card's rows, and it is the only place that decides what
// shhh is willing to claim about reversibility.

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/rfizzle/shhh/internal/changeset"
	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/process"
	"github.com/rfizzle/shhh/internal/radius"
	"github.com/rfizzle/shhh/internal/safety"
	"github.com/rfizzle/shhh/internal/scope"
	"github.com/rfizzle/shhh/internal/subagent"
	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/rfizzle/shhh/internal/ui/keys"
)

// blastRadius is one decision's resolved context: everything the card shows
// between the act row and the keys, plus the two pieces of chrome that
// reinforce it.
type blastRadius struct {
	severity components.Severity
	// reason is what makes the decision that severity, in the terms the
	// severity is decided in. It is stated beside the level on the card's
	// first body row, so the level arrives with the reading behind it rather
	// than as the title chip printed a second time
	// (docs/interface/surfaces.md#the-approval-card). Empty where nothing
	// here has a reading to offer, which leaves the row stating the level.
	reason string
	risks  []string
	fields []components.CardField
	// uncontained promotes the ⚠ UNCONTAINED chip onto the title rail, which
	// is the one containment fact that belongs there: it changes what the
	// decision is, and the rail is the half of the card read first. The
	// mechanism in force when there is one is a field instead
	// (containmentField).
	uncontained bool
	// safe is what esc is offered under on the cards where the safe answer is
	// worth naming rather than left to the words every card carries. It says
	// both halves: that not doing this is the safe answer, and that esc does
	// not answer the decision — a gated card's esc hands the keyboard back and
	// leaves the request where it was, which is a different act from the
	// denial `[n]` is, and a flagged card is the last place those two should
	// blur (docs/interface/principles.md#esc-is-always-the-safe-answer).
	safe string
	// footnote says why a key that could be offered is not.
	footnote string
	// reversibility rides the edit card's stats line, where it costs no row
	// the diff would otherwise have had.
	reversibility string
}

// cardContainment is the containment one card reports: whether the action is
// the assistant's — /run is never contained and never claims to be — and the
// mechanism in force on the path that will actually run it. The two command
// paths are wired from one policy but are not the same code, so a card names
// the one it is about rather than the one it is beside.
type cardContainment struct {
	assistant bool
	mechanism string
}

// resolveRadius builds the block for the approval about to be shown. A nil
// request is /run — the user's own command, uncontained by design.
func (m Model) resolveRadius(req *approvalRequest) blastRadius {
	if req == nil {
		return m.commandRadius(m.pendingRun, cardContainment{})
	}
	switch req.kind {
	case approvalExec:
		return m.commandRadiusOf(commandReadings(req), cardContainment{assistant: true, mechanism: m.containment.Mechanism})
	case approvalDiff:
		return m.editRadius(req)
	case approvalMemory:
		return blastRadius{}
	}
	return m.genericRadius(req, false)
}

// radiusIn is the tree a command's radius is read in: the checkout its
// relative paths are stat-ed from, and the tracker that answers what git
// there knows about them. The two travel together because they are one
// answer — a tracker rooted somewhere else answers about a different tree,
// and the card would state that answer as if it were about this one.
type radiusIn struct {
	workspace string
	tracker   *changeset.Tracker
}

// commandRadius resolves a shell command: what it writes, whether git could
// put those paths back, and what the containment profile allows it to reach.
// The containment it is handed distinguishes the agent's commands, which run
// contained, from /run, which is the user's own and never is.
func (m Model) commandRadius(command string, contain cardContainment) blastRadius {
	return m.commandRadiusOf([]string{command}, contain)
}

// commandRadiusOf is commandRadius over every reading of the command (see
// commandRadiusIn).
func (m Model) commandRadiusOf(readings []string, contain cardContainment) blastRadius {
	return m.commandRadiusIn(radiusIn{m.wiring.Workspace, m.wiring.Tracker}, readings, m.approval.scope, contain)
}

// commandRadiusIn is commandRadius over a tree and a scope reading it is
// handed rather than reads off the session. A child's command runs in the
// child's own directory, and the scope question a session's card asks —
// approving adds this directory for the session — is not one a routed card
// can ask, because answering it grants the child nothing (grantScope,
// scope.go). So both travel as arguments, and a card with no scope to speak
// of says so by passing the zero reach.
//
// readings is the command as written and then each other reading the rules
// took of it (a backslash continuation joined, as a shell would). The card
// states the worst of them: the strictest level, every risk once, every path
// either writes. The command the card shows is the first, as written.
func (m Model) commandRadiusIn(in radiusIn, readings []string, reach scopeReach, contain cardContainment) blastRadius {
	command := readings[0]
	res := radius.Resolve(in.workspace, command)
	for _, other := range readings[1:] {
		res = res.Merge(radius.Resolve(in.workspace, other))
	}
	b := blastRadius{severity: severityOf(res.Level), reason: commandReason(res), risks: res.Risks}

	value, detail := res.Touches()
	b.fields = append(b.fields, components.CardField{
		Label: "touches", Value: value, Detail: detail, Tone: touchTone(res),
	})
	b.fields = append(b.fields, undoField(in.tracker, res))
	if f, ok := scopeField(reach); ok {
		b.fields = append(b.fields, f)
		if b.severity < components.SeverityMedium {
			// The scope is what raised it, so the scope is what the level is
			// stated with: the reading the command itself gave is no longer
			// the reason for the level the card is showing.
			b.severity, b.reason = components.SeverityMedium, "reaches outside the working scope"
		}
	}
	if contain.assistant {
		var field components.CardField
		field, b.uncontained = m.containmentField(contain.mechanism)
		b.fields = append(b.fields, m.networkField(contain.mechanism))
		if f, ok := m.refusedField(command, in.workspace); ok {
			b.fields = append(b.fields, f)
		}
		if field.Label != "" {
			// Under the three fields, because it is the one row that reads
			// the same on every card of a session: what the reader is
			// deciding about is above it, and the frame it runs in is the
			// standing answer beneath.
			b.fields = append(b.fields, field)
		}
	}
	if len(res.Risks) > 0 {
		b.footnote = keys.Bracket(keys.Decision.Always) + " always — not offered: shhh flagged this command"
	}
	if b.severity == components.SeverityHigh || b.uncontained {
		b.safe = components.EscWaits
	}
	if b.uncontained {
		b.fields = append(b.fields, components.CardField{
			Label: "sandbox", Value: "no sandbox", Detail: uncontainedDetail(m.containment.Detail),
			Tone: components.ToneRisk,
		})
		b.footnote = "no sandbox this session · /sandbox doctor says why"
	}
	return b
}

// commandReadings is the command as written and each other reading the rules
// took of it, which the card and the strip rate together.
func commandReadings(req *approvalRequest) []string {
	return append([]string{req.command}, req.class.Action.Also...)
}

// undoField is the reversibility line for a command. /undo cannot put back a
// command — it records file edits, not processes — so the honest answer is
// what git could do about the paths it resolved, and "unknown" whenever the
// paths themselves are.
//
// The tracker is an argument rather than the session's, because the answer is
// about one tree: a command running in a child's worktree is asked of that
// worktree's git, not of the checkout the session happens to be open in.
func undoField(tracker *changeset.Tracker, res radius.Command) components.CardField {
	f := components.CardField{Label: "undo"}
	switch {
	case len(res.Writes) == 0 && len(res.Unresolved) > 0:
		f.Value, f.Detail = "unknown", "shhh could not resolve what this writes"
		f.Tone = components.ToneRisk
		return f
	case len(res.Writes) == 0:
		f.Value, f.Detail = "nothing to undo", "no workspace file is modified"
		f.Tone = components.ToneSafe
		return f
	}
	tracked, untracked := 0, 0
	for _, w := range res.Writes {
		switch tracker.Track(w.Path) {
		case changeset.TrackTracked:
			tracked++
		case changeset.TrackUntracked:
			untracked++
		}
	}
	switch {
	case !tracker.Repo():
		f.Value, f.Detail = "none", "this is not a git work tree, and /undo does not record commands"
		f.Tone = components.ToneRisk
	case untracked == 0 && tracked == len(res.Writes):
		f.Value, f.Detail = "git", "every path it writes is tracked, so git can restore them (not /undo)"
		f.Tone = components.ToneSafe
	case tracked == 0:
		f.Value, f.Detail = "none", "nothing it writes is tracked in git, and /undo does not record commands"
		f.Tone = components.ToneRisk
	default:
		f.Value = "partial"
		f.Detail = fmt.Sprintf("%d of %d paths tracked in git", tracked, len(res.Writes))
		f.Tone = components.ToneNeutral
	}
	if len(res.Unresolved) > 0 && f.Value != "unknown" {
		f.Value += ", plus unknown"
		f.Tone = components.ToneRisk
	}
	return f
}

// networkField reports what the containment profile allows, not what the
// command appears to want: the profile is the thing actually in force.
func (m Model) networkField(mechanism string) components.CardField {
	f := components.CardField{Label: "network"}
	if auto, ok := m.autoNetworkField(); ok && mechanism != "" && mechanism != ContainerSandbox {
		return auto
	}
	switch {
	case mechanism == "":
		f.Value, f.Detail = "open", "nothing contains this command, so nothing limits what it reaches"
		f.Tone = components.ToneOpen
	case m.containment.Network && len(m.containment.Hosts) > 0:
		// A list is neither a door left open nor one closed: it is the
		// hosts the command can reach, named, and nothing else.
		// See docs/capabilities/containment.md#a-contained-commands-network-can-be-a-list-of-hosts.
		f.Value = fmt.Sprintf("%d hosts", len(m.containment.Hosts))
		if len(m.containment.Hosts) == 1 {
			f.Value = "1 host"
		}
		f.Detail = "only " + strings.Join(m.containment.Hosts, ", ") + "; every other host is refused"
		f.Tone = components.ToneNeutral
	case m.containment.Network:
		f.Value, f.Detail = "open", "the "+m.containment.Profile+" profile allows network access"
		f.Tone = components.ToneOpen
	default:
		f.Value, f.Detail = "closed", "the "+m.containment.Profile+" profile removes it"
		f.Tone = components.ToneSafe
	}
	return f
}

// containmentField states the containment in force as a row of the card's
// body rather than as a chip on its title rail. An uncontained session gets
// no field here and the promoted ⚠ UNCONTAINED chip instead, which the card
// colours the border to match.
//
// It is a body row because a chip is dropped from the front of the rail the
// moment the terminal narrows, and what a sandbox permits is the last thing a
// sixty-column card should be shedding; and because the rail is painted in
// the card's own tone, which drew a statement of containment in the red of a
// flagged command (docs/interface/surfaces.md#the-approval-card). As a field
// it keeps the chrome grey the other labels wear and survives every width.
func (m Model) containmentField(mechanism string) (field components.CardField, uncontained bool) {
	if m.containment.Status == "" {
		// /run and sessions with no containment wiring say nothing rather
		// than claiming either state.
		return components.CardField{}, false
	}
	if mechanism == "" {
		return components.CardField{}, true
	}
	return components.CardField{
		Label: "sandbox", Value: m.containmentWords(mechanism), Tone: components.ToneChrome,
	}, false
}

// uncontainedDetail explains the missing mechanism, falling back to a plain
// statement when the detector had nothing to say.
func uncontainedDetail(detail string) string {
	if strings.TrimSpace(detail) == "" {
		return "no containment mechanism is available; the command runs as you"
	}
	return detail + "; the command runs as you"
}

// editRadius is the block for a file edit. An edit needs no `touches` row —
// the diff below is the blast radius, in full, which is more than a path and
// a byte count would say — so the only fact left to add is reversibility, and
// it rides the stats line the card already draws rather than costing a row
// the diff would otherwise have had.
//
// This is the one action shhh can genuinely take back: the changeset store
// records the file on both sides of the call, so undo restores it
// whether or not git ever knew about it.
func (m Model) editRadius(req *approvalRequest) blastRadius {
	b := blastRadius{severity: components.SeverityMedium, reason: editReason(req.path)}
	if len(req.files) > 0 {
		b.reason = fmt.Sprintf("edits %d files", len(req.files))
	}
	// What the call states beside its diff — the rule of an edit across
	// files or of a pattern, the mode a write adds — is a row of the block,
	// in the tone of a fact. Without this the request carried the rows and
	// no edit card drew them.
	for _, f := range req.fields {
		b.fields = append(b.fields, components.CardField{Label: f.Label, Value: f.Value, Detail: f.Detail, Tone: components.ToneNeutral})
	}
	// An edit outside the working scope is the one thing an edit card cannot
	// say with a diff: the diff shows what changes, not that it changes
	// something the session was never scoped to.
	if f, ok := scopeField(m.approval.scope); ok {
		b.fields = append(b.fields, f)
		if m.approval.scope.class != scope.Ordinary {
			b.severity, b.reason = components.SeverityHigh, "edits a file outside the working scope"
			b.safe = components.EscWaits
		}
	}
	if req.secret != "" {
		b.risks = append(b.risks, req.secret)
	}
	if note := m.trustGated(req); note != "" {
		b.risks = append(b.risks, note)
	}
	switch {
	case m.changes == nil:
		b.reversibility = "undo none — this session records no changeset"
	case len(req.files) > 0:
		// Each file is its own record, so each is undone on its own; whether
		// git has them is a fact per file, and a list of those is the review
		// screen's, not a stats line's.
		b.reversibility = "undo yes — each file recorded on its own"
	case m.wiring.Tracker.Track(req.path) == changeset.TrackTracked:
		b.reversibility = "undo yes — recorded, and git has this file"
	case m.wiring.Tracker.Repo():
		b.reversibility = "undo yes — recorded; git does not have this file yet"
	default:
		b.reversibility = "undo yes — recorded, and it needs no git to restore"
	}
	return b
}

// genericRadius is the block for a tool that is neither a command nor an
// edit. A tool that described its own radius (GatedPreview.Fields) carries
// that; a generic approval carrying a command — a process start — is
// resolved as the command it is. A write-tier call carries a command only as
// the line the deny list matches: it runs no shell, so reading that line as
// one would put a shell's reading of `git commit` — touches and undo both
// unknown — in place of the fields the tool wrote about its own act.
//
// batched is a spawn card drawing a row per child: the scope field leaves the
// block for those rows (applySpawnCard), so the reason names it as theirs
// rather than as a row of the block the card no longer draws.
func (m Model) genericRadius(req *approvalRequest, batched bool) blastRadius {
	if req.class.Action.Typed {
		return m.typedRadius(req)
	}
	if req.command != "" && !req.write {
		b := m.commandRadiusOf(commandReadings(req), cardContainment{
			assistant: true, mechanism: m.processContainment(),
		})
		// A start's own environment is part of what the person approves, so
		// each pair is a row, as the model wrote it. Severity is the
		// command's: the loaders that would raise it are refused before a
		// card is built.
		// See docs/capabilities/approvals-and-safety.md#a-starts-environment-is-part-of-what-is-approved.
		for _, pair := range req.class.Action.Env {
			b.fields = append(b.fields, components.CardField{Label: "env", Value: envRowValue(pair), Tone: components.ToneNeutral})
		}
		return b
	}
	b := blastRadius{severity: components.SeverityLow}
	var open []string
	rowsOpen := false
	for _, f := range req.fields {
		tone := components.ToneNeutral
		if f.Open {
			tone = components.ToneOpen
			b.severity = components.SeverityMedium
			if batched && f.Label == SpawnTouchesLabel {
				rowsOpen = true
			} else {
				open = append(open, f.Label)
			}
		}
		b.fields = append(b.fields, components.CardField{
			Label: f.Label, Value: f.Value, Detail: f.Detail, Tone: tone,
		})
	}
	// What the tool declared is the whole of what this variant knows, so it is
	// the whole of what the level can be stated with. A tool that declared
	// nothing leaves the reason empty and the row says the level alone —
	// there is no reading here to make one out of.
	if rowsOpen {
		open = append(open, "each child's "+SpawnTouchesLabel)
	}
	switch {
	case len(open) > 0:
		b.reason = strings.Join(open, " and ") + " not limited"
	case len(b.fields) > 0:
		b.reason = "nothing it reports is open"
	}
	return b
}

// typedRadius is the block for text typed into a running process: which
// program it goes to, how many lines it is, the sandbox that program runs in,
// and the safety table's warnings on the text. It reads nothing else: what a
// shell would make of text in Python or SQL is noise, so there is no touches
// or undo row, and the text is not offered a standing grant — a line typed
// into a program is answered each time.
// See docs/capabilities/approvals-and-safety.md#a-deny-list-is-answered-before-anything-can-allow.
func (m Model) typedRadius(req *approvalRequest) blastRadius {
	// The warnings are those of every reading the rules took, each on its own,
	// so one said twice is said once; the count is of the lines the card shows.
	text := req.typed
	b := blastRadius{severity: components.SeverityLow, reason: "text typed into a running program"}
	for _, reading := range req.class.Action.Readings() {
		for _, w := range safety.CheckTyped(reading) {
			if !slices.Contains(b.risks, w.Risk) {
				b.risks = append(b.risks, w.Risk)
			}
		}
	}
	if len(b.risks) > 0 {
		b.severity, b.reason = components.SeverityHigh, ""
	}
	if program := m.processProgram(req); program != "" {
		b.fields = append(b.fields, components.CardField{Label: "program", Value: program, Tone: components.ToneChrome})
	}
	// What was typed into this program before this call is part of the line
	// the person approves, so it is a row of its own, in clear, only when
	// there is some.
	if earlier := req.class.Action.Earlier; earlier != "" {
		b.fields = append(b.fields, components.CardField{Label: "earlier", Value: strconv.Quote(earlier), Tone: components.ToneNeutral})
	}
	if n := typedLines(text); n > 1 {
		b.fields = append(b.fields, components.CardField{Label: "lines", Value: fmt.Sprintf("%d lines", n), Tone: components.ToneNeutral})
	}
	field, uncontained := m.containmentField(m.processContainment())
	b.uncontained = uncontained
	if field.Label != "" {
		b.fields = append(b.fields, field)
	}
	switch {
	case uncontained:
		b.fields = append(b.fields, components.CardField{
			Label: "sandbox", Value: "no sandbox", Detail: uncontainedDetail(m.containment.Detail),
			Tone: components.ToneRisk,
		})
		b.footnote = "no sandbox this session · /sandbox doctor says why"
	case len(b.risks) > 0:
		b.footnote = keys.Bracket(keys.Decision.Always) + " always — not offered: shhh flagged this text"
	default:
		b.footnote = keys.Bracket(keys.Decision.Always) + " always — not offered: typed input is answered each time"
	}
	if b.severity == components.SeverityHigh || b.uncontained {
		b.safe = components.EscWaits
	}
	return b
}

// processProgram is the first line of the command the process the call names
// was started with, or "" where the session cannot say.
func (m Model) processProgram(req *approvalRequest) string {
	if m.wiring.Processes.Snapshot == nil {
		return ""
	}
	name, _, err := process.InputSummary(json.RawMessage(req.call.Arguments))
	if err != nil {
		return ""
	}
	for _, p := range m.wiring.Processes.Snapshot() {
		if p.Name == name {
			return firstLine(p.Command)
		}
	}
	return ""
}

// envRowValue is a NAME=value pair as the card draws it: as written, unless the
// value holds a character that is not printable — a newline, an escape, a
// bidirectional override — and then the value is quoted with each of those
// escaped, so a value cannot add a row, move the cursor or reorder the text
// the person reads.
func envRowValue(pair string) string {
	name, value, _ := strings.Cut(pair, "=")
	for _, r := range value {
		if !strconv.IsPrint(r) {
			return name + "=" + strconv.Quote(value)
		}
	}
	return pair
}

// typedLines is how many lines a typed text holds: a trailing newline submits
// the last one and does not begin another.
func typedLines(text string) int {
	return strings.Count(strings.TrimSuffix(text, "\n"), "\n") + 1
}

// commandReason says what makes a command the level it is, in the terms the
// level is decided in: it is flagged, it writes or could not be accounted
// for, or it resolved and writes nothing. The card states it beside the
// level, so the level arrives with its reading rather than a second time
// (docs/interface/surfaces.md#the-approval-card).
//
// A flagged command gets none: the risks are the reason it is high and the
// card already carries the first of them on that row.
func commandReason(res radius.Command) string {
	switch {
	case len(res.Risks) > 0:
		return ""
	case len(res.Writes) > 0 && len(res.Unresolved) > 0:
		return "changes " + plural(len(res.Writes), "path") + ", and part of it did not resolve"
	case len(res.Writes) > 0:
		return "changes " + plural(len(res.Writes), "path") + writesUnder(res.Writes)
	case len(res.Unresolved) > 0:
		return "shhh can't tell what it changes"
	}
	return "changes no files"
}

// writesUnder names the directory every resolved write is in, where they
// share one.
func writesUnder(writes []radius.Target) string {
	paths := make([]string, len(writes))
	for i, w := range writes {
		paths[i] = w.Path
	}
	return under(paths)
}

// under is the clause a count of paths is followed by: the directory they are
// all in, where they share one. Where they do not, it says nothing: "under" a
// directory only half the paths are in would be a claim about the other half.
func under(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	dir := filepath.Dir(paths[0])
	for _, p := range paths[1:] {
		if filepath.Dir(p) != dir {
			return ""
		}
	}
	if dir == "." || dir == "" {
		return ""
	}
	return " under " + displayDir(dir)
}

// editReason says what makes an edit medium: it is one file, and where in the
// tree. An edit card carries no `touches` row — the diff below is the blast
// radius — so this is the card's only statement of how far the change reaches
// before the diff itself.
func editReason(path string) string {
	if dir := filepath.Dir(path); dir != "." && dir != "" {
		return "edits one file under " + displayDir(dir)
	}
	return "edits one file"
}

// processContainment is the mechanism a process start would run under. The
// supervisor answers rather than the runner: a start the supervisor is not
// wrapping must not draw a card naming the mechanism the ordinary command
// path uses, which is the whole of what "what is reported is what is in
// force" means here.
// See docs/capabilities/containment.md#a-started-process-is-contained-too.
func (m Model) processContainment() string {
	if m.wiring.Processes.Contained == nil {
		return ""
	}
	return m.wiring.Processes.Contained()
}

// scopeField is the `scope` row: which directory the action reaches that the
// session was not scoped to, and what answering yes would do about it. It is
// the row that turns "this edit is somewhere else" from something the reader
// has to notice in a path into something the card states.
func scopeField(reach scopeReach) (components.CardField, bool) {
	if !reach.any() {
		return components.CardField{}, false
	}
	value := displayDir(reach.first())
	if n := len(reach.dirs) - 1; n > 0 {
		value += fmt.Sprintf(" and %d more", n)
	}
	f := components.CardField{Label: "scope", Value: value, Tone: components.ToneOpen}
	switch reach.class {
	case scope.Refused:
		f.Value = "refused — " + value
		f.Detail = reach.reason
		f.Tone = components.ToneRisk
	case scope.Sensitive:
		f.Detail = "outside the working scope, and sensitive — " + reach.reason + "; approving adds it for this session"
		f.Tone = components.ToneRisk
	default:
		f.Detail = "outside the working scope; approving adds it for this session"
	}
	return f, true
}

// severityOf maps the resolver's level onto the card's.
func severityOf(l radius.Level) components.Severity {
	switch l {
	case radius.High:
		return components.SeverityHigh
	case radius.Medium:
		return components.SeverityMedium
	}
	return components.SeverityLow
}

// touchTone colours the touches value: a resolved write is a fact, an
// unresolved command is the one that should give the reader pause.
func touchTone(res radius.Command) components.FieldTone {
	switch {
	case len(res.Writes) == 0 && len(res.Unresolved) > 0:
		return components.ToneRisk
	case len(res.Writes) == 0:
		return components.ToneSafe
	}
	return components.ToneNeutral
}

// --- a child agent's routed request ---
//
// The highest-consequence approval in the product is a writer's finished
// patch: it writes the reader's own files, out of work that happened in a
// checkout they were not watching. A routed request is answered by the same
// person, on the same terms, as the session's own — so it is resolved through
// the same readers, and the only difference is which checkout its paths are
// measured in (docs/interface/surfaces.md#the-agent-manager).

// childRadius is the blast-radius block for a routed child request.
func (m Model) childRadius(ask *subagent.Ask) blastRadius {
	switch ask.Kind {
	case subagent.AskCommand:
		return m.childCommandRadius(ask)
	case subagent.AskEdit:
		return m.childEditRadius(ask)
	case subagent.AskPatch:
		return m.patchRadius(ask)
	}
	// A generic tool declares its own radius on the session's card
	// (GatedPreview.Fields) and declares none through a child, so the row
	// states the level alone rather than inventing a reading for it.
	return blastRadius{severity: components.SeverityLow}
}

// childCommandRadius resolves a child's command in the tree it will run in,
// which is the whole of what makes the row honest: a worktree is a different
// checkout, and the answer git gives about a path there is not the answer it
// gives about the same path here.
//
// The containment named is the session's, because it is the session's: a
// child's commands are wrapped by the same mechanism and profile with the
// workspace grant moved to the child's directory, and a child on a host with
// none is refused there rather than run bare.
// See docs/capabilities/containment.md#containment-can-be-required.
func (m Model) childCommandRadius(ask *subagent.Ask) blastRadius {
	b := m.commandRadiusIn(radiusIn{ask.Root, m.childTracker(ask)}, append([]string{ask.Command}, safety.OtherReadings(ask.Command)...), scopeReach{},
		cardContainment{assistant: true, mechanism: m.containment.Mechanism})
	// Both footnotes stand here, for the reason they stand on the session's
	// own card: a routed command card offers [a] too, and the grant it makes
	// is the session's turn grant, which is the grant every child already
	// answers to (syncGrants, subagents.go). A flagged command is the one
	// place that key is missing, so the row that says why it is missing is a
	// row this card raises the question for.
	b.fields = append([]components.CardField{landsInField(ask)}, b.fields...)
	return b
}

// childTracker is the git this request's paths are asked about. A child
// standing in the session's own checkout is asked of the session's tracker —
// it is the right one and it has already paid for the answers it holds. A
// worktree gets one of its own, taken once when the request arrives, because
// this shells out to git and a card is rebuilt every frame.
func (m Model) childTracker(ask *subagent.Ask) *changeset.Tracker {
	if !ask.Worktree {
		return m.wiring.Tracker
	}
	return changeset.NewTracker(ask.Root)
}

// childEditRadius is the session's edit block minus the one promise it cannot
// make. The changeset records what this session writes, and a child's own
// edits are not this session's — only the patch a writer finishes with ever
// reaches the store (recordChildPatch, subagents.go) — so the row says what
// the edit costs to take back from here, which is nothing.
func (m Model) childEditRadius(ask *subagent.Ask) blastRadius {
	b := blastRadius{severity: components.SeverityMedium}
	if ask.Path != "" {
		b.reason = editReason(ask.Path)
	}
	if len(ask.EditFiles) > 0 {
		b.reason = fmt.Sprintf("edits %d files", len(ask.EditFiles))
	}
	if ask.Secret != "" {
		b.risks = append(b.risks, ask.Secret)
	}
	// The child's write is asked for the same reason the session's is, and
	// the row says the same thing: a worktree is a checkout whose files a
	// session loads like any other.
	paths := make([]string, 0, len(ask.EditFiles)+1)
	paths = append(paths, ask.Path)
	for _, f := range ask.EditFiles {
		paths = append(paths, f.Path)
	}
	if kind, gated := permission.TrustGated(permission.Action{Kind: permission.ActionEdit, Paths: paths}); gated {
		b.risks = append(b.risks, trustGatedNote(kind))
	}
	b.fields = append(b.fields, landsInField(ask))
	b.reversibility = "undo none here — this session records the agent's patch, not its edits"
	return b
}

// patchRadius is the block for a writer's finished patch: the one child
// request that writes the reader's own files, and so the one a child can
// genuinely offer undo for — applying it records every file on both sides in
// the session changeset, which is what /undo restores from.
func (m Model) patchRadius(ask *subagent.Ask) blastRadius {
	b := blastRadius{severity: components.SeverityMedium, reason: patchReason(ask.Files)}
	b.risks = ask.Warnings
	if len(b.risks) > 0 {
		// The clash is the reading: two writers held the same file in
		// separate worktrees and the second patch is about to land on the
		// first, which is the one way isolated writers can still collide.
		b.severity, b.reason = components.SeverityHigh, ""
		b.safe = components.EscWaits
	}
	value, detail := patchTouches(ask.Files)
	b.fields = append(b.fields, landsInField(ask), components.CardField{
		Label: "touches", Value: value, Detail: detail, Tone: components.ToneNeutral,
	})
	// A patch the checkout moved under is shown merged, and the card says so:
	// the diff above is not what the writer wrote, and a reader who knows the
	// writer's change by heart should not be left to wonder why it reads
	// differently here (docs/interface/surfaces.md#the-agent-manager).
	if n := len(ask.Merged); n > 0 {
		b.fields = append(b.fields, components.CardField{
			Label:  "merged",
			Value:  "over " + plural(n, "file") + " that moved since it started",
			Detail: "the diff is the merge over your checkout, not the agent's original",
			Tone:   components.ToneNeutral,
		})
	}
	// An integration writer's patch overwrites both sides of the conflict it
	// was handed, which is the reconciliation and not a clash: the card says
	// whose change it settles, at the rung of a fact
	// (docs/capabilities/subagents.md#a-conflict-is-a-task-for-a-writer).
	if ask.Reconciles != "" {
		b.fields = append(b.fields, components.CardField{
			Label:  "settles",
			Value:  ask.Reconciles,
			Detail: "the agent was started to settle both changes into one",
			Tone:   components.ToneNeutral,
		})
	}
	// And a patch that touched generated files carries what their generators
	// wrote, not what the writer did, so the card names the command that
	// wrote them (docs/capabilities/subagents.md#a-writer-starts-from-your-tree).
	if len(ask.Regenerated) > 0 {
		b.fields = append(b.fields, components.CardField{
			Label:  "generated",
			Value:  "by " + strings.Join(ask.Regenerated, ", "),
			Detail: "generated files are written by their generator over your checkout, never merged",
			Tone:   components.ToneNeutral,
		})
	}
	if m.changes == nil {
		b.reversibility = "undo none — this session records no changeset"
		return b
	}
	b.reversibility = "undo yes — applying records every file on both sides"
	return b
}

// landsInField is the row that makes every other row on a routed card read
// correctly: which tree the request changes. A writer works in a checkout of
// its own and the reader's files do not move until its patch is applied; an
// agent without one is working in the reader's files right now, and a patch
// has left the worktree behind by definition.
func landsInField(ask *subagent.Ask) components.CardField {
	switch {
	case ask.Kind == subagent.AskPatch:
		return components.CardField{
			Label: "lands in", Value: "your workspace",
			Detail: "the agent's worktree is separate; this is where its work arrives",
			Tone:   components.ToneOpen,
		}
	case ask.Worktree:
		return components.CardField{
			Label: "lands in", Value: "the agent's worktree",
			Detail: "an isolated checkout; your files change only when you apply its patch",
			Tone:   components.ToneSafe,
		}
	}
	return components.CardField{
		Label: "lands in", Value: "your workspace",
		Detail: "this agent has no worktree of its own",
		Tone:   components.ToneOpen,
	}
}

// patchReason says what makes a patch the level it is, in the terms the level
// is decided in: how many of the reader's own files it rewrites, and where.
func patchReason(files []string) string {
	if len(files) == 0 {
		return "changes your workspace"
	}
	return "changes " + plural(len(files), "file") + under(files)
}

// patchTouches is the `touches` row for a patch. An edit needs none — its
// diff is the blast radius in full — but a patch's diff is routinely longer
// than the panel, and the count is the part of it that survives the fold.
func patchTouches(files []string) (value, detail string) {
	if len(files) == 0 {
		return "unknown", "the patch named no files"
	}
	value = files[0]
	if n := len(files) - 1; n > 0 {
		value += fmt.Sprintf(" and %d more", n)
	}
	return value, plural(len(files), "file") + " in your checkout"
}
