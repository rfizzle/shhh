package approval

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rfizzle/shhh/internal/observe"
	"github.com/rfizzle/shhh/internal/scope"
	"github.com/rfizzle/shhh/internal/scope/mask"
	"github.com/rfizzle/shhh/internal/tools"
)

// Masked is the read tools' own check put to every path a command names:
// the same mask, the person's additions to it, shhh's own files, and links
// followed the way the readers follow them, with the readers' sentence. A
// name that only contains a masked directory's, a here-document's body and a
// call that is not a command the model wrote are not its to refuse.
func TestRouterMasked_IsTheReadToolsCheck(t *testing.T) {
	base := t.TempDir()
	home, ws, data := filepath.Join(base, "home"), filepath.Join(base, "ws"), filepath.Join(base, "data")
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "config"))
	key := filepath.Join(home, ".ssh", "id_rsa")
	store := filepath.Join(data, "shhh", "shhh.db")
	extra := filepath.Join(base, "vault")
	for _, d := range []string{filepath.Dir(key), filepath.Dir(store), extra, filepath.Join(home, ".sshfoo"), filepath.Join(ws, "my.ssh")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{key, store, filepath.Join(extra, "token"), filepath.Join(ws, "my.ssh", "config")} {
		if err := os.WriteFile(p, []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Dir(key), filepath.Join(ws, "keys")); err != nil {
		t.Fatal(err)
	}
	locked := filepath.Join(base, "locked")
	if err := os.Mkdir(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	mask.SetDenyExtra([]string{extra})
	t.Cleanup(func() { mask.SetDenyExtra(nil) })
	sc, problems := scope.New(ws)
	if sc == nil {
		t.Fatal(problems)
	}
	r := Router{Scope: sc}

	for _, c := range []struct {
		name string
		call Call
		// named is the path the refusal names; empty where nothing refuses.
		named string
	}{
		{"a masked key", Call{Command: "cat ~/.ssh/id_rsa", InDir: true, Runs: true}, key},
		{"shhh's own store", Call{Command: "sqlite3 " + store + " .dump", InDir: true, Runs: true}, store},
		{"the person's addition to the mask", Call{Command: "base64 " + filepath.Join(extra, "token"), InDir: true, Runs: true}, filepath.Join(extra, "token")},
		// A relative name is read from the scope's root, which is the workspace
		// with its links resolved: where the temp root is a link the two differ.
		{"a link in the workspace into the mask", Call{Command: "cat keys/id_rsa", InDir: true, Runs: true}, sc.Root() + "/keys/id_rsa"},
		// Behind || a command ran where the list started or where a cd that
		// held left it: a relative name is read from each.
		{"a link behind ||", Call{Command: "false || cat keys/id_rsa", InDir: true, Runs: true}, sc.Root() + "/keys/id_rsa"},
		{"a link behind || after a cd that failed", Call{Command: "cd my.ssh || cat keys/id_rsa", InDir: true, Runs: true}, sc.Root() + "/keys/id_rsa"},
		{"a name behind || read from where a cd held", Call{Command: "cd my.ssh && a || cat ../keys/id_rsa", InDir: true, Runs: true}, sc.Root() + "/my.ssh/../keys/id_rsa"},
		{"a link after a cd behind ||", Call{Command: "false || cd my.ssh && cat keys/id_rsa", InDir: true, Runs: true}, sc.Root() + "/keys/id_rsa"},
		{"a name after a list with a cd joined by &&", Call{Command: "a || b && cd my.ssh; cat ../keys/id_rsa", InDir: true, Runs: true}, sc.Root() + "/my.ssh/../keys/id_rsa"},
		{"a name behind || that no directory guards", Call{Command: "false || cat my.ssh/config", InDir: true, Runs: true}, ""},
		{"a process start's absolute path", Call{Command: "cat " + key, Runs: true}, key},
		{"a process start's relative path", Call{Command: "cat keys/id_rsa", Runs: true}, ""},
		{"a name containing a masked directory's", Call{Command: "cat ~/.sshfoo/x my.ssh/config", InDir: true, Runs: true}, ""},
		{"a here-document's body", Call{Command: "wc -l <<'EOF'\nsee ~/.ssh/id_rsa\nEOF", InDir: true, Runs: true}, ""},
		// A permission error is the run's to answer, as it was before the rule.
		{"a path behind a permission error", Call{Command: "sudo cat " + filepath.Join(locked, ".cache"), InDir: true, Runs: true}, ""},
		{"a git write's line", Call{Command: "git commit " + key, Write: true}, ""},
		{"a fetch", Call{Command: "cat " + key, Host: "x.test"}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, refused := r.Masked(c.call)
			if c.named == "" {
				if refused {
					t.Fatalf("refused: %+v", got)
				}
				return
			}
			want := Refusal{Result: "error: " + tools.RefuseSecret(c.named).Error(), Reason: MaskedReason, Code: observe.ReasonSafety}
			if !refused || got != want {
				t.Fatalf("got %+v (%v)\nwant %+v", got, refused, want)
			}
		})
	}
}

// The session's own scratch is where its commands are told to put files, so a
// command that names it by path is not refused for it; the store beside it
// still is.
func TestRouterMasked_ACommandNamingTheSessionsScratchIsNotRefused(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws := filepath.Join(base, "ws")
	t.Setenv("HOME", filepath.Join(base, "home"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(base, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "config"))
	scratch := filepath.Join(base, "data", "shhh", "tmp", "1234")
	store := filepath.Join(base, "data", "shhh", "shhh.db")
	for _, d := range []string{ws, scratch} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{store, filepath.Join(scratch, "x")} {
		if err := os.WriteFile(p, []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mask.SetSessionTmpDir(scratch)
	t.Cleanup(func() { mask.SetSessionTmpDir("") })
	sc, problems := scope.New(ws)
	if sc == nil {
		t.Fatal(problems)
	}
	r := Router{Scope: sc}

	if got, refused := r.Masked(Call{Command: "cat " + filepath.Join(scratch, "x"), InDir: true, Runs: true}); refused {
		t.Errorf("a command naming the scratch was refused: %+v", got)
	}
	if _, refused := r.Masked(Call{Command: "cat " + store, InDir: true, Runs: true}); !refused {
		t.Errorf("a command naming the store was not refused")
	}
}
