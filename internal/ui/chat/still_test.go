package chat

// Motion can be stilled (docs/interface/principles.md#motion-can-be-stilled).
// What these hold is the chain's rule while the setting is on: the one tick
// scheduled is the clock's and never the spinner's, a chunk repaints itself
// because no tick will, and switching the setting under a running turn swaps
// the kind of chain rather than leaving two or none.

import (
	"strings"
	"testing"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/ui/components"
)

func stillOn(t *testing.T) {
	t.Helper()
	components.SetStill(true)
	t.Cleanup(func() { components.SetStill(false) })
}

// startedTurn is a session whose turn is in flight, started with motion in
// whatever state the test left it.
func startedTurn(t *testing.T) Model {
	t.Helper()
	m := spinModel(t)
	m.input.SetValue("do the thing")
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	return next.(Model)
}

func TestStill_ATurnStartsTheClocksChainAndNotTheSpinners(t *testing.T) {
	stillOn(t)
	m := startedTurn(t)
	if !m.spinning || !m.stilled.on {
		t.Fatalf("a stilled turn wants the clock's chain: spinning=%v still=%v", m.spinning, m.stilled.on)
	}
	if m.animating() {
		t.Fatal("a stilled chain is not an animation: a chunk must repaint itself")
	}
	// The spinner's own tick, were one to arrive, is a stale chain's and
	// answers with nothing and advances nothing.
	next, cmd := m.Update(spinner.TickMsg{})
	got := next.(Model)
	if cmd != nil {
		t.Fatal("a spinner tick answered a stilled screen with a command")
	}
	if got.spinFrame != m.spinFrame {
		t.Fatalf("a stilled screen advanced its frame on a spinner tick: %d -> %d", m.spinFrame, got.spinFrame)
	}
}

func TestStill_TheClocksTickRedrawsAndContinues(t *testing.T) {
	stillOn(t)
	m := startedTurn(t)
	seq := m.stilled.seq
	next, cmd := m.Update(stillTickMsg{seq: seq})
	got := next.(Model)
	if cmd == nil {
		t.Fatal("a working turn's clock tick must schedule the next one")
	}
	if got.spinFrame != m.spinFrame+1 {
		t.Fatalf("the tick moves the frame the rail's cache is keyed on: %d -> %d", m.spinFrame, got.spinFrame)
	}
	if !got.spinning || !got.stilled.on {
		t.Fatal("the chain is gone after its own tick")
	}
	// A tick from a superseded chain answers to no one.
	next, cmd = got.Update(stillTickMsg{seq: seq - 1})
	if cmd != nil {
		t.Fatal("a superseded clock tick scheduled another")
	}
	if next.(Model).spinFrame != got.spinFrame {
		t.Fatal("a superseded clock tick moved the frame")
	}
}

func TestStill_TheChainEndsWhenNothingIsWorking(t *testing.T) {
	stillOn(t)
	m := startedTurn(t)
	m.setTurnState(stateInput)
	m.turnOpen = false
	next, cmd := m.Update(stillTickMsg{seq: m.stilled.seq})
	got := next.(Model)
	if got.spinning || cmd != nil {
		t.Fatalf("an idle stilled screen keeps no chain: spinning=%v cmd=%v", got.spinning, cmd != nil)
	}
}

func TestStill_TurningItOnUnderARunningTurnSwapsTheChain(t *testing.T) {
	m := startedTurn(t)
	if !m.spinning || m.stilled.on {
		t.Fatalf("the turn should start on the spinner's chain: spinning=%v still=%v", m.spinning, m.stilled.on)
	}
	stillOn(t)
	// The spinner's last tick lands after the switch: it ends there and the
	// tail starts the clock's chain.
	next, _ := m.Update(spinner.TickMsg{})
	got := next.(Model)
	if !got.spinning || !got.stilled.on {
		t.Fatalf("the clock's chain should have replaced the spinner's: spinning=%v still=%v", got.spinning, got.stilled.on)
	}
	if got.spinFrame != m.spinFrame {
		t.Fatal("the spinner's tick advanced a frame on a stilled screen")
	}

	// And back: the clock's pending tick finds motion on, and the spinner's
	// chain starts in its place.
	components.SetStill(false)
	next, cmd := got.Update(stillTickMsg{seq: got.stilled.seq})
	back := next.(Model)
	if !back.spinning || back.stilled.on || cmd == nil {
		t.Fatalf("the spinner's chain should be back: spinning=%v still=%v cmd=%v", back.spinning, back.stilled.on, cmd != nil)
	}
	// The clock's stale tick, arriving again, changes nothing.
	again, cmd := back.Update(stillTickMsg{seq: got.stilled.seq})
	if cmd != nil || !again.(Model).spinning || again.(Model).stilled.on {
		t.Fatal("a stale clock tick disturbed the spinner's chain")
	}
}

func TestStill_ACounterLandsInTheFrameItChanges(t *testing.T) {
	stillOn(t)
	var o components.Odometer
	o.Toward(100, 0)
	o.Toward(40_000, 1)
	if o.Easing() || o.Reading(40_000) != 40_000 {
		t.Fatalf("a stilled counter climbed: easing=%v reading=%d", o.Easing(), o.Reading(40_000))
	}
}

// The route the driven scene takes: /ui still on typed into the draft, a turn
// that waits on the model, and the screen the reader sees while it waits —
// the working mark and its word, never a spinner frame — and then /ui still
// off once the turn is over.
func TestProgram_StillStopsTheSpinnerAndStillOffBringsItBack(t *testing.T) {
	t.Cleanup(func() { components.SetStill(false) })
	hold := make(chan struct{})
	p := &programProvider{turns: []programTurn{{text: "the scripted answer", hold: hold}}}
	tm := runProgram(t, New([]llm.Message{{Role: llm.RoleSystem, Content: "sys"}}, streamOf(p), Wiring{}))

	tm.Type("/ui still on")
	tm.Send(programEnter)
	waitForText(t, tm, "motion stilled")
	tm.Type("start the work")
	tm.Send(programEnter)
	waitForText(t, tm, "▸ waiting…")
	if f := tm.frame.Load(); f != nil {
		for _, frame := range components.SpinnerFrames {
			if strings.Contains(*f, frame) {
				t.Fatalf("a stilled turn drew the spinner frame %q:\n%s", frame, *f)
			}
		}
	}

	close(hold)
	waitForText(t, tm, "the scripted answer")
	tm.Type("/ui still off")
	tm.Send(programEnter)
	waitForText(t, tm, "motion back")
	if components.Still() {
		t.Fatal("/ui still off left motion stilled")
	}
	finalFrame(t, tm)
}

func TestStill_UIStillFlipsItAndSavesIt(t *testing.T) {
	t.Cleanup(func() { components.SetStill(false) })
	var wrote [][2]string
	m := spinModel(t)
	m.wiring.ConfigWriter = func(key, value string) error {
		wrote = append(wrote, [2]string{key, value})
		return nil
	}
	if out := m.uiCommand([]string{"/ui", "still", "on"}); !components.Still() || !strings.Contains(out, "stilled") {
		t.Fatalf("/ui still on = %q, still=%v", out, components.Still())
	}
	if len(wrote) != 1 || wrote[0] != [2]string{"appearance.still", "true"} {
		t.Fatalf("persisted %v, want appearance.still=true", wrote)
	}
	if out := m.uiCommand([]string{"/ui", "still", "on"}); !strings.Contains(out, "already") {
		t.Fatalf("saying it twice = %q", out)
	}
	m.uiCommand([]string{"/ui", "still", "off"})
	if components.Still() || len(wrote) != 2 || wrote[1] != [2]string{"appearance.still", "false"} {
		t.Fatalf("/ui still off left still=%v, persisted %v", components.Still(), wrote)
	}
	if out := m.uiCommand([]string{"/ui", "still", "maybe"}); !strings.Contains(out, "unknown still setting") {
		t.Fatalf("/ui still maybe = %q", out)
	}
}
