package chat

// The approval queue strip and batch approval (
// docs/interface/surfaces.md#the-approval-card). The queue has always existed
// — the approval queue existed — but it was invisible: the card said nothing
// about what was stacked behind it, so five decisions cost five identical
// keystrokes and read as one decision asked five times. This file exposes the
// stack and adds the one key that answers a category of it.
//
// Membership is decided by the same matcher the [a] session grant uses, so
// "the same way" means one thing in both features rather than two. A
// safety-flagged action belongs to no list: it is taken out and asked on its
// own, whatever else is in the queue.
//
// The key over the stack renders it as the pick-several list rather than
// answering it sight unseen: allowing four and denying two is one pass over a
// list you can see, and the alternative it replaces was all of them or six
// cards (docs/interface/surfaces.md#the-approval-card). Confirming marks
// rather than executes — the marks are read when each call reaches the head —
// because a call the list allowed can be inadmissible by the time it runs.
//
// Like the blast-radius block beside it, the strip is resolved once, when the
// decision is armed — it previews every queued call, which reads the files
// the edits would change, and View runs on every frame.

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/diff"
	"github.com/rfizzle/shhh/internal/digest"
	"github.com/rfizzle/shhh/internal/observe"
	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/radius"
	"github.com/rfizzle/shhh/internal/subagent"
	"github.com/rfizzle/shhh/internal/tools"
	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/rfizzle/shhh/internal/ui/keys"
)

// queueStripRows bounds the strip so a long queue cannot push the card off a
// short terminal; what does not fit is counted, never dropped silently. The
// bound tightens further on a short terminal, down to a floor of two items —
// below that the strip stops being a list and is only a count.
const queueStripRows = 6

// stripRows is the item bound for the terminal this session is running in.
func (m Model) stripRows() int {
	return max(min(queueStripRows, m.height/6), 2)
}

// confirmPanelBound is how tall the confirm panel may grow. The card keeps
// the 40% bound it has always had (docs/interface/principles.md#the-grammar)
// and the strip's rows sit above it: the strip is context for the decision,
// not part of it, and taking its rows out of the card would spend the
// decision's own space on the list of decisions.
func (m Model) confirmPanelBound() int {
	// The rail and the undressed draft a gated decision adds are paid for
	// here too, so the card is never the thing clipped off the bottom to
	// make room for them.
	return m.maxConfirmPanelHeight() + m.approval.strip.Rows() + m.gatedExtraRows()
}

// resolveQueue builds the strip above the card and the set the queue key
// would put on the list. cur is the decision being shown — already built by
// the caller, so its diff is not computed twice — and is the head of the
// queue it describes.
func (m Model) resolveQueue(cur *approvalRequest) (components.QueueStrip, []string) {
	calls := m.agent.PendingApprovals()
	if cur == nil || len(calls) < 2 {
		return components.QueueStrip{}, nil
	}
	kind, batchable := m.batchCategory(cur)
	// A round's spawns belong to each other whatever the grants say about
	// them: the grant categories have no answer for a spawn, and what makes
	// these one decision is that the card asks about all of them at once
	// (docs/capabilities/subagents.md#spawning-is-a-decision).
	batchable = batchable || cur.spawn != nil
	first := m.approval.total - len(calls) + 1
	label, detail := queueLabel(cur)
	items := []components.QueueItem{{
		Number: max(first, 1), Label: label, Detail: detail,
		Severity: queueSeverity(cur),
	}}
	var batch []string
	for i, tc := range calls[1:] {
		req := m.previewQueued(tc)
		label, detail := queueLabel(req)
		item := components.QueueItem{
			Number: max(first, 1) + i + 1, Label: label, Detail: detail,
			Severity: queueSeverity(req),
		}
		if m.batchesWith(cur, kind, batchable, req) {
			item.Batch = true
			batch = append(batch, tc.ID)
		}
		items = append(items, item)
	}
	// The head is marked only where the mark means something. A queue whose
	// other decisions are all of another kind leaves the key unoffered on the
	// card, and a row wearing its mark under a strip with no note would be
	// advertising a key nobody can press
	// (docs/interface/principles.md#a-key-is-inert-until-its-surface-holds-the-keyboard).
	items[0].Batch = len(batch) > 0
	strip := components.QueueStrip{Items: items, MaxRows: m.stripRows()}
	if len(batch) > 0 {
		strip.Note = fmt.Sprintf("%s lists the %d marked",
			keys.Bracket(keys.Decision.Always), len(batch)+1)
	}
	return strip, batch
}

// callBatch is where a round's rows go.
//
// A round's calls are asked for in one order and answered in another: the
// ones that need no decision run at once, together, while the queue holds
// back the ones that do. A row filed when its call was answered therefore
// landed after calls the model asked for later — two refused edits under the
// suite that was proposed after them, which reads as a session that ran the
// suite and then changed its mind.
//
// So the round's own order is written down when the round opens, and a row
// goes at the place its call had in it rather than at the end of the feed.
// The feed is the record of what the turn did and the order the turn did it
// in is part of that record (docs/interface/principles.md#one-grid). Nothing
// already drawn moves past anything else: a row only ever goes back among
// the rows of calls asked for after it.
type callBatch struct {
	// seq is each call's place in the round, counted from one, by call id. A
	// call this round did not carry is absent, and its row is filed at the
	// end like every entry that is not one of a round's calls.
	seq map[string]int
	// start is the transcript index the round's rows begin at. It is the
	// floor the walk back stops at, so a round whose announcement was silent
	// cannot reach into the round before it and file a row among its rows.
	start int
}

// openCallBatch records the order a round asked for its calls in, and where
// its rows begin. It is called once a round, after the announcement that
// titles it, because that row belongs to the round and not to any call in it.
func (m *Model) openCallBatch(calls []llm.ToolCall) {
	seq := make(map[string]int, len(calls))
	for i, tc := range calls {
		seq[tc.ID] = i + 1
	}
	m.batch = callBatch{seq: seq, start: len(m.transcript)}
}

// callPlace is where in the round the call with this id was asked for, or
// zero for a call no open round carries — a `/run` of the reader's own, or a
// call left over from a round that has closed.
func (s streamState) callPlace(id string) int { return s.batch.seq[id] }

// appendCallRow files the row one of the round's calls left behind at the
// place the call had in the round.
func (m *Model) appendCallRow(id string, e entry) int {
	e.callSeq = m.callPlace(id)
	return m.appendEntry(e)
}

// placeCall is the transcript index a row for the round's nth call goes at:
// after every row already filed for a call asked for earlier, and in front of
// the rows of the calls asked for after it.
//
// The walk stops at anything that is not a later call's row — a notice, an
// announcement, the round before this one — so a row is only ever put back
// past a contiguous run of rows it is owed a place in front of. That is what
// makes the rule safe to apply to a feed already on screen: no row that is
// drawn is drawn again somewhere else.
func (m Model) placeCall(seq int) int {
	at := len(m.transcript)
	for i := len(m.transcript) - 1; i >= m.batch.start && i >= 0; i-- {
		if m.transcript[i].callSeq <= seq {
			break
		}
		at = i
	}
	return at
}

// previewQueued describes a queued call for the strip. A call whose arguments
// will not parse is listed as what it is rather than omitted: it is still a
// decision the queue holds, and it will be reported when its turn comes.
func (m Model) previewQueued(tc llm.ToolCall) *approvalRequest {
	req, err := m.buildApprovalRequest(tc)
	if err != nil {
		return &approvalRequest{
			call: tc, kind: approvalGeneric,
			title: tc.Name, summary: "invalid arguments — will be skipped",
		}
	}
	return req
}

// skippedArgsReason is the account beside `skipped` on a call whose
// arguments would not parse.
const skippedArgsReason = "invalid arguments"

// noSubject is the target of a refused call whose arguments named nothing at
// all. The row still has to fill the column the reader is scanning, and the
// honest answer is that there was no subject — which is a different fact from
// the row being about the tool, and the one that says where to look next.
// It is dim like everything else on a refused row.
const noSubject = "(no path)"

// skippedCallEntry is the transcript's account of a call the queue refused
// before it could reach a card.
//
// It is an act's own row and not a sentence beside the acts: the call was
// one of the things the turn did, so it takes the seven fields every other
// act takes — ⊘ in the glyph column, the verb, what the call was about,
// `skipped` in the outcome with the reason beside it, and a dash where the
// duration would be, because nothing ran
// (docs/interface/principles.md#one-grid). Everything but the gutter is dim:
// a call nobody was asked about and that never happened is the quietest
// thing on the grid, and the rail stays because a refusal is a decision and
// the rail is what a reader scrolls back through a session to find
// (docs/interface/principles.md#weight-tracks-risk).
//
// Both refusals fold rather than shorten: one row, with the sentence the
// model was given underneath it and nothing dropped
// (docs/interface/principles.md#fold-never-hide). The model is handed that
// sentence whichever refusal this is, so a reader shown only the row is
// the one party to the failure who cannot tell whether the session is
// recovering or repeating itself.
//
// A file that changed since it was read is not a malformed call, and saying
// so cost the reader the one fact only they have: which editor, sibling
// session or background build touched the file. So that refusal names the
// file as its subject and what happened to it as its reason.
func (m Model) skippedCallEntry(call llm.ToolCall, err error) entry {
	// The subject goes in text, which is where a command row's subject
	// already lives: the row cannot take its target off the arguments the way
	// every accepted call's row does, because those arguments are the thing
	// that could not be honoured. What it can take off them is the path they
	// named, which most of them did name — the arguments a preview rejected
	// usually parsed as JSON and failed somewhere past it — and that is the
	// one fact that tells five refused edits apart. The tool's name is not:
	// it is already in the verb column, and five rows reading `edit_file` are
	// one mistake repeated to a reader looking at five different files
	// (docs/interface/principles.md#one-grid).
	//
	// The expansion is the sentence the model was given, verbatim — a reader
	// deciding whether the model can recover needs to see what it was
	// actually told, not a paraphrase.
	subject := noSubject
	if p := digest.Path(call.Arguments); p != "" {
		subject = m.rowPath(p)
	}
	e := entry{kind: entryTool, toolName: call.Name, text: subject, skipped: skippedArgsReason}
	var stale tools.StaleError
	if errors.As(err, &stale) {
		e.text, e.skipped = m.rowPath(stale.Path), tools.StaleReason
		e.toolResult = stale.Error()
		return e
	}
	var edit tools.ShellEditError
	if errors.As(err, &edit) {
		e.text, e.skipped = firstLine(edit.Command), shellEditReason
	}
	var long tools.LongRunningError
	if errors.As(err, &long) {
		// A command answered with the redirect: the row names the line the
		// model wrote, since that is what the reader would look for.
		var a struct {
			Command string `json:"command"`
		}
		_ = json.Unmarshal([]byte(call.Arguments), &a)
		e.text, e.skipped = firstLine(a.Command), longRunningReason
	}
	if err != nil {
		e.toolResult = err.Error()
	}
	return e
}

// longRunningReason is the account beside `skipped` on a command answered
// with the redirect to the process tool.
const longRunningReason = "long-running"

// shellEditReason is the same for a command answered with the editor.
const shellEditReason = "edit as a command"

// rowPath is a path as a transcript row writes it: relative to the session's
// workspace when it is inside it, and as it arrived when it is not — that a
// file is somewhere else is the fact worth seeing, and a relative path to it
// would hide that behind a run of "..".
func (m Model) rowPath(p string) string {
	root := m.wiring.Workspace
	if root == "" || p == "" {
		return p
	}
	rel, err := filepath.Rel(root, m.inWorkspace(p))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return p
	}
	return rel
}

// batchesWith reports whether a queued decision is answered along with the
// one the card is showing. kind and batchable are the head's category,
// resolved once by the caller because reading it costs a scope reading per
// call and the head does not change as the queue is walked.
func (m Model) batchesWith(cur *approvalRequest, kind permission.ActionKind, batchable bool, req *approvalRequest) bool {
	if !batchable {
		return false
	}
	// A call the queue list already answered is not open, so it is not part
	// of the set the card in front of the reader is asking about. It carries
	// its own answer and is carried out when it reaches the head, and a
	// reader who unchecked a row is owed that answer whatever happens to the
	// calls ahead of it — a card is armed again mid-round whenever a hook
	// asks for one, and a batch rebuilt from the queue's contents alone would
	// sweep that row back in and let the next plain key overrule it
	// (takeQueueAnswer).
	if _, answered := m.approval.batchAnswered[req.call.ID]; answered {
		return false
	}
	if cur.spawn != nil {
		return spawnsTogether(cur, req)
	}
	k, ok := m.batchCategory(req)
	return ok && k == kind && req.spawn == nil
}

// spawnsTogether reports whether two spawns are one decision. They are where
// they start the same role and everything the card would state about them
// beyond their own scope agrees — the budget, what a patch costs, the hosts
// they arrive with. One card states those once, so a child that differs in
// any of them is a different decision however alike the two calls look:
// a block standing for children it does not hold to would be the one thing on
// the card a reader cannot check
// (docs/interface/principles.md#a-stat-that-cannot-be-reported-is-left-out).
func spawnsTogether(cur, req *approvalRequest) bool {
	if req.spawn == nil || cur.spawn.Role != req.spawn.Role {
		return false
	}
	return slices.Equal(sharedSpawnFields(cur), sharedSpawnFields(req))
}

// sharedSpawnFields are the facts one card states once for every child on it:
// the whole block except the scope, which is the one answer a child has of
// its own and rides its own row.
func sharedSpawnFields(req *approvalRequest) []GatedField {
	out := make([]GatedField, 0, len(req.fields))
	for _, f := range req.fields {
		if f.Label != SpawnTouchesLabel {
			out = append(out, f)
		}
	}
	return out
}

// resolveSpawns are the children the card would start: the decision's own and
// every spawn of the round the queue marked as answered along with it, in the
// order the round asked for them.
func (m Model) resolveSpawns(cur *approvalRequest, batch []string) []components.SpawnRow {
	if cur == nil || cur.spawn == nil {
		return nil
	}
	marked := make(map[string]bool, len(batch))
	for _, id := range batch {
		marked[id] = true
	}
	rows := []components.SpawnRow{*cur.spawn}
	calls := []llm.ToolCall{cur.call}
	for _, tc := range m.agent.PendingApprovals() {
		if !marked[tc.ID] {
			continue
		}
		if req := m.previewQueued(tc); req.spawn != nil {
			rows = append(rows, *req.spawn)
			calls = append(calls, tc)
		}
	}
	nameSharedSiblings(rows, calls)
	return rows
}

// overlapAllowedScope is the clause a writer's scope ends on when its call
// allows overlap and nobody has been named as sharing its claim.
const overlapAllowedScope = " · overlap allowed"

// nameSharedSiblings reads a batch's rows against each other: a later writer
// that allows overlap and claims a path an earlier one in the same batch
// claims, that allowed it too, says whose claim it shares — what the session
// says of a live writer, which in a batch has nobody running to name yet. The
// first row of the pair keeps its wording, since the sharing is stated once,
// on the row that joins the claim. A row a live writer already named keeps
// that name, and a sibling the call left unnamed is not named for it: the
// supervisor has not chosen its name yet.
// See docs/capabilities/subagents.md#spawning-is-a-decision.
func nameSharedSiblings(rows []components.SpawnRow, calls []llm.ToolCall) {
	type claim struct {
		name  string
		paths []string
	}
	var earlier []claim
	for i := range rows {
		if !rows[i].Writer {
			continue
		}
		var args struct {
			Name    string   `json:"name"`
			Paths   []string `json:"paths"`
			Overlap string   `json:"overlap"`
		}
		if json.Unmarshal([]byte(calls[i].Arguments), &args) != nil || args.Overlap != subagent.OverlapAllowed {
			continue
		}
		paths := make([]string, 0, len(args.Paths))
		for _, p := range args.Paths {
			if p = strings.TrimSpace(p); p != "" {
				paths = append(paths, filepath.ToSlash(p))
			}
		}
		if strings.HasSuffix(rows[i].Touches, overlapAllowedScope) {
			for _, e := range earlier {
				if held, ok := subagent.ClaimOverlap(paths, e.paths); ok {
					rows[i].Touches = strings.TrimSuffix(rows[i].Touches, overlapAllowedScope) +
						" · shares " + held + " with " + e.name
					break
				}
			}
		}
		if args.Name != "" {
			earlier = append(earlier, claim{name: args.Name, paths: paths})
		}
	}
}

// batchCategory is the class a session grant ([a]) would cover, which is
// exactly the question the queue list asks of the queue — so both read it from here. A
// flagged action, and anything the grants do not cover, belongs to no batch.
func (m Model) batchCategory(req *approvalRequest) (permission.ActionKind, bool) {
	act := m.approvalAction(req)
	// A decision that leaves the working scope is never swept into a
	// batch: the queue list answers the calls the session would classify the same way,
	// and a directory nobody has put in scope is the one thing on the card
	// the reader has not already answered for.
	// A fetch is out for a reason of its own: two fetches in one queue are
	// two hosts, which is two decisions however alike the two calls look.
	// A claim is out because the list row states the call's summary and
	// not the claim's rows, which are what the person is answering.
	// See docs/capabilities/approvals-and-safety.md#the-writing-half-of-git-is-a-tool-too.
	// A write to a file the checkout's trust covers is out for the reason a
	// claim is: its card says what the change does to the next session, and a
	// list row does not.
	_, gated := permission.TrustGated(act)
	if act.SafetyFlagged || act.Kind == permission.ActionOther || act.Kind == permission.ActionFetch ||
		len(act.OutOfScope) > 0 || len(act.Claims) > 0 || gated {
		return act.Kind, false
	}
	return act.Kind, true
}

// queueLabel is the one line the strip gives an item — enough to recognise
// the decision, never enough to make it; the card below is where a decision
// is made — and the detail that rides the rating column beside it. An edit's
// diff stats go there rather than into the label, so a long path is what
// shortens on a narrow terminal.
func queueLabel(req *approvalRequest) (label, detail string) {
	switch req.kind {
	case approvalExec:
		return firstLine(req.command), ""
	case approvalDiff:
		adds, dels := diff.Stats(req.hunks)
		return firstLine(req.title), fmt.Sprintf("+%d −%d", adds, dels)
	case approvalQuestion:
		// The question, not the tool that carried it: a strip is what lets a
		// reader recognise the decision without opening the card, and two
		// queued questions both labelled `ask` would be two rows nobody can
		// tell apart (question.go).
		return firstLine(req.summary), ""
	}
	if req.title != "" {
		return firstLine(req.title), ""
	}
	return firstLine(req.summary), ""
}

// queueSeverity rates a queued item from the same resolver the card's own
// severity comes from, but without the filesystem and git reads the card's
// fields need: a strip is a list, and a list of five should not cost five
// stats and five git calls.
func queueSeverity(req *approvalRequest) components.Severity {
	switch req.kind {
	case approvalExec:
		return outlineSeverity(commandReadings(req))
	case approvalDiff:
		return components.SeverityMedium
	case approvalMemory:
		return components.SeverityNone
	}
	// A write-tier call is rated by its own fields, as its card is
	// (genericRadius): its command is a deny line, not a shell line.
	if req.command != "" && !req.write {
		return outlineSeverity(commandReadings(req))
	}
	for _, f := range req.fields {
		if f.Open {
			return components.SeverityMedium
		}
	}
	return components.SeverityLow
}

// outlineSeverity is the strictest level any reading of a command gets.
func outlineSeverity(readings []string) components.Severity {
	worst := components.SeverityNone
	for _, reading := range readings {
		worst = max(worst, severityOf(radius.Outline(reading).Level))
	}
	return worst
}

// queuePosition is the card title's "(2 of 5)": where this decision sits in
// the round, which the strip's dots — drawn over what is left — cannot say.
func (m Model) queuePosition() string {
	remaining := m.agent.QueuedApprovals()
	if remaining < 2 && m.approval.total < 2 {
		return ""
	}
	total := max(m.approval.total, remaining)
	return fmt.Sprintf("%d of %d", max(total-remaining+1, 1), total)
}

// queueList is the queue behind the card, open as the list that answers it:
// the rows the reader is checking and unchecking, and the calls they stand
// for. It is a struct of its own held by a pointer that is nil while the list
// is down, the way every other mode with state of its own is (model.go).
type queueList struct {
	// sel is the pick-several list. It is a pointer and written through as
	// one, the way the question card holds its own (question.go): the ticks
	// are the reader's answer being assembled and there is nothing to be
	// gained by copying it out and back on every keystroke.
	sel *components.MultiSelect
	// ids are the calls the rows stand for, in the rows' order — ids[0] is
	// the decision the card is showing and the rest are queued behind it. The
	// list is answered by walking these rather than by reading labels back
	// off the rows, so a row's wording and the call it answers can never come
	// apart.
	//
	// A row the list could not take carries no id: it is counted at the end
	// and is not one of these.
	ids []string
}

// openQueueList opens the queue as the list. The rows are exactly the ones
// the strip marked — the reader has been looking at that membership since the
// card was armed, and a key that opened a different set than the one it
// advertised would be the key answering a question nobody asked.
//
// Everything starts checked, because that is the answer the key used to give
// on its own: a reader who learned it as "the rest like this one" presses it,
// sees the set, and enter is still that answer.
func (m Model) openQueueList() (tea.Model, tea.Cmd) {
	req := m.approval.request
	if req == nil || len(m.approval.batch) == 0 {
		return m, nil
	}
	marked := make(map[string]bool, len(m.approval.batch))
	for _, id := range m.approval.batch {
		marked[id] = true
	}
	label, detail := queueLabel(req)
	opts := []components.SelectOption{{Label: label, Meta: detail}}
	rated := []components.Severity{queueSeverity(req)}
	ids := []string{req.call.ID}
	apart := 0
	for _, tc := range m.agent.PendingApprovals() {
		if tc.ID == req.call.ID {
			continue
		}
		if !marked[tc.ID] {
			// Flagged, out of scope, a fetch, or simply another kind of act:
			// it is asked on its own card and is counted here rather than
			// dropped, so the list never implies the queue ends where it does
			// (docs/interface/principles.md#fold-never-hide).
			apart++
			continue
		}
		queued := m.previewQueued(tc)
		label, detail := queueLabel(queued)
		opts = append(opts, components.SelectOption{Label: label, Meta: detail})
		rated = append(rated, queueSeverity(queued))
		ids = append(ids, tc.ID)
	}
	if apart > 0 {
		opts = append(opts, components.SelectOption{
			Label: apartRow(apart), Meta: "each is its own card", Dim: true,
		})
		rated = append(rated, components.SeverityNone)
	}
	sel := components.NewMultiSelect(queueListTitle, opts)
	for i := range ids {
		sel.Checked[i] = true
	}
	sel.Severities = rated
	// The list windows inside the same forty per cent every decision is drawn
	// in (docs/interface/principles.md#one-interaction-panel): a queue of
	// twenty scrolls behind the markers the rest of the package uses rather
	// than pushing the keys that answer it off the screen.
	sel.MaxLines = m.maxConfirmPanelHeight()
	// Nothing checked is an answer here, and it is "deny all of them". This
	// list is setting what happens to each row rather than choosing among
	// them, so refusing an empty answer would leave the reader no way to say
	// the one thing the old key could never say.
	sel.AllowNone = true
	m.approval.list = &queueList{sel: sel, ids: ids}
	m.syncViewport()
	return m, nil
}

// queueListTitle says what enter does, because that is the fact a reader
// needs before they press it and the boxes alone do not carry it: a tick is
// an allow and an empty box is a denial, not a row left for later.
const queueListTitle = "Allow the checked, deny the rest"

// apartRow is the count of queued decisions the list could not take. They are
// named as what they are — decisions asked on their own — rather than as rows
// that were removed, because from the reader's side nothing was taken away:
// each of them still arrives as its own card.
func apartRow(n int) string {
	if n == 1 {
		return "1 asked on its own"
	}
	return strconv.Itoa(n) + " asked on their own"
}

// updateQueueList routes a key while the list holds the keyboard. Every key
// is the selector's while it is up — the card's own letters included, because
// a surface that holds the keyboard answers its own keys and not those of the
// one it is standing in front of
// (docs/interface/principles.md#a-key-is-inert-until-its-surface-holds-the-keyboard).
func (m Model) updateQueueList(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	open := m.approval.list
	done, res := open.sel.Update(msg)
	if !done {
		m.syncViewport()
		return m, nil
	}
	if res.Canceled {
		// Back to the card with the queue exactly as it was: nothing
		// answered, nothing marked, and the decision the card is showing
		// still waiting
		// (docs/interface/principles.md#esc-is-always-the-safe-answer).
		m.approval.list = nil
		m.syncViewport()
		return m, nil
	}
	return m.answerQueueList(res.Indices)
}

// answerQueueList carries out the list: the checked rows are allowed and the
// unchecked denied, each by the path the same answer takes on a card of its
// own.
//
// Only the head is acted on now, because only the head is at the head. The
// rest are marked and read when their turn comes, which is the property the
// key had before it was a list: a call allowed here may be inadmissible by
// the time it runs — a preceding call changed the tree, a hook fired, the
// mode moved — and the queue drains front to back so that every one of them
// is asked those questions again where the answers are current.
func (m Model) answerQueueList(idx []int) (tea.Model, tea.Cmd) {
	open := m.approval.list
	m.approval.list = nil
	checked := make(map[int]bool, len(idx))
	for _, i := range idx {
		checked[i] = true
	}
	if m.approval.batchAnswered == nil {
		m.approval.batchAnswered = make(map[string]bool, len(open.ids))
	}
	for i, id := range open.ids[1:] {
		m.approval.batchAnswered[id] = checked[i+1]
	}
	req := m.approval.request
	if req == nil {
		return m, nil
	}
	if !checked[0] {
		// The reader's own no, drawn as one: the same row, the same reason
		// code and the same result the plain key produces
		// (docs/capabilities/approvals-and-safety.md#denials-are-two-different-facts).
		return m.declineApproval()
	}
	m.recordDecision(observe.DecisionAllow, observe.ReasonUserBatch)
	if req.kind == approvalExec {
		return m.executeRun()
	}
	return m.executeApprovedTool()
}

// answerSpawnSet marks the round's other spawns with the answer just given at
// the card. That card asked about all of them, a row per child, so [y] is the
// answer to the set and [n] refuses the set; each peer is carried out when it
// reaches the head, which is what a marked call has always done
// (docs/capabilities/subagents.md#spawning-is-a-decision).
//
// It is called where the reader answers the card and nowhere else. A decision
// the queue list answered carries that list's own marks, row by row, and a
// head a rule answered was never a card anybody read.
func (m *Model) answerSpawnSet(allow bool) {
	req := m.approval.request
	if req == nil || req.spawn == nil || len(m.approval.batch) == 0 {
		return
	}
	if m.approval.batchAnswered == nil {
		m.approval.batchAnswered = make(map[string]bool, len(m.approval.batch))
	}
	for _, id := range m.approval.batch {
		m.approval.batchAnswered[id] = allow
	}
}

// takeQueueAnswer reports how the list answered this call, if it answered it,
// consuming the answer either way.
//
// An allow is re-checked here rather than trusted: it was given before the
// calls ahead of this one ran, and plan mode, a safety flag or a path outside
// the working scope may have arrived since. A refused allow falls through to
// the policy below it and is asked afresh, which is what happens to a call
// nobody answered.
//
// A denial needs no such check. Nothing that could have changed makes a
// refused call admissible, and a reader who unchecked a row is owed that
// answer whatever the tree did in the meantime.
func (m *Model) takeQueueAnswer(req *approvalRequest) (allow, answered bool) {
	mark, ok := m.approval.batchAnswered[req.call.ID]
	if !ok {
		return false, false
	}
	delete(m.approval.batchAnswered, req.call.ID)
	if !mark {
		return false, true
	}
	act := m.approvalAction(req)
	// A claim is answered on its own card: a tick on a list row stood for
	// the call's summary, and the claim's rows are what is being asked.
	// See docs/capabilities/approvals-and-safety.md#the-writing-half-of-git-is-a-tool-too.
	if _, gated := permission.TrustGated(act); m.turnMode().ReadOnly() || act.SafetyFlagged || len(act.OutOfScope) > 0 || len(act.Claims) > 0 || gated {
		return false, false
	}
	return true, true
}

// armConfirm shows the confirm prompt for the pending decision, resolving the
// queue strip and the set the queue key would list alongside it.
func (m *Model) armConfirm(req *approvalRequest) {
	m.approval.strip, m.approval.batch = m.resolveQueue(req)
	m.approval.spawns = m.resolveSpawns(req, m.approval.batch)
	// The block was resolved before the set was known, and a card drawing a
	// row per child states its reason from what it draws.
	if len(m.approval.spawns) > 1 {
		m.approval.blast = m.genericRadius(req, true)
	}
	// A fan-out card draws a row per child, so a strip over it listing the
	// same children would put every decision on the screen twice inside a
	// panel bounded to two fifths of the terminal
	// (docs/interface/principles.md#one-interaction-panel). The strip stays
	// wherever it still has something to say — a decision of another kind
	// queued behind the fan-out is exactly what it is for.
	if len(m.approval.spawns) > 1 && len(m.approval.spawns) >= len(m.approval.strip.Items) {
		m.approval.strip = components.QueueStrip{}
	}
	// A list open over the last decision is not a list over this one: it was
	// answered, or escaped, before this card was armed.
	m.approval.list = nil
	// setTurnState resets the card's scroll along with the keyboard: every
	// arrival at a decision passes through it, this one included.
	m.setTurnState(stateConfirmRun)
	m.syncViewport()
}

// clearQueueStrip drops the strip for a decision that has no queue behind it
// — /run, which is the user's own command and never queued — and with it the
// list, which is that strip opened and cannot outlive it.
func (m *Model) clearQueueStrip() {
	m.approval.strip, m.approval.batch, m.approval.list = components.QueueStrip{}, nil, nil
}
