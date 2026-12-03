//go:build !windows

package covered

import (
	"os"
	"path/filepath"
	"testing"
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
