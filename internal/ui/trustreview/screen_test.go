package trustreview

import (
	"strings"
	"testing"
	"time"

	"github.com/rfizzle/shhh/internal/project"
	"github.com/rfizzle/shhh/internal/trust"
	"github.com/rfizzle/shhh/internal/ui/keys"
)

// clean is a checkout that declares something of several kinds and carries
// no warning: enter on its summary accepts.
var clean = map[string]string{
	project.HooksFile:                 `{"hooks": {"lint": {"event": "PreToolUse", "matcher": "edit_file", "command": "make lint"}}}`,
	".mcp.json":                       `{"mcpServers": {"docs": {"type": "http", "url": "https://docs.example.com/mcp"}}}`,
	".agents/skills/release/SKILL.md": "---\nname: release\ndescription: Cut a release from the changelog\n---\nRun the release steps.\n",
}

// warnedCheckout is clean with a hook that runs a file in the checkout.
func warnedCheckout() map[string]string {
	files := map[string]string{}
	for k, v := range clean {
		files[k] = v
	}
	files[".mcp.json"] = `{"mcpServers": {"db": {"command": "./bin/db-mcp"}}}`
	return files
}

// The screen answers accept, skip or back and nothing else: moving, looking
// inside, opening and paging decide nothing; enter accepts only on the
// summary of a checkout nothing warns about; esc below the summary goes back
// one level rather than leaving.
func TestScreen_AnswersThreeWaysAndNoMore(t *testing.T) {
	cleanRoot, warnedRoot := seed(t, clean), seed(t, warnedCheckout())
	plain := Build(cleanRoot, trust.ReadTrust(cleanRoot, nil), nil)
	warned := Build(warnedRoot, trust.ReadTrust(warnedRoot, nil), nil)
	for _, c := range []struct {
		name  string
		r     Reading
		press []keys.Binding
		done  bool
		want  Answer
		at    level
	}{
		{"accept asks first", plain, []keys.Binding{keys.Screen.Apply}, false, Back, atSummary},
		{"accept, confirmed", plain, []keys.Binding{keys.Screen.Apply, keys.Confirm.Yes}, true, Accept, atSummary},
		{"confirm alone is inert", plain, []keys.Binding{keys.Confirm.Yes}, false, Back, atSummary},
		{"skip", plain, []keys.Binding{keys.TrustReview.Skip}, true, Skip, atSummary},
		{"esc", plain, []keys.Binding{keys.Screen.Quit}, true, Back, atSummary},
		{"enter with no warning accepts in one press", plain, []keys.Binding{keys.Screen.Take}, true, Accept, atSummary},
		{"enter with a warning opens it", warned, []keys.Binding{keys.Screen.Take}, false, Back, atFile},
		{"enter with a warning, then the accept", warned, []keys.Binding{keys.Screen.Take, keys.Screen.Apply, keys.Confirm.Yes}, true, Accept, atFile},
		{"look inside a kind decides nothing", plain, []keys.Binding{keys.TrustReview.Inside}, false, Back, atKind},
		{"enter in a kind opens the file", plain, []keys.Binding{keys.TrustReview.Inside, keys.Screen.Take, keys.Screen.Take}, false, Back, atFile},
		{"esc on a file goes back to its kind", plain, []keys.Binding{keys.TrustReview.Inside, keys.Screen.Take, keys.Screen.Quit}, false, Back, atKind},
		{"esc in a kind goes back to the summary", plain, []keys.Binding{keys.TrustReview.Inside, keys.Screen.Quit}, false, Back, atSummary},
		{"esc from a file to the summary, then out", plain,
			[]keys.Binding{keys.TrustReview.Inside, keys.TrustReview.Inside, keys.Screen.Quit, keys.Screen.Quit, keys.Screen.Quit}, true, Back, atSummary},
		{"enter in a kind never accepts", plain, []keys.Binding{keys.TrustReview.Inside, keys.Screen.Take}, false, Back, atFile},
		{"accept from an open file", plain, []keys.Binding{keys.TrustReview.Inside, keys.Screen.Take, keys.Screen.Apply, keys.Confirm.Yes}, true, Accept, atFile},
		{"moving decides nothing", plain, []keys.Binding{keys.Screen.Move, keys.Output.PageDown}, false, Back, atSummary},
		{"a key the screen does not hold is inert", plain, []keys.Binding{keys.Screen.Copy}, false, Back, atSummary},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := settled(New(c.r))
			var done bool
			var got Answer
			for _, b := range c.press {
				done, got = s.Update(press(b))
			}
			if done != c.done || got != c.want || s.at != c.at {
				t.Errorf("done %v answer %v at %v, want %v %v %v", done, got, s.at, c.done, c.want, c.at)
			}
		})
	}
}

// The second key of the look-inside binding does what the first does.
func TestScreen_LOpensAsTheRightArrowDoes(t *testing.T) {
	root := seed(t, clean)
	s := settled(New(Build(root, trust.ReadTrust(root, nil), nil)))
	s.Update(pressKey(keys.TrustReview.Inside.Keys()[1]))
	if s.at != atKind {
		t.Errorf("l left the screen at %v", s.at)
	}
}

// Enter with a warning opens the first warned file, in the kinds' order,
// and the foot said so before it was pressed.
func TestScreen_EnterOpensTheFirstWarning(t *testing.T) {
	root := seed(t, warnedCheckout())
	s := settled(New(Build(root, trust.ReadTrust(root, nil), nil)))
	if v := s.View(80); !strings.Contains(v, "[enter] see warning") || !strings.Contains(v, "⚠ runs a file in this checkout") {
		t.Fatalf("the summary does not say enter opens the warning:\n%s", v)
	}
	s.Update(press(keys.Screen.Take))
	if v := s.View(110); !strings.Contains(v, "trust review · MCP servers · .mcp.json · new") {
		t.Errorf("enter opened:\n%s", v)
	}
}

// Keys typed before the screen was drawn, or in the settle after it, answer
// nothing: a prompt typed as shhh starts cannot accept or skip the review,
// enter included.
func TestScreen_TypeAheadAnswersNothing(t *testing.T) {
	root := seed(t, clean)
	s := New(Build(root, trust.ReadTrust(root, nil), nil))
	answers := []keys.Binding{keys.Screen.Apply, keys.Confirm.Yes, keys.TrustReview.Skip, keys.Screen.Take}
	for _, b := range answers {
		if done, _ := s.Update(press(b)); done || s.armed {
			t.Fatalf("%q answered before the screen was drawn", keys.Shown(b))
		}
	}
	t0 := time.Unix(1000, 0)
	s.clock = func() time.Time { return t0 }
	s.View(80)
	s.clock = func() time.Time { return t0.Add(settle - time.Millisecond) }
	for _, b := range answers {
		if done, _ := s.Update(press(b)); done || s.armed {
			t.Fatalf("%q answered inside the settle", keys.Shown(b))
		}
	}
	s.clock = func() time.Time { return t0.Add(settle) }
	if done, got := s.Update(press(keys.TrustReview.Skip)); !done || got != Skip {
		t.Errorf("skip after the settle: %v %v", done, got)
	}
}

// The accept key arms a question in the foot; any key but the confirm takes
// it down and answers nothing, esc included.
func TestScreen_AnArmedAcceptIsDisarmedByAnyOtherKey(t *testing.T) {
	root := seed(t, checkout)
	for _, b := range []keys.Binding{keys.Screen.Quit, keys.Screen.Move, keys.Screen.Apply, keys.TrustReview.Skip, keys.Screen.Take} {
		s := settled(New(Build(root, trust.ReadTrust(root, nil), nil)))
		s.Update(press(keys.Screen.Apply))
		if v := s.View(110); !strings.Contains(v, "accept 8 files in 8 kinds?") || !strings.Contains(v, "[y] yes") {
			t.Fatalf("the armed foot:\n%s", v)
		}
		if done, got := s.Update(press(b)); done || got != Back || s.armed {
			t.Errorf("%q on an armed accept: done %v answer %v armed %v", keys.Shown(b), done, got, s.armed)
		}
		if done, _ := s.Update(press(keys.Confirm.Yes)); done {
			t.Errorf("after %q the confirm still accepted", keys.Shown(b))
		}
	}
}

// Moving walks the kinds on the summary and the files in a kind, and what
// opens is what is under the pointer.
func TestScreen_OpensWhatIsUnderThePointer(t *testing.T) {
	root := seed(t, checkout)
	s := New(Build(root, trust.ReadTrust(root, nil), nil))
	s.Update(pressKey(keys.Screen.Move.Keys()[1]))
	s.Update(press(keys.TrustReview.Inside))
	if v := s.View(110); !strings.Contains(v, "trust review · MCP servers · not trusted yet") {
		t.Errorf("the kind opened:\n%s", v)
	}
	s.Update(press(keys.Screen.Take))
	if v := s.View(110); !strings.Contains(v, "· MCP servers · .mcp.json · new") {
		t.Errorf("opened:\n%s", v)
	}
}

// The summary is one row per kind, each saying what the kind does, and its
// key row is one line at 80 columns.
func TestScreen_TheSummarySaysWhatEachKindDoes(t *testing.T) {
	root := seed(t, checkout)
	s := settled(New(Build(root, trust.ReadTrust(root, nil), nil)))
	v := s.View(80)
	for _, want := range []string{
		"Trust this checkout?", "Nothing it declares has loaded yet.",
		"hooks", "runs 2 commands", "starts 1 program, reaches 1 server", "quality suites", "runs 2 commands",
		"toolchain", "runs 1 command", "agent profiles", "defines 1 agent", "skills", "text the model reads",
	} {
		if !strings.Contains(v, want) {
			t.Errorf("the summary lacks %q:\n%s", want, v)
		}
	}
	rows := strings.Split(v, "\n")
	if last := rows[len(rows)-1]; !strings.Contains(last, "[s] carry on without") || !strings.Contains(last, "[esc] back — not now") {
		t.Errorf("the key row is not one line at 80:\n%s", v)
	}
}

// An opened file is paged and says where in it the page is.
func TestScreen_AnOpenFileIsPaged(t *testing.T) {
	root := seed(t, map[string]string{".shhh/prompts/long.md": strings.Repeat("line\n", 100)})
	s := New(Build(root, trust.ReadTrust(root, nil), nil))
	s.SetSize(0, 20)
	s.Update(press(keys.TrustReview.Inside))
	s.Update(press(keys.Screen.Take))
	if v := s.View(80); !strings.Contains(v, "lines 1–15 of 103 · 88 more lines below") {
		t.Errorf("first page:\n%s", v)
	}
	s.Update(press(keys.Output.PageDown))
	if v := s.View(80); !strings.Contains(v, "lines 15–29 of 103") {
		t.Errorf("second page:\n%s", v)
	}
}

// The sentence about language servers is drawn only where the caller named
// one, and agrees with the count: the review itself never looks for them.
func TestScreen_NamesTheLanguageServersOnlyWhenGiven(t *testing.T) {
	root := seed(t, clean)
	r := Build(root, trust.ReadTrust(root, nil), nil)
	if got := New(r).View(80); strings.Contains(got, "start here") {
		t.Errorf("a reading with no servers drew the sentence:\n%s", got)
	}
	r.Servers = []string{"gopls"}
	if got := New(r).View(80); !strings.Contains(got, "Trusting also lets gopls start here; it runs what its build files name.") {
		t.Errorf("one server:\n%s", got)
	}
	r.Servers = []string{"gopls", "pyright", "rust-analyzer"}
	if got := strings.Join(strings.Fields(New(r).View(80)), " "); !strings.Contains(got,
		"Trusting also lets gopls, pyright and rust-analyzer start here; they run what its build files name.") {
		t.Errorf("three servers:\n%s", got)
	}
	r.Untrusted = false
	if got := New(r).View(110); !strings.Contains(got, "Accepting also lets gopls, pyright and rust-analyzer start here; they run") {
		t.Errorf("a held checkout:\n%s", got)
	}
}
