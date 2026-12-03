package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/sandbox"
)

// What lifts and what never does is the permission package's and the
// standing rules' (permission.UnattendedSafety, approval.Router.Disposable);
// this file only refuses the flag where it cannot be honoured.
// See docs/capabilities/headless.md#a-throwaway-machine-can-be-said-so.

// disposableStart says a disposable run's setting on its first stderr line
// and adds the filesystem root to its scope, the way a person's --add-dir /
// is; any other run's directories come back as they were.
func disposableStart(dirs []string, opts printOpts) []string {
	if !opts.disposable {
		return dirs
	}
	fmt.Fprintln(os.Stderr, permission.DisposableNotice)
	return append(dirs, string(filepath.Separator))
}

// printRedirects is a print run's memory of the commands it answered with
// the editor; a disposable run has none.
func printRedirects(opts printOpts, round func() int) *permission.Redirects {
	if opts.disposable {
		return nil
	}
	return permission.NewRedirects(workingDir(), round)
}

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
