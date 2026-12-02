package structural

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/scope/mask"
)

const structuralDenyMarker = "PRIVATE-KEY-MARKER"

// homeWithAKey makes a temp HOME that is also the workspace root, holding a
// masked key and an ordinary file: the shape of a session started at ~.
func homeWithAKey(t *testing.T) (home, key string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home = dir
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(t.TempDir(), "data"))
	t.Cleanup(func() { mask.SetDenyExtra(nil) })
	key = filepath.Join(home, ".ssh", "id_ed25519")
	for path, body := range map[string]string{
		key:                              structuralDenyMarker + "\n",
		filepath.Join(home, "notes.txt"): "notes\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return home, key
}

// listingFd is a stand-in for fd that ignores every flag but the search path
// and lists everything under it, hidden files included, so what the tool
// itself keeps out is what the test sees. The binary is not assumed installed.
func listingFd(t *testing.T) string {
	return writeScript(t, `for a; do case "$a" in --search-path=*) sp="${a#--search-path=}";; esac; done
find "$sp" -mindepth 1 | sort`)
}

// argvEcho prints its argv one argument to a line, for the tools whose
// output the tool does not filter.
func argvEcho(t *testing.T) string { return writeScript(t, `printf '%s\n' "$@"`) }

func isMaskRefusal(err error) bool {
	return err != nil && strings.Contains(err.Error(), "is under the deny mask") && strings.Contains(err.Error(), "never shown to the model")
}

// The premise: the workspace-root confinement says nothing of the mask, so a
// session rooted at ~ with hidden files on is handed the names under ~/.ssh.
func TestStructuralDenyMask_FdRootedAboveTheMaskNeverListsIt(t *testing.T) {
	home, _ := homeWithAKey(t)
	ts := newTestToolset(t, map[string]string{FdToolName: listingFd(t)})
	ts.root = home

	out, err := ts.Execute(context.Background(), FdToolName, json.RawMessage(`{"hidden": true}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, ".ssh") || strings.Contains(out, "id_ed25519") {
		t.Fatalf("fd listed a name under the mask:\n%s", out)
	}
	if !strings.Contains(out, "notes.txt") {
		t.Fatalf("fd dropped an ordinary file:\n%s", out)
	}
	if strings.TrimSpace(out) != filepath.Join(home, "notes.txt") {
		t.Fatalf("the listing says more than the ordinary file:\n%s", out)
	}
}

func TestStructuralDenyMask_FdIsAskedToExcludeTheMask(t *testing.T) {
	home, _ := homeWithAKey(t)
	ts := newTestToolset(t, map[string]string{FdToolName: argvEcho(t)})
	ts.root = home
	out, err := ts.Execute(context.Background(), FdToolName, json.RawMessage(`{"hidden": true}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "--exclude=/.ssh") {
		t.Fatalf("fd was not given the exclude:\n%s", out)
	}
}

func TestStructuralDenyMask_FdDropsALinkThatLeadsIntoTheMask(t *testing.T) {
	home, key := homeWithAKey(t)
	if err := os.Symlink(key, filepath.Join(home, "innocent")); err != nil {
		t.Skip("symlink fixtures need POSIX symlinks")
	}
	ts := newTestToolset(t, map[string]string{FdToolName: listingFd(t)})
	ts.root = home
	out, err := ts.Execute(context.Background(), FdToolName, json.RawMessage(`{"hidden": true}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "innocent") {
		t.Fatalf("fd listed a link into the mask:\n%s", out)
	}
}

func TestStructuralDenyMask_APathAtOrInsideTheMaskIsRefused(t *testing.T) {
	home, key := homeWithAKey(t)
	bin := argvEcho(t)
	link := filepath.Join(home, "ssh-link")
	if err := os.Symlink(filepath.Dir(key), link); err != nil {
		t.Skip("symlink fixtures need POSIX symlinks")
	}
	for _, tool := range []string{FdToolName, AstGrepToolName, TokeiToolName} {
		for _, p := range []string{".ssh", filepath.Join(home, ".ssh"), filepath.Join(home, ".ssh", "id_ed25519"), "ssh-link"} {
			ts := newTestToolset(t, map[string]string{tool: bin})
			ts.root = home
			args, _ := json.Marshal(map[string]any{"path": p, "pattern": "x"})
			out, err := ts.Execute(context.Background(), tool, args)
			if !isMaskRefusal(err) || strings.Contains(out, structuralDenyMarker) {
				t.Errorf("%s over %s = %q, %v; want the deny mask refusal", tool, p, out, err)
			}
		}
	}
}

func TestStructuralDenyMask_TheRootInsideTheMaskIsRefused(t *testing.T) {
	home, key := homeWithAKey(t)
	ts := newTestToolset(t, map[string]string{TokeiToolName: argvEcho(t)})
	ts.root = filepath.Dir(key)
	_ = home
	if _, err := ts.Execute(context.Background(), TokeiToolName, json.RawMessage(`{}`)); !isMaskRefusal(err) {
		t.Fatalf("a workspace inside the mask was walked: %v", err)
	}
}

func TestStructuralDenyMask_AstGrepAndTokeiAreToldToSkipTheMask(t *testing.T) {
	home, _ := homeWithAKey(t)
	mask.SetDenyExtra([]string{filepath.Join(home, "vault")})
	if err := os.MkdirAll(filepath.Join(home, "vault"), 0o700); err != nil {
		t.Fatal(err)
	}
	for tool, want := range map[string][]string{
		AstGrepToolName: {"--globs=!**/.ssh", "--globs=!**/vault"},
		TokeiToolName:   {"--exclude=**/.ssh", "--exclude=**/vault"},
	} {
		ts := newTestToolset(t, map[string]string{tool: argvEcho(t)})
		ts.root = home
		out, err := ts.Execute(context.Background(), tool, json.RawMessage(`{"pattern": "x", "hidden": true}`))
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(out, "\n")
		for _, w := range want {
			if !contains(lines, w) {
				t.Errorf("%s argv lacks %q:\n%s", tool, w, out)
			}
		}
	}
}

func TestStructuralDenyMask_APathOutsideTheMaskBehavesAsBefore(t *testing.T) {
	home, _ := homeWithAKey(t)
	sub := filepath.Join(home, "src")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	ts := newTestToolset(t, map[string]string{FdToolName: listingFd(t)})
	ts.root = home
	if err := os.WriteFile(filepath.Join(sub, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := ts.Execute(context.Background(), FdToolName, json.RawMessage(`{"path": "src"}`))
	if err != nil || strings.TrimSpace(out) != filepath.Join(sub, "a.go") {
		t.Fatalf("fd over an ordinary path = %q, %v", out, err)
	}
}

// A name under the mask answers the same whether or not the file exists, so
// the refusal is no way to learn which key files are there.
func TestStructuralDenyMask_AMissingNameAnswersLikeAnExistingOne(t *testing.T) {
	home, _ := homeWithAKey(t)
	ts := newTestToolset(t, map[string]string{FdToolName: argvEcho(t)})
	ts.root = home
	for _, p := range []string{".ssh/id_ed25519", ".ssh/id_missing"} {
		_, err := ts.Execute(context.Background(), FdToolName, json.RawMessage(`{"path": "`+p+`"}`))
		if !isMaskRefusal(err) {
			t.Errorf("fd over %s: %v; want the deny mask refusal", p, err)
		}
	}
}

// The capped line follows fd's own count, so lines the filter drops do not
// hide that the listing was cut.
func TestStructuralDenyMask_TheCapFooterCountsWhatFdReturned(t *testing.T) {
	home, _ := homeWithAKey(t)
	ts := newTestToolset(t, map[string]string{FdToolName: listingFd(t)})
	ts.root = home
	// The fake returns .ssh, .ssh/id_ed25519 and notes.txt; the filter keeps one.
	out, err := ts.Execute(context.Background(), FdToolName, json.RawMessage(`{"hidden": true, "limit": 3}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "results capped at 3") {
		t.Fatalf("no capped line though fd returned its limit:\n%s", out)
	}
}
