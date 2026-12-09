package chat

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/project"
	"github.com/rfizzle/shhh/internal/storage"
)

// startNow is the clock the fixtures measure "4m ago" against, so the label
// is a fact of the test rather than a race with the wall clock.
var startNow = time.Date(2026, 8, 26, 11, 0, 0, 0, time.UTC)

// startSibling is when the other session in the fixtures opened. It is
// anchored to the local zone because the clause states a wall clock, and a
// fixture in UTC would read as a different hour on every machine.
var startSibling = time.Date(2026, 8, 26, 10, 32, 0, 0, time.Local)

// startFixture is a dirty Go checkout with a gate, a project context file and
// a session to pick up — the case the start screen is drawn from.
func startFixture() StartInfo {
	return StartInfo{
		Project: project.Info{
			Display: "~/src/shhh", Language: "go", Toolchain: "1.24",
			Repo: true, Branch: "main", Dirty: 3,
			Packages: 41, Unit: "package",
			ContextFiles: []string{"AGENTS.md"},
		},
		Gate: StartGate{
			Path: ".shhh/quality.json", Suite: "default",
			Checks: []string{"vet", "test"}, Suites: 1,
		},
		Recent: StartRecent{
			Present: true, Name: "(last session)", Turns: 7,
			Updated: startNow.Add(-4 * time.Minute), Cost: 0.42, Priced: true,
		},
		Now: startNow,
	}
}

// startModel is a sized model on its first contact with the fixture project.
func startModel(t *testing.T, info StartInfo) Model {
	t.Helper()
	m := New([]llm.Message{{Role: llm.RoleSystem, Content: "sys"}}, mockStream, Wiring{Start: new(info)})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 40})
	return updated.(Model)
}

func startText(m Model) string { return ansi.Strip(m.renderHistory()) }

// startPointerRow is the row of the pane as drawn — the viewport's lines,
// which is what a keypress has to update — that carries the pointer's
// marker, or "" when no row does.
func startPointerRow(m Model) string {
	for _, line := range strings.Split(ansi.Strip(m.viewport.View()), "\n") {
		if strings.Contains(line, "❯") {
			return line
		}
	}
	return ""
}

func TestStartScreen_StatesTheProjectItOpenedIn(t *testing.T) {
	view := startText(startModel(t, startFixture()))
	for _, want := range []string{
		"go 1.24", "3 files changed", "41 packages",
		"AGENTS.md",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("the screen never says %q:\n%s", want, view)
		}
	}
	// Where the session is and on which branch are the header row's, and a
	// screen that said them again under it would be saying them twice.
	for _, dup := range []string{"~/src/shhh", "git main"} {
		if strings.Contains(view, dup) {
			t.Fatalf("the screen repeats the header's %q:\n%s", dup, view)
		}
	}
	if strings.Contains(view, "Type a message") {
		t.Fatalf("the welcome line survived the start screen:\n%s", view)
	}
}

// The context note names every file the prompt was given, in the order it
// states them, and names the three it looked for when it was given none.
func TestStartScreen_NamesEveryInstructionFileRead(t *testing.T) {
	info := startFixture()
	info.Project.ContextFiles = []string{"AGENTS.md", "svc/CLAUDE.md"}
	view := startText(startModel(t, info))
	root := strings.Index(view, "AGENTS.md")
	nested := strings.Index(view, "svc/CLAUDE.md")
	if root < 0 || nested < 0 || root > nested {
		t.Fatalf("the screen does not name both files root first:\n%s", view)
	}

	info.Project.ContextFiles = nil
	view = startText(startModel(t, info))
	for _, want := range []string{"nothing read", ".shhh/project.md", "AGENTS.md", "CLAUDE.md"} {
		if !strings.Contains(view, want) {
			t.Fatalf("a checkout that said nothing does not say %q:\n%s", want, view)
		}
	}
}

func TestStartScreen_NamesTheGateInEffect(t *testing.T) {
	view := startText(startModel(t, startFixture()))
	// The gate governs what runs without an approval, which is why it is on
	// the screen at all — so it has to say both parts.
	if !strings.Contains(view, "default") || !strings.Contains(view, "runs without asking") {
		t.Fatalf("the gate line is incomplete:\n%s", view)
	}

	info := startFixture()
	info.Gate = StartGate{Path: ".shhh/quality.json"}
	view = startText(startModel(t, info))
	if !strings.Contains(view, "not configured") || !strings.Contains(view, ".shhh/quality.json") {
		t.Fatalf("an absent gate should name the file it looked for:\n%s", view)
	}

	info.Gate = StartGate{Path: ".shhh/quality.json", Err: "suite \"default\" has no checks"}
	view = startText(startModel(t, info))
	if !strings.Contains(view, "unreadable") || !strings.Contains(view, "no checks") {
		t.Fatalf("a broken gate is not an absent one:\n%s", view)
	}
}

func TestStartScreen_OffersThreeThingsIncludingTheSessionToPickUp(t *testing.T) {
	view := startText(startModel(t, startFixture()))
	if !strings.Contains(view, "pick up (last session)") {
		t.Fatalf("the resume offer is missing:\n%s", view)
	}
	if !strings.Contains(view, "7 turns · $0.42 · 4m ago") {
		t.Fatalf("the resume offer is unpriced:\n%s", view)
	}
	if n := countOffers(view); n != 3 {
		t.Fatalf("offers = %d, want 3:\n%s", n, view)
	}

	// Nothing saved: still three, and the row the resume would have taken
	// goes to a second read-only offer rather than being left empty.
	info := startFixture()
	info.Recent = StartRecent{}
	view = startText(startModel(t, info))
	if strings.Contains(view, "pick up") {
		t.Fatalf("a resume was offered with nothing saved:\n%s", view)
	}
	if n := countOffers(view); n != 3 {
		t.Fatalf("offers = %d without a saved session, want 3:\n%s", n, view)
	}
}

func TestStartScreen_UnpricedSessionKeepsTheOfferAndDropsThePrice(t *testing.T) {
	info := startFixture()
	info.Recent.Priced, info.Recent.Cost = false, 0
	view := startText(startModel(t, info))
	if !strings.Contains(view, "7 turns · 4m ago") {
		t.Fatalf("expected turns and age with no price:\n%s", view)
	}
	if strings.Contains(view, "$0.00") {
		t.Fatalf("an unrecorded session was priced at zero:\n%s", view)
	}
}

func TestStartScreen_VerifyOfferFollowsTheProject(t *testing.T) {
	info := startFixture()
	if view := startText(startModel(t, info)); !strings.Contains(view, "run the default quality gate") {
		t.Fatalf("a configured gate should be the offer:\n%s", view)
	}

	info.Gate = StartGate{Path: ".shhh/quality.json"}
	if view := startText(startModel(t, info)); !strings.Contains(view, "go test ./...") {
		t.Fatalf("without a gate the toolchain's own tests should be offered:\n%s", view)
	}

	// An unrecognised project is asked for its tests in words rather than
	// handed a command that may not exist.
	info.Project.Language = ""
	view := startText(startModel(t, info))
	if strings.Contains(view, "go test") || !strings.Contains(view, "find this project's tests") {
		t.Fatalf("a command was invented for an unrecognised project:\n%s", view)
	}
}

func TestStartScreen_GoesOnTheFirstTurnAndDoesNotComeBackOnClear(t *testing.T) {
	m := startModel(t, startFixture())
	if !m.startScreenShowing() {
		t.Fatal("the screen should be showing on an empty session")
	}

	next, _ := m.sendUserMessage("fix the round limit")
	m = next.(Model)
	if m.startScreenShowing() {
		t.Fatal("the screen survived the first turn")
	}

	m.startNewSession()
	if len(m.transcript) != 0 {
		t.Fatal("/clear should empty the transcript")
	}
	if m.startScreenShowing() {
		t.Fatal("the screen came back on /clear after a turn had run")
	}
	// The turn is still notionally in flight after sendUserMessage; back at
	// rest, the empty transcript falls through to the plain welcome line.
	m.setTurnState(stateInput)
	if !strings.Contains(startText(m), "ask for anything") {
		t.Fatalf("a cleared session should fall back to the welcome line:\n%s", startText(m))
	}
}

func TestStartScreen_ClearOfAGenuinelyEmptySessionKeepsIt(t *testing.T) {
	m := startModel(t, startFixture())
	m.startNewSession()
	if !m.startScreenShowing() {
		t.Fatal("nothing had been said, so the session is still new")
	}
}

func TestStartScreen_LoadedConversationSpendsIt(t *testing.T) {
	m := startModel(t, startFixture())
	m.loadConversation([]llm.Message{
		{Role: llm.RoleUser, Content: "hi"},
		{Role: llm.RoleAssistant, Content: "hello"},
	})
	m.startNewSession()
	if m.startScreenShowing() {
		t.Fatal("a session with a past is not new again once it is cleared")
	}
}

func TestStartScreen_ArrowsMoveThePointerAndEnterRunsTheOffer(t *testing.T) {
	m := startModel(t, startFixture())
	if m.startFocus != 0 {
		t.Fatalf("focus starts at %d, want 0", m.startFocus)
	}

	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = updated.(Model)
	if m.startFocus != 1 {
		t.Fatalf("down moved focus to %d, want 1", m.startFocus)
	}
	// The pane the reader sees is the viewport's lines, not a fresh render:
	// the marker has to be on the second offer there, or the pointer moved
	// in state and nowhere else.
	if row := startPointerRow(m); !strings.Contains(row, "explain what changed") {
		t.Fatalf("after down the marker should stand on the second offer, it is on %q", row)
	}
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	m = updated.(Model)
	if m.startFocus != 0 {
		t.Fatalf("up moved focus to %d, want 0", m.startFocus)
	}
	if row := startPointerRow(m); !strings.Contains(row, "pick up") {
		t.Fatalf("after up the marker should be back on the first offer, it is on %q", row)
	}
	// The pointer does not run off either end of the list.
	for range 5 {
		updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
		m = updated.(Model)
	}
	if m.startFocus != 0 {
		t.Fatalf("focus ran off the top to %d", m.startFocus)
	}
	for range 9 {
		updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
		m = updated.(Model)
	}
	if m.startFocus != 2 {
		t.Fatalf("focus ran off the bottom to %d", m.startFocus)
	}
	if row := startPointerRow(m); !strings.Contains(row, "quality gate") {
		t.Fatalf("the marker should have followed the pointer to the third offer, it is on %q", row)
	}

	// Enter on a read-only offer sends it as an ordinary message, through the
	// same submit path typing it would take.
	m.startFocus = 1
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(Model)
	if len(m.transcript) == 0 || m.transcript[0].kind != entryUser {
		t.Fatalf("enter did not send the offer: %+v", m.transcript)
	}
	if !strings.Contains(m.transcript[0].text, "explain what changed in the working tree") {
		t.Fatalf("enter sent %q", m.transcript[0].text)
	}
}

func TestStartScreen_EnterOnTheResumeOfferLoadsThatSession(t *testing.T) {
	db, err := storage.OpenPath(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	saved := []llm.Message{
		{Role: llm.RoleUser, Content: "where were we"},
		{Role: llm.RoleAssistant, Content: "right here"},
	}
	if err := db.SaveChat("loop refactor", saved); err != nil {
		t.Fatal(err)
	}
	info := startFixture()
	info.Recent.Name = "loop refactor"

	m := startModel(t, info)
	m.wiring.DB = db
	m.bindStores()
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(Model)

	view := startText(m)
	if !strings.Contains(view, "right here") {
		t.Fatalf("the saved session was not loaded:\n%s", view)
	}
	if m.startScreenShowing() {
		t.Fatal("loading a session should spend the start screen")
	}
}

func TestStartScreen_TypingDismissesTheListAndGivesTheKeysBack(t *testing.T) {
	m := startModel(t, startFixture())
	m.input.SetValue("what does this project do")

	if m.startChoosing() {
		t.Fatal("the list still claims the keys with a draft in the input")
	}
	view := startText(m)
	if strings.Contains(view, "[↑↓]") || strings.Contains(view, "worth doing first") {
		t.Fatalf("the dismissed list left its chrome behind:\n%s", view)
	}
	if !strings.Contains(view, "go 1.24") {
		t.Fatalf("dismissing the list took the facts with it:\n%s", view)
	}
	// Enter is the input's again, so the draft is sent rather than an offer.
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(Model)
	if len(m.transcript) == 0 || m.transcript[0].text != "what does this project do" {
		t.Fatalf("enter did not send the draft: %+v", m.transcript)
	}
}

func TestStartScreen_HistoryKeepsTheArrowsOnceThereIsHistory(t *testing.T) {
	m := startModel(t, startFixture())
	m.recordInput("an earlier message")
	m.spendStartScreen()

	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	m = updated.(Model)
	if m.input.Value() != "an earlier message" {
		t.Fatalf("up should browse the input history, got %q", m.input.Value())
	}
}

func TestStartScreen_AbsentSurveyKeepsThePlainWelcome(t *testing.T) {
	m := New([]llm.Message{{Role: llm.RoleSystem, Content: "sys"}}, mockStream, Wiring{})
	m.width = 80
	if !strings.Contains(ansi.Strip(m.renderHistory()), "ask for anything") {
		t.Fatal("a model with no survey should keep the welcome line")
	}
}

func TestAgoLabel_CoarsestUnitThatIsStillTrue(t *testing.T) {
	now := startNow
	for _, tc := range []struct {
		d    time.Duration
		want string
	}{
		{20 * time.Second, "just now"},
		{4 * time.Minute, "4m ago"},
		{90 * time.Minute, "1h ago"},
		{50 * time.Hour, "2d ago"},
	} {
		if got := agoLabel(now.Add(-tc.d), now); got != tc.want {
			t.Fatalf("agoLabel(-%s) = %q, want %q", tc.d, got, tc.want)
		}
	}
}

// countOffers counts the suggestion rows in a rendered screen: every row that
// opens with the pointer or the two-space gutter and then one of the glyphs
// an offer can carry — picking something up, a read, or the one that writes.
func countOffers(view string) int {
	n := 0
	for _, line := range strings.Split(view, "\n") {
		for _, prefix := range []string{"❯ ", "  ⚙ ", "  ✎ ", "  pick up"} {
			if strings.HasPrefix(line, prefix) {
				n++
				break
			}
		}
	}
	return n
}

// The one clause that changes how every other one on the line should be
// read: the branch, the dirty count and the tree are partly somebody else's.
func TestStartScreen_SaysWhenAnotherSessionIsOpenHere(t *testing.T) {
	info := startFixture()
	info.Project.Sibling = startSibling
	view := startText(startModel(t, info))
	if !strings.Contains(view, "another session open here since 10:32") {
		t.Fatalf("the screen never says somebody else is here:\n%s", view)
	}

	if view := startText(startModel(t, startFixture())); strings.Contains(view, "another session") {
		t.Fatalf("a session alone in a checkout has no sibling to name:\n%s", view)
	}
}

// The offer can be a conversation older than the last one, because the store
// steps past a slot another running session is autosaving into. The row says
// which it is and why, so the offer never reads as the last conversation
// having lost the turns still being added to it somewhere else.
func TestStartScreen_SaysWhyTheOfferIsNotTheLastConversation(t *testing.T) {
	info := startFixture()
	info.Recent.Held = true
	view := startText(startModel(t, info))
	if !strings.Contains(view, "pick up (last session)") {
		t.Fatalf("the offer went missing:\n%s", view)
	}
	if !strings.Contains(view, "elsewhere") {
		t.Fatalf("the row never says why it is not the last conversation:\n%s", view)
	}

	if view := startText(startModel(t, startFixture())); strings.Contains(view, "elsewhere") {
		t.Fatalf("an offer that stepped past nothing should not explain itself:\n%s", view)
	}
}

// The fact line drops clauses from the right, so the clause that survives a
// narrow terminal has to be this one rather than the package count.
func TestStartScreen_TheSiblingClauseOutlivesTheNarrowHeader(t *testing.T) {
	info := startFixture()
	info.Project.Sibling = startSibling
	facts := startFacts(info.Project)
	if len(facts) < 1 || !strings.Contains(facts[0].Text, "another session open here") {
		t.Fatalf("the clause should open the line, got %+v", facts)
	}
}

// The first session says how to ask, how to back out and how to stop, in the
// register's spellings, and a session the CLI did not mark says none of it.
// The mark is on the facts already supplied, so a host with no start screen
// is left exactly as it was.
func TestStartScreen_TheFirstSessionSaysThreeThings(t *testing.T) {
	block := []string{
		"enter sends what you type",
		"esc backs out of anything and never loses work",
		"ctrl+c twice stops a run",
	}
	first := startModel(t, startFixture()).WithFirstRun()
	view := startText(first)
	for _, line := range block {
		if !strings.Contains(view, line) {
			t.Fatalf("the first session never says %q:\n%s", line, view)
		}
	}
	later := startText(startModel(t, startFixture()))
	for _, line := range block {
		if strings.Contains(later, line) {
			t.Fatalf("a later session says %q:\n%s", line, later)
		}
	}
	if bare := New(nil, mockStream, Wiring{}).WithFirstRun(); bare.start != nil {
		t.Fatal("marking a model with no start screen gave it one")
	}
	// The mark is a copy: the model it came from is not a first session.
	plain := startModel(t, startFixture())
	_ = plain.WithFirstRun()
	if plain.start.FirstRun {
		t.Fatal("marking a copy wrote through to the model it was copied from")
	}
}

// The key row is one row, led by the clause that is not a key, and the
// doubled spellings are left to the key list the frame's foot offers. The
// screen draws no second row under it.
func TestStartScreen_TheKeyRowIsOneRow(t *testing.T) {
	view := startText(startModel(t, startFixture()))
	var row string
	for _, line := range strings.Split(view, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "or just type what you want") {
			row = strings.TrimSpace(line)
		}
	}
	want := "or just type what you want · [↑↓] choose · [enter] start · [ctrl+/] find"
	if row != want {
		t.Fatalf("key row = %q, want %q:\n%s", row, want, view)
	}
	if strings.Contains(view, "shift+") {
		t.Fatalf("a doubled spelling is still on the screen:\n%s", view)
	}
}

// The face is sized by the transcript pane rather than by the window, because
// the offers it would be taking rows from are laid out in the pane. A window
// tall enough for the wordmark and a pane that is not is exactly the case a
// window-sized breakpoint gets wrong.
func TestStartScreen_TheFaceIsSizedByThePaneNotTheWindow(t *testing.T) {
	tall := startText(startModel(t, startFixture()))
	if !strings.Contains(tall, "▄▀▀▀") {
		t.Fatalf("a tall window should wear the wordmark:\n%s", tall)
	}

	m := New([]llm.Message{{Role: llm.RoleSystem, Content: "sys"}}, mockStream, Wiring{Start: new(startFixture())})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 18})
	short := startText(updated.(Model))
	if strings.Contains(short, "▄▀▀▀") {
		t.Fatalf("a short pane has no rows to spend on three of them:\n%s", short)
	}
	if !strings.Contains(short, "shhh ─") {
		t.Fatalf("the short pane should still say whose screen it is:\n%s", short)
	}
}

// A wording the checkout supplied is words the reader never wrote, so the
// screen names them beside the settings file for the same reason.
func TestStartScreen_NamesTheWordingsTheCheckoutSupplied(t *testing.T) {
	info := startFixture()
	info.Wordings = []string{"steer", "todo_review"}
	view := startText(startModel(t, info))
	for _, want := range []string{"wordings", project.PromptsDir, "steer, todo_review"} {
		if !strings.Contains(view, want) {
			t.Errorf("the screen does not say %q:\n%s", want, view)
		}
	}
	// A session running the built-in words says nothing: a row that is on
	// every screen is a row nobody reads.
	if plain := startText(startModel(t, startFixture())); strings.Contains(plain, "wordings") {
		t.Errorf("a session that replaced no wording still has the row:\n%s", plain)
	}
}

// A key the checkout's file named and the load did not read is said on the
// settings row, by name for one or two and by count past that, so a person who
// wrote a restriction there is not left believing it is in force.
func TestStartScreen_NamesTheKeysTheSettingsFileHadNotRead(t *testing.T) {
	for _, tc := range []struct {
		not  []NotReadKey
		want string
	}{
		{[]NotReadKey{{Key: "web.allow_hosts"}}, "not read: web.allow_hosts · this checkout's own, over yours · /status says why"},
		{[]NotReadKey{{Key: "web.allow_hosts"}, {Key: "todo.root"}}, "not read: web.allow_hosts, todo.root"},
		{[]NotReadKey{{Key: "behavior.scope_dirs"}, {Key: "behavior.scope_dirs"}}, "not read: behavior.scope_dirs ·"},
		{[]NotReadKey{{Key: "a.b"}, {Key: "c.d"}, {Key: "e.f"}}, "not read: 3 keys · this checkout's own, over yours · /status says why"},
	} {
		info := startFixture()
		info.Project.ConfigFile = ".shhh/config.toml"
		info.NotRead = tc.not
		if view := startText(startModel(t, info)); !strings.Contains(view, tc.want) {
			t.Errorf("the settings row lacks %q:\n%s", tc.want, view)
		}
	}
	info := startFixture()
	info.Project.ConfigFile = ".shhh/config.toml"
	if view := startText(startModel(t, info)); strings.Contains(view, "not read") {
		t.Errorf("a file with nothing skipped says something was:\n%s", view)
	}
}

// On a narrow pane the row clips, so the verdict leads and a long key or a
// pair of them cannot push it off.
func TestStartScreen_TheNotReadVerdictSurvivesANarrowPane(t *testing.T) {
	long := "mcp.servers." + strings.Repeat("n", 48)
	for name, not := range map[string][]NotReadKey{
		"a pair":        {{Key: "web.allow_hosts"}, {Key: "behavior.scope_dirs"}},
		"a long key":    {{Key: long}},
		"two long ones": {{Key: "behavior.classifier_threshold"}, {Key: "behavior.classifier_backend"}},
	} {
		info := startFixture()
		info.Project.ConfigFile = ".shhh/config.toml"
		info.NotRead = not
		m := New([]llm.Message{{Role: llm.RoleSystem, Content: "sys"}}, mockStream, Wiring{Start: new(info)})
		updated, _ := m.Update(tea.WindowSizeMsg{Width: 60, Height: 40})
		view := startText(updated.(Model))
		for _, line := range strings.Split(view, "\n") {
			if strings.Contains(line, "not read") {
				t.Logf("%s: %s", name, line)
			}
		}
		if !strings.Contains(view, "not read") {
			t.Errorf("%s: the row lost its verdict at 60 columns:\n%s", name, view)
		}
	}
}

// A session opened in a directory that is part of no project reads a backlog
// that is somewhere else, and the screen says where. A list whose location
// the reader cannot account for is a list they cannot trust they are adding
// to. See docs/capabilities/todo.md#where-the-backlog-lives.
func TestStartScreen_NamesTheBacklogWhenItIsNotThisProjects(t *testing.T) {
	info := startFixture()
	if strings.Contains(startText(startModel(t, info)), "backlog") {
		t.Fatal("a project whose backlog is its own says nothing here")
	}
	info.Backlog = "~/.config/shhh/todo/backlog"
	view := startText(startModel(t, info))
	if !strings.Contains(view, "~/.config/shhh/todo/backlog") ||
		!strings.Contains(view, "part of no project") {
		t.Fatalf("the screen should name the backlog and why it is there:\n%s", view)
	}
}

// The pointer chords are the other route to an offer, and they are the same
// route: the marker moves, and shift+→ runs what enter would.
func TestStartScreen_ThePointerChordsChooseAndOpenAnOffer(t *testing.T) {
	m := startModel(t, startFixture())
	for range 2 {
		updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModShift})
		m = updated.(Model)
	}
	if row := startPointerRow(m); !strings.Contains(row, "quality gate") {
		t.Fatalf("shift+↓ twice should put the marker on the third offer, it is on %q", row)
	}
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModShift})
	m = updated.(Model)
	if row := startPointerRow(m); !strings.Contains(row, "explain what changed") {
		t.Fatalf("shift+↑ should step back to the second offer, it is on %q", row)
	}
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModShift})
	m = updated.(Model)
	if len(m.transcript) == 0 || !strings.Contains(m.transcript[0].text, "explain what changed in the working tree") {
		t.Fatalf("shift+→ should run the pointed offer as enter does: %+v", m.transcript)
	}
	if m.state == stateFocus {
		t.Fatal("running an offer must not move the keyboard")
	}
}

// An offer is a click target: it names one line of input and enter already
// runs it. The rest of the screen is not.
func TestStartScreen_AClickOnAnOfferRunsItAndTheChromeIsInert(t *testing.T) {
	m := startModel(t, startFixture())
	m.pointer.mouseOn = true
	m.copyFn = (&clip{}).fn()
	m.viewport.SetLines(m.renderHistoryLines())

	x, y := at(t, m, lineOf(t, m, "Some things worth doing first"), 4)
	m = click(t, m, x, y)
	if len(m.transcript) != 0 {
		t.Fatalf("the lead is not an offer, yet a click on it sent %+v", m.transcript)
	}
	x, y = at(t, m, lineOf(t, m, "[↑↓]"), 4)
	m = click(t, m, x, y)
	if len(m.transcript) != 0 {
		t.Fatalf("the hint is not an offer, yet a click on it sent %+v", m.transcript)
	}

	// A press on an offer that comes up somewhere else is a drag, and a
	// drag runs nothing.
	line := lineOf(t, m, "explain what changed")
	x, y = at(t, m, line, 4)
	next, _ := m.Update(mousePress(x, y))
	m = next.(Model)
	next, _ = m.Update(mouseRelease(x, y+2))
	m = next.(Model)
	if len(m.transcript) != 0 {
		t.Fatalf("a drag off an offer should run nothing, sent %+v", m.transcript)
	}

	m.input.SetValue("half a sentence")
	m.viewport.SetLines(m.renderHistoryLines())
	if _, _, ok := m.startOfferLine(line); ok {
		t.Fatal("with a draft the list is dismissed, so there is no offer to click")
	}
	m.input.Reset()
	m.viewport.SetLines(m.renderHistoryLines())

	m = click(t, m, x, y)
	if len(m.transcript) == 0 || !strings.Contains(m.transcript[0].text, "explain what changed in the working tree") {
		t.Fatalf("a click on the second offer should run it as enter would: %+v", m.transcript)
	}
	if m.startFocus != 1 {
		t.Fatalf("the pointer should have gone to the clicked offer first, it is on %d", m.startFocus)
	}
	if m.state == stateFocus {
		t.Fatal("a click never takes the keyboard")
	}
}

func TestStartScreen_ComesBackWholeWhenASurfaceCloses(t *testing.T) {
	m := startModel(t, startFixture())
	m.input.SetValue("/safety")
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(Model)
	if !onTab(m, tabSafety) {
		t.Fatalf("the command should have opened the safety screen, state %v", m.state)
	}
	// What the pane held while the surface had it was drawn with a draft in
	// the input, so the list was dismissed. The reader has an empty draft
	// again on the way back, and the pane's rows and columns need not have
	// moved — a rail with nothing on it leaves them exactly as they were —
	// so the return itself has to repaint rather than leaving it to the
	// geometry check in syncViewport.
	m.viewport.SetLines([]string{"a render taken with the list dismissed"})
	m.leaveSurface()
	if m.state != stateInput {
		t.Fatalf("leaving the surface should hand the screen back, state %v", m.state)
	}
	pane := ansi.Strip(m.viewport.View())
	if !strings.Contains(pane, "worth doing first") {
		t.Fatalf("the start screen came back without its list:\n%s", pane)
	}
}

// startRows is the offers' titles and the line of input behind each, in the
// order the screen draws them.
func startRows(m Model) (titles, actions []string) {
	screen, actions := m.startScreen()
	for _, s := range screen.Suggestions {
		titles = append(titles, s.Title)
	}
	return titles, actions
}

func TestStart_OffersTheNextReadyItem(t *testing.T) {
	info := startFixture()
	info.Recent = StartRecent{}
	info.Project.Dirty = 0
	info.Ready = StartReady{Present: true, Slug: "cache-ttl", Title: "Give the cache a lifetime", Noun: "story"}
	m := startModel(t, info)

	titles, actions := startRows(m)
	if len(titles) != 3 || titles[0] != "read cache-ttl and say what it would take" {
		t.Fatalf("offers = %q, want the ready item first of three", titles)
	}
	view := startText(m)
	if !strings.Contains(view, "Give the cache a lifetime") || !strings.Contains(view, "reads only, no writes") {
		t.Fatalf("the offer lacks the item's title or its cost:\n%s", view)
	}
	// A prompt naming the item in the profile's words, not a run of it.
	if !strings.Contains(actions[0], "story cache-ttl") || strings.HasPrefix(actions[0], "/") {
		t.Fatalf("action = %q, want a prompt naming the story", actions[0])
	}

	// A dirty tree keeps the first row: the item takes the second.
	info.Project.Dirty = 3
	titles, _ = startRows(startModel(t, info))
	if len(titles) != 3 || titles[0] != "explain what changed in the working tree" ||
		titles[1] != "read cache-ttl and say what it would take" {
		t.Fatalf("dirty offers = %q", titles)
	}

	// The resume has the first row, so a dirty tree keeps the only read-only
	// one and the item has no row; a clean tree gives it to the item.
	info.Recent = startFixture().Recent
	titles, _ = startRows(startModel(t, info))
	if len(titles) != 3 || titles[1] != "explain what changed in the working tree" {
		t.Fatalf("resume and dirty offers = %q", titles)
	}
	info.Project.Dirty = 0
	titles, _ = startRows(startModel(t, info))
	if len(titles) != 3 || titles[1] != "read cache-ttl and say what it would take" {
		t.Fatalf("resume and clean offers = %q", titles)
	}

	// No backlog, or none ready: as it was.
	info.Ready = StartReady{}
	titles, _ = startRows(startModel(t, info))
	if titles[1] != "walk me through what this project does" {
		t.Fatalf("offers without a ready item = %q", titles)
	}
}

func TestStart_OffersTheBranchInFlight(t *testing.T) {
	info := startFixture()
	info.Recent = StartRecent{}
	info.Project.Dirty = 0
	info.Ready = StartReady{Present: true, Slug: "cache-ttl", Title: "Give the cache a lifetime"}
	const branch = "review what this branch changes before it goes up"

	// Unpushed commits are the work in hand: they outrank the queue.
	info.Branch = StartBranch{Ahead: 2}
	m := startModel(t, info)
	titles, _ := startRows(m)
	if titles[0] != branch || titles[1] != "read cache-ttl and say what it would take" {
		t.Fatalf("unpushed offers = %q, want the branch first", titles)
	}
	if view := startText(m); !strings.Contains(view, "2 commits ahead · not pushed") {
		t.Fatalf("the branch offer lacks its detail:\n%s", view)
	}

	// Pushed, it is work already out of hand and the item outranks it.
	info.Branch = StartBranch{Ahead: 1, Pushed: true}
	m = startModel(t, info)
	titles, _ = startRows(m)
	if titles[0] != "read cache-ttl and say what it would take" || titles[1] != branch {
		t.Fatalf("pushed offers = %q, want the item first", titles)
	}
	if view := startText(m); !strings.Contains(view, "1 commit ahead · pushed") {
		t.Fatalf("the pushed branch offer lacks its detail:\n%s", view)
	}

	// Always three rows.
	if n := countOffers(startText(m)); n != 3 {
		t.Fatalf("offers = %d, want 3", n)
	}
}
