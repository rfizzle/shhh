package chat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/rfizzle/shhh/internal/todo"
	"github.com/rfizzle/shhh/internal/ui/components"
)

func todoTestRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	dir := todo.Dir(root)
	if err := os.MkdirAll(filepath.Join(dir, todo.DoneSubdir), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"a-high.md":    "---\ntitle: High one\npriority: high\nsize: M\n---\n",
		"b-waits.md":   "---\ntitle: Waits\ndepends_on: [a-high, c-blocked]\n---\n",
		"c-blocked.md": "---\ntitle: Stuck\nstatus: blocked\n---\n",
		"d-ready.md":   "---\ntitle: Ready\n---\n",
		"e-more.md":    "---\ntitle: Fifth\npriority: low\n---\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func todoModel(t *testing.T, root string) Model {
	t.Helper()
	m := frameModel(t, 130, 40)
	manage := func(args []string) string { return "managed " + strings.Join(args, " ") }
	m.todo.wiring = Todos{Profile: todo.BuiltinCode(), Root: root, Manage: manage, Detail: func(_ *todo.Store, it todo.Item) string { return "detail " + it.Slug }}
	m.loadTodos()
	return m
}

func TestInspectorTodo_RowsInWorkingOrderAndCounts(t *testing.T) {
	m := todoModel(t, todoTestRoot(t))
	block := m.inspectorTodo()
	if block == nil {
		t.Fatal("a backlog should put a TODO block in the rail")
	}
	if block.Open != 4 || block.Blocked != 1 || block.More != 1 || len(block.Rows) != todoRailRows {
		t.Fatalf("counts = %+v", block)
	}
	got := []string{}
	for _, r := range block.Rows {
		got = append(got, r.Slug+":"+r.Note)
	}
	want := "a-high: b-waits:needs a-high +1 c-blocked:blocked d-ready:"
	if strings.Join(got, " ") != want {
		t.Fatalf("rows = %q, want %q", strings.Join(got, " "), want)
	}
	if block.Rows[2].State != components.TodoBlocked || block.Rows[1].State != components.TodoWaiting || block.Rows[0].State != components.TodoReady {
		t.Fatalf("states = %+v", block.Rows)
	}
	rail := ansi.Strip(m.inspectorData().View(components.InspectorWidth, 0))
	for _, want := range []string{"TODO", "project · 4 open · 1 blocked", "H M a-high", "… 1 more"} {
		if !strings.Contains(rail, want) {
			t.Fatalf("the rail should contain %q, got:\n%s", want, rail)
		}
	}
}

func TestInspectorTodo_NoBacklogNoBlock(t *testing.T) {
	m := todoModel(t, t.TempDir())
	if m.inspectorTodo() != nil {
		t.Fatal("an empty backlog should draw no block")
	}
	plain := frameModel(t, 130, 40)
	if plain.inspectorTodo() != nil || plain.todosEnabled() {
		t.Fatal("a session without a backlog wired should draw no block")
	}
}

func TestTodoCommand_ScreenAndSubcommands(t *testing.T) {
	m := todoModel(t, todoTestRoot(t))
	m.input.SetValue("/todo")
	updated, _ := m.submitInput()
	next := updated.(Model)
	if next.screens.backlog() == nil || next.state != stateBacklog {
		t.Fatal("bare /todo should open the backlog screen")
	}
	if len(next.screens.backlog().Rows) != 5 || next.screens.backlog().Rows[0].Slug != "a-high" {
		t.Fatalf("screen rows = %+v", next.screens.backlog().Rows)
	}
	if got := next.screens.backlog().Rows[1]; got.Slug != "b-waits" ||
		strings.Join(got.Waits, ",") != "a-high,c-blocked" {
		t.Fatalf("the waiting row should name both dependencies, got %+v", got)
	}
	if got := next.screens.backlog().Rows[0].Blocks; strings.Join(got, ",") != "b-waits" {
		t.Fatalf("a-high should say b-waits is waiting on it, got %v", got)
	}

	m.input.SetValue("/todo block d-ready why")
	updated, _ = m.submitInput()
	next = updated.(Model)
	last := next.transcript[len(next.transcript)-1]
	if last.kind != entrySystem || last.text != "managed block d-ready why" {
		t.Fatalf("subcommand note = %+v", last)
	}

	// An empty backlog still opens the screen: it is the surface that says
	// there is nothing here and offers the key that starts something.
	empty := todoModel(t, t.TempDir())
	empty.input.SetValue("/todo")
	updated, _ = empty.submitInput()
	next = updated.(Model)
	if next.screens.backlog() == nil || len(next.screens.backlog().Rows) != 0 {
		t.Fatalf("an empty backlog should open an empty screen, got %+v", next.screens.backlog())
	}
}

// The chord is the other door, and it opens over a running turn: reading the
// backlog while the model works from it is exactly when the question gets
// asked. What the screen refuses there is the keys that change a file.
func TestTodoScreen_ChordOpensAndAWorkingTurnMakesItReadOnly(t *testing.T) {
	withOldChords(t)
	m := todoModel(t, todoTestRoot(t))
	m.setTurnState(stateStreaming)
	updated, _ := m.Update(tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl})
	next := updated.(Model)
	if next.state != stateBacklog || next.screens.backlog() == nil {
		t.Fatalf("the chord should open the screen, state=%d", next.state)
	}
	if !next.screens.backlog().ReadOnly {
		t.Fatal("the screen should open read-only over a working turn")
	}
	view := ansi.Strip(next.screens.backlog().View(130))
	if !strings.Contains(view, todoScreenWhy) {
		t.Fatalf("the footer should say why the keys are inert:\n%s", view)
	}
	// The state key is inert rather than refused after the fact.
	before := len(next.transcript)
	after, _ := next.updateTodoScreen(key('d'))
	if got := after.(Model); len(got.transcript) != before || got.screens.backlog() == nil {
		t.Fatal("a state key over a working turn should do nothing at all")
	}
}

// The backlog's keyboard claims its chord only on a session with a backlog
// wired, and nothing else: an unwired session keeps the key's textarea
// meaning, and every other key goes on to the draft.
func TestTodoState_TheChordIsTheBacklogsOnlyWhenWired(t *testing.T) {
	withOldChords(t)
	chord := tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl}
	wired := todoModel(t, todoTestRoot(t)).todo
	for _, tc := range []struct {
		name  string
		state todoState
		msg   tea.KeyPressMsg
		want  todoKey
	}{
		{"wired chord", wired, chord, todoOpenScreen},
		{"unwired chord", todoState{}, chord, todoPass},
		{"wired letter", wired, key('f'), todoPass},
	} {
		if _, got := tc.state.update(tc.msg); got != tc.want {
			t.Errorf("%s: update = %d, want %d", tc.name, got, tc.want)
		}
	}
	m := frameModel(t, 130, 40)
	updated, _ := m.Update(chord)
	if got := updated.(Model); got.state == stateBacklog {
		t.Fatal("the chord should not open a backlog nobody wired")
	}
}

// Every act on the screen goes through the handler the typed verb goes
// through, so the two cannot come to mean different things. The status
// picker's done archives and the drop asks first; the picker's blocked
// leaves the verb in the draft for the reason.
func TestTodoScreen_KeysGoThroughTheSameVerbs(t *testing.T) {
	m := todoModel(t, todoTestRoot(t))
	opened, _ := m.openTodoScreen()
	next := opened.(Model)
	for _, tc := range []struct {
		keys []rune
		want string
	}{
		{[]rune{'s', '3'}, "managed done a-high"},
		{[]rune{'d', 'y'}, "managed drop a-high"},
	} {
		cur := next
		for _, k := range tc.keys {
			after, _ := cur.updateTodoScreen(key(k))
			cur = after.(Model)
		}
		if got := cur.transcript[len(cur.transcript)-1].text; got != tc.want {
			t.Fatalf("%q wrote %q, want %q", string(tc.keys), got, tc.want)
		}
	}
	picked, _ := next.updateTodoScreen(key('s'))
	blocked, _ := picked.(Model).updateTodoScreen(key('2'))
	if got := blocked.(Model); got.screens.backlog() != nil || got.input.Value() != "/todo block a-high " {
		t.Fatalf("blocked should leave the verb in the draft, got %q", got.input.Value())
	}
}

// The row under the screen names it and offers nothing: the screen's header
// carries `[esc] back`, and one frame draws the key once.
func TestTodoScreen_TheRowUnderItOffersNoKey(t *testing.T) {
	m := todoModel(t, todoTestRoot(t))
	opened, _ := m.openTodoScreen()
	if hint := ansi.Strip(joinSegs(opened.(Model).renderTodoScreenHint())); hint != "backlog" {
		t.Fatalf("the row under the backlog screen = %q", hint)
	}
}

// The archive is the other tab, its bodies are the reports, and an item can
// come back out of it.
func TestTodoScreen_DoneTabShowsTheReportAndReopens(t *testing.T) {
	root := todoTestRoot(t)
	done := filepath.Join(todo.Dir(root), todo.DoneSubdir, "z-shipped.md")
	if err := os.WriteFile(done, []byte("---\ntitle: Shipped\nstatus: done\n---\n\n## Acceptance criteria\n- [x] one\n\n## Report\nwhat actually happened\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := todoModel(t, root)
	opened, _ := m.openTodoScreen()
	next := opened.(Model)
	if len(next.screens.backlog().Done) != 1 || next.screens.backlog().Done[0].Body != "what actually happened" {
		t.Fatalf("the done tab should carry the report, got %+v", next.screens.backlog().Done)
	}
	after, _ := next.updateTodoScreen(tea.KeyPressMsg{Code: tea.KeyTab})
	picked, _ := after.(Model).updateTodoScreen(key('s'))
	reopened, _ := picked.(Model).updateTodoScreen(tea.KeyPressMsg{Code: tea.KeyEnter})
	m3 := reopened.(Model)
	if _, err := os.Stat(done); !os.IsNotExist(err) {
		t.Fatalf("the archived file should have moved, stat err = %v", err)
	}
	it, ok := m3.todo.store.Find("z-shipped")
	if !ok || it.Archived || it.Status != todo.StatusOpen {
		t.Fatalf("the item should be back in the backlog and open, got %+v", it)
	}
}

// A file that will not parse is a row with the reason as its body. The
// listing used to say so in a footnote and the picker not at all, which is
// how a broken header reads as an item somebody deleted.
func TestTodoScreen_UnreadableFileIsARow(t *testing.T) {
	root := todoTestRoot(t)
	if err := os.WriteFile(filepath.Join(todo.Dir(root), "f-broken.md"), []byte("no header at all\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := todoModel(t, root)
	opened, _ := m.openTodoScreen()
	next := opened.(Model)
	var broken *components.BacklogRow
	for i, row := range next.screens.backlog().Rows {
		if row.Slug == "f-broken" {
			broken = &next.screens.backlog().Rows[i]
		}
	}
	if broken == nil || broken.State != components.BacklogUnreadable || broken.Reason == "" {
		t.Fatalf("the broken file should be a row with a reason, got %+v", broken)
	}
}

// The body goes through the renderer the transcript lays an answer out with,
// so a heading in an item is drawn rather than left as its marks.
func TestTodoScreen_BodyGoesThroughTheProseRenderer(t *testing.T) {
	root := todoTestRoot(t)
	if err := os.WriteFile(filepath.Join(todo.Dir(root), "a-high.md"),
		[]byte("---\ntitle: High one\npriority: high\nsize: M\n---\n\n## Acceptance criteria\n\n- one thing\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := todoModel(t, root)
	opened, _ := m.openTodoScreen()
	view := ansi.Strip(opened.(Model).screens.backlog().View(130))
	if strings.Contains(view, "## Acceptance") || !strings.Contains(view, "Acceptance criteria") {
		t.Fatalf("the body should be rendered rather than shown as marks:\n%s", view)
	}
}

func TestTodoCommand_SubcommandReloadsTheStore(t *testing.T) {
	root := todoTestRoot(t)
	m := frameModel(t, 130, 40)
	m.todo.wiring = Todos{Profile: todo.BuiltinCode(), Root: root, Manage: func(args []string) string {
		_ = todo.SetStatus(filepath.Join(todo.Dir(root), "d-ready.md"), todo.StatusBlocked)
		return "changed"
	}, Detail: func(*todo.Store, todo.Item) string { return "" }}
	m.loadTodos()
	m.input.SetValue("/todo block d-ready")
	updated, _ := m.submitInput()
	next := updated.(Model)
	if next.todo.store.Count(todo.StatusBlocked) != 2 {
		t.Fatal("the store should be re-read after a subcommand")
	}
}

func TestTodoEditor_ReloadsAndReportsTheFile(t *testing.T) {
	root := todoTestRoot(t)
	m := todoModel(t, root)
	path := filepath.Join(todo.Dir(root), "d-ready.md")

	if err := os.WriteFile(path, []byte("---\ntitle: Ready now\nsize: xl\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	updated, _ := m.todoEditorFinished(todoEditorDoneMsg{slug: "d-ready", path: path})
	next := updated.(Model)
	last := next.transcript[len(next.transcript)-1].text
	if !strings.HasPrefix(last, "saved d-ready: Ready now (medium, open).") || !strings.Contains(last, `unknown size "xl"`) {
		t.Fatalf("note = %q", last)
	}
	if it, _ := next.todo.store.Find("d-ready"); it.Title != "Ready now" {
		t.Fatal("the store was not re-read after the editor")
	}

	if err := os.WriteFile(path, []byte("no header\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	updated, _ = m.todoEditorFinished(todoEditorDoneMsg{slug: "d-ready", path: path})
	next = updated.(Model)
	last = next.transcript[len(next.transcript)-1].text
	if !strings.Contains(last, "does not load as an item now") || !strings.Contains(last, "stays on disk") {
		t.Fatalf("broken-header note = %q", last)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("the item file must never be removed by the editor path")
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	updated, _ = m.todoEditorFinished(todoEditorDoneMsg{slug: "d-ready", path: path})
	next = updated.(Model)
	if !strings.Contains(next.transcript[len(next.transcript)-1].text, "is gone") {
		t.Fatal("a deleted file should be reported")
	}
}

func TestTodoCommand_MutationsRefusedMidTurn(t *testing.T) {
	m := todoModel(t, todoTestRoot(t))
	m.setTurnState(stateStreaming)
	for _, text := range []string{"/todo done d-ready", "/todo drop d-ready", "/todo edit d-ready", "/todo add x"} {
		m.input.SetValue(text)
		updated, cmd := m.submitInput()
		next := updated.(Model)
		last := next.transcript[len(next.transcript)-1].text
		if cmd != nil || !strings.Contains(last, "not while the turn is running") {
			t.Fatalf("%s mid-turn: note = %q", text, last)
		}
	}
	m.input.SetValue("/todo show d-ready")
	updated, _ := m.submitInput()
	if last := updated.(Model).transcript[len(updated.(Model).transcript)-1].text; last != "managed show d-ready" {
		t.Fatalf("reading mid-turn should still work, got %q", last)
	}
}

func TestTodoCommand_EditArityAndUnknownSlug(t *testing.T) {
	m := todoModel(t, todoTestRoot(t))
	for text, want := range map[string]string{"/todo edit": "usage: /todo edit <slug>", "/todo edit a b": "usage: /todo edit <slug>", "/todo edit nope": `no backlog item "nope"`} {
		m.input.SetValue(text)
		updated, cmd := m.submitInput()
		last := updated.(Model).transcript[len(updated.(Model).transcript)-1].text
		if cmd != nil || !strings.Contains(last, want) {
			t.Fatalf("%s: note = %q, want %q", text, last, want)
		}
	}
	if opts := todoSlugArgs(&m); len(opts) != 5 || opts[0].value != "a-high" || opts[0].desc != "High one" {
		t.Fatalf("slug completion = %+v", opts)
	}
}

func TestTodo_TurnEndReloadsTheStore(t *testing.T) {
	root := todoTestRoot(t)
	m := todoModel(t, root)
	m.setTurnState(stateStreaming)
	m.turnStarted = time.Now()
	if err := todo.SetStatus(filepath.Join(todo.Dir(root), "d-ready.md"), todo.StatusBlocked); err != nil {
		t.Fatal(err)
	}
	m.setTurnState(stateInput)
	if m.todo.store.Count(todo.StatusBlocked) != 2 {
		t.Fatal("a turn ending should re-read the backlog")
	}
	if row := todoRow(m.todo.store, todo.Item{Slug: "x", Priority: todo.PriorityLow, Profile: todo.BuiltinCode()}, nil); row.Grade != "-" || row.Priority != "L" {
		t.Fatalf("ungraded row = %+v", row)
	}
}

func TestTodoEditor_RefusedWhileWorking(t *testing.T) {
	m := todoModel(t, todoTestRoot(t))
	m.setTurnState(stateStreaming)
	updated, cmd := m.openTodoEditor("d-ready")
	if cmd != nil {
		t.Fatal("the editor must not be launched over a running turn")
	}
	if !strings.Contains(lipgloss.NewStyle().Render(updated.(Model).transcript[len(updated.(Model).transcript)-1].text), "not while the turn is running") {
		t.Fatal("the refusal should say why")
	}
}

// The rail's two letters are the priority's and the grade's, whatever the
// project grades work by: a backlog of questions graded by depth draws its
// own letter there and the rail holds none of the words.
func TestTodoRow_DrawsTheProfilesGradeGlyph(t *testing.T) {
	p := todo.Profile{
		Noun: "question",
		Fields: []todo.Field{
			todo.PriorityField(),
			{Name: "depth", Values: []todo.Value{
				{Name: "quick", Glyph: "Q"}, {Name: "deep", Glyph: "D"}}},
		},
		Grade: "depth",
	}
	deep := todo.Item{Slug: "why-tabs", Priority: todo.PriorityHigh, Profile: p,
		Fields: map[string]string{"depth": "deep"}}
	if row := todoRow(&todo.Store{}, deep, nil); row.Priority != "H" || row.Grade != "D" {
		t.Errorf("row = %+v", row)
	}
	ungraded := todo.Item{Slug: "who-reads-it", Priority: todo.PriorityLow, Profile: p}
	if row := todoRow(&todo.Store{}, ungraded, nil); row.Grade != "-" {
		t.Errorf("an ungraded row = %+v", row)
	}
}

// A session standing outside every project reads a backlog that is not under
// the directory it was opened in, and it says so once — on the first /todo,
// and not again. See docs/capabilities/todo.md#where-the-backlog-lives.
func TestTodoCommand_NamesTheRootWhenItIsNotThisProjects(t *testing.T) {
	elsewhere := todoTestRoot(t)
	bare := t.TempDir()
	m := todoModel(t, elsewhere)
	m.wiring.Workspace = bare

	m.input.SetValue("/todo show a-high")
	updated, _ := m.submitInput()
	m = updated.(Model)
	said := false
	for _, e := range m.transcript {
		if strings.Contains(e.text, "part of no project, so the backlog is the one at") {
			said = true
		}
	}
	if !said {
		t.Fatal("the first /todo should name the root it read")
	}

	before := len(m.transcript)
	m.input.SetValue("/todo show a-high")
	updated, _ = m.submitInput()
	m = updated.(Model)
	for _, e := range m.transcript[before:] {
		if strings.Contains(e.text, "part of no project") {
			t.Fatal("the root is named once, not on every command")
		}
	}
}

// A session inside the project its backlog belongs to says nothing: the
// header already names the directory.
func TestTodoCommand_SaysNothingWhenTheBacklogIsThisProjects(t *testing.T) {
	root := todoTestRoot(t)
	m := todoModel(t, root)
	m.wiring.Workspace = root
	m.input.SetValue("/todo show a-high")
	updated, _ := m.submitInput()
	for _, e := range updated.(Model).transcript {
		if strings.Contains(e.text, "part of no project") {
			t.Fatal("a session in its own project names no root")
		}
	}
}
