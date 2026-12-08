package chat

import (
	"fmt"
	"strconv"

	"github.com/rfizzle/shhh/internal/ui/components"
)

// stillStatus is the setting as /ui reads it back.
func stillStatus() string {
	if components.Still() {
		return "on"
	}
	return "off"
}

// stillNote says what the new state means rather than repeating it.
func stillNote(on bool) string {
	if on {
		return "motion stilled: a spinner is one mark beside its word, labels do not arrive or glint, counters land at once, and a clock is redrawn when its row is and otherwise every ten seconds."
	}
	return "motion back: spinners turn, labels arrive and counters climb."
}

// stillCommand handles /ui still: whether anything on the screen may move
// with no event behind it (docs/interface/principles.md#motion-can-be-stilled).
// It flips motion for the session at once and persists the answer, as /ui
// mouse and /ui notify do; the chain that animates the screen is started or
// ended by the next message, not here (spin.go).
func (m *Model) stillCommand(parts []string) string {
	if len(parts) == 2 {
		return "stilled: " + stillStatus() +
			"\nusage: /ui still <on|off> — on, nothing moves unless something happened: a spinner is one mark beside its word and a clock is redrawn every ten seconds"
	}
	if len(parts) != 3 {
		return "usage: /ui still <on|off>"
	}
	on, ok := parseToggle(parts[2])
	if !ok {
		return failed("ui", fmt.Sprintf("unknown still setting %q (on, off)", parts[2]))
	}
	if on == components.Still() {
		if on {
			return "motion is already stilled"
		}
		return "motion is already on"
	}
	components.SetStill(on)
	m.invalidateRenderCache()
	note := stillNote(on)
	if m.wiring.ConfigWriter == nil {
		return note + "\nThis session cannot write the config file, so it is for this session only."
	}
	if err := m.wiring.ConfigWriter("appearance.still", strconv.FormatBool(on)); err != nil {
		return note + "\nIt could not be saved: " + err.Error()
	}
	return note + " Saved — new sessions start this way."
}
