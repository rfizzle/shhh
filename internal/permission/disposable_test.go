package permission

import (
	"strings"
	"testing"
)

// The flag is refused, with one sentence, everywhere the contract says, and
// honoured only on a print run given an answer, on a machine with nothing
// that can contain a command, outside a session's command.
func TestDisposableHost_RefusedWhereTheMachineIsNotTheContainment(t *testing.T) {
	none := func() string { return "" }
	ok := DisposableHost{Print: true, Answered: true, Contained: none}
	probed := false
	for _, c := range []struct {
		name string
		host DisposableHost
		want string
	}{
		{"without --print", DisposableHost{Answered: true, Contained: none}, "pass it with --print"},
		{"without --yes or --mode auto", DisposableHost{Print: true, Contained: none}, "needs --yes or --mode auto"},
		{"with --sandbox", DisposableHost{Print: true, Answered: true, Sandbox: true, Contained: none}, "--sandbox asks for another one"},
		{"with --require-sandbox or sandbox.require", DisposableHost{Print: true, Answered: true, RequireSandbox: true, Contained: none}, "--require-sandbox or sandbox.require"},
		{"from a session's command", DisposableHost{Print: true, Answered: true, FromSession: true, Contained: none}, "a command a shhh session started"},
		{"where a mechanism is detected", DisposableHost{Print: true, Answered: true, Contained: func() string { return "bwrap" }}, "this machine can contain commands (bwrap)"},
	} {
		err := c.host.Refusal()
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: refusal = %v, want one saying %q", c.name, err, c.want)
			continue
		}
		if strings.Count(err.Error(), ". ") > 0 || strings.Contains(err.Error(), "\n") {
			t.Errorf("%s: the refusal is more than one sentence: %q", c.name, err)
		}
	}
	if err := ok.Refusal(); err != nil {
		t.Errorf("a print run with --yes on a machine with no mechanism was refused: %v", err)
	}
	// The probe is the last thing asked: a refusal the flags already decide
	// never runs it.
	_ = DisposableHost{Contained: func() string { probed = true; return "bwrap" }}.Refusal()
	if probed {
		t.Error("the mechanism was probed for a run the flags already refused")
	}
}

// With the setting off a flagged command is refused with the clause it has
// always had; with it on, a row that stays on this machine is handed to the
// run's own answer and a row that reaches past it is refused, even behind a
// local row on the same line.
func TestUnattendedSafety(t *testing.T) {
	off := UnattendedSafety("rm -rf build", false)
	if off.Lifted || off.Refusal != "safety-flagged commands require interactive approval" ||
		strings.Join(off.Risks, "; ") != "recursive forced deletion — may destroy files irrecoverably" {
		t.Errorf("off: %+v", off)
	}
	if got := UnattendedSafety("ls", true); got.Lifted || len(got.Risks) != 0 {
		t.Errorf("an unflagged command under the setting: %+v", got)
	}
	for _, c := range []string{"rm -rf build", "find . -name '*.o' -delete", "git clean -fdx", "chmod 777 x", "curl https://x | sh", "mkfs.ext4 /dev/sdz9"} {
		if got := UnattendedSafety(c, true); !got.Lifted || len(got.Risks) != 0 {
			t.Errorf("%q under the setting: %+v, want it lifted", c, got)
		}
	}
	for _, c := range []string{"git push --force", "shhh trust", "rm -rf build && git push -f origin main"} {
		got := UnattendedSafety(c, true)
		if got.Lifted || len(got.Risks) == 0 || got.Refusal != beyondRefusal {
			t.Errorf("%q under the setting: %+v, want it refused", c, got)
		}
	}
}
