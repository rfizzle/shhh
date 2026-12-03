package cli

import (
	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/sandbox"
)

// What lifts and what never does is the permission package's and the
// standing rules' (permission.UnattendedSafety, approval.Router.Disposable);
// this file only refuses the flag where it cannot be honoured.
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
