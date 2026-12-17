package cli

import (
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/trust"
)

// The language servers a checkout the person has not trusted did not start are
// named wherever trust names what it withheld, with the same noun.
// See docs/capabilities/approvals-and-safety.md#a-language-server-starts-only-in-a-trusted-checkout.
func TestWithheldLanguageServersAreNamedOnEverySurface(t *testing.T) {
	servers := []string{"gopls"}
	const noun = "language servers (gopls)"

	withProjectTrust(t, trust.Trust{Root: "/repo", Present: []trust.Kind{trust.KindSkills}})
	if note := trustStartupNote(servers); !strings.Contains(note, "its skills and "+noun+" are not in this session") ||
		!strings.Contains(note, "`shhh trust`") {
		t.Errorf("the line before the run: %q", note)
	}
	withProjectTrust(t, trust.Trust{Root: "/repo"})
	if note := trustStartupNote(servers); !strings.Contains(note, "its "+noun+" are not in this session") {
		t.Errorf("the line before a run in a checkout that declares nothing: %q", note)
	}
	// Nothing is declared, so there is nothing to review: the answer is
	// recorded at once, and the line must not promise a review.
	if note := trustStartupNote(servers); !strings.HasSuffix(note, "/trust here or `shhh trust` turns them on") || strings.Contains(note, "reviews") {
		t.Errorf("the line for a checkout that declares nothing: %q", note)
	}
	withProjectTrust(t, trust.Trust{Root: "/repo", Present: []trust.Kind{trust.KindSkills}})
	if note := trustStartupNote(servers); !strings.HasSuffix(note, "reviews them") {
		t.Errorf("the line for a checkout that declares kinds: %q", note)
	}
	withProjectTrust(t, trust.Trust{Root: "/repo"})
	if note := trustStartupNote(nil); note != "" {
		t.Errorf("a checkout that declares nothing and has no server said %q", note)
	}

	f := doctorTrust(trust.Trust{Root: "/repo"}, true, servers)
	if f.Subject != "1 kind withheld" || f.Detail != noun || f.Outcome != "untrusted" ||
		f.ActionPrompt != "Trust "+shortPath("/repo")+"? Its "+noun+" load in sessions here, and run as you." {
		t.Errorf("the doctor's row: %+v", f)
	}
	if f := doctorTrust(trust.Trust{Root: "/repo", Granted: true}, true, nil); f.Outcome != "ok" {
		t.Errorf("a trusted checkout reads %q", f.Outcome)
	}

	withProjectTrust(t, trust.Trust{Root: "/repo"})
	if got := chatTrust(nil, "", servers).Servers; got != noun {
		t.Errorf("the start screen was handed %q", got)
	}
}

// The model is told the servers were not started, as one more thing held
// back, and is not told how they would be: trust is the person's answer.
// See docs/capabilities/approvals-and-safety.md#the-model-is-told-what-was-held-back.
func TestTheModelIsToldTheLanguageServersWereNotStarted(t *testing.T) {
	servers := []string{"gopls"}
	for name, c := range map[string]struct {
		t    trust.Trust
		want []string
	}{
		"declares things": {
			trust.Trust{Root: "/c", Present: []trust.Kind{trust.KindSkills, trust.KindGate}},
			[]string{"This checkout declares skills and quality suites that this session did not load, because the user has not trusted the checkout, " +
				"and its language servers (gopls) were not started for the same reason. "},
		},
		"declares nothing": {
			trust.Trust{Root: "/c"},
			[]string{"This checkout's language servers (gopls) were not started, because the user has not trusted the checkout. "},
		},
		"held": {
			trust.Trust{Root: "/c", Granted: true, Present: []trust.Kind{trust.KindHooks},
				Changed: []trust.Kind{trust.KindHooks}, ChangedFiles: []string{".shhh/hooks.json"}},
			[]string{"and its language servers (gopls) were not started for the same reason. "},
		},
	} {
		t.Run(name, func(t *testing.T) {
			block := trustPromptBlock(c.t, false, servers)
			for _, want := range append(c.want,
				"do not look for them, do not start them with a command and do not ask for them",
				"Whether to trust the checkout is the user's decision",
				"do not ask them to trust it or suggest how") {
				if !strings.Contains(block, want) {
					t.Errorf("the block lacks %q:\n%s", want, block)
				}
			}
			for _, bad := range []string{"/trust", "shhh trust", "turn", "enable", "lsp"} {
				if strings.Contains(block, bad) {
					t.Errorf("the block says %q, which tells the model how to bring them back:\n%s", bad, block)
				}
			}
		})
	}
	if got := trustPromptBlock(trust.Trust{Root: "/c"}, false, nil); got != "" {
		t.Errorf("a checkout that declares nothing and has no server told the model %q", got)
	}
}

// An answer given mid-session starts nothing: the servers wait for the next
// session, like everything else assembled at the start.
func TestAnAnswerNamesTheLanguageServersItStartsNextSession(t *testing.T) {
	untrusted := trust.Trust{Root: "/c", Present: []trust.Kind{trust.KindSkills, trust.KindGate}}
	if got := trustTakesEffect(untrusted, true, []string{"gopls"}); !strings.HasSuffix(got,
		"its skills and quality suites load and its language servers (gopls) start from the next session.") {
		t.Errorf("an accept: %q", got)
	}
	held := trust.Trust{Root: "/c", Granted: true, Changed: []trust.Kind{trust.KindHooks}}
	if got := trustTakesEffect(held, true, []string{"gopls"}); !strings.HasSuffix(got,
		"settings load and its language servers (gopls) start from the next session.") {
		t.Errorf("an accept of a held checkout: %q", got)
	}
	if got := trustTakesEffect(untrusted, false, []string{"gopls"}); strings.Contains(got, "language") {
		t.Errorf("a withdrawal named servers: %q", got)
	}
}

// A stage's stderr begins with the trust line in a lane's worktree, which no
// answer covers, and the picker of a failed stage's reason must read past it
// to the error the stage actually died of.
func TestAFailedStagesReasonIsNeverTheTrustLine(t *testing.T) {
	line := "⚠ trust: this checkout is not trusted, so its language servers (gopls) are not in this session — /trust here or `shhh trust` turns them on"
	if got := todoFirstProblem("", line+"\nerror: provider refused the key\n", "exit status 1"); got != "error: provider refused the key" {
		t.Errorf("the reason was %q", got)
	}
	if got := todoFirstProblem("", line+"\n", "exit status 1"); got != "exit status 1" {
		t.Errorf("a stderr of only the notice gave %q", got)
	}
	if got := todoFirstProblem("the transcript's error", line); got != "the transcript's error" {
		t.Errorf("the transcript's own error lost to %q", got)
	}
}
