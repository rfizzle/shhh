package components

// The quiet rail's vitals line: the context window's occupancy and the
// session's bill, on one line under the map. It is the rail's whole account
// of the two figures while the CONTEXT and SPEND blocks are not standing, and
// the one home for them while the rail is on screen
// (docs/interface/surfaces.md#the-inspector-rail).

import (
	"fmt"
	"strings"
)

// RailVitals names the vitals line where a rail names its blocks: the foot
// line a short rail ends on.
const RailVitals = "VITALS"

// contextMark is what the context figure gains past the warning the window's
// meter turns at. It is a mark beside the colour and never the colour alone,
// so a monochrome terminal reads the same pressure
// (docs/interface/principles.md#colour-never-carries-meaning-alone).
const contextMark = "▲"

// vitalsBlock is the one line: `context 32% · $0.64`. The figure is the
// session's whichever agent holds the keyboard, as the bill is. A bill the
// pricing table could not price says its tokens, the way SPEND says them.
//
// It reads live whatever the window says. It is one row with nothing to fold,
// and the frame's line leaves both figures to it while the rail is up, so a
// rail short of height gives up a standing block before it gives up this.
func (r InspectorRail) vitalsBlock(width int) (railBlock, bool) {
	var parts []string
	if c := r.Context; c != nil && c.Window > 0 {
		pct := min(max(c.Pct, 0), 100)
		figure := fmt.Sprintf("%d%%", pct)
		if c.Estimated {
			figure = "~" + figure
		}
		if ctxLevel(pct, c.WarnPct, c.AlertPct) != "" {
			figure += " " + contextMark
		}
		style := ctxStyle(pct, c.WarnPct, c.AlertPct)
		parts = append(parts, sty.dim.Render("context ")+style.Render(figure))
	}
	if s := r.Spend; s != nil && s.Session != "" {
		parts = append(parts, sty.body.Render(s.Session))
	}
	if len(parts) == 0 {
		return railBlock{}, false
	}
	return railBlock{heading: indentRow(strings.Join(parts, sty.dim.Render(" · ")), width), class: railLive}, true
}
