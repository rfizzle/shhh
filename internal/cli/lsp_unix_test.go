//go:build !windows

package cli

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/trust"
	"github.com/rfizzle/shhh/internal/ui/trustreview"
)

// aServerOnPath puts a stand-in language server on PATH, and only it: the
// test is about whether shhh starts a program, and a real server on the
// machine running it must not decide the answer. The stand-in is never run.
func aServerOnPath(t *testing.T, names ...string) {
	t.Helper()
	dir := t.TempDir()
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
}

// A language server runs what the checkout's build files name, outside the
// containment wrap, so it starts only where the answer to "may a program this
// checkout carries be run" is yes. Every other standing gets no manager, and
// with it none of the navigation tools.
func TestALanguageServerStartsOnlyInATrustedCheckout(t *testing.T) {
	aServerOnPath(t, "gopls")
	rows := []struct {
		name    string
		answer  trust.Trust
		started bool
	}{
		{"no project", trust.Trust{}, false},
		{"untrusted, declares nothing", trust.Trust{Root: "/r"}, false},
		{"untrusted", trust.Trust{Root: "/r", Present: []trust.Kind{trust.KindHooks}}, false},
		{"held", trust.Trust{Root: "/r", Granted: true, Changed: []trust.Kind{trust.KindHooks}}, false},
		{"trusted, a kind refused", trust.Trust{Root: "/r", Granted: true,
			Refusals: []trust.Refusal{{Kind: trust.KindSkills, Path: ".shhh/skills/x", Why: "not a regular file"}}}, true},
		{"trusted", trust.Trust{Root: "/r", Granted: true}, true},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			withProjectTrust(t, row.answer)
			ts, withheld := openLSP(config.Config{})
			if !row.started {
				if ts != nil || !slices.Equal(withheld, []string{"gopls"}) {
					t.Fatalf("toolset %v, withheld %v: an untrusted checkout's language server would start", ts, withheld)
				}
				return
			}
			if ts == nil || withheld != nil {
				t.Fatalf("toolset %v, withheld %v: a trusted checkout got no language server", ts, withheld)
			}
			defer ts.Close()
			for _, s := range ts.Manager.States() {
				if s.Running || s.Err != "" {
					t.Errorf("%s was started by building the toolset: %+v", s.Name, s)
				}
			}
			var disabled config.Config
			disabled.LSP.Disabled = true
			if off, none := openLSP(disabled); off != nil || none != nil {
				t.Errorf("a disabled integration returned %v, %v", off, none)
			}
		})
	}
}

// A machine with no server on PATH has nothing to withhold and says nothing.
func TestNoLanguageServerOnPathIsNothingWithheld(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	withProjectTrust(t, trust.Trust{Root: "/r"})
	if ts, withheld := openLSP(config.Config{}); ts != nil || withheld != nil {
		t.Fatalf("toolset %v, withheld %v", ts, withheld)
	}
}

// An accept at the door is trust given before the session is assembled, so
// the session built from the old answer, which had no language server, is
// built again from the new one: a checkout the person just trusted has its
// server for the whole session, not from the next.
func TestAnAcceptAtTheDoorStartsTheLanguageServer(t *testing.T) {
	aServerOnPath(t, "gopls")
	anUntrustedCheckout(t)
	cmd := aDoorCommand(t)
	session := chatSession{kind: "code"}
	session.lsp, session.lspWithheld = openSessionLSP(cmd.Context())
	if session.lsp != nil || !slices.Equal(session.lspWithheld, []string{"gopls"}) {
		t.Fatalf("an untrusted checkout was given a language server: %v, %v", session.lsp, session.lspWithheld)
	}
	atATerminal(t, true)
	answering(t, trustreview.Accept, nil, nil)
	must(t, reviewTrust(cmd, &session))
	if session.lsp == nil || session.lspWithheld != nil {
		t.Fatalf("the accepted checkout has no language server: %v, %v", session.lsp, session.lspWithheld)
	}
	defer session.lsp.Close()
	for _, s := range session.lsp.Manager.States() {
		if s.Running {
			t.Errorf("%s was started by the accept", s.Name)
		}
	}
}

// Never lifted by --disposable: it lifts approvals inside containment and
// never touches trust, and the language server runs on the host outside the
// wrap. The gate reads trust alone, so a disposable run's session in an
// untrusted checkout is built with no server whatever the run's flags and
// settings say.
func TestDisposable_NeverLifted_TheLanguageServerGate(t *testing.T) {
	aServerOnPath(t, "gopls")
	withProjectTrust(t, trust.Trust{Root: "/r"})
	if !onOpts.disposable {
		t.Fatal("the fixture's options are not disposable")
	}
	var cfg config.Config
	cfg.Behavior.DefaultMode = "auto"
	if ts, withheld := openLSP(cfg); ts != nil || !slices.Equal(withheld, []string{"gopls"}) {
		t.Fatalf("a disposable run's checkout got a language server: %v, %v", ts, withheld)
	}
}
