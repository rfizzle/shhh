package sandbox

import (
	"path/filepath"
	"strings"
	"testing"
)

// A write grant of the filesystem root cannot be contained by bubblewrap: the
// bind of "/" comes after the private /dev, /proc and tmpfs and puts the
// host's over them. The command is refused, never started with the grant
// dropped or bound.
func TestResolvePolicy_BubblewrapRefusesAWriteGrantOfTheRoot(t *testing.T) {
	testHome(t)
	policy, _ := workspacePolicy(t)
	policy.WriteExtra = []string{string(filepath.Separator)}

	_, err := resolvePolicy(policy, "bwrap")
	if err == nil {
		t.Fatal("a root write grant resolved under bubblewrap")
	}
	for _, want := range []string{"wrap unsupported", "bubblewrap", "write grant of /", "grant specific directories", "without the sandbox"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal should say %q, got: %v", want, err)
		}
	}
	// No argv is built for it, by either door.
	avail := Availability{OK: true, Mechanism: "bwrap"}
	if argv, err := Wrap(avail, policy, "true"); err == nil || argv != nil {
		t.Errorf("Wrap = %v, %v; want a refusal and no argv", argv, err)
	}
	if argv, err := WrapArgv(avail, policy, []string{"true"}); err == nil || argv != nil {
		t.Errorf("WrapArgv = %v, %v; want a refusal and no argv", argv, err)
	}
}

// The refusal is the root's alone, and bubblewrap's.
func TestResolvePolicy_ARootGrantIsAcceptedWhereNothingIsBubblewrap(t *testing.T) {
	testHome(t)
	policy, _ := workspacePolicy(t)
	other := t.TempDir()

	for _, mechanism := range []string{"", "sandbox-exec"} {
		policy.WriteExtra = []string{string(filepath.Separator)}
		if _, err := resolvePolicy(policy, mechanism); err != nil {
			t.Errorf("mechanism %q refused a root grant: %v", mechanism, err)
		}
	}
	policy.WriteExtra = []string{other}
	if _, err := resolvePolicy(policy, "bwrap"); err != nil {
		t.Errorf("bubblewrap refused an ordinary grant: %v", err)
	}
}

// Under Seatbelt a root grant is an allowance, and the mask is written after
// it, so it still outranks it.
func TestSeatbeltProfile_TheMaskStillComesAfterARootGrant(t *testing.T) {
	home := testHome(t)
	ssh := mkdir(t, filepath.Join(home, ".ssh"))
	policy, _ := workspacePolicy(t)
	policy.WriteExtra = []string{string(filepath.Separator)}

	s, err := resolvePolicy(policy, "sandbox-exec")
	if err != nil {
		t.Fatal(err)
	}
	profile := seatbeltProfile(s)
	allow := strings.Index(profile, "(subpath \"/\")")
	if allow < 0 {
		t.Fatalf("the profile has no allowance of the root:\n%s", profile)
	}
	deny := strings.Index(profile, "(subpath "+sbplQuote(resolvedPath(t, ssh))+")")
	if deny < allow {
		t.Errorf("the mask of ~/.ssh does not come after the allowance:\n%s", profile)
	}
}
