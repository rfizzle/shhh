package cli

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/cli/doctor"

	"github.com/rfizzle/agentcore/skill"
	"github.com/rfizzle/shhh/internal/cli/report"
	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/evidence"
	"github.com/rfizzle/shhh/internal/project"
	"github.com/rfizzle/shhh/internal/storage"
	"github.com/rfizzle/shhh/internal/ui/components"
)

// trustStore is a recorded answer, keyed the way the real one is.
type trustStore map[string]map[string]string

func (s trustStore) ProjectTrusted(root string) (map[string]string, bool) {
	d, ok := s[root]
	return d, ok
}

// trustedAsItStands is the checkout under root trusted at its files as they
// are now, the reading a session would take of a checkout the person had
// just trusted.
func trustedAsItStands(root string) project.Trust {
	return project.ReadTrust(root, trustStore{root: project.ReadTrust(root, nil).DigestNames()})
}

// withProjectTrust states this process's answer for the length of one test,
// so a case can be about what the answer does rather than about writing a
// checkout and a store to imply one.
func withProjectTrust(t *testing.T, answer project.Trust) {
	t.Helper()
	back := projectTrust
	projectTrust = func() project.Trust { return answer }
	t.Cleanup(func() { projectTrust = back })
	// A stated answer with no reading behind it covers whatever the files
	// say when they are read: the test is about what the answer does, not
	// about the digests a recorded one would carry.
	if answer.Allows() && answer.PathDigests == nil {
		backAccepts, backSkills := coveredAccepts, skillsUnchanged
		coveredAccepts = func(project.Trust, string, string, []byte) bool { return true }
		skillsUnchanged = func(project.Trust) bool { return true }
		t.Cleanup(func() { coveredAccepts, skillsUnchanged = backAccepts, backSkills })
	}
}

// A cloned repository names check commands in a file, and the gate tool runs
// them without an approval. Until the person has answered for the checkout
// there is no runner at all, so nothing registers the tool and the model is
// never offered something that would refuse.
func TestQualityGateIsWithheldUntilTheCheckoutIsTrusted(t *testing.T) {
	store, err := evidence.Open(filepath.Join(t.TempDir(), "evidence"), evidence.NewSessionID())
	if err != nil {
		t.Fatal(err)
	}
	red := evidence.NewReducer(store)

	withProjectTrust(t, project.Trust{Root: "/repo", Present: []project.Kind{project.KindGate}})
	if gate := openQualityGate(config.Config{}, red, nil, false); gate != nil {
		t.Fatal("an untrusted checkout's suites are loaded")
	}
	withProjectTrust(t, project.Trust{Root: "/repo", Granted: true})
	if gate := openQualityGate(config.Config{}, red, nil, false); gate == nil {
		t.Fatal("a trusted checkout has its gate")
	}
}

// The project scope is not searched at all until the checkout is trusted;
// the person's own skills are theirs and are read either way.
func TestSkillRootsFollowTheCheckoutsStanding(t *testing.T) {
	repo := t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(t.TempDir(), "skills")

	withheld := skillRoots(repo, []string{mine}, false)
	for _, r := range withheld {
		if r.Scope == skill.ScopeProject {
			t.Fatalf("an untrusted checkout offered %s", r.Path)
		}
	}
	if len(withheld) == 0 || withheld[0].Path != mine {
		t.Fatalf("the user's own skills went missing: %+v", withheld)
	}
	trusted := skillRoots(repo, []string{mine}, true)
	if len(trusted) <= len(withheld) {
		t.Fatalf("trusting added no project root: %+v", trusted)
	}
}

// Trusting is one answer about the checkout, recorded outside it, and
// withdrawing it is the same answer given back.
func TestSetProjectTrustRecordsAndWithdrawsTheAnswer(t *testing.T) {
	db, err := storage.OpenPath(filepath.Join(t.TempDir(), "shhh.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	answer := project.Trust{Root: "/repo", Fingerprint: "fp1", Present: []project.Kind{project.KindSkills, project.KindGate},
		Digests: map[project.Kind]string{project.KindGate: "d1"}}
	trusted, err := setProjectTrust(db, answer, true)
	if err != nil {
		t.Fatal(err)
	}
	if kinds, ok := db.ProjectTrusted("/repo"); !ok || kinds[string(project.KindGate)] != "d1" {
		t.Fatalf("recorded = %v %v", kinds, ok)
	}
	untrusted, err := setProjectTrust(db, answer, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := db.ProjectTrusted("/repo"); ok {
		t.Error("still trusted after it was withdrawn")
	}
	again, err := setProjectTrust(db, answer, false)
	if err != nil {
		t.Fatal(err)
	}

	// Each confirmation is one row naming the root and the kinds, as the
	// command prints it to a pipe; the paths behind the kinds are the
	// doctor's trust row's to list.
	var out strings.Builder
	for _, row := range []report.Row{trusted, untrusted, again} {
		var buf strings.Builder
		if err := report.Fprintln(&buf, row); err != nil {
			t.Fatal(err)
		}
		if lines := strings.Count(buf.String(), "\n"); lines != 1 {
			t.Errorf("a confirmation took %d lines:\n%s", lines, buf.String())
		}
		out.WriteString(buf.String())
	}
	got := strings.TrimSuffix(out.String(), "\n")
	for _, want := range []string{"trusted /repo", "skills · quality suites"} {
		if !strings.Contains(got, want) {
			t.Errorf("the confirmation does not name %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, ".shhh/quality.json") {
		t.Errorf("the confirmation lists the resource paths:\n%s", got)
	}
	assertReportGolden(t, "trust", got)

	if _, err := setProjectTrust(nil, answer, true); err == nil {
		t.Error("trust was recorded with nowhere to record it")
	}
}

// A reply that said only "the next session" read as covering the tools line
// that had just changed under it: the toolchain declaration is read again at
// once, and everything else the checkout declares follows from the next
// session. /trust and the tools screen's [a] are the same function, so this
// is the sentence both say.
func TestTrustReplyNamesWhatIsReadNowAndWhatWaits(t *testing.T) {
	db, err := storage.OpenPath(filepath.Join(t.TempDir(), "shhh.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	t.Cleanup(forgetProjectTrust)

	answer := project.Trust{Root: "/repo", Fingerprint: "fp1",
		Present: []project.Kind{project.KindSkills, project.KindGate, project.KindServers, project.KindToolchain}}
	withProjectTrust(t, answer)
	manage := trustManager(db)

	if got, want := manage(nil), "✓ trusted /repo · skills · quality suites · MCP servers · toolchain — "+
		"this session reads the toolchain declaration again now, and a backlog run started now follows the answer; its skills, quality suites and MCP servers load from the next session."; got != want {
		t.Errorf("/trust said\n %q\nwant\n %q", got, want)
	}
	if got, want := manage([]string{"off"}), "✓ untrusted /repo · skills · quality suites · MCP servers · toolchain — "+
		"this session reads the toolchain declaration again now, and a backlog run started now follows the answer; its skills, quality suites and MCP servers stop loading from the next session."; got != want {
		t.Errorf("/trust off said\n %q\nwant\n %q", got, want)
	}

	// A checkout declaring only its toolchain still names both halves.
	withProjectTrust(t, project.Trust{Root: "/repo", Present: []project.Kind{project.KindToolchain}})
	if got := manage(nil); !strings.HasSuffix(got, "a backlog run started now follows the answer; "+
		"everything else it declares loads from the next session.") {
		t.Errorf("/trust over a toolchain alone said %q", got)
	}
}

// The doctor and `shhh mcp` both re-run their checks when an offer on a row
// is taken, and both read the checkout's standing to answer. An answer this
// process is still holding from before the write would make the row under
// the offer contradict the offer the reader just accepted.
func TestRecordingTrustDropsTheHeldReading(t *testing.T) {
	db, err := storage.OpenPath(filepath.Join(t.TempDir(), "shhh.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	answer := project.Trust{Root: "/repo", Fingerprint: "fp1", Present: []project.Kind{project.KindSkills}}
	hold := func() {
		t.Helper()
		trustHeld.mu.Lock()
		held := answer
		trustHeld.read = &held
		trustHeld.mu.Unlock()
	}
	stillHeld := func() bool {
		trustHeld.mu.Lock()
		defer trustHeld.mu.Unlock()
		return trustHeld.read != nil
	}
	t.Cleanup(forgetProjectTrust)

	hold()
	if _, err := setProjectTrust(db, answer, true); err != nil {
		t.Fatal(err)
	}
	if stillHeld() {
		t.Error("the reading survived the answer, so a re-run would report the state before it")
	}
	hold()
	if _, err := setProjectTrust(db, answer, false); err != nil {
		t.Fatal(err)
	}
	if stillHeld() {
		t.Error("the reading survived the withdrawal")
	}
	// A write that could not happen leaves the reading alone: there is
	// nothing new to read.
	hold()
	if _, err := setProjectTrust(nil, answer, true); err == nil {
		t.Fatal("a write with nowhere to write reported success")
	}
	if !stillHeld() {
		t.Error("a refused write dropped a reading that is still current")
	}
}

// Withholding is a diagnostic. The doctor's row is a skip with the list on
// it, never a failure, because the session started — with less in it.
func TestDoctorTrustReadsAsADiagnostic(t *testing.T) {
	held := project.Trust{Root: "/repo", Present: []project.Kind{project.KindSkills, project.KindAgents}}
	f := doctorTrust(held, true)
	if f.State != components.DoctorSkipped {
		t.Fatalf("withholding read as %v rather than a diagnostic", f.State)
	}
	if f.Outcome != "untrusted" || !strings.Contains(f.Detail, "agent profiles") {
		t.Errorf("row = %+v", f)
	}
	if f.Apply == nil || f.Action == "" {
		t.Error("the row offers no way to answer")
	}

	// An edited checkout is held: the row names the file that moved, says
	// nothing loads, and offers the one answer that accepts it.
	edited := held
	edited.Granted, edited.Changed, edited.ChangedFiles = true, []project.Kind{project.KindSkills}, []string{".agents/skills"}
	if f := doctorTrust(edited, true); f.Outcome != "changed" || f.State != components.DoctorSkipped ||
		f.Apply == nil || !strings.Contains(f.Consequence, ".agents/skills") || !strings.Contains(f.Consequence, "nothing it declares loads") {
		t.Errorf("an edited checkout reads as %+v", f)
	}
	if f := doctorTrust(project.Trust{Root: "/repo", Granted: true}, true); f.Outcome != "ok" {
		t.Errorf("a trusted checkout reads as %q", f.Outcome)
	}
	// A repository that declares nothing has nothing to withhold, and a
	// warning on every empty checkout is a warning nobody reads.
	if f := doctorTrust(project.Trust{Root: "/repo"}, true); f.Action != "" {
		t.Errorf("an empty checkout was offered trust: %+v", f)
	}
	if f := doctorTrust(project.Trust{}, true); f.Outcome != "empty" {
		t.Errorf("outside a project = %+v", f)
	}
}

// The session says once, before it starts, what the checkout was holding
// back — the headless run has no screen to read it off later.
func TestTrustStartupNoteNamesWhatIsMissing(t *testing.T) {
	withProjectTrust(t, project.Trust{Root: "/repo", Present: []project.Kind{project.KindServers}})
	note := trustStartupNote()
	if !strings.Contains(note, "MCP servers") || !strings.Contains(note, "`shhh trust`") {
		t.Errorf("note = %q", note)
	}
	withProjectTrust(t, project.Trust{Root: "/repo", Granted: true, Present: []project.Kind{project.KindServers}})
	if note := trustStartupNote(); note != "" {
		t.Errorf("a trusted checkout still complained: %q", note)
	}
}

// readTrustAt is what a session's first ask would read in the checkout at
// root, held the way that ask holds it, without changing directory.
func readTrustAt(t *testing.T, root string) project.Trust {
	t.Helper()
	db, err := openStore()
	if err != nil {
		t.Fatal(err)
	}
	read := project.ReadTrust(root, db)
	_ = db.Close()
	trustHeld.mu.Lock()
	trustHeld.read = &read
	trustHeld.mu.Unlock()
	return read
}

// The answer is about what the checkout's files said: an edit to its suites
// holds the checkout — no gate — and every session says which file moved
// until the person accepts it; nothing a session does at its start accepts
// it for them. `shhh trust` does, and `shhh trust off` takes the gate away.
func TestAnEditedCheckoutIsHeldUntilTheChangeIsAccepted(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Cleanup(forgetProjectTrust)
	root := t.TempDir()
	suite := filepath.Join(root, ".shhh", "quality.json")
	if err := os.MkdirAll(filepath.Dir(suite), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(suite, []byte(`{"suites":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	db, err := openStore()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := setProjectTrust(db, readTrustAt(t, root), true); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	if err := os.WriteFile(suite, []byte(`{"suites":{"default":{"checks":[{"name":"t","run":"true"}]}}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// The first session after the edit.
	first := readTrustAt(t, root)
	if openQualityGate(config.Config{}, nil, nil, false) != nil {
		t.Fatal("an edit to the suites loaded the edited suites")
	}
	note := trustStartupNote()
	if !strings.Contains(note, ".shhh/quality.json changed") || !strings.Contains(note, "`shhh trust` reviews the change") {
		t.Errorf("the first session after the edit said %q", note)
	}
	if chat := chatTrust(nil, ""); !slices.Equal(chat.Changed, []string{".shhh/quality.json"}) ||
		!slices.Equal(chat.Withheld, []string{string(project.KindGate)}) || chat.Granted {
		t.Errorf("the start screen was handed %+v", chat)
	}
	restampProjectTrust()

	// The second session is held the same way: the start did not accept it.
	forgetProjectTrust()
	readTrustAt(t, root)
	if note := trustStartupNote(); !strings.Contains(note, ".shhh/quality.json changed") {
		t.Errorf("the second session said %q", note)
	}
	if openQualityGate(config.Config{}, nil, nil, false) != nil {
		t.Fatal("the second session loaded the edited suites")
	}

	// `shhh trust` accepts the change, and the next session has its gate.
	accept := newTrustCmd()
	accept.SetArgs(nil)
	accept.SetOut(io.Discard)
	if err := accept.Execute(); err != nil {
		t.Fatal(err)
	}
	readTrustAt(t, root)
	if note := trustStartupNote(); note != "" {
		t.Errorf("the session after accepting said %q", note)
	}
	if openQualityGate(config.Config{}, nil, nil, false) == nil {
		t.Fatal("the session after accepting has no gate")
	}

	// `shhh trust off` withdraws it.
	cmd := newTrustCmd()
	cmd.SetArgs([]string{"off"})
	cmd.SetOut(io.Discard)
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	readTrustAt(t, root)
	if openQualityGate(config.Config{}, nil, nil, false) != nil {
		t.Error("`shhh trust off` left the gate registered")
	}
	if _, ok := first.Digests[project.KindGate]; !ok {
		t.Error("the reading carried no digest for the kind it named")
	}
}

// A project server's definition edited in a trusted checkout is not admitted
// until the person accepts the edit: a server's command line is what an MCP
// connect starts, and the answer was about the one it said before.
func TestAnEditedServerDefinitionWaitsForTheChangeToBeAccepted(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Cleanup(forgetProjectTrust)
	root := t.TempDir()
	defs := filepath.Join(root, ".mcp.json")
	if err := os.WriteFile(defs, []byte(`{"mcpServers":{"gh":{"command":"a"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	db, err := openStore()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := setProjectTrust(db, readTrustAt(t, root), true); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if err := os.WriteFile(defs, []byte(`{"mcpServers":{"gh":{"command":"b"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	edited := readTrustAt(t, root)
	if opts := mcpOptions(config.Config{}, false); opts.Project.Granted {
		t.Error("an edited definition was admitted on the answer about the old one")
	}
	db, err = openStore()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := setProjectTrust(db, edited, true); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	readTrustAt(t, root)
	if opts := mcpOptions(config.Config{}, false); !opts.Project.Granted {
		t.Error("an accepted definition was refused")
	}
}

// The person's own settings write through shhh is not a change they have to
// accept again; one landing on a checkout that was already held, or beside a
// change nobody accepted, is not an answer about that change.
func TestThePersonsOwnSettingsWriteDoesNotHoldTheCheckout(t *testing.T) {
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
	db, err := openStore()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := setProjectTrust(db, readTrustAt(t, root), true); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	writeSettings := func(body string) func() error {
		return func() error { return os.WriteFile(settings, []byte(body), 0o644) }
	}
	if err := ownSettingsWrite(root, writeSettings("[behavior]\nmode = \"manual\"\n")); err != nil {
		t.Fatal(err)
	}
	if tr := readTrustAt(t, root); !tr.Allows() {
		t.Fatalf("the person's own write held the checkout: %+v", tr.ChangedFiles)
	}

	// A hook somebody else wrote is not accepted by the person's next
	// settings write.
	hooks := filepath.Join(root, ".shhh", "hooks.json")
	if err := os.WriteFile(hooks, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ownSettingsWrite(root, writeSettings("[behavior]\nmode = \"auto\"\n")); err != nil {
		t.Fatal(err)
	}
	if tr := readTrustAt(t, root); !tr.Held() || !slices.Equal(tr.ChangedFiles, []string{".shhh/hooks.json", ".shhh/config.toml"}) {
		t.Errorf("after a settings write beside an unaccepted hook: held %v, files %v", tr.Held(), tr.ChangedFiles)
	}
}

// `shhh trust` takes the one word it has and nothing else.
func TestTrustCommandTakesOffAndNothingElse(t *testing.T) {
	for _, args := range [][]string{{"on"}, {"off", "now"}} {
		cmd := newTrustCmd()
		cmd.SetArgs(args)
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)
		if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "shhh trust [off]") {
			t.Errorf("%v = %v", args, err)
		}
	}
}

// The doctor's trust row in each standing it can report: trusted, trusted and
// held because its files changed since, and not answered for.
func TestDoctorTrustRowGolden(t *testing.T) {
	present := []project.Kind{project.KindSkills, project.KindGate}
	checks := []components.DoctorCheck{
		doctor.Check("trust", doctorTrust(project.Trust{Root: "/repo", Granted: true, Present: present}, true), 0),
		doctor.Check("trust", doctorTrust(project.Trust{Root: "/repo", Granted: true, Present: present,
			Changed: []project.Kind{project.KindGate}, ChangedFiles: []string{".shhh/quality.json"}}, true), 0),
		doctor.Check("trust", doctorTrust(project.Trust{Root: "/repo", Present: present}, true), 0),
		doctor.Check("trust", doctorTrust(project.Trust{Root: "/repo", Granted: true, Present: present,
			Refusals: []project.Refusal{{Kind: project.KindSkills, Path: ".shhh/skills/x",
				Why: ".shhh/skills/x is a link to /etc, outside what trust covers"}}}, true), 0),
	}
	assertReportGolden(t, "doctor.trust", doctor.ReportOf("shhh doctor", "check", "checks", checks).Render(80))
}

// The model is told what the checkout declared and this session held back,
// so an instruction naming the project's suite is not a tool it goes looking
// for — and it is told not to press for trust, which is the person's answer.
// See docs/capabilities/approvals-and-safety.md#the-model-is-told-what-was-held-back.
func TestTrustPromptBlockNamesWhatWasHeldBackAndNotHowToUndoIt(t *testing.T) {
	held := project.Trust{Root: "/checkout", Present: []project.Kind{project.KindSkills, project.KindGate}}
	block := trustPromptBlock(held, false)
	for _, want := range []string{"# Project trust", "skills and quality suites", "ordinary commands", "do not ask them to trust it"} {
		if !strings.Contains(block, want) {
			t.Errorf("the block lacks %q:\n%s", want, block)
		}
	}
	if strings.Contains(block, "/trust") || strings.Contains(block, "shhh trust") {
		t.Errorf("the block must not tell the model how to trust the checkout:\n%s", block)
	}
	if got := trustPromptBlock(held, true); strings.Contains(got, "ordinary commands") {
		t.Errorf("a conversation runs no commands and is not told to check with one:\n%s", got)
	}
	if got := trustPromptBlock(project.Trust{Root: "/checkout", Granted: true, Present: held.Present}, false); got != "" {
		t.Errorf("a trusted checkout withholds nothing and says nothing, got:\n%s", got)
	}
	// A held checkout is told why in its own words — the files that moved —
	// and still not how to accept them.
	moved := project.Trust{Root: "/checkout", Granted: true, Present: held.Present,
		Changed: []project.Kind{project.KindHooks}, ChangedFiles: []string{".shhh/hooks.json"}}
	got := trustPromptBlock(moved, false)
	for _, want := range []string{".shhh/hooks.json changed since the user trusted the checkout", "user's decision"} {
		if !strings.Contains(got, want) {
			t.Errorf("the held block does not say %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "has not trusted") || strings.Contains(got, "/trust") || strings.Contains(got, "shhh trust") {
		t.Errorf("the held block misstates the answer or says how to give it:\n%s", got)
	}
	// A change that removed the only declared file leaves nothing to
	// withhold, and the model is still told the change waits on the user.
	removed := project.Trust{Root: "/checkout", Granted: true,
		Changed: []project.Kind{project.KindHooks}, ChangedFiles: []string{".shhh/hooks.json"}}
	if got := trustPromptBlock(removed, false); !strings.Contains(got, ".shhh/hooks.json changed since the user trusted the checkout") ||
		strings.Contains(got, "/trust") {
		t.Errorf("a held checkout with nothing left told the model:\n%s", got)
	}
}
