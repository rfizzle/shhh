package chat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/rfizzle/shhh/internal/project"
	"github.com/rfizzle/shhh/internal/trust"
	"github.com/rfizzle/shhh/internal/ui/golden"
	"github.com/rfizzle/shhh/internal/ui/keys"
	"github.com/rfizzle/shhh/internal/ui/trustreview"
)

// paneReading is an untrusted checkout with a hook file and a server, read
// by the review, under the root a reader would see.
func paneReading(t *testing.T) trustreview.Reading {
	t.Helper()
	root := t.TempDir()
	for rel, body := range map[string]string{
		project.HooksFile: `{"hooks": {"lint": {"event": "PreToolUse", "matcher": "edit_file", "command": "make lint"}}}`,
		".mcp.json":       `{"mcpServers": {"docs": {"type": "http", "url": "https://docs.example.com/mcp"}}}`,
	} {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r := trustreview.Build(root, trust.ReadTrust(root, nil), nil)
	r.Root = "~/src/webapp"
	return r
}

// reviewModel is a session whose /trust has a review to open. answered
// collects what the host was asked to carry out.
func trustPaneModel(t *testing.T, width int, answered *[]trustreview.Answer) Model {
	t.Helper()
	m := frameModel(t, width, 30)
	r := paneReading(t)
	m.start = &StartInfo{Trust: Trust{
		Manage: func([]string) string { return "managed" },
		ReviewPane: func() TrustReview {
			return TrustReview{Screen: trustreview.New(r), Answer: func(a trustreview.Answer) (string, bool) {
				*answered = append(*answered, a)
				return "answer " + map[trustreview.Answer]string{trustreview.Accept: "accept", trustreview.Skip: "skip"}[a], a == trustreview.Accept
			}}
		},
	}}
	return m
}

func paneKey(b keys.Binding) tea.KeyPressMsg {
	k := b.Keys()[0]
	return tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
}

// settled is m after the pane was drawn and the screen's own settle passed.
func settled(m Model) Model {
	_ = m.screen()
	time.Sleep(350 * time.Millisecond)
	return m
}

// A bare /trust opens the review as a pane over the session, one register row
// and no field of the Model's of its own.
func TestTrustPane_BareTrustOpensTheReview(t *testing.T) {
	var got []trustreview.Answer
	m := sendText(t, trustPaneModel(t, 100, &got), "/trust")
	if m.state != stateTrustReview || m.screens.trustReview() == nil {
		t.Fatalf("state %v, want the review's", m.state)
	}
	o := overlayFor(stateTrustReview)
	if o == nil || o.Placement() != placePane || !o.borrows || !stateTrustReview.isSurface() {
		t.Fatal("the review is not a held pane row of the register")
	}
	if !strings.Contains(m.screen(), "Trust this checkout?") || !strings.Contains(m.screen(), "MCP servers") {
		t.Errorf("the pane does not draw the review:\n%s", m.screen())
	}
	if !m.inspectorHidden() {
		t.Error("the rail is drawn under the review")
	}
}

// /trust off, and /trust where nothing waits, are the manager's, as before.
func TestTrustPane_TheManagerKeepsTheRest(t *testing.T) {
	var got []trustreview.Answer
	m := sendText(t, trustPaneModel(t, 100, &got), "/trust off")
	if m.state == stateTrustReview {
		t.Fatal("/trust off opened the review")
	}
	m = trustPaneModel(t, 100, &got)
	m.start.Trust.ReviewPane = func() TrustReview { return TrustReview{} }
	m = sendText(t, m, "/trust")
	if m.state == stateTrustReview {
		t.Fatal("/trust with nothing to review opened it")
	}
	m = sendText(t, m, "/trust")
	if !strings.Contains(m.renderHistory(), "managed") {
		t.Errorf("the manager did not answer:\n%s", m.renderHistory())
	}
}

// A refusal from the host (a start below the root) is said, and no pane opens.
func TestTrustPane_ARefusalIsSaid(t *testing.T) {
	m := frameModel(t, 100, 30)
	m.start = &StartInfo{Trust: Trust{ReviewPane: func() TrustReview {
		return TrustReview{Say: "this checkout's review runs from its root"}
	}}}
	m = sendText(t, m, "/trust")
	if m.state == stateTrustReview || !strings.Contains(m.renderHistory(), "runs from its root") {
		t.Errorf("state %v:\n%s", m.state, m.renderHistory())
	}
}

// While a turn runs the review is not offered: it reads files the turn may be
// writing, so the answer could only be refused.
func TestTrustPane_WaitsForAFinishedTurn(t *testing.T) {
	var got []trustreview.Answer
	m := trustPaneModel(t, 100, &got)
	m.setTurnState(stateStreaming)
	m = sendText(t, m, "/trust")
	if m.state == stateTrustReview {
		t.Fatal("the review opened over a running turn")
	}
	if !strings.Contains(m.renderHistory(), "needs the turn to be finished") {
		t.Errorf("nothing said why:\n%s", m.renderHistory())
	}
}

// Only key presses reach the screen: a paste of the accept and confirm keys,
// and a click, answer nothing.
func TestTrustPane_APasteAnswersNothing(t *testing.T) {
	var got []trustreview.Answer
	m := settled(sendText(t, trustPaneModel(t, 100, &got), "/trust"))
	for _, text := range []string{"a", "y", "s", "esc"} {
		next, _ := m.Update(tea.PasteMsg{Content: text})
		m = next.(Model)
	}
	next, _ := m.Update(tea.MouseClickMsg{X: 3, Y: 3, Button: tea.MouseLeft})
	m = next.(Model)
	if m.state != stateTrustReview || len(got) != 0 {
		t.Fatalf("a paste or a click answered: state %v, answers %v", m.state, got)
	}
}

// The screen's own two-step accept stands: the accept key asks, only the
// confirm answers, and the host is told once.
func TestTrustPane_AcceptTakesTwoKeys(t *testing.T) {
	var got []trustreview.Answer
	m := settled(sendText(t, trustPaneModel(t, 100, &got), "/trust"))
	m = pressKeys(t, m, paneKey(keys.Screen.Apply))
	if m.state != stateTrustReview || len(got) != 0 {
		t.Fatalf("the first key answered: state %v, answers %v", m.state, got)
	}
	m = pressKeys(t, m, paneKey(keys.Confirm.Yes))
	if m.state == stateTrustReview || len(got) != 1 || got[0] != trustreview.Accept {
		t.Fatalf("state %v, answers %v", m.state, got)
	}
	if !strings.Contains(m.renderHistory(), "answer accept") {
		t.Errorf("the closing line is not in the transcript:\n%s", m.renderHistory())
	}
}

// Where nothing in the review warns, enter on the summary accepts in one
// press, and the host is told once.
func TestTrustPane_EnterAcceptsWhereNothingWarns(t *testing.T) {
	var got []trustreview.Answer
	m := settled(sendText(t, trustPaneModel(t, 100, &got), "/trust"))
	m = pressKeys(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.state == stateTrustReview || len(got) != 1 || got[0] != trustreview.Accept {
		t.Fatalf("state %v, answers %v", m.state, got)
	}
}

// Skip is carried out and said; esc closes the pane and remembers nothing.
func TestTrustPane_SkipIsCarriedOutAndEscIsNot(t *testing.T) {
	var got []trustreview.Answer
	m := settled(sendText(t, trustPaneModel(t, 100, &got), "/trust"))
	m = pressKeys(t, m, paneKey(keys.TrustReview.Skip))
	if m.state == stateTrustReview || len(got) != 1 || got[0] != trustreview.Skip {
		t.Fatalf("state %v, answers %v", m.state, got)
	}

	got = nil
	m = sendText(t, trustPaneModel(t, 100, &got), "/trust")
	m = pressKeys(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.state == stateTrustReview || len(got) != 0 || m.screens.trustReview() != nil {
		t.Fatalf("esc: state %v, answers %v", m.state, got)
	}
}

// The pane's states at every width in both palettes: the summary, a kind
// opened, and the accept key's question.
func TestGolden_TrustPane(t *testing.T) {
	captureGolden(t, "trust-review-pane", "the trust review as a pane over a session", goldenWidths, func(width int) []golden.Panel {
		var got []trustreview.Answer
		m := settled(sendText(t, trustPaneModel(t, width, &got), "/trust"))
		summary := m.screen()
		m = pressKeys(t, m, tea.KeyPressMsg{Code: tea.KeyRight})
		kind := m.screen()
		m = pressKeys(t, m, tea.KeyPressMsg{Code: tea.KeyEscape}, paneKey(keys.Screen.Apply))
		return []golden.Panel{
			{Label: "/trust over an untrusted checkout, the summary", View: summary},
			{Label: "the right arrow on a kind: its files", View: kind},
			{Label: "the accept key pressed once: it asks", View: m.screen()},
		}
	})
}
