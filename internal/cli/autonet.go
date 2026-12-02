package cli

import (
	"strings"

	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/runner"
	"github.com/rfizzle/shhh/internal/sandbox"
	"github.com/rfizzle/shhh/internal/tools"
	"github.com/rfizzle/shhh/internal/ui/chat"
)

// commandNet is this process's auto-mode command network: whether the
// session is answering in auto mode now, and the hosts the person has said
// it may reach. One process runs one session, and a child's commands read
// the same answer its parent's do, so it is one value here rather than one
// per builder.
// See docs/capabilities/containment.md#auto-modes-commands-reach-only-the-hosts-you-allowed.
var commandNet = sandbox.NewNet()

// withAutoNet is the policy an assistant's command runs under: the
// session's, with auto mode's network beside it — unless the person set
// sandbox.profile themselves, which wins in either direction. A hook, the
// quality gate's checks and an install the person approved are not the
// assistant's commands and never take this.
func withAutoNet(cfg config.Config, p sandbox.Policy) sandbox.Policy {
	if strings.TrimSpace(cfg.Sandbox.Profile) == "" {
		p.Net = commandNet
	}
	return p
}

// gateNet is p for one gate check or generator: auto mode's network over n,
// with a token of its own. The gate's command lines are trust-covered, but
// what they run — a test, a Makefile target — is code the model may have
// written, so the check is held where the session's commands are.
func gateNet(cfg config.Config, n *sandbox.Net, p sandbox.Policy) sandbox.Policy {
	if p = withAutoNet(cfg, p); p.Net != nil {
		p.Net = n
		p.NetToken = n.Begin()
	}
	return p
}

// gateRefusals names on a check's output the hosts n refused it. Nobody is
// at a card for a check, so the sentence is the unattended one.
func gateRefusals(n *sandbox.Net) func([]string) string {
	return func(argv []string) string {
		return sandbox.RefusalSentence(n.Refused(sandbox.TokenOf(argv)), false)
	}
}

// autoNetSaid is what the command environment block is told of auto mode's
// network: "always" for a run in auto mode throughout, "auto" for a session
// whose mode can move, and empty where the default does not hold the
// network on this host (Containment.Net is set only where it does).
func autoNetSaid(c chat.Containment, always bool) string {
	switch {
	case c.Net == nil:
		return ""
	case always:
		return "always"
	}
	return "auto"
}

// autoNetSentence is the prompt's clause for auto mode's network. It does
// not list the hosts: grants move during a session and the prompt is said
// once, so the clause says what a refusal will look like instead.
// See docs/capabilities/containment.md#auto-modes-commands-reach-only-the-hosts-you-allowed.
func autoNetSentence(always bool) string {
	lead := ", and the network is open except in auto mode, where it reaches only the hosts the person allowed"
	if always {
		lead = ", and the network reaches only the hosts the person configured"
	}
	return lead + ": HTTP_PROXY and HTTPS_PROXY point at a proxy that refuses every other host with a 403, and the command's result names the host it refused. " +
		"That refusal is the person's allowlist and not a broken network, so do not debug it or reach the host another way; the result says what to do next."
}

// runAutoNet wraps and runs one assistant command under p, filing what the
// proxy refused it under a token of its own and putting the refusal on its
// result. canGrant is a session with a person at a card.
func runAutoNet(cfg config.Config, avail sandbox.Availability, p sandbox.Policy, dir, command string, canGrant bool, run func(argv []string) tools.ExecResult) tools.ExecResult {
	p = withAutoNet(cfg, p)
	p.NetToken = p.Net.Begin()
	argv, err := sandbox.Wrap(avail, p, command)
	if err != nil {
		p.Net.Refused(p.NetToken)
		return runner.WrapFailure(dir, err)
	}
	return sandbox.WithRefusals(readContained(avail.Mechanism, run(argv)), p.Net.Refused(p.NetToken), canGrant)
}
