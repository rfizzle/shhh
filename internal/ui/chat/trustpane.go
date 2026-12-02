package chat

// The trust review in a running session: `/trust` with nothing after it opens
// the same review the session's start does, as a pane, where there is
// something to review. What it answers is carried out by the host that built
// it; the session holds the screen and says what became of the answer. An accept
// loads from the next session except what this one already reads as it runs,
// because most of what the checkout declares was assembled when it started.
// See docs/capabilities/approvals-and-safety.md#the-review-in-a-session.

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/rfizzle/shhh/internal/ui/keys"
	"github.com/rfizzle/shhh/internal/ui/trustreview"
)

// TrustReview is the review the host built for /trust.
type TrustReview struct {
	// Screen is the review; nil with Say empty is nothing to review.
	Screen *trustreview.Screen
	// Answer carries out an accept or a skip and returns the line the
	// session closes on, and whether an accept was recorded. Esc is never
	// passed to it: it remembers nothing.
	Answer func(trustreview.Answer) (line string, accepted bool)
	// Say is why the review is not offered here, with Screen nil: a start
	// below the checkout's root, say.
	Say string

	// The pane's own state after an accept, held with the screen so the
	// Model has no field for it: closing is the line while the restart is
	// on offer, offeredAt when it was first offered, and restart that its
	// key was taken.
	closing   string
	offeredAt time.Time
	restart   bool
}

// openTrust is a bare /trust: the review where there is one to open, and the
// manager's answer everywhere else. The forms with words after them
// (`/trust off`) are the manager's alone.
//
// It waits for a finished turn, and asks that before the review is built: a
// turn that is still running may be writing the very files the review reads,
// an accept is only taken for files that still read as they were shown, and
// building the reading reads files and opens the store, which a refused open
// must not do. `/trust off` does not read the files and stays open mid-turn.
func (m Model) openTrust() (tea.Model, tea.Cmd) {
	if m.trust().ReviewPane == nil {
		return m.systemNotice(m.trustCommand(nil))
	}
	if m.working() {
		return m.surfaceNotice("/trust needs the turn to be finished to open the review — it reads files the running turn may be writing. ctrl+c ends the turn")
	}
	review := m.trust().ReviewPane()
	switch {
	case review.Screen != nil:
		m.screens = m.screens.with(stateTrustReview, &review)
		m.enterSurface(stateTrustReview)
		return m, nil
	case review.Say != "":
		return m.systemNotice(review.Say)
	}
	return m.systemNotice(m.trustCommand(nil))
}

// trustReview is the review while its pane is up.
func (h heldScreens) trustReview() *TrustReview { return heldAs[TrustReview](h, stateTrustReview) }

// answerTrustReview hands the screen a key press and nothing else: a paste
// is refused ahead of it (system.go) and the pointer opens nothing here, so
// no answer arrives but from the keyboard. The screen's own two-step accept
// and settle delay stand; the model's turn has no way to press a key. The
// host closes the pane and says the line the answer came to, nothing for esc.
func (m *Model) answerTrustReview(msg tea.KeyPressMsg) (bool, overlayAction) {
	held := m.screens.trustReview()
	if held == nil {
		return true, overlayAction{close: true}
	}
	if held.closing != "" {
		return m.answerTrustClosing(held, msg)
	}
	done, answer := held.Screen.Update(msg)
	if !done {
		return false, overlayAction{}
	}
	if answer == trustreview.Back || held.Answer == nil {
		return true, m.closeHeld(stateTrustReview, "")
	}
	line, accepted := held.Answer(answer)
	if !accepted {
		return true, m.closeHeld(stateTrustReview, line)
	}
	if !m.restartSafe() {
		return true, m.closeHeld(stateTrustReview, line+" "+trustreview.RestartRefused)
	}
	held.closing, held.offeredAt = line, clock()
	return true, overlayAction{}
}

// restartSafe is whether a restart could lose nothing: no turn, no card, no
// child, no queued message, no draft or attachment, and a store the
// conversation is saved in. It is asked when the offer is made and again when
// its key is pressed, because the session goes on while the pane is up.
func (m Model) restartSafe() bool {
	active, blocked := m.activeAgents()
	return m.wiring.DB != nil && m.turnState() == stateInput && m.approval.request == nil &&
		active+blocked == 0 && len(m.steering) == 0 && len(m.followUps) == 0 &&
		m.input.Value() == "" && len(m.attachments) == 0
}

// answerTrustClosing is the offer's one key. The restart is its own key
// pressed on that offer, as a key and nothing else (a paste is dropped before
// it gets here). It is never the confirm that accepted, so a key held down
// through that confirm, and repeating, answers nothing here; the offer also
// waits a moment before it answers at all. Any other key leaves the pane and
// the closing line stays in the transcript.
func (m *Model) answerTrustClosing(held *TrustReview, msg tea.KeyPressMsg) (bool, overlayAction) {
	if clock().Sub(held.offeredAt) < trustOfferSettle || keys.Match(msg, keys.Confirm.Yes) {
		return true, overlayAction{}
	}
	if !keys.Match(msg, keys.TrustReview.Restart) {
		return true, m.closeHeld(stateTrustReview, held.closing)
	}
	if !m.restartSafe() {
		return true, m.closeHeld(stateTrustReview, held.closing+" "+trustreview.RestartRefused)
	}
	held.restart = true
	return true, overlayAction{run: m.quitNow()}
}

// trustOfferSettle is how long the offer takes no key, the review's own
// settle.
const trustOfferSettle = 300 * time.Millisecond

// Restarting reports that the session ended on the restart key, which the
// host reads once the program has returned: it opens the same conversation
// in a new pass. The request lives in the review's held state, so a session
// that never took the key is never one.
func (m Model) Restarting() bool {
	held := m.screens.trustReview()
	return m.quitting && held != nil && held.restart
}

// trustReviewLines draws the review into the pane.
func (m Model) trustReviewLines(width, height int) []string {
	held := m.screens.trustReview()
	if held == nil {
		return nil
	}
	if held.closing != "" {
		return strings.Split(trustreview.Closing(held.closing, width), "\n")
	}
	return paneRows(held.Screen, width, height)
}

// renderTrustReviewHint is the line the pane leaves where the draft box was:
// the screen draws its own keys, so this states the way out.
func (m Model) renderTrustReviewHint() []hintSeg { return paneHint("trust review") }
