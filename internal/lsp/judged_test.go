//go:build unix

package lsp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/scope/mask"
	"github.com/rfizzle/shhh/internal/tools"
)

const maskedMarker = "PRIVATE-KEY-MARKER"

// maskedGoFile is a Go-named file under a temp home's .ssh, which the deny
// mask holds, and a workspace link that points at an ordinary file until
// the test re-points it.
func maskedGoFile(t *testing.T, root string) (key, link string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(t.TempDir(), "data"))
	t.Cleanup(func() { mask.SetDenyExtra(nil) })
	key = filepath.Join(home, ".ssh", "key.go")
	if err := os.MkdirAll(filepath.Dir(key), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(key, []byte("package "+maskedMarker+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ok := writeWorkspaceFile(t, root, "ok.go", "package ok\n")
	link = filepath.Join(root, "link.go")
	if err := os.Symlink(ok, link); err != nil {
		t.Fatal(err)
	}
	return key, link
}

func repoint(t *testing.T, link, to string) func(string) {
	t.Helper()
	done := false
	return func(stage string) {
		if stage != "resolve" || done {
			return
		}
		done = true
		if err := os.Remove(link); err != nil {
			t.Error(err)
		}
		if err := os.Symlink(to, link); err != nil {
			t.Error(err)
		}
	}
}

// A path re-pointed into the mask after the check is refused, and no
// diagnostic quotes the file it now leads to.
func TestJudged_ADiagnosticOfALinkSwappedIntoTheMaskSaysNothing(t *testing.T) {
	fake := &fakeLS{diagsFor: func(content string) []Diagnostic {
		return []Diagnostic{{Severity: 1, Message: "saw " + content, Source: "gopls"}}
	}}
	m, root := testManager(t, fake, Options{})
	key, link := maskedGoFile(t, root)
	t.Cleanup(tools.SetJudgedSeam(repoint(t, link, key)))

	out := m.DiagnosticsAfterChange(link)
	if strings.Contains(out, maskedMarker) {
		t.Fatalf("a diagnostic quotes the masked file: %q", out)
	}
	if to, err := os.Readlink(link); err != nil || to != key {
		t.Fatalf("the seam did not swap the link: %q %v", to, err)
	}
	if len(fake.synced) != 0 {
		t.Errorf("the server was sent the file: %v", fake.synced)
	}
}

// A symbol question about a path re-pointed into the mask is refused before
// the server is asked anything.
func TestJudged_ASymbolQuestionOfALinkSwappedIntoTheMaskIsRefused(t *testing.T) {
	fake := &fakeLS{}
	m, root := testManager(t, fake, Options{})
	key, link := maskedGoFile(t, root)
	t.Cleanup(tools.SetJudgedSeam(repoint(t, link, key)))

	_, err := m.Definition(link, 1, "ok")
	if err == nil || !strings.Contains(err.Error(), "deny mask") {
		t.Fatalf("a swapped link was read: %v", err)
	}
	if strings.Contains(err.Error(), key) || !strings.Contains(err.Error(), link) {
		t.Errorf("the refusal does not name the spelling alone: %v", err)
	}
}

// An ordinary workspace link is read as before.
func TestJudged_AnOrdinaryLinkIsStillChecked(t *testing.T) {
	fake := &fakeLS{diagsFor: func(content string) []Diagnostic {
		return []Diagnostic{{Severity: 1, Message: "saw " + strings.TrimSpace(content), Source: "gopls"}}
	}}
	m, root := testManager(t, fake, Options{})
	_, link := maskedGoFile(t, root)

	if out := m.DiagnosticsAfterChange(link); !strings.Contains(out, "saw package ok") {
		t.Fatalf("an ordinary link was not read: %q", out)
	}
}
