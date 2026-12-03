package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/radius"
	"github.com/rfizzle/shhh/internal/sandbox"
	"github.com/rfizzle/shhh/internal/tools"
)

// What lifts and what never does is the permission package's
// (permission.UnattendedSafety, permission.DisposableHost); this file only
// refuses the flag where it cannot be honoured and hands the one value on.
// See docs/capabilities/headless.md#a-throwaway-machine-can-be-said-so.

// disposableRefusal refuses --disposable before a provider is resolved,
// where it cannot be honoured. detect is the containment probe, asked only
// once every other reason has been read.
func disposableRefusal(cfg config.Config, headless bool, opts printOpts, requireSandbox bool, detect func() sandbox.Availability) error {
	if !opts.disposable {
		return nil
	}
	return permission.DisposableHost{
		Print:          headless,
		Answered:       opts.answered(),
		Sandbox:        opts.sandbox,
		RequireSandbox: requireSandbox || cfg.SandboxRequired(),
		FromSession:    fromSession(),
		Contained: func() string {
			if avail := detect(); avail.OK {
				return avail.Mechanism
			}
			return ""
		},
	}.Refusal()
}

// disposableReach is the first path a disposable run's command writes or
// deletes under shhh's own files or the deny mask, or "". The run's scope
// holds the root, so the scope check no longer keeps a command off shhh's
// configuration and records; this keeps it off them the way the editor is
// kept off them (tools.RefuseSecret), whatever the scope says.
func disposableReach(command string) string {
	home, _ := os.UserHomeDir()
	for _, p := range radius.WritePaths(command) {
		if home != "" && (p == "~" || strings.HasPrefix(p, "~/")) {
			p = filepath.Join(home, p[1:])
		}
		if tools.RefuseSecret(p) != nil {
			return p
		}
	}
	return ""
}

// disposableNotice is the run's first line on stderr under --disposable: the
// setting changes what is refused, so whoever reads the log is told before
// anything else is.
func disposableNotice(w io.Writer, opts printOpts) {
	if opts.disposable {
		fmt.Fprintln(w, "» disposable: this machine is treated as a throwaway container — the working scope is the whole filesystem "+
			"and commands the safety rules flag are answered by the run's flags; the deny mask, what trust covers, "+
			"`shhh trust` and a force push stay refused")
	}
}

// disposableDirs is the directories a run adds to its working scope: the
// ones it was given, and under --disposable the filesystem root, granted the
// way a person's --add-dir / is.
func disposableDirs(dirs []string, opts printOpts) []string {
	if !opts.disposable {
		return dirs
	}
	return append(append([]string(nil), dirs...), string(filepath.Separator))
}

// printRedirects is a run's memory of the commands it answered with the
// editor. A disposable run has none, so an edit written as a command runs the
// first time it is sent.
func printRedirects(opts printOpts, workspace string, round func() int) *permission.Redirects {
	if opts.disposable {
		return nil
	}
	return permission.NewRedirects(workspace, round)
}
