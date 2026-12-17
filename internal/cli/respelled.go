package cli

import (
	"fmt"
	"io"
	"os"
	"sync"

	"github.com/mattn/go-isatty"
	"github.com/rfizzle/shhh/internal/config"
	"github.com/spf13/cobra"
)

// A settings file that still spells a renamed key the old way loads, and the
// start says so once: on stderr, to a person at a terminal, before anything
// takes the screen. It is never written where a script reads — a headless
// run's stderr is a log nobody tails, and the record of one is what a
// pipeline parses — and it is never put in the conversation: the model is
// not told, because nothing about the work changed. The doctor lists the same
// keys on its config row, which is the place to read them again
// (docs/capabilities/configuration.md#a-renamed-key-keeps-working).
var respelledTold struct {
	mu   sync.Mutex
	told map[string]bool
}

// sayRespelled writes the notice for each renamed key a file spells the old
// way that this process has not already said, to w, when the command is one a
// person is sitting at.
func sayRespelled(cmd *cobra.Command, w io.Writer, terminal bool) {
	if !terminal || headlessCommand(cmd) || cmd.Annotations[ownsConfigError] != "" {
		return
	}
	respelledTold.mu.Lock()
	defer respelledTold.mu.Unlock()
	if respelledTold.told == nil {
		respelledTold.told = map[string]bool{}
	}
	for _, r := range config.RespelledKeys() {
		id := r.Path + "\x00" + r.From
		if respelledTold.told[id] {
			continue
		}
		respelledTold.told[id] = true
		fmt.Fprintln(w, "shhh: "+r.Notice())
	}
}

// headlessCommand says the command runs with nobody at the screen: `-p` on
// the chat and the coding agent, the protocol server, and the backlog runner.
func headlessCommand(cmd *cobra.Command) bool {
	if cmd.Name() == "serve" {
		return true
	}
	if cmd.Name() == "run" && cmd.Parent() != nil && cmd.Parent().Name() == "todo" {
		return true
	}
	if f := cmd.Flags().Lookup("print"); f != nil && f.Value.String() == "true" {
		return true
	}
	return false
}

func stderrIsTerminal() bool {
	return isatty.IsTerminal(os.Stderr.Fd()) || isatty.IsCygwinTerminal(os.Stderr.Fd())
}
