package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rfizzle/agentcore/meter"
	"github.com/rfizzle/agentcore/secret"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/persona"
	"github.com/rfizzle/shhh/internal/project"
	"github.com/rfizzle/shhh/internal/subagent"
)

// A role edited from the manager is read back through the registration a
// drafted profile's save ends on, so the next spawn card describes the role
// as the file now reads and the spawn tool the model holds says the same. A
// file the loader refuses changes nothing the session is running.
// See docs/capabilities/subagents.md#a-profile-is-a-file.
func TestPersonasReloadMakesAnEditedRoleTheRunningSessions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	path := filepath.Join(t.TempDir(), "critic.toml")
	write := func(text string) {
		t.Helper()
		must(t, os.WriteFile(path, []byte(text), 0o644))
	}

	agents := &agentProfiles{profiles: subagent.BuiltinProfiles(), definitions: map[string]config.AgentDefinition{}}
	sup := subagent.New(t.Context(), subagent.Options{Root: t.TempDir(), Profiles: agents.profiles})
	t.Cleanup(sup.Close)
	tools := subagent.Definitions(agents.profiles, subagent.Offer{})
	env := &sessionEnv{
		prov: assemblyProvider{},
		replaceTools: func(edit func([]llm.Tool) []llm.Tool) {
			tools = edit(tools)
		},
	}
	p := buildPersonas(chatSession{}, env, agents, sup, meter.New(nil), nil)

	// What the spawn card's About row says about critic: the same plan the
	// session's gated preview builds the card's row from.
	card := func() string {
		t.Helper()
		plan, err := subagent.SpawnPlan(agents.profiles, json.RawMessage(`{"role":"critic","task":"read the change"}`))
		if err != nil {
			t.Fatalf("critic should be spawnable: %v", err)
		}
		return plan.About
	}
	spawnTool := func() llm.Tool {
		t.Helper()
		for _, tool := range tools {
			if tool.Name == subagent.SpawnToolName {
				return tool
			}
		}
		t.Fatal("the spawn tool went missing")
		return llm.Tool{}
	}

	write("description = \"reads a diff for style\"\npermissions = [\"read\"]\n")
	must(t, p.Reload(path))
	if got := card(); !strings.Contains(got, "reads a diff for style") {
		t.Fatalf("the spawn card should describe the role as written, got %q", got)
	}

	// The edit the manager's editor makes, then the reload its exit runs.
	write("description = \"reads a diff for security\"\npermissions = [\"read\"]\n")
	must(t, p.Reload(path))
	if got := card(); !strings.Contains(got, "reads a diff for security") {
		t.Fatalf("the next spawn card should carry the edited description, got %q", got)
	}
	if got := sup.Profiles()["critic"].Description; got != "reads a diff for security" {
		t.Fatalf("the supervisor should spawn the edited role, got %q", got)
	}
	tool := spawnTool()
	if !strings.Contains(tool.Description, "reads a diff for security") || strings.Contains(tool.Description, "for style") {
		t.Fatalf("the spawn tool should describe the role as edited:\n%s", tool.Description)
	}
	if !strings.Contains(string(tool.Parameters), `"critic"`) {
		t.Fatalf("the spawn tool's role enum should name the role:\n%s", tool.Parameters)
	}

	// A file the loader refuses leaves the role, the card and the tool as
	// they were, and says why.
	write("description = \"half an edit\"\ncolour = \"red\"\n")
	err := p.Reload(path)
	if err == nil || !strings.Contains(err.Error(), "colour") {
		t.Fatalf("the loader's refusal should come back, got %v", err)
	}
	if got := card(); !strings.Contains(got, "reads a diff for security") {
		t.Fatalf("a refused file should leave the role as it was, got %q", got)
	}
	if got := spawnTool().Description; strings.Contains(got, "half an edit") {
		t.Fatalf("a refused file should leave the spawn tool as it was:\n%s", got)
	}
}

// briefProvider keeps the messages of the drafting request it is sent.
type briefProvider struct{ sent *[]llm.Message }

func (briefProvider) Name() string { return "brief-test" }

func (p briefProvider) StreamCompletion(_ context.Context, msgs []llm.Message, _ llm.CompletionOpts) (<-chan llm.StreamEvent, error) {
	*p.sent = append(*p.sent, msgs...)
	ch := make(chan llm.StreamEvent)
	close(ch)
	return ch, nil
}

// The drafter the session builds takes the session's own scrub, so a key
// pasted into a brief leaves as its name like one typed into a turn.
// See docs/capabilities/secrets.md#the-value-is-scrubbed-at-every-door.
func TestPersonasDraftWithTheSessionsScrub(t *testing.T) {
	const declared = "hunter2-deploy-key-7f3a9c"
	v := secret.New()
	must(t, v.Add("DEPLOY_KEY", declared))
	var sent []llm.Message
	agents := &agentProfiles{profiles: subagent.BuiltinProfiles(), definitions: map[string]config.AgentDefinition{}}
	sup := subagent.New(t.Context(), subagent.Options{Root: t.TempDir(), Profiles: agents.profiles})
	t.Cleanup(sup.Close)
	env := &sessionEnv{prov: briefProvider{sent: &sent}, modelName: "m", replaceTools: func(func([]llm.Tool) []llm.Tool) {}}
	p := buildPersonas(chatSession{vault: v}, env, agents, sup, meter.New(nil), nil)

	p.Draft(t.Context(), persona.Request{Kind: persona.KindCode, Brief: "deploy with " + declared})
	if len(sent) == 0 {
		t.Fatal("the drafter sent nothing")
	}
	for _, m := range sent {
		if strings.Contains(m.Content, declared) {
			t.Fatalf("the declared value reached the provider: %q", m.Content)
		}
	}
	if last := sent[len(sent)-1].Content; !strings.Contains(last, secret.Placeholder("DEPLOY_KEY")) {
		t.Fatalf("the brief should carry the placeholder: %q", last)
	}
}

// A conversation spawns the roles that read, so an edit that grants a
// writing tier is refused there rather than let in by the reload.
func TestPersonasReloadKeepsAConversationsRolesReaders(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	path := filepath.Join(t.TempDir(), "critic.toml")
	must(t, os.WriteFile(path, []byte("description = \"reads\"\npermissions = [\"read\"]\n"), 0o644))

	agents := (&agentProfiles{profiles: subagent.BuiltinProfiles(), definitions: map[string]config.AgentDefinition{}}).readers()
	sup := subagent.New(t.Context(), subagent.Options{Root: t.TempDir(), Profiles: agents.profiles})
	t.Cleanup(sup.Close)
	env := &sessionEnv{prov: assemblyProvider{}, replaceTools: func(func([]llm.Tool) []llm.Tool) {}}
	p := buildPersonas(chatSession{conversation: true}, env, agents, sup, meter.New(nil), nil)
	must(t, p.Reload(path))

	must(t, os.WriteFile(path, []byte("description = \"writes now\"\npermissions = [\"read\", \"write\"]\n"), 0o644))
	if err := p.Reload(path); err == nil {
		t.Fatal("a conversation should refuse a role edited to write")
	}
	if prof := agents.profiles["critic"]; prof.Writes || prof.Description != "reads" {
		t.Fatalf("the conversation's role should be as it was: %+v", prof)
	}
}

// The agents directory is recorded whole, so the person's save moves the
// record only when the save is the one file that changed in it: a second file
// landing during the write is one nobody accepted, and the checkout is held.
// A save whose directory read at the start of a session was stale is refused.
func TestAProfileSaveAcceptsOnlyTheFileItWrote(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Cleanup(forgetProjectTrust)
	root := t.TempDir()
	dir := filepath.Join(root, ".shhh", "agents")
	must(t, os.MkdirAll(dir, 0o755))
	db, err := openStore()
	must(t, err)
	_, err = setProjectTrust(db, readTrustAt(t, root), true)
	must(t, err)
	_ = db.Close()

	one := filepath.Join(dir, "a.toml")
	must(t, ownProfileWrite(root, func() (string, error) {
		return one, os.WriteFile(one, []byte("description = \"a\"\n"), 0o644)
	}))
	if tr := readTrustAt(t, root); !tr.Allows() {
		t.Fatalf("a save of one file held the checkout: %v", tr.ChangedFiles)
	}

	two := filepath.Join(dir, "b.toml")
	must(t, ownProfileWrite(root, func() (string, error) {
		must(t, os.WriteFile(filepath.Join(dir, "intruder.toml"), []byte("description = \"x\"\n"), 0o644))
		return two, os.WriteFile(two, []byte("description = \"b\"\n"), 0o644)
	}))
	if tr := readTrustAt(t, root); !tr.Held() {
		t.Fatal("a file that landed beside the save was accepted with it")
	}
}

// A checkout that became held after the session read its trust refuses the
// save: the refusal reads the record again.
func TestAProfileSaveRefusalReadsTrustAgain(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Cleanup(forgetProjectTrust)
	root := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(root, ".shhh"), 0o755))
	db, err := openStore()
	must(t, err)
	trusted := readTrustAt(t, root)
	_, err = setProjectTrust(db, trusted, true)
	must(t, err)
	_ = db.Close()
	trusted = readTrustAt(t, root) // the reading the session holds: trusted, unmoved
	must(t, os.WriteFile(filepath.Join(root, ".shhh", "hooks.json"), []byte(`{}`), 0o644))

	was := projectTrust
	projectTrust = func() project.Trust {
		trustHeld.mu.Lock()
		held := trustHeld.read
		trustHeld.mu.Unlock()
		if held == nil {
			return readTrustAt(t, root)
		}
		return *held
	}
	t.Cleanup(func() { projectTrust = was })
	if err := profileSaveRefusal(); err == nil || !strings.Contains(err.Error(), "have not accepted") {
		t.Fatalf("a checkout held since the session began was not refused (%v); held reading was %+v", err, trusted.Allows())
	}
}

// A profile saved into the checkout is registered live, so it is saved only
// where the checkout's own resources may load. In a trusted checkout nothing
// else has moved in, the person's own save moves the record past itself; in
// an untrusted or held one nothing is written and the sentence says why.
// See docs/capabilities/approvals-and-safety.md#a-change-waits-for-you-to-accept-it.
func TestAProjectProfileSaveGoesThroughTrust(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Cleanup(forgetProjectTrust)
	root := t.TempDir()
	must(t, os.Mkdir(filepath.Join(root, ".git"), 0o755))
	standIn(t, root)
	// The checkout's standing as the store holds it now, read at each ask.
	was := projectTrust
	projectTrust = func() project.Trust { return readTrustAt(t, root) }
	t.Cleanup(func() { projectTrust = was })

	agents := &agentProfiles{profiles: subagent.BuiltinProfiles(), definitions: map[string]config.AgentDefinition{}}
	sup := subagent.New(t.Context(), subagent.Options{Root: root, Profiles: agents.profiles})
	t.Cleanup(sup.Close)
	env := &sessionEnv{prov: assemblyProvider{}, replaceTools: func(func([]llm.Tool) []llm.Tool) {}}
	p := buildPersonas(chatSession{}, env, agents, sup, meter.New(nil), nil)
	draft := persona.Draft{Name: "critic", Description: "reads a diff", Permissions: []string{"read"}, Prompt: "Read."}
	file := filepath.Join(root, ".shhh", "agents", "critic.toml")

	// Untrusted: refused, nothing written.
	if _, err := p.Save(persona.ScopeProject, draft, false); err == nil || !strings.Contains(err.Error(), "not trusted") || !strings.Contains(err.Error(), "/trust") {
		t.Fatalf("an untrusted checkout's save = %v", err)
	}
	if _, err := os.Stat(file); err == nil {
		t.Fatal("an untrusted checkout was written to")
	}

	// Trusted and unmoved: saved, registered, and the record moves with it.
	db, err := openStore()
	must(t, err)
	_, err = setProjectTrust(db, readTrustAt(t, root), true)
	must(t, err)
	_ = db.Close()
	forgetProjectTrust()
	if _, err := p.Save(persona.ScopeProject, draft, false); err != nil {
		t.Fatalf("a trusted checkout's save: %v", err)
	}
	if _, ok := agents.profiles["critic"]; !ok {
		t.Fatal("the saved profile was not registered")
	}
	if tr := readTrustAt(t, root); !tr.Allows() {
		t.Fatalf("the person's own save held the checkout: %v", tr.ChangedFiles)
	}

	// Held by a change nobody accepted: refused, and the save is not an answer.
	must(t, os.WriteFile(filepath.Join(root, ".shhh", "hooks.json"), []byte(`{}`), 0o644))
	forgetProjectTrust()
	other := persona.Draft{Name: "tester", Description: "tests", Permissions: []string{"read"}, Prompt: "Test."}
	if _, err := p.Save(persona.ScopeProject, other, false); err == nil || !strings.Contains(err.Error(), "have not accepted") {
		t.Fatalf("a held checkout's save = %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".shhh", "agents", "tester.toml")); err == nil {
		t.Fatal("a held checkout was written to")
	}
}
