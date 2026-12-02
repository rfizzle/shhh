package trustreview

import (
	"strings"
	"testing"
	"time"

	"github.com/rfizzle/shhh/internal/project"
	"github.com/rfizzle/shhh/internal/ui/keys"
)

// The screen answers accept, skip or back and nothing else: moving, opening
// and paging decide nothing, enter never accepts, and esc on an open file
// goes back to the list rather than leaving.
func TestScreen_AnswersThreeWaysAndNoMore(t *testing.T) {
	root := seed(t, checkout)
	r := Build(root, project.ReadTrust(root, nil), nil)
	for _, c := range []struct {
		name  string
		press []keys.Binding
		done  bool
		want  Answer
	}{
		{"accept asks first", []keys.Binding{keys.Screen.Apply}, false, Back},
		{"accept, confirmed", []keys.Binding{keys.Screen.Apply, keys.Confirm.Yes}, true, Accept},
		{"confirm alone is inert", []keys.Binding{keys.Confirm.Yes}, false, Back},
		{"skip", []keys.Binding{keys.TrustReview.Skip}, true, Skip},
		{"esc", []keys.Binding{keys.Screen.Quit}, true, Back},
		{"enter opens and decides nothing", []keys.Binding{keys.Screen.Take, keys.Screen.Take}, false, Back},
		{"esc on an open file goes back", []keys.Binding{keys.Screen.Take, keys.Screen.Quit}, false, Back},
		{"accept from an open file", []keys.Binding{keys.Screen.Take, keys.Screen.Apply, keys.Confirm.Yes}, true, Accept},
		{"moving decides nothing", []keys.Binding{keys.Screen.Move, keys.Output.PageDown}, false, Back},
		{"a key the screen does not hold is inert", []keys.Binding{keys.Screen.Copy}, false, Back},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := settled(New(r))
			var done bool
			var got Answer
			for _, b := range c.press {
				done, got = s.Update(press(b))
			}
			if done != c.done || got != c.want {
				t.Errorf("done %v answer %v, want %v %v", done, got, c.done, c.want)
			}
		})
	}
}

// Keys typed before the screen was drawn, or in the settle after it, answer
// nothing: a prompt typed as shhh starts cannot accept or skip the review.
func TestScreen_TypeAheadAnswersNothing(t *testing.T) {
	root := seed(t, checkout)
	s := New(Build(root, project.ReadTrust(root, nil), nil))
	for _, b := range []keys.Binding{keys.Screen.Apply, keys.Confirm.Yes, keys.TrustReview.Skip} {
		if done, _ := s.Update(press(b)); done || s.armed {
			t.Fatalf("%q answered before the screen was drawn", keys.Shown(b))
		}
	}
	t0 := time.Unix(1000, 0)
	s.clock = func() time.Time { return t0 }
	s.View(80)
	s.clock = func() time.Time { return t0.Add(settle - time.Millisecond) }
	for _, b := range []keys.Binding{keys.Screen.Apply, keys.Confirm.Yes, keys.TrustReview.Skip} {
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
		s := settled(New(Build(root, project.ReadTrust(root, nil), nil)))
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

// Moving walks the files, and the opened file is the one under the pointer.
func TestScreen_OpensTheFileUnderThePointer(t *testing.T) {
	root := seed(t, checkout)
	s := New(Build(root, project.ReadTrust(root, nil), nil))
	s.Update(pressKey(keys.Screen.Move.Keys()[1]))
	s.Update(press(keys.Screen.Take))
	if v := s.View(110); !strings.Contains(v, "· MCP servers · .mcp.json · new") {
		t.Errorf("opened:\n%s", v)
	}
}

// An opened file is paged and says where in it the page is.
func TestScreen_AnOpenFileIsPaged(t *testing.T) {
	root := seed(t, map[string]string{".shhh/prompts/long.md": strings.Repeat("line\n", 100)})
	s := New(Build(root, project.ReadTrust(root, nil), nil))
	s.SetSize(0, 20)
	s.Update(press(keys.Screen.Take))
	if v := s.View(80); !strings.Contains(v, "lines 1–14 of 103 · 89 more lines below") {
		t.Errorf("first page:\n%s", v)
	}
	s.Update(press(keys.Output.PageDown))
	if v := s.View(80); !strings.Contains(v, "lines 14–27 of 103") {
		t.Errorf("second page:\n%s", v)
	}
}
