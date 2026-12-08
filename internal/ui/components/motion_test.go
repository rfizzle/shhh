package components

import (
	"strings"
	"testing"
	"time"
)

// stilled runs a test with motion off and puts it back after.
func stilled(t *testing.T) {
	t.Helper()
	SetStill(true)
	t.Cleanup(func() { SetStill(false) })
}

// Every animated thing the package owns, asked once with motion on and once
// with it off. A new animation joins this table with the reading that proves
// it stands still; the source check in internal/ui is what notices one that
// never asked.
func TestMotion_EveryAnimationStandsStillWhenStilled(t *testing.T) {
	tests := []struct {
		name string
		// draw is the animated thing at two different frames.
		draw func(frame int) string
	}{
		{"the spinner's glyph", func(f int) string { return Spinner{Frame: f}.Glyph() }},
		{"the working label's sweep", func(f int) string {
			return animLabel{frame: f, label: "waiting…", lead: Spinner{Frame: f}.Glyph() + " "}.view()
		}},
		{"the working label's entrance", func(f int) string {
			// The entrance counts down with the turn's age, not the frame.
			return animLabel{arriving: 12 - 3*f, label: "waiting…"}.view()
		}},
		{"the turn status line", func(f int) string {
			return TurnStatus{Frame: f, Phase: PhaseWaiting, Arriving: 12 - 3*f}.View(60)
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if a, b := tc.draw(0), tc.draw(3); a == b {
				t.Fatalf("%s does not move with motion on, so this row proves nothing", tc.name)
			}
			stilled(t)
			if a, b := tc.draw(0), tc.draw(3); a != b {
				t.Errorf("%s moves with motion off: %q then %q", tc.name, a, b)
			}
		})
	}
}

func TestMotion_ThePlaceASpinnerTurnedIsTheWorkingMarkAndItsWord(t *testing.T) {
	stilled(t)
	if got := (Spinner{Frame: 5}).Glyph(); got != StateRunning.Glyph() {
		t.Errorf("a stilled spinner draws %q, want the state table's %q", got, StateRunning.Glyph())
	}
	view := TurnStatus{Frame: 5, Phase: PhaseWaiting}.View(60)
	if !strings.Contains(view, StateRunning.Glyph()) || !strings.Contains(view, "waiting") {
		t.Errorf("a stilled turn status is a mark and a word, got %q", view)
	}
	for _, frame := range SpinnerFrames {
		if strings.Contains(view, frame) {
			t.Errorf("a stilled turn status still draws the frame %q", frame)
		}
	}
}

func TestMotion_ASpinnerWithNoWordOfItsOwnGetsOne(t *testing.T) {
	s := NewSpinnerModel()
	if got := SpinnerWorded(s); !strings.Contains(got, s.View()) || !strings.Contains(got, StateRunning.Word()) {
		t.Errorf("moving, a spinner standing alone is its frame and the word: %q", got)
	}
	if SpinnerTick(s) == nil {
		t.Error("moving, the spinner ticks")
	}
	stilled(t)
	if SpinnerTick(s) != nil {
		t.Error("a stilled spinner scheduled a tick")
	}
	if got := SpinnerWorded(s); !strings.Contains(got, StateRunning.Glyph()) || !strings.Contains(got, StateRunning.Word()) {
		t.Errorf("a stilled spinner standing alone is the mark and its word, got %q", got)
	}
	if got := SpinnerView(s); strings.Contains(got, StateRunning.Word()) || !strings.Contains(got, StateRunning.Glyph()) {
		t.Errorf("a stilled spinner beside a word of its own is the mark alone, got %q", got)
	}
}

func TestMotion_AClockIsNeverRedrawnFasterThanTenSeconds(t *testing.T) {
	if got := ClockEvery(500 * time.Millisecond); got != 500*time.Millisecond {
		t.Errorf("moving, a clock keeps its interval, got %v", got)
	}
	stilled(t)
	if got := ClockEvery(500 * time.Millisecond); got != StillClockInterval {
		t.Errorf("stilled, a clock waits %v, got %v", StillClockInterval, got)
	}
	if got := ClockEvery(time.Minute); got != time.Minute {
		t.Errorf("a clock already slower than the floor is left alone, got %v", got)
	}
}

func TestMotion_AFieldDrawsNoCaretOfItsOwnThatBlinks(t *testing.T) {
	if !NewTextInput().Styles().Cursor.Blink {
		t.Fatal("moving, a field's caret blinks, so this row proves nothing")
	}
	stilled(t)
	if NewTextInput().Styles().Cursor.Blink || NewTextArea().Styles().Cursor.Blink {
		t.Error("a field created while stilled blinks")
	}
	// A field made before the switch is brought along where it is drawn.
	SetStill(false)
	in := NewTextInput()
	SetStill(true)
	StyleTextInput(&in)
	if in.Styles().Cursor.Blink {
		t.Error("a field made before the switch kept its blink")
	}
}
