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

	tea "charm.land/bubbletea/v2"

	"github.com/rfizzle/shhh/internal/ui/trustreview"
)

// TrustReview is the review the host built for /trust.
type TrustReview struct {
	// Screen is the review; nil with Say empty is nothing to review.
	Screen *trustreview.Screen
	// Answer carries out an accept or a skip and returns the line the
	// session closes on. Esc is never passed to it: it remembers nothing.
	Answer func(trustreview.Answer) string
	// Say is why the review is not offered here, with Screen nil: a start
	// below the checkout's root, say.
	Say string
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
	done, answer := held.Screen.Update(msg)
	if !done {
		return false, overlayAction{}
	}
	m.screens = m.screens.without(stateTrustReview)
	if answer == trustreview.Back || held.Answer == nil {
		return true, overlayAction{close: true}
	}
	return true, overlayAction{close: true, note: held.Answer(answer)}
}

// trustReviewLines draws the review into the pane.
func (m Model) trustReviewLines(width, height int) []string {
	held := m.screens.trustReview()
	if held == nil {
		return nil
	}
	held.Screen.SetSize(width, height)
	return strings.Split(held.Screen.View(width), "\n")
}

// renderTrustReviewHint is the line the pane leaves where the draft box was:
// the screen draws its own keys, so this states the way out.
func (m Model) renderTrustReviewHint() []hintSeg { return paneHint("trust review") }
