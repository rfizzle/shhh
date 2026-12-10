package components

import "strings"

// The rail's SPEND block: what the session has cost, and whose it is. It is a
// file of its own so the block that says money says it in one place.

// InspectorSpend is the SPEND block. A bill in dollars leads with the session
// total and says on a line under it how that divides between the agent the
// session is, its children and what neither accounts for; a bill the pricing
// table could not price in full is what the block always was, the turn's
// figure on the heading and the session's total in a row under it. The
// per-model shares the total adds up to are the /stats screen's
// (docs/interface/surfaces.md#the-inspector-rail).
type InspectorSpend struct {
	Turn    string
	Session string
	// Lead is that the heading carries the session total, which the host says
	// of a bill it priced in dollars throughout.
	Lead bool
	// Breakdown is the line under a leading total: the parts it adds up to,
	// joined by " · ". It is empty where there is nothing to divide.
	Breakdown string
}

func (r InspectorRail) spendBlock(width int) (railBlock, bool) {
	s := r.Spend
	if s == nil || (s.Turn == "" && s.Session == "") {
		return railBlock{}, false
	}
	if s.Lead && s.Session != "" {
		b := railBlock{heading: railHeading("SPEND", sty.body.Render(s.Session), sty.body, width), class: railStatic}
		// The heading is the whole of the block collapsed: the total is the one
		// figure it is read for.
		b.collapsedHeading = b.heading
		for _, line := range wrapParts(s.Breakdown, railRoom(width, "", inspectorIndent)) {
			b.rows = append(b.rows, railLine{text: railRow(sty.dim.Render(line), "", width, inspectorIndent),
				pinned: true, stated: true})
		}
		return b, true
	}
	// The bill reads the same from send to send. Collapsed, the heading
	// carries the session total beside the turn's cost, and the shares, which
	// add up to it, are /stats's.
	b := railBlock{heading: railHeading("SPEND", sty.body.Render(s.Turn), sty.body, width), class: railStatic}
	if s.Session != "" {
		collapsed := sty.dim.Render("session " + s.Session)
		if s.Turn != "" {
			collapsed = sty.body.Render(s.Turn) + sty.dim.Render(" · ") + collapsed
		}
		b.collapsedHeading = railHeading("SPEND", collapsed, sty.body, width)
	}
	if s.Session != "" {
		// The total is the one figure the block is read for, and the one a
		// short rail keeps.
		b.rows = append(b.rows, railLine{text: railRow(sty.dim.Render("session total · "+s.Session), "", width, inspectorIndent),
			pinned: true, stated: true})
	}
	return b, true
}

// wrapParts breaks a " · "-joined line at its separators into rows no wider
// than room, so a figure is never clipped: a rail too narrow for the whole
// line gives the rest to a second row.
func wrapParts(line string, room int) []string {
	if line == "" {
		return nil
	}
	var rows []string
	cur := ""
	for _, part := range strings.Split(line, " · ") {
		switch {
		case cur == "":
			cur = part
		case len([]rune(cur+" · "+part)) <= room:
			cur += " · " + part
		default:
			rows = append(rows, cur)
			cur = part
		}
	}
	return append(rows, cur)
}
