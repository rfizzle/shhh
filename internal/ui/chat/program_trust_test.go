package chat

// The trust review in a session, from the command line to the closing line
// (program_routes_test.go says what these are for).

import (
	"testing"
	"time"

	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/rfizzle/shhh/internal/ui/trustreview"
)

// /trust reaches the review through the whole program: the right arrow opens
// a kind, enter opens its file, esc goes back up to the summary, the accept
// key asks and the yes answers: the host is asked once and the session says
// what it came to.
func TestProgram_TrustOpensTheReviewAndAnswersIt(t *testing.T) {
	var got []trustreview.Answer
	m, _ := scriptedSession(programTurn{text: "nobody asked the model"})
	r := paneReading(t)
	m.start = &StartInfo{Trust: Trust{ReviewPane: func() TrustReview {
		return TrustReview{Screen: trustreview.New(r), Answer: func(a trustreview.Answer) (string, bool) {
			got = append(got, a)
			return "trusted · it loads from the next session", true
		}}
	}}}
	tm := runProgramAt(t, m, 110, 40)

	send(tm, "/trust")
	waitForAll(t, tm, "Trust this checkout?", "~/src/webapp", "[enter] trust all", "[s] carry on without")
	programPress(t, tm, "right")
	waitForAll(t, tm, "trust review · hooks · not trusted yet")
	programPress(t, tm, "enter")
	waitForAll(t, tm, "trust review · hooks · .shhh/hooks.json · new")
	programPress(t, tm, "esc", "esc")
	waitForAll(t, tm, "Trust this checkout?")
	// The screen takes no answer until it has been drawn and has settled.
	time.Sleep(400 * time.Millisecond)
	programPress(t, tm, "a")
	waitForAll(t, tm, "accept 2 files in 2 kinds?")
	programPress(t, tm, "y")
	waitForAll(t, tm, "trusted · it loads from the next session")
	waitForGone(t, tm, "Trust this checkout?")

	frameHas(t, finalFrame(t, tm), "it loads from the next session")
	if len(got) != 1 || got[0] != trustreview.Accept {
		t.Fatalf("the host was asked %v", got)
	}
}

// An accept in an idle session offers the restart, and its key ends the
// program on the request the host reads: the session leaves on the key alone,
// through the same quit a person's quit takes.
func TestProgram_TrustRestartLeavesOnTheKey(t *testing.T) {
	m, _ := scriptedSessionWith(Wiring{DB: declineStore(t)}, programTurn{text: "nobody asked the model"})
	r := paneReading(t)
	m.start = &StartInfo{Trust: Trust{ReviewPane: func() TrustReview {
		return TrustReview{Screen: trustreview.New(r), Answer: func(trustreview.Answer) (string, bool) {
			return "trusted · it loads from the next session", true
		}}
	}}}
	tm := runProgramAt(t, m, 110, 40)

	send(tm, "/trust")
	waitForAll(t, tm, "Trust this checkout?", "[enter] trust all")
	time.Sleep(400 * time.Millisecond)
	// Nothing in this checkout warns, so enter accepts in one press.
	programPress(t, tm, "enter")
	waitForAll(t, tm, "[R] restart now")
	time.Sleep(400 * time.Millisecond)
	programPress(t, tm, "y")
	programPress(t, tm, "R")
	tm.WaitFinished(t, teatest.WithFinalTimeout(factBound))

	if final := tm.FinalModel(t).(watched).Model; !final.Restarting() {
		t.Fatal("the program ended without the restart request")
	}
}
