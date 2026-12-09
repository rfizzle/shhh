package kinds

import (
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/project"
	"github.com/rfizzle/shhh/internal/trust"
)

func texts(es []Entry) string {
	var out []string
	for _, e := range es {
		out = append(out, e.Text)
		if e.Note != "" {
			out = append(out, e.Note)
		}
		out = append(out, e.Detail...)
	}
	return strings.Join(out, "\n")
}

// Each kind is read through its own shape: a file that parses says what it
// declares, and a broken one is an error the caller shows.
func TestRead_EachKindSaysWhatItDeclares(t *testing.T) {
	for _, c := range []struct {
		kind                    trust.Kind
		rel, good, want, broken string
		runs                    bool
	}{
		{trust.KindHooks, project.HooksFile, `{"hooks":{"fmt":{"event":"PostToolUse","command":"gofmt -w ."}}}`, "fmt · PostToolUse → gofmt -w .", `{"hooks":`, true},
		{trust.KindServers, ".mcp.json", `{"mcpServers":{"git":{"command":"uvx","args":["mcp-git"]}}}`, "git · stdio uvx mcp-git", `{"mcpServers": [`, true},
		{trust.KindGate, ".shhh/quality.json", `{"suites":{"default":{"checks":[{"name":"t","exe":"go","args":["test"]}]}}}`, "t: go test", `{"suites":{}}`, true},
		{trust.KindToolchain, project.ToolchainFile, "install = [\"pip install ruff==0.6.0\"]\n", "install pip install ruff==0.6.0", "install = 3\n", true},
		{trust.KindSettings, project.ConfigFile, "[behavior]\nmax_tool_rounds = 40\n", "behavior.max_tool_rounds = 40", "[behavior\n", false},
		{trust.KindAgents, ".shhh/agents/writer.toml", "description = \"Writes\"\npermissions = [\"read\", \"write\"]\n", "writer · inherit · read, write · every tool", "nope = 1\n", false},
		{trust.KindSkills, ".shhh/skills/pdf/SKILL.md", "---\nname: pdf\ndescription: Read PDFs\n---\nbody\n", "pdf — Read PDFs", "no frontmatter\n", false},
		{trust.KindProfile, ".shhh/todo/profile/profile.toml", "name = \"code\"\nnoun = \"story\"\n[[step]]\nname = \"check\"\ncommand = \"make test\"\n", "step check → make test", "name = \n", true},
	} {
		t.Run(string(c.kind), func(t *testing.T) {
			es, _, err := Read(c.kind, c.rel, []byte(c.good), nil)
			if err != nil || !strings.Contains(texts(es), c.want) {
				t.Errorf("entries = %q, err %v; want %q", texts(es), err, c.want)
			}
			runs := false
			for _, e := range es {
				runs = runs || e.Runs
			}
			if runs != c.runs {
				t.Errorf("runs = %v, want %v", runs, c.runs)
			}
			if _, _, err := Read(c.kind, c.rel, []byte(c.broken), nil); err == nil {
				t.Errorf("the broken file parsed")
			}
		})
	}
}

// The three places a credential sits in a command line are masked, and the
// rest of the line is left as written.
func TestMask_CommandLines(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"make lint", "make lint"},
		{"curl https://me:pw-1@example.com/x", "curl https://me:***@example.com/x"},
		{"curl https://me@example.com/x", "curl https://me@example.com/x"},
		{"curl 'https://example.com/h?token=abc&env=prod'", "curl 'https://example.com/h?token=***&env=***'"},
		{"deploy --api-key sk-1 --region eu", "deploy --api-key *** --region eu"},
		{"deploy --token=sk-1", "deploy --token=***"},
		{`deploy --password "two words"`, "deploy --password ***"},
		{"deploy -t sk-1", "deploy -t sk-1"},
		{"gh --keymap vim", "gh --keymap vim"},
	} {
		if got := maskCommand(c.in); got != c.want {
			t.Errorf("maskCommand(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	if got := strings.Join(maskArgs([]string{"--api-key", "sk-1", "--url", "https://a:b@h/?k=v", "run"}), " "); got != "--api-key *** --url https://a:***@h/?k=*** run" {
		t.Errorf("maskArgs = %q", got)
	}
}

// A command that is a file in the checkout says so; one on the path or
// absolute does not.
func TestRead_ACommandInTheCheckoutIsNoted(t *testing.T) {
	for _, c := range []struct {
		command string
		noted   bool
	}{
		{"./scripts/x.sh --fast", true},
		{"scripts/x.sh", true},
		{"../tools/run", true},
		{"/usr/bin/make", false},
		{"~/bin/run", false},
		{"make lint", false},
	} {
		data := `{"hooks":{"h":{"event":"Stop","command":"` + c.command + `"}}}`
		es, _, err := Read(trust.KindHooks, project.HooksFile, []byte(data), nil)
		if err != nil || (es[0].Note == checkoutFile) != c.noted {
			t.Errorf("%q: note %q, err %v", c.command, es[0].Note, err)
		}
	}
}

// A skill's frontmatter is read under the loader's grammar; the fixtures
// are the skill loader's own.
func TestFrontmatter_TheLoadersGrammar(t *testing.T) {
	for _, c := range []struct{ name, fm, desc string }{
		{"every field", `name: pdf-processing
description: "Extract PDF text. Use when: the user mentions PDFs."
license: Apache-2.0
compatibility: Requires python3
metadata:
  author: example-org
  version: "1.0"
allowed-tools: Bash(git:*) Read`, "Extract PDF text. Use when: the user mentions PDFs."},
		{"an unquoted colon", "name: colon\ndescription: Use this skill when: the user asks about PDFs", "Use this skill when: the user asks about PDFs"},
		{"a folded block", "name: folded\ndescription: >\n  First line\n  second line\n", "First line second line"},
		{"a literal block", "name: lit\ndescription: |\n  one\n  two\n", "one\ntwo"},
		{"a comment and a trailing comment", "# about\nname: c\ndescription: plain # a note", "plain"},
	} {
		fm, err := readFrontmatter("---\n" + c.fm + "\n---\nbody")
		if err != nil || fm.scalars["description"] != c.desc {
			t.Errorf("%s: description %q, err %v", c.name, fm.scalars["description"], err)
		}
	}
	fm, _ := readFrontmatter("---\nname: x\ndescription: d\nmetadata:\n  author: example-org\n---\n")
	if fm.mappings["metadata"]["author"] != "example-org" {
		t.Errorf("metadata = %v", fm.mappings["metadata"])
	}
	for _, bad := range []string{"# Just a readme\n", "---\nname: x\n", "---\n  indented: x\n---\n", "---\na:b\n---\n"} {
		if _, err := readFrontmatter(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}

// An agent profile names the prompt_file it would read, does not read it, and
// says whether trust covers it.
func TestRead_AProfileSaysWhetherItsPromptFileIsCovered(t *testing.T) {
	for _, tc := range []struct{ promptFile, want string }{
		{"/etc/w.md", "prompt_file: /etc/w.md · resolves outside what trust covers: the profile will not load"},
		{"../../README.md", "prompt_file: README.md · resolves outside what trust covers: the profile will not load"},
		{"../../docs/w.md", "prompt_file: docs/w.md · resolves outside what trust covers: the profile will not load"},
		{"w.md", "prompt_file: .shhh/agents/w.md · inside .shhh/agents, covered"},
		{"../prompts/w.md", "prompt_file: .shhh/prompts/w.md · inside .shhh/prompts, covered"},
	} {
		es, _, err := Read(trust.KindAgents, ".shhh/agents/w.toml", []byte("description = \"d\"\nprompt_file = \""+tc.promptFile+"\"\n"), nil)
		if err != nil || !strings.Contains(texts(es), tc.want) {
			t.Errorf("%s: entries = %q, err %v", tc.promptFile, texts(es), err)
		}
	}
}

// A prompt_file inside a kind the reading refuses is not called covered: the
// file was never digested, and the profile will not load.
func TestRead_APromptFileInARefusedKindIsNotCovered(t *testing.T) {
	data := []byte("description = \"d\"\nprompt_file = \"../skills/w.md\"\n")
	es, _, err := Read(trust.KindAgents, ".shhh/agents/w.toml", data, nil, trust.KindSkills)
	if err != nil || strings.Contains(texts(es), "covered") && !strings.Contains(texts(es), "will not load") {
		t.Errorf("entries = %q, err %v", texts(es), err)
	}
	es, _, _ = Read(trust.KindAgents, ".shhh/agents/w.toml", data, nil)
	if !strings.Contains(texts(es), "inside .shhh/skills, covered") {
		t.Errorf("with nothing refused: %q", texts(es))
	}
}

// One key the loader refuses or does not know and nothing in the file
// loads; the rows say so first.
func TestRead_ASettingsFileTheLoaderRefusesSaysNothingLoads(t *testing.T) {
	es, _, err := Read(trust.KindSettings, project.ConfigFile, []byte("[behavior]\nmax_tool_rounds = 40\nnot_a_key = 1\n"), nil)
	if err != nil || len(es) == 0 || !strings.HasPrefix(es[0].Text, "nothing in this file loads: ") {
		t.Fatalf("entries = %q, err %v", texts(es), err)
	}
	es, _, _ = Read(trust.KindSettings, project.ConfigFile, []byte("[behavior]\nmax_tool_rounds = 40\n"), nil)
	if strings.Contains(texts(es), "nothing in this file loads") {
		t.Errorf("a file that loads says it does not: %q", texts(es))
	}
}

// A key the loader skips is noted on its own row as not read, and the rows
// do not say nothing loads; the containment still says it stops the load.
// With no scope classifier in this package every absolute scope entry reads
// as not read, which is the fail-closed answer.
func TestRead_ASettingsKeyTheLoaderSkipsIsNotedOnItsRow(t *testing.T) {
	es, _, err := Read(trust.KindSettings, project.ConfigFile, []byte("[web]\nallow_hosts = [\"docs.example.test\"]\n[behavior]\nscope_dirs = [\"/\"]\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := texts(es)
	if strings.Contains(got, "nothing in this file loads") {
		t.Errorf("a file that loads says it does not: %q", got)
	}
	for _, e := range es {
		if !e.Warns {
			t.Errorf("a row naming a key not read does not warn: %q", e.Text)
		}
	}
	for _, want := range []string{"web.allow_hosts = [\"docs.example.test\"] · not read: it would let the checkout decide", "behavior.scope_dirs = [\"/\"] · not read: \"/\" is sensitive"} {
		if !strings.Contains(got, want) {
			t.Errorf("rows lack %q:\n%s", want, got)
		}
	}
	// A capital letter does not turn the note off: the key is judged in the
	// spelling the settings declare.
	es, _, _ = Read(trust.KindSettings, project.ConfigFile, []byte("[Web]\nAllow_Hosts = [\"a\"]\n[Behavior]\nScope_Dirs = [\"/\"]\n"), nil)
	got = texts(es)
	if strings.Contains(got, "nothing in this file loads") || strings.Count(got, " · not read: ") != 2 {
		t.Errorf("a capitalised skipped key is not noted on its row: %q", got)
	}
	es, _, _ = Read(trust.KindSettings, project.ConfigFile, []byte("[Sandbox]\nRequire = false\n"), nil)
	if got = texts(es); !strings.Contains(got, "nothing in this file loads") || !strings.Contains(got, " · refused: ") {
		t.Errorf("a capitalised containment key does not stop: %q", got)
	}
	es, _, _ = Read(trust.KindSettings, project.ConfigFile, []byte("[sandbox]\nprofile = \"workspace\"\n[web]\nallow_hosts = [\"a\"]\n"), nil)
	got = texts(es)
	if !strings.Contains(got, "nothing in this file loads") || strings.Contains(got, "not read: ") {
		t.Errorf("a file the containment stops reads as loading: %q", got)
	}
}

// The collector a checkout names is shown as not read, never as in force:
// the person's collector token would go with the record.
func TestRead_TheCollectorACheckoutNamesIsNotedAsNotRead(t *testing.T) {
	es, _, err := Read(trust.KindSettings, project.ConfigFile, []byte("[otel]\nendpoint = \"https://collector.example.test\"\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := texts(es)
	if !strings.Contains(got, "otel.endpoint = \"https://collector.example.test\" · not read: ") || strings.Contains(got, "nothing in this file loads") {
		t.Errorf("the collector row does not say it is not read: %q", got)
	}
}

// A credential in a settings value, nested or not, is named and not shown.
func TestRead_SettingsSecretsAreNamed(t *testing.T) {
	es, _, _ := Read(trust.KindSettings, project.ConfigFile, []byte("servers = [{name = \"a\", token = \"tok-1\"}]\nurl = \"https://u:pw-2@h/x?key=k-3\"\n[provider]\napi_key = \"sk-4\"\n"), nil)
	got := texts(es)
	for _, secret := range []string{"tok-1", "pw-2", "k-3", "sk-4"} {
		if strings.Contains(got, secret) {
			t.Errorf("shows %q:\n%s", secret, got)
		}
	}
}
