package chat

// The reading screen, from a command to two tabs along and out again
// (program_routes_test.go says what these are for).

import (
	"testing"

	"github.com/rfizzle/llm"
)

// `/turns` opens the reading on its turns tab through the whole program; tab
// walks the strip to the alerts and then the spend, each drawn under the
// strip, and one esc leaves the reading from there with the transcript as it
// was.
func TestProgram_TheReadingWalksItsTabsAndLeaves(t *testing.T) {
	usage := &llm.Usage{PromptTokens: 1200, CompletionTokens: 80}
	m, _ := scriptedSession(
		programTurn{text: "The first answer.", usage: usage},
		programTurn{text: "The second answer.", usage: usage},
	)
	tm := runProgramAt(t, m, 130, 40)

	send(tm, "first")
	waitForText(t, tm, "The first answer.")
	send(tm, "second")
	waitForText(t, tm, "The second answer.")

	send(tm, "/turns")
	waitForAll(t, tm, "❯ turns", "/turns · 2 turns", "turns · [tab] the next tab")
	programPress(t, tm, "tab")
	waitForAll(t, tm, "❯ alerts", "/alerts", "alerts · [tab] the next tab")
	programPress(t, tm, "tab")
	waitForAll(t, tm, "❯ spend", "/stats · 1 model · 2 turns")
	programPress(t, tm, "esc")
	waitForGone(t, tm, "❯ spend")

	frameHas(t, finalFrame(t, tm), "The second answer.")
}
