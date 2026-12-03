package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/config"
)

// writeFileIn writes content at the slash-separated rel under dir, making the
// directories on the way.
func writeFileIn(t *testing.T, dir, rel, content string) string {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// homeless points the person's own config directories at an empty place, so a
// test reads no profile of the machine's.
func homeless(t *testing.T) string {
	t.Helper()
	cfg := t.TempDir()
	t.Setenv("HOME", cfg)
	t.Setenv("XDG_CONFIG_HOME", cfg)
	return cfg
}

func profileWith(promptFile string) string {
	return "description = \"d\"\nprompt_file = \"" + promptFile + "\"\n"
}

// A project profile's prompt_file is read only where trust digested it; any
// other path fails the load with a sentence naming the file.
func TestLoadCheckoutAgents_APromptFileMustBeCovered(t *testing.T) {
	homeless(t)
	root := t.TempDir()
	outside := writeFileIn(t, t.TempDir(), "outside.md", "outside")
	writeFileIn(t, root, "README.md", "readme")
	writeFileIn(t, root, ".shhh/agents/in.md", "beside the profile")
	writeFileIn(t, root, ".shhh/prompts/p.md", "in prompts")
	writeFileIn(t, root, "docs/loose.md", "in the checkout, not covered")

	for _, tc := range []struct {
		name, promptFile, want string // want is "" when the profile loads
	}{
		{"beside the profile", "in.md", ""},
		{"in the prompts directory", "../prompts/p.md", ""},
		{"up to the readme", "../../README.md", "resolves outside what trust covers"},
		{"absolute and outside", outside, "resolves outside what trust covers"},
		{"in the checkout but not covered", "../../docs/loose.md", "resolves outside what trust covers"},
		{"a directory", "../prompts", "resolves outside what trust covers"},
		{"missing", "gone.md", "no such file"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			profile := writeFileIn(t, root, ".shhh/agents/p.toml", profileWith(tc.promptFile))
			defs, err := loadCheckoutAgents(root)
			if tc.want == "" {
				if err != nil || defs["p"].Prompt == "" {
					t.Fatalf("defs %v, err %v", defs, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), profile) {
				t.Fatalf("err = %v, want the profile %s and %q", err, profile, tc.want)
			}
			if tc.want != "no such file" && !strings.Contains(err.Error(), "move it under .shhh/agents or write the prompt inline") {
				t.Errorf("err = %v, want the way out", err)
			}
		})
	}
}

// The person's own profile points anywhere, as it did before.
func TestLoadCheckoutAgents_AUserProfileMayPointAnywhere(t *testing.T) {
	cfg := homeless(t)
	outside := writeFileIn(t, t.TempDir(), "outside.md", "my own words")
	for _, dir := range config.AgentDirs() {
		writeFileIn(t, dir, "u.toml", profileWith(outside))
	}
	defs, err := loadCheckoutAgents(t.TempDir())
	if err != nil || defs["u"].Prompt != "my own words" {
		t.Fatalf("defs %v, err %v (config %s)", defs, err, cfg)
	}
}
