package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/resolve"
	"github.com/rfizzle/shhh/internal/scope"
	"github.com/rfizzle/shhh/internal/scope/mask"
	"github.com/rfizzle/shhh/internal/tools"
)

// The person's deny_extra reaches the readers from the session's assembly
// itself, ahead of everything else it builds. A container session never builds
// the host sandbox policy that also carries it, and a surface whose assembly
// stops part way (this one is given no provider, and ends there) has still
// told the readers by then.
func TestAssembleSession_TheReadersGetDenyExtraWithoutASandboxPolicy(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", filepath.Join(t.TempDir(), "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "config"))
	t.Setenv("SHHH_API_KEY", "test-key")
	t.Cleanup(func() { mask.SetDenyExtra(nil) })
	extra := filepath.Join(t.TempDir(), "private")
	if err := os.MkdirAll(extra, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(extra, "token")
	if err := os.WriteFile(file, []byte("TOKEN-MARKER"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := tools.RefuseSecret(file); err != nil {
		t.Fatalf("before assembly: %v", err)
	}

	cfg := config.Config{}
	cfg.Sandbox.DenyExtra = []string{extra}
	cmd := &cobra.Command{}
	cmd.SetContext(withConfig(t.Context(), cfg))
	session := chatSession{kind: "print", flags: &resolve.Opts{}}
	func() {
		// The assembly may fail or stop for want of a provider; what is under
		// test is only that the readers were told before it did.
		defer func() { _ = recover() }()
		_, _ = assembleSession(cmd, &session, assemblyOpts{
			kind: "print",
			toolset: func(sc *scope.Scope) toolsetOpts {
				return toolsetOpts{scope: sc, sandboxed: true}
			},
			register: func(*cobra.Command, *assembly, *chatSession) error { return nil },
		})
	}()

	if err := tools.RefuseSecret(file); err == nil || !strings.Contains(err.Error(), "deny mask") {
		t.Errorf("RefuseSecret after assembly = %v; want the deny mask's refusal", err)
	}
}
