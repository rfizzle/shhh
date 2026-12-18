package process

import (
	"encoding/json"
	"strings"
	"testing"
)

// A start that sets a variable naming code the program loads before its own
// command line is refused with the variable named, at the summary the card is
// built from and again at the spawn, so a caller that skipped the classifier
// reaches the same refusal.
func TestEnv_LoaderVariablesAreRefusedByName(t *testing.T) {
	s := newTestSupervisor(t, nil)
	for _, name := range []string{
		"NODE_OPTIONS", "LD_PRELOAD", "LD_LIBRARY_PATH", "DYLD_INSERT_LIBRARIES", "PYTHONSTARTUP",
		"BASH_ENV", "ENV", "GIT_SSH_COMMAND", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT",
		"GIT_CONFIG_KEY_0", "SSH_ASKPASS", "GOFLAGS", "RUSTC_WRAPPER",
	} {
		args := `{"action":"start","name":"x","command":"true","env":{"` + name + `":"v"}}`
		if _, _, err := StartSummary(json.RawMessage(args)); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("StartSummary(%s) error %v, want one naming %s", name, err, name)
		}
		if err := executeErr(t, s, args); !strings.Contains(err.Error(), name) || !strings.Contains(err.Error(), "cannot be set on a start") {
			t.Errorf("start with %s: error %v, want the refusal naming it", name, err)
		}
	}
	for _, ok := range []string{"PORT", "NODE_ENV", "TZ", "PYTHONUNBUFFERED", "GOROOT", "CDPATH", "PS4", "GITHUB_TOKEN", "LDFLAGS", "GIT_AUTHOR_NAME"} {
		args := `{"action":"start","name":"x","command":"true","env":{"` + ok + `":"v"}}`
		if _, _, err := StartSummary(json.RawMessage(args)); err != nil {
			t.Errorf("StartSummary with %s: %v, want it accepted", ok, err)
		}
	}
}

// Names are matched whatever their letter case: a spelling a case-insensitive
// platform reads as the loader's is refused too, and the cost on a platform
// that is case-sensitive is a refusal of a variable that did nothing.
func TestEnv_RefusalIgnoresLetterCase(t *testing.T) {
	for _, name := range []string{"ld_preload", "Ld_Preload", "node_options", "Path", "home", "git_config_count", "dyld_insert_libraries"} {
		args := `{"action":"start","name":"x","command":"true","env":{"` + name + `":"v"}}`
		if _, _, err := StartSummary(json.RawMessage(args)); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("StartSummary with %s: error %v, want a refusal naming it", name, err)
		}
	}
}

// A name that is not one is refused for its shape, whatever it carries: space,
// an equals sign, nothing at all.
func TestEnv_MalformedNamesAreRefused(t *testing.T) {
	for _, name := range []string{"", " PORT", "PORT ", "A=B", "A B", "1A", "A\nB", "A\n", "LD_PRELOAD "} {
		raw, _ := json.Marshal(map[string]any{"action": "start", "name": "x", "command": "true", "env": map[string]string{name: "v"}})
		if _, _, err := StartSummary(raw); err == nil || !strings.Contains(err.Error(), "invalid environment variable name") {
			t.Errorf("StartSummary with name %q: error %v, want the shape refusal", name, err)
		}
	}
}

// The card, the rules and the spawn read one parse of the call: a name given
// twice has one value, the same one wherever it is read.
func TestEnv_ADuplicateNameHasOneValueEverywhere(t *testing.T) {
	args := json.RawMessage(`{"action":"start","name":"x","command":"true","env":{"PORT":"1","PORT":"2","A":"z"}}`)
	c, gated, ok, err := newTestSupervisor(t, nil).CommandOf(ToolName, args)
	if err != nil || !gated || !ok {
		t.Fatalf("CommandOf = %v %v %v %v", c, gated, ok, err)
	}
	if got, want := strings.Join(c.Env, "|"), "A=z|PORT=2"; got != want {
		t.Fatalf("the card's pairs = %q, want %q", got, want)
	}
	var a toolArgs
	if err := json.Unmarshal(args, &a); err != nil {
		t.Fatal(err)
	}
	spawn, err := extraPairs(a.Env)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(spawn, "|") != strings.Join(c.Env, "|") {
		t.Errorf("the spawn got %v, the card shows %v", spawn, c.Env)
	}
}

// A start's own pairs are the call's contribution, sorted, with the command
// left bare; a start with none contributes none.
func TestCommandOf_AStartCarriesItsPairs(t *testing.T) {
	s := newTestSupervisor(t, nil)
	c, _, _, err := s.CommandOf(ToolName, json.RawMessage(`{"action":"start","name":"web","command":"npm run dev","env":{"PORT":"3001","NODE_ENV":"test"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Line != "npm run dev" || c.Typed || strings.Join(c.Env, "|") != "NODE_ENV=test|PORT=3001" {
		t.Errorf("contribution = %+v", c)
	}
	c, _, _, _ = s.CommandOf(ToolName, json.RawMessage(`{"action":"start","name":"web","command":"npm run dev"}`))
	if len(c.Env) != 0 {
		t.Errorf("a start with no env carries %v", c.Env)
	}
	// Text typed into a process has no environment.
	c, _, _, _ = s.CommandOf(ToolName, json.RawMessage(`{"action":"input","name":"sh","text":"ls\n","env":{"A":"b"}}`))
	if len(c.Env) != 0 || !c.Typed {
		t.Errorf("an input's contribution = %+v", c)
	}
}

// A refusal reaches the classifier as the call's error, so no card is built.
func TestCommandOf_ARefusedNameIsTheCallsError(t *testing.T) {
	_, _, _, err := newTestSupervisor(t, nil).CommandOf(ToolName, json.RawMessage(`{"action":"start","name":"x","command":"true","env":{"LD_PRELOAD":"/x.so"}}`))
	if err == nil || !strings.Contains(err.Error(), "LD_PRELOAD") {
		t.Fatalf("error = %v, want the refusal naming LD_PRELOAD", err)
	}
}

// What the model reads names every refused variable, so it does not learn the
// list by trying.
func TestDefinition_NamesEveryRefusedVariable(t *testing.T) {
	desc := string(Definition().Parameters)
	for _, name := range RefusedEnvNames() {
		if !strings.Contains(desc, name) {
			t.Errorf("the env description lacks %s", name)
		}
	}
	for _, want := range []string{"LD_*", "DYLD_*", "GIT_CONFIG_*", "NODE_OPTIONS", "BASH_ENV", "PATH and HOME"} {
		if !strings.Contains(desc, want) {
			t.Errorf("the env description lacks %q", want)
		}
	}
}

// A loader assignment written into the command itself is the shell's own line
// and is not read by this tool: only the env argument is. Today's behaviour,
// pinned so a change to it is a decision.
func TestEnv_AnInlineAssignmentInTheCommandIsNotRead(t *testing.T) {
	for _, command := range []string{"LD_PRELOAD=/x.so true", "env LD_PRELOAD=/x.so true", "export NODE_OPTIONS=--require=x; true"} {
		raw, _ := json.Marshal(map[string]any{"action": "start", "name": "x", "command": command})
		if _, got, err := StartSummary(raw); err != nil || got != command {
			t.Errorf("StartSummary(%q) = %q, %v; want the command through untouched", command, got, err)
		}
	}
}

// Variables that name where a tool reads its configuration from, or a
// compiler's wrapper by another name, run code before the command exactly as
// the ones already refused do.
func TestEnv_ConfigurationAndWrapperNamesAreRefused(t *testing.T) {
	for _, name := range []string{
		"XDG_CONFIG_HOME", "GOENV", "GCONV_PATH", "RUSTC", "RUSTC_WORKSPACE_WRAPPER",
		"CARGO_BUILD_RUSTC_WRAPPER", "CARGO_BUILD_RUSTC_WORKSPACE_WRAPPER", "CARGO_HOME", "xdg_config_home",
	} {
		args := `{"action":"start","name":"x","command":"true","env":{"` + name + `":"v"}}`
		if _, _, err := StartSummary(json.RawMessage(args)); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("StartSummary with %s: error %v, want a refusal naming it", name, err)
		}
	}
	for _, ok := range []string{"XDG_DATA_HOME", "XDG_CACHE_HOME", "CARGO_TARGET_DIR", "RUSTFLAGS_X"} {
		args := `{"action":"start","name":"x","command":"true","env":{"` + ok + `":"v"}}`
		if _, _, err := StartSummary(json.RawMessage(args)); err != nil {
			t.Errorf("StartSummary with %s: %v, want it accepted", ok, err)
		}
	}
}

// A tool that opens an editor or a pager runs whatever these name, so a start
// may not set them, in the general spelling as in git's own.
func TestEnv_EditorAndPagerNamesAreRefused(t *testing.T) {
	for _, name := range []string{"EDITOR", "VISUAL", "PAGER", "LESSOPEN", "editor"} {
		args := `{"action":"start","name":"x","command":"true","env":{"` + name + `":"v"}}`
		_, _, err := StartSummary(json.RawMessage(args))
		if err == nil || !strings.Contains(err.Error(), name) || !strings.Contains(err.Error(), "editor or a pager") {
			t.Errorf("StartSummary with %s: error %v, want a refusal naming it", name, err)
		}
	}
	for _, ok := range []string{"LESS", "EDITOR_THEME", "TERM"} {
		args := `{"action":"start","name":"x","command":"true","env":{"` + ok + `":"v"}}`
		if _, _, err := StartSummary(json.RawMessage(args)); err != nil {
			t.Errorf("StartSummary with %s: %v, want it accepted", ok, err)
		}
	}
}
