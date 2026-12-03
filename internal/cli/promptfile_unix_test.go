//go:build !windows

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// A link under the profile directory is judged by where it lands: outside the
// checkout it refuses, and onto a covered file it loads.
func TestLoadCheckoutAgents_ALinkedPromptFileLandsInsideOrIsRefused(t *testing.T) {
	homeless(t)
	root := t.TempDir()
	outside := writeFileIn(t, t.TempDir(), "secret.md", "outside")
	writeFileIn(t, root, ".shhh/prompts/p.md", "in prompts")
	writeFileIn(t, root, "docs/loose.md", "in the checkout, not covered")
	if err := os.MkdirAll(filepath.Join(root, ".shhh/agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{
		".shhh/agents/out.md":   outside,
		".shhh/agents/loose.md": "../../docs/loose.md",
		".shhh/agents/in.md":    "../prompts/p.md",
		".shhh/agents/dir":      filepath.Dir(outside),
	} {
		if err := os.Symlink(target, filepath.Join(root, filepath.FromSlash(link))); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		promptFile string
		loads      bool
	}{
		{"in.md", true},
		{"out.md", false},
		{"loose.md", false},
		{"dir/secret.md", false},
	} {
		t.Run(tc.promptFile, func(t *testing.T) {
			writeFileIn(t, root, ".shhh/agents/p.toml", profileWith(tc.promptFile))
			defs, err := loadCheckoutAgents(trustFor(root))
			switch {
			case tc.loads && (err != nil || defs["p"].Prompt != "in prompts"):
				t.Fatalf("defs %v, err %v", defs, err)
			case !tc.loads && (err == nil || !strings.Contains(err.Error(), "resolves outside what trust covers")):
				t.Fatalf("err = %v, want the sentence", err)
			}
		})
	}
}

// A pipe named as a prompt is refused without being opened, which would wait
// on a writer that never comes.
func TestLoadCheckoutAgents_APipeIsNotAPrompt(t *testing.T) {
	homeless(t)
	root := t.TempDir()
	writeFileIn(t, root, ".shhh/agents/p.toml", profileWith("pipe"))
	if err := syscall.Mkfifo(filepath.Join(root, ".shhh/agents/pipe"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadCheckoutAgents(trustFor(root)); err == nil || !strings.Contains(err.Error(), "resolves outside what trust covers") {
		t.Fatalf("err = %v, want the sentence", err)
	}
}
