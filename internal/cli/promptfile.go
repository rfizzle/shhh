package cli

import (
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/covered"
	"github.com/rfizzle/shhh/internal/project"
)

// loadCheckoutAgents reads the checkout's profiles and then the person's.
// A prompt_file in a profile from the checkout becomes the words a spawned
// agent is told, so it is read only where trust digested it: a file that
// resolves into a covered path. A profile of the person's own points at any
// file, as it always has.
// See docs/capabilities/subagents.md#a-profile-is-a-file.
func loadCheckoutAgents(root string) (map[string]config.AgentDefinition, error) {
	dir := filepath.Join(root, ".shhh", "agents")
	return config.LoadAgentsFromWith(func(profile, prompt string) ([]byte, error) {
		if filepath.Dir(profile) != dir {
			return os.ReadFile(prompt)
		}
		return readCoveredPrompt(root, prompt)
	}, append([]string{dir}, config.AgentDirs()...)...)
}

// readCoveredPrompt reads a prompt_file that must be a regular file, found
// through no hop that leaves the checkout, inside a covered path. Its kind is
// asked before it is opened, so a pipe or a device is never waited on, and
// the path is judged again against the open handle: a link swapped between
// the judging and the read names a different file and is refused rather than
// read, so the bytes taken are the bytes judged.
func readCoveredPrompt(root, prompt string) ([]byte, error) {
	refused := errors.New(covered.Plain(prompt) + " resolves outside what trust covers; move it under .shhh/agents or write the prompt inline")
	before, err := os.Stat(prompt)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, refused
	}
	if _, err := covered.Inside(root, project.ResourceNames(), prompt); err != nil {
		return nil, refused
	}
	f, err := os.Open(prompt)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(opened, before) {
		return nil, refused
	}
	if _, err := covered.Inside(root, project.ResourceNames(), prompt); err != nil {
		return nil, refused
	}
	return io.ReadAll(f)
}
