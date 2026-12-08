package chat

import (
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/project"
)

func TestProgram_HelpAndThePaletteOpenOnTheCoreTier(t *testing.T) {
	m, _ := scriptedSession(programTurn{text: "Hello from the scripted provider."})
	// No recent files, so the palette's groups — and the rows walked below —
	// do not depend on the directory the suite runs in.
	m.recentFiles = func() []project.RecentFile { return nil }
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
	waitForAll(t, tm, "SCREENS", "more commands", "/help")
	// The rail's screens and the core commands stand above the row that
	// opens the rest, each group in its share of the panel: five screens,
	// then three core commands and the row.
	for range 8 {
		programPress(t, tm, "down")
	}
	waitForText(t, tm, "❯ more commands")
	programPress(t, tm, "enter")
	waitForGone(t, tm, "more commands")
	programPress(t, tm, "a", "l", "e", "r", "t", "s")
	// The command by its name, as its screen's row: a screen is listed once.
	waitForAll(t, tm, "1 of", "ALERTS", "/alerts")
	programPress(t, tm, "enter")
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "more commands") {
		t.Fatalf("the palette should have closed on the command it ran:\n%s", frame)
	}
}

// The rail's screens are reached from the palette by a few letters of the
// block's name and enter, with no pointer, each left by its own esc.
func TestProgram_ThePaletteOpensTheRailsScreens(t *testing.T) {
	m, _ := scriptedSession(programTurn{text: "Hello from the scripted provider."})
	m.recentFiles = func() []project.RecentFile { return nil }
	tm := runProgramAt(t, m, 110, 40)
	send(tm, "say hello")
	waitForText(t, tm, "Hello from the scripted provider.")
	for _, door := range []struct{ letters, row, screen string }{
		{"cont", "❯ CONTEXT", "❯ context"},
		{"spen", "❯ SPEND", "❯ spend"},
		{"this", "❯ THIS TURN", "❯ turns"},
		{"proc", "❯ PROCESSES", "0 processes running"},
	} {
		programPress(t, tm, "ctrl+/")
		waitForText(t, tm, "SCREENS")
		for _, r := range door.letters {
			programPress(t, tm, string(r))
		}
		waitForText(t, tm, door.row)
		programPress(t, tm, "enter")
		waitForText(t, tm, door.screen)
		programPress(t, tm, "esc")
		waitForGone(t, tm, door.screen)
	}
	programPress(t, tm, "ctrl+/")
	programPress(t, tm, "c", "o", "s", "t")
	waitForAll(t, tm, "RELATED", "SPEND", "/stats")
}
