package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/project"
)

// trustFor is the answer for a trusted checkout at root with the kinds
// named refused.
func trustFor(root string, refused ...project.Kind) project.Trust {
	t := project.Trust{Root: root, Granted: true}
	for _, k := range refused {
		t.Refusals = append(t.Refusals, project.Refusal{Kind: k, Why: "refused for the test"})
	}
	return t
}

// A prompt_file that lands in a kind the reading refuses was never digested
// there, so it is not read, though the path is a covered one.
func TestLoadCheckoutAgents_APromptFileInARefusedKindIsNotRead(t *testing.T) {
	homeless(t)
	root := t.TempDir()
	writeFileIn(t, root, ".shhh/skills/w/notes.md", "past the cap")
	writeFileIn(t, root, ".shhh/agents/p.toml", profileWith("../skills/w/notes.md"))
	if _, err := loadCheckoutAgents(trustFor(root)); err != nil {
		t.Fatalf("with nothing refused: %v", err)
	}
	_, err := loadCheckoutAgents(trustFor(root, project.KindSkills))
	if err == nil || !strings.Contains(err.Error(), "resolves outside what trust covers") {
		t.Fatalf("err = %v, want the sentence", err)
	}
}

// A project profile read again after an edit, or opened for one, is judged as
// it is at the start; the person's own is not.
func TestProfileReaders_JudgeAProjectProfileOnReloadAndOpen(t *testing.T) {
	homeless(t)
	root := t.TempDir()
	outside := writeFileIn(t, t.TempDir(), "outside.md", "elsewhere")
	mine := writeFileIn(t, config.AgentDirs()[0], "u.toml", profileWith(outside))
	theirs := writeFileIn(t, root, ".shhh/agents/p.toml", profileWith(outside))
	tr := trustFor(root)
	if _, err := loadProfileFile(tr, theirs); err == nil || !strings.Contains(err.Error(), "resolves outside what trust covers") {
		t.Errorf("reload of a project profile: %v", err)
	}
	if _, err := openProfile(tr, theirs); err == nil || !strings.Contains(err.Error(), "resolves outside what trust covers") {
		t.Errorf("open of a project profile: %v", err)
	}
	if def, err := loadProfileFile(tr, mine); err != nil || def.Prompt != "elsewhere" {
		t.Errorf("reload of a user profile: %v", err)
	}
	if src, err := openProfile(tr, mine); err != nil || string(src.PromptRaw) != "elsewhere" {
		t.Errorf("open of a user profile: %v", err)
	}
}

// The error for a prompt_file that is missing carries the checkout's path
// with its control characters taken out.
func TestLoadCheckoutAgents_AMissingPathIsStatedPlain(t *testing.T) {
	homeless(t)
	root := t.TempDir()
	writeFileIn(t, root, ".shhh/agents/p.toml", profileWith(`gone\u001b[31m.md`))
	_, err := loadCheckoutAgents(trustFor(root))
	if err == nil || strings.ContainsRune(err.Error(), 0x1b) || !strings.Contains(err.Error(), "no such file") {
		t.Fatalf("err = %q", err)
	}
}

// A prompt past a mebibyte is refused, with the bound in the sentence.
func TestLoadCheckoutAgents_APromptPastTheBoundIsRefused(t *testing.T) {
	homeless(t)
	root := t.TempDir()
	writeFileIn(t, root, ".shhh/agents/p.toml", profileWith("big.md"))
	big := writeFileIn(t, root, ".shhh/agents/big.md", strings.Repeat("a", 1<<20))
	if _, err := loadCheckoutAgents(trustFor(root)); err != nil {
		t.Fatalf("at the bound: %v", err)
	}
	if err := os.WriteFile(big, []byte(strings.Repeat("a", 1<<20+1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadCheckoutAgents(trustFor(root)); err == nil || !strings.Contains(err.Error(), "1 MiB") {
		t.Fatalf("err = %v, want the bound", err)
	}
}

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
			defs, err := loadCheckoutAgents(trustFor(root))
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
	defs, err := loadCheckoutAgents(trustFor(t.TempDir()))
	if err != nil || defs["u"].Prompt != "my own words" {
		t.Fatalf("defs %v, err %v (config %s)", defs, err, cfg)
	}
}
