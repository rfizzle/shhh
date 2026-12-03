package cli

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/covered"
	"github.com/rfizzle/shhh/internal/persona"
	"github.com/rfizzle/shhh/internal/project"
)

// maxPromptFile bounds a prompt_file read from a checkout: a prompt is
// instructions, and a file past this is not one.
const maxPromptFile = 1 << 20

// loadCheckoutAgents reads the checkout's profiles and then the person's.
// A prompt_file in a profile from the checkout becomes the words a spawned
// agent is told, so it is read only where trust digested it: a file that
// resolves into a covered path. A profile of the person's own points at any
// file, as it always has.
// See docs/capabilities/subagents.md#a-profile-is-a-file.
func loadCheckoutAgents(t project.Trust) (map[string]config.AgentDefinition, error) {
	return config.LoadAgentsFromWith(func(profile, prompt string) ([]byte, error) {
		return promptReader(t, profile)(prompt)
	}, append([]string{filepath.Join(t.Root, ".shhh", "agents")}, config.AgentDirs()...)...)
}

// loadProfileFile and openProfile read one profile again, after an edit or to
// start one, by the same reader as the first load: a checkout's profile can be
// retargeted by a pull while a session runs.
func loadProfileFile(t project.Trust, path string) (config.AgentDefinition, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return config.AgentDefinition{}, plainErr("agent profile "+path, err)
	}
	return config.ReadAgentFile(path, data, promptReader(t, path))
}

func openProfile(t project.Trust, path string) (*persona.Source, error) {
	return persona.OpenWith(path, promptReader(t, path))
}

// promptReader is the reader for a profile's prompt_file: plain for a profile
// in one of the person's own directories, judged for any other, which is the
// checkout's.
func promptReader(t project.Trust, profile string) func(string) ([]byte, error) {
	if slices.Contains(config.AgentDirs(), filepath.Dir(profile)) {
		return os.ReadFile
	}
	return func(prompt string) ([]byte, error) { return readCoveredPrompt(t, prompt) }
}

// readCoveredPrompt reads a prompt_file that must be a regular file, found
// through no hop that leaves the checkout, inside a covered path whose kind
// loads. Its kind is asked before it is opened, so a pipe or a device is
// never waited on, and the path is judged again against the open handle: a
// link swapped between the judging and the read names a different file and is
// refused rather than read, so the bytes taken are the bytes judged. The read
// is bounded, from the same handle.
func readCoveredPrompt(t project.Trust, prompt string) ([]byte, error) {
	refused := errors.New(covered.Plain(prompt) + " resolves outside what trust covers; move it under .shhh/agents or write the prompt inline")
	judge := func() error {
		at, err := covered.Inside(t.Root, project.ResourceNames(), prompt)
		if err != nil || t.RefusesPath(at) {
			return refused
		}
		return nil
	}
	before, err := os.Stat(prompt)
	if err != nil {
		return nil, plainErr(prompt, err)
	}
	if !before.Mode().IsRegular() || judge() != nil {
		return nil, refused
	}
	f, err := os.Open(prompt)
	if err != nil {
		return nil, plainErr(prompt, err)
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return nil, plainErr(prompt, err)
	}
	if !opened.Mode().IsRegular() || !os.SameFile(opened, before) || judge() != nil {
		return nil, refused
	}
	body, err := io.ReadAll(io.LimitReader(f, maxPromptFile+1))
	if err != nil {
		return nil, plainErr(prompt, err)
	}
	if len(body) > maxPromptFile {
		return nil, errors.New(covered.Plain(prompt) + " is larger than 1 MiB, past what a prompt_file may be")
	}
	return body, nil
}

// plainErr is err said of path with the checkout's own text made plain: a
// file error carries the path it was given, control characters and all.
func plainErr(path string, err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	return errors.New(covered.Plain(path) + ": " + err.Error())
}
