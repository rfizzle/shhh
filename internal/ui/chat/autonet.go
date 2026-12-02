package chat

// Auto mode's command network, as the session meets it: the mode it is
// told, the card's network row, and the refused host that the same command's
// next run puts to the person with a grant beside it.
// See docs/capabilities/containment.md#auto-modes-commands-reach-only-the-hosts-you-allowed.

import (
	"slices"
	"strings"

	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/sandbox/hostnet"
	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/rfizzle/shhh/internal/ui/keys"
	"github.com/rfizzle/shhh/internal/web"
)

// netRefusal is what one command line was refused (hostnet.Sort).
type netRefusal struct {
	command string
	hostnet.Refusal
}

// syncAutoNet tells the command network the mode the next command is
// answered under, from the Update tail, which sees every transition; a
// command already running keeps the network it started with.
func (m Model) syncAutoNet() {
	m.containment.Net.SetAuto(m.turnMode() == permission.ModeAuto)
}

// noteNetRefusal keeps what the last assistant command was refused, or
// forgets it when it was refused nothing.
func (m *Model) noteNetRefusal(command string, hosts []string) {
	m.policy.netRefused = nil
	if len(hosts) > 0 {
		r := hostnet.Sort(hosts, m.policy.netDeclined, func(h string) bool { return web.ReadHost(h).Warns() })
		m.policy.netRefused = &netRefusal{command, r}
	}
}

// netRefusedFor is the refusal a card for this line carries while auto
// mode's network holds it, on the session's own card only — a child's runs
// in its own workspace and grants nothing; nil otherwise.
func (m Model) netRefusedFor(command, workspace string) *netRefusal {
	r := m.policy.netRefused
	if r == nil || r.command != command || workspace != m.wiring.Workspace || !m.containment.Net.Auto() {
		return nil
	}
	return r
}

// netNoteDecline remembers, when the person answered the card for a refused
// line without granting, that they saw those hosts and said no.
func (m *Model) netNoteDecline(command string) bool {
	r := m.netRefusedFor(command, m.wiring.Workspace)
	if r == nil || len(r.Hosts) == 0 {
		return false
	}
	m.policy.netDeclined = append(m.policy.netDeclined, r.Hosts...)
	return true
}

// autoNetworkField is the card's network row while auto mode holds the
// command; ok is false where it does not.
func (m Model) autoNetworkField() (components.CardField, bool) {
	if !m.containment.Net.Auto() {
		return components.CardField{}, false
	}
	f := components.CardField{Label: "network", Tone: components.ToneNeutral}
	f.Value, f.Detail = hostnet.AllowlistWords(hostnet.Hosts(m.containment.Hosts, m.containment.Net))
	return f, true
}

// refusedField is the row a card for a refused line carries: which host,
// and what the reader can do about it here. The key and the absence of a
// grant ride the value, since the gloss is what a narrow card drops first.
func (m Model) refusedField(command, workspace string) (components.CardField, bool) {
	r := m.netRefusedFor(command, workspace)
	if r == nil {
		return components.CardField{}, false
	}
	f := components.CardField{Label: "refused", Tone: components.ToneRisk}
	if offered := m.netOffered(); len(offered) > 0 {
		grants := " grants it"
		if len(offered) > 1 {
			grants = " grants each"
		}
		f.Value = strings.Join(offered, ", ") + " · " + keys.Bracket(keys.Decision.Always) + grants
		f.Detail = "its last run was refused; each host is granted on its own, and " + keys.Bracket(keys.Decision.Allow) + " runs it still refused"
		return f, true
	}
	f.Value = strings.Join(append(slices.Clone(r.Hosts), r.Withheld...), ", ") + " · no grant here"
	f.Detail = r.Why
	if f.Detail == "" {
		f.Detail = "too long to show whole here, so no grant is offered; sandbox.allow_hosts is where to add it"
	}
	return f, true
}

// netOffered are the refused hosts the grant list can draw whole beside a
// row's label and the length it lasts.
func (m Model) netOffered() []string {
	if m.policy.netRefused == nil {
		return nil
	}
	return hostnet.Fitting(m.policy.netRefused.Hosts, m.width-len(endsWithSession)-16)
}

// netAsk reports a command whose last run was refused a host the person can
// grant: it is put to them in auto mode rather than run into the same wall.
func (m Model) netAsk(req *approvalRequest) bool {
	if req == nil || req.kind != approvalExec {
		return false
	}
	r := m.netRefusedFor(req.command, m.wiring.Workspace)
	return r != nil && len(r.Hosts) > 0
}

// netHint puts the network grant on a command card's always-allow key. A
// flagged card offers no grant of any kind, this one included.
func (m Model) netHint(req *approvalRequest, card *components.ApprovalCard) {
	if len(card.Warnings) == 0 && m.netAsk(req) && len(m.netOffered()) > 0 {
		card.AllowAlways, card.AlwaysHint = true, "grant a refused host the network for this session"
	}
}

// netGrantOffers are the always-allow list's network rows: one per refused
// host, each its own grant, the host as the row's label so it is drawn whole.
func (m Model) netGrantOffers(req *approvalRequest) (offers []grantOffer, options []components.SelectOption) {
	if !m.netAsk(req) {
		return nil, nil
	}
	for _, h := range m.netOffered() {
		offers = append(offers, grantOffer{length: forThisSession, netHost: h})
		options = append(options, components.SelectOption{Label: h, Desc: "network", Meta: endsWithSession})
	}
	return offers, options
}

// grantNet records one network row as a session host grant, the list a
// fetch grant is kept in, so it is listed, revoked and inherited like one.
func (m *Model) grantNet(host string) string {
	m.grantHost(host, grantOffer{length: forThisSession})
	// Replaced, not written through: the last frame was drawn from the copy
	// that holds this pointer.
	if r := m.policy.netRefused; r != nil {
		c := *r
		c.Hosts = slices.DeleteFunc(slices.Clone(r.Hosts), func(h string) bool { return h == host })
		m.policy.netRefused = &c
	}
	return host + " may be reached for this session by auto mode's commands and by fetches, without asking. /permissions revoke takes it back."
}
