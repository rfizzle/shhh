package sandbox

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/rfizzle/shhh/internal/tools"
)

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
// See docs/capabilities/containment.md#auto-modes-commands-reach-only-the-hosts-you-allowed.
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

// NewNet is a session's network, the default off until SetAuto turns it on.
func NewNet() *Net { return &Net{refused: map[string][]string{}} }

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
		if h = normalHost(h); h != "" && !slices.Contains(out, h) {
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

func (n *Net) granted(host string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Contains(n.grants, normalHost(host))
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

// note files a refused host under the command that asked for it.
func (n *Net) note(token, host string) {
	if n == nil || token == "" {
		return
	}
	host = normalHost(host)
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

// AutoListed reports whether auto mode's default can hold this policy's
// network on this host: a mechanism that holds a list, the workspace
// profile, and a session network the person did not set a profile over.
func AutoListed(avail Availability, p Policy) bool {
	return p.Net != nil && avail.OK && HoldsHosts(avail.Mechanism) &&
		(p.Profile == "" || p.Profile == ProfileWorkspace)
}

// AutoHosts are the hosts an auto-mode command may reach now: the
// configured list, then the session's grants.
func AutoHosts(p Policy) []string {
	hosts, _ := ParseHosts(p.AllowHosts)
	for _, h := range p.Net.Grants() {
		if !slices.Contains(hosts, h) {
			hosts = append(hosts, h)
		}
	}
	return hosts
}

// AutoNetworkWords is NetworkWords for a command auto mode lets through:
// the host allowlist where the default holds, and otherwise the same answer
// every other mode gets.
// See docs/capabilities/containment.md#auto-modes-commands-reach-only-the-hosts-you-allowed.
func AutoNetworkWords(avail Availability, p Policy) string {
	if !AutoListed(avail, p) {
		return NetworkWords(avail, p)
	}
	hosts := AutoHosts(p)
	if len(hosts) == 0 {
		return "host allowlist — no hosts yet; a refused host is named and can be granted for the session"
	}
	return "host allowlist — " + HostCount(len(hosts)) + " — " + strings.Join(hosts, ", ")
}

// proxyToken reads the command token from a request's Proxy-Authorization:
// Basic, with the token as the user and no password. Anything else is no
// token, and the refusal is then said to the command alone.
func proxyToken(req *http.Request) string {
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

// RefusalSentence is what a command's result carries when the proxy refused
// it a host: which host, what the refusal is, and the one way past it. The
// model reads it, and so does the person on the command's row.
//
// canGrant is a session with a person at a card. Everywhere else — a child,
// a scripted or served run — nobody can grant anything, and the sentence
// says to report the host instead.
// See docs/capabilities/containment.md#auto-modes-commands-reach-only-the-hosts-you-allowed.
func RefusalSentence(hosts []string, canGrant bool) string {
	if len(hosts) == 0 {
		return ""
	}
	which := strings.Join(hosts, ", ")
	if canGrant {
		return "shhh: the network refused " + which + ": in auto mode a command reaches only the hosts the person allowed. " +
			"Run the same command once more and the person is asked whether to grant it for this session; " +
			"do not try to reach it another way."
	}
	return "shhh: the network refused " + which + ": in auto mode a command reaches only the hosts the person configured, and nobody here can grant another. " +
		"Say which host you needed in your answer; do not try to reach it another way."
}
