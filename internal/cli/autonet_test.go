package cli

import (
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/sandbox"
	"github.com/rfizzle/shhh/internal/ui/chat"
)

// Auto mode's network applies only where the person left sandbox.profile
// unset: a profile they set wins in either direction.
func TestWithAutoNetYieldsToAProfileThePersonSet(t *testing.T) {
	for _, tc := range []struct {
		profile string
		want    bool
	}{
		{"", true},
		{"  ", true},
		{"workspace", false},
		{"workspace-netless", false},
	} {
		cfg := config.Config{Sandbox: config.SandboxConfig{Profile: tc.profile}}
		if got := withAutoNet(cfg, sandbox.Policy{}).Net != nil; got != tc.want {
			t.Errorf("profile %q: auto network attached = %v, want %v", tc.profile, got, tc.want)
		}
	}
}

// A gate check runs code the model may have written, so in auto mode it is
// held to the allowlist like any command, under a token of its own whose
// refusals the check's output names; out of auto mode it keeps the network.
func TestTheGateIsHeldInAutoMode(t *testing.T) {
	avail := sandbox.Availability{OK: true, Mechanism: "bwrap"}
	n := sandbox.NewNet()
	p := gateNet(config.Config{}, n, sandbox.Policy{Profile: sandbox.ProfileWorkspace})
	if p.Net != n || p.NetToken == "" || n.Auto() {
		t.Fatalf("a check carries the session's network and a token: %+v", p)
	}
	if !sandbox.AutoListed(avail, p) {
		t.Fatal("the network can hold the check")
	}
	n.SetAuto(true)
	if !p.Net.Auto() {
		t.Fatal("in auto mode the check is held to the list")
	}
	if got := gateRefusals(n)([]string{"--setenv", "HTTPS_PROXY", "http://" + p.NetToken + "@127.0.0.1:3128"}); got != "" {
		t.Fatalf("nothing refused, nothing said: %q", got)
	}
	if q := gateNet(config.Config{Sandbox: config.SandboxConfig{Profile: "workspace"}}, n, sandbox.Policy{}); q.Net != nil {
		t.Fatal("a profile the person set wins for the gate too")
	}
}

func TestTokenOf(t *testing.T) {
	for _, tc := range []struct {
		argv []string
		want string
	}{
		{[]string{"bwrap", "--setenv", "HTTPS_PROXY", "http://tok@127.0.0.1:3128", "--", "go"}, "tok"},
		{[]string{"env", "HTTPS_PROXY=http://tok@127.0.0.1:45678", "go"}, "tok"},
		{[]string{"env", "HTTPS_PROXY=http://127.0.0.1:45678", "go"}, ""},
		{[]string{"go", "test"}, ""},
	} {
		if got := sandbox.TokenOf(tc.argv); got != tc.want {
			t.Errorf("TokenOf(%v) = %q, want %q", tc.argv, got, tc.want)
		}
	}
}

func TestAutoNetSaid(t *testing.T) {
	if got := autoNetSaid(chat.Containment{}, true); got != "" {
		t.Errorf("no network to hold, nothing said: %q", got)
	}
	n := sandbox.NewNet()
	if got := autoNetSaid(chat.Containment{Net: n}, false); got != "auto" {
		t.Errorf("an interactive session: %q", got)
	}
	if got := autoNetSaid(chat.Containment{Net: n}, true); got != "always" {
		t.Errorf("a run in auto mode throughout: %q", got)
	}
}

// The model is told the network is the person's allowlist in auto mode, that
// the result names the refused host, and not to reach it another way.
func TestCommandEnvironmentBlock_AutoModeSaysTheAllowlist(t *testing.T) {
	block := commandEnvironmentBlock(commandEnvironment{Mechanism: "bwrap", Profile: "workspace", Network: true, AutoNet: "auto"})
	for _, want := range []string{
		"the network is open except in auto mode, where it reaches only the hosts the person allowed",
		"the command's result names the host it refused",
		"do not debug it or reach the host another way",
	} {
		if !strings.Contains(block, want) {
			t.Errorf("the block lacks %q:\n%s", want, block)
		}
	}
	block = commandEnvironmentBlock(commandEnvironment{Mechanism: "bwrap", Profile: "workspace", Network: true, AutoNet: "always"})
	if !strings.Contains(block, "the network reaches only the hosts the person configured") || strings.Contains(block, "except in auto mode") {
		t.Errorf("a run in auto mode throughout has the list as its network:\n%s", block)
	}
}

// The doctor's row names the network in force per mode where auto mode's
// default holds it, and only there.
func TestDoctorSandbox_NamesTheNetworkPerMode(t *testing.T) {
	avail := sandbox.Availability{OK: true, Mechanism: "bwrap", Detail: "bubblewrap"}
	p := sandbox.Policy{Profile: sandbox.ProfileWorkspace, Net: sandbox.NewNet()}
	f := doctorSandbox(avail, p, "linux")
	if !strings.Contains(f.Detail, "network preserved outside auto mode; auto mode: host allowlist — no hosts yet") {
		t.Fatalf("the row must name both answers: %q", f.Detail)
	}
	p.Net = nil
	if f = doctorSandbox(avail, p, "linux"); strings.Contains(f.Detail, "auto mode") {
		t.Fatalf("a profile the person set is the answer in every mode: %q", f.Detail)
	}
}
