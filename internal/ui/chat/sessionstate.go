package chat

import (
	"github.com/rfizzle/llm/effort"
	"github.com/rfizzle/shhh/internal/plan"
)

// sessionState is the session's identity and what its slot keeps: the slot's
// name, the provider, model and effort it runs on, the checkpoints a rewind
// cuts at, and the account and working steps saved with it. It is embedded
// in the Model, so its fields are promoted and read as they did when they
// were the Model's own; it is a value, copied with the Model every frame,
// and rewoundTo is a pointer exactly as it was on the Model.
type sessionState struct {
	// Session branching and rewind: checkpoints mark each user turn's
	// start; sessionName is the storage slot rewind branches hang off (set by
	// /save, /load, and branch switches); gitSnapshot records the workspace
	// git state per checkpoint when wired. The picker the gesture opens is
	// the selector family's (rewind.go).
	checkpoints []checkpoint
	sessionName string
	// rewoundTo is the turn the session stands at after a rewind, which is
	// what the frame's top rail says in place of `idle` until the next turn
	// makes it true by default. Nil once a turn has been taken, and for a
	// session that has not rewound; a pointer because turn 0, the start of
	// the session, is a place a rewind can leave it (rewind.go).
	rewoundTo     *int
	initialPrompt string
	// providerName is the provider the session resolved to (failure.go).
	providerName string
	modelName    string
	updateNotice string
	keysNotice   string
	// defaults are the persisted model defaults /model default writes.
	defaults Defaults
	// Reasoning effort (reasoning.go): the level this session is on and the
	// persisted default. The hook that carries a change to the next request,
	// and whatever outranks the default, are the wiring's.
	effort        effort.Level
	effortDefault string
	// notesSeen is the highest note number the reader has had on the notes
	// screen: what a turn closes by calling unread is what a delegate wrote
	// past it (notes.go).
	//
	// The mark is the session's and is not written to the slot, so a resume
	// starts at zero and the notebook it brings back is unread until the
	// screen is opened. That is the reading rather than a gap: "unread" is a
	// promise that the reader has had these notes in front of them, and the
	// only surface that can make it is the one this session drew.
	notesSeen int64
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
}
