package cli

import (
	"encoding/json"
	"testing"

	"github.com/rfizzle/agentcore/repeat"
	"github.com/rfizzle/shhh/internal/digest"
)

// TestDigestOutcome_ReadsARepeatNoticeByTheCallsVerdict builds the repeat
// notices exactly as TestModelFacingWordings does and checks they are the
// pinned ones, so what is classified here is the text the model reads. The
// detector leads a failed call's notice with the error convention and leaves a
// succeeded one bare, and digest.Outcome must follow it either way.
func TestDigestOutcome_ReadsARepeatNoticeByTheCallsVerdict(t *testing.T) {
	args := json.RawMessage(`{"command":"go test ./..."}`)
	twice := func(result string) string {
		d := repeat.NewRepeatDetector(repeatShapes())
		d.Notice("shell", args, result)
		return d.Notice("shell", args, result)
	}
	cases := []struct {
		name   string
		notice string
		hash   string
		want   string
	}{
		{"succeeded", twice("ok"), "772b96b9a0b84c02f26019b4b2af429d4830502af6de6191bfe55716e9811c8e", digest.OutcomeOK},
		{"failed", twice("error: exit 1"), "83df9bf5336d3aaa6e7d73e55271b7a994a1c58beacc0ce3362b75ddb32b736c", digest.OutcomeError},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if !repeat.IsRepeatNotice(c.notice) {
				t.Fatalf("not a repeat notice: %q", c.notice)
			}
			if got := wordingHash(c.notice); got != c.hash {
				t.Fatalf("the fixture drifted from the pinned wording (%s): %q", got, c.notice)
			}
			if got := digest.Outcome(c.notice); got != c.want {
				t.Errorf("digest.Outcome = %q, want %q for %q", got, c.want, c.notice)
			}
		})
	}
}
