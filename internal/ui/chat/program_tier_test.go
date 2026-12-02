package chat

import (
	"strings"
	"testing"
)

func TestProgram_HelpAndThePaletteOpenOnTheCoreTier(t *testing.T) {
	m, _ := scriptedSession(programTurn{text: "Hello from the scripted provider."})
	tm := runProgramAt(t, m, 110, 40)
	// The sheet is written at the bottom of the feed with its commands at the
	// top, so page back to them.
	send(tm, "/help keys")
	waitForText(t, tm, "approval policy")
	programPress(t, tm, "pgup", "pgup", "pgup", "pgup", "pgup", "pgup", "pgup")
	waitForAll(t, tm, "/help all", "/context")
	send(tm, "/help all")
	waitForText(t, tm, "approval policy")
	programPress(t, tm, "pgup", "pgup", "pgup", "pgup", "pgup", "pgup")
	waitForAll(t, tm, "/rewind [n]", "/compact")
	programPress(t, tm, "pgdn", "pgdn", "pgdn", "pgdn", "pgdn", "pgdn", "pgdn", "pgdn", "pgdn")
	programPress(t, tm, "ctrl+/")
	waitForAll(t, tm, "more commands", "/edit")
	// The core commands stand above the row that opens the rest.
	for range 6 {
		programPress(t, tm, "down")
	}
	waitForText(t, tm, "❯ more commands")
	programPress(t, tm, "enter")
	waitForGone(t, tm, "more commands")
	programPress(t, tm, "a", "l", "e", "r", "t", "s")
	waitForText(t, tm, "1 of")
	programPress(t, tm, "enter")
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "more commands") {
		t.Fatalf("the palette should have closed on the command it ran:\n%s", frame)
	}
}
