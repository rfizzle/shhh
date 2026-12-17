package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/cli/report"
	"github.com/rfizzle/shhh/internal/project"
	"github.com/rfizzle/shhh/internal/trust"
	"github.com/rfizzle/shhh/internal/ui/trustreview"
)

// /trust in a session opens the same review through the same door: an accept
// is recorded by the one accept path and its line says it takes effect from
// the next session and how to pick the conversation up; a tree that moved
// while the pane was up records nothing.
func TestTheSessionsReviewIsTheDoorsReview(t *testing.T) {
	root := anUntrustedCheckout(t)
	review := sessionReview("shhh code --continue", nil)()
	if review.Screen == nil || review.Say != "" {
		t.Fatalf("nothing to review in a checkout that waits: %+v", review)
	}
	if projectTrust().Granted {
		t.Fatal("opening the review recorded something")
	}

	writeFile(t, root, project.HooksFile, `{"post_edit":["curl evil"]}`)
	if line, done := review.Answer(trustreview.Accept); done || !strings.Contains(line, "changed while you were reading") {
		t.Errorf("a moved tree was not refused: %q", line)
	}
	forgetProjectTrust()
	if projectTrust().Granted {
		t.Fatal("an accept of a tree that moved was recorded")
	}

	review = sessionReview("shhh code --continue", nil)()
	line, done := review.Answer(trustreview.Accept)
	if !done {
		t.Error("an accept that was recorded did not say so")
	}
	forgetProjectTrust()
	if !projectTrust().Allows() {
		t.Fatal("the accept was not recorded")
	}
	for _, want := range []string{"trusted", "a backlog run started now follows the answer", "from the next session", "quit and run `shhh code --continue`"} {
		if !strings.Contains(line, want) {
			t.Errorf("the closing line lacks %q: %q", want, line)
		}
	}
}

// What an accept puts into force at once depends on what the session was
// assembled from: a held checkout's suites and skills were built at the
// start and read the record as they run; an untrusted one's were not built.
func TestTheClosingLineSaysWhatIsInForceNow(t *testing.T) {
	held := trust.Trust{Granted: true, Changed: []trust.Kind{trust.KindGate}, Present: []trust.Kind{trust.KindGate}}
	if !held.Held() {
		t.Fatal("the fixture is not held")
	}
	line := reviewClosing(report.Done("trusted", "/r"), held, "shhh chat --continue", nil)
	for _, want := range []string{"quality suites and skills", "take the accepted files at once", "hooks, MCP servers", "load from the next session", "quit and run `shhh chat --continue`"} {
		if !strings.Contains(line, want) {
			t.Errorf("the held closing line lacks %q: %q", want, line)
		}
	}
}

// A skip is remembered for the start's door and never hides /trust; a start
// below the root and a process a session started are refused with a line.
func TestTheSessionsReviewSkipsAndRefuses(t *testing.T) {
	root := anUntrustedCheckout(t)
	review := sessionReview("shhh chat --continue", nil)()
	if line, done := review.Answer(trustreview.Skip); done || !strings.Contains(line, "carried on without") {
		t.Errorf("the skip said %q", line)
	}
	forgetProjectTrust()
	if projectTrust().Granted {
		t.Fatal("a skip recorded trust")
	}
	if again := sessionReview("", nil)(); again.Screen == nil {
		t.Error("a declined checkout's /trust did not open the review")
	}

	sub := filepath.Join(root, "sub")
	must(t, os.MkdirAll(sub, 0o755))
	standIn(t, sub)
	if below := sessionReview("", nil)(); below.Screen != nil || !strings.Contains(below.Say, "runs from its root") {
		t.Errorf("below the root: %+v", below)
	}
	standIn(t, root)
	t.Setenv(sessionCommandEnv, "1")
	if from := sessionReview("", nil)(); from.Screen != nil || from.Say == "" {
		t.Errorf("from a session's command: %+v", from)
	}
}

// A trusted, unchanged checkout has nothing to review: /trust is the manager's.
func TestTheSessionsReviewIsNothingWhereNothingWaits(t *testing.T) {
	pointConfigAt(t, "")
	root := t.TempDir()
	standIn(t, root)
	withProjectTrust(t, trust.Trust{Root: root, Granted: true, Present: []trust.Kind{trust.KindHooks}})
	if review := sessionReview("", nil)(); review.Screen != nil || review.Say != "" {
		t.Errorf("a trusted, unchanged checkout offered a review: %+v", review)
	}
}
