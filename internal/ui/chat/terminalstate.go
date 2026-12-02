package chat

import "github.com/rfizzle/shhh/internal/ui/caps"

// terminalState is what the terminal is and what it has said: its size,
// what it can do, whether the window is in front, the tab's title and
// progress state, and the rail's width. It is embedded in the Model, so its
// fields are promoted and read as they did when they were the Model's own;
// it is a value, copied with the Model every frame, and holds no pointer.
type terminalState struct {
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
	// resizeSeq names the latest resize, so the settle scheduled for an
	// abandoned width recognises itself as stale (resizeSettledMsg).
	resizeSeq int
	// railCols is the inspector rail's column count when the session was
	// given one (appearance.rail_width, /ui rail), and zero when it is the
	// width ladder's to decide. Both go through railWidth, which holds a
	// given number to the same limits it holds the ladder to (layout.go).
	railCols int
}
