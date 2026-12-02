package chat

// The restart an accept in a session offers: one key, taken only where
// nothing typed and nothing running can be lost by it, and carrying nothing
// into the session that opens next.

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/rfizzle/llm"

	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/ui/golden"
	"github.com/rfizzle/shhh/internal/ui/keys"
	"github.com/rfizzle/shhh/internal/ui/trustreview"
)

// restartModel is a session with a store, whose /trust review accepts.
func restartModel(t *testing.T, width int) Model {
	t.Helper()
	var got []trustreview.Answer
	m := trustPaneModel(t, width, &got)
	m.wiring.DB = declineStore(t)
	return m
}

// offeredModel is m after it opened the review and accepted it, with the
// clock moved past the offer's settle when settle is set.
func accepted(t *testing.T, m Model) Model {
	t.Helper()
	m = settled(sendText(t, m, "/trust"))
	m = pressKeys(t, m, paneKey(keys.Screen.Apply))
	return pressKeys(t, m, paneKey(keys.Confirm.Yes))
}

// pastTheSettle holds the clock the offer reads a little after it was made.
func pastTheSettle(t *testing.T) {
	t.Helper()
	was := clock
	now := time.Now().Add(time.Second)
	clock = func() time.Time { return now }
	t.Cleanup(func() { clock = was })
}

// flat is the transcript with its wrapping undone, for a sentence that
// breaks across rows.
func flat(m Model) string { return strings.Join(strings.Fields(ansi.Strip(m.renderHistory())), " ") }

func yes() tea.KeyPressMsg { return paneKey(keys.Confirm.Yes) }

// restartKey is the offer's own key, which is never the confirm's.
func restartKey() tea.KeyPressMsg { return paneKey(keys.TrustReview.Restart) }

// With an empty draft and nothing running the accept offers the restart, the
// offer takes the key once it has settled, and the session leaves on it.
func TestTrustRestart_TheKeyRestartsAnIdleSession(t *testing.T) {
	m := accepted(t, restartModel(t, 110))
	if m.state != stateTrustReview || !strings.Contains(m.screen(), "restart now") {
		t.Fatalf("no offer: state %v\n%s", m.state, m.screen())
	}
	next, cmd := m.Update(restartKey())
	m = next.(Model)
	if m.Restarting() || cmd != nil {
		t.Fatal("a key inside the settle restarted the session")
	}
	pastTheSettle(t)
	// The yes that accepted may still be held down and repeating: after the
	// settle it still restarts nothing and leaves the offer up.
	for range 5 {
		next, cmd = m.Update(yes())
		m = next.(Model)
	}
	if m.Restarting() || cmd != nil || m.state != stateTrustReview || m.screens.trustReview().closing == "" {
		t.Fatal("a repeated yes acted on the offer")
	}
	next, cmd = m.Update(restartKey())
	m = next.(Model)
	if !m.Restarting() || cmd == nil {
		t.Fatalf("the key did not restart: restarting %v", m.Restarting())
	}
}

// A restart is the key press on the offer and nothing else: a paste of the
// key, any other key and a click leave the session as it was.
func TestTrustRestart_OnlyTheKeyPressTakesIt(t *testing.T) {
	m := accepted(t, restartModel(t, 110))
	pastTheSettle(t)
	next, cmd := m.Update(tea.PasteMsg{Content: "y"})
	m = next.(Model)
	next, _ = m.Update(tea.PasteMsg{Content: "y\n"})
	m = next.(Model)
	next, _ = m.Update(tea.MouseClickMsg{X: 3, Y: 3, Button: tea.MouseLeft})
	m = next.(Model)
	if m.Restarting() || cmd != nil || m.state != stateTrustReview || m.screens.trustReview().closing == "" {
		t.Fatalf("a paste or a click acted on the offer: restarting %v, state %v", m.Restarting(), m.state)
	}
	m = pressKeys(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.Restarting() || m.state == stateTrustReview {
		t.Fatalf("esc: restarting %v, state %v", m.Restarting(), m.state)
	}
	if !strings.Contains(m.renderHistory(), "answer accept") {
		t.Errorf("the closing line was not kept:\n%s", m.renderHistory())
	}
}

// The offer is made only where nothing can be lost, and each way something
// could be lost withholds it and says why.
func TestTrustRestart_NothingTypedOrRunningCanBeLost(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(*Model)
	}{
		{"a draft with text in it", func(m *Model) { m.input.SetValue("half a sentence") }},
		{"a running turn", func(m *Model) { m.setTurnState(stateStreaming) }},
		{"a waiting approval card", func(m *Model) { m.setTurnState(stateConfirmRun); m.approval.request = &approvalRequest{} }},
		{"a queued message", func(m *Model) {
			m.steering = append(m.steering, steeringItem{text: "and then", id: m.queue.next(), kind: queuedNote})
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			// The state is there when the accept lands: no offer is made.
			m := settled(sendText(t, restartModel(t, 110), "/trust"))
			c.set(&m)
			m = pressKeys(t, m, paneKey(keys.Screen.Apply))
			m = pressKeys(t, m, yes())
			if m.state == stateTrustReview || m.Restarting() || !strings.Contains(flat(m), trustreview.RestartRefused) {
				t.Fatalf("offered over %s: state %v\n%s", c.name, m.state, m.renderHistory())
			}

			// The state arrives while the offer is up: the key is refused.
			m = accepted(t, restartModel(t, 110))
			pastTheSettle(t)
			c.set(&m)
			next, _ := m.Update(restartKey())
			m = next.(Model)
			if m.Restarting() || m.quitting || !strings.Contains(flat(m), trustreview.RestartRefused) {
				t.Fatalf("restarted over %s: restarting %v\n%s", c.name, m.Restarting(), m.renderHistory())
			}
		})
	}
}

// A session with no store has nowhere to save the conversation it would
// reopen, so it is offered nothing.
func TestTrustRestart_NeedsAStore(t *testing.T) {
	m := restartModel(t, 110)
	m.wiring.DB = nil
	m = accepted(t, m)
	if m.state == stateTrustReview || m.Restarting() {
		t.Fatalf("offered with no store: state %v", m.state)
	}
}

// What a restart opens is built from the wiring alone: a grant given in the
// session, a role waved through, an edit grant and a mode cycled to are the
// Model's and are gone in the Model the next pass builds, which asks again
// and starts in the mode the wiring gives.
func TestTrustRestart_CarriesNoGrantAndNoMode(t *testing.T) {
	m := restartModel(t, 110)
	m.wiring.Mode = permission.ModeManual
	m.policy.mode = permission.ModeAuto
	m.grantCommand("go test ./...", grantOffer{length: forThisSession})
	m.grantRole("explorer")
	m.grantEdit("/tmp/x/file.go", grantOffer{length: forThisSession})
	if !m.commandGranted("go test ./...") || !m.roleGranted("explorer") {
		t.Fatal("the fixture grants nothing")
	}
	m = accepted(t, m)
	pastTheSettle(t)
	next, _ := m.Update(restartKey())
	if !next.(Model).Restarting() {
		t.Fatal("no restart")
	}

	again := New([]llm.Message{{Role: llm.RoleSystem, Content: "sys"}}, mockStream, m.wiring)
	if again.commandGranted("go test ./...") || again.roleGranted("explorer") || len(again.policy.editPaths) != 0 {
		t.Error("a grant crossed the restart")
	}
	if again.policy.mode != permission.ModeManual {
		t.Errorf("the restarted session opened in %v, not the mode a resume gives", again.policy.mode)
	}
}

// The offer and its absence at every width in both palettes.
func TestGolden_TrustRestart(t *testing.T) {
	captureGolden(t, "trust-review-restart", "the trust review's closing line, with and without the restart offer", goldenWidths, func(width int) []golden.Panel {
		offered := accepted(t, restartModel(t, width))
		offeredView := offered.screen()

		m := settled(sendText(t, restartModel(t, width), "/trust"))
		m.input.SetValue("half a sentence")
		m = pressKeys(t, m, paneKey(keys.Screen.Apply))
		m = pressKeys(t, m, yes())
		return []golden.Panel{
			{Label: "accepted in an idle session: the offer", View: offeredView},
			{Label: "accepted over a draft: no offer, the line says why", View: m.screen()},
		}
	})
}
