package cli

import (
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/cli/doctor"
	"github.com/rfizzle/shhh/internal/sandbox"
)

// The doctor's sandbox row names the person's deny_extra as the load expanded
// it, and says nothing where there is none.
func TestWithDenyExtra_NamesTheEntriesInForce(t *testing.T) {
	f := withDenyExtra(doctor.Finding{Detail: "bwrap"}, sandbox.Policy{DenyExtra: []string{"/home/u/private", "/srv/keys"}})
	if !strings.Contains(f.Detail, "sandbox.deny_extra masks /home/u/private, /srv/keys") {
		t.Errorf("detail = %q, want the entries in force", f.Detail)
	}
	if got := withDenyExtra(doctor.Finding{Detail: "bwrap"}, sandbox.Policy{}); got.Detail != "bwrap" {
		t.Errorf("with no entries the detail changed to %q", got.Detail)
	}
}
