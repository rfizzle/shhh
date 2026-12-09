package subagent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rfizzle/shhh/internal/observe"
	"github.com/rfizzle/shhh/internal/permission"
)

// A child's git that would start a diff driver the untrusted checkout's
// configuration names is refused by the rule the session refuses it with,
// before the policy, the grant and the classifier, for a reader and for a
// writer lane in its worktree of the same checkout.
func TestChildGitStartingANamedDriverIsRefusedByRule(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", filepath.Join(t.TempDir(), "data"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	repo := reseedRepo(t)
	config, err := os.OpenFile(filepath.Join(repo, ".git", "config"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := config.WriteString("[diff \"t\"]\n\ttextconv = /nonexistent/mk\n"); err != nil {
		t.Fatal(err)
	}
	if err := config.Close(); err != nil {
		t.Fatal(err)
	}
	want := permission.NamedProgramResult("diff.t.textconv")
	for _, c := range []struct {
		name string
		role Role
	}{
		{"a reader", RoleResearcher},
		{"a writer lane", RoleWriter},
	} {
		t.Run(c.name, func(t *testing.T) {
			env, rec, judged := maskedChild(t, repo, c.role, permission.ModeAuto, "git diff")
			if env.ranCommand.Load() || judged != 0 {
				t.Fatalf("ran %v, classifier asked %d", env.ranCommand.Load(), judged)
			}
			if got := env.lastToolResult(); got != want {
				t.Fatalf("the child read %q, want %q", got, want)
			}
			if d := rec.of("decision"); len(d) != 1 || d[0].outcome != observe.DecisionDeny || d[0].reason != observe.ReasonSafety {
				t.Fatalf("want one rule refusal and no ask, got %+v", d)
			}
		})
	}
}
