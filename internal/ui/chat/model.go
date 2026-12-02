package chat

import (
	"context"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"github.com/rfizzle/agentcore/agent"
	"github.com/rfizzle/agentcore/retry"
	"github.com/rfizzle/llm"
	llmattachment "github.com/rfizzle/llm/attachment"
	"github.com/rfizzle/llm/effort"
	"github.com/rfizzle/llm/failure"
	"github.com/rfizzle/shhh/internal/ask"
	"github.com/rfizzle/shhh/internal/attachment"
	"github.com/rfizzle/shhh/internal/changeset"
	"github.com/rfizzle/shhh/internal/clipboard"
	"github.com/rfizzle/shhh/internal/digest"
	"github.com/rfizzle/shhh/internal/hook"
	"github.com/rfizzle/shhh/internal/logs"
	"github.com/rfizzle/shhh/internal/nudge"
	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/plan"
	"github.com/rfizzle/shhh/internal/project"
	"github.com/rfizzle/shhh/internal/quality"
	"github.com/rfizzle/shhh/internal/storage"
	"github.com/rfizzle/shhh/internal/subagent"
	"github.com/rfizzle/shhh/internal/tools"
	"github.com/rfizzle/shhh/internal/tree"
	"github.com/rfizzle/shhh/internal/ui/caps"
	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/rfizzle/shhh/internal/ui/keys"
)

// sessionNameLayout is how a session that was never named is called in the
// store: the moment it began, to the second. Every session gets a slot of its
// own — the autosave used to go to one shared slot, which meant each new
// session silently overwrote the last and `--resume` only ever had one thing
// to offer. `--continue` reopens whichever slot was written most recently.
const sessionNameLayout = "2006-01-02 15:04:05"

// newSessionName is what a fresh conversation is called before the store has
// been asked for it. It is the clock and nothing else: the timestamp is for
// the person reading a listing, and what makes it unique is the store's
// claim, which is the only party that can see the other sessions.
// See docs/capabilities/sessions-and-memory.md#a-slot-belongs-to-one-session.
func newSessionName() string {
	return time.Now().Format(sessionNameLayout)
}

// DefaultMaxToolRounds bounds how many consecutive tool-call rounds one user
// turn may trigger before the loop pauses for fresh input
// (behavior.max_tool_rounds overrides it).
const DefaultMaxToolRounds = agent.DefaultMaxToolRounds

type StreamFunc = agent.StreamFunc
type ToolExecutor = agent.ToolExecutor

type state int

const (
	stateInput state = iota
	stateStreaming
	stateConfirmRun
	stateRunningCmd
	// stateClassifying: the auto-mode permission classifier is
	// deciding whether the pending approval may run without a prompt.
	stateClassifying
	// statePlanApprove: a completed planning response is awaiting the user's
	// decision — execute, keep planning, or reject.
	statePlanApprove
	// stateFocus: focus mode (docs/interface/surfaces.md#reading-mode) —
	// j/k moves a selection cursor over expandable transcript rows, enter
	// expands/collapses in place, esc returns to the input.
	stateFocus
	// stateDiffFull: a diff is showing full screen (
	// docs/interface/surfaces.md#the-diff-view) — from a transcript edit
	// row, an approval's [enter], or /diff.
	stateDiffFull
	// stateOutputFull: a row's whole output is showing full screen (
	// docs/interface/surfaces.md#the-activity-row) — the depth past the
	// in-place body, from reading mode's [enter] or a command card's [enter].
	stateOutputFull
	// statePick: a generic slash-command picker (/model, /permissions) is
	// showing.
	statePick
	// stateModelList: bare /model is querying the provider's /v1/models
	// endpoint before opening the picker; esc cancels back to input.
	stateModelList
	// stateReview: review mode (
	// docs/interface/surfaces.md#the-turns-close) — the file list and hunk pane
	// of what a turn changed, with staging per hunk. A takeover: full width, the
	// rail hidden, esc returns.
	stateReview
	// stateTodoPropose: the proposals card from a bare /todo add is showing —
	// the session read into backlog items, checked ones written on enter.
	stateTodoPropose
	// statePersona: the profile drafter has the screen — the brief, the
	// drafter's questions, the wait, and the draft on its card
	// (docs/interface/surfaces.md#the-profile-drafter). It is a takeover
	// because every step of it is typed into, so the input it would borrow
	// is the input it has to own.
	statePersona
	// stateTodoPause: a backlog run is paused on the person — the plan, the
	// questions and the size are showing, with go ahead / re-plan / stop.
	stateTodoPause
	// stateQuitConfirm: the inline confirm quitting over a live turn asks
	// through (docs/interface/surfaces.md#the-inline-confirm) — a surface,
	// so the turn keeps running while the question is up.
	stateQuitConfirm
	// stateUndoConfirm: the inline confirm an undo asks through (inline
	// confirm) — what it would restore, what has drifted since, and esc to
	// decline. It borrows the bottom panel, not the transcript.
	stateUndoConfirm
	// stateInboundHold: a line another session sent is waiting on its card
	// for the person to pass on or drop (inbound.go). It borrows the bottom
	// panel, so the turn keeps running under it.
	stateInboundHold
	// stateKeyEntry: the masked key prompt an auth failure's [k] opens
	//. It borrows the bottom panel; esc keeps the old key.
	stateKeyEntry
	// stateChatGPT: the ChatGPT plan's panel — waiting on the browser, a
	// sign-in that came back without plan use, or the one-time confirmation
	// that the plan is paying (chatgpt.go). It borrows the bottom panel.
	stateChatGPT
	// statePressure: the context-pressure card is up — the
	// occupancy, where the window went, and the three answers. It borrows
	// the bottom panel; esc keeps going.
	statePressure
	// stateRetryWait: the turn is waiting out a bounded retry behind the
	// countdown meter. It is a stage of the turn, not a
	// surface — but nothing is streaming and the input is not live, so the
	// wait owns the keyboard for the two keys it offers.
	stateRetryWait
	// stateCloseGate: the turn's work is done and the repository's own
	// checks are running over it. It is a stage of the turn and not a
	// surface — the turn's accounting is still open, because the verdict
	// belongs on the close row and a failing one may still earn the turn
	// another round (gate.go).
	stateCloseGate
	// stateContext: the context surface is up — the window drawn as a
	// wrapped meter, the categories beside it, and the tool breakdowns
	// folded under both. A takeover: full width, the rail hidden, esc
	// returns. It reads the session and changes nothing in it.
	stateContext
	// statePreview: a staged attachment is showing full-pane — a
	// picture, or the text of a file or a paste. It is the one surface that
	// is opened by naming a file rather than by a key, because the chip it
	// belongs to has no key of its own.
	statePreview
	// statePasteView: a staged paste is open for reading, on the pane, under
	// the labelled rail that names how far through it the reader is. It is
	// the surface the fold in the draft leads to (preview.go), and unlike
	// the preview above it, it scrolls and can drop what it is showing.
	statePasteView
	// stateScaffold: the card offering to write this project's `.shhh`
	// context file is up (scaffold.go). It is a takeover because the reader
	// asked for it — from the start screen's third row or by typing /init.
	stateScaffold
	// statePasteDrop: the selector a bare `/paste drop` opens over the
	// staged chips — checked ones are dropped on enter, esc drops none. The
	// one-chip case asks through the inline confirm instead.
	statePasteDrop
	// stateBacklog: the backlog screen is up — the project's items on the
	// left and the one under the pointer on the right. A takeover: full
	// width, the rail hidden, esc returns. It can be opened over a running
	// turn, and the keys that would change a file are inert while it is
	// (todo.go).
	stateBacklog
	// stateTodoDraft: one proposed backlog item is on a card — its header
	// fields as rows a key changes in place, its body rendered under them,
	// and enter writing the file (todoadd.go). It is opened by /todo new and
	// from the proposals card, where it sets one proposal's header.
	stateTodoDraft
	// stateTodoGroom: the card a reading of one backlog item against the
	// tree leaves — its verdicts as a diff of single lines, checked ones
	// written on enter and nothing written on esc (todogroom.go).
	stateTodoGroom
	// stateSources: the sources screen is up — the ledger of what this
	// session read, grouped by host, with the row the pointer is on beside
	// it. A takeover like the context surface: full width, the rail hidden,
	// esc returns, and it changes nothing.
	stateSources
	// stateSafety: the safety reading is up — the session's whole boundary,
	// each section in its owning command's words. A takeover like the
	// sources screen: full width, the rail hidden, esc returns, and it
	// changes nothing (safety.go).
	stateSafety
	// stateNotes: the notes screen is up — the session's shared notebook,
	// grouped by the agent that wrote each note, with the note the pointer
	// is on beside it. A takeover like the sources screen: full width, the
	// rail hidden, esc returns. It is the one of the three that can change
	// what the session holds, and it asks before it does (notes.go).
	stateNotes
	// stateConfig: the settings screen is up — `shhh config`'s own staged
	// edit surface, reached from inside a session (config.go). It is the one
	// takeover here that can write a file, and it writes it on `[ctrl+s]` alone.
	stateConfig
	// stateEditor: a file is open in the editor pane over the feed, and the
	// pane is typed into (edit.go). Every letter is the file's while it is
	// up, and a save goes through the write tool's own path.
	stateEditor
	// stateQuestion: the model has asked something and the card is up
	// (question.go). It is a decision and not a surface — the turn is
	// blocked on the call, not parked under a screen — so it arrives the way
	// an approval arrives and is answered the same way.
	stateQuestion
	// stateCommitCard: the card a turn's changed-files row opens — the
	// message that will be written, what will be staged, what will
	// deliberately not be, and the fact that nothing is pushed (commit.go).
	// It is a takeover because the key that opened it was pressed in
	// reading mode, so the keyboard had already left the draft.
	stateCommitCard
	// stateCommitMessage: that card's proposed message opened as a draft.
	// Every letter is text while it is up, which is why it is a state of its
	// own rather than a flag on the card.
	stateCommitMessage
	// stateRewindScope: the card the /rewind picker opens once a turn has
	// been taken — what a restore puts back, what leaves the window, and the
	// three answers (docs/interface/surfaces.md#the-rewind). It is a
	// takeover: the picker already held the keyboard, so every letter on it
	// is live.
	stateRewindScope
	// stateKeyList: `?` on a card that holds the keyboard, or in reading
	// mode — the surface's whole register with the glyph legend under it, on
	// the pane (keylist.go). It borrows the screen, and the same key or esc
	// goes back to the surface it was opened over.
	stateKeyList
	// stateSteps: the steps screen is up — the session's own working list,
	// each step beside what the transcript recorded for it. A takeover like
	// the sources screen: full width, the rail hidden, esc returns, and it
	// changes nothing (worksteps.go).
	stateSteps
	// stateReadings: the readings screen is up — every reading the session
	// has taken of its own run. A takeover like the steps screen: full width,
	// the rail hidden, esc returns, and it changes nothing (readings.go).
	stateReadings
	// stateTurns: the turns screen is up — every turn the session has run,
	// as its close row reads it. A takeover like the readings screen: full
	// width, the rail hidden, esc returns, and its [enter] opens a turn's
	// review, whose own esc comes back here (turns.go).
	stateTurns
	// stateQueue: the keyboard is in what is queued for the turn — every
	// message typed while it runs and not yet sent, with the pointer on
	// one to pull back into the draft or cancel (msgqueue.go). It borrows the
	// bottom panel, so the turn keeps running and delivering under it.
	stateQueue
	// stateAlerts: the alerts screen is up — every alert the session has
	// had, standing and superseded, each with the runs behind it. A takeover
	// like the turns screen: full width, the rail hidden, esc returns, and it
	// changes nothing (alerts.go).
	stateAlerts
	// stateSetup: the card offering to install what the checkout's
	// toolchain declaration names is up (toolchain.go). A takeover like the
	// scaffold card, because the reader asked for it — from the start
	// screen's offer or by typing /setup.
	stateSetup
	// stateKeyPopup: the key list is up — every key the register binds, by
	// group, filtered as it is typed into. It borrows the bottom panel the
	// way the palette does, so the draft under it is untouched and the turn
	// keeps running (keypopup.go).
	stateKeyPopup
	// stateSpend: the spend screen is up — the session's whole bill, by
	// model, by child and by turn. A takeover like the alerts screen: full
	// width, the rail hidden, esc returns, and its [enter] opens a turn on
	// the turns screen (stats.go).
	stateSpend
	// stateTools: the tools screen is up — every source this session's tools
	// came from, with what each brought or why it did not. A takeover like
	// the spend screen: full width, the rail hidden, esc returns, and its [a]
	// records the checkout's trust answer after asking (tools.go).
	stateTools
	// stateToolchainDraft: the card offering to write the toolchain
	// declaration a model drafted from the checkout, or the changes it
	// proposes to one (toolchaindraft.go). A takeover like the scaffold
	// card, because the reader asked for it — from the start screen's offer
	// or by typing /toolchain.
	stateToolchainDraft
	// stateFlakes: the flakes screen is up — every check that failed and
	// passed on its rerun in this checkout, with how many times. A takeover
	// like the readings screen: full width, the rail hidden, esc returns,
	// and it changes nothing (gate.go).
	stateFlakes
	// stateProposals: the patterns screen is up — what this checkout's
	// sessions kept doing, each offered as a memory, an allowlist line or a
	// skill. A takeover like the flakes screen; enter opens a proposal's
	// card (patterns.go).
	stateProposals
	// stateProposal: one proposal's card, opened from that screen. A
	// takeover like the scaffold card, because the reader asked for it.
	stateProposal
	// stateHandoff: the card a /handoff puts its draft on — kept on the
	// slot on yes, opened in $EDITOR on [e], kept nowhere on esc
	// (handoff.go). A takeover like the toolchain draft card, because the
	// reader asked for it.
	stateHandoff
	// stateRail: the rail in full is up — every block, nothing shed, over the
	// pane (rail.go). A takeover like the readings screen: full width, esc
	// returns, and it changes nothing. The rail's foot line opens it, and
	// the same cell closes it.
	stateRail
	// stateManager: the process manager is up — the processes the session
	// started and the calls in flight, each one a key from its output and a
	// key from its stop (manager.go). A takeover like the tools screen; the
	// turn goes on underneath it.
	stateManager
)

// minPanelHeight is the fewest rows the bottom panel takes: what a surface
// with less than that to draw is padded out to, and the floor under every
// bound the panel is grown against. It was the draft box's fixed height until
// the box began to follow its own content (frame.go, minDraftRows), and the
// panel's own floor is what the number has meant since. A one-line hint left
// by a full-screen surface is not held to it — that hint follows the box down
// to its resting row (approval.go, resolvePanel).
const minPanelHeight = 3
const headerHeight = 1
const dividerHeight = 1
const statusBarHeight = 1

// resizeSettle is how long the terminal size must hold still before the whole
// history is re-wrapped at it. A drag delivers a size per column crossed, and
// the full re-render is the only expensive part of answering one; the frame
// and rectangles move immediately. A constant rather than a setting — it is a
// property of how terminals report drags, not a preference.
const resizeSettle = 120 * time.Millisecond

// resizeSettledMsg is the settle window closing. The sequence number keeps a
// settle scheduled during the drag from rendering at a width the drag has
// already left.
type resizeSettledMsg struct{ seq int }

const horizontalPadding = 2

// keepaliveMsg is a batch of a gateway's pings and nothing else, with no
// terminal event beside it: something arrived that draws nothing, and the
// stall the turn may be in is not over.
type keepaliveMsg struct{}

type tokenMsg struct {
	text string
	// think is reasoning text from the same batch. It rides the token message
	// rather than a message of its own because the two arrive interleaved on
	// one channel, and two messages would be two repaints of one frame.
	think string
	// final carries a terminal event (doneMsg, streamErrMsg, toolCallsMsg)
	// that arrived in the same batch, so it isn't lost when tokens are drained.
	final tea.Msg
}
type doneMsg struct {
	usage *llm.Usage
	// stop is why the model stopped writing. It matters here for one value:
	// a reply cut off at the output ceiling is half an answer, and the
	// session offers to have it finished rather than filing it as the whole
	// one (resume.go).
	stop llm.StopReason
}

// streamErrMsg carries a failed stream back to the session. calls are the
// tool calls the model had *finished* writing before the wire broke, which is
// what makes continuing from a drop possible; it is empty for every
// failure that never got that far.
type streamErrMsg struct {
	err       error
	calls     []llm.ToolCall
	reasoning []llm.ReasoningBlock
}

// retryTickMsg is defined with the rest of the retry path in resume.go.
type streamStartedMsg struct {
	events eventStream
	cancel context.CancelFunc
}
type toolCallsMsg struct {
	calls     []llm.ToolCall
	usage     *llm.Usage
	reasoning []llm.ReasoningBlock
	// stop is why the model stopped writing. A round of calls that ended at
	// the output ceiling has lost whatever the model had not finished
	// writing, and the round runs what survived under a notice saying so.
	stop llm.StopReason
}
type toolResultsMsg struct {
	runID   int
	results []agent.ToolResult
}
type cmdDoneMsg struct {
	runID    int
	command  string
	output   string
	exitCode int
	result   tools.ExecResult
	duration time.Duration
	// local: a `!!` run — the output lands in the transcript and never in
	// the conversation (bang.go).
	local bool
	// ranIn says where a command the reader typed ran when that was not this
	// machine: the sandbox container (run.go). Empty is the plain runner.
	ranIn string
	// end is how the command ended where its exit code cannot say, read off
	// the context it ran on while that context is still to hand (run.go).
	end commandEnd
	// work is what an assistant command changed in the tree, read either
	// side of it (cmdwork.go). Empty for a command the reader typed.
	work commandWork
}
type initialPromptMsg struct{}

// modelListMsg carries the provider's live model list back to the /model
// picker; err falls the session back to the curated catalog.
type modelListMsg struct {
	names []string
	err   error
}

// classifierDoneMsg carries the auto-mode classifier's verdict for the
// pending approval.
type classifierDoneMsg struct {
	runID   int
	verdict permission.ClassifierVerdict
}

// preToolHookMsg carries what the hooks in front of a gated call came to.
// The request rides on the message rather than on the model because the
// hooks may have rewritten its arguments, and the card is built again from
// what will actually run (approval.go).
type preToolHookMsg struct {
	runID   int
	req     *approvalRequest
	verdict hook.Verdict
	// checked is set once a rewrite has been through the tool's check, so
	// the answer is applied once and its notes are not said twice.
	checked bool
}

// gateCheckMsg carries what a gated tool's check in front of its card came
// to (approval.go). The call rides on it because the queue has already taken
// it; after is the hook answer waiting on a rewritten call's check.
type gateCheckMsg struct {
	runID int
	call  llm.ToolCall
	after *preToolHookMsg
	err   error
}

// preCompactMsg carries what the hooks in front of a compaction came to. The
// compaction it was asked about rides on it, so an answer that arrives after
// that compaction was cancelled or replaced is recognised as somebody else's
// (context.go).
type preCompactMsg struct {
	run     *compactStart
	verdict hook.Verdict
}

// hookNotesMsg carries what a seam's hooks said where nothing waits on the
// answer: the seam behind a compaction, whose act has already happened.
type hookNotesMsg struct {
	verdict hook.Verdict
}

type entryKind int

const (
	entryUser entryKind = iota
	entryAssistant
	entryTool
	entrySystem
	entryError
	entryCommand
	// entryDiff: an applied edit/write rendered as a diff row.
	entryDiff
	// entryTurnClose: the rows a finished turn ends with.
	entryTurnClose
	// entryFailure: a classified provider failure rendered as a recovery row
	//. It is a row, not a modal, because it is part of the turn.
	entryFailure
	// entryStreamDrop: a reply that stopped halfway, rendered as the `stream`
	// recovery row and holding the partial it offers to continue from. Both
	// ways a reply stops halfway draw it — a wire that broke and a model that
	// filled its output budget — because what is on offer is the same offer
	// (resume.go).
	entryStreamDrop
	// entryRoundPause: a turn that stopped at its tool-round ceiling,
	// rendered as the `rounds` recovery row. It stands in for
	// the turn's close block rather than sitting above one.
	entryRoundPause
	// entryFanout: the block a round that spawned two or more children
	// renders instead of their separate rows. It holds only the
	// batch number — the lanes are read off the supervisor every render.
	entryFanout
	// entryThink: the reasoning a round did, drawn as dimmer prose on bare
	// screen (think.go). It holds the readable text; the blocks the next
	// request replays are the agent's, not this entry's.
	entryThink
	// entrySummary: a session reading, folded into one activity row
	// (summary.go). The rail draws the latest reading bounded to three lines;
	// this is where a longer one can be read whole, and where the readings
	// before it are still on record.
	entrySummary
	// entryCompactSummary: the receipt a compaction left, and the summary it
	// produced, quoted under it (context.go). One entry rather than two,
	// because it is one act: the row states what the compaction did, the
	// fold line under it counts what it folded away, and the summary is what
	// the model wrote in place of it — the model's own words and not a turn,
	// since nothing was asked for them, so they are drawn italic and
	// indented instead of under an Assistant heading.
	entryCompactSummary
	// entryTodoRun: the backlog run, one row for the whole of it, updated in
	// place as the run moves through its stages (todorun.go). It holds a
	// handle on the run's own state rather than a copy of it, the way the
	// fan-out block holds a batch number.
	entryTodoRun
	// entryRewound: the turns a rewind took back, held as one fold on the
	// transcript beside the branch that keeps them (rewind.go). The rows
	// are the fold's own and not the transcript's, so nothing that counts
	// turns or reads verdicts off the transcript sees them; they are out of
	// the window, and [r] on the fold puts them back.
	entryRewound
	// entryTray: one attachment a sent message carried, on its own row under
	// the message (attachments.go). A row of its own rather than a line of
	// the message's, because each one is a stop for reading mode's cursor
	// and a target for a click, and both of those name an entry.
	entryTray
	// entryRetry: the line a retry of a failed turn leaves where the
	// reader's words would stand, saying what it asks again (failure.go).
	// The model it names, where the retry is on another one, is failModel.
	entryRetry
	// entryPicture: a picture a call's result carried, filed straight after
	// the call's row (card.go). An entry of its own rather than a field of
	// the call's, because it is a stop for reading mode's cursor and a
	// target for a click, and both of those name an entry; the card draws
	// it as a footer row.
	entryPicture
	// entryPlan: the approved plan, drawn as a card where it was approved
	// (planrun.go). It holds the run rather than a copy of its steps, so
	// the rows tick as the run reaches them.
	entryPlan
)

// entry is one transcript item, stored raw so the history can be re-rendered
// at any width (e.g. after a terminal resize).
type entry struct {
	kind       entryKind
	text       string
	toolName   string
	toolArgs   string
	toolResult string
	exitCode   int
	// end is how a command ended where its exit code cannot say — the
	// reader's cancel, the ceiling, a signal from outside (activity.go).
	// Empty on every command that exited on its own.
	end commandEnd
	// commandResult keeps the pre-start failure distinct from a negative status
	// while toolResult remains the raw detail the activity row displays.
	commandResult tools.ExecResult
	// localRun marks a command row whose output stayed out of the
	// conversation — a `!!` run (bang.go), or a dry run asked for at a card
	// (run.go) — which its outcome says.
	localRun bool
	// ranIn is cmdDoneMsg.ranIn kept for the row, which says it.
	ranIn string
	// recorded is what the bracket round an assistant command recorded, in
	// the words its row's outcome carries: `2 files recorded` (cmdwork.go).
	recorded string
	// duration is how long the tool call or command ran, shown on its
	// activity row; zero hides it.
	duration time.Duration
	// expanded shows the full tool/command output instead of the truncated
	// block; toggled from focus mode.
	expanded bool
	// trayed marks a user row with attachment rows under it. The rule that
	// closes the message is then drawn under the last of them rather than
	// under the words, so the tray stays the message's own.
	trayed bool
	// fold is the attachment an entryTray row stands for: what the message
	// carried, the bytes included, and — for text — the lines it opens to
	// (docs/interface/surfaces.md#the-input-frame). Nil on every other row.
	fold *pasteFold
	// diff is the entryDiff viewer; a pointer so focus-mode
	// expansion state survives re-renders.
	diff *components.DiffView
	// close is the entryTurnClose block: the raw counts a turn ended
	// with, so the rows re-render at any width like every other entry, and
	// turn is the turn it closed — what its review and its commit act on.
	close *components.TurnClose
	turn  int64
	// from is the first turn the close folds, where a steer made the run
	// more than one turn; zero reads as the turn alone.
	from int64
	// restored marks a close block put back for a resumed conversation
	// (restoreTurnClose): it carries the turn's files and none of its
	// figures, which were never saved, so the turns screen draws it as a
	// turn whose figures were not kept rather than as one that cost nothing.
	restored bool
	// fail is the classified provider failure behind an entryFailure row
	//. It is stored as the classification rather than as rendered
	// text, so the row re-renders at any width and the offered keys stay
	// derived from the class rather than parsed back out of a string.
	fail *failure.Failure
	// failAfter and failModel are what a failure card's header names, read
	// when the failure landed: what the turn had done before it broke, and
	// the model it was on. They are kept rather than read at render time
	// because both move — a provider switch changes the model, and a retry
	// adds calls to the turn — and the card states the failure as it was.
	failAfter, failModel string
	// resume is what a dropped stream kept behind an entryStreamDrop row: the
	// partial text and the finished tool calls. It is a pointer so
	// that taking the offer marks this row spent wherever it is rendered from.
	resume *streamResume
	// pause is where a turn stopped at its round limit, behind an
	// entryRoundPause row. A pointer for the same reason: granting
	// the rounds spends the offer wherever the row is rendered from.
	pause *roundPause
	// fanout is the batch behind an entryFanout block. The lanes are
	// not stored: they are read off the supervisor at render time, which is
	// what keeps them live and what lets the block re-render at any width.
	fanout *fanoutBatch
	// plan is the approved plan behind an entryPlan card.
	plan *planCard
	// intervened is the interruption behind a steer or check-in notice
	// (intervene.go): the message the machinery appended, so the row can take
	// it back, and whether the reader already has. A pointer for the reason a
	// pause is one — withdrawing spends the offer wherever the row is drawn
	// from. Nil on every notice the machinery did not write, which is most
	// of them.
	intervened *interveneRow
	// todorun is the run behind an entryTodoRun row. A pointer for the same
	// reason: the row draws the machine's own state at render time, so it
	// moves as the run moves and re-renders at any width.
	todorun *todoRunRow
	// deniedBy names who refused the call — decidedByYou for a decline at the
	// card, decidedByAuto for a rule — and renders the row as ⊘ rather than ✗
	// (docs/interface/principles.md#closed-vocabularies). Empty when
	// nothing was refused.
	deniedBy string
	// denyRule names the rule behind an auto denial, e.g. "plan mode".
	denyRule string
	// denyNote is what the reader said when they refused, folded under the
	// row (docs/interface/principles.md#fold-never-hide). Only a reader's
	// denial carries one: a rule has nothing to say beyond which rule it was
	// (docs/capabilities/approvals-and-safety.md#denials-are-two-different-facts).
	// It is not toolResult — the call never ran and produced nothing — which
	// is why the row that never has a body has this one instead.
	denyNote string
	// denyWhy is the account of a denial by the one rule that judged rather
	// than matched: the call and the sentence the judgement gave for
	// refusing it. It is folded under the row for the same reason denyNote
	// is, and it is on the row rather than only in a session-wide summary
	// because the reason belongs to the act and outlives the moment
	// (docs/capabilities/approvals-and-safety.md#a-judged-denial-carries-its-reason).
	// Empty on a denial by a rule that only matched, which has nothing to
	// say beyond which rule it was.
	denyWhy string
	// answered is how a question the model asked was answered, from the
	// closed vocabulary the tool's own result carries (question.go). Empty
	// on every row that is not a question, which is every other row.
	answered ask.Answered
	// answerRule names what answered a question the reader never saw — the
	// turn's spent question budget, and nothing else today. Empty on a
	// question that reached them, where what the row has to say is that
	// somebody decided (question.go).
	answerRule string
	// skipped is why a call never reached a card: the arguments would not
	// parse, or the file it named had changed since it was read (queue.go).
	// It is the account beside `skipped` in the row's outcome field, so a
	// refused call is an act on the grid like every other act rather than a
	// sentence at the left edge of a transcript made of columns
	// (docs/interface/principles.md#one-grid). Empty on every call the queue
	// accepted, which is nearly all of them.
	skipped string
	// afterRedirect is whether a command ran after the same line had been
	// answered with the editor; the row says so beside what allowed it.
	afterRedirect bool
	// notice is the grid row a system notice draws itself as, where it is a
	// row rather than a sentence: what the session did to itself — reopened
	// a conversation, started a new one — in the transcript's own columns.
	// The body under it is still outputLines(e), so the fold works the way
	// it does on every other notice. Nil on a notice that is only prose,
	// which is most of them.
	notice *components.ActivityNotice
	// help is the sheet a /help or key-list notice is drawn from, laid out
	// at the pane's width (helpsheet.go); text is the same sheet as text, for
	// a copy and a search. Nil on every other notice.
	help helpSheet
	// allowedBy names what let a gated call run without the reader being
	// asked — the mode or grant that allowed it, "classifier", or the batch —
	// and renders in the act's own outcome field. The feed states an act
	// once: a notice above the row repeating the call's verb and target
	// spends two rows on one act and states its target twice, once bounded by
	// the row and once not at all. Empty on a call the reader answered at the
	// card, and on every call that was never gated.
	allowedBy string
	// approvedBy names the person who answered the card, decidedByYou, and is
	// the other half of the same question: how this act came to be allowed.
	// It is a second field rather than a value of allowedBy because a rule's
	// yes and a person's yes are different facts, reported in different
	// words and read for different next acts — change your configuration, or
	// nothing (docs/interface/principles.md#two-denials-are-not-one-denial).
	// The two never both hold: a call somebody was asked about is not one a
	// rule waved through. Empty on every call that was never gated.
	approvedBy string
	// allowElapsed is what that judgement took, where it took anything, which
	// is the classifier and nothing else.
	allowElapsed time.Duration
	// amendedFrom is the line the call carried on a command row whose text
	// is the line the reader wrote instead (amend.go). The row's text is
	// always what ran — the transcript is the account of what ran on this
	// machine — and this is how the row says the line was not the model's.
	// Empty on every command nobody amended, which is nearly all of them.
	amendedFrom string
	// stepFold is your open or close of the card this entry is kept on —
	// the step it titles, or the run of calls it begins where nothing titled
	// them (docs/interface/surfaces.md#the-step); cards keep no layout state
	// of their own, so it lives on the raw entry and survives a resize.
	stepFold foldState
	// detailFold is the same override again for the detail bodies of the step
	// this entry titles — what /step opens and closes. It is a second
	// override rather than a level of the first because it answers a
	// different question: stepFold decides how much of the card is on
	// screen, this decides how much of each of its rows is.
	detailFold foldState
	// groupFolded is the reader's fold of the group of an open card's calls
	// this entry is the first of (cardopen.go): kept on the call the group
	// starts at, as a card's fold is kept on the entry it starts at.
	groupFolded bool
	// picture is the image an entryPicture stands for: what a call's result
	// carried beside its text (card.go).
	picture *llmattachment.Attachment
	// tree marks the notice of the tree having moved, with what it counted,
	// so a card it landed in can say so in its footer (card.go).
	tree *treeMove
	// reading is the session summary behind an entrySummary row (summary.go):
	// the verdict as it landed, plus the target it was judged against. Both
	// are stored rather than read back off the model, because the target is
	// anchored per turn and an old row must keep saying what it was actually
	// read against once the next instruction has moved it.
	reading *summaryReading
	// checkpoint marks assistant prose that answered the session's own
	// request for public status rather than a question anybody asked
	// (progress.go). It is a fact about why the words were written, so it is
	// on the entry and not derived at render: the request that earned them
	// is over by the time the row is drawn, and a later reader scrolling
	// back is owed the same distinction as the one who watched it arrive
	// (docs/interface/surfaces.md#the-progress-checkpoint).
	checkpoint bool
	// checkpointReplaced marks a checkpoint a later one has taken over from.
	// The status a run is on is the last one it wrote; the ones before it
	// are the record of how it got there, so they keep their first line and
	// fold the rest. False on every checkpoint until the next one lands.
	checkpointReplaced bool
	// elided marks a tool or command row the window trim has taken the body
	// of (context.go): toolResult is the placeholder the model was left
	// with, and this is what the row still says about what was there and
	// where the original went. Nil on every row that still holds its own
	// output, which is all of them until a trim runs.
	elided *elidedRow
	// gate is the verdict of a gate row: read off the Result for the row
	// the session made itself (gate.go), and off the value the result
	// carried for every other — a run the model asked for, a reopened
	// session, a child's transcript. It is what every reading of the row
	// takes, and nil on a gate row stored before the value was kept and on
	// every row that is not the gate's.
	gate *quality.Summary
	// compact is the account behind an entryCompactSummary block: what the
	// receipt row says the compaction did, and what its fold counts
	// (context.go). Nil on nothing else, because nothing else is a receipt.
	compact *compactReceipt
	// rewound is what an entryRewound fold holds: the rows, the messages and
	// the checkpoints a rewind took back (rewind.go). Nil on every other
	// entry.
	rewound *rewoundFold
	// outOfWindow marks an entry the model no longer remembers firsthand: a
	// compaction folded the turn it belongs to into a summary and the rows
	// stayed behind. The transcript is the record of what happened on this
	// machine and a compaction is about the model's memory, not the reader's,
	// so the rows keep their place and say which side of the window they are
	// on (docs/interface/principles.md#fold-never-hide).
	//
	// Their bodies stay with them, which is what a compaction costs the
	// process now that it no longer empties the transcript. The trim is what
	// reclaims that memory and it always was: it runs on how full the window
	// is rather than on a compaction having happened, and a row it takes the
	// body of says so and offers the original (elided).
	outOfWindow bool
	// planStep is the number of the approved plan's step this assistant
	// announcement carries out, offPlanStep when it carries out none of them,
	// and zero when no plan was running. It is stamped once, when the
	// entry is appended, so every reader of the outline stays a pure function
	// of the transcript.
	planStep int
	// planTick is what the line under that step's card says once the step
	// is finished, stamped with planStep (planrun.go).
	planTick planTick
	// callSeq is the place the call this row is about had in the round the
	// model asked for it in, counted from one: what decides where the row
	// goes rather than anything the row says (queue.go). Zero on every entry
	// that is not one of a round's calls, and those are filed at the end of
	// the feed the way everything always was.
	callSeq int
}

// steeringItem is an entry in the steering queue. Messages the session writes
// for itself (e.g. mid-turn secret announcements) are marked as machine so
// that injection does not treat them as the person's own words.
//
// The same shape is a follow-up's (followup.go), because what the queue
// holds is one list to the reader whichever way a message waits
// (msgqueue.go).
type steeringItem struct {
	text    string
	machine bool
	// id names the message in the queue, which is what the queue lists and
	// what a pull-back or a cancel is aimed at (msgqueue.go). Every queued
	// line has one, whoever queued it.
	id int
	// kind is the word a line the session queued on the reader's behalf is
	// listed under, and empty on a message typed into the draft: only those
	// can be pulled back into it, because only those were ever its.
	kind queueKind
	// atts are what was staged when the message was queued. They belong to
	// it from then on, so pulling it back puts them back on the strip and
	// cancelling it takes them with it.
	atts []llmattachment.Attachment
	// sent marks a line another session handed this one (inbound.go), and
	// from is the slot that sent it, empty for the command line. It joins
	// the turn as a steer does but in the session's own voice, framed by the
	// wording that says who it came from.
	sent bool
	from string
}

type Model struct {
	// agent owns the loop state (message list, tool dispatch, approval
	// queue, iteration guard); the Model is one front-end driving it.
	agent *agent.Agent
	// watch is the tree reading that tells a turn the working tree moved
	// under it (tree.go), asked at the turn's start and between rounds. Nil
	// where the wiring asked for none.
	watch *tree.Tree
	// backend is what the screen reaches the stream through (backend.go):
	// over agent today, and the thing a session in another process would
	// stand behind.
	backend Backend
	// wiring is what the session was given (wiring.go). It is never
	// written after construction.
	wiring Wiring
	copyFn func(string) clipboard.Result
	// inbound is what other sessions on the machine send this one: where
	// the lines arrive, what the settings say to do with them, and the ones
	// held for a person to pass on or drop (inbound.go).
	inbound inboundState

	viewport viewport
	input    textarea.Model
	spinner  spinner.Model
	// spawnRow is 1 + the transcript index of the current round's first spawn
	// row, or 0 once the round has none left to convert — the row a second
	// child of the same round turns into the fan-out block.
	spawnRow int
	// batch is the order the current round asked for its calls in, which is
	// the order their rows are filed in however long a decision holds one of
	// them up (queue.go).
	batch callBatch
	// thinkIdx is 1 + the transcript index of this round's think row, or 0
	// where the round has not thought yet (think.go). It is the round's row
	// rather than the block's, so reasoning that arrives in three pieces
	// around two tool calls still lands on one row.
	thinkIdx int
	// composed is how many bytes of tool-call arguments the round in flight
	// has written. It is a count and not a buffer: what the round asked for
	// arrives whole on the terminal event, and the half-written JSON on the
	// way there is worth a number and nothing else (activity.go).
	composed int
	// spinFrame counts spinner ticks for the passive surfaces that draw a
	// frame themselves rather than animating one (the inspector rail's agent
	// lanes). It is the session's one frame counter: every surface
	// that moves reads it, and it advances only with m.spinner, so the three
	// places the one tick source names cannot report three different frames.
	spinFrame int
	// spinning reports whether a tick chain is in flight. It is what makes
	// "one tick source, never three" a property rather than a habit:
	// spinCmd starts a chain only when this is false (spin.go).
	spinning bool
	// sessionUp and sessionDown carry the session's token counts from the
	// figure on screen to the figure the session has measured — a step per
	// frame of the counter above. They are the only pair: the running turn's
	// own account is not drawn anywhere, and what it is spending reaches the
	// screen inside these (turnstatus.go, vitals.go).
	sessionUp, sessionDown components.Odometer
	// streamDirty reports whether a chunk has landed that the transcript has
	// not been repainted for. It rides the tick above rather than adding a
	// clock of its own — the session is allowed one, and the streaming render
	// spends it on
	// this as well: a repaint per chunk was re-rendering an answer that grows
	// as it arrives, once per token.
	streamDirty bool

	transcript []entry
	// transcriptRev counts the times a row has been rewritten where it lies
	// — the trim replacing a result with its placeholder (context.go),
	// opening a row (focus.go). It exists because a length cannot see any of
	// them: the trim leaves exactly as many rows as it found, and a reading
	// memoised on `len(transcript)` would go on answering with what the
	// session looked like before the trim — which for the rail's alerts
	// means a failure the close row has already answered coming back red
	// (inspector.go).
	//
	// Only invalidateRenderCache moves it (render.go): a rewrite in place
	// has to drop the render caches anyway, so that one call is the signal
	// and no site keeps a second one.
	transcriptRev int64
	// Incremental render cache: the rendered lines of entries
	// [0, cached.count), always a whole number of step blocks, with
	// the live tail rebuilt after them each frame (lines.go).
	cached lineCache
	// gutter is reading mode's cache of the same entries with the selection
	// gutter over them (focus.go). Two caches rather than one because the
	// two renders differ in the width a selectable row takes, and the pointer
	// has to be able to come and go without either of them being rebuilt.
	gutter gutterCache
	// searchMemo is the transcript search's last census of what the folds are
	// covering (search.go). The rail asks for it on every frame and the
	// answer changes only when the query, the entries or the folds do, so
	// answering it again per frame would re-render every folded step of the
	// session while the reader was doing nothing but scrolling under a query
	// they had left standing — which is the cost the two caches above exist
	// to refuse.
	//
	// It is a pointer rather than a value because the census is read from
	// the render, where this model is a copy: the box is shared and the key
	// beside the answer is what makes that safe, since a copy that no longer
	// describes the session cannot match its own key.
	searchMemo *searchMemo
	// alertMemo is the rail's last alert scan (inspector.go). It is the same
	// bargain as the census above and a pointer for the same reason: the
	// scan walks every command in the session and the rail asks for it twice
	// a frame, so a two-hour transcript would pay for its own length on
	// every tick of the spinner. The reading beside the answer is what makes
	// the shared box safe.
	alertMemo *alertMemo
	// streamMD is the arriving message's own cache, keyed on nothing the
	// caches above are: it holds a render of the part of that one message that
	// can no longer change, so a chunk re-renders the tail rather than the
	// answer (streammd.go).
	streamMD streamingMarkdown

	// Input recall: inputHistory holds previously submitted inputs;
	// historyIdx == len(inputHistory) means "not browsing".
	inputHistory []string
	historyIdx   int
	// histSearch is the open reverse search over the ring, or nil
	// (historysearch.go).
	histSearch *historySearch

	streaming string
	events    eventStream
	cancel    context.CancelFunc
	// state is the current surface: the stage of the session's own turn, or
	// a transient view borrowing the screen. turnBack parks the turn's stage
	// while a surface has it, so the turn keeps running underneath (
	// turn.go).
	state      state
	turnBack   state
	pendingRun string
	// pendingRunLocal marks a `!!` command (bang.go): it runs like any
	// /run, and its output stays out of the conversation.
	pendingRunLocal bool
	runCancel       context.CancelFunc
	// calls are the calls in flight, if any — a round of auto-run calls, an
	// approved call or an assistant command — each with the stop that ends
	// it alone, and the round's own stop that ends them all: a stop reaches
	// a running search or query rather than waiting for it (stream.go,
	// calls.go).
	calls *callTable
	// approval is the approval card's own state: the call it asks about,
	// the queue behind it and what is open under it (approvalstate.go).
	approval approvalState
	// interrupt is whether the decision on screen, whichever card it is,
	// holds the keyboard, and its grace window (interruptstate.go).
	interrupt interruptState
	// Compact activity feed: verbosity is the surface's rung on the one
	// density ladder (/ui verbosity, read through density); tailRunFn is the tail-capable command runner, and
	// runningCommand/runStart/runTail drive the live row while a command runs.
	verbosity      verbosity
	runningCommand string
	runStart       time.Time
	runTail        *commandTail
	gatedTools     map[string]GatedPreviewFunc
	// What the session has stopped asking about, and the mode that frames it
	// (policy.go).
	policy policyState
	// Auto mode's LLM permission classifier and the check in flight
	// (sidejobs.go).
	classifier classifierState
	// The session summary and its writer (summary.go): a cheap model's
	// periodic read of what the session is doing, drawn as the rail's
	// SUMMARY block.
	summary summaryState
	// The session's title and its writer — title.go.
	titles titleState
	// The session's standing account and its writer — account.go.
	account accountState
	// The next step offered in the empty draft and its writer — suggest.go.
	suggest suggestState
	// summaryTarget is the instruction the current turn is serving, captured
	// when the turn starts and never re-derived from the conversation. It is
	// what a reading judges drift against, and anchoring it here — rather
	// than reading the tail of a conversation that may itself have drifted —
	// is what makes auto-steering answerable. Only the reader moves it: a
	// steer they type into the running turn is added to it
	// (agent.ExtendTarget), because the anchor is a rule about the run.
	summaryTarget string
	// defaults are the persisted model defaults /model default writes.
	defaults Defaults
	// lastDenial is the most recent auto-mode denial, shown by /permissions why.
	lastDenial string
	// denialNotice names a call a rule matched and refused, on the notice
	// rail until the next user turn clears it: a standing rule the reader
	// wrote and may want to go and change is a state of the session and not
	// only a moment in it.
	//
	// A judged denial is not one of these. The classifier answers this call
	// and no other, so what it said is the act's and belongs to the act's
	// row, where it stays; left on the rail it would still be there after
	// the turn had moved on, saying something about the session that was no
	// longer true
	// (docs/capabilities/approvals-and-safety.md#a-judged-denial-carries-its-reason).
	denialNotice string
	// planChoice is the focused row of the plan-approval prompt.
	planChoice int
	// The armed plan: planDoc is the planning response parsed into
	// steps, planFacts and planDetail the radius line computed from it. All
	// three are resolved once, when the prompt opens, because pricing the
	// plan asks git about every file it names.
	planDoc    plan.Plan
	planFacts  []components.PlanFact
	planDetail string
	// planRun is the plan the user approved, for as long as it is being
	// carried out: it numbers the transcript's steps, fills the
	// rail's PLAN block and answers /plan. Nil when no plan is running.
	planRun *planRun
	// planned is the durable record the last approval wrote: the plan, what
	// was asked for, and the handles of what the research kept. It is kept on
	// the model rather than only in the store because it is what a session
	// boundary carries over, and a boundary crossed by a session with no
	// store still has a plan to carry
	// (docs/capabilities/coding-agent.md#an-approved-plan-is-an-artifact).
	planned plan.Record
	// focusIdx is the transcript index of the row selected in focus mode
	//; -1 while the transcript is being read with nothing on it to
	// select.
	focusIdx int
	// strip is the cursor along an open card's strip (cardopen.go).
	strip stripCursor
	// keyList is what `?` opened over a card or reading mode (keylist.go),
	// and the surface it goes back to; nil while no list is open.
	keyList *keyListView
	// caps is what this terminal told shhh it can do — inline images,
	// desktop notifications, focus events. It is asked once,
	// when the program hands over its environment, and the replies land
	// wherever they land. `/ui terminal` reads it, and so does the desktop
	// notification the session raises when you are not there, which is the
	// OSC 99 answer being spent.
	caps caps.Terminal
	// notifyOn is whether shhh may raise a desktop notification when a turn
	// stops while the window is not the one in front (
	// appearance.notify). It is on by default, because unlike mouse
	// reporting it takes nothing away: the gate below means it can only fire
	// when the terminal has said the reader cannot see the screen.
	notifyOn bool
	// away is what the terminal last said about focus. Its zero value is
	// false, and that is deliberate: a window that is in front and a terminal
	// that has never mentioned focus are different facts with the same
	// answer to the only question asked of them — may shhh assume nobody is
	// looking? — and the answer to both is no.
	away bool
	// clipOffer is the name of what the clipboard held at the last read the
	// attach offer asked for, empty when it held nothing attachable
	// (attachoffer.go).
	clipOffer string
	// pointer is what the mouse and the pane's pointer are doing: mouse
	// reporting, the press, the drag selection and its edge scroll, the
	// rail cell a surface was opened from, the lit pointer, and the notices
	// a copy or a fold leaves (pointerstate.go).
	pointer pointerState
	// containment wraps assistant commands in OS-level process containment
	// when a mechanism is available.
	containment Containment
	// nudges is which built-in tools this turn's shell reads have already
	// been pointed at, so an assistant command a reader answers carries the
	// line naming it once per turn and not at every call (turn.go).
	nudges *nudge.Turn
	// closeGate is the run a turn makes as it closes: whether this session
	// honours the workspace's on_close suite, and where the current turn's
	// run has got to (gate.go).
	closeGate closeGateRun
	// todo is the project's backlog on this session: what the host wired,
	// the store as last read, the run in progress, and the cards and the
	// readings that work on it (todostate.go).
	todo todoState
	// decision is the two prompts a turn can be held on beside the approval
	// card: the memory confirm and the model's own question. Its fields are
	// promoted, so m.question and m.memoryAsk read as they always did, and a
	// cancel drops them with the card in one call (decision.go).
	decision
	// questionsAsked is how many questions this turn has put on the screen,
	// against the budget one turn has (question.go). It is the turn's and
	// resets when a turn opens rather than when one closes, so a question
	// still outstanding when the next turn begins is charged to the turn that
	// asked it and never to the turn that inherits it (notes.go).
	questionsAsked int
	// mcp is the session's MCP servers: which tools are theirs, which run
	// as reads, and the /mcp listing.
	mcp MCP
	// compacting marks an in-flight /compact request: the streamed
	// response is a summary handled by finishCompact, not conversation text.
	compacting bool
	// compactSummary is the slot's standing account: the last summary a
	// compaction produced or the last account a reading revised
	// (account.go), whichever came later, carried so every save can put it
	// on the slot for the next opening (reopen.go). Empty is a conversation
	// that has had neither.
	compactSummary string
	// workSteps is the session's own working checklist, as its last steps
	// call left it (noteStepsCall, worksteps.go), and saved with the slot
	// beside compactSummary. It is not the approved plan and never becomes it.
	workSteps plan.Checklist
	// workStepsAge is how many tool rounds have begun since workSteps was
	// last set, counted here across turns because the loop's own round
	// count starts over with each one (worksteps.go). It is not saved:
	// a reopened list counts from the opening.
	workStepsAge int
	// compactRun is what a compaction in flight remembers about the
	// conversation it is about to replace, so the receipt it leaves can
	// account for the act the way every other row accounts for one: how full
	// the window was, what the session had spent, and when the request went
	// out (context.go). It is read once and dropped, because none of it can
	// be recovered afterwards — the conversation it describes is gone by the
	// time the summary lands, and a record left standing would be the next
	// compaction's figures. Nil whenever no compaction is running, which is
	// nearly always.
	compactRun *compactStart
	turnCount  int64
	// runFrom is the first turn of the run now going: the turn its sentence
	// opened, before any steer moved turnCount on. The run's one close folds
	// every changeset turn from here (close.go).
	runFrom       int64
	toolDefTokens int64
	// toolDefs are the tool definitions the context surface itemises the
	// tool category into, and toolDefTokens their total. They start as the
	// wiring's and change when a server joins (mcp.go).
	toolDefs []ToolTokens
	// timing is what the session times for the record: where the turn's
	// time goes, and the first frame drawn (observe.go).
	timing    timing
	childAsks []*subagent.Ask
	// childBlast is each queued request's resolved blast-radius block, taken
	// when the request arrives. It is stashed for the reason approval.blast is:
	// a card is rebuilt every frame, and resolving one of these inside a
	// render would stat the filesystem and shell out to git on every frame a
	// child spends waiting for an answer (radius.go).
	childBlast map[*subagent.Ask]blastRadius
	// lastKeypress is when the keyboard was last touched, whatever it was
	// pointed at. It is the second half of "nobody is typing into it": an
	// empty draft is not the same thing as an idle one, and a reader between
	// two words has an empty draft for as long as the backspace held.
	lastKeypress time.Time
	// resizeSeq names the latest resize, so the settle scheduled for an
	// abandoned width recognises itself as stale (resizeSettledMsg).
	resizeSeq int
	// Sub-agent management and steering: attachedTo focuses the chat
	// surface on a child ("" = orchestrator); childViews holds each child's
	// mirrored transcript and scroll state so attach/detach loses nothing;
	// agentList is the open agent manager, killConfirm/killTargets its armed
	// stop confirmation — the names a kill is handed, which are a list
	// because a stop over a group row reaches every child under it — and
	// answerAgent the row whose approval is being answered over the list
	// rather than inside the child.
	attachedTo  string
	childViews  map[string]*childView
	parentView  viewState
	agentList   *components.AgentList
	killConfirm *components.StopConfirm
	killTargets []string
	answerAgent string
	// Session branching and rewind: checkpoints mark each user turn's
	// start; sessionName is the storage slot rewind branches hang off (set by
	// /save, /load, and branch switches); gitSnapshot records the workspace
	// git state per checkpoint when wired. The picker the gesture opens is
	// the selector family's (rewind.go).
	checkpoints []checkpoint
	sessionName string
	// Rich diff rendering: fullDiff is the viewer showing full
	// screen, diffReturn where esc goes back to.
	fullDiff   *components.DiffView
	diffReturn state
	// The full-screen output view (outputview.go): fullOutput is the viewer
	// while it has the pane, outputIdx the transcript entry it came from
	// (noOutputEntry for the command card's full view), outputReturn where
	// esc goes back to.
	fullOutput   *components.OutputView
	outputIdx    int
	outputReturn state
	// readingCopied is the reading rail's note about the last [c]:
	// what was copied and how far it ran. It stands until the next key in the mode,
	// which is the moment the reader has moved on from the copy it captions.
	readingCopied string
	// The staged attachment preview: preview is the card while it has the
	// pane.
	preview *components.AttachmentView
	// pasteRead is the staged paste open for reading, which the fold in the
	// draft leads to (preview.go). It is a pointer so the offset the reader
	// scrolled to survives the frames drawn under it.
	pasteRead *pasteReader
	// staged is the staging area's doors: where reading mode's cursor stands
	// on the strip, and where the card or reader up now came from
	// (stagedstrip.go).
	staged stagedDoor
	// Review mode: review is the surface while it has the screen,
	// reviewTurnN the turn it is reviewing (0 for a review of something
	// else), and reviewReturn where esc goes back to.
	review       *components.ReviewView
	reviewTurnN  int64
	reviewReturn state
	// Undo: undoAsk is the confirm while it is up, undoPlan what it
	// would do to the workspace (read once, when the confirm was offered),
	// and undoReturn where declining hands the screen back to.
	undoAsk    *components.UndoConfirm
	undoPlan   changeset.UndoPlan
	undoReturn state
	// undoSubject is what the armed plan is taking back, in words: a turn,
	// or the run of turns a rewind puts back (undo.go).
	undoSubject undoSubject
	// rewindScope is the scope card while it is up: the turn picked, the
	// turns a restore would put back, and what the card states about each
	// half (rewind.go). A pointer, nil while the card is down, because it is
	// one surface's state and nothing else on the model reads it.
	rewindScope *rewindScope
	// rewoundTo is the turn the session stands at after a rewind, which is
	// what the frame's top rail says in place of `idle` until the next turn
	// makes it true by default. Nil once a turn has been taken, and for a
	// session that has not rewound; a pointer because turn 0, the start of
	// the session, is a place a rewind can leave it (rewind.go).
	rewoundTo *int
	// commit is the commit surface's own state: the card and its message
	// while they are up, and — once a commit has landed — the sha and the
	// reader's own uncommitted paths, which the rail's CHANGES block goes on
	// showing after the card is gone (commit.go). Nil while nothing has been
	// offered and nothing has been banked.
	commit *commitState
	// The two-press windows and the question asked before a turn that is
	// not over is ended (cancel.go): armed is the open window between a
	// first press and its second, quitAsk the confirm while the question is
	// up, and quitAskYes what a yes carries out — quitting, or crossing the
	// session boundary. The act is set with the confirm rather than read off
	// a flag beside it, because a flag can say one thing while the words on
	// screen say another.
	armed armedPress
	// pressed is the window as it stood when the key now being routed
	// arrived: every key consumes the open window on its way in, and the
	// surfaces that answer the quit chord read what it consumed.
	pressed    armedPress
	quitAsk    *components.Confirm
	quitAskYes func(*Model) tea.Cmd
	// Per-turn changeset store: changes records every applied edit
	// with the content on both sides, keyed by turn, and is what /diff
	// renders. The tracker beside it, which answers whether git knew about a
	// file when it was edited, is the wiring's, and nil outside a repository.
	changes *changeset.Store
	// commandWorkOver says the session has already said, once, that the
	// tree is past the bound the command bracket reads to (cmdwork.go).
	commandWorkOver bool
	// The open completion menu — slash commands, their arguments, and the @
	// file mention (complete.go).
	complete completionState
	// picker is the slash commands' select card: the card, the list under
	// it, what taking a row does, and the /model catalog (pickerstate.go).
	picker pickerState
	// chats is the saved-chat picker's housekeeping — chats.go.
	chats chatOps
	// The command palette: the open palette's query and candidates,
	// which turn statePick into a filtered list rather than a fixed one.
	// recentFiles overrides the checkout walk behind its FILES group, which
	// is how the tests stop depending on the directory they run in.
	palette     *paletteState
	recentFiles func() []project.RecentFile
	// steering holds messages queued while the agent is working; they
	// are injected before the next stream request.
	steering []steeringItem
	// followUps are drafts queued with the queue chord while a turn was live,
	// sent one per turn end once the session is idle (followup.go). held
	// stops the automatic send after a cancel: the queue survives, the rail
	// says so, and the reader decides what still applies.
	followUps     []steeringItem
	followUpsHeld bool
	// queue is the queue's own: the next id a queued message is given and
	// the one the pointer is on while the keyboard is in it (msgqueue.go).
	queue queueState
	// pasteDrop is the open `/paste drop` selector and pasteDropConfirm the
	// inline confirm the one-chip case asks through (attachments.go).
	pasteDrop        *components.MultiSelect
	pasteDropConfirm *components.Confirm
	// attachments are the images and files staged for the next message
	// (attachments.go). They ride on whichever user message goes out
	// next — a fresh turn, or a line queued while a turn runs, which takes
	// them with it into the queue — and are never rendered, only named.
	attachments []llmattachment.Attachment
	// handles is the conversation's count of attachment handles, per kind
	// (attachments.go): zeroed at the session boundary, read back off the
	// saved messages when a conversation is resumed or loaded.
	handles attachment.Handles
	// pasteLines and pasteColumns are the shape past which a paste is staged
	// as one of them rather than typed into the draft
	// (appearance.paste_lines / appearance.paste_columns). They hold the
	// defaults rather than zero, so a session wired without thresholds
	// still stages a log.
	pasteLines   int
	pasteColumns int
	// railCols is the inspector rail's column count when the session was
	// given one (appearance.rail_width, /ui rail), and zero when it is the
	// width ladder's to decide. Both go through railWidth, which holds a
	// given number to the same limits it holds the ladder to (layout.go).
	railCols int
	// The terminal's own window: whether the tab is named after this session
	// (appearance.window_title), the directory that name carries, and the
	// brief red the tab wears after a turn breaks with the sequence that
	// clears it (terminal.go).
	windowTitleOn  bool
	windowDir      string
	progressFailed bool
	progressSeq    int
	width          int
	height         int
	ready          bool
	atBottom       bool
	quitting       bool
	initialPrompt  string

	// TotalTokensIn and TotalTokensOut are the main agent's own spend — its
	// turns and nothing else. The session's spend, which includes the
	// classifier, the summary and every sub-agent, is the ledger's.
	TotalTokensIn  int64
	TotalTokensOut int64
	// Current-turn accounting for the inspector rail's THIS TURN and SPEND
	// blocks: when the turn started, when it finished (zero while it
	// runs), and what it has spent.
	turnStarted time.Time
	turnEnded   time.Time
	// turnOpen marks a turn the user started and that has not yet closed, so
	// the close rows are appended once, for a real turn; turnOutcome
	// is how it ended.
	turnOpen    bool
	turnOutcome components.TurnState
	// taken is what the settings screen had the session take while a turn
	// was running, held for the next turn's start (takeStaged). Nil is
	// nothing waiting.
	taken         *heldTake
	turnTokensIn  int64
	turnTokensOut int64
	// contextTokens is what the provider last reported the request carrying,
	// and contextReportedAt how long the message list was when that report
	// arrived. The report describes those messages and nothing else, so the
	// accounting estimates whatever joined the list after it and adds that on
	// top: a round that returns 400 KB of tool output has to move the figure
	// the trim reads, and anchoring on the report alone is how it moved it by
	// zero. Zero tokens means nothing has been reported about this
	// conversation and the whole figure is an estimate, which every surface
	// showing it says. The index is only read while contextTokens is
	// non-zero, and the two are written together.
	contextTokens     int64
	contextReportedAt int
	// calibration is what this session has learned about its own estimator
	// from the reports that have arrived, and it scales every estimate the
	// accounting makes once a report has been compared against one. It is the
	// session's, not the conversation's: /clear and a compaction throw away
	// the messages, and neither changes how the model counts them.
	calibration agent.Calibration
	// vitals is the session's per-turn usage history and the burn series
	// behind the rail's sparkline; projectTokens is the estimated
	// size of the project context inside the system prompt, which the
	// occupancy breakdown names separately.
	vitals        vitals
	projectTokens int64
	modelName     string
	updateNotice  string
	keysNotice    string
	// Reasoning effort (reasoning.go): the level this session is on and the
	// persisted default. The hook that carries a change to the next request,
	// and whatever outranks the default, are the wiring's.
	effort        effort.Level
	effortDefault string
	// First contact: what the session already knew about the
	// checkout when it opened, which suggestion the pointer is on, and
	// whether the screen has been spent — a session that has said something
	// to the model is not new again just because /clear emptied it.
	start *StartInfo

	// notesSeen is the highest note number the reader has had on the notes
	// screen: what a turn closes by calling unread is what a delegate wrote
	// past it (notes.go).
	//
	// The mark is the session's and is not written to the slot, so a resume
	// starts at zero and the notebook it brings back is unread until the
	// screen is opened. That is the reading rather than a gap: "unread" is a
	// promise that the reader has had these notes in front of them, and the
	// only surface that can make it is the one this session drew.
	notesSeen     int64
	persona       *personaFlow
	personaScreen *components.ProfileScreen
	startFocus    int
	startSpent    bool
	// startOffers is the start screen's reading at open (startoffers.go).
	startOffers startOffersState
	// patterns is /patterns: the proposals made from what repeats, the
	// reading out for one, and its card (patterns.go).
	patterns patternsState
	// handoff is /handoff: the writing in flight, the draft on its card, and
	// the handoff this sitting kept (handoff.go).
	handoff handoffState
	// scaffold is the project-scaffolding offer and the write behind it
	// (scaffold.go).
	scaffold Scaffold
	// Recovery from a provider failure: the provider the session resolved
	// to, and the masked key prompt [k] opens. The two hooks a failure row's
	// keys need are the wiring's; a hook left nil is a key the row does not
	// offer, which is why they are checked rather than assumed.
	providerName string
	keyAsk       *components.SecretPrompt
	// plan is the ChatGPT sign-in in flight, or the panel that follows it.
	plan *planFlow
	// retry is the bounded wait between a failed request and the next one
	//; retrySeq fences its timer, so a cancelled or superseded wait
	// is never advanced by a tick that outlived it.
	retry *retryWait
	// backoff is the shared bound and schedule this stall is being retried
	// on (internal/agent). It outlives each individual wait, which is what
	// makes the bound a bound.
	backoff  retry.Backoff
	retrySeq int
	// The context-pressure card: the card while it is up, and
	// whether this crossing of the alert threshold has already been
	// answered. The flag is cleared by falling back under the threshold, so
	// the card arrives once per crossing rather than once per turn.
	pressure      *components.PressureCard
	pressureShown bool
	// autoCompacted is the bound on the compaction a round tail asks for
	// when a trim could not clear the line (context.go): one per crossing,
	// re-armed only by occupancy falling back under the line. Unlike the
	// card's flag it is deliberately not re-armed by a compaction, and the
	// asymmetry is the escalation — the round tail asks once and silently,
	// and where that did not clear the line the card is still put to the
	// reader when the turn ends.
	autoCompacted bool
	// compactResume marks a compaction the turn asked for rather than the
	// reader: the round tail found the window still full after its trim, so
	// what follows the summary is the request that round was about to send
	// rather than the input.
	compactResume bool
	// idle is the bookkeeping behind compacting while the person is away
	// (idlecompact.go): the generation the latest turn close scheduled its
	// tick in, so a later close supersedes it.
	idle idleState
	// screens is every screen a register row holds while it is up — the
	// context, sources, steps, readings, turns, safety, notes, backlog and
	// settings screens — keyed by the row's state (overlay.go). Each is built
	// once per opening and kept rather than rebuilt per frame, because what
	// it draws is what the session held when the reader asked, and the
	// pointer, filters and tab the reader moved to are what the surface is.
	screens heldScreens
	// contextOpen is which of the surface's folds the reader had open when
	// they last left it, by label. It outlives the screen because the screen
	// is rebuilt from the accounting on every opening.
	contextOpen map[string]bool
	// The round-limit pause: the offer standing on the last turn to stop at
	// its ceiling. It expires with the turn — resetRounds spends the offer,
	// and the loop gives the configured ceiling back (agent.ResetRounds).
	roundPause *roundPause
	// The hold: the turn parked at a round boundary, and whether one has
	// been asked for and not yet reached (hold.go). Like the pause above
	// them both belong to the turn — a turn the session has moved past
	// cannot be let go of, and dropHold is what says so.
	hold      *turnHold
	holdAsked bool
	// framed is the frame being painted, and is non-nil for exactly the
	// length of one paint (layout.go). Everything a paint measures — the
	// column split, the bottom panel, the live tail — is drawn from it as
	// well as measured from it, so each is resolved once instead of once per
	// reader. It is set on paint's own copy of the model and on nothing that
	// outlives the paint; a nil frame is every other caller, which resolves
	// its own answer as before.
	framed *frame
}

// NewSession is the host's half of a session boundary, called once each time
// the front-end crosses one. It ends the session in the record and opens
// another, and answers with what a launched session would have started from.
// Everything the boundary resets inside the conversation is this model's own
// work; the record and the prompt are the host's, because the recorder and
// the prompt builder live where the session was assembled.
// See docs/capabilities/sessions-and-memory.md#a-new-conversation-is-a-new-session.
type NewSession func() SessionStart

// SessionStart is what the host hands back across the boundary.
type SessionStart struct {
	// Prompt is the system prompt built again from the checkout as it stands
	// now, so the new conversation opens on the tree it is actually in. Empty
	// leaves the conversation on the prompt it had, which is the honest
	// answer from a host that cannot rebuild one.
	Prompt string
	// Resume is the command that reopens the slot the conversation was left
	// in — the same one the exit banner names, since crossing the boundary
	// is quitting without the exit and leaves the same thing behind.
	Resume string
	// ProjectTokens is what the instruction files inside that prompt cost,
	// which the occupancy breakdown names as its own category. It travels
	// with the prompt because it is a measurement of it: a figure left over
	// from the last build would describe a prompt the session is no longer
	// sending the moment an instruction file is edited.
	ProjectTokens int64
}

// autosaveCmd persists the conversation to the session's own slot in the
// background. Returns nil when there is no DB or nothing beyond the system
// prompt to save. The slot is captured here, not when the command runs, so
// a save issued just before the session moves to a new slot still lands in
// the one it was describing.
func (m Model) autosaveCmd() tea.Cmd { return m.saveCmd(nil) }

// saveCmd is the autosave with the reading a session owes the slot it is
// leaving (closingAccount): revise runs after the conversation is written and
// before the resume columns are, so the account it writes rides this save.
// Nil is the ordinary autosave.
func (m Model) saveCmd(revise func() string) tea.Cmd {
	if m.wiring.DB == nil || len(m.agent.Messages()) <= 1 {
		return nil
	}
	db, name, title := m.wiring.DB, m.sessionName, m.titles.title
	// What the next opening of this conversation starts from: the summary its
	// last compaction wrote, and the commit the checkout is on now (reopen.go).
	// The commit is asked for in the command rather than here, because this
	// runs on the way to a frame and that one does not.
	summary, dir := m.compactSummary, m.wiring.Workspace
	// And the session's working list, so a conversation opened again shows
	// the steps it was on (worksteps.go).
	steps := m.workSteps.Encode()
	// And whether the account it carries is a reading behind, which a quit
	// marks instead of waiting for the reading (quitCmd).
	owed := m.account.owed
	// And the mark saying the conversation is mid-turn, which is what makes
	// quitting while held and starting again the same place (hold.go). It
	// rides the save itself rather than a write beside it: the conversation
	// and what the slot says about it are one fact, and two autosaves
	// overlapping could otherwise land their halves in either order.
	hold := m.holdMarker()
	// And the handoff this sitting kept, so a save that lands in a slot
	// other than the one it was kept on — the first save of a conversation,
	// or one moved off a taken slot — carries it there (handoff.go).
	handoff := m.handoff.kept
	// The slot's name is what joins this session's metrics to its
	// transcript, so the recorder learns it here, where the slot is decided.
	if m.wiring.Observer.Session != nil {
		m.wiring.Observer.Session(name)
	}
	// The reading this opening put in front of the conversation is left out
	// of what the slot keeps: it is rebuilt from the checkout every time the
	// conversation is opened (reopen.go).
	msgs := agent.StripResumeContext(m.agent.RequestMessages())
	// And the turns a compaction folded stay, beside it, in the record.
	folded := agent.FoldedWithoutReading(append([]llm.Message(nil), m.agent.Folded()...))
	keepCaches := m.wiring.KeepCacheReadings
	return func() tea.Msg {
		// The cache readings ride the save, which is what runs at a turn's
		// close and on the way out; they are about the endpoint, not the
		// slot, so a save that fails below has still written them.
		if keepCaches != nil {
			keepCaches()
		}
		// A slot another session has taken over is not written to; the
		// store puts the conversation in one of this session's own and
		// says where, which is the slot every save after this one goes to.
		slot, err := db.AutosaveChat(name, newSessionName(), msgs, hold)
		if err != nil {
			// The log line is written here rather than beside the row,
			// because the last save a session makes is the one on the way
			// out (quitCmd): its message may never be drawn, and the
			// failure that costs the most is the one nobody was left to
			// read.
			logs.Logger().Warn("conversation not saved", "slot", name, "error", err)
			return autosaveFailedMsg{slot: name, err: err}
		}
		if err := db.SaveChatFolded(slot, folded); err != nil {
			logs.Logger().Warn("folded turns not saved", "slot", slot, "error", err)
		}
		// The title rides every save, so a slot written after the reading
		// landed carries it and /save name takes it along.
		if title != "" {
			_ = db.SetChatTitle(slot, title)
		}
		// And so does what the conversation is opened again on. The commit is
		// read here, at the save, so the slot says where the tree was when
		// this conversation was last written down rather than where it was
		// when the process started.
		if revise != nil {
			summary = revise()
			owed = false
		}
		_ = db.SetChatResume(slot, storage.ChatResume{Summary: summary, Head: project.Head(dir), Root: project.Root(dir), Steps: steps, Owed: owed})
		// A move off a slot that holds a handoff this sitting did not keep
		// carries that one: the last sitting's, which the slot was opened on.
		if handoff == "" && slot != name {
			handoff, _ = db.ChatHandoff(name)
		}
		var handoffErr error
		if handoff != "" {
			if handoffErr = db.SetChatHandoff(slot, handoff); handoffErr != nil {
				logs.Logger().Warn("handoff not saved", "slot", slot, "error", handoffErr)
			}
		}
		if slot != name {
			return autosaveMovedMsg{from: name, to: slot, handoffErr: handoffErr}
		}
		if handoffErr != nil {
			return autosaveHandoffFailedMsg{slot: slot, err: handoffErr}
		}
		return nil
	}
}

// autosaveMovedMsg says an autosave found its slot taken and wrote the
// conversation somewhere else.
type autosaveMovedMsg struct {
	from, to string
	// handoffErr is the failure to write the conversation's handoff to the
	// new slot, said beside the move.
	handoffErr error
}

// autosaveHandoffFailedMsg says the conversation was saved and its handoff
// was not.
type autosaveHandoffFailedMsg struct {
	slot string
	err  error
}

// autosaveFailedMsg says the conversation is not on disk. The store already
// waited out every lock it could (storage.go), so what reaches here is a
// store that will not take the write at all.
type autosaveFailedMsg struct {
	slot string
	err  error
}

// noteAutosaveFailed says the turn was not written down, and says it where
// the reader is: the transcript. A swallowed failure is the conversation the
// person comes back for and does not find — a headless run prints the same
// thing to stderr for the same reason (internal/cli/print.go).
//
// It is said again at every save that fails rather than once: an autosave
// follows a turn, so a row per failure is a row per turn, and a store that
// started refusing writes is not a fact that stops being true.
// See docs/capabilities/sessions-and-memory.md#a-save-that-could-not-be-made-says-so.
func (m *Model) noteAutosaveFailed(msg autosaveFailedMsg) {
	m.appendEntry(entry{kind: entrySystem, text: fmt.Sprintf(
		"this conversation could not be saved to %q: %v. It is still here to read, and the next save tries again — but quitting now would leave the turns since the last save behind",
		msg.slot, msg.err)})
	m.syncViewport()
}

// noteSlotMove follows the store to the slot it put the conversation in and
// tells the reader, who is the only one who can see that they have two
// sessions open. Nothing is saved here: the store already wrote the
// conversation down, and this is the session catching up with where.
// See docs/capabilities/sessions-and-memory.md#a-slot-belongs-to-one-session.
func (m *Model) noteSlotMove(msg autosaveMovedMsg) {
	if msg.handoffErr != nil {
		defer m.handoffNotSaved(msg.to, msg.handoffErr)
	}
	if msg.from != m.sessionName {
		// A second save was in flight when the first moved; both landed in
		// the same slot and the session is already in it.
		return
	}
	m.adoptSlot(msg.to)
	// The slot is what joins this session's metrics to its transcript, and
	// the one it was reported under now holds somebody else's conversation.
	if m.wiring.Observer.Session != nil {
		m.wiring.Observer.Session(msg.to)
	}
	// A title read for the slot that was lost must not be written to it
	// either: finishTitle stamps the slot the reading was taken for, which
	// is that session's row now. The reading starts over here.
	m.resetTitle()
	m.appendEntry(entry{kind: entrySystem, text: fmt.Sprintf(
		"another session has written to %q, so this conversation moved to %q. Nothing there was overwritten",
		msg.from, msg.to)})
	m.syncViewport()
}

// quitCmd quits, autosaving first when possible. The save carries the
// account the session has and marks the slot as owing a reading when a turn
// closed since the last one: the reading is a model request, and a quit that
// waited on it would hold the terminal for as long as the provider took
// (docs/capabilities/sessions-and-memory.md#a-title-you-did-not-write). A
// session with nothing to
// save gives its slot back on the way out: the claim was made at the start
// so that no other session could take the name, and a row nothing will ever
// be written to is one every later rename has to work around.
func (m Model) quitCmd() tea.Cmd {
	// An offer still standing at the session's end is ignored for good.
	m.dropSuggestion()
	m.account.owed = m.accountOwed()
	if save := m.saveCmd(nil); save != nil {
		return tea.Sequence(save, tea.Quit)
	}
	if m.wiring.DB != nil {
		_ = m.wiring.DB.ReleaseChatSlot(m.sessionName)
	}
	return tea.Quit
}

// ExitBanner is what this session leaves on the terminal once the alt screen
// is gone: the slot the conversation ended up in, how big it got,
// what the sitting cost, and the command that reopens it. resume is that
// command, supplied by the front-end because the model does not know which of
// shhh's faces it is wearing — `shhh chat --continue`, `shhh code
// --continue`.
//
// The saved/not-saved split is autosaveCmd's condition and nothing else, and
// the slot named is the one autosaveCmd writes rather than the session's
// working name: what quitting wrote is what --continue will read back, so a
// banner offering a resume the autosave did not take cannot be built.
//
// The spend is the whole sitting's, as the ledger billed it: every request
// this process made — the agent's rounds, the classifier, the summary and
// every child — each priced against the model that answered it, with the
// part of its input the provider served from cache charged at the cache
// rate. The main agent's own token counts would be two things wrong at once,
// leaving the children out and re-pricing a cached read as a fresh one, which
// on a session whose prompt prefix is re-sent every round is most of the
// input (stats.go, attach.go). Turns count the whole conversation and the
// spend counts this sitting, so the two rows are different populations and
// the banner says which each is (components.ExitBanner).
func (m Model) ExitBanner(resume string) components.ExitBanner {
	b := components.ExitBanner{
		Turns: m.conversationTurns(),
		Spend: m.totalsLabel(m.sessionSpend()),
	}
	if m.wiring.DB == nil {
		b.Unsaved = true
		if err := m.wiring.PersistenceError; err != nil {
			b.PersistenceError = err.Error()
		}
		return b
	}
	b.Session, b.Title, b.Resume = m.sessionName, m.titles.title, resume
	return b
}

// conversationTurns counts the exchanges the saved conversation holds, the
// way ListChats counts them — user messages, so a resumed session reports the
// whole thing rather than the part this sitting added. m.turnCount is the
// wrong number here: it counts what was dispatched, including the steering
// lines that joined a turn already running.
func (m Model) conversationTurns() int {
	n := 0
	for _, msg := range m.agent.Messages() {
		if msg.Role == llm.RoleUser {
			n++
		}
	}
	return n
}

func (m Model) Messages() []llm.Message { return m.agent.Messages() }

// copyText puts text on a clipboard and says which one took it. Every copy
// the session offers goes through here — the copy key, /copy and the drag
// selection — so which clipboard a copy reaches is decided in one place.
//
// The terminal is asked first: it is the copy that crosses an ssh
// connection, because the write is answered by the terminal the reader is
// sitting at rather than by a tool on the machine the session is running on
// — where the clipboard belongs to nobody and, on a server with no display,
// does not exist. The terminals that will not take it hand the copy back and
// the external tools have it, exactly as they did before.
//
// The sequence leaves as a command rather than as a write of its own: this
// program has one writer and everything it says goes out through that
// (docs/architecture.md#only-one-place-speaks-to-the-terminal).
func (m Model) copyText(text string) (clipboard.Result, tea.Cmd) {
	if cmd := m.caps.Copy(text); cmd != nil {
		return clipboard.Result{OK: true, Tool: clipboard.Terminal}, cmd
	}
	if m.copyFn == nil {
		return clipboard.Result{}, nil
	}
	res := m.copyFn(text)
	if !res.NoTool {
		return res, nil
	}
	// Neither door answered: this terminal is not on the list of terminals
	// that say they take a clipboard write, and this machine has no program
	// to copy with. The sequence goes out anyway rather than nowhere — the
	// list is of terminals whose documentation says so, not of terminals
	// that do, and the reader who is over ssh from one shhh has never heard
	// of is the reader OSC 52 was added for. It is last because it cannot
	// be confirmed: a working tool is never stepped over for it, and the
	// note says the terminal may have ignored it.
	if cmd := m.caps.CopyAnyway(text); cmd != nil {
		return clipboard.Result{OK: true, Tool: clipboard.Terminal, Warning: clipboard.Unconfirmed}, cmd
	}
	return res, nil
}

// copyFailure is what to tell the reader about a copy that did not go — or
// about one whose landing cannot be known, which is the last-resort write to
// a terminal that never said it takes one — and "" for a copy that plainly
// went: one fact about the machine deserves one wording, wherever each of
// the three copies renders it.
func copyFailure(res clipboard.Result) string {
	switch {
	case res.Warning != "":
		return res.Warning
	case !res.OK:
		// No terminal took the write and there is no tool runner to fall
		// back to: a front end built without one, which is a different
		// thing from a machine that is missing the program.
		return "copying is not available in this session"
	}
	return ""
}

func (m Model) Init() tea.Cmd {
	// No spinner tick here: nothing is moving on an empty session, and a
	// chain started before there is anything to animate is a chain that dies
	// at its first tick. Update starts one the moment something does move
	// (spin.go).
	cmds := []tea.Cmd{textarea.Blink}
	if m.initialPrompt != "" {
		cmds = append(cmds, func() tea.Msg { return initialPromptMsg{} })
	}
	if m.wiring.Subagents != nil {
		cmds = append(cmds, listenSubagents(m.wiring.Subagents.Events()))
	}
	if m.todo.runner.following {
		cmds = append(cmds, todoLanesTick())
	}
	if listen := listenInbound(m.inbound.lines); listen != nil {
		cmds = append(cmds, listen)
	}
	// Mouse reporting is not asked for here: it is a field on the View
	//, so every surface that runs this Model gets the same answer
	// from the same place and the toggle has one thing to flip.
	return tea.Batch(cmds...)
}

// Update routes the message, then makes the spinner's one rule true again
// : a tick chain runs exactly while something on screen is
// moving. Resuming the loop here rather than at each transition is what makes
// "reliably restarts" a property of the loop instead of something fifteen
// separate handoffs are each trusted to remember — three of them did not, and
// the frame froze on the first turn of every session.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.update(msg)
	mm, ok := next.(Model)
	if !ok {
		return next, cmd
	}
	// The draft box's height follows its content (frame.go). It is derived
	// here for the spinner's reason: a keystroke, a paste, a /clear and a
	// resize can all re-wrap the draft, and every one of those paths would
	// otherwise have to remember to re-measure it.
	mm.syncInputHeight()
	// The grace window's repaint rides the tail for the same reason: the
	// window is opened by arrivals and moved by discarded keys, and each of
	// those is a transition between the model before and the model after.
	if tick := mm.graceTickCmd(m); tick != nil {
		cmd = tea.Batch(cmd, tick)
	}
	// The counters are eased here for the spinner's reason as well: a usage
	// report, a chunk of prose and a turn opening or closing all move them,
	// and every one of those is a transition rather than a message one
	// handler could be trusted to own (turnstatus.go). It runs before the
	// spinner's rule because a climb still running is one of the things that
	// keeps the chain alive.
	mm.easeCounts()
	if tick := mm.spinCmd(); tick != nil {
		cmd = tea.Batch(cmd, tick)
	}
	// And the desktop notification is derived here for the same reason
	//: the moment worth notifying about is a transition — the
	// session stopped needing shhh and started needing the reader — and a
	// transition is a fact about the model before against the model after,
	// not a message any one of the dozen handlers that reach it could be
	// trusted to send.
	if call := mm.notifyCmd(m); call != nil {
		cmd = tea.Batch(cmd, call)
	}
	// The record's one notice rides the tail as well: a write fails on the
	// recorder's side of the observer, between messages, and the first time
	// the screen next turns over it is told (recordNotice).
	mm = mm.recordNotice()
	// And the tab's progress light, for the same reason again: a turn
	// breaking is a transition, and the paths that break one are the same
	// dozen (terminal.go).
	if tick := mm.progressCmd(m); tick != nil {
		cmd = tea.Batch(cmd, tick)
	}
	// The turn's closing summary is derived here too (summary.go), and
	// for the third time for the same reason: "the turn just ended" is a fact
	// about two models, and every path back to the input would otherwise have
	// to remember to ask for one.
	if read := mm.summaryCloseCmd(m); read != nil {
		cmd = tea.Batch(cmd, read)
	}
	// And the session's title (title.go), read once the first turn is over.
	if read := mm.titleCloseCmd(m); read != nil {
		cmd = tea.Batch(cmd, read)
	}
	// And its standing account (account.go), once enough turns have closed.
	if read := mm.accountCloseCmd(); read != nil {
		cmd = tea.Batch(cmd, read)
	}
	// Or the reading the last sitting left owing, taken before the first turn
	// of this one (account.go).
	if read := mm.owedAccountCmd(); read != nil {
		cmd = tea.Batch(cmd, read)
	}
	// And the clipboard's offer on the top rail (attachoffer.go), read when the
	// frame goes idle and when the window comes back: both are transitions.
	if read := mm.attachOfferCmd(m); read != nil {
		cmd = tea.Batch(cmd, read)
	}
	// And the next step it offers in the empty draft (suggest.go), once the
	// turn has handed the screen back to the input.
	if read := mm.suggestCloseCmd(m); read != nil {
		cmd = tea.Batch(cmd, read)
	}
	// And the start screen's reading (startoffers.go), once the session has
	// a size to draw the screen at.
	if read := mm.startOffersCmd(); read != nil {
		cmd = tea.Batch(cmd, read)
	}
	// And the tick that folds the conversation before the cache expires
	// (idlecompact.go), scheduled by the same transition and superseded by the
	// next one.
	if tick := mm.idleCompactCmd(m); tick != nil {
		cmd = tea.Batch(cmd, tick)
	}
	// And the repository's own checks over what the turn wrote (gate.go).
	// The turn has reached its close and is waiting on the verdict, which
	// is a state the transition above put it in and nothing else will start
	// the run from.
	if run := mm.closeGateCmd(); run != nil {
		cmd = tea.Batch(cmd, run)
	}
	// And the backlog runner's next stage (todorun.go), for the same
	// reason again: a stage's turn ending is a transition.
	// The hook hands back the model whether or not it acted — a pause acts
	// and returns no command — so the model is always taken.
	after, step := mm.todoRunAfter(m)
	mm = after
	if step != nil {
		cmd = tea.Batch(cmd, step)
	}
	// And the card a grooming reading leaves (todogroom.go), which is the
	// same transition read for a turn that was a reading rather than a
	// stage.
	groomed, card := mm.todoGroomAfter(m)
	mm = groomed
	if card != nil {
		cmd = tea.Batch(cmd, card)
	}
	// And the proposal a planning turn leaves (todosprint.go), which is the
	// same transition again for a turn that was a reading of the ready list.
	planned, proposal := mm.todoPlanAfter(m)
	mm = planned
	if proposal != nil {
		cmd = tea.Batch(cmd, proposal)
	}
	// And the steering queue's length, for the supervisor: a sentence
	// queued while the session waits on its children ends that wait, so the
	// redirect is read at the next round rather than behind the slowest
	// child. Every path that queues or drains steering is a transition
	// read here, which is why no one of them says so itself.
	if mm.wiring.Subagents != nil && len(mm.steering) != len(m.steering) {
		mm.wiring.Subagents.SessionSteering(len(mm.steering))
	}
	// And the children's ceiling, which is the gate's mode: a flow starting
	// or ending, a run moving between a reading step and a writing one, and
	// the person's own writers all move it, and each of those is a
	// transition read here rather than a push any one of them remembers.
	mm.syncParentMode()
	// And auto mode's command network, which reads the same transitions.
	mm.syncAutoNet()
	// And a line another session sent that is waiting on its card
	// (inbound.go): whatever was in front of it — a decision, a surface, a
	// sentence in the draft — goes away in a transition, and this is where
	// every transition is read.
	if open := mm.openHeldLine(); open != nil {
		cmd = tea.Batch(cmd, open)
	}
	// And the toolchain declaration, read again where /trust, the tools
	// screen or the draft card changed what a reading would find
	// (toolchain.go): each of those is a transition, and none of them is
	// handed back a model it could put the reading on itself.
	reread, read := mm.rereadToolchain()
	mm = reread
	if read != nil {
		cmd = tea.Batch(cmd, read)
	}
	return mm, cmd
}

// answered marks a message one of the three routes took. It exists so a
// handler whose whole answer is another handler's answer stays one line:
// those hand back the session and a command, and the route adds only that
// the message is spent.
func answered(next tea.Model, cmd tea.Cmd) (tea.Model, tea.Cmd, bool) {
	return next, cmd, true
}

func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// A modified Enter is a line break, not a send. The modifiers mean the
	// same thing, so they are rewritten here into the one key the textarea's
	// newline binding listens for — before any surface can mistake a
	// shift+enter for a send of its own. Alt+enter alone is not rewritten:
	// it queues a follow-up while a turn is live (newline.go, followup.go).
	if newlineKey(msg) {
		msg = ctrlJ
	}
	// What the terminal can do is folded in wherever the reply lands
	//. The answers come back as unrelated message types, one
	// per question, over however long the terminal takes to send them, and
	// none of them is anything else on this switch's business — so they are
	// read here, before the routing, and go on to it unchanged.
	m.caps.Update(msg)
	// The terminal's own background is the one capability that changes what
	// is already on screen: under the auto theme it decides which table the
	// surfaces draw with, so a reply that arrives mid-session leaves every
	// cached row painted in the table the session opened with
	// (docs/interface/principles.md#a-colour-is-three-values-and-a-ground).
	if bg, ok := msg.(tea.BackgroundColorMsg); ok && components.SetGround(bg.IsDark()) {
		m.invalidateRenderCache()
	}
	// Three routes, and every message takes exactly one of them: what the
	// terminal and the window did (system.go), what the reader pressed
	// (keyroute.go), and what the session's own turn reported (turn.go).
	// They were one switch of a thousand lines, which is long enough that the
	// three had started to borrow one another's locals, and long enough that
	// nothing said which of the three a new case belonged in.
	//
	// Only a key falls out of its route: one no surface and no chord claimed
	// is the start of a sentence and belongs to the draft on the tail below,
	// so the key route hands the session back stamped whether or not it
	// answered.
	if next, cmd, handled := m.updateSystem(msg); handled {
		return next, cmd
	}
	if key, ok := msg.(tea.KeyPressMsg); ok {
		next, cmd, handled := m.updateKey(key)
		if handled {
			return next, cmd
		}
		m = next.(Model)
	} else if next, cmd, handled := m.updateTurn(msg); handled {
		return next, cmd
	}

	var cmds []tea.Cmd
	// The input stays live while the agent streams or runs tools so the user
	// can type a steering message; only the confirm and plan-approval
	// prompts take over.
	if m.decisionUngated() || (m.state != stateConfirmRun && m.state != statePlanApprove &&
		m.state != stateQuestion && m.state != stateRetryWait) {
		// Any other keypress while browsing input history turns the recalled
		// text into a fresh draft.
		if _, ok := msg.(tea.KeyPressMsg); ok {
			m.historyIdx = len(m.inputHistory)
		}
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		cmds = append(cmds, cmd)
		// Keystrokes may have changed the input: refresh the slash-command
		// completion menu, and resize the viewport when it appears/disappears.
		if _, ok := msg.(tea.KeyPressMsg); ok {
			m.syncCompletions()
			m.syncViewport()
		}
	}

	// Nothing is forwarded to the transcript here. The pager bindings that
	// used to be — bubbles' defaults, j, k, u, d, f, b and the spacebar —
	// scrolled the history out from under any draft containing those letters,
	// so shhh's own pane reads no keys at all (viewport.go). While the
	// input owns the keyboard the transcript is moved by the wheel, by
	// pgup/pgdn and by focus mode, never by a character the sentence wanted.
	m.atBottom = m.viewport.AtBottom()

	return m, tea.Batch(cmds...)
}

func (m Model) browsingHistory() bool {
	return m.historyIdx < len(m.inputHistory)
}

func (m *Model) recordInput(text string) {
	if n := len(m.inputHistory); n == 0 || m.inputHistory[n-1] != text {
		m.inputHistory = append(m.inputHistory, text)
	}
	m.historyIdx = len(m.inputHistory)
}

func (m Model) sendUserMessage(text string) (tea.Model, tea.Cmd) {
	return m.sendUserMessageAs(text, text)
}

// sendUserMessageAs starts a turn on text while the transcript shows
// shown in its place — the command that produced a message, where the
// message itself is not what the user typed.
func (m Model) sendUserMessageAs(text, shown string) (tea.Model, tea.Cmd) {
	return m.sendUserMessageWith(text, shown, m.takeAttachments())
}

// sendUserMessageWith is sendUserMessageAs with the attachments named rather
// than taken off the strip: a queued follow-up carries the ones it was
// queued with, and what is staged now belongs to the sentence being typed.
func (m Model) sendUserMessageWith(text, shown string, atts []llmattachment.Attachment) (tea.Model, tea.Cmd) {
	m.openTurn(shown)
	m.recordCheckpoint(shown)
	m.agent.StartTurnWith(text, atts)
	m.appendSent(shown, atts)
	return m.streamOpenedTurn()
}

// openTurn is everything a turn starts with before its first message joins:
// the counters, the clocks, the ceiling and the target it is judged against.
// A typed turn and a turn another session's line opens (inbound.go) both
// start here, so the two cannot come to begin differently.
func (m *Model) openTurn(shown string) {
	// A message sent ends the offer standing under the draft: filed as
	// ignored here, once (suggest.go).
	m.dropSuggestion()
	// A plan that has been through its list has answered "where are we", so
	// the next instruction retires it. One with steps left to go survives the
	// message, because that question is still open.
	if m.planRun != nil && m.planRun.complete() {
		m.planRun = nil
	}
	// The session has now said something of its own, so first contact is
	// over: /clear empties the transcript without making it new again.
	m.spendStartScreen()
	m.clearRetryChain()
	m.nextTurn()
	m.turnStarted, m.turnEnded = clock(), time.Time{}
	m.turnOpen, m.turnOutcome = true, components.TurnDone
	m.turnTokensIn, m.turnTokensOut = 0, 0
	// What the settings screen staged while the last turn ran is taken
	// here, before the ceiling below is read back, so this turn runs on it.
	m.takeHeld()
	m.vitals.startTurn()
	// A fresh user turn clears the notice rail's denial alert;
	// lastDenial stays for /permissions why.
	m.denialNotice = ""
	// A new turn starts from the ceiling the session was configured with, and
	// the pause behind it can no longer be granted more rounds.
	m.resetRounds()
	// This message is the target every reading of this turn is judged
	// against, and it is captured once, here. A run that drifts must
	// not be able to drift its own yardstick with it — which is the whole
	// difference between a drift signal and a summary of wherever the
	// conversation happens to have ended up.
	m.summaryTarget = shown
	m.summary.startTurn()
	// What moved since the last boundary is said before the message it
	// would otherwise be read against — and before the checkpoint, so the
	// checkpoint still points at the person's own words.
	m.injectTreeNotice()
}

// streamOpenedTurn sends the first request of a turn openTurn began.
func (m Model) streamOpenedTurn() (tea.Model, tea.Cmd) {
	m.trimForRequest()
	m.setTurnState(stateStreaming)
	m.streaming = ""
	m.atBottom = true
	m.viewport.SetLines(m.renderHistoryLines())
	m.viewport.GotoBottom()
	return m, m.requestStream()
}

// commandContextPrefix opens that message, as a constant for the reason
// compactContextPrefix is one: input recall reads it to tell a line the
// reader typed from one the session wrote (recall.go).
const commandContextPrefix = "I ran this command:"

func firstLine(s string) string { return digest.FirstLine(s) }

// maxToolResultLines bounds an activity row's detail view when it isn't
// explicitly expanded (failed-row auto-expansion, high verbosity).
const maxToolResultLines = 8

// maxExpandedResultLines bounds the row a reader opened by name: the middle
// of the three depths, wide enough to read a failure whole and bounded so an
// opened row cannot cost the transcript the screen — the whole output is the
// full-screen depth past it (docs/interface/surfaces.md#the-activity-row).
const maxExpandedResultLines = maxToolResultLines * 4

// testHookRenderHistory, when non-nil, observes every full-history render.
// It exists for the resize tests: "the burst collapsed to one render" is the
// property the settle window buys, and nothing else on the surface can see a
// render that produced the same lines.
var testHookRenderHistory func()

// handleSlashCommand answers a line that starts with a command name. handled
// is false when the line is not one — an ordinary sentence, or a path that
// happens to start with a slash — and the line goes to the model instead.
func (m *Model) handleSlashCommand(text string) (handled bool, result string) {
	parts := strings.Fields(text)
	if len(parts) == 0 {
		return false, ""
	}
	if run, ok := slashHandlers()[parts[0]]; ok {
		return true, run(m, parts)
	}
	// A lone "/word" is almost certainly a mistyped command; a path like
	// /etc/hosts contains another slash and falls through to the LLM.
	if strings.HasPrefix(parts[0], "/") && !strings.Contains(parts[0][1:], "/") {
		// The doors are the two surfaces that answer now, read off the
		// register so a moved chord is named where it went.
		return true, fmt.Sprintf("unknown command %s. %s lists the commands, %s the keys",
			parts[0], keys.Bracket(keys.Draft.Palette), keys.Bracket(keys.Draft.KeyList))
	}
	return false, ""
}

// loadChatByName replaces the working conversation with a saved chat. Both
// /load <name> and the /load picker come through here.
func (m *Model) loadChatByName(name string) string {
	msgs, err := m.wiring.DB.LoadChat(name)
	if err != nil {
		return failed("load", err.Error())
	}
	// What the model was shown belongs to the conversation it was shown in.
	// Another conversation read other files, so its record would let a full
	// overwrite through on a reading this one never made; and what the loaded
	// one read is named by a transcript that holds none of it, so those files
	// take its place as readings nobody can vouch for and the first change to
	// one is refused until it is read again (tools/seen.go). Loading the slot
	// this session is already writing is neither: it is the same
	// conversation, and it read exactly what the record says.
	if name != m.sessionName {
		tools.ForgetAll()
		tools.NoteRestoredReads(msgs)
	}
	m.resumeConversation(name, msgs)
	// An approved plan belongs to the conversation that approved it, and the
	// loaded one did not (docs/capabilities/coding-agent.md#an-approved-plan-is-an-artifact).
	m.planned = plan.Record{}
	// The loaded conversation brought its own system prompt, written in a
	// sitting that may be days old; the checkout in front of it is this one
	// (context.go).
	m.regenerateWorkspace()
	return fmt.Sprintf("loaded chat %q (%d messages)", name, len(msgs))
}

// lastAssistantText returns the content of the most recent assistant message
// that has any text.
func (m Model) lastAssistantText() string {
	msgs := m.agent.Messages()
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == llm.RoleAssistant && msgs[i].Content != "" {
			return msgs[i].Content
		}
	}
	return ""
}
