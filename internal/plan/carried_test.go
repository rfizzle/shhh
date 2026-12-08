package plan

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestCarriedChanges(t *testing.T) {
	many := make([]string, MaxCarriedChanges+7)
	for i := range many {
		many[i] = fmt.Sprintf("pkg/f%03d.go", i)
	}
	cut := CarriedChanges(many)
	if got := strings.Count(cut, "\n- "); got != MaxCarriedChanges {
		t.Fatalf("a cut list should show %d paths, showed %d:\n%s", MaxCarriedChanges, got, cut)
	}
	if !strings.HasSuffix(cut, "…and 7 more not listed; 47 files changed in all.") {
		t.Fatalf("a cut list should say how many more and how many in all:\n%s", cut)
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	tests := []struct {
		name  string
		paths []string
		want  string
	}{
		{"nothing changed carries no heading", nil, ""},
		{"blank names carry no heading", []string{"", "  "}, ""},
		{"sorted, once each, no count when whole", []string{"b.go", "a.go", "b.go"},
			CarriedChangesPrefix + "\n- a.go\n- b.go"},
		{"a path under the deny mask is not named", []string{filepath.Join(home, ".ssh", "id_rsa")}, ""},
		{"only the masked path is left out", []string{"ok.go", filepath.Join(home, ".aws", "credentials")},
			CarriedChangesPrefix + "\n- ok.go"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := CarriedChanges(tc.paths)
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// The words the model reads under a summary are pinned whole, so a reword is
// a decision and not a drive-by.
func TestCarriedChanges_Wording(t *testing.T) {
	want := "Files you have changed in this session (paths only; read one again before you change it):\n- a.go\n- b.go"
	if got := CarriedChanges([]string{"b.go", "a.go"}); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestCarriedWork(t *testing.T) {
	steps := Checklist{Steps: []Step{{Number: 1, Title: "Read"}, {Number: 2, Title: "Patch"}}, Done: map[int]bool{1: true}}
	if got := CarriedWork(Checklist{}, nil); got != "" {
		t.Fatalf("nothing kept and nothing changed should carry nothing, got %q", got)
	}
	if got := CarriedWork(steps, nil); got != CarriedSteps(steps) {
		t.Fatalf("steps alone should be the steps block, got %q", got)
	}
	if got := CarriedWork(Checklist{}, []string{"a.go"}); got != CarriedChanges([]string{"a.go"}) {
		t.Fatalf("paths alone should be the paths block, got %q", got)
	}
	both := CarriedWork(steps, []string{"a.go"})
	if want := CarriedSteps(steps) + "\n\n" + CarriedChanges([]string{"a.go"}); both != want {
		t.Fatalf("both should stand one block apart, got %q", both)
	}
}
