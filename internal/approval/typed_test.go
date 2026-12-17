package approval

import (
	"path/filepath"
	"testing"

	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/tools"
)

// Text typed into a running program is read as a line by the rules that
// refuse: the deny list, and the writes to a path git runs. A shell the model
// was approved to start is not a way around either.
func TestRouter_ReadsATypedLineAsALine(t *testing.T) {
	ws := realDir(t)
	dotgit := filepath.Join(ws, ".git")
	mkdirs(t, filepath.Join(dotgit, "hooks"))
	r := Router{Workspace: ws, Denylist: []string{"touch"}}
	typed := func(text string) Call {
		return CallOf("process", permission.Classified{
			Tier:   permission.TierCommand,
			Action: permission.Action{Kind: permission.ActionCommand, Command: text, Typed: true},
		})
	}

	got, refused := r.Rule(typed("touch DENIED-1\n"))
	if !refused || got.Result != permission.DenylistResult {
		t.Errorf("a typed line on the deny list: %+v refused=%v", got, refused)
	}
	got, refused = r.Rule(typed("echo hi\ntouch DENIED-1\n"))
	if !refused || got.Result != permission.DenylistResult {
		t.Errorf("a typed second line on the deny list: %+v refused=%v", got, refused)
	}
	if _, refused := r.Rule(typed("echo hi\n")); refused {
		t.Error("a typed line the deny list does not name was refused")
	}

	hook := filepath.Join(dotgit, "hooks", "pre-commit")
	got, refused = r.Masked(typed("echo 'x' > " + hook + "\n"))
	if !refused || got.Result != tools.GitProgramPathResult || got.Reason != permission.DenyReasonGitPath {
		t.Errorf("a typed line that writes a git hook: %+v refused=%v", got, refused)
	}
	if _, refused := r.Masked(typed("cat " + hook + "\n")); refused {
		t.Error("a typed read of a hook was refused")
	}
}
