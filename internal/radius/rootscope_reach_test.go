package radius

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/scope"
)

// A directory that holds the home directory or the workspace root is as
// irreplaceable as either, once a scope that holds the root would otherwise
// let it go; outside a narrower scope it reads as it always did.
func TestDestroys_AnAncestorOfHomeOrTheWorkspaceIsIrreplaceable(t *testing.T) {
	base := t.TempDir()
	home, ws := filepath.Join(base, "users", "me"), filepath.Join(base, "work", "ws")
	for _, d := range []string{home, ws} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	rooted, _ := scope.New(ws, string(filepath.Separator))
	w := Where{Dir: ws, Root: ws, Home: home, Scope: rooted}
	parent, holder := filepath.Join(base, "work"), filepath.Join(base, "users")
	for _, c := range []struct{ command, want string }{
		{"rm -rf ..", "a directory that holds the workspace root"},
		{"rm -rf " + parent, "a directory that holds the workspace root"},
		{"rm -rf " + holder, "a directory that holds your home directory"},
		{"find " + parent + " -delete", "a directory that holds the workspace root"},
		{"find " + parent + " -maxdepth 1 -exec rm -rf {} +", "a directory that holds the workspace root"},
		{"chmod -R 777 " + parent, "a directory that holds the workspace root"},
	} {
		if got := Destroys(c.command, w).Refusal(); !strings.Contains(got, c.want) {
			t.Errorf("%q: refusal %q, want %q", c.command, got, c.want)
		}
	}
	if got := Destroys("rm -rf "+filepath.Join(base, "elsewhere"), w).Refusal(); got != "" {
		t.Errorf("a directory holding neither was refused: %q", got)
	}
	narrow, _ := scope.New(ws)
	w.Scope = narrow
	if got := Destroys("rm -rf "+parent, w).Refusal(); !strings.HasSuffix(got, "outside the working scope") {
		t.Errorf("outside a narrow scope the ancestor reads %q, want the scope's words", got)
	}
}

// A delete whose targets arrive on stdin names none on the line, which is
// not the same as destroying nothing.
func TestDestroys_ADeleteFedByStdinIsUnproven(t *testing.T) {
	ws := t.TempDir()
	w := Where{Dir: ws, Root: ws, Home: ws}
	for _, c := range []string{"echo ~ | xargs rm -rf", "find /x -print0 | xargs -0 rm -rf", "rm -rf"} {
		if d := Destroys(c, w); len(d.Unresolved) == 0 {
			t.Errorf("%q: nothing unresolved: %+v", c, d)
		}
	}
	if d := Destroys("rm -rf "+filepath.Join(ws, "build"), w); len(d.Unresolved) != 0 {
		t.Errorf("a literal target is unresolved: %+v", d)
	}
}

// A write named relative to a directory an earlier `cd` moved to, and a write
// to a path the shell builds, are writes nobody proved; the home directory's
// own spellings are expanded so the checks behind them see the real path.
func TestUnprovenWrites(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, c := range []string{
		"cd /some/dir && echo x > shhh.db",
		"pushd /x; touch y",
		"echo x > $XDG_DATA_HOME/shhh/x",
		"cp a \"$OUT\"",
	} {
		if got := UnprovenWrites(c); len(got) == 0 {
			t.Errorf("%q: nothing unproven", c)
		}
	}
	for _, c := range []string{"echo x > out.txt", "cd /x && echo y > /abs/out", "go build ./...", "echo x > ~/a"} {
		if got := UnprovenWrites(c); len(got) != 0 {
			t.Errorf("%q: unproven %v", c, got)
		}
	}
	for _, c := range []string{"echo x > ~/.ssh/authorized_keys", "echo x > $HOME/.ssh/authorized_keys", "echo x > ${HOME}/.ssh/authorized_keys", `echo x > "$HOME/.ssh/authorized_keys"`} {
		want := filepath.Join(home, ".ssh", "authorized_keys")
		if got := WritePaths(c); len(got) != 1 || got[0] != want {
			t.Errorf("%q: writes %v, want %s", c, got, want)
		}
	}
	if c := Outline("echo x > $XDG_DATA_HOME/shhh/x"); len(c.Unresolved) == 0 {
		t.Error("a redirect to a path the shell builds is not reported as unresolved")
	}
}
