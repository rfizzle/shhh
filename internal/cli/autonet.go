package cli

import (
	"strings"

	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/quality"
	"github.com/rfizzle/shhh/internal/runner"
	"github.com/rfizzle/shhh/internal/sandbox"
	"github.com/rfizzle/shhh/internal/sandbox/hostnet"
	"github.com/rfizzle/shhh/internal/tools"
	"github.com/rfizzle/shhh/internal/ui/chat"
)

// commandNet is this process's auto-mode command network. One process runs
// one session, and a child's commands read the same answer its parent's do.
// See docs/capabilities/containment.md#auto-modes-commands-reach-only-the-hosts-you-allowed.
var commandNet = hostnet.New()

// withAutoNet is the policy an assistant's command runs under: the
// session's, with auto mode's network beside it, unless the person set
// sandbox.profile, which wins either way. A hook and an install the person
// approved are theirs and never take this.
func withAutoNet(cfg config.Config, p sandbox.Policy) sandbox.Policy {
	if strings.TrimSpace(cfg.Sandbox.Profile) == "" {
		p.Net = commandNet
	}
	return p
}

// gateNet is p for one gate check or generator over n, with a token of its
// own: the gate's lines are trust-covered, but what they run is code the
// model may have written.
func gateNet(cfg config.Config, n *hostnet.Net, p sandbox.Policy) sandbox.Policy {
	if p = withAutoNet(cfg, p); p.Net != nil {
		p.Net, p.NetToken = n, n.Begin()
	}
	return p
}

// holdGate contains r's checks and generators under policy, held to n, and
// names under a check's output the hosts n refused it, in the unattended
// wording: nobody is at a card for a check. A check runs in policy's
// workspace, so a runner over a lane's copy takes a policy stood in the copy.
func holdGate(r *quality.Runner, cfg config.Config, n *hostnet.Net, avail sandbox.Availability, policy sandbox.Policy) {
	r.Mechanism = avail.Mechanism
	r.Wrap = func(argv []string, allowWrite bool) ([]string, error) {
		p := gateNet(cfg, n, policy)
		p.ReadOnlyWorkspace = !allowWrite
		return sandbox.WrapArgv(avail, p, argv)
	}
	r.Refusals = func(argv []string) (string, []string) {
		hosts := n.Refused(hostnet.TokenOf(argv))
		return hostnet.RefusalSentence(hosts, false), hosts
	}
	// A generator writes in the tree it was pointed at, so the policy is
	// stood in that tree.
	r.WrapIn = func(dir string, argv []string) ([]string, error) {
		p := gateNet(cfg, n, policy)
		p.Workspace, p.ReadOnlyWorkspace = dir, false
		return sandbox.WrapArgv(avail, p, argv)
	}
}

// autoNetSaid is what the command environment block is told: "always" for a
// run in auto mode throughout, "auto" for a session whose mode can move, and
// empty where the default does not hold the network here.
func autoNetSaid(c chat.Containment, always bool) string {
	switch {
	case c.Net == nil:
		return ""
	case always:
		return "always"
	}
	return "auto"
}

// autoNetSentence is the prompt's clause for auto mode's network. It lists
// no hosts, since grants move and the prompt is said once.
func autoNetSentence(always bool) string {
	lead := ", and the network is open except in auto mode, where it reaches only the hosts the person allowed"
	if always {
		lead = ", and the network reaches only the hosts the person configured"
	}
	return lead + ": HTTP_PROXY and HTTPS_PROXY point at a proxy that refuses every other host with a 403, and the command's result names the host it refused. " +
		"That refusal is the person's allowlist and not a broken network, so do not debug it or reach the host another way; the result says what to do next."
}

// runAutoNet wraps and runs one assistant command under p, puts what the
// proxy refused it on its result. canGrant is a session with a person at a
// card.
func runAutoNet(cfg config.Config, avail sandbox.Availability, p sandbox.Policy, dir, command string, canGrant bool, run func(argv []string) tools.ExecResult) tools.ExecResult {
	p = withAutoNet(cfg, p)
	p.NetToken = p.Net.Begin()
	argv, err := sandbox.Wrap(avail, p, command)
	if err != nil {
		p.Net.Refused(p.NetToken)
		return runner.WrapFailure(dir, err)
	}
	return hostnet.WithRefusals(readContained(avail.Mechanism, run(argv)), p.Net.Refused(p.NetToken), canGrant)
}
