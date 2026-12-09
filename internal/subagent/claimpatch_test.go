package subagent

import (
	"context"
	"strings"
	"testing"

	"github.com/rfizzle/agentcore/meter"
	wtree "github.com/rfizzle/shhh/internal/subagent/worktree"
)

// outsideWarning is the part of the card's warning that names the files.
const outsideWarning = "outside the paths it claimed"

// writerAsk runs one scripted writer spawned with args and answers with the
// patch card it puts up, left unanswered for the test to read and decline.
func writerAsk(t *testing.T, repo string, gen Regenerator, args string, write func(root string)) *Ask {
	t.Helper()
	sup := New(context.Background(), Options{Root: repo, Generators: gen, NewEnv: mergeFactory(map[string]mergeWriter{
		"writer-1": {write: write},
	})})
	t.Cleanup(sup.Close)
	execTool(t, sup, SpawnToolName, args)
	ask := nextPatchAsk(t, sup, "writer-1", nil)
	t.Cleanup(func() { ask.Respond(false) })
	return ask
}

// A writer that claimed one directory and whose patch also changes a file
// outside it puts the patch to the person with a warning naming that file,
// and only that file: the claim is checked where the patch is put, not where
// the file is written.
func TestAPatchOutsideTheClaimIsWarnedOf(t *testing.T) {
	repo := mergeRepo(t)
	ask := writerAsk(t, repo, nil, `{"role":"writer","task":"t","paths":["pkg/**"]}`, func(root string) {
		put(root, "pkg/in.go", "package pkg\n")
		put(root, "main.go", ours(mergeBase))
	})
	if len(ask.Warnings) != 1 || !strings.Contains(ask.Warnings[0], outsideWarning) ||
		!strings.Contains(ask.Warnings[0], "main.go") || strings.Contains(ask.Warnings[0], "pkg/in.go") {
		t.Fatalf("the card should warn of main.go alone, got %q", ask.Warnings)
	}
}

// A patch wholly inside the claim, and a writer that claimed nothing, carry
// no warning: an unclaimed writer is unknown, not out of bounds.
func TestAPatchInsideTheClaimOrWithoutOneIsNotWarnedOf(t *testing.T) {
	for name, args := range map[string]string{
		"inside":  `{"role":"writer","task":"t","paths":["main.go"]}`,
		"a glob":  `{"role":"writer","task":"t","paths":["*.go"]}`,
		"no path": `{"role":"writer","task":"t"}`,
	} {
		t.Run(name, func(t *testing.T) {
			repo := mergeRepo(t)
			ask := writerAsk(t, repo, nil, args, func(root string) { put(root, "main.go", ours(mergeBase)) })
			if len(ask.Warnings) != 0 {
				t.Fatalf("the card should carry no warning, got %q", ask.Warnings)
			}
		})
	}
}

// A file the landing regenerates is the generator's and not the writer's, so
// it is not held against the claim.
func TestAGeneratedFileOutsideTheClaimIsNotWarnedOf(t *testing.T) {
	repo := sumRepo(t)
	gen := &sumGenerator{declared: true}
	ask := writerAsk(t, repo, gen, `{"role":"writer","task":"t","paths":["a.txt"]}`, func(root string) {
		put(root, "a.txt", "2")
		writeSum(root)
	})
	if len(ask.Warnings) != 0 {
		t.Fatalf("a regenerated file should not be warned of, got %q", ask.Warnings)
	}
}

// A patch kept from a writer and reviewed from its row is checked the same way.
func TestAKeptPatchOutsideTheClaimIsWarnedOf(t *testing.T) {
	repo := sumRepo(t)
	h, err := wtree.AddWorktreeContext(context.Background(), repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	put(h.Root, "a.txt", "2")
	put(h.Root, "b.txt", "3")
	patch, err := wtree.WorktreePatch(h.Dir)
	if err != nil {
		t.Fatal(err)
	}
	sup := New(context.Background(), Options{Root: repo, NewEnv: mergeFactory(nil)})
	t.Cleanup(sup.Close)
	drainEvents(t, sup)
	c := &child{name: "writer-9", role: RoleWriter, profile: BuiltinProfiles()[RoleWriter], worktree: h.Dir, repoTop: repo,
		paths: []string{"a.txt"}, done: make(chan struct{}), state: StateDone, spend: meter.New(nil)}
	c.keepWriterPatch(patch, nil)
	wtree.RemoveWorktree(h.RepoTop, h.Dir)
	sup.mu.Lock()
	sup.children = append(sup.children, c)
	sup.byName[c.name] = c
	sup.mu.Unlock()

	ask, err := sup.ReviewKept("writer-9")
	if err != nil {
		t.Fatal(err)
	}
	if len(ask.Warnings) != 1 || !strings.Contains(ask.Warnings[0], outsideWarning) || !strings.Contains(ask.Warnings[0], "b.txt") ||
		strings.Contains(ask.Warnings[0], "a.txt") {
		t.Fatalf("the kept patch's card should warn of b.txt alone, got %q", ask.Warnings)
	}
	ask.Respond(false)
}
