package chat

// Reasoning effort in the session: the chord walks the levels, the
// command says and sets them, and the cockpit states which one is live.

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/rfizzle/llm/effort"
)

func ctrlT() tea.KeyPressMsg { return tea.KeyPressMsg{Code: 't', Mod: tea.ModCtrl} }

// reasoningModel is a ready session wired the way the CLI wires one: a level,
// and the hook that carries a change to the next request.
func reasoningModel(t *testing.T) (Model, *effort.Level) {
	t.Helper()
	withReasoningChord(t)
	m := activityModel(t)
	applied := new(effort.Level)
	m.effort, m.wiring.SwitchEffort = effort.Off, func(e effort.Level) { *applied = e }
	return m, applied
}

// On the shipped keyboard the level has no chord: ctrl+t at the draft changes
// nothing, and the command still sets it.
func TestReasoning_ShipsWithNoChord(t *testing.T) {
	_ = slashCommands()
	m := activityModel(t)
	applied := new(effort.Level)
	m.effort, m.wiring.SwitchEffort = effort.Off, func(e effort.Level) { *applied = e }

	updated, _ := m.Update(ctrlT())
	m = updated.(Model)
	if m.effort != effort.Off || *applied != effort.Off {
		t.Fatalf("ctrl+t moved the level to %v (stream told %v) on the shipped keyboard", m.effort, *applied)
	}
	if handled, _ := m.handleSlashCommand("/reasoning high"); !handled || m.effort != effort.High {
		t.Errorf("/reasoning should still set the level, got %v", m.effort)
	}
}

func TestReasoning_ChordCyclesAndReachesTheNextRequest(t *testing.T) {
	m, applied := reasoningModel(t)

	for _, want := range []effort.Level{effort.Low, effort.Medium, effort.High, effort.XHigh, effort.Max, effort.Off} {
		updated, _ := m.Update(ctrlT())
		m = updated.(Model)
		if m.effort != want {
			t.Fatalf("chord left the session on %v, want %v", m.effort, want)
		}
		if *applied != want {
			t.Fatalf("the session was told %v, the stream was told %v", want, *applied)
		}
	}
}

func TestReasoning_ChordLeavesTheDraftAlone(t *testing.T) {
	m, _ := reasoningModel(t)
	m.input.SetValue("half a sentence")

	updated, _ := m.Update(ctrlT())
	m = updated.(Model)
	if got := m.input.Value(); got != "half a sentence" {
		t.Fatalf("the chord touched the draft: %q", got)
	}
	if m.effort != effort.Low {
		t.Fatalf("the chord did not cycle: %v", m.effort)
	}
}

func TestReasoning_CommandSetsAndReports(t *testing.T) {
	m, applied := reasoningModel(t)

	handled, out := m.handleSlashCommand("/reasoning high")
	if !handled {
		t.Fatal("/reasoning should be handled")
	}
	if m.effort != effort.High || *applied != effort.High {
		t.Fatalf("level = %v, applied = %v", m.effort, *applied)
	}
	if !strings.Contains(out, "high") {
		t.Errorf("the reply should name the level, got %q", out)
	}

	_, out = m.handleSlashCommand("/reasoning")
	if !strings.Contains(out, "high") {
		t.Errorf("bare /reasoning should report the level, got %q", out)
	}

	_, out = m.handleSlashCommand("/reasoning ultra")
	if !strings.Contains(out, "unknown reasoning level") {
		t.Errorf("an unknown level should be refused, not read as off: %q", out)
	}
	if m.effort != effort.High {
		t.Errorf("a refused level must leave the session where it was, got %v", m.effort)
	}
}

func TestReasoning_DefaultWritesTheConfigKey(t *testing.T) {
	m, _ := reasoningModel(t)
	var wroteKey, wroteValue string
	m.wiring.ConfigWriter = func(key, value string) error {
		wroteKey, wroteValue = key, value
		return nil
	}

	_, out := m.handleSlashCommand("/reasoning default medium")
	if wroteKey != "provider.reasoning" || wroteValue != "medium" {
		t.Fatalf("wrote %q = %q", wroteKey, wroteValue)
	}
	if strings.Contains(out, "could not") {
		t.Errorf("unexpected failure: %q", out)
	}
	// The session itself is untouched by a default, and says so.
	if m.effort != effort.Off {
		t.Errorf("a default must not switch this session, got %v", m.effort)
	}
}

// A default that something else overrules was written and will still be
// ignored, which is the one outcome the reply must not hide.
func TestReasoning_DefaultSaysWhenItIsOverruled(t *testing.T) {
	m, _ := reasoningModel(t)
	m.wiring.ConfigWriter = func(string, string) error { return nil }
	m.effortDefault, m.wiring.EffortOutranked = "", "SHHH_REASONING is set to low"

	_, out := m.handleSlashCommand("/reasoning default high")
	if !strings.Contains(out, "SHHH_REASONING") {
		t.Errorf("the reply must name what outranks the file, got %q", out)
	}
}

// The level is a session constant, so the header states it beside the model
// and the vitals rail does not (docs/interface/surfaces.md#the-input-frame).
func TestReasoning_HeaderStatesTheLevelBesideTheModel(t *testing.T) {
	m, _ := reasoningModel(t)
	m.wiring.Prices, m.modelName = nil, "claude-opus-5"

	if header := stripANSI(m.headerRow(200)); strings.Contains(header, "think") {
		t.Errorf("a session asking for no reasoning has nothing to state, got %q", header)
	}

	updated, _ := m.Update(ctrlT())
	m = updated.(Model)
	if header := stripANSI(m.headerRow(200)); !strings.Contains(header, "claude-opus-5 · think low") {
		t.Errorf("the header should carry both halves, got %q", header)
	}
	if rail := stripANSI(m.cockpitData(true).View(200)); strings.Contains(rail, "think") || strings.Contains(rail, "claude-opus-5") {
		t.Errorf("the rail carries neither half, got %q", rail)
	}
}

// A session with no hook applies nothing and says so, rather than moving the
// rail to a level the requests will not use.
func TestReasoning_WithoutAHookTheLevelDoesNotMove(t *testing.T) {
	withReasoningChord(t)
	m := activityModel(t)
	updated, _ := m.Update(ctrlT())
	m = updated.(Model)
	if m.effort != effort.Off {
		t.Fatalf("level moved without a hook: %v", m.effort)
	}
	last := m.transcript[len(m.transcript)-1]
	if !strings.Contains(last.text, "cannot change") {
		t.Errorf("expected the session to say so, got %q", last.text)
	}
}
