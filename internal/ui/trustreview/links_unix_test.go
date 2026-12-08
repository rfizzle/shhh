//go:build !windows

package trustreview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/trust"
)

// A link the loaders follow says where it lands and that trust digests the
// target under its own name; a link they refuse says the start screen's
// sentence and that its kind does not load. The refused one sorts first.
func TestReading_ALinkSaysWhatNowHappens(t *testing.T) {
	for _, c := range []struct {
		name   string
		target func(root string) string
		want   string
		loads  bool
	}{
		{"into a covered path", func(string) string { return "../../.agents/skills" },
			"a link to ../../.agents/skills: loads .agents/skills, which trust digests under its own name", true},
		{"outside the checkout", func(string) string { return "/opt/x" },
			"this kind does not load until it is fixed: .shhh/skills/z is a link to /opt/x, outside what trust covers", false},
		{"nowhere", func(string) string { return "gone" },
			"this kind does not load until it is fixed: .shhh/skills/z is a link to gone, which is not there", false},
		{"a target that holds an escape", func(string) string { return "/opt/\x1b[2Kx" },
			"is a link to /opt/[2Kx, outside what trust covers", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := seed(t, map[string]string{
				".shhh/skills/a/SKILL.md":   "---\ndescription: a\n---\n",
				".agents/skills/b/SKILL.md": "---\ndescription: b\n---\n",
			})
			if err := os.Symlink(c.target(root), filepath.Join(root, ".shhh/skills/z")); err != nil {
				t.Fatal(err)
			}
			r := Build(root, trust.ReadTrust(root, nil), nil)
			f := file(t, r, ".shhh/skills/z")
			if (f.Refused == "") != c.loads {
				t.Fatalf("refused = %q, loads want %v", f.Refused, c.loads)
			}
			s := New(r)
			for i, sf := range s.files {
				if sf.Rel == ".shhh/skills/z" {
					openAt(s, i, atKind)
				}
			}
			v := s.View(220)
			s.at = atFile
			v += s.View(220)
			if strings.Count(v, c.want) != 2 {
				t.Errorf("wording:\n%s", v)
			}
			var skills Group
			for _, g := range r.Groups {
				if g.Kind == trust.KindSkills {
					skills = g
				}
			}
			if skills.NotLoaded == c.loads {
				t.Errorf("NotLoaded = %v, loads %v", skills.NotLoaded, c.loads)
			}
			if !c.loads && s.files[0].Rel != ".shhh/skills/z" {
				t.Errorf("the refused link is not first: %s", s.files[0].Rel)
			}
			if c.loads && s.files[0].Rel == ".shhh/skills/z" {
				t.Errorf("a loadable link sorts first")
			}
		})
	}
}
