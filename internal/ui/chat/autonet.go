package chat

// Auto mode's command network, as the session meets it: the mode it is
// told, the card's network row, and the refused host that the same command's
// next run puts to the person with a grant beside it.
// See docs/capabilities/containment.md#auto-modes-commands-reach-only-the-hosts-you-allowed.

import (
	"slices"
	"strings"

	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/sandbox"
	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/rfizzle/shhh/internal/ui/keys"
	"github.com/rfizzle/shhh/internal/web"
)

// netRefusal is the hosts one command line was refused, as a card may draw
// them (sandbox.ShownHost): the ones the person can be offered one by one,
// and the ones that are never offered, each with why — a host the public
// lists warn about (docs/capabilities/approvals-and-safety.md#a-host-is-granted-once),
// a local address, a name that cannot be drawn as itself, or one the person
// already ran this line without granting.
type netRefusal struct {
	command  string
	hosts    []string
	withheld []string
	why      string
}

// netDeclinedWhy is a host the person saw refused on a card and ran the line
// without granting: it is not asked about again this session.
const netDeclinedWhy = "you ran this line without granting it; sandbox.allow_hosts is where to add it"

// syncAutoNet tells the command network the mode the next command is
// answered under. It is called from the Update tail, which sees every
// transition, and the wrap reads it when the command starts: a command
// already running keeps the network it started with.
func (m Model) syncAutoNet() {
	m.containment.Net.SetAuto(m.turnMode() == permission.ModeAuto)
}

// autoNetHeld reports auto mode's network holding the session's commands now.
func (m Model) autoNetHeld() bool {
	return m.containment.Net.Auto()
}

// noteNetRefusal keeps what the last assistant command was refused, or
// forgets it when it was refused nothing.
func (m *Model) noteNetRefusal(command string, hosts []string) {
	if len(hosts) == 0 {
		m.policy.netRefused = nil
		return
	}
	r := &netRefusal{command: command}
	for _, h := range hosts {
		shown, ok := sandbox.ShownHost(h)
		why := ""
		switch {
		case !ok:
			why = "it cannot be shown as itself, so no grant is offered"
		case !sandbox.Grantable(h):
			why = "a local address is not grantable from the card; sandbox.allow_hosts is where to list one"
		case slices.Contains(m.policy.netDeclined, shown):
			why = netDeclinedWhy
		case web.ReadHost(h).Warns():
			why = "the public host lists warn about it, so no grant is offered; sandbox.allow_hosts is where to vouch for it"
		}
		if why == "" {
			r.hosts = append(r.hosts, shown)
		} else {
			r.withheld, r.why = append(r.withheld, shown), why
		}
	}
	m.policy.netRefused = r
}

// netRefusedFor is the refusal a card for this command line carries, while
// auto mode's network still holds it, and only on the session's own card —
// a child's runs in its own workspace and grants nothing; nil otherwise.
func (m Model) netRefusedFor(command, workspace string) *netRefusal {
	r := m.policy.netRefused
	if r == nil || r.command != command || workspace != m.wiring.Workspace || !m.autoNetHeld() {
		return nil
	}
	return r
}

// netDeclinedResult follows the refusal sentence on a run the person allowed
// on the card without granting the host it named, and outranks it: the
// person has answered, so the model is not to come back for the host.
const netDeclinedResult = "The person saw that host refused on the card and chose not to grant it: do not run this command again for it, and do not try to reach it another way."

// netFits reports a host the grant list can draw whole at this width, beside
// its label and the length it lasts; a longer one is not offered.
func (m Model) netFits(host string) bool {
	return len(host) <= max(m.width-len(endsWithSession)-16, 12)
}

// netNoteDecline remembers, when the person answered the card for a refused
// line without granting it, that they saw those hosts and said no.
func (m *Model) netNoteDecline(command string) bool {
	r := m.netRefusedFor(command, m.wiring.Workspace)
	if r == nil || len(r.hosts) == 0 {
		return false
	}
	m.policy.netDeclined = append(m.policy.netDeclined, r.hosts...)
	return true
}

// autoNetworkField is the card's network row while auto mode's network holds
// the command: the allowlist, named, and that anything else is refused by
// name. ok is false where it does not hold.
func (m Model) autoNetworkField() (components.CardField, bool) {
	if !m.autoNetHeld() {
		return components.CardField{}, false
	}
	hosts := sandbox.AutoHosts(sandbox.Policy{AllowHosts: m.containment.Hosts, Net: m.containment.Net})
	f := components.CardField{Label: "network", Tone: components.ToneNeutral}
	if len(hosts) == 0 {
		f.Value, f.Detail = "allowlist · none", "auto mode: every host is refused and named until you grant one"
		return f, true
	}
	f.Value = "allowlist · " + sandbox.HostCount(len(hosts))
	f.Detail = "auto mode: only " + strings.Join(hosts, ", ") + "; any other host is refused and named"
	return f, true
}

// refusedField is the row a card for a line that was refused a host carries:
// which host, and what the reader can do about it here.
func (m Model) refusedField(command, workspace string) (components.CardField, bool) {
	r := m.netRefusedFor(command, workspace)
	if r == nil {
		return components.CardField{}, false
	}
	f := components.CardField{Label: "refused", Tone: components.ToneRisk}
	if offered := m.netOffered(r); len(offered) > 0 {
		// The key rides the value, not the gloss: the gloss is the first
		// thing a narrow card drops, and the grant is the one way past. The
		// value wraps and is never clipped, so every host is read whole.
		grants := " grants it"
		if len(offered) > 1 {
			grants = " grants each"
		}
		f.Value = strings.Join(offered, ", ") + " · " + keys.Bracket(keys.Decision.Always) + grants
		f.Detail = "its last run was refused; each host is granted on its own, and " + keys.Bracket(keys.Decision.Allow) + " runs it still refused"
		return f, true
	}
	// The value says there is no grant, since the gloss saying why is the
	// first thing a narrow card drops.
	f.Value = strings.Join(append(slices.Clone(r.hosts), r.withheld...), ", ") + " · no grant here"
	f.Detail = r.why
	if f.Detail == "" {
		f.Detail = "too long to show whole here, so no grant is offered; sandbox.allow_hosts is where to add it"
	}
	return f, true
}

// netOffered are the refused hosts the grant list offers at this width.
func (m Model) netOffered(r *netRefusal) []string {
	var out []string
	for _, h := range r.hosts {
		if m.netFits(h) {
			out = append(out, h)
		}
	}
	return out
}

// netAsk reports a command whose last run was refused a host the person can
// grant: it is put to them in auto mode rather than run again unasked into
// the same refusal.
func (m Model) netAsk(req *approvalRequest) bool {
	if req == nil || req.kind != approvalExec {
		return false
	}
	r := m.netRefusedFor(req.command, m.wiring.Workspace)
	return r != nil && len(r.hosts) > 0
}

// netHint puts the network grant on a command card's always-allow key. A
// flagged card offers no grant of any kind, this one included.
func (m Model) netHint(req *approvalRequest, card *components.ApprovalCard) {
	if len(card.Warnings) > 0 || !m.netAsk(req) || len(m.netOffered(m.policy.netRefused)) == 0 {
		return
	}
	card.AllowAlways = true
	card.AlwaysHint = "grant a refused host the network for this session"
}

// netGrantOffers are the always-allow list's network rows: one per refused
// host, each its own grant, with the host as the row's label so it is drawn
// whole and never clipped.
func (m Model) netGrantOffers(req *approvalRequest) ([]grantOffer, []components.SelectOption) {
	if !m.netAsk(req) {
		return nil, nil
	}
	var offers []grantOffer
	var options []components.SelectOption
	for _, h := range m.netOffered(m.policy.netRefused) {
		offers = append(offers, grantOffer{length: forThisSession, netHost: h})
		options = append(options, components.SelectOption{Label: h, Desc: "network", Meta: endsWithSession})
	}
	return offers, options
}

// grantNet records one network row: the host joins the session's host
// grants, the one list a fetch grant is also kept in, so it is listed,
// revoked and inherited the way that one is.
func (m *Model) grantNet(host string) string {
	m.grantHost(host, grantOffer{length: forThisSession})
	// Replaced, not written through: the model is a value and the last frame
	// was drawn from the copy that holds this pointer.
	if r := m.policy.netRefused; r != nil {
		c := *r
		c.hosts = slices.DeleteFunc(slices.Clone(r.hosts), func(h string) bool { return h == host })
		m.policy.netRefused = &c
	}
	return host + " may be reached for this session by auto mode's commands and by fetches, without asking. /permissions revoke takes it back."
}
