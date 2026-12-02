package chat

// Auto mode's command network, as the session meets it: the mode it is
// told, the card's network row, and the refused host that the same command's
// next run puts to the person with a grant beside it.
// See docs/capabilities/containment.md#auto-modes-commands-reach-only-the-hosts-you-allowed.

import (
	"strings"

	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/sandbox"
	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/rfizzle/shhh/internal/ui/keys"
	"github.com/rfizzle/shhh/internal/web"
)

// netRefusal is the hosts one command line was refused: the ones the person
// can be offered, and the ones the public host lists warn about, which are
// never offered a grant (docs/capabilities/approvals-and-safety.md#a-host-is-granted-once).
type netRefusal struct {
	command string
	hosts   []string
	warned  []string
}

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
		if web.ReadHost(h).Warns() {
			r.warned = append(r.warned, h)
		} else {
			r.hosts = append(r.hosts, h)
		}
	}
	m.policy.netRefused = r
}

// netRefusedFor is the refusal a card for this command line carries, while
// auto mode's network still holds it; nil otherwise.
func (m Model) netRefusedFor(command string) *netRefusal {
	r := m.policy.netRefused
	if r == nil || r.command != command || !m.autoNetHeld() {
		return nil
	}
	return r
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
func (m Model) refusedField(command string) (components.CardField, bool) {
	r := m.netRefusedFor(command)
	if r == nil {
		return components.CardField{}, false
	}
	f := components.CardField{Label: "refused", Tone: components.ToneRisk}
	switch {
	case len(r.hosts) > 0:
		// The key rides the value, not the gloss: the gloss is the first
		// thing a narrow card drops, and the grant is the one way past.
		f.Value = strings.Join(r.hosts, ", ") + " · " + keys.Bracket(keys.Decision.Always) + " grants it"
		f.Detail = "its last run was refused this host; the grant lasts the session, and " + keys.Bracket(keys.Decision.Allow) + " runs it still refused"
	default:
		f.Value = strings.Join(r.warned, ", ")
		f.Detail = "the public host lists warn about it, so no grant is offered; sandbox.allow_hosts is where to vouch for it"
	}
	return f, true
}

// netAsk reports a command whose last run was refused a host the person can
// grant: it is put to them in auto mode rather than run again unasked into
// the same refusal.
func (m Model) netAsk(req *approvalRequest) bool {
	if req == nil || req.kind != approvalExec {
		return false
	}
	r := m.netRefusedFor(req.command)
	return r != nil && len(r.hosts) > 0
}

// netHint puts the network grant on a command card's always-allow key: a host
// its last run was refused is what [a] leads with. A flagged card offers no
// grant of any kind, this one included.
func (m Model) netHint(req *approvalRequest, card *components.ApprovalCard) {
	if len(card.Warnings) > 0 || !m.netAsk(req) {
		return
	}
	card.AllowAlways = true
	card.AlwaysHint = "grant " + strings.Join(m.policy.netRefused.hosts, ", ") + " the network for this session"
}

// netGrantOffer is the always-allow list's network row for a card that
// carries a grantable refusal, and false where there is none.
func (m Model) netGrantOffer(req *approvalRequest) (grantOffer, components.SelectOption, bool) {
	if !m.netAsk(req) {
		return grantOffer{}, components.SelectOption{}, false
	}
	hosts := m.policy.netRefused.hosts
	return grantOffer{length: forThisSession, netHosts: hosts},
		components.SelectOption{Label: "network", Desc: strings.Join(hosts, ", "), Meta: endsWithSession}, true
}

// grantNet records the network row: each host joins the session's host
// grants, the one list a fetch grant is also kept in, so it is listed,
// revoked and inherited the way that one is.
func (m *Model) grantNet(hosts []string) string {
	for _, h := range hosts {
		m.grantHost(h, grantOffer{length: forThisSession})
	}
	m.policy.netRefused = nil
	return strings.Join(hosts, ", ") + " may be reached for this session by auto mode's commands and by fetches, without asking. /permissions revoke takes it back."
}
