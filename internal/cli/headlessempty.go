package cli

import (
	"errors"
	"strings"
)

// emptyTurnNudge is what an unattended run says to a model whose turn ended
// with no text and no tool call. It is a user-role line and it names the
// fact, so a model that thought it had answered learns that nothing arrived.
const emptyTurnNudge = "Your last turn ended without an answer: it had no text and no tool call. Continue the work, or give your answer."

// errEmptyAnswer is the run that ended because the model's turn was empty
// twice running, stated in words for the stderr line and the JSON error field.
var errEmptyAnswer = errors.New("the model ended its turn twice with no answer and no tool call")

// emptyTurnGuard sits in front of an unattended run's close hook. A turn the
// model ends with nothing is the one thing the exit code cannot be left to
// read as done: nobody read it, and a script taking 0 for "finished with an
// answer" would ship the tree as it stands. The first empty turn is handed
// back once; an empty turn straight after that ends the run.
//
// Reasoning is not an answer, so a turn that carries only it is empty, as is
// one of whitespace. The checks behind the guard are not asked about an empty
// turn: a pass reported over work the model never summed up would read as a
// success the run did not earn.
// See docs/capabilities/headless.md#a-turn-that-ends-with-nothing.
type emptyTurnGuard struct {
	// next is the close hook behind the guard, nil when the run has none.
	next func(final string) string
	// nudged is whether the previous turn was empty and was handed back, so
	// the next empty one is the second of a pair.
	nudged bool
	// ended is whether the run's last turn was the second empty one.
	ended bool
}

func (g *emptyTurnGuard) close(final string) string {
	if strings.TrimSpace(final) == "" {
		if g.nudged {
			g.ended = true
			return ""
		}
		g.nudged = true
		return emptyTurnNudge
	}
	g.nudged = false
	if g.next == nil {
		return ""
	}
	return g.next(final)
}

// ending is the error the run ends on: the loop's own when it had one, the
// empty-answer ending when the turn it stopped on was the second empty one.
func (g *emptyTurnGuard) ending(err error) error {
	if err == nil && g.ended {
		return errEmptyAnswer
	}
	return err
}
