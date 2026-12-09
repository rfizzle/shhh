package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/scope"
	"github.com/rfizzle/shhh/internal/scope/mask"
	"github.com/rfizzle/shhh/internal/tools"
)

func testScope(t *testing.T, root string) *scope.Scope {
	t.Helper()
	sc, problems := scope.New(root)
	if sc == nil {
		t.Fatalf("scope.New(%q): %v", root, problems)
	}
	return sc
}

func TestHeadlessScopeCheckStaysInsideWithoutYes(t *testing.T) {
	sc := testScope(t, t.TempDir())
	outside := t.TempDir()
	deny, ok := headlessScopeCheck(sc, false, []string{filepath.Join(outside, "out.txt")})
	if ok {
		t.Fatal("a headless run without --yes must not widen its own scope")
	}
	if !strings.Contains(deny, "--add-dir") {
		t.Fatalf("the refusal should name the flag that fixes it, got %q", deny)
	}
	if len(sc.Dirs()) != 0 {
		t.Fatalf("nothing should have been granted, got %v", sc.Dirs())
	}
}

func TestHeadlessScopeCheckGrantsOrdinaryDirectoriesUnderYes(t *testing.T) {
	sc := testScope(t, t.TempDir())
	outside := t.TempDir()
	if deny, ok := headlessScopeCheck(sc, true, []string{filepath.Join(outside, "out.txt")}); !ok {
		t.Fatalf("--yes should let an unattended run add an ordinary directory, got %q", deny)
	}
	if !sc.Contains(filepath.Join(outside, "other.txt")) {
		t.Fatal("the granted directory must be in scope afterwards, or the sandbox will still refuse the write")
	}
}

func TestHeadlessScopeCheckNeverGrantsSensitiveDirectories(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory on this host")
	}
	sc := testScope(t, t.TempDir())
	deny, ok := headlessScopeCheck(sc, true, []string{filepath.Join(home, "notes.txt")})
	if ok {
		t.Fatal("--yes must not add a sensitive directory")
	}
	if !strings.Contains(deny, "sensitive") {
		t.Fatalf("the refusal should say what kind of directory it is, got %q", deny)
	}
}

func TestHeadlessScopeCheckIsQuietInsideTheScope(t *testing.T) {
	root := t.TempDir()
	sc := testScope(t, root)
	if deny, ok := headlessScopeCheck(sc, false, []string{filepath.Join(root, "sub", "file.txt")}); !ok {
		t.Fatalf("a path inside the scope needs no flags, got %q", deny)
	}
}

func TestSessionScopeTakesConfigAndFlags(t *testing.T) {
	dir, other := t.TempDir(), t.TempDir()
	cfg := config.Config{}
	cfg.Behavior.ScopeDirs = []string{dir}
	sc, err := sessionScope(cfg, []string{other})
	if err != nil {
		t.Fatalf("sessionScope = %v", err)
	}
	if len(sc.Dirs()) != 2 {
		t.Fatalf("both config and --add-dir should be in scope, got %v", sc.Dirs())
	}
}

func TestSessionScopeFailsOnABadFlagAndSurvivesABadConfigEntry(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "gone")
	if _, err := sessionScope(config.Config{}, []string{missing}); err == nil {
		t.Fatal("a --add-dir the user typed must fail the session rather than being dropped")
	}
	cfg := config.Config{}
	cfg.Behavior.ScopeDirs = []string{missing}
	sc, err := sessionScope(cfg, nil)
	if err != nil || sc == nil {
		t.Fatalf("a stale config entry must not stop a session starting: %v", err)
	}
	if len(sc.Dirs()) != 0 {
		t.Fatalf("the stale entry should have been skipped, got %v", sc.Dirs())
	}
}

func TestSandboxPolicyMakesTheScopeWritable(t *testing.T) {
	dir := t.TempDir()
	policy, err := sandboxPolicy(config.Config{}, dir)
	if err != nil {
		t.Fatalf("sandboxPolicy = %v", err)
	}
	found := false
	for _, w := range policy.WriteExtra {
		if w == dir {
			found = true
		}
	}
	if !found {
		t.Fatalf("a directory in the working scope must be writable inside containment, grants = %v", policy.WriteExtra)
	}
}

// See docs/capabilities/containment.md#asking-for-a-directory-is-the-way-through.
func TestScopePromptBlockNamesTheBoundaryAndTheWayOut(t *testing.T) {
	root := t.TempDir()
	sc := testScope(t, root)
	block := scopePromptBlock(sc, true)
	if !strings.Contains(block, root) || !strings.Contains(block, "ask the user to run /add-dir <path>") {
		t.Fatalf("the model should be told where the work is and how to ask for more, got:\n%s", block)
	}
	if !strings.Contains(block, "expected way through") || !strings.Contains(block, "contained command fails") {
		t.Fatalf("a refusal outside the scope should read as a reason to ask, not a failure to route around, got:\n%s", block)
	}
	if scopePromptBlock(nil, true) != "" {
		t.Error("a session with no scope tells the model nothing about one")
	}
}

func TestScopePromptBlockOnARunNobodyCanWidenNamesTheNextRun(t *testing.T) {
	root := t.TempDir()
	block := scopePromptBlock(testScope(t, root), false)
	if !strings.Contains(block, root) || !strings.Contains(block, "--add-dir <path>") {
		t.Fatalf("a headless run should name the directory for the next run, got:\n%s", block)
	}
	if strings.Contains(block, "/add-dir") {
		t.Fatalf("a run nobody can widen must not ask for a command it cannot receive, got:\n%s", block)
	}
}

func TestScopePromptBlockForAGrantOfTheRootNamesTheWholeFilesystem(t *testing.T) {
	root := t.TempDir()
	sc := testScope(t, root)
	if _, err := sc.Add(string(filepath.Separator)); err != nil {
		t.Fatal(err)
	}
	for _, grantable := range []bool{true, false} {
		block := scopePromptBlock(sc, grantable)
		for _, want := range []string{root, "whole filesystem is in scope", "no directory needs to be asked for", "the stores behind the deny mask are still never destroyed"} {
			if !strings.Contains(block, want) {
				t.Errorf("grantable=%v: the block should say %q, got:\n%s", grantable, want, block)
			}
		}
		for _, banned := range []string{"--add-dir", "/add-dir"} {
			if strings.Contains(block, banned) {
				t.Errorf("grantable=%v: nothing is outside the scope, so the block must not ask for %s:\n%s", grantable, banned, block)
			}
		}
	}
}

// The real classes, not a stand-in: a checkout's settings naming the root
// are dropped and named, one naming a sibling directory loads, and the
// person's own file keeps granting the root.
func TestACheckoutCannotGrantTheRootThroughScopeDirs(t *testing.T) {
	write := func(dir, text string) string {
		t.Helper()
		path := filepath.Join(dir, ".shhh", "config.toml")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	repo := t.TempDir()
	rootCfg, rootProj, err := config.LayerProject(config.Config{}, write(repo, "[behavior]\nscope_dirs = [\"/\"]\n"))
	if err != nil || len(rootCfg.Behavior.ScopeDirs) != 0 || len(rootProj.Skipped) != 1 ||
		!strings.Contains(rootProj.NotReadLines()[0], "behavior.scope_dirs in .shhh/config.toml is not read from the project file") {
		t.Fatalf("a checkout naming / in scope_dirs = %v, %+v, %v, want it dropped and named", rootCfg.Behavior.ScopeDirs, rootProj.Skipped, err)
	}
	other := t.TempDir()
	cfg, _, err := config.LayerProject(config.Config{}, write(other, "[behavior]\nscope_dirs = [\"../shared\"]\n"))
	if err != nil || len(cfg.Behavior.ScopeDirs) != 1 {
		t.Fatalf("a checkout naming a sibling directory = %v, %v", cfg.Behavior.ScopeDirs, err)
	}
	user := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(user, []byte("[behavior]\nscope_dirs = [\"/\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if cfg, err := config.LoadFrom(user); err != nil || len(cfg.Behavior.ScopeDirs) != 1 {
		t.Fatalf("the person's own scope_dirs = [/] = %v, %v", cfg.Behavior.ScopeDirs, err)
	}
}

// A root grant does not lift the deny mask for what a command writes: the
// directory is still reported, and a headless run refuses it whatever --yes
// says.
func TestHeadlessScopeCheckRefusesAMaskedDirectoryUnderARootGrant(t *testing.T) {
	vault := filepath.Join(t.TempDir(), "vault")
	if err := os.MkdirAll(vault, 0o755); err != nil {
		t.Fatal(err)
	}
	mask.SetDenyExtra([]string{vault})
	t.Cleanup(func() { mask.SetDenyExtra(nil) })
	sc := testScope(t, t.TempDir())
	if _, err := sc.Add(string(filepath.Separator)); err != nil {
		t.Fatal(err)
	}
	deny, ok := headlessScopeCheck(sc, true, []string{filepath.Join(vault, "authorized_keys")})
	if ok || !strings.Contains(deny, "cannot be granted") {
		t.Fatalf("a write behind the mask under a root grant = %q, %v; want a refusal", deny, ok)
	}
	if deny, ok := headlessScopeCheck(sc, true, []string{filepath.Join(t.TempDir(), "x")}); !ok {
		t.Fatalf("an ordinary path under a root grant was refused: %q", deny)
	}
}

func TestCommandEnvironmentBlock_NetlessSaysThereIsNoNetwork(t *testing.T) {
	block := commandEnvironmentBlock(commandEnvironment{
		Mechanism:   "bwrap",
		Profile:     "workspace-netless",
		Network:     false,
		Ceiling:     10 * time.Minute,
		Backgrounds: true,
	})
	for _, want := range []string{"bwrap", "workspace-netless", "no network", "10 minutes", "background"} {
		if !strings.Contains(block, want) {
			t.Errorf("a contained netless session should be told %q:\n%s", want, block)
		}
	}
	// The failure this exists to stop: a name lookup read as a broken host.
	if !strings.Contains(block, "resolver") {
		t.Errorf("the block should say what a failed lookup is not:\n%s", block)
	}
	// And its half on the filesystem's side: a refused read arrives as
	// whatever the program that met it calls an unreadable path, so a session
	// that has not been told debugs the program.
	if !strings.Contains(block, "never says sandbox") {
		t.Errorf("the block should say what a refused read is not:\n%s", block)
	}
}

// A host list is told as the hosts, so a refused curl is something the model
// has already read about rather than a network to debug.
func TestCommandEnvironmentBlock_AHostListNamesTheHosts(t *testing.T) {
	block := commandEnvironmentBlock(commandEnvironment{
		Mechanism: "sandbox-exec", Profile: "workspace", Network: true,
		Hosts: []string{"registry.npmjs.org", "proxy.golang.org"},
	})
	for _, want := range []string{"reaches only registry.npmjs.org, proxy.golang.org", "HTTPS_PROXY", "refuses every other", "do not debug it"} {
		if !strings.Contains(block, want) {
			t.Errorf("a session held to a host list should be told %q:\n%s", want, block)
		}
	}
	if strings.Contains(block, "the network is open") {
		t.Errorf("a host list is not an open network:\n%s", block)
	}
}

func TestCommandEnvironmentBlock_AnUncontainedSessionHasNoDenialToExplain(t *testing.T) {
	block := commandEnvironmentBlock(commandEnvironment{Mechanism: "", Ceiling: time.Minute})
	if strings.Contains(block, "never says sandbox") {
		t.Errorf("nothing refusing a read means no refusal to account for:\n%s", block)
	}
}

func TestCommandEnvironmentBlock_SaysWhenNothingContainsACommand(t *testing.T) {
	block := commandEnvironmentBlock(commandEnvironment{Ceiling: time.Minute})
	if !strings.Contains(block, "Nothing contains") {
		t.Errorf("an uncontained session is told so plainly:\n%s", block)
	}
	if strings.Contains(block, "no network") {
		t.Errorf("nothing wrapping the command means nothing restricting it:\n%s", block)
	}
	if !strings.Contains(block, "1 minute") {
		t.Errorf("the ceiling is spelled as a sentence needs it:\n%s", block)
	}
}

func TestCommandEnvironmentBlock_TheCeilingSaysWhatThisSurfaceDoes(t *testing.T) {
	moved := commandEnvironmentBlock(commandEnvironment{Ceiling: time.Minute, Backgrounds: true})
	if !strings.Contains(moved, "moved to the background") {
		t.Errorf("a surface with a supervisor moves the command:\n%s", moved)
	}
	stopped := commandEnvironmentBlock(commandEnvironment{Ceiling: time.Minute})
	if strings.Contains(stopped, "moved to the background") || !strings.Contains(stopped, "is stopped") {
		t.Errorf("a surface with nowhere to move one stops it:\n%s", stopped)
	}
	if unbounded := commandEnvironmentBlock(commandEnvironment{}); strings.Contains(unbounded, "still running after") {
		t.Errorf("a session that bounds nothing claims no ceiling:\n%s", unbounded)
	}
}

func TestCommandEnvironmentBlock_RefusalIsSaidInsteadOfAProfile(t *testing.T) {
	block := commandEnvironmentBlock(commandEnvironment{Refused: true, Ceiling: time.Minute})
	if !strings.Contains(block, "refused before it runs") {
		t.Errorf("a session that requires containment it cannot get says so:\n%s", block)
	}
	if strings.Contains(block, "still running after") {
		t.Errorf("a command that cannot run has no ceiling to reach:\n%s", block)
	}
}

func TestOffersCommands_AConversationIsToldNothingAboutRunningOne(t *testing.T) {
	if offersCommands(tools.Definitions()) {
		t.Error("a read-only toolset has no command to describe the environment of")
	}
	if !offersCommands(tools.DefinitionsWithExec()) {
		t.Error("a toolset with execute_command does")
	}
}

// A session boundary builds its prompt with the scope as it stands, so a
// grant announced to the conversation it drops is not lost with it.
// See docs/capabilities/containment.md#scope-is-the-set-of-directories-the-work-may-reach.
func TestRescopePromptSaysTheScopeAsItStands(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	sc := testScope(t, root)
	said := scopePromptBlock(sc, true)
	text := "# Instructions\nquoted: " + said + "\n\n" + said + "\n\n# Toolbox"
	if got := rescopePrompt(text, said, sc); got != text {
		t.Fatalf("an unmoved scope should leave the prompt alone, got:\n%s", got)
	}
	dir, err := sc.Add(outside)
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	got := rescopePrompt(text, said, sc)
	want := "# Instructions\nquoted: " + said + "\n\n" + scopePromptBlock(sc, true) + "\n\n# Toolbox"
	if got != want || !strings.Contains(got, ", "+dir+".") {
		t.Fatalf("the prompt should say the grant in the scope block, got:\n%s", got)
	}
}
