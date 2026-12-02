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
