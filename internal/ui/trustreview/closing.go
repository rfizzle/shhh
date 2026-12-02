package trustreview

import (
	"strings"

	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/rfizzle/shhh/internal/ui/keys"
)

// Closing is what the review's pane says once an accept in a running session
// is recorded and the session can be restarted in place: the line the host
// closed on, what the restart costs, and the one key that does it. Where no
// restart can be offered the pane is not drawn at all; the session says why
// in its transcript.
// See docs/capabilities/approvals-and-safety.md#the-review-in-a-session.
func Closing(line string, width int) string {
	if width <= 0 {
		return ""
	}
	rows := wrapRows(line+" Or restart this session now: it loads all of it on this conversation, held turn included; "+
		"what you set for this session alone and every grant given in it are dropped, "+
		"and background processes stop as they do on a quit.", width)
	offers := []components.KeyOffer{
		components.OfferAs(keys.TrustReview.Restart, "restart now"),
		components.OfferAs(keys.Screen.Quit, components.EscBack+" — carry on"),
	}
	out := []string{paint(components.Palette.Bright, components.Clip("trust review · accepted", width)), rule(width)}
	out = append(out, rows...)
	out = append(out, "", rule(width))
	out = append(out, components.HintRows(offers, width)...)
	return strings.Join(out, "\n")
}

// RestartRefused is the sentence a closing line ends on when no restart is
// offered: the key is held back while anything typed or running could be
// lost by it.
const RestartRefused = "No restart is offered while a turn runs, a card waits, a message is queued or the draft holds text: " +
	"finish or clear it first."
