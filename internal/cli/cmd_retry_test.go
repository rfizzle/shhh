package cli

import (
	"os"
	"testing"

	"github.com/rfizzle/shhh/internal/config"
)

// A one-shot waits out a busy provider by the count the session uses, and
// says so where a script reading stdout will not see it.
func TestOneShotRetryUsesTheSessionsCountAndSaysSoOnStderr(t *testing.T) {
	two := 2
	run := &oneShotRun{cfg: config.Config{Behavior: config.BehaviorConfig{ProviderRetries: &two}}}
	r := run.retry()
	if r.Limit == nil || *r.Limit != 2 {
		t.Fatalf("limit = %v, want the configured 2", r.Limit)
	}
	if r.Stderr != os.Stderr {
		t.Fatal("the wait must be said on stderr")
	}

	none := (&oneShotRun{}).retry()
	if none.Limit != nil {
		t.Fatalf("an unset count must stay unset so the library's default applies, got %v", *none.Limit)
	}
}
