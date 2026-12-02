package chat

import (
	"context"
	"time"

	"github.com/rfizzle/agentcore/retry"
)

// streamState is the stream and the round it is carrying: the text arriving,
// the events and the stop for them, where the round's rows are filed, a
// command the reader or the round is running, and the wait before a failed
// request is asked again. It is embedded in the Model, so its fields are
// promoted and read as they did when they were the Model's own; it is a
// value, copied with the Model every frame, and its pointers and stops are
// shared by copies exactly as they were on the Model.
type streamState struct {
	streaming string
	events    eventStream
	cancel    context.CancelFunc
	// streamDirty reports whether a chunk has landed that the transcript has
	// not been repainted for. It rides the spinner's tick rather than adding
	// a clock of its own — the session is allowed one, and the streaming
	// render spends it on this as well: a repaint per chunk was re-rendering
	// an answer that grows as it arrives, once per token.
	streamDirty bool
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
	composed   int
	pendingRun string
	// pendingRunLocal marks a `!!` command (bang.go): it runs like any
	// /run, and its output stays out of the conversation.
	pendingRunLocal bool
	runCancel       context.CancelFunc
	// runningCommand, runStart and runTail drive the live row while a
	// command runs (activity.go).
	runningCommand string
	runStart       time.Time
	runTail        *commandTail
	// retry is the bounded wait between a failed request and the next one
	//; retrySeq fences its timer, so a cancelled or superseded wait
	// is never advanced by a tick that outlived it.
	retry *retryWait
	// backoff is the shared bound and schedule this stall is being retried
	// on (internal/agent). It outlives each individual wait, which is what
	// makes the bound a bound.
	backoff  retry.Backoff
	retrySeq int
}
