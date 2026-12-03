package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rfizzle/agentcore/agent"
	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/project"
	"github.com/rfizzle/shhh/internal/trust"
	"github.com/rfizzle/shhh/internal/ui/chat"
)

// The loop's settings are written once, by the applier the screen's
// constructor uses. A tail that sets one by hand again is a second copy that
// agrees only on the day it is written, so each tail is held to a single call
// of the applier and to none of the setters it stands for.
func TestServe_AppliesTheLoopSettingsOnce(t *testing.T) {
	holdsToTheApplier(t, "serve.go")
}

func TestPrint_AppliesTheLoopSettingsOnce(t *testing.T) {
	holdsToTheApplier(t, "print.go")
}

func holdsToTheApplier(t *testing.T, file string) {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	if n := strings.Count(src, "chat.ApplyLoop("); n != 1 {
		t.Errorf("%s calls the loop applier %d times, want once", file, n)
	}
	for _, set := range []string{
		"a.SetExecutor(", "a.SetMaxRounds(", "a.SetSteering(", "a.SetProgressIntervals(",
		"a.SetScrub(", "a.StoreElided(", "a.KeepResults(",
	} {
		if strings.Contains(src, set) {
			t.Errorf("%s sets the loop by hand with %s; the applier does that", file, set)
		}
	}
}

// A served session has no settings screen, so a live key it takes is one
// written to the file: the next turn's start reads the file again and sets
// the loop through the screen's applier, and a key the session wires when it
// opens is left as it opened.
func TestHeadlessLoop_ALiveKeyLandsAtTheNextBoundary(t *testing.T) {
	for _, key := range loopKeys {
		if liveTakers[key] == nil {
			t.Fatalf("the loop key %s has no taker", key)
		}
	}
	path := pointConfigAt(t, "[behavior]\nmax_tool_rounds = 30\n")
	a := agent.New(nil, nil)
	opened := chat.Wiring{MaxToolRounds: 30, Steering: agent.Steering{SteerTargetChars: 77}}
	chat.ApplyLoop(a, opened)
	env := &sessionEnv{provName: "anthropic", modelName: "session-model"}
	retake := retakeLoop(a, opened, env, "", 0, false)

	must(t, os.WriteFile(path, []byte("[behavior]\nmax_tool_rounds = 40\ncheck_in_interval_rounds = 9\n"+
		"[summary]\nsteer_target_chars = 5\ninterval_rounds = 6\nmodel = \"reader-model\"\n"), 0o644))
	if got := a.MaxRounds(); got != 30 {
		t.Fatalf("the loop moved before the boundary: %d rounds", got)
	}
	retake()
	if got := a.MaxRounds(); got != 40 {
		t.Errorf("the next turn runs on %d rounds, want the written 40", got)
	}
	if got := a.Steering().CheckInInterval; got != 9 {
		t.Errorf("the next turn checks in every %d rounds, want the written 9", got)
	}
	if got := a.Steering().SteerTargetChars; got != 77 {
		t.Errorf("a key read at the open moved to %d at a turn boundary", got)
	}
	// A key the session's readers ask for at the call is held for them.
	if rounds, _ := env.cadenceAt(config.Config{})(); rounds != 6 {
		t.Errorf("the next reading is scheduled every %d rounds, want the written 6", rounds)
	}
	if got := env.flowModelAt(config.Config{}, flowReading)(); got != "reader-model" {
		t.Errorf("the reading asks %q, want the written model", got)
	}

	// A round cap the session was served with outranks the file, as it did
	// when it opened.
	flagged := agent.New(nil, nil)
	retakeLoop(flagged, opened, nil, "", 12, true)()
	if got := flagged.MaxRounds(); got != 12 {
		t.Errorf("a --max-rounds session runs on %d rounds after the boundary, want its own 12", got)
	}
}

// A served session takes the checkout's settings again at each turn, and only
// the content the person accepted: a checkout file changed since contributes
// nothing to the retake, so the second turn runs on the first turn's values,
// while the person's own file changing between turns still reaches it.
func TestHeadlessLoop_ARetakeIgnoresACheckoutFileChangedSinceItWasAccepted(t *testing.T) {
	user := pointConfigAt(t, "[behavior]\nmax_tool_rounds = 20\ncheck_in_interval_rounds = 4\n")
	root := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(root, ".shhh"), 0o755))
	file := filepath.Join(root, project.ConfigFile)
	accepted := []byte("[behavior]\nmax_tool_rounds = 30\n")
	must(t, os.WriteFile(file, accepted, 0o644))
	withProjectTrust(t, trust.Trust{
		Root: root, Granted: true,
		PathDigests: map[string]string{project.ConfigFile: trust.ContentDigest(file, accepted)},
	})

	a := agent.New(nil, nil)
	opened := chat.Wiring{MaxToolRounds: 30}
	chat.ApplyLoop(a, opened)
	retake := retakeLoop(a, opened, nil, root, 0, false)

	retake()
	if got := a.MaxRounds(); got != 30 {
		t.Fatalf("the accepted checkout file gives %d rounds, want its 30", got)
	}

	must(t, os.WriteFile(file, []byte("[behavior]\nmax_tool_rounds = 99\n"), 0o644))
	must(t, os.WriteFile(user, []byte("[behavior]\ncheck_in_interval_rounds = 9\n"), 0o644))
	retake()
	if got := a.MaxRounds(); got != 30 {
		t.Errorf("a checkout file changed since it was accepted moved the next turn to %d rounds, want the first turn's 30", got)
	}
	if got := a.Steering().CheckInInterval; got != 9 {
		t.Errorf("the person's own file written between turns gives %d, want the written 9", got)
	}

	// Accepting what the file says now takes it again.
	changed := []byte("[behavior]\nmax_tool_rounds = 99\n")
	withProjectTrust(t, trust.Trust{
		Root: root, Granted: true,
		PathDigests: map[string]string{project.ConfigFile: trust.ContentDigest(file, changed)},
	})
	retake()
	if got := a.MaxRounds(); got != 99 {
		t.Errorf("an accepted change gives %d rounds, want 99", got)
	}
}

// Removing the checkout's file is a change nobody accepted: the next turn
// keeps the values it last took.
func TestHeadlessLoop_ARetakeKeepsTheValuesOfADeletedCheckoutFile(t *testing.T) {
	pointConfigAt(t, "[behavior]\nmax_tool_rounds = 20\n")
	root := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(root, ".shhh"), 0o755))
	file := filepath.Join(root, project.ConfigFile)
	accepted := []byte("[behavior]\nmax_tool_rounds = 30\n")
	must(t, os.WriteFile(file, accepted, 0o644))
	withProjectTrust(t, trust.Trust{
		Root: root, Granted: true,
		PathDigests: map[string]string{project.ConfigFile: trust.ContentDigest(file, accepted)},
	})
	a := agent.New(nil, nil)
	opened := chat.Wiring{MaxToolRounds: 30}
	chat.ApplyLoop(a, opened)
	retake := retakeLoop(a, opened, nil, root, 0, false)
	retake()
	must(t, os.Remove(file))
	retake()
	if got := a.MaxRounds(); got != 30 {
		t.Errorf("a deleted checkout file moved the next turn to %d rounds, want the first turn's 30", got)
	}
}

// A checkout file that was never accepted contributes nothing, from the first
// retake on.
func TestHeadlessLoop_ARetakeNeverReadsAnUnacceptedCheckoutFile(t *testing.T) {
	pointConfigAt(t, "[behavior]\nmax_tool_rounds = 20\n")
	root := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(root, ".shhh"), 0o755))
	must(t, os.WriteFile(filepath.Join(root, project.ConfigFile), []byte("[behavior]\nmax_tool_rounds = 99\n"), 0o644))
	withProjectTrust(t, trust.Trust{Root: root, Granted: true, PathDigests: map[string]string{project.ConfigFile: "stale"}})

	a := agent.New(nil, nil)
	opened := chat.Wiring{MaxToolRounds: 20}
	chat.ApplyLoop(a, opened)
	retakeLoop(a, opened, nil, root, 0, false)()
	if got := a.MaxRounds(); got != 20 {
		t.Errorf("a file nobody accepted gives %d rounds, want the user's 20", got)
	}
}

// Compacting while idle is a session's: a scripted run and a served session
// never wait on a person between rounds, so the switch reaches neither the
// loop they are given nor the keys a served session takes again at each turn.
func TestHeadless_NoIdleCompaction(t *testing.T) {
	var cfg config.Config
	cfg.Behavior.CompactWhenIdle = true
	cfg.Behavior.CompactWhenIdleMarginMinutes = 3
	w := headlessLoop(cfg, &sessionEnv{}, chatSession{}, &toolset{}, 0, nil)
	if w.IdleCompact != (chat.IdleCompact{}) {
		t.Errorf("an unattended run was wired to compact while idle: %+v", w.IdleCompact)
	}
	for _, key := range loopKeys {
		if strings.Contains(key, "compact_when_idle") {
			t.Errorf("a served session retakes %s at each turn", key)
		}
	}
	for _, file := range []string{"print.go", "serve.go"} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "IdleCompact") {
			t.Errorf("%s wires idle compaction", file)
		}
	}
}
