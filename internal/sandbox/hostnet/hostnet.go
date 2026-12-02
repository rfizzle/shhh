// Package hostnet is the host side of a contained command's network: how a
// host is spelled and judged, and auto mode's session network — whether the
// default is in force, the hosts the person granted, and which hosts the
// proxy refused each command. The sandbox's proxy reads it; nothing here
// knows how a command is contained.
// See docs/capabilities/containment.md#auto-modes-commands-reach-only-the-hosts-you-allowed.
package hostnet

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/net/idna"

	"github.com/rfizzle/shhh/internal/tools"
)

// Normal is the one spelling a host is compared in, for a list and for the
// address a proxy request names alike: lower case, no brackets around an
// IPv6 literal, no trailing dot.
func Normal(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	h = strings.TrimSuffix(strings.TrimPrefix(h, "["), "]")
	return strings.TrimSuffix(h, ".")
}

// Valid reports a host name or an IP address, in Normal's spelling.
func Valid(h string) bool {
	if net.ParseIP(h) != nil {
		return true
	}
	for label := range strings.SplitSeq(h, ".") {
		if label == "" || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, r := range label {
			letter, digit := r >= 'a' && r <= 'z', r >= '0' && r <= '9'
			if !letter && !digit && r != '-' && r != '_' {
				return false
			}
		}
	}
	return true
}

// Local names why an address is this machine or its local network —
// loopback, the unspecified address (which reaches loopback when dialled),
// link-local (where a cloud host's metadata service answers), or private
// space (RFC 1918 and IPv6 unique-local) — and is empty for any other.
func Local(ip net.IP) string {
	switch {
	case ip.IsLoopback():
		return "loopback"
	case ip.IsUnspecified():
		return "the unspecified address"
	case ip.IsLinkLocalUnicast():
		return "link-local"
	case ip.IsPrivate():
		return "private"
	}
	return ""
}

// Net is one session's command network under auto mode's default: whether
// the default is in force now, and the hosts the person has said this
// session may reach. A command the classifier let through runs behind the
// host-list proxy rather than on the open network, because nobody read it
// before it ran; in the other modes the person read each command and the
// profile's own answer stands.
//
// The proxy a command is wrapped with reads the grants at each request, so
// a host granted while a command is running is reachable to that command
// from its next connection. Which proxy a command gets is decided when it is
// wrapped: a command already running keeps the network it started with when
// the mode moves, and the next one gets the new mode's.
//
// It also remembers, per command, the hosts the proxy refused, so the
// command's result can name them: the tool that met the refusal reports it
// in its own words, and few of them print the host.
type Net struct {
	mu   sync.Mutex
	auto bool
	// holds counts the unattended runs in this process that are in auto
	// mode throughout (Hold): a served process carries several, and one
	// ending must not give the others' commands the open network.
	holds   int
	grants  []string
	refused map[string][]string
	order   []string
}

// New is a session's network, the default off until SetAuto turns it on.
func New() *Net { return &Net{refused: map[string][]string{}} }

// SetAuto says whether the session's commands are now answered in auto mode.
func (n *Net) SetAuto(on bool) {
	if n == nil {
		return
	}
	n.mu.Lock()
	n.auto = on
	n.mu.Unlock()
}

// Hold puts the default in force for a run that is in auto mode for its
// whole length, until the release it returns is called; the default stays
// while any hold is open, whatever SetAuto says.
func (n *Net) Hold() (release func()) {
	if n == nil {
		return func() {}
	}
	n.mu.Lock()
	n.holds++
	n.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			n.mu.Lock()
			n.holds--
			n.mu.Unlock()
		})
	}
}

// Auto reports whether the default is in force for the next command.
func (n *Net) Auto() bool {
	if n == nil {
		return false
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.auto || n.holds > 0
}

// SetGrants replaces the hosts the person has said this session may reach.
// Only the person's own path calls it; nothing a command or the model does
// adds to it.
func (n *Net) SetGrants(hosts []string) {
	if n == nil {
		return
	}
	out := make([]string, 0, len(hosts))
	for _, h := range hosts {
		if h = Normal(h); h != "" && !slices.Contains(out, h) {
			out = append(out, h)
		}
	}
	n.mu.Lock()
	n.grants = out
	n.mu.Unlock()
}

// Grants are the hosts granted now, in the order they were.
func (n *Net) Grants() []string {
	if n == nil {
		return nil
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.grants)
}

// Granted reports a host the session granted. An address literal on this
// machine's side of containment is never one, whatever the list says: the
// proxy dials an address as written, and a card's one key must not open the
// host's own services or a cloud metadata endpoint.
func (n *Net) Granted(host string) bool {
	if n == nil || !Grantable(host) {
		return false
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Contains(n.grants, Normal(host))
}

// Hosts are the hosts an auto-mode command may reach now: the configured
// list, then the session's grants.
func Hosts(configured []string, n *Net) []string {
	hosts := slices.Clone(configured)
	for _, h := range n.Grants() {
		if !slices.Contains(hosts, h) {
			hosts = append(hosts, h)
		}
	}
	return hosts
}

// Grantable reports whether a refused host may be offered for a grant: any
// name, and any address literal that is not loopback, private, link-local,
// unique-local, multicast or unspecified (v4, v6 and v4-mapped v6 alike).
// Such an address stays reachable only by writing it in sandbox.allow_hosts,
// which is how it was reachable before auto mode held anything.
func Grantable(host string) bool {
	ip := net.ParseIP(Normal(host))
	return ip == nil || (Local(ip) == "" && !ip.IsMulticast())
}

// maxRefusalRecords bounds the commands whose refusals are remembered: a
// token whose result is never read — a command that was cancelled before it
// was — must not hold memory for the life of the session.
const maxRefusalRecords = 64

// Begin is the token one command's refusals are filed under. It rides the
// proxy variables as the proxy URL's user, which every common client sends
// back as Proxy-Authorization, so a refusal is the command's that asked and
// never a neighbour's that happened to run at the same time.
func (n *Net) Begin() string {
	if n == nil {
		return ""
	}
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Note files a refused host under the command that sent req, read from its
// Proxy-Authorization; a request with no token is nobody's.
func (n *Net) Note(req *http.Request, host string) {
	n.note(Token(req), host)
}

func (n *Net) note(token, host string) {
	if n == nil || token == "" {
		return
	}
	host = Normal(host)
	n.mu.Lock()
	defer n.mu.Unlock()
	hosts, ok := n.refused[token]
	if !ok {
		n.order = append(n.order, token)
		if len(n.order) > maxRefusalRecords {
			delete(n.refused, n.order[0])
			n.order = n.order[1:]
		}
	}
	if !slices.Contains(hosts, host) {
		n.refused[token] = append(hosts, host)
	}
}

// Refused hands back, once, the hosts the proxy refused the command that
// carried token.
func (n *Net) Refused(token string) []string {
	if n == nil || token == "" {
		return nil
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	hosts := n.refused[token]
	delete(n.refused, token)
	n.order = slices.DeleteFunc(n.order, func(t string) bool { return t == token })
	return hosts
}

// Token reads the command token from a request's Proxy-Authorization: Basic,
// with the token as the user and no password. Anything else is no token, and
// the refusal is then said to the command alone.
func Token(req *http.Request) string {
	auth := req.Header.Get("Proxy-Authorization")
	scheme, value, ok := strings.Cut(auth, " ")
	if !ok || !strings.EqualFold(scheme, "Basic") {
		return ""
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(value))
	if err != nil {
		return ""
	}
	user, _, _ := strings.Cut(string(raw), ":")
	return user
}

// TokenOf is the refusal token a wrapped argv carries in its proxy variable,
// or "" where it carries none: for a caller that holds only the argv it
// spawned, as the quality gate does.
func TokenOf(argv []string) string {
	for i, a := range argv {
		v, ok := strings.CutPrefix(a, "HTTPS_PROXY=")
		if !ok && a == "HTTPS_PROXY" && i > 0 && argv[i-1] == "--setenv" && i+1 < len(argv) {
			v, ok = argv[i+1], true
		}
		if !ok {
			continue
		}
		if user, _, found := strings.Cut(strings.TrimPrefix(v, "http://"), "@"); found {
			return user
		}
	}
	return ""
}

// ShownHost is a refused host as a card may draw it: its ASCII form, an IDN
// in punycode so a look-alike shows what it is, and ok false for anything
// that is not then a plain host name or address — a control character, a
// bidirectional override, a name punycode refuses. A host that is not ok is
// drawn quoted and never offered a grant: the grant would be of a host the
// person could not read.
func ShownHost(host string) (shown string, ok bool) {
	if ip := net.ParseIP(Normal(host)); ip != nil {
		return ip.String(), true
	}
	ascii, err := idna.Lookup.ToASCII(Normal(host))
	if err != nil || ascii == "" || !Valid(ascii) {
		return strconv.QuoteToASCII(host), false
	}
	// A name that arrived in Unicode is shown as its punycode and not
	// offered: the proxy compares the name as it was sent, so a grant of the
	// form the card can show would not be the host that was refused.
	return ascii, ascii == Normal(host)
}

// WithRefusals puts the refusal on a command's result: the sentence under
// its output, where the model and the command's row both read it, and the
// hosts beside it for a surface to offer the grant for.
func WithRefusals(r tools.ExecResult, hosts []string, canGrant bool) tools.ExecResult {
	if len(hosts) == 0 {
		return r
	}
	sentence := RefusalSentence(hosts, canGrant)
	if r.Output != "" && !strings.HasSuffix(r.Output, "\n") {
		r.Output += "\n"
	}
	r.Output += sentence
	r.RefusedHosts = hosts
	return r
}

// Refusal is the hosts one command was refused, as a card may draw them
// (ShownHost): Hosts the person can be offered one by one, and Withheld,
// never offered, with Why the last of them was withheld.
type Refusal struct {
	Hosts, Withheld []string
	Why             string
}

// DeclinedWhy is why a host the person saw refused, and ran the line without
// granting, is withheld for the rest of the session.
const DeclinedWhy = "you ran this line without granting it; sandbox.allow_hosts is where to add it"

// DeclinedSentence follows the refusal sentence on a run the person allowed
// on the card without granting the host it named, and outranks it: the
// person has answered, so the model is not to come back for the host.
const DeclinedSentence = "The person saw that host refused on the card and chose not to grant it: do not run this command again for it, and do not try to reach it another way."

// Sort reads refused hosts into a Refusal: a host that cannot be shown as
// itself, a local address, one in declined, or one warns reports the
// public host lists warn about is withheld, and the rest are offered.
// See docs/capabilities/approvals-and-safety.md#a-host-is-granted-once.
func Sort(hosts, declined []string, warns func(string) bool) Refusal {
	var r Refusal
	for _, h := range hosts {
		shown, ok := ShownHost(h)
		why := ""
		switch {
		case !ok:
			why = "it cannot be shown as itself, so no grant is offered"
		case !Grantable(h):
			why = "a local address is not grantable from the card; sandbox.allow_hosts is where to list one"
		case slices.Contains(declined, shown):
			why = DeclinedWhy
		case warns(h):
			why = "the public host lists warn about it, so no grant is offered; sandbox.allow_hosts is where to vouch for it"
		}
		if why == "" {
			r.Hosts = append(r.Hosts, shown)
		} else {
			r.Withheld, r.Why = append(r.Withheld, shown), why
		}
	}
	return r
}

// Fitting are the hosts that can be drawn whole in room columns; a longer
// one is not offered, since a grant of a host the reader could not read
// whole is not an offer.
func Fitting(hosts []string, room int) []string {
	var out []string
	for _, h := range hosts {
		if len(h) <= max(room, 12) {
			out = append(out, h)
		}
	}
	return out
}

// AllowlistWords is the card's network value and gloss while auto mode
// holds the command: the hosts it may reach, and that any other is refused
// and named.
func AllowlistWords(hosts []string) (value, detail string) {
	if len(hosts) == 0 {
		return "allowlist · none", "auto mode: every host is refused and named until you grant one"
	}
	value = "allowlist · " + strconv.Itoa(len(hosts)) + " hosts"
	if len(hosts) == 1 {
		value = "allowlist · 1 host"
	}
	return value, "auto mode: only " + strings.Join(hosts, ", ") + "; any other host is refused and named"
}

// RefusalSentence is what a command's result carries when the proxy refused
// it a host: which host, what the refusal is, and the one way past it. The
// model reads it, and so does the person on the command's row.
//
// canGrant is a session with a person at a card. Everywhere else — a child,
// a scripted or served run — nobody can grant anything, and the sentence
// says to report the host instead.
func RefusalSentence(hosts []string, canGrant bool) string {
	if len(hosts) == 0 {
		return ""
	}
	which := strings.Join(hosts, ", ")
	if canGrant && !slices.ContainsFunc(hosts, Grantable) {
		return "shhh: the network refused " + which + ": in auto mode a command reaches only the hosts the person allowed, and an address on this machine's side cannot be granted from the card. " +
			"Say which address you needed; do not try to reach it another way."
	}
	if canGrant {
		return "shhh: the network refused " + which + ": in auto mode a command reaches only the hosts the person allowed. " +
			"Run the same command once more and the person is asked whether to grant it for this session; " +
			"do not try to reach it another way."
	}
	return "shhh: the network refused " + which + ": in auto mode a command reaches only the hosts the person configured, and nobody here can grant another. " +
		"Say which host you needed in your answer; do not try to reach it another way."
}
