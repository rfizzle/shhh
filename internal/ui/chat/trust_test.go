package chat

import (
	"fmt"
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/trust"
)

// The screen names what the checkout was not allowed to load, and offers the
// answer. Without it a session in a fresh clone is quietly smaller than the
// same session in a trusted one, with nothing on screen to say why.
func TestStartScreenNamesWhatWasWithheld(t *testing.T) {
	info := startFixture()
	info.Gate = StartGate{Path: ".shhh/quality.json"}
	info.Trust = Trust{Withheld: []string{"skills", "quality suites"}}
	m := startModel(t, info)

	screen := m.renderStartScreen(110)
	for _, want := range []string{"trust", "withheld", "skills, quality suites", "/trust reviews them"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the screen does not say %q:\n%s", want, screen)
		}
	}
	// The gate line is the one that would otherwise lie: a configured gate
	// that was withheld must not read as one nobody wrote.
	if strings.Contains(screen, "not configured") {
		t.Errorf("a withheld gate read as an absent one:\n%s", screen)
	}
	// A checkout that was trusted, or that declares nothing, says nothing
	// here: a row that reads the same on every session is a row nobody
	// reads by the third one.
	m.start = new(startFixture())
	if got := m.renderStartScreen(110); strings.Contains(got, "trust ") {
		t.Errorf("a trusted checkout drew a trust row:\n%s", got)
	}
}

// A trusted checkout whose files changed since it was trusted is held: the
// screen names the files that moved, says nothing loads, and names the one
// act that accepts them, and it says the held row in place of the withheld
// one.
func TestStartScreenNamesTheFilesAHeldCheckoutChanged(t *testing.T) {
	info := startFixture()
	info.Trust = Trust{Withheld: []string{"quality suites"}, Changed: []string{".shhh/quality.json"}}
	screen := startModel(t, info).renderStartScreen(110)
	for _, want := range []string{"trust", "held", ".shhh/quality.json changed since you trusted it", "/trust reviews the change"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the screen does not say %q:\n%s", want, screen)
		}
	}
	if strings.Contains(screen, "withheld") {
		t.Errorf("a held checkout read as an untrusted one:\n%s", screen)
	}
	if !(Trust{Withheld: []string{string(trust.KindGate)}}).withholds(trust.KindGate) {
		t.Error("the gate is in the list and was not found")
	}
}

// /status says it in words too: the terminals that have no rail also have no
// start screen left once the session is under way.
func TestStatusCommandNamesWhatWasWithheld(t *testing.T) {
	info := startFixture()
	info.Trust = Trust{Withheld: []string{"skills", "MCP servers"}}
	m := startModel(t, info)
	text, _ := m.statusCommand()
	for _, want := range []string{"Withheld", "not trusted", "skills and MCP servers", "/trust"} {
		if !strings.Contains(text, want) {
			t.Errorf("/status missing %q:\n%s", want, text)
		}
	}
	info.Trust = Trust{Withheld: []string{"quality suites"}, Changed: []string{".shhh/quality.json"}}
	cm := startModel(t, info)
	changed, _ := cm.statusCommand()
	for _, want := range []string{"Held", ".shhh/quality.json changed since you trusted this checkout",
		"quality suites are not in this session", "/trust accepts"} {
		if !strings.Contains(changed, want) {
			t.Errorf("/status missing %q:\n%s", want, changed)
		}
	}
	quiet := startModel(t, startFixture())
	if got, _ := quiet.statusCommand(); strings.Contains(got, "Withheld") {
		t.Errorf("a trusted checkout was reported as withholding:\n%s", got)
	}
}

// /trust is answered by the session that wired it, and says where the answer
// lives when nothing did.
func TestTrustCommandGoesToTheSessionsAnswer(t *testing.T) {
	info := startFixture()
	var got []string
	info.Trust = Trust{Manage: func(args []string) string {
		got = args
		return "recorded"
	}}
	m := startModel(t, info)
	if out := m.trustCommand([]string{"off"}); out != "recorded" {
		t.Errorf("trustCommand = %q", out)
	}
	if strings.Join(got, ",") != "off" {
		t.Errorf("args = %v", got)
	}
	bare := startModel(t, startFixture())
	if out := bare.trustCommand(nil); !strings.Contains(out, "`shhh trust`") {
		t.Errorf("a session with no answer to give said %q", out)
	}
}

// A trusted checkout with a kind the answer could not cover names it: the row
// says which kinds and the first sentence, the gate line says why a configured
// gate is absent, and /status lists every sentence and that /trust does not
// lift them.
func TestARefusedKindIsNamedNotDropped(t *testing.T) {
	tr := Trust{Granted: true, Refusals: []trust.Refusal{
		{Kind: trust.KindGate, Path: ".shhh/quality.json", Why: ".shhh/quality.json is not a regular file"},
		{Kind: trust.KindSkills, Path: ".shhh/skills/x", Why: ".shhh/skills/x is a link to /etc, outside what trust covers"},
	}}
	note, ok := trustNote(tr)
	if !ok || note.Value != "quality suites, skills not loaded" || note.Detail != ".shhh/quality.json is not a regular file · 1 more" {
		t.Errorf("row = %+v", note)
	}
	info := startFixture()
	info.Trust = tr
	screen := startModel(t, info).renderStartScreen(110)
	if !strings.Contains(screen, "not loaded") || strings.Contains(screen, "runs without asking") {
		t.Errorf("the gate line does not say it was not loaded:\n%s", screen)
	}
	want := "Not loaded\n.shhh/quality.json is not a regular file.\n.shhh/skills/x is a link to /etc, outside what trust covers.\n" +
		"So this checkout's quality suites and skills are not in this session, and /trust does not change it: fixing the path does."
	if got := tr.status(); got != want {
		t.Errorf("status = %q", got)
	}
}

// /status names the keys the file had not read, with the sentences the load
// built, and says nothing for a file with none or a session with no start
// screen.
func TestStatus_NamesTheKeysTheSettingsFileHadNotRead(t *testing.T) {
	info := startFixture()
	info.Project.ConfigFile = ".shhh/config.toml"
	m := startModel(t, info)
	if got := m.settingsStatus(); got != "" {
		t.Errorf("a file with nothing skipped has a block: %q", got)
	}
	info.NotRead = []NotReadKey{{Key: "web.allow_hosts"}, {Key: "todo.root"}}
	info.NotReadLines = []string{"web.allow_hosts in .shhh/config.toml is not read from the project file — r1; set it in ~/c.toml", "todo.root in .shhh/config.toml is not read from the project file — r2; set it in ~/c.toml"}
	want := "Settings\n.shhh/config.toml is in force without web.allow_hosts and todo.root.\n" +
		"web.allow_hosts in .shhh/config.toml is not read from the project file — r1; set it in ~/c.toml.\n" +
		"todo.root in .shhh/config.toml is not read from the project file — r2; set it in ~/c.toml."
	if got := startModel(t, info).settingsStatus(); got != want {
		t.Errorf("status = %q\nwant     %q", got, want)
	}
	if got := (Model{}).settingsStatus(); got != "" {
		t.Errorf("a session with no start screen has a block: %q", got)
	}
}

// Thousands of refused paths are one sentence per kind and a count, on the
// row and in /status.
func TestManyRefusalsStayBoundedOnScreen(t *testing.T) {
	tr := Trust{Granted: true}
	for i := range 3000 {
		p := fmt.Sprintf(".shhh/skills/l%04d", i)
		tr.Refusals = append(tr.Refusals, trust.Refusal{Kind: trust.KindSkills, Path: p, Why: p + " is a link to ../gone, which is not there"})
	}
	status := tr.status()
	note, _ := trustNote(tr)
	if len(status) > 600 || !strings.Contains(status, "and 2999 more") {
		t.Errorf("status is %d bytes: %.300s", len(status), status)
	}
	if !strings.HasSuffix(note.Detail, "· 2999 more") {
		t.Errorf("row = %+v", note)
	}
}
