package cli

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/rfizzle/agentcore/skill"
	"github.com/rfizzle/shhh/internal/covered"
	"github.com/rfizzle/shhh/internal/project"
)

// Where skills are looked for.
//
// Two scopes, each with shhh's own directory and the two cross-client
// conventions. The project scope is the checkout root's three directories
// and nothing below it: those are what trust digests, so a package's own
// would load on an answer about other files. A package that wants skills of
// its own gives itself a .shhh/ directory, which makes it a root.
// See docs/capabilities/skills.md#where-skills-live.

// dirNames are the skill directories looked for under each scope root, in
// precedence order: shhh's own, then the cross-client convention, then the
// directory most existing skills happen to be installed in.
var dirNames = []string{
	filepath.Join(".shhh", "skills"),
	filepath.Join(".agents", "skills"),
	filepath.Join(".claude", "skills"),
}

// draftSkillsDir is where a proposed skill is written under a checkout's
// root: shhh's own project skills directory, the first one the reader
// searches.
func draftSkillsDir(root string) string {
	return filepath.Join(root, dirNames[0])
}

// projectSkillRoots are the project-scope directories of the checkout rooted
// at root.
func projectSkillRoots(root string) []skill.Root {
	out := make([]skill.Root, 0, len(dirNames))
	for _, name := range dirNames {
		out = append(out, skill.Root{Path: filepath.Join(root, name), Scope: skill.ScopeProject})
	}
	return out
}

// belowRoot is a note for each skills directory between cwd and the trust
// root: trust does not digest it, so it is not loaded, and a session that
// loaded the root's skills beside one it silently skipped would leave the
// person asking where it went. A note refuses no kind: the root's skills,
// which trust did digest, load, so a dependency's own skills directory under
// node_modules does not turn them off.
// See docs/capabilities/skills.md#where-skills-live.
func belowRoot(cwd, root string) []project.Refusal {
	var out []project.Refusal
	for dir := cwd; dir != root && strings.HasPrefix(dir, root+string(filepath.Separator)); dir = filepath.Dir(dir) {
		for _, name := range dirNames {
			if _, err := os.Lstat(filepath.Join(dir, name)); err != nil {
				continue
			}
			rel, _ := filepath.Rel(root, filepath.Join(dir, name))
			rel = covered.Plain(filepath.ToSlash(rel))
			out = append(out, project.Refusal{Path: rel,
				Why: rel + " is below the checkout root, which trust does not cover"})
		}
	}
	return out
}

// userSkillRoots are the user-scope directories: native are shhh's own skills
// directories beside the config file (the caller knows the config layout;
// the skill package does not), followed by the cross-client conventions in the
// home directory.
func userSkillRoots(native []string) []skill.Root {
	var out []skill.Root
	for _, d := range native {
		out = append(out, skill.Root{Path: d, Scope: skill.ScopeUser})
	}
	if home, err := os.UserHomeDir(); err == nil {
		out = append(out,
			skill.Root{Path: filepath.Join(home, ".agents", "skills"), Scope: skill.ScopeUser},
			skill.Root{Path: filepath.Join(home, ".claude", "skills"), Scope: skill.ScopeUser},
		)
	}
	return out
}

// skillRoots is the full search order for a session: project first, so a
// checkout's skill shadows a user one of the same name.
//
// projectLoads is the reading's answer about the checkout's skills, and
// without it the project scope is not searched at all. A skill is
// instructions the model follows and files it reads on the strength of them,
// and a clone arrived with whatever it says; the answer is a parameter rather
// than something this package reads, because nothing inside a checkout may
// decide it (docs/capabilities/skills.md#a-skill-cannot-grant-itself-anything).
func skillRoots(root string, native []string, projectLoads bool) []skill.Root {
	if !projectLoads || root == "" {
		return userSkillRoots(native)
	}
	return append(projectSkillRoots(root), userSkillRoots(native)...)
}
