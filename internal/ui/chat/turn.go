package chat

import (
	"encoding/json"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"

	"github.com/rfizzle/agentcore/repeat"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/digest"
	"github.com/rfizzle/shhh/internal/observe"
	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/sandbox/hostnet"
	"github.com/rfizzle/shhh/internal/subagent"
	"github.com/rfizzle/shhh/internal/tools"
	"github.com/rfizzle/shhh/internal/ui/components"
)

// The turn: what the session's own work is doing, and the messages it
// reports.
//
// Two different things used to share Model.state: what the session's own
// turn is doing (streaming, running a command, waiting on the classifier)
// and which transient view owns the screen (focus mode, the full-screen
// diff, a picker). Conflating them is why nothing could be opened or run
// mid-turn — a surface that overwrote the state made the turn's own messages
// unroutable, so every command was refused while the agent worked. With
// sub-agents that ruled out the whole management surface exactly when it
// matters: children only exist while the parent turn is in flight.
//
// The split keeps Model.state as the one field the renderer switches on and
// parks the turn's state in turnBack while a surface borrows the screen. The
// turn keeps running underneath: its messages route by turnState(), its
// transitions land through setTurnState(), and leaving the surface hands the
// screen back to whatever the turn became in the meantime.

// isSurface reports whether s is a transient view borrowing the screen
// rather than a stage of the session's own turn. It reads the register
// (overlay.go) rather than a list of its own: the list was one of six, and
// the one whose omissions were invisible — a mode missing from it parks the
// turn under itself and its own messages stop routing.
func (s state) isSurface() bool {
	o := overlayFor(s)
	return o != nil && o.borrows
}

// turnState is what the session's own turn is doing, ignoring any surface
// currently borrowing Model.state.
func (m Model) turnState() state {
	if m.state.isSurface() {
		return m.turnBack
	}
	return m.state
}

// setTurnState moves the turn to s, writing through a surface that has the
// screen instead of closing it: a turn that finishes (or asks for approval)
// while the user is reading a diff waits for them to come back.
func (m *Model) setTurnState(s state) {
	// An open completion menu says which commands the running turn has put
	// out of reach, so a turn starting or ending leaves it describing a
	// session that no longer exists: a command greyed with `idle only` beside
	// it that enter would now run, or one offered plainly that enter would
	// now refuse. It is rebuilt on the crossing rather than on the next
	// keystroke, because the reader typing nothing is exactly the case
	// (complete.go).
	wasWorking := m.working()
	defer func() {
		if m.working() != wasWorking && m.completionActive() {
			m.syncCompletions()
		}
	}()
	// A turn is not over while the checks it owes are still to run. The
	// verdict belongs on the close row, so the turn goes to the gate rather
	// than to the input and comes back here when the verdict is in
	// (gate.go). It is decided ahead of everything below because what
	// follows is the end of a turn, and this turn has not reached one.
	//
	// Only a turn that ran to its own end: a cancelled or broken one left
	// the work halfway, and a verdict about half an edit is a verdict about
	// nothing. A turn parked at its round ceiling has not ended either — its
	// checkpoint row is already on screen and the checks are owed to the
	// round that finishes it, the way the close row is.
	if s == stateInput && m.working() && !m.turnStarted.IsZero() && !m.heldAtBoundary() &&
		!m.pausedAtRoundLimit() && m.turnOutcome == components.TurnDone && m.closeGateOwed() {
		s = stateCloseGate
	}
	// And the turn's clock, after the redirect above: a turn going to its
	// checks is waiting on them, not on whatever it waited on last.
	m.noteWait(s)
	// Every arrival at a decision, and every departure from one, passes
	// through here — so this is where the keyboard is decided. A card can
	// never inherit the gate the last one was given, and one
	// arriving on a draft nobody is typing into holds the keyboard itself
	// rather than charging a handover for a sentence that is not there.
	m.armDecision(s)
	// Nor can a card inherit the last one's scroll, nor the note, the
	// amendment or the grant list the reader had open under it: each was
	// about the call that has just been answered (approvalState.clear).
	// Cleared on every arrival — /run, a !bang, the classifier skip and the
	// queue all pass through here
	// (docs/interface/surfaces.md#the-approval-card). A card's own
	// full-screen [enter] round trip is surface mechanics and never re-arrives.
	if s == stateConfirmRun {
		m.approval.clear()
	}
	// A turn going idle stamps its end, so the inspector rail's elapsed time
	// freezes at what the turn took instead of counting on.
	//
	// A turn parked at a round boundary is the exception, and the only one:
	// it has not ended, its next round is what continues it, and everything
	// below would say otherwise — the close row, the record of how the turn
	// came out, the ring the spend sparkline is drawn from. All of it is
	// owed to the round that finishes the turn instead (hold.go).
	if s == stateInput && m.working() && !m.turnStarted.IsZero() && !m.heldAtBoundary() {
		m.turnEnded = clock()
		// A turn can have edited the backlog files; the rail reads the
		// store, so the store is re-read here rather than per frame.
		m.reloadTodos()
		// The turn's usage joins the session's history with its wall time
		//, which is why the ring is closed here and not on the
		// last usage report — a turn is more than its final request.
		m.vitals.endTurn(m.turnEnded.Sub(m.turnStarted))
		// And the turn closes with what it did. It happens here for
		// the same reason: every path back to the input passes through this
		// one transition, so no turn can end without a summary.
		m.appendTurnClose()
		// A hold the turn outran goes with it, and so does the hold on
		// every child. A turn that answered without asking for another
		// round never reaches the boundary the mark would have been acted
		// on at, and a fan-out left parked on a request its parent has
		// finished with has nothing that would ever let it go (hold.go).
		m.dropHold()
		// A turn that ends at the alert threshold ends with the decision
		// surface, not with a notice about a trim that already happened
		//. Every path back to the input passes through here, which
		// is what makes "once per crossing" a property rather than a habit.
		defer m.armPressureCard()
	}
	if m.state.isSurface() {
		m.turnBack = s
		return
	}
	m.state = s
}

// enterSurface gives the screen to a transient view, remembering the turn
// state it borrows. Opening one surface from another (the full-screen diff
// from focus mode) keeps the same parked turn.
func (m *Model) enterSurface(s state) {
	if !m.state.isSurface() {
		m.turnBack = m.state
	}
	// A surface that borrows the screen takes the transcript's selection with
	// it (select.go): the full-screen viewers replace the pane, and
	// reading mode re-renders the history through a cursor gutter and can
	// expand a row under coordinates that were taken before it did.
	m.cancelSelection()
	m.state = s
}

// leaveSurface hands the screen back to the turn, which may have moved on
// while the surface was up.
func (m *Model) leaveSurface() {
	if m.state.isSurface() {
		m.state = m.turnBack
	}
	m.turnBack = stateInput
	// A decision the turn reached while the surface had the screen is only
	// arriving now, so it is armed now, the way every arrival is: holding
	// the keyboard over an empty draft, with the grace window absorbing the
	// keystroke that closed the surface and whatever followed it
	// (interrupt.go). One that was already holding the keyboard keeps it:
	// the reader took it on purpose, and the surface they just closed was
	// most likely the card's own full-screen diff.
	if m.arrivalGates(m.state) && !m.interrupt.held {
		// (arrivesHeld answers the summoned case too, so a /run confirm
		// picked from the block picker lands holding the keyboard.)
		m.interrupt.held = m.arrivesHeld()
		m.interrupt.heldOnArrival = m.interrupt.held
		m.armGrace()
	}
	// The pane is repainted on the way back whatever the geometry did. Its
	// lines were set before the surface took it, and the model can have moved
	// underneath: the command that opened the surface emptied the draft, and
	// the start screen's list is drawn live or dismissed from exactly that
	// (start.go), so the lines it left say the list is gone after the reader
	// has nothing typed. syncViewport repaints only where the pane's rows or
	// columns moved — with a notice on the rail they did, and the stale lines
	// were never seen — which is why this is not left to it.
	if m.ready {
		m.viewport.SetLines(m.renderHistoryLines())
	}
}

// answerIsArriving reports whether the round has prose on the way that has
// not become an entry yet — the one thing the transcript draws whose last
// line is still open, which is what anything drawn under it has to know.
func (m Model) answerIsArriving() bool {
	return m.turnState() == stateStreaming && m.streaming != ""
}

// working reports whether the session's own turn is in flight — streaming,
// running a command, or waiting on the permission classifier. The input is
// live in all three, and so are the commands that leave the running
// conversation alone.
func (m Model) working() bool {
	switch m.turnState() {
	case stateStreaming, stateRunningCmd, stateClassifying, stateRetryWait, stateCloseGate:
		// A turn waiting out a retry is still a turn in flight: it
		// has not closed, its accounting is open, and the next thing it does
		// is the request it was already making.
		return true
	}
	return false
}

// inputLive reports whether the textarea owns the keyboard: the turn states
// that keep it (idle and working), with no surface or prompt over it.
func (m Model) inputLive() bool {
	if m.state.isSurface() {
		return false
	}
	// A decision on screen that has not been given the keyboard has not taken
	// it from the draft either: the frame is live, and so is
	// everything the input offers.
	if m.decisionUngated() {
		return true
	}
	switch m.state {
	case stateInput, stateStreaming, stateRunningCmd, stateClassifying, stateCloseGate:
		return true
	}
	return false
}

// updateStream answers a stream message under its run. One from a run that
// has been cancelled since is dropped silently: it is not shown and it is not
// folded into the turn now going, which a late tail of tokens would be.
func (m Model) updateStream(msg streamMsg) (tea.Model, tea.Cmd, bool) {
	if msg.runID != m.agent.RunID() {
		return m, nil, true
	}
	return answered(m.update(msg.msg))
}

// updateTurn answers what the session's own turn reported: the stream's
// tokens and its end, the tool calls and their results, and the background
// work a turn starts and comes back from. handled is false for a message
// this route does not own.
func (m Model) updateTurn(msg tea.Msg) (tea.Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case streamMsg:
		return m.updateStream(msg)

	case initialPromptMsg:
		text := m.initialPrompt
		m.initialPrompt = ""
		return answered(m.sendUserMessage(text))

	case streamStartedMsg:
		m.events = msg.events
		m.cancel = msg.cancel
		// A round is a request: the passage the last one's reasoning landed
		// in is not the one this one's belongs to (think.go), and the call
		// the last one was writing is not this one's either (activity.go).
		m.thinkIdx = 0
		m.composed = 0
		return m, m.waitForNext(), true

	case keepaliveMsg:
		return m.heardKeepalive()

	case tokenMsg:
		// The provider is answering: whatever stall preceded this is over, and
		// the next one starts its own bounded count.
		m.clearRetryChain()
		m.appendThinking(msg.think)
		m.streaming += msg.text
		// What drew is the answer's prose, and reasoning on a rung that
		// shows it; an empty batch or hidden reasoning arrived and drew
		// nothing, which the record counts against the quiet stretch.
		m.noteEvent(msg.text != "" || (msg.think != "" && !m.compacting && m.showThink()))
		m.noteHeard(msg.think != "", msg.text != "")
		// The repaint rides the spinner's tick rather than the chunk (the
		// streaming render). A chunk that arrives while the loop is running only
		// records that one is owed; one that arrives with nothing ticking — the
		// last of a stream, or a state that draws no spinner — repaints itself,
		// because nothing else is going to.
		// A batch that ended on an argument fragment waits for the tick like
		// a plain one does (activity.go).
		if m.animating() && repaintsOnTick(msg.final) {
			m.streamDirty = true
		} else {
			m.flushStream()
		}
		if msg.final != nil {
			return answered(m.update(msg.final))
		}
		return m, m.waitForNext(), true

	case toolDeltaMsg:
		m.appendCompose(msg.delta)
		m.noteEvent(!m.compacting && m.showCompose() && m.composed >= composeFloor)
		// A call being written is the model answering, drawn or not: the
		// wait for it is over.
		m.noteHeard(false, true)
		// A round writing a call sends fragments with nothing between them,
		// so most arrive as a message of their own rather than at the end of
		// a token batch. The repaint rule is the batch's either way: ride the
		// tick where one is running, and take the repaint here where none is,
		// because nothing else is going to.
		if m.animating() {
			m.streamDirty = true
		} else {
			m.flushStream()
		}
		return m, m.waitForNext(), true

	case doneMsg:
		m.noteEvent(true)
		return answered(m.finishReply(msg))

	case toolCallsMsg:
		m.clearRetryChain()
		// The round's calls are in hand and their rows are about to be
		// drawn: the model is done and the tools begin.
		m.noteEvent(true)
		if m.turnOpen {
			m.timing.turn.Tool(clock())
		}
		m.accumulateUsage(msg.usage)
		// The thinking behind these calls has to travel with them into the
		// next request.
		m.agent.CarryReasoning(msg.reasoning)
		// And what is readable of it is the round's think row, for a provider
		// that hands its reasoning over whole at the end rather than as it is
		// written (think.go). The row goes in before the announcement, which
		// is where it happened.
		m.recordReasoning(msg.reasoning)
		if m.compacting {
			return answered(m.abortCompact())
		}
		checkpoint := m.noteProgressProse(m.streaming)
		auto, gated := m.agent.BeginToolRound(m.streaming, msg.calls, m.requiresApproval)
		m.noteToolRound()
		m.approval.total = len(gated)
		// A round is also where the session summary is scheduled:
		// the round counter has just moved, which is the clock the reading
		// interval is kept on. It is a no-op until one falls due.
		summary := m.summaryCmd()
		// A round is where a fan-out is measured: the children spawned in one
		// share a batch and render as one block.
		m.beginSpawnBatch()
		if m.streaming != "" {
			// This is the announcement a step is titled by, so it is where an
			// approved plan's step list joins the transcript.
			e := m.stampStep(entry{kind: entryAssistant, text: m.streaming})
			if checkpoint {
				// And where the prose was the public status the session
				// asked for, it says so: same entry, same place in the
				// round, drawn at the rung a status note is drawn at
				// (progress.go).
				e = m.markCheckpoint(e)
			}
			m.appendEntry(e)
		}
		if msg.stop == llm.StopLength {
			// The round asked for tools and ran out of budget while it was
			// still writing them. The calls that were finished are whole and
			// run as usual; the one the ceiling landed inside of never
			// reaches here (github.com/rfizzle/llm, partial.go), and this is the
			// line that says so rather than letting a round quietly lose one.
			// It goes under the announcement, which is where it happened.
			m.truncatedRound()
		}
		// The round's rows begin here: the announcement above them titles the
		// round rather than any one call in it, and the order the model asked
		// in is what decides where each row goes (queue.go).
		m.openCallBatch(msg.calls)
		m.streaming = ""
		m.events = nil
		m.cancel = nil
		m.viewport.SetLines(m.renderHistoryLines())
		m.viewport.GotoBottom()
		if len(auto) > 0 {
			// The command is made before m is returned: it holds the round's
			// stop on m, and a return list evaluates m in no promised order.
			run := m.execToolsCmd(auto)
			return m, tea.Batch(run, summary), true
		}
		next, cmd := m.advanceApprovalQueue()
		return next, tea.Batch(cmd, summary), true

	case toolResultsMsg:
		if msg.runID != m.agent.RunID() || m.turnState() != stateStreaming {
			return m, nil, true
		}
		m.endToolRound()
		m.agent.RecordAutoResults(msg.results)
		m.noteDrew()
		for _, r := range msg.results {
			m.recordToolResult(r.Call, r.Duration, r.Result)
			if repeat.IsRepeatNotice(r.Result) {
				m.signal(observe.SignalRepeat, r.Call.Name)
			}
			// In call order, so two steps calls in one round leave the second.
			if m.noteStepsCall(r.Call) {
				continue
			}
			m.appendCallRow(r.Call.ID, entry{kind: entryTool, toolName: r.Call.Name, toolArgs: r.Call.Arguments,
				toolResult: r.Result, duration: r.Duration, gate: gateOf(r.Call.Name, r.Value)})
			m.appendPicture(r.Call.ID, m.callReceipt(r.Call.Name, r.Call.Arguments, r.Result, r.Value, r.Attachments...))
		}
		m.viewport.SetLines(m.renderHistoryLines())
		m.viewport.GotoBottom()
		if m.agent.QueuedApprovals() > 0 {
			return answered(m.advanceApprovalQueue())
		}
		return answered(m.resumeToolLoop())

	case cmdDoneMsg:
		m.noteDrew()
		return answered(m.finishCommand(msg))

	case dryRunDoneMsg:
		// What the harmless form of a pending command printed (run.go). It is
		// not the turn's own work — nothing is waiting on it and no decision
		// moves — so it is filed and shown, and the turn goes on standing
		// wherever it stood.
		return answered(m.finishDryRun(msg))

	case explainDoneMsg:
		// What a cheap model said the pending command does (run.go). Like
		// the dry run above it, nothing is waiting on it and no decision
		// moves, so it is shown and the turn goes on standing where it stood.
		return answered(m.finishExplain(msg))

	case approvedToolDoneMsg:
		m.noteDrew()
		return answered(m.finishApprovedTool(msg))

	case preToolHookMsg:
		// The hooks in front of a gated call have answered; the queue picks
		// up where it left off (approval.go).
		if msg.runID != m.agent.RunID() || msg.req == nil {
			return m, nil, true
		}
		return answered(m.finishPreToolHook(msg))

	case gateCheckMsg:
		// A gated tool's check in front of its card has answered; the queue
		// picks up where it left off (approval.go).
		return answered(m.finishGateCheck(msg))

	case preCompactMsg:
		// The hooks in front of a compaction have answered; the summary is
		// asked for, or the refusal is said (context.go).
		return answered(m.finishPreCompact(msg))

	case hookNotesMsg:
		if len(msg.verdict.Notes) == 0 {
			return m, nil, true
		}
		m.hookNotes(msg.verdict)
		m.syncViewport()
		return m, nil, true

	case classifierDoneMsg:
		if msg.runID != m.agent.RunID() || m.turnState() != stateClassifying || m.approval.request == nil {
			return m, nil, true
		}
		m.classifier.cancel = nil
		return answered(m.finishClassifierCheck(msg.verdict))

	case managerStoppedMsg:
		next, cmd := m.finishManagerStop(msg)
		return next, cmd, true
	case titleDoneMsg:
		return m, m.finishTitle(msg), true
	case accountDoneMsg:
		return m, m.finishAccount(msg), true
	case suggestDoneMsg:
		m.finishSuggest(msg)
		return m, nil, true
	case startOffersDoneMsg:
		m.finishStartOffers(msg)
		return m, nil, true
	case patternWordedMsg:
		return answered(m.finishPatternWording(msg))

	case autosaveMovedMsg:
		m.noteSlotMove(msg)
		return m, nil, true

	case autosaveHandoffFailedMsg:
		m.handoffNotSaved(msg.slot, msg.err)
		return m, nil, true

	case autosaveFailedMsg:
		m.noteAutosaveFailed(msg)
		return m, nil, true

	case closeGateMsg:
		// The turn has been waiting on this: its close row is not drawn yet,
		// and a failing verdict may still earn it another round (gate.go).
		return answered(m.finishCloseGate(msg))

	case summaryDoneMsg:
		// A reading never routes anything: it changes what the rail draws and
		// what the transcript holds, and nothing else, which is why it has no
		// turn-state guard of its own. finishSummary decides what to keep.
		m.summary.cancel = nil
		if m.finishSummary(msg) {
			// The reading landed a row, and it landed out of band: no stream
			// owed this frame a repaint. Following to the bottom only if the
			// reader was already there is the same courtesy the stream shows
			// — a background row must not yank a scrollback anybody is
			// reading.
			m.flushStream()
		}
		return m, nil, true

	case modelListMsg:
		return answered(m.finishModelList(msg))

	case subagentEventMsg:
		return answered(m.handleSubagentEvent(msg.ev))

	case inboundMsg:
		return answered(m.takeInboundMsg(msg))

	case inboundOpenMsg:
		// Nothing to do here: the Update tail asks whether the held card
		// can open on every message, and this one exists to be a message.
		return m, nil, true

	case planEventMsg:
		return answered(m.handlePlanEvent(msg))

	case providerSwitchedMsg:
		return answered(m.handleProviderSwitched(msg))

	case logoutDoneMsg:
		return answered(m.handleLogout(msg))

	case streamErrMsg:
		// Classified, never raw: the failure is a row on the
		// activity grid with the provider's own words in its detail body and
		// the keys for its class underneath. What happens after the row —
		// an offer to continue a partial, a bounded wait, or the end of the
		// turn — belongs to the retry path (resume.go).
		return answered(m.handleStreamFailure(msg))

	case retryTickMsg:
		return answered(m.retryTick(msg))

	case clipboardMsg:
		return answered(m.handleClipboard(msg))

	case clipboardOfferMsg:
		m.clipOffer = msg.name
		return answered(m, nil)

	case editorDoneMsg:
		return answered(m.editorFinished(msg))

	case todoEditorDoneMsg:
		return answered(m.todoEditorFinished(msg))

	case memoryEditorDoneMsg:
		return answered(m.memoryEditorFinished(msg))

	case roleEditorDoneMsg:
		return answered(m.roleEditorFinished(msg))

	case personaEditorDoneMsg:
		return answered(m.personaEditorFinished(msg))

	case mcpPromptMsg:
		return answered(m.applyMCPPrompt(msg))

	case setupDoneMsg:
		return answered(m.finishSetup(msg))

	case toolchainReadMsg:
		return answered(m.takeToolchainReading(msg))

	case toolchainDraftMsg:
		return answered(m.finishToolchainDraft(msg))

	case toolchainEditorDoneMsg:
		return answered(m.toolchainEditorFinished(msg))

	case handoffDraftMsg:
		return answered(m.finishHandoff(msg))

	case handoffEditorDoneMsg:
		return answered(m.handoffEditorFinished(msg))

	case personaDraftMsg:
		return answered(m.finishPersonaDraft(msg))

	case todoProposalsMsg:
		return answered(m.finishTodoExtract(msg))

	case todoDraftMsg:
		return answered(m.finishTodoDraft(msg))

	case todoDraftEditorDoneMsg:
		return answered(m.todoDraftEditorFinished(msg))

	case todoVerifyMsg:
		return answered(m.finishTodoVerify(msg))

	case todoCommitMsg:
		return answered(m.finishTodoCommit(msg))

	case todoLanesMsg:
		return answered(m.followLanes())

	case commitDoneMsg:
		return answered(m.finishCommit(msg))

	case attachedFileMsg:
		return answered(m.handleAttachedFile(msg))

	case spinner.TickMsg:
		// The one tick, advancing the one frame (spin.go). The guard
		// that used to stand here decided whether to answer at all, and a
		// tick it declined took the chain with it.
		m.noteTail()
		return answered(m.spinTick(msg))

	case stillTickMsg:
		// The stilled screen's clock (spin.go).
		m.noteTail()
		return answered(m.stillTick(msg))
	}
	return m, nil, false
}

// finishReply lands a stream that ended in text, and sends out whatever the
// finished turn owes next: a plan to approve, a steering message, a queued
// follow-up.
func (m Model) finishReply(msg doneMsg) (tea.Model, tea.Cmd) {
	m.clearRetryChain()
	m.accumulateUsage(msg.usage)
	// A response that ended in text asked for no tools, so its thinking
	// has nowhere to travel to and the latch is dropped rather than left
	// for a later round to pick up.
	m.agent.CarryReasoning(nil)
	if m.compacting {
		return m.finishCompact()
	}
	hadText := m.streaming != ""
	text := m.streaming
	m.agent.NoteProgressProse(text)
	m.finishStreaming()
	// A reply that stopped at the output ceiling is not the model's whole
	// answer, and nothing that follows a finished turn should treat it as
	// one: no plan to approve, no queued follow-up sent against half an
	// answer. What it gets instead is the offer to have it finished
	// (resume.go).
	if msg.stop == llm.StopLength {
		if hadText {
			return m.truncatedReply(text)
		}
		// The budget went entirely on a call the ceiling then cut, so
		// there is no sentence to offer to finish — only the fact that
		// the turn is ending on nothing rather than on an answer.
		m.truncatedRound()
	}
	// A steering message queued while the model was responding becomes the
	// next user turn immediately.
	if cmd := m.dispatchSteering(); cmd != nil {
		return m, cmd
	}
	// A completed planning response gets the plan-approval prompt —
	// unless a backlog run is what asked for the plan, in which case
	// the runner reads it and there is nothing to approve by hand. A
	// grooming reading is the same: it is a plan-mode turn whose answer
	// is verdicts, and what is put to the reader is its card. So is a
	// sprint planning turn, whose answer is a set.
	if m.policy.mode == permission.ModePlan && hadText && m.todo.runner.state == nil && !m.todo.groomer.going() && !m.todo.planner.going {
		m.setTurnState(statePlanApprove)
		m.armPlan()
		m.syncViewport()
	}
	// The turn is truly over and nothing took the keyboard: the oldest
	// queued follow-up goes out as the next user message (followup.go).
	if m.turnState() == stateInput {
		if next, cmd, sent := m.dispatchFollowUp(); sent {
			return next, cmd
		}
	}
	m.viewport.SetLines(m.renderHistoryLines())
	m.viewport.GotoBottom()
	return m, m.autosaveCmd()
}

// finishCommand lands a finished command's row, and hands the result back to
// the model for an assistant command or into the conversation for /run.
func (m Model) finishCommand(msg cmdDoneMsg) (tea.Model, tea.Cmd) {
	if msg.runID != m.agent.RunID() || m.turnState() != stateRunningCmd {
		return m, nil
	}
	m.runCancel = nil
	m.endToolRound()
	m.runningCommand = ""
	m.runTail = nil
	m.runStart = time.Time{}
	result := msg.result
	if result.Outcome == "" {
		result = tools.InferExecResult(msg.output, msg.exitCode)
	}
	out := strings.TrimRight(result.Output, "\n")
	// Assistant command output goes through the reduction pipeline
	// before both the transcript entry and the tool result, so
	// the user sees exactly what the model got. /run — the user's own
	// command — stays unreduced.
	var allowedBy, approvedBy, amendedFrom, recorded string
	var afterRedirect, netDeclined bool
	var allowElapsed time.Duration
	// The formatted result, made once and read twice. Formatting a
	// command's result is not free of consequence any more: an output
	// over the cap puts its middle in the evidence store, and a second
	// call would file a second entry for the one command.
	var formatted string
	if m.approval.request != nil {
		// The line the call carried, where the reader wrote another one
		// in its place: the row records what ran and says whose line it
		// was (amend.go).
		amendedFrom = m.approval.request.amendedFrom
		out = m.reduceResult(tools.ExecCommandName, out)
		result.Output = out
		formatted = m.execToolResult(result)
		outcome, class := observe.ToolOutcome(formatted)
		// The purpose is read off the line that ran, which is the
		// reader's where they amended the model's.
		m.recordToolEvent(tools.ExecCommandName, msg.duration, outcome, class,
			observe.CommandPurpose(msg.command))
		// What allowed the command rides the command's own row: nothing
		// said so above it (approval.go). A rule that answered names
		// itself; a card the reader answered names them, because a
		// decision is the same fact either way and the row is where it
		// is stated. A `/run` the reader typed reaches neither — it was
		// never gated, so there is no decision behind it to carry.
		allowedBy, allowElapsed = m.approval.request.autoRule, m.approval.request.autoCost
		if allowedBy == "" {
			approvedBy = decidedByYou
		}
		afterRedirect = m.approval.request.class.AfterRedirect
		recorded = m.recordCommandWork(msg.work)
		netDeclined = approvedBy == decidedByYou && m.netNoteDecline(msg.command)
		m.noteNetRefusal(msg.command, result.RefusedHosts)
	}
	m.appendEntry(entry{kind: entryCommand, text: msg.command, toolResult: out,
		exitCode: msg.exitCode, commandResult: result, localRun: msg.local, duration: msg.duration,
		allowedBy: allowedBy, allowElapsed: allowElapsed, approvedBy: approvedBy,
		amendedFrom: amendedFrom, afterRedirect: afterRedirect, end: msg.end, ranIn: msg.ranIn, recorded: recorded})
	if m.approval.request != nil {
		call := m.approval.request.call
		m.approval.request = nil
		// The command the repeat detector was written for reaches it
		// here and nowhere else: an assistant command is dispatched by
		// this model rather than by the tool executor. It is the whole
		// result that is keyed and led, exit code included, because that
		// is what the model reads. `/run` stays out of it — the reader
		// is here, and telling them they have run this before is telling
		// them what they just did.
		//
		// The arguments are the line that ran rather than the line the
		// call carried, which are two different things once the reader
		// has amended one (amend.go). Keying the original against the
		// amendment's output would file an interaction that never
		// happened: the detector's window is the tool, its arguments and
		// the output they produced, so the model's own line would be
		// remembered as having produced somebody else's result — and a
		// real repeat of the amended line would go unnoticed, because
		// nothing was ever filed under it.
		ranArgs := call.Arguments
		if amendedFrom != "" {
			ranArgs = execArguments(msg.command)
		}
		toolResult := m.wiring.Repeats.Notice(tools.ExecCommandName,
			json.RawMessage(ranArgs), formatted)
		if repeat.IsRepeatNotice(toolResult) {
			m.signal(observe.SignalRepeat, tools.ExecCommandName)
		}
		// What ran, where it was not what was asked for, leads the whole
		// of that: a model handed a bare success reads it as a success
		// of the command it proposed, and carries the wrong line into
		// its next round (amend.go). It goes on outside the detector
		// because the detector keys on what the call produced, and a
		// sentence about the line would make two runs of one amended
		// command look like two different results — and it is read
		// before the notice is looked for, so a lead of this session's
		// own is never mistaken for one of the detector's.
		if amendedFrom != "" {
			toolResult = amendedNotice(amendedFrom, msg.command) + "\n" + toolResult
		}
		// A read a built-in tool answers says so under its output, once
		// per turn for each tool. It goes on after the detector for the
		// reason the amendment's lead does: a line on the first call and
		// not the second would make two identical runs look different.
		// It is the line that ran that is judged, and only the model
		// reads it; the row above shows the output alone.
		// See docs/capabilities/coding-agent.md#the-built-in-tools-come-before-the-shell.
		toolResult = m.nudges.Append(m.turnCount, msg.command, toolResult)
		if netDeclined && len(result.RefusedHosts) > 0 {
			toolResult += "\n" + hostnet.DeclinedSentence
		}
		m.agent.ResolveApproval(toolResult)
		m.viewport.SetLines(m.renderHistoryLines())
		m.viewport.GotoBottom()
		return m.advanceApprovalQueue()
	}
	m.setTurnState(stateInput)
	// A local run's output stays out of the conversation: that is the
	// whole difference `!!` buys, and the row's outcome says so (bang.go).
	if !msg.local {
		m.agent.AppendMachine(commandContextMessage(msg.command, out, msg.exitCode, m.wiring.Evidence.Keep))
	}
	// A message typed while the /run command executed is sent now, with
	// the command context already in the conversation.
	if cmd := m.dispatchSteering(); cmd != nil {
		return m, cmd
	}
	// And a follow-up queued while it ran goes out the same way: the
	// session is idle, which is all "after the turn" ever meant.
	if next, cmd, sent := m.dispatchFollowUp(); sent {
		return next, cmd
	}
	m.viewport.SetLines(m.renderHistoryLines())
	m.viewport.GotoBottom()
	return m, m.autosaveCmd()
}

// finishApprovedTool lands a gated call the reader or a rule allowed at its
// place in the round, and moves the approval queue on.
func (m Model) finishApprovedTool(msg approvedToolDoneMsg) (tea.Model, tea.Cmd) {
	if msg.runID != m.agent.RunID() || m.turnState() != stateRunningCmd || m.approval.request == nil {
		return m, nil
	}
	req := m.approval.request
	m.approval.request = nil
	m.endToolRound()
	value := m.agent.ResolveApproval(msg.result)
	m.recordToolResult(req.call, msg.duration, msg.result)
	// A git write is gated at the write tier, so this is the one place a
	// switch lands.
	m.noteBranchSwitch(req.call.Name, req.call.Arguments)
	if repeat.IsRepeatNotice(msg.result) {
		m.signal(observe.SignalRepeat, req.call.Name)
	}
	m.noteEvictedTurns(msg.evicted)
	// The plain row, for every landing but the diff's. Whichever of the
	// three it lands as, it carries the account of how the call came to
	// be allowed — the rule that answered, or the reader who answered
	// the card: nothing said so above it (approval.go). And whichever it
	// lands as, it goes at the place the call had in its round rather
	// than at the end of the feed, because the calls that needed no
	// decision ran while this one waited for one (queue.go).
	row := entry{kind: entryTool, toolName: req.call.Name, toolArgs: req.call.Arguments,
		toolResult: msg.result, duration: msg.duration,
		allowedBy: req.autoRule, allowElapsed: req.autoCost,
		callSeq: m.callPlace(req.call.ID), gate: gateOf(req.call.Name, value)}
	if req.autoRule == "" {
		row.approvedBy = decidedByYou
	}
	// An applied edit lands in the transcript as a collapsed diff row (
	// docs/interface/surfaces.md#the-diff-view); failures keep the plain tool
	// block so the error text stays visible.
	if req.kind == approvalDiff && len(req.hunks) > 0 && digest.Outcome(msg.result) == digest.OutcomeOK {
		m.appendCallRow(req.call.ID, entry{kind: entryDiff, toolName: req.call.Name, diff: &components.DiffView{
			Path:     req.path,
			Verb:     req.verb,
			Hunks:    req.hunks,
			Mode:     components.DiffCollapsed,
			MaxLines: maxDiffExpandedLines,
			Syntax:   diffSyntax(req.path),
			Allowed:  approvalAccount(req),
			// An applied edit is an activity row, so it says what the
			// act cost in the field every other act says it in.
			Duration: activityDuration(msg.duration),
		}})
	} else if req.call.Name == subagent.SpawnToolName && digest.Outcome(msg.result) == digest.OutcomeOK {
		m.appendSpawnEntry(row)
	} else {
		m.appendEntry(row)
	}
	m.viewport.SetLines(m.renderHistoryLines())
	m.viewport.GotoBottom()
	return m.advanceApprovalQueue()
}
