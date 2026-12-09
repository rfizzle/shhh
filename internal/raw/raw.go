package raw

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/prompt"
	"github.com/rfizzle/shhh/internal/shell"
	"github.com/rfizzle/shhh/internal/ui"
)

type Opts struct {
	Provider          llm.Provider
	Model             string
	Prompt            string
	SystemPromptExtra string
	// Shell, when set, is the shell the prompt names in place of the one
	// detected. It exists so a caller that has to be the same on every machine
	// (the eval suite) can say which shell it asked for; shhh cmd leaves it
	// empty and gets the user's own.
	Shell  string
	Stdout io.Writer
	Stderr io.Writer
	// Retry, when set, waits out a busy provider and asks again. Nil asks
	// once, which is what the eval suite wants: a measurement that quietly
	// retried would not be measuring the model's first answer.
	Retry *Retry
}

// SystemPrompt is the prompt a raw run goes out under. It is exported so a
// caller can fingerprint what it ran under without rebuilding it: two
// constructions of one prompt drift apart, and a drifted fingerprint splits
// a cohort that never changed.
func SystemPrompt(info shell.Info, extra string) string {
	return prompt.Build(info, extra)
}

// Generate puts the prompt to the model and returns the answer as it would be
// printed: fences stripped and trimmed. It is the whole of a raw run but the
// printing, so the shell widget and the eval suite ask through one function
// and cannot drift apart.
func Generate(ctx context.Context, opts Opts) (string, error) {
	info := shell.Detect()
	if opts.Shell != "" {
		info.Shell = opts.Shell
	}
	sysPrompt := SystemPrompt(info, opts.SystemPromptExtra)

	messages := []llm.Message{
		{Role: llm.RoleSystem, Content: sysPrompt},
		{Role: llm.RoleUser, Content: opts.Prompt},
	}

	compOpts := llm.CompletionOpts{Model: opts.Model}

	ask := func() (string, error) {
		events, err := opts.Provider.StreamCompletion(ctx, messages, compOpts)
		if err != nil {
			return "", err
		}

		var output strings.Builder
		for ev := range events {
			if ev.Err != nil {
				return "", ev.Err
			}
			if ev.Done {
				break
			}
			output.WriteString(ev.Token)
		}
		return strings.TrimSpace(ui.StripFences(output.String())), nil
	}
	if opts.Retry == nil {
		return ask()
	}
	// Nothing has been printed when a request fails: the answer is returned
	// whole, so asking again cannot repeat a word the person has seen.
	var result string
	err := opts.Retry.Do(ctx, func() (err error) {
		result, err = ask()
		return err
	})
	return result, err
}

// Run is Generate with the answer printed on a line of its own.
func Run(ctx context.Context, opts Opts) error {
	result, err := Generate(ctx, opts)
	if err != nil {
		return err
	}
	fmt.Fprintln(opts.Stdout, result)
	return nil
}
