package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rfizzle/agentcore/skill"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/storage"
	"github.com/rfizzle/shhh/internal/trust"
	"github.com/rfizzle/shhh/internal/ui/chat"
)

// patternFixtureInputs is one pattern of each kind the readings count, and
// one of each that calls for no proposal: the tree as a path, and a command
// the person did not allow every time.
func patternFixtureInputs() patternInputs {
	return patternInputs{
		Patterns: observePatterns{
			Files: []storage.AgentFilePattern{{Path: "internal/cli/session.go", Sessions: 4, Calls: 6}, {Path: ".", Sessions: 3, Calls: 3}},
			Commands: []storage.AgentCommandPattern{
				{Command: "go test", Sessions: 3, Asked: 3, Allowed: 3},
				{Command: "make lint", Sessions: 3, Asked: 3, Allowed: 2},
			},
			Suites: []storage.AgentSuitePattern{{Suite: "default", Sessions: 3, Ran: 4}},
		},
		Sequences: []commandSequence{{Keys: []string{"go vet", "go build", "go test"},
			Lines: []string{"go vet ./...", "go build ./...", "go test ./..."}, Sessions: 3}},
		Reads:   map[string][]string{"internal/cli/session.go": {`read_file {"path":"internal/cli/session.go"}`}},
		Trusted: true,
		Memory:  true,
	}
}

func proposalKinds(ps []chat.Proposal) []string {
	var out []string
	for _, p := range ps {
		out = append(out, p.Kind+":"+p.Pattern)
	}
	return out
}

// Each pattern maps to one proposal kind, decided here: a file read session
// after session is a convention memory naming the path, a command asked about
// and allowed every time is an allowlist line, a run of three commands is a
// skill whose steps are the commands as run, and a suite failing first is a
// lesson. An untrusted checkout gets no allowlist line and no skill; a
// session without memory gets no memory; what was declined, is already on the
// list or is already remembered is not proposed again.
func TestPatterns_EachKindMapsToOneProposal(t *testing.T) {
	ps := patternProposals(patternFixtureInputs())
	want := []string{"memory:internal/cli/session.go", "allowlist:go test", "skill:go vet → go build → go test", "memory:default"}
	if got := proposalKinds(ps); !slices.Equal(got, want) {
		t.Fatalf("proposals = %v, want %v", got, want)
	}
	if ps[0].MemoryKind != "convention" || !strings.Contains(ps[0].Text, "internal/cli/session.go") ||
		!strings.Contains(ps[0].Facts, "4 of this checkout's sessions") || len(ps[0].Lines) != 1 {
		t.Errorf("file memory = %+v", ps[0])
	}
	if ps[1].Entry != "go test" || ps[1].Key != "go test" {
		t.Errorf("allowlist = %+v", ps[1])
	}
	if ps[2].Skill.Name != "go-vet-go-build-go-test" || !slices.Equal(ps[2].Skill.Steps, []string{"go vet ./...", "go build ./...", "go test ./..."}) ||
		ps[2].Skill.Check() != nil {
		t.Errorf("skill = %+v (%v)", ps[2].Skill, ps[2].Skill.Check())
	}
	if ps[3].MemoryKind != "lesson" || len(ps[3].Lines) != 0 {
		t.Errorf("suite memory = %+v", ps[3])
	}

	in := patternFixtureInputs()
	in.Trusted = false
	if got := proposalKinds(patternProposals(in)); !slices.Equal(got, []string{"memory:internal/cli/session.go", "memory:default"}) {
		t.Errorf("untrusted = %v", got)
	}
	in = patternFixtureInputs()
	in.Memory = false
	if got := proposalKinds(patternProposals(in)); !slices.Equal(got, []string{"allowlist:go test", "skill:go vet → go build → go test"}) {
		t.Errorf("no memory = %v", got)
	}
	in = patternFixtureInputs()
	in.Allowlisted = []string{"go test"}
	in.SkillExists = func(name string) bool { return name == "go-vet-go-build-go-test" }
	in.Remembered = func(s string) bool { return s == "default" }
	in.Declined = func(kind, key string) bool {
		return kind == storage.ProposalMemory && key == "read in session after session: internal/cli/session.go"
	}
	if got := patternProposals(in); len(got) != 0 {
		t.Errorf("answered already = %v", proposalKinds(got))
	}
}

// A proposal that could not be written is not made, since it could never
// reach the card it would be declined on: an entry the list would split, and
// a step over two lines.
func TestPatterns_AnUnwritableProposalIsNotMade(t *testing.T) {
	in := patternFixtureInputs()
	in.Patterns.Commands = []storage.AgentCommandPattern{{Command: "echo a,b", Sessions: 3, Asked: 3, Allowed: 3}}
	in.Sequences[0].Lines[1] = "go build \\\n  ./..."
	for _, p := range patternProposals(in) {
		if p.Kind != storage.ProposalMemory {
			t.Errorf("proposed %s %q", p.Kind, p.Pattern)
		}
	}
}

// A subject is named as a whole: a longer path or word holding it is not it,
// and a sentence's closing full stop is not part of it.
func TestNamesSubject(t *testing.T) {
	for _, c := range []struct {
		text, subject string
		want          bool
	}{
		{"main.go builds the binary.", "main.go", true},
		{"The binary starts in main.go.", "main.go", true},
		{"data.go holds the rows", "a.go", false},
		{"internal/a.go holds them", "a.go", false},
		{"Run linting before you push", "lint", false},
		{"The lint suite fails first", "lint", true},
		{"", "x", false},
	} {
		if got := namesSubject(c.text, c.subject); got != c.want {
			t.Errorf("namesSubject(%q, %q) = %v", c.text, c.subject, got)
		}
	}
}

// Three commands in the same order in enough sessions are one sequence, keyed
// on the commands' first two words; a retried command is one step, and a run
// one step along from a kept one is the same habit.
func TestCommandSequences_ThreeInTheSameOrder(t *testing.T) {
	sessions := [][]string{
		{"go vet ./...", "go build ./...", "go test ./...", "go test ./...", "git status"},
		{"go vet ./internal", "go build .", "go test -run X", "git status"},
		{"ls", "go vet ./...", "go build ./...", "go test ./..."},
		{"go build ./...", "go vet ./...", "go test ./..."},
	}
	got := commandSequences(sessions, 3)
	if len(got) != 1 || !slices.Equal(got[0].Keys, []string{"go vet", "go build", "go test"}) || got[0].Sessions != 3 ||
		!slices.Equal(got[0].Lines, []string{"go vet ./...", "go build ./...", "go test ./..."}) {
		t.Fatalf("sequences = %+v", got)
	}
	if got := commandSequences(sessions, 4); len(got) != 0 {
		t.Fatalf("at four sessions = %+v", got)
	}
}

// The host reads the commands each session ran from its conversation, and
// writes only what a card's yes asks for: the allowlist line through the
// settings writer, shown first as the change to the checkout's file; the
// skill through the skill writer; and a never as the declined row for that
// proposal's own kind and key.
func TestPatternsHost_PreviewsWritesAndDeclinesTheProposalItIsGiven(t *testing.T) {
	db := fixtureStore(t)
	for i := range 3 {
		seedPatternRound(t, db, fmt.Sprintf("s%d", i), []llm.ToolCall{
			{ID: "a", Name: "execute_command", Arguments: `{"command":"go vet ./..."}`},
			{ID: "b", Name: "execute_command", Arguments: `{"command":"go build ./..."}`},
			{ID: "c", Name: "execute_command", Arguments: `{"command":"go test ./..."}`},
		})
	}
	tr, err := readPatternTranscripts(db, time.Now().AddDate(0, 0, -30), "p")
	if err != nil || len(commandSequences(tr.Commands, 3)) != 1 {
		t.Fatalf("transcripts = %+v (%v)", tr, err)
	}

	// A skill is saved only into a checkout that allows its own skills.
	root := trustedRoot(t, map[string]string{".shhh/config.toml": "# why\n[behavior]\ndefault_mode = \"manual\"\n"})
	was := projectTrust
	projectTrust = func() trust.Trust { return readTrustAt(t, root) }
	t.Cleanup(func() { projectTrust = was })
	settings := filepath.Join(root, ".shhh", "config.toml")
	h := patternsHost{db: db, root: root, declineRoot: root, project: "p", trusted: true}.chat()

	allow := chat.Proposal{Kind: storage.ProposalAllowlist, Entry: "go test", Key: "go test", Read: true}
	path, before, after, err := h.Preview(allow)
	if err != nil || path != filepath.Join(".shhh", "config.toml") {
		t.Fatalf("preview: %q (%v)", path, err)
	}
	if after != before+"command_allowlist = [\"go test\"]\n" {
		t.Fatalf("the preview is not one added line:\n%s", after)
	}
	if raw, _ := os.ReadFile(settings); string(raw) != before {
		t.Fatal("a preview wrote the file")
	}
	if _, err := h.Write(allow); err != nil {
		t.Fatalf("write: %v", err)
	}
	if raw, _ := os.ReadFile(settings); string(raw) != after {
		t.Fatalf("written = %s", raw)
	}

	sk := chat.Proposal{Kind: storage.ProposalSkill, Key: "go vet → go build → go test",
		Skill: skill.Draft{Name: "check-it", Description: "Use when the tree changed.", Steps: []string{"go vet ./..."}}}
	if _, _, after, err := h.Preview(sk); err != nil || !strings.Contains(after, "name: check-it") {
		t.Fatalf("skill preview: %q (%v)", after, err)
	}
	if _, err := os.Stat(skill.DraftPath(draftSkillsDir(root), "check-it")); err == nil {
		t.Fatal("a preview wrote the skill")
	}
	if _, err := h.Write(sk); err != nil {
		t.Fatalf("skill write: %v", err)
	}
	if s, err := skill.LoadFile(skill.DraftPath(draftSkillsDir(root), "check-it")); err != nil || len(s.Warnings) != 0 {
		t.Fatalf("written skill: %+v (%v)", s, err)
	}

	if err := h.Decline(allow); err != nil {
		t.Fatal(err)
	}
	if !db.ProposalDeclined(root, storage.ProposalAllowlist, "go test") || db.ProposalDeclined(root, storage.ProposalMemory, "go test") {
		t.Fatal("the never was not written under the allowlist kind alone")
	}
}

// An accepted skill proposal is the person's own save of the one file the card
// showed, by the profile rule: the record moves past it in a trusted, unmoved
// checkout; a file beside it, or bytes other than the card's, leave the checkout
// held; an untrusted or held checkout refuses the save and writes nothing.
// See docs/capabilities/approvals-and-safety.md#a-change-waits-for-you-to-accept-it.
func TestAnAcceptedSkillProposalIsTrustedAsTheOneFileItWrote(t *testing.T) {
	root := trustedRoot(t, map[string]string{".shhh/skills/old/SKILL.md": "---\nname: old\n---\n"})
	was := projectTrust
	projectTrust = func() trust.Trust { return readTrustAt(t, root) }
	t.Cleanup(func() { projectTrust = was })
	h := patternsHost{db: fixtureStore(t), root: root, declineRoot: root, project: "p", trusted: true}.chat()
	draft := func(name string) chat.Proposal {
		return chat.Proposal{Kind: storage.ProposalSkill, Key: name, Read: true,
			Skill: skill.Draft{Name: name, Description: "Use when it changed.", Steps: []string{"go vet ./..."}}}
	}

	one := draft("check-it")
	if _, _, _, err := h.Preview(one); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Write(one); err != nil {
		t.Fatal(err)
	}
	if tr := readTrustAt(t, root); !tr.Allows() {
		t.Fatalf("accepting a skill held the checkout: %v", tr.ChangedFiles)
	}
	wantKept(t, root, ".shhh/skills/check-it/SKILL.md", one.Skill.Render())

	// A card that showed other bytes under the same key accepts nothing.
	other := draft("other")
	shown := draft("other")
	shown.Skill.Steps = []string{"go build ./..."}
	if _, _, _, err := h.Preview(shown); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Write(other); err != nil {
		t.Fatal(err)
	}
	if tr := readTrustAt(t, root); !tr.Held() {
		t.Fatal("a skill that differs from the shown one moved the record")
	}

	// Held: refused with the sentence, and nothing written.
	late := draft("late")
	if _, _, _, err := h.Preview(late); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Write(late); err == nil || !strings.Contains(err.Error(), "have not accepted") {
		t.Fatalf("a held checkout's save = %v", err)
	}
	if _, err := os.Stat(skill.DraftPath(draftSkillsDir(root), "late")); err == nil {
		t.Fatal("a held checkout was written to")
	}
}

// A card whose whole file was not on screen before the yes writes the file and
// moves nothing, for a skill and for an allowlist line: the checkout is held.
func TestAProposalNotReadToItsEndIsWrittenAndHeld(t *testing.T) {
	for _, kind := range []string{storage.ProposalSkill, storage.ProposalAllowlist} {
		root := trustedRoot(t, map[string]string{".shhh/config.toml": "[behavior]\n"})
		was := projectTrust
		projectTrust = func() trust.Trust { return readTrustAt(t, root) }
		t.Cleanup(func() { projectTrust = was })
		h := patternsHost{db: fixtureStore(t), root: root, declineRoot: root, project: "p", trusted: true}.chat()
		p := chat.Proposal{Kind: kind, Key: "k", Entry: "go test",
			Skill: skill.Draft{Name: "long-one", Description: "Use it.", Steps: []string{"go vet ./..."}}}
		if _, _, _, err := h.Preview(p); err != nil {
			t.Fatal(err)
		}
		if _, err := h.Write(p); err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		if tr := readTrustAt(t, root); !tr.Held() {
			t.Fatalf("%s: a proposal not read to its end moved the record", kind)
		}
	}
}

// A file that lands beside the skill during its write is one nobody accepted.
func TestASkillSaveWithAFileBesideItHoldsTheCheckout(t *testing.T) {
	root := trustedRoot(t, map[string]string{".shhh/skills/old/SKILL.md": "---\nname: old\n---\n"})
	dir := draftSkillsDir(root)
	path := skill.DraftPath(dir, "new")
	body := []byte("shown")
	must(t, ownDirWrite(root, ".shhh/skills", body, func() (string, error) {
		must(t, os.WriteFile(filepath.Join(dir, "old", "extra.md"), []byte("x"), 0o644))
		must(t, os.MkdirAll(filepath.Dir(path), 0o755))
		return path, os.WriteFile(path, body, 0o644)
	}))
	if tr := readTrustAt(t, root); !tr.Held() {
		t.Fatal("a file beside the save was accepted with it")
	}
}

// An accepted allowlist proposal is the person's own write to the checkout's
// settings: it moves the trust record past itself when nothing else moved, and
// does not when something else had.
// See docs/capabilities/approvals-and-safety.md#a-change-waits-for-you-to-accept-it.
func TestAnAcceptedAllowlistProposalDoesNotHoldTheNextSession(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Cleanup(forgetProjectTrust)
	root := t.TempDir()
	settings := filepath.Join(root, ".shhh", "config.toml")
	if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte("[behavior]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tdb, err := openStore()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := setProjectTrust(tdb, readTrustAt(t, root), true); err != nil {
		t.Fatal(err)
	}
	_ = tdb.Close()

	h := patternsHost{db: fixtureStore(t), root: root, declineRoot: root, project: "p", trusted: true}.chat()
	allow := chat.Proposal{Kind: storage.ProposalAllowlist, Entry: "go test", Key: "go test", Read: true}
	if _, _, _, err := h.Preview(allow); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Write(allow); err != nil {
		t.Fatal(err)
	}
	if tr := readTrustAt(t, root); !tr.Allows() {
		t.Fatalf("accepting a proposal held the checkout: %v", tr.ChangedFiles)
	}
	written, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	wantKept(t, root, ".shhh/config.toml", string(written))

	// What is written is not what the card showed (the card for this key
	// showed another line): the record stays and the checkout is held.
	vet := chat.Proposal{Kind: storage.ProposalAllowlist, Entry: "go vet", Key: "go vet", Read: true}
	shownOther := chat.Proposal{Kind: storage.ProposalAllowlist, Entry: "go build", Key: "go vet"}
	if _, _, _, err := h.Preview(shownOther); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Write(vet); err != nil {
		t.Fatal(err)
	}
	if tr := readTrustAt(t, root); !tr.Held() {
		t.Fatal("a write that differs from the shown file moved the record")
	}
}

// The checkout's allowlist is read only where the session may read the
// checkout's settings: an untrusted or held checkout's file is not opened,
// and a trusted one's is.
func TestTheAllowlistIsReadOnlyFromAFileTheTrustGateLoads(t *testing.T) {
	const settings = "[behavior]\ncommand_allowlist = [\"go test\"]\n"
	root := trustedRoot(t, map[string]string{".shhh/config.toml": settings})
	h := patternsHost{root: root}

	withProjectTrust(t, trust.ReadTrust(root, nil))
	if got := h.allowlisted(); len(got) != 0 {
		t.Errorf("untrusted checkout's allowlist = %v, want none", got)
	}

	withProjectTrust(t, readTrustAt(t, root))
	if got := h.allowlisted(); !slices.Equal(got, []string{"go test"}) {
		t.Errorf("trusted checkout's allowlist = %v, want [go test]", got)
	}

	// A change since the answer holds the file, and a held file is not read.
	writeFile(t, root, ".shhh/config.toml", settings+"# edited\n")
	held := readTrustAt(t, root)
	if !held.Held() {
		t.Fatal("an edited settings file did not hold the checkout")
	}
	withProjectTrust(t, held)
	if got := h.allowlisted(); len(got) != 0 {
		t.Errorf("held checkout's allowlist = %v, want none", got)
	}
}
