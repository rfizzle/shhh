//go:build !windows

package covered

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

func TestInside(t *testing.T) {
	outside := t.TempDir()
	root := t.TempDir()
	for _, dir := range []string{".agents/skills/w", ".shhh/agents", "src"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, ".shhh/quality.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	links := map[string]string{
		".claude/skills":       "../.agents/skills",
		".shhh/skills/w":       "../../.agents/skills/w",
		".shhh/skills/q":       "../quality.json",
		".shhh/skills/out":     outside,
		".shhh/skills/src":     "../../src",
		".shhh/skills/gone":    "nowhere",
		".shhh/skills/loop":    "loop",
		".shhh/skills/via":     "../../.claude/skills",
		".shhh/prompts/agents": "../agents",
	}
	for rel, target := range links {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
	}
	covered := []string{".agents/skills", ".claude/skills", ".shhh/agents", ".shhh/prompts", ".shhh/quality.json", ".shhh/skills"}
	for _, tc := range []struct {
		rel, into, why string
	}{
		{".claude/skills", ".agents/skills", ""},
		{".shhh/skills/w", ".agents/skills", ""},
		{".shhh/skills/q", ".shhh/quality.json", ""},
		{".shhh/prompts/agents", ".shhh/agents", ""},
		// Through a covered path that is itself a link: it lands where that
		// link does, which is covered here, so it loads.
		{".shhh/skills/via", ".agents/skills", ""},
		{".shhh/skills/out", "", ".shhh/skills/out is a link to " + outside + ", outside what trust covers"},
		{".shhh/skills/src", "", ".shhh/skills/src is a link to ../../src, outside what trust covers"},
		{".shhh/skills/gone", "", ".shhh/skills/gone is a link to nowhere, which is not there"},
		{".shhh/skills/loop", "", ".shhh/skills/loop is a link to loop, which is not there"},
	} {
		into, err := Inside(root, covered, filepath.Join(root, filepath.FromSlash(tc.rel)))
		why := ""
		if err != nil {
			why = err.Error()
		}
		if into != tc.into || why != tc.why {
			t.Errorf("%s: into %q, %q; want %q, %q", tc.rel, into, why, tc.into, tc.why)
		}
	}
}

// A chain that passes outside the checkout on its way back in is refused: the
// hop outside is not the checkout's, and can be retargeted while a session
// runs without any digest moving.
func TestInsideRefusesAHopOutsideTheCheckout(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".agents/skills/w"), 0o755); err != nil {
		t.Fatal(err)
	}
	hop := filepath.Join(t.TempDir(), "hop")
	if err := os.Symlink(filepath.Join(root, ".agents/skills"), hop); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, ".shhh/skills/x")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(hop, path); err != nil {
		t.Fatal(err)
	}
	_, err := Inside(root, []string{".agents/skills", ".shhh/skills"}, path)
	if err == nil || err.Error() != ".shhh/skills/x is a link to "+hop+", outside what trust covers" {
		t.Errorf("err = %v", err)
	}
}

// The sentence carries no control character from the path or the target, and
// a long target is cut.
func TestInsideSentenceIsPlain(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".shhh/skills")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]string{
		"esc\x1b[31m": "/no\x1b[2Jwhere\nnext",
		"long":        "/" + strings.Repeat("a", 1000),
	} {
		path := filepath.Join(dir, name)
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
		_, err := Inside(root, []string{".shhh/skills"}, path)
		if err == nil {
			t.Fatalf("%q loaded", name)
		}
		why := err.Error()
		if strings.ContainsFunc(why, unicode.IsControl) || utf8.RuneCountInString(why) > 300 {
			t.Errorf("sentence = %q", why)
		}
	}
}

// A covered path that is a link is never a landing: its target was digested
// as a string, not as files.
func TestInsideNeverLandsInALinkedCoveredPath(t *testing.T) {
	outside := t.TempDir()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".shhh/skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, ".shhh/agents")); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, ".shhh/skills/a")
	if err := os.Symlink("../agents", path); err != nil {
		t.Fatal(err)
	}
	if into, err := Inside(root, []string{".shhh/agents", ".shhh/skills"}, path); err == nil {
		t.Errorf("landed in %q", into)
	}
}
