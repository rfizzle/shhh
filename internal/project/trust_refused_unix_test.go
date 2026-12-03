//go:build !windows

package project

import (
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"
)

// link puts a symbolic link at rel under root, pointing at target as given.
func link(t *testing.T, root, rel, target string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

// A link under a covered path loads only where it lands inside another
// covered path that is not itself a link: what it reads is then digested
// under its own name. Any other link refuses its whole kind, and nothing
// else: the rest of the checkout loads.
func TestALinkLoadsOnlyIntoWhatTrustCovers(t *testing.T) {
	outside := t.TempDir()
	write(t, outside, "a/SKILL.md", "---\nname: a\n---\n")
	for _, tc := range []struct {
		name   string
		links  map[string]string
		refuse []Refusal
	}{
		{"this repository's own link", map[string]string{".claude/skills": "../.agents/skills"}, nil},
		{"an entry into another covered path", map[string]string{".shhh/skills/w": "../../.agents/skills/w"}, nil},
		{"out of the checkout", map[string]string{".shhh/skills/x": outside},
			[]Refusal{{KindSkills, ".shhh/skills/x", ".shhh/skills/x is a link to " + outside + ", outside what trust covers"}}},
		{"a covered path itself, out", map[string]string{".shhh/agents": outside},
			[]Refusal{{KindAgents, ".shhh/agents", ".shhh/agents is a link to " + outside + ", outside what trust covers"}}},
		{"inside the checkout, outside what trust covers", map[string]string{".shhh/prompts/p.md": "../../README.md"},
			[]Refusal{{KindPrompts, ".shhh/prompts/p.md", ".shhh/prompts/p.md is a link to ../../README.md, outside what trust covers"}}},
		{"dangling", map[string]string{".shhh/skills/gone": "../nowhere"},
			[]Refusal{{KindSkills, ".shhh/skills/gone", ".shhh/skills/gone is a link to ../nowhere, which is not there"}}},
		{"into a covered path that is a link", map[string]string{".claude/skills": outside, ".shhh/skills/c": "../../.claude/skills"},
			[]Refusal{
				{KindSkills, ".shhh/skills/c", ".shhh/skills/c is a link to ../../.claude/skills, outside what trust covers"},
				{KindSkills, ".claude/skills", ".claude/skills is a link to " + outside + ", outside what trust covers"},
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			write(t, root, "README.md", "hi")
			write(t, root, ".agents/skills/w/SKILL.md", "---\nname: w\n---\n")
			write(t, root, ".shhh/quality.json", `{"suites":{}}`)
			write(t, root, ".shhh/prompts/q.md", "q")
			for rel, target := range tc.links {
				link(t, root, rel, target)
			}
			tr := trusted(root)
			if !tr.Allows() || !tr.Loads(KindGate) {
				t.Fatalf("the rest of the checkout does not load: %+v", tr)
			}
			if !slices.Equal(tr.Refusals, tc.refuse) {
				t.Errorf("refusals = %+v\nwant %+v", tr.Refusals, tc.refuse)
			}
			for _, k := range []Kind{KindSkills, KindAgents, KindPrompts} {
				refused := slices.ContainsFunc(tc.refuse, func(r Refusal) bool { return r.Kind == k })
				if tr.Loads(k) == refused {
					t.Errorf("%s loads = %v", k, !refused)
				}
			}
		})
	}
}

// A link that lands in a covered path loads, but not past a refusal there:
// following it reads the other kind's files, so a kind that does not load
// does not load through a link either.
func TestALinkIntoARefusedKindIsRefused(t *testing.T) {
	root := t.TempDir()
	write(t, root, ".shhh/agents/d/x.toml", "x")
	link(t, root, ".shhh/agents/d/SKILL.md", "/etc/hosts")
	link(t, root, ".shhh/skills/d", "../agents/d")
	tr := trusted(root)
	if tr.Loads(KindSkills) || tr.Loads(KindAgents) {
		t.Fatalf("refused = %v, refusals = %+v", tr.Refused(), tr.Refusals)
	}
	if !slices.Equal(tr.Refused(), []Kind{KindSkills, KindAgents}) {
		t.Errorf("refused = %v", tr.Refused())
	}
}

// A link's digest is its target string, so a landing that becomes refused
// while a session runs moves no digest of the kind that holds the link: the
// kind re-read mid-session is held all the same.
func TestALandingRefusedMidSessionHoldsTheKind(t *testing.T) {
	root := t.TempDir()
	write(t, root, ".shhh/agents/d/SKILL.md", "---\nname: d\n---\n")
	link(t, root, ".shhh/skills/d", "../agents/d")
	tr := trusted(root)
	if !tr.Loads(KindSkills) || !tr.KindUnchanged(KindSkills) {
		t.Fatalf("refusals = %+v", tr.Refusals)
	}
	if err := os.Remove(filepath.Join(root, ".shhh/agents/d/SKILL.md")); err != nil {
		t.Fatal(err)
	}
	link(t, root, ".shhh/agents/d/SKILL.md", "/etc/hosts")
	if tr.KindUnchanged(KindSkills) {
		t.Error("a skill read through a link into a refused kind is accepted mid-session")
	}
}

// A pipe under a covered path is digested as what it is and never opened:
// opening one waits for a writer the checkout controls. Its kind does not
// load.
func TestAPipeIsDigestedNotOpened(t *testing.T) {
	root := t.TempDir()
	write(t, root, ".shhh/prompts/a.md", "a")
	if err := syscall.Mkfifo(filepath.Join(root, ".shhh/prompts/p.md"), 0o644); err != nil {
		t.Skip("no fifo here:", err)
	}
	done := make(chan Trust, 1)
	go func() { done <- trusted(root) }()
	select {
	case tr := <-done:
		want := []Refusal{{KindPrompts, ".shhh/prompts/p.md", ".shhh/prompts/p.md is not a regular file"}}
		if !slices.Equal(tr.Refusals, want) || tr.Loads(KindPrompts) || !tr.Allows() {
			t.Errorf("refusals = %+v", tr.Refusals)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the walk waited on the pipe")
	}
}

// The recorded tree with this repository's own link digests as the code
// before the link rule did: the link is still the link's target string.
func TestARecordedAnswerStillAllowsTheSkillsLink(t *testing.T) {
	root := recordedTree(t)
	if err := os.RemoveAll(filepath.Join(root, ".claude")); err != nil {
		t.Fatal(err)
	}
	link(t, root, ".claude/skills", "../.agents/skills")
	recorded := map[string]string{}
	for k, v := range recordedDigests {
		recorded[k] = v
	}
	recorded[".claude/skills"] = "a90a033ef52ddead3d42a6417da45d2f"
	recorded["skills"] = "5e290ed697fc23fd11c01e49a7c194a2"
	tr := ReadTrust(root, store{root: recorded})
	if got := tr.DigestNames(); got[".claude/skills"] != recorded[".claude/skills"] || got["skills"] != recorded["skills"] {
		t.Fatalf("the link's digests moved: %q %q", got[".claude/skills"], got["skills"])
	}
	if !tr.Allows() || !tr.Loads(KindSkills) || len(tr.Refusals) != 0 {
		t.Fatalf("recorded answer = %+v", tr)
	}
}
