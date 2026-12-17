package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rfizzle/agentcore/skill"
	"github.com/rfizzle/shhh/internal/project"
	"github.com/rfizzle/shhh/internal/trust"
)

// refusedSkills is a trusted checkout whose skills the reading refused.
func refusedSkills(root string) trust.Trust {
	return trust.Trust{Root: root, Granted: true, Present: []trust.Kind{trust.KindSkills, trust.KindGate},
		Refusals: []trust.Refusal{{Kind: trust.KindSkills, Path: ".shhh/skills/x",
			Why: ".shhh/skills/x is a link to /etc, outside what trust covers"}}}
}

// A refused kind is named in the same sentence on every surface a session
// without a screen has — the line before it starts, the doctor and the model's
// block — and the rest of the checkout loads.
func TestARefusedKindIsNamedOnEverySurface(t *testing.T) {
	tr := refusedSkills("/repo")
	why := ".shhh/skills/x is a link to /etc, outside what trust covers"
	withProjectTrust(t, tr)
	if got := trustStartupNote(nil); got != "trust: skills not loaded — "+why {
		t.Errorf("note = %q", got)
	}
	f := doctorTrust(tr, true, nil)
	if f.Outcome != "not loaded" || f.Consequence != why || f.Apply != nil || f.Subject != "trusted · skills not loaded" {
		t.Errorf("doctor = %+v", f)
	}
	block := trustPromptBlock(tr, false, nil)
	for _, want := range []string{"declares skills that this session did not load, because trust cannot cover .shhh/skills/x among its skills" +
		", and such a file does not load until it is a regular file inside what trust covers"} {
		if !strings.Contains(block, want) {
			t.Errorf("the block lacks %q:\n%s", want, block)
		}
	}
	if strings.Contains(block, "has not trusted") || strings.Contains(block, "ordinary commands") || strings.Contains(block, "/etc") {
		t.Errorf("the block misstates what was held back:\n%s", block)
	}
	// Held or untrusted, nothing loads anyway, and the refusal is not the news.
	tr.Granted = false
	if names, _, _ := notLoaded(tr); names != nil || doctorTrust(tr, true, nil).Outcome != "untrusted" {
		t.Error("an untrusted checkout reported a refusal")
	}
}

// A checkout whose skills are refused passes no project root to the skill
// loader; the person's own are still searched.
func TestSkillRootsPassNoProjectRootWhenRefused(t *testing.T) {
	root := t.TempDir()
	withProjectTrust(t, refusedSkills(root))
	t.Setenv("HOME", t.TempDir())
	cat := loadSkills()
	for _, s := range cat.Skills {
		if s.Scope == skill.ScopeProject {
			t.Errorf("a refused kind loaded %s", s.Name)
		}
	}
	if roots := skillRoots(root, nil, refusedSkills(root).Loads(trust.KindSkills)); len(roots) == 0 || roots[0].Scope == skill.ScopeProject {
		t.Errorf("roots = %+v", roots)
	}
}

// Agent profiles are read from the trust root, the directory the answer
// digested: a package with its own .shhh/ below the repository root is the
// one read, not the repository's.
func TestProfilesAreReadFromTheTrustRoot(t *testing.T) {
	repo := agentsProject(t)
	pkg := filepath.Join(repo, "pkg")
	must(t, os.MkdirAll(filepath.Join(pkg, ".shhh", "agents"), 0o755))
	must(t, os.WriteFile(filepath.Join(pkg, ".shhh", "agents", "pkgrole.toml"),
		[]byte("description = \"the package's own\"\nprompt = \"Read.\"\n"), 0o644))
	if got := project.Root(pkg); got != pkg {
		t.Fatalf("root = %s", got)
	}
	withProjectTrust(t, trust.Trust{Root: pkg, Granted: true, Present: []trust.Kind{trust.KindAgents}})
	profiles, err := loadAgentProfilesIn(pkg, true)
	if err != nil {
		t.Fatal(err)
	}
	defs := profiles.defs()
	if _, ok := defs["pkgrole"]; !ok {
		t.Error("the trust root's profile was not read")
	}
	if _, ok := defs["auditor"]; ok {
		t.Error("the repository's profile, which this answer did not digest, was read")
	}
}
