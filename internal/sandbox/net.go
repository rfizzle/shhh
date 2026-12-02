package sandbox

import (
	"strings"

	"github.com/rfizzle/shhh/internal/sandbox/hostnet"
)

// AutoListed reports whether auto mode's default can hold this policy's
// network on this host: a mechanism that holds a list, the workspace
// profile, and a session network the person did not set a profile over.
func AutoListed(avail Availability, p Policy) bool {
	return p.Net != nil && avail.OK && HoldsHosts(avail.Mechanism) &&
		(p.Profile == "" || p.Profile == ProfileWorkspace)
}

// AutoNetworkWords is NetworkWords for a command auto mode lets through:
// the host allowlist where the default holds, and otherwise the same answer
// every other mode gets.
// See docs/capabilities/containment.md#auto-modes-commands-reach-only-the-hosts-you-allowed.
func AutoNetworkWords(avail Availability, p Policy) string {
	if !AutoListed(avail, p) {
		return NetworkWords(avail, p)
	}
	configured, _ := ParseHosts(p.AllowHosts)
	hosts := hostnet.Hosts(configured, p.Net)
	if len(hosts) == 0 {
		return "host allowlist — no hosts yet; a refused host is named and can be granted for the session"
	}
	return "host allowlist — " + HostCount(len(hosts)) + " — " + strings.Join(hosts, ", ")
}
