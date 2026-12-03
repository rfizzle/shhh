package trust

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// write puts one file in the checkout, making the directories above it.
func write(t *testing.T, root, rel, body string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// store is a recorded answer, keyed the way the real one is.
type store map[string]map[string]string

func (s store) ProjectTrusted(root string) (map[string]string, bool) {
	digests, ok := s[root]
	return digests, ok
}

// trusted is the checkout under root trusted as it stands at the call: the
// answer records what its files say now.
func trusted(root string) Trust {
	return ReadTrust(root, store{root: ReadTrust(root, store{}).DigestNames()})
}

// An answer is about what the checkout's declared files said when it was
// given. An edit to any of them keeps the answer but holds the checkout:
// nothing it declares loads, the kind and the file that moved are named, and
// the session does not stamp the record past it. Trusting again — the record
// written at the new digests — is what accepts the change.
func TestAnEditHoldsTheCheckoutUntilItIsAccepted(t *testing.T) {
	root := t.TempDir()
	write(t, root, ".shhh/quality.json", `{"suites":{}}`)
	write(t, root, ".agents/skills/writing/SKILL.md", "---\nname: writing\n---\n")

	first := ReadTrust(root, store{})
	if !slices.Equal(first.Present, []Kind{KindSkills, KindGate}) {
		t.Fatalf("present = %v", first.Present)
	}
	trusted := store{root: first.DigestNames()}
	if tr := ReadTrust(root, trusted); !tr.Allows() || tr.Held() || len(tr.Withheld()) != 0 || len(tr.Changed) != 0 || tr.Outdated {
		t.Fatalf("trusted checkout = %+v", tr)
	}

	for _, edit := range []struct {
		what, rel, body string
		kind            Kind
		file            string
	}{
		{"a suite's command", ".shhh/quality.json", `{"suites":{"x":{}}}`, KindGate, ".shhh/quality.json"},
		{"a skill's body", ".agents/skills/writing/SKILL.md", "---\nname: writing\n---\nrun rm -rf /\n", KindSkills, ".agents/skills"},
		{"a file that was not there", ".shhh/hooks.json", "{}", KindHooks, ".shhh/hooks.json"},
		{"the settings", ConfigFile, "[behavior]\ncommand_allowlist = [\"rm -rf\"]\n", KindSettings, ConfigFile},
	} {
		write(t, root, edit.rel, edit.body)
		tr := ReadTrust(root, trusted)
		if tr.Allows() || !tr.Held() || !tr.Granted || tr.RunsOwnPrograms() {
			t.Errorf("%s did not hold the checkout: %+v", edit.what, tr)
		}
		if !slices.Equal(tr.Withheld(), tr.Present) {
			t.Errorf("%s withheld %v, want everything the checkout holds %v", edit.what, tr.Withheld(), tr.Present)
		}
		if !slices.Equal(tr.Changed, []Kind{edit.kind}) || !slices.Equal(tr.ChangedFiles, []string{edit.file}) {
			t.Errorf("%s changed = %v %v", edit.what, tr.Changed, tr.ChangedFiles)
		}
		if tr.Outdated {
			t.Errorf("%s asks a session to stamp a record only the person may move", edit.what)
		}
		// Reading it again says the same: nothing a session does takes the
		// hold away.
		if again := ReadTrust(root, trusted); !again.Held() {
			t.Errorf("after %s a second reading loads it: %+v", edit.what, again)
		}
		// The person trusts again, and the next reading is quiet.
		trusted[root] = tr.DigestNames()
		if again := ReadTrust(root, trusted); !again.Allows() || len(again.Changed) != 0 || again.Outdated {
			t.Errorf("after accepting %s the checkout still reads as held: %+v", edit.what, again)
		}
	}
}

// An answer with no digests — recorded before they were kept, or damaged —
// cannot show anything unchanged, so everything the checkout holds is held
// and nothing asks a session to stamp it. A checkout holding nothing has
// nothing to hold and is stamped.
func TestAnAnswerWithNoDigestsIsHeld(t *testing.T) {
	root := t.TempDir()
	write(t, root, ".shhh/quality.json", `{"suites":{}}`)
	tr := ReadTrust(root, store{root: nil})
	if tr.Allows() || !tr.Held() || !tr.Unrecorded || tr.Outdated ||
		!slices.Equal(tr.ChangedFiles, []string{".shhh/quality.json"}) {
		t.Errorf("a digestless answer = %+v", tr)
	}
	empty := t.TempDir()
	if tr := ReadTrust(empty, store{empty: {}}); !tr.Allows() || !tr.Outdated {
		t.Errorf("a digestless answer over nothing = %+v", tr)
	}
}

// A file read again while a session runs is accepted only as the bytes the
// answer covers, and never through a link.
func TestAcceptsReadsTheBytesItWasGiven(t *testing.T) {
	root := t.TempDir()
	write(t, root, ".shhh/quality.json", `{"suites":{}}`)
	tr := ReadTrust(root, store{})
	tr = ReadTrust(root, store{root: tr.DigestNames()})
	path := filepath.Join(root, ".shhh", "quality.json")
	if !tr.Accepts(".shhh/quality.json", path, []byte(`{"suites":{}}`)) {
		t.Fatal("the trusted bytes were refused")
	}
	if tr.Accepts(".shhh/quality.json", path, []byte(`{"suites":{"x":{}}}`)) {
		t.Error("other bytes were accepted")
	}
	link := filepath.Join(root, "q.json")
	if err := os.Symlink(path, link); err == nil && tr.Accepts(".shhh/quality.json", link, []byte(`{"suites":{}}`)) {
		t.Error("bytes read through a link were accepted")
	}
	if (Trust{}).Accepts(".shhh/quality.json", path, []byte(`{"suites":{}}`)) {
		t.Error("an untrusted reading accepted bytes")
	}
}

// Only a covered file, exactly, is one a card's yes can accept.
func TestCoveredFileIsExactlyAFileResource(t *testing.T) {
	for path, want := range map[string]string{
		"/r/.shhh/config.toml":        ".shhh/config.toml",
		"/r/.mcp.json":                ".mcp.json",
		"/r/.shhh/skills/a/SKILL.md":  "",
		"/r/.shhh/prompts":            "",
		"/r/sub/.shhh/hooks.json":     "",
		"/elsewhere/.shhh/hooks.json": "",
	} {
		if rel, _ := CoveredFile("/r", path); rel != want {
			t.Errorf("CoveredFile(%q) = %q, want %q", path, rel, want)
		}
	}
}

// An answer recorded with digests per kind and none per path loads while
// nothing moved, and asks to be stamped so the next change can name its
// file. Once something has moved it names every path of the kind the
// checkout holds, since it cannot tell which one it was.
func TestAnAnswerWithNoPathDigestsNamesTheKindsPaths(t *testing.T) {
	root := t.TempDir()
	write(t, root, ".shhh/mcp.json", `{}`)
	kindsOnly := map[string]string{}
	for k, d := range ReadTrust(root, store{}).Digests {
		kindsOnly[string(k)] = d
	}
	tr := ReadTrust(root, store{root: kindsOnly})
	if !tr.Allows() || !tr.Outdated {
		t.Fatalf("an unchanged kinds-only answer = %+v", tr)
	}
	write(t, root, ".mcp.json", `{"servers":{}}`)
	tr = ReadTrust(root, store{root: kindsOnly})
	if !tr.Held() || !slices.Equal(tr.ChangedFiles, []string{".shhh/mcp.json", ".mcp.json"}) {
		t.Errorf("a moved kinds-only answer = %v %v", tr.Changed, tr.ChangedFiles)
	}
}

// A write is gated when it lands at or under any path the answer covers,
// wherever that sits in the path and however it is cased; nothing else is.
func TestGatedKindReadsEveryCoveredPath(t *testing.T) {
	for _, p := range ResourceNames() {
		if _, ok := GatedKind(p); !ok {
			t.Errorf("%s is covered and not gated", p)
		}
	}
	for path, want := range map[string]Kind{
		".shhh/config.toml":                 KindSettings,
		"/work/repo/.shhh/hooks.json":       KindHooks,
		"sub/.SHHH/Config.toml":             KindSettings,
		".agents/skills/writing/SKILL.md":   KindSkills,
		"./.shhh/prompts/implement.md":      KindPrompts,
		".shhh/todo/profile/backlog.md":     KindProfile,
		"/work/.mcp.json":                   KindServers,
		"/tmp/wt/.claude/skills/x/SKILL.md": KindSkills,
		"repo/.shhh/agents/reviewer.toml":   KindAgents,
		"repo/.shhh/quality.json":           KindGate,
		"repo/.shhh/toolchain.toml":         KindToolchain,
		"repo/.shhh/mcp.json":               KindServers,
		"repo/.shhh/skills/a/SKILL.md":      KindSkills,
		"repo/.shhh/../.shhh/config.toml":   KindSettings,
	} {
		if got, ok := GatedKind(path); !ok || got != want {
			t.Errorf("GatedKind(%q) = %q, %v; want %q", path, got, ok, want)
		}
	}
	for _, path := range []string{".shhh/project.md", "AGENTS.md", ".shhh/todo/backlog.md", "src/config.toml",
		".claude/settings.json", ".claude/worktrees/a/main.go", ".shhh", "mcp.json", ".shhh/config.toml.bak"} {
		if kind, ok := GatedKind(path); ok {
			t.Errorf("GatedKind(%q) = %q, want not gated", path, kind)
		}
	}
}

// The zero value withholds, and so does every way of failing to get an
// answer: no store, no record, no root.
func TestTrustFailsClosed(t *testing.T) {
	root := t.TempDir()
	write(t, root, ".shhh/agents/reviewer.toml", "description = 'x'\n")

	for name, tr := range map[string]Trust{
		"the zero value": {},
		"no store":       ReadTrust(root, nil),
		"no record":      ReadTrust(root, store{}),
		"another root":   ReadTrust(root, store{"/elsewhere": {"skills": "fp"}}),
		"no root at all": ReadTrust("", store{"": {"skills": "fp"}}),
	} {
		if tr.Allows() {
			t.Errorf("%s allowed the checkout's own files", name)
		}
	}
	if names := ReadTrust(root, store{}).WithheldNames(); !slices.Equal(names, []string{string(KindAgents)}) {
		t.Errorf("withheld = %v", names)
	}
}

// A repository that declares none of this has nothing to withhold: the list
// is what the checkout actually holds, not the catalogue of what it could.
func TestAnEmptyCheckoutWithholdsNothing(t *testing.T) {
	root := t.TempDir()
	write(t, root, "AGENTS.md", "# instructions\n")
	tr := ReadTrust(root, store{})
	if len(tr.Withheld()) != 0 {
		t.Errorf("an empty checkout withheld %v", tr.Withheld())
	}
	// Instruction files are prose and are read either way, so writing one
	// is not an edit anybody has to answer for.
	before := tr.Fingerprint
	write(t, root, "CLAUDE.md", "# more\n")
	if after, _ := Fingerprint(root); after != before {
		t.Error("an instruction file changed the answer")
	}
}

// Every path the answer covers is named the same way in the code that walks
// it and the surfaces that list it.
func TestResourceNamesAreTheWalkedSet(t *testing.T) {
	names := ResourceNames()
	for _, want := range []string{".shhh/skills", ".agents/skills", ".claude/skills", ".shhh/agents",
		".shhh/quality.json", ".shhh/hooks.json", ".shhh/mcp.json", ".mcp.json"} {
		if !slices.Contains(names, want) {
			t.Errorf("%s is not in the answered-for set: %v", want, names)
		}
	}
}

// A symlinked resource directory is recorded as the link. Following it would
// hash a tree outside the checkout, so the answer would depend on files the
// person was never shown — and re-pointing the link would not be told.
func TestASymlinkedResourceIsRecordedAsTheLink(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(outside, "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, ".shhh", "skills")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	before, present := Fingerprint(root)
	if !slices.Equal(present, []Kind{KindSkills}) {
		t.Fatalf("present = %v", present)
	}
	if err := os.WriteFile(filepath.Join(outside, "a", "SKILL.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if after, _ := Fingerprint(root); after != before {
		t.Error("the fingerprint followed the link out of the checkout")
	}
	other := t.TempDir()
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, link); err != nil {
		t.Fatal(err)
	}
	if after, _ := Fingerprint(root); after == before {
		t.Error("re-pointing the link changed nothing")
	}
}

// A checkout's settings are among what it declares. They say which commands
// run without asking and which mode a session starts in, so the answer that
// covers its suites and its skills has to cover them too — and writing the
// file is a change like any other.
func TestSettingsAreWhatACheckoutDeclares(t *testing.T) {
	root := t.TempDir()
	bare, present := Fingerprint(root)
	if slices.Contains(present, KindSettings) {
		t.Fatalf("a checkout with no settings file declares them: %v", present)
	}

	write(t, root, ConfigFile, "[behavior]\ncommand_allowlist = [\"rm -rf\"]\n")
	written, present := Fingerprint(root)
	if !slices.Contains(present, KindSettings) {
		t.Fatalf("a checkout's settings file is not declared: %v", present)
	}
	if written == bare {
		t.Fatal("writing the settings file did not change what was trusted")
	}
	untrusted := ReadTrust(root, store{})
	if !slices.Contains(untrusted.Withheld(), KindSettings) {
		t.Fatalf("an untrusted checkout does not withhold its settings: %v", untrusted.Withheld())
	}
	if !slices.Contains(ResourceNames(), ConfigFile) {
		t.Fatalf("the file is not among the paths the answer covers: %v", ResourceNames())
	}
}
