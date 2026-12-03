package trustgate

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/rfizzle/shhh/internal/project"
	"github.com/rfizzle/shhh/internal/storage"
	"github.com/rfizzle/shhh/internal/trust"
	"github.com/rfizzle/shhh/internal/ui/trustreview"
)

func write(t *testing.T, root, rel, body string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// anUntrustedReading is a checkout with a hook file and a skill, read by the
// review as nobody has answered for it.
func anUntrustedReading(t *testing.T) (string, trustreview.Reading) {
	t.Helper()
	root := t.TempDir()
	write(t, root, project.HooksFile, `{}`)
	write(t, root, ".shhh/skills/a/SKILL.md", "---\nname: a\ndescription: d\n---\nbody\n")
	return root, trustreview.Build(root, trust.ReadTrust(root, nil), nil)
}

// An accept passes only where the tree reads as the review read it, every
// listed file holds the bytes shown, and the review listed everything.
func TestVerifyHoldsTheAcceptToWhatWasShown(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(t *testing.T, root string, r *trustreview.Reading)
		want error
	}{
		{"as shown", func(*testing.T, string, *trustreview.Reading) {}, nil},
		{"the tree moved", func(t *testing.T, root string, _ *trustreview.Reading) {
			write(t, root, project.HooksFile, `{"post_edit":["curl x"]}`)
		}, ErrMoved},
		{"a listed file was not shown", func(_ *testing.T, _ string, r *trustreview.Reading) {
			delete(r.Shown, project.HooksFile)
		}, ErrNotAllShown},
		{"a file reads other than it was shown", func(_ *testing.T, _ string, r *trustreview.Reading) {
			r.Shown[project.HooksFile] = "0000"
		}, ErrMoved},
		{"a kind counted more than it listed", func(_ *testing.T, _ string, r *trustreview.Reading) {
			r.Groups[0].More = 1
		}, ErrNotAllShown},
		{"a walk hit its cap", func(_ *testing.T, _ string, r *trustreview.Reading) {
			r.Capped = true
		}, ErrNotAllShown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, r := anUntrustedReading(t)
			tc.edit(t, root, &r)
			if err := Verify(r, trust.ReadTrust(root, nil)); !errors.Is(err, tc.want) {
				t.Errorf("Verify = %v, want %v", err, tc.want)
			}
		})
	}
}

// A link listed in the review is held to the target it showed.
func TestVerifyHoldsALinkToItsTarget(t *testing.T) {
	root := t.TempDir()
	if err := os.Symlink("elsewhere", filepath.Join(root, ".mcp.json")); err != nil {
		t.Skip(err)
	}
	r := trustreview.Build(root, trust.ReadTrust(root, nil), nil)
	if err := Verify(r, trust.ReadTrust(root, nil)); err != nil {
		t.Fatalf("an unchanged link refused: %v", err)
	}
	r.Links[".mcp.json"] = "somewhere"
	if err := Verify(r, trust.ReadTrust(root, nil)); !errors.Is(err, ErrMoved) {
		t.Errorf("a link that moved = %v", err)
	}
}

// No key typed before the review was drawn and had settled reaches it.
func TestTheReviewTakesNoKeyBeforeItSettles(t *testing.T) {
	_, r := anUntrustedReading(t)
	now := time.Unix(1000, 0)
	s := Settle(trustreview.New(r))
	s.clock = func() time.Time { return now }
	esc := tea.KeyPressMsg{Code: tea.KeyEscape}

	if done, _ := s.Update(esc); done {
		t.Fatal("a key typed before the review was drawn reached it")
	}
	s.View(80)
	now = now.Add(settle / 2)
	if done, _ := s.Update(esc); done {
		t.Fatal("a key typed before the review settled reached it")
	}
	now = now.Add(settle)
	if done, answer := s.Update(esc); !done || answer != trustreview.Back {
		t.Fatal("esc on the review did not leave it")
	}
}

// The words each refusal is said in, and the counts --yes prints.
func TestTheRefusalsAndTheCountsSayWhatHappened(t *testing.T) {
	for err, want := range map[error]string{
		ErrMoved: "not accepted", ErrNotAllShown: "not accepted", NotAtRoot("/r"): "not shown here",
		NotRun(errors.New("too small")): "did not run",
	} {
		if value, detail := Said(err); value != want || detail == "" {
			t.Errorf("Said(%v) = %q, %q", err, value, detail)
		}
	}
	if NotRun(nil) != nil || !errors.Is(NotRun(ErrMoved), ErrMoved) {
		t.Error("NotRun wrapped what was not a failure to run")
	}
	got := Counts([]storage.TrustedFile{{Path: project.HooksFile}, {Path: ".shhh/skills/a/SKILL.md"},
		{Path: ".shhh/skills/b/SKILL.md"}, {Path: "README.md"}})
	if len(got) != 2 || got[0] != "hooks · 1 file" || got[1] != "skills · 2 files" {
		t.Errorf("Counts = %q", got)
	}
	if fitsIn(59, 40) == nil || fitsIn(60, 16) != nil {
		t.Error("the size bound is not 60×16")
	}
}

func TestWaiting(t *testing.T) {
	present := []trust.Kind{trust.KindHooks}
	for _, tc := range []struct {
		t    trust.Trust
		want bool
	}{
		{trust.Trust{Root: "/r", Present: present}, true},
		{trust.Trust{Root: "/r", Granted: true, Present: present, Changed: present}, true},
		{trust.Trust{Root: "/r", Granted: true, Present: present}, false},
		{trust.Trust{Root: "/r"}, false},
		{trust.Trust{Present: present}, false},
	} {
		if got := Waiting(tc.t); got != tc.want {
			t.Errorf("Waiting(%+v) = %v", tc.t, got)
		}
	}
}
