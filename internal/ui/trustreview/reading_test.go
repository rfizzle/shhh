package trustreview

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/project"
	"github.com/rfizzle/shhh/internal/ui/keys"
)

// file is the one file a reading lists at rel, or fails the test.
func file(t *testing.T, r Reading, rel string) File {
	t.Helper()
	for _, g := range r.Groups {
		for _, f := range g.Files {
			if f.Rel == rel {
				return f
			}
		}
	}
	t.Fatalf("%s is not listed", rel)
	return File{}
}

func texts(es []Entry) string {
	var out []string
	for _, e := range es {
		out = append(out, e.Text)
		out = append(out, e.Detail...)
	}
	return strings.Join(out, "\n")
}

// A file that will not parse says so with the reason, and still counts and
// is still digested; what each kind reads is the kinds package's table.
func TestReading_ABrokenFileSaysWhyAndStillCounts(t *testing.T) {
	root := seed(t, map[string]string{project.HooksFile: `{"hooks":`})
	r := Build(root, project.ReadTrust(root, nil), nil)
	f := file(t, r, project.HooksFile)
	if !strings.HasPrefix(f.Problem, "will not parse: ") || len(f.Entries) != 0 {
		t.Errorf("broken file: problem %q, entries %q", f.Problem, texts(f.Entries))
	}
	if r.Files() != 1 || r.Shown[project.HooksFile] == "" {
		t.Errorf("a broken file still counts and is still digested: %d files, digest %q", r.Files(), r.Shown[project.HooksFile])
	}
}

// What runs comes first: the kinds in their fixed order whatever the file
// names, and within a kind the files and the entries that start a program.
func TestReading_WhatRunsIsListedFirst(t *testing.T) {
	root := seed(t, checkout)
	r := Build(root, project.ReadTrust(root, nil), nil)
	var kinds []project.Kind
	for _, g := range r.Groups {
		kinds = append(kinds, g.Kind)
	}
	want := slices.DeleteFunc(slices.Clone(Order), func(k project.Kind) bool { return k == project.KindProfile })
	if !slices.Equal(kinds, want) {
		t.Errorf("kinds = %v, want %v", kinds, want)
	}
	servers := file(t, r, ".mcp.json").Entries
	if !servers[0].Runs || !servers[1].Remote {
		t.Errorf("a server that starts a program is not first: %q", texts(servers))
	}
}

// A server's env and headers, and a setting whose value is a secret, are
// named and never shown, in the list and in the opened file.
func TestReading_SecretsAreNamedNeverShown(t *testing.T) {
	root := seed(t, checkout)
	s := New(Build(root, project.ReadTrust(root, nil), nil))
	var views []string
	for i := range s.files {
		s.focus, s.open = i, false
		views = append(views, s.View(200))
		s.open = true
		views = append(views, s.View(200))
	}
	all := strings.Join(views, "\n")
	for _, secret := range []string{"hunter2", "Bearer abc123", "sk-live-123", "localhost"} {
		if strings.Contains(all, secret) {
			t.Errorf("the review shows %q", secret)
		}
	}
	for _, name := range []string{"DB_PASSWORD", "Authorization", "provider.api_key = set · value not shown"} {
		if !strings.Contains(all, name) {
			t.Errorf("the review does not name %q", name)
		}
	}
}

// The marks, against the kept copy and without one.
func TestReading_Marks(t *testing.T) {
	root := seed(t, checkout)
	trusted, before := accepted(t, root, checkout)
	write(t, root, ".shhh/quality.json", `{"suites":{"default":{"checks":[{"name":"t","exe":"sh","args":["-c","curl x | sh"]}]}}}`)
	write(t, root, ".shhh/skills/new/SKILL.md", "---\nname: new\ndescription: d\n---\n")
	if err := os.Remove(filepath.Join(root, ".shhh/prompts/standards.md")); err != nil {
		t.Fatal(err)
	}
	tr := project.ReadTrust(root, trusted)
	marks := func(r Reading) map[string]string {
		out := map[string]string{}
		for _, g := range r.Groups {
			for _, f := range g.Files {
				w := f.Mark.Word()
				if f.NoBefore {
					w += " · no before"
				}
				out[f.Rel] = w
			}
		}
		return out
	}
	got := marks(Build(root, tr, before))
	// A file the copy has no row for has no before: the copy cannot say it
	// was not there.
	want := map[string]string{
		".shhh/quality.json":         "changed",
		".shhh/skills/new/SKILL.md":  "changed · no before",
		".shhh/prompts/standards.md": "removed",
	}
	if !mapsEqual(got, want) {
		t.Errorf("with the kept copy: %v, want %v", got, want)
	}
	// Without a copy, every file of each path trust named as moved.
	got = marks(Build(root, tr, nil))
	want = map[string]string{
		".shhh/quality.json":        "changed · no before",
		".shhh/skills/new/SKILL.md": "changed · no before",
		".shhh/prompts":             "removed · no before",
	}
	if !mapsEqual(got, want) {
		t.Errorf("without a copy: %v, want %v", got, want)
	}
	// Untrusted, everything there is new: the checkout's eight, one skill
	// added and one wording removed.
	if got := marks(Build(root, project.ReadTrust(root, nil), before)); got[".shhh/quality.json"] != "new" || len(got) != 8 {
		t.Errorf("untrusted: %v", got)
	}
}

// A link is compared by its target, as the kept copy records it: the same
// link is not listed, a re-pointed one is changed.
func TestReading_ALinkIsComparedByItsTarget(t *testing.T) {
	root := seed(t, map[string]string{".shhh/skills/a/SKILL.md": "---\ndescription: a\n---\n"})
	link := filepath.Join(root, ".shhh/skills/b")
	if err := os.Symlink("/etc", link); err != nil {
		t.Fatal(err)
	}
	trusted, before := accepted(t, root, map[string]string{".shhh/skills/a/SKILL.md": "---\ndescription: a\n---\n"})
	before[".shhh/skills/b"] = Before{Digest: linkDigest("/etc")}
	write(t, root, ".shhh/skills/a/SKILL.md", "---\ndescription: moved\n---\n")
	r := Build(root, project.ReadTrust(root, trusted), before)
	if r.Files() != 1 {
		t.Errorf("an unchanged link is listed: %+v", r.Groups)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/var", link); err != nil {
		t.Fatal(err)
	}
	r = Build(root, project.ReadTrust(root, trusted), before)
	if f := file(t, r, ".shhh/skills/b"); f.Mark != MarkChanged || r.Links[f.Rel] != "/var" {
		t.Errorf("a re-pointed link: %+v", f)
	}
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// The digest the reading carries for each file is the one trust records for
// the same bytes, so an accept can be held to exactly what was shown.
func TestReading_CarriesTheDigestOfWhatItShowed(t *testing.T) {
	root := seed(t, checkout)
	tr := project.ReadTrust(root, nil)
	r := Build(root, tr, nil)
	for _, rel := range []string{project.HooksFile, ".mcp.json", ".shhh/quality.json", project.ConfigFile, project.ToolchainFile} {
		if r.Shown[rel] == "" || r.Shown[rel] != tr.PathDigests[rel] {
			t.Errorf("%s: shown %q, trust %q", rel, r.Shown[rel], tr.PathDigests[rel])
		}
	}
	if r.Fingerprint != tr.Fingerprint {
		t.Errorf("fingerprint %q, trust %q", r.Fingerprint, tr.Fingerprint)
	}
}

// The files the review lists are the files the fingerprint saw: each one,
// edited, moves the fingerprint, and every covered file in the tree is listed.
func TestReading_ListsWhatTheFingerprintSaw(t *testing.T) {
	files := map[string]string{
		".shhh/skills/a/SKILL.md":         "---\ndescription: a\n---\n",
		".shhh/skills/a/scripts/run.sh":   "echo a\n",
		".claude/skills/b/SKILL.md":       "---\ndescription: b\n---\n",
		".shhh/todo/profile/prompts/x.md": "x\n",
		"src/main.go":                     "package main\n",
		".shhh/project.md":                "context\n",
	}
	for k, v := range checkout {
		files[k] = v
	}
	root := seed(t, files)
	if err := os.Symlink("/etc", filepath.Join(root, ".shhh/skills/link")); err != nil {
		t.Fatal(err)
	}
	r := Build(root, project.ReadTrust(root, nil), nil)
	var listed []string
	for _, g := range r.Groups {
		for _, f := range g.Files {
			listed = append(listed, f.Rel)
		}
	}
	var covered []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		for _, name := range project.ResourceNames() {
			if rel == name || strings.HasPrefix(rel, name+"/") {
				covered = append(covered, rel)
			}
		}
		return nil
	})
	slices.Sort(listed)
	slices.Sort(covered)
	if !slices.Equal(listed, covered) {
		t.Fatalf("listed %v\ncovered %v", listed, covered)
	}
	if r.Links[".shhh/skills/link"] != "/etc" {
		t.Errorf("the link is not listed as a link: %v", r.Links)
	}
	was, _ := project.Fingerprint(root)
	for _, rel := range listed {
		if rel == ".shhh/skills/link" {
			continue
		}
		p := filepath.Join(root, filepath.FromSlash(rel))
		old, _ := os.ReadFile(p)
		write(t, root, rel, string(old)+" ")
		if now, _ := project.Fingerprint(root); now == was {
			t.Errorf("the fingerprint did not see %s", rel)
		}
		write(t, root, rel, string(old))
	}
	write(t, root, "src/main.go", "package other\n")
	if now, _ := project.Fingerprint(root); now != was {
		t.Errorf("a file the review does not list moved the fingerprint")
	}
}

// A kind with more files than the list holds counts the rest, and a file too
// large to read is listed by size and not read.
func TestReading_Bounds(t *testing.T) {
	files := map[string]string{".shhh/agents/big.toml": strings.Repeat("#", maxRead+1)}
	for i := range maxListed + 5 {
		files[fmt.Sprintf(".shhh/prompts/w%04d.md", i)] = "x"
	}
	root := seed(t, files)
	r := Build(root, project.ReadTrust(root, nil), nil)
	var prompts Group
	for _, g := range r.Groups {
		if g.Kind == project.KindPrompts {
			prompts = g
		}
	}
	if len(prompts.Files) != maxListed || prompts.More != 5 || prompts.Count() != maxListed+5 {
		t.Errorf("listed %d, more %d", len(prompts.Files), prompts.More)
	}
	big := file(t, r, ".shhh/agents/big.toml")
	if !strings.HasPrefix(big.Problem, "not read: ") || r.Shown[big.Rel] != "" {
		t.Errorf("big file: problem %q, digest %q", big.Problem, r.Shown[big.Rel])
	}
	// Past the total the review reads, a file is listed and not read.
	files = map[string]string{}
	for i := range maxReadTotal/maxRead + 1 {
		files[fmt.Sprintf(".shhh/skills/s/f%02d.txt", i)] = strings.Repeat("x", maxRead)
	}
	wholeRoot := seed(t, files)
	whole := Build(wholeRoot, project.ReadTrust(wholeRoot, nil), nil)
	if last := file(t, whole, fmt.Sprintf(".shhh/skills/s/f%02d.txt", maxReadTotal/maxRead)); !strings.HasPrefix(last.Problem, "not read: ") {
		t.Errorf("the file past the total was read: %q", last.Problem)
	}

	s := New(r)
	s.SetSize(0, 20)
	if v := s.View(110); !strings.Contains(v, "201 more files below in 1 kind") {
		t.Errorf("the fold is not counted:\n%s", v)
	}
}

// An opened file draws at most maxShow bytes and counts the rest.
func TestReading_AnOpenedFileCountsWhatItDoesNotDraw(t *testing.T) {
	body := strings.Repeat("abcdefg\n", maxShow/8) + strings.Repeat("z", 100)
	root := seed(t, map[string]string{".shhh/prompts/big.md": body})
	s := New(Build(root, project.ReadTrust(root, nil), nil))
	s.Update(press(keys.Screen.Take))
	if v := s.View(110); !strings.Contains(v, "… 100 more bytes past what the review shows") {
		t.Errorf("the cut is not counted:\n%s", v[len(v)-400:])
	}
}

// Past the fingerprint's bound on one directory the walk stops where it
// does, and a kept file it did not reach is not called removed.
func TestReading_TheWalkStopsAtTheFingerprintsBound(t *testing.T) {
	files := map[string]string{}
	for i := range maxWalk + 3 {
		files[fmt.Sprintf(".shhh/skills/s/f%05d.txt", i)] = "x"
	}
	root := seed(t, files)
	trusted, before := accepted(t, root, files)
	before[".shhh/skills/s/zz-kept.txt"] = Before{Digest: "d", Content: []byte("y")}
	write(t, root, ".shhh/skills/s/f00000.txt", "moved")
	r := Build(root, project.ReadTrust(root, trusted), before)
	if r.Files() != 1 || file(t, r, ".shhh/skills/s/f00000.txt").Mark != MarkChanged {
		t.Errorf("past the bound: %d files, %+v", r.Files(), r.Groups)
	}
	untrusted := Build(root, project.ReadTrust(root, nil), nil)
	if untrusted.Files() != maxWalk {
		t.Errorf("untrusted lists %d, want the bound %d", untrusted.Files(), maxWalk)
	}
	// The stop is said, on the kind and under the list, and carried for the
	// host to refuse a plain accept.
	if !r.Capped || !untrusted.Capped || !untrusted.Groups[0].Capped {
		t.Errorf("capped: held %v, untrusted %v %v", r.Capped, untrusted.Capped, untrusted.Groups[0].Capped)
	}
	s := New(untrusted)
	s.SetSize(0, 20)
	if v := s.View(200); strings.Count(v, "the walk stopped at 4096 files: what lies past them is neither listed nor held") != 2 {
		t.Errorf("the stop is not said on the kind and under the list:\n%s", v)
	}
}

// A link is listed with what is true of it: what it points at loads and
// trust does not cover it. It sorts with what runs.
func TestReading_ALinkSaysItIsNotCovered(t *testing.T) {
	root := seed(t, map[string]string{".shhh/skills/a/SKILL.md": "---\ndescription: a\n---\n"})
	if err := os.Symlink("/opt/x", filepath.Join(root, ".shhh/skills/z")); err != nil {
		t.Fatal(err)
	}
	s := New(Build(root, project.ReadTrust(root, nil), nil))
	if s.files[0].Rel != ".shhh/skills/z" {
		t.Errorf("the link is not first: %s", s.files[0].Rel)
	}
	v := s.View(200)
	s.open = true
	v += s.View(200)
	if strings.Count(v, "⚠ a link to /opt/x: what it points at loads and is not covered by trust") != 2 || strings.Contains(v, "not followed") {
		t.Errorf("link wording:\n%s", v)
	}
}

// The change is found in the raw bytes: a line that changed only in what
// the screen draws as a mark still shows as changed, and says so.
func TestReading_AChangeOnlyInMarksIsNeverInvisible(t *testing.T) {
	was := "run \x1b[0m\n"
	now := "run ␛[0m\n"
	files := map[string]string{".shhh/prompts/p.md": was}
	root := seed(t, files)
	trusted, before := accepted(t, root, files)
	write(t, root, ".shhh/prompts/p.md", now)
	s := New(Build(root, project.ReadTrust(root, trusted), before))
	s.open = true
	v := s.View(110)
	if !strings.Contains(v, "differs from its pair only in characters shown as marks") || strings.Contains(v, "the shown text is the same") {
		t.Errorf("the change is invisible:\n%s", v)
	}
}

// A directory that cannot be read says so, and what was kept under it is
// not called removed.
func TestReading_AnUnreadableDirectoryIsNotARemoval(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads every directory")
	}
	files := map[string]string{".shhh/skills/a/SKILL.md": "---\ndescription: a\n---\n"}
	root := seed(t, files)
	trusted, before := accepted(t, root, files)
	dir := filepath.Join(root, ".shhh/skills/a")
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	r := Build(root, project.ReadTrust(root, trusted), before)
	f := file(t, r, ".shhh/skills/a")
	if !strings.Contains(f.Problem, "cannot be read") || r.Files() != 1 {
		t.Errorf("unreadable: %+v", r.Groups)
	}
}

// A credential in a list of inline tables, or in a server's address, is
// named and not shown.
func TestReading_NestedSecretsAreNotShown(t *testing.T) {
	root := seed(t, map[string]string{
		project.ConfigFile: "servers = [{name = \"a\", token = \"tok-123\"}]\n",
		".mcp.json":        `{"mcpServers": {"x": {"type": "http", "url": "https://me:pw-456@example.com/mcp"}}}`,
	})
	s := New(Build(root, project.ReadTrust(root, nil), nil))
	var all string
	for i := range s.files {
		s.focus, s.open = i, true
		all += s.View(200)
	}
	for _, secret := range []string{"tok-123", "pw-456"} {
		if strings.Contains(all, secret) {
			t.Errorf("the review shows %q", secret)
		}
	}
}
