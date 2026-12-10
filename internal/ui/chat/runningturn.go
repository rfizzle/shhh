package chat

import (
	"time"

	"github.com/rfizzle/shhh/internal/nudge"
	"github.com/rfizzle/shhh/internal/ui/components"
)

// runningTurn is the turn the session is on: its number, its clock and
// spend, how it ended, what it is serving, and the hold, pause and close
// gate that belong to it. It is embedded in the Model, so its fields are
// promoted and read as they did when they were the Model's own; it is a
// value, copied with the Model every frame, and its pointers are shared by
// copies exactly as they were on the Model. Its predicates live beside the
// surfaces that ask them (hold.go, rounds.go, intervene.go).
type runningTurn struct {
	turnCount int64
	// runFrom is the first turn of the run now going: the turn its sentence
	// opened, before any steer moved turnCount on. The run's one close folds
	// every changeset turn from here (close.go).
	runFrom int64
	// Current-turn accounting for the inspector rail's THIS TURN and SPEND
	// blocks: when the turn started, when it finished (zero while it
	// runs), and what it has spent.
	turnStarted time.Time
	turnEnded   time.Time
	// waitSince is when the turn arrived in the state it is in, which is the
	// clock a wait under the transcript counts: applying a change, listing
	// models, the quality gate, a retry (zone.go). Zero draws no clock.
	waitSince time.Time
	// turnOpen marks a turn the user started and that has not yet closed, so
	// the close rows are appended once, for a real turn; turnOutcome
	// is how it ended.
	turnOpen    bool
	turnOutcome components.TurnState
	// turnCapped marks a broken turn whose request the spend cap refused, so
	// the record files it under its own word rather than as a failure.
	turnCapped bool
	// taken is what the settings screen had the session take while a turn
	// was running, held for the next turn's start (takeStaged). Nil is
	// nothing waiting.
	taken         *heldTake
	turnTokensIn  int64
	turnTokensOut int64
	// questionsAsked is how many questions this turn has put on the screen,
	// against the budget one turn has (question.go). It is the turn's and
	// resets when a turn opens rather than when one closes, so a question
	// still outstanding when the next turn begins is charged to the turn that
	// asked it and never to the turn that inherits it (notes.go).
	questionsAsked int
	// summaryTarget is the instruction the current turn is serving, captured
	// when the turn starts and never re-derived from the conversation. It is
	// what a reading judges drift against, and anchoring it here — rather
	// than reading the tail of a conversation that may itself have drifted —
	// is what makes auto-steering answerable. Only the reader moves it: a
	// steer they type into the running turn is added to it
	// (agent.ExtendTarget), because the anchor is a rule about the run.
	summaryTarget string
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
	// nudges is which built-in tools this turn's shell reads have already
	// been pointed at, so an assistant command a reader answers carries the
	// line naming it once per turn and not at every call (turn.go).
	nudges *nudge.Turn
	// closeGate is the run a turn makes as it closes: whether this session
	// honours the workspace's on_close suite, and where the current turn's
	// run has got to (gate.go).
	closeGate closeGateRun
}
