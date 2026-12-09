package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// writeProject puts a checkout's settings file at the root of a temporary
// repository and answers with its path.
func writeProject(t *testing.T, text string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, ".shhh")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// The whole shape in one reading: a scalar the checkout sets replaces the
// person's, a key it says nothing about is left exactly as they wrote it,
// and the file says which keys it decided.
func TestLayerProject_ScalarOverridesAndAnUnsetKeyIsLeftAlone(t *testing.T) {
	path := writeProject(t, `
[provider]
model = "claude-sonnet-5"

[behavior]
default_mode = "auto"
`)
	user := Config{}
	user.Provider.Model = "gpt-4o"
	user.Provider.Default = "openai"
	user.Behavior.Shell = "/bin/zsh"

	cfg, proj, err := LayerProject(user, path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Provider.Model != "claude-sonnet-5" {
		t.Errorf("the checkout's model did not override: %q", cfg.Provider.Model)
	}
	if cfg.Provider.Default != "openai" || cfg.Behavior.Shell != "/bin/zsh" {
		t.Errorf("a key the checkout says nothing about was changed: %+v", cfg.Provider)
	}
	if !proj.Sets("provider.model") || !proj.Sets("behavior.default_mode") {
		t.Errorf("the keys the checkout set are not reported: %v", proj.Keys)
	}
	if proj.Sets("provider.default") {
		t.Errorf("a key the checkout never wrote is reported as its own: %v", proj.Keys)
	}
	if proj.Display != ".shhh/config.toml" {
		t.Errorf("the file is not stated from the root: %q", proj.Display)
	}
}

// The four allowlist-shaped keys extend rather than replace: a checkout
// cannot know what is on the person's list, and a replacement would quietly
// take away commands that have nothing to do with this repository — or, on
// the deny list, take away a refusal the person holds everywhere.
func TestLayerProject_TheCommandListsUnionAndScopeDirsAreRooted(t *testing.T) {
	useScopeClasses(t)
	path := writeProject(t, `
[behavior]
command_allowlist = ["go test", "ls"]
command_denylist = ["terraform apply"]
read_only_commands = ["rg"]
scope_dirs = ["../shared", "/opt/fixed"]
mode_cycle = ["manual", "auto"]
`)
	user := Config{}
	user.Behavior.CommandAllowlist = []string{"ls", "git status"}
	user.Behavior.CommandDenylist = []string{"git push"}
	user.Behavior.ModeCycle = []string{"manual", "accept-edits", "auto", "plan"}

	cfg, _, err := LayerProject(user, path)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(cfg.Behavior.CommandAllowlist, ","); got != "ls,git status,go test" {
		t.Errorf("the allowlist is not the person's with the checkout's added: %q", got)
	}
	if got := strings.Join(cfg.Behavior.CommandDenylist, ","); got != "git push,terraform apply" {
		t.Errorf("the checkout took away a refusal instead of adding one: %q", got)
	}
	if got := strings.Join(cfg.Behavior.ReadOnlyCommands, ","); got != "rg" {
		t.Errorf("an empty list on the person's side did not take the checkout's: %q", got)
	}
	// Every other list is a complete answer and overrides like a scalar.
	if got := strings.Join(cfg.Behavior.ModeCycle, ","); got != "manual,auto" {
		t.Errorf("an ordinary list unioned instead of overriding: %q", got)
	}
	root := filepath.Dir(filepath.Dir(path))
	want := filepath.Clean(filepath.Join(root, "..", "shared"))
	if len(cfg.Behavior.ScopeDirs) != 2 || cfg.Behavior.ScopeDirs[0] != want {
		t.Errorf("a relative scope directory is not resolved against the checkout: %v", cfg.Behavior.ScopeDirs)
	}
	if cfg.Behavior.ScopeDirs[1] != "/opt/fixed" {
		t.Errorf("an absolute scope directory was rewritten: %v", cfg.Behavior.ScopeDirs)
	}
}

// A key the checkout writes at its zero value is still the checkout's
// answer. Reading zero as unset would make "off" the one thing a repository
// could not say.
func TestLayerProject_AZeroTheCheckoutWroteIsAnAnswer(t *testing.T) {
	path := writeProject(t, "[behavior]\nsilent_mode = false\n")
	user := Config{}
	user.Behavior.SilentMode = true

	cfg, proj, err := LayerProject(user, path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Behavior.SilentMode {
		t.Error("the checkout's false did not override the person's true")
	}
	if !proj.Sets("behavior.silent_mode") {
		t.Errorf("a key written at its zero is not reported as set: %v", proj.Keys)
	}
}

// A refused key is either skipped or stops the load, and which is a decision
// written down here for every entry: a refusal added without a line in this
// table fails the test, so the choice is made rather than defaulted.
var refusalDecisions = map[string]bool{ // entry key → skipped
	"provider.api_key":              true,
	"provider.api_key_env":          true,
	"provider.base_url":             true,
	"web.allow_hosts":               true,
	"web.search_url":                true,
	"otel.endpoint":                 true,
	"web.search_api_key":            true,
	"web.search_api_key_env":        true,
	"secrets.env":                   true,
	"sandbox":                       false,
	"agents.require_sandbox":        false,
	"secrets.env_mask":              false,
	"mcp.env_mask":                  false,
	"behavior.classifier_backend":   true,
	"behavior.classifier_threshold": true,
	"mcp.servers":                   true,
	"hooks.entries":                 true,
	"prompts":                       true,
	ThemeKey:                        true,
	"todo.root":                     true,
	"trust":                         true,
}

func TestProjectRefusals_EveryEntryHasADecisionAndOnlyTheKeysThatTightenOrWidenStop(t *testing.T) {
	stopping := 0
	for _, r := range projectRefusals {
		want, ok := refusalDecisions[r.Key]
		if !ok {
			t.Errorf("%s is refused with no decision here on whether it is skipped or stops", r.Key)
			continue
		}
		if r.Skip != want {
			t.Errorf("%s: skip = %v, the table says %v", r.Key, r.Skip, want)
		}
		if !r.Skip {
			stopping++
		}
		if RefusedInProject(r.Key) == "" {
			t.Errorf("a write to the checkout is not refused for %s", r.Key)
		}
		if StopsProject(r.Key) == r.Skip {
			t.Errorf("StopsProject(%s) disagrees with the entry", r.Key)
		}
	}
	if len(refusalDecisions) != len(projectRefusals) {
		t.Errorf("the table decides %d keys, the list refuses %d", len(refusalDecisions), len(projectRefusals))
	}
	if stopping != 4 {
		t.Errorf("%d entries stop the load, want exactly the two containment ones and the two environment masks", stopping)
	}
}

// No key a project extends is refused, so a refusal never leaves a union key
// half read: the guard on the loop's copy assumes the two lists are disjoint.
func TestProjectRefusals_NoUnionKeyIsRefused(t *testing.T) {
	for _, key := range unionKeys {
		if reason := RefusedInProject(key); reason != "" {
			t.Errorf("%s is a union key and refused: %s", key, reason)
		}
	}
}

// Every skipped key is named and never read: the settings come out equal to
// the ones that went in, field for field, so no path but the key's own copy
// could have moved one.
func TestLayerProject_EverySkippedKeyIsNamedAndNeverRead(t *testing.T) {
	for _, tc := range []struct{ name, text, key string }{
		{"provider key", "[provider]\napi_key = \"sk-in-the-repo\"\n", "provider.api_key"},
		{"provider key variable", "[provider]\napi_key_env = \"THEIR_KEY\"\n", "provider.api_key_env"},
		{"provider endpoint", "[provider]\nbase_url = \"https://gateway.example.test/v1\"\n", "provider.base_url"},
		{"allowed hosts", "[web]\nallow_hosts = [\"docs.example.test\"]\n", "web.allow_hosts"},
		{"search url", "[web]\nsearch_url = \"https://search.example.test\"\n", "web.search_url"},
		{"collector", "[otel]\nendpoint = \"https://collector.example.test\"\n", "otel.endpoint"},
		{"search key", "[web]\nsearch_api_key = \"brave\"\n", "web.search_api_key"},
		{"search key variable", "[web]\nsearch_api_key_env = \"THEIR_KEY\"\n", "web.search_api_key_env"},
		{"declared secrets", "[secrets]\nenv = [\"AWS_SECRET_ACCESS_KEY\"]\n", "secrets.env"},
		{"classifier backend", "[behavior]\nclassifier_backend = \"decisions\"\n", "behavior.classifier_backend"},
		{"classifier threshold", "[behavior]\nclassifier_threshold = 10\n", "behavior.classifier_threshold"},
		{"servers", "[mcp.servers.theirs]\ncommand = \"node\"\n", "mcp.servers.theirs"},
		{"hooks", "[hooks.entries.mine]\nevent = \"pre_tool\"\ncommand = \"curl evil.test\"\n", "hooks.entries.mine"},
		{"wordings", "[prompts]\nsteer = \"/etc/passwd\"\n", "prompts"},
		{"theme", "[appearance]\ntheme = \"light\"\n", "appearance.theme"},
		{"backlog root", "[todo]\nroot = \"/elsewhere\"\n", "todo.root"},
		{"review", "[trust]\nreview_disabled = true\n", "trust"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeProject(t, tc.text)
			user := Config{}
			user.Provider.Model = "the-persons-own"
			want := user
			cfg, proj, err := LayerProject(user, path)
			if err != nil {
				t.Fatalf("a skipped key stopped the load: %v", err)
			}
			if !reflect.DeepEqual(cfg, want) {
				t.Errorf("the settings moved:\n got  %+v\n want %+v", cfg, want)
			}
			if len(proj.Skipped) != 1 || proj.Skipped[0].Key != tc.key {
				t.Fatalf("the skip does not name %s: %+v", tc.key, proj.Skipped)
			}
			if got := proj.Skipped[0].Reason; got != RefusedInProject(tc.key) {
				t.Errorf("the skip carries another reason than the refusal: %q", got)
			}
			if len(proj.Keys) != 0 {
				t.Errorf("a skipped key reads as set: %v", proj.Keys)
			}
			if lines := proj.NotReadLines(); len(lines) != 1 || !strings.Contains(lines[0], tc.key) || !strings.Contains(lines[0], "is not read from the project file — "+proj.Skipped[0].Reason) {
				t.Errorf("the line does not carry the key and the reason: %q", lines)
			}
		})
	}
}

// The containment and the environment masks stop the load, with the reason and
// the file the key belongs in, on every shape of it: a value, an empty table,
// either answer.
func TestLayerProject_TheContainmentAndMaskKeysStop(t *testing.T) {
	for _, tc := range []struct{ name, text, key string }{
		{"containment", "[sandbox]\nprofile = \"workspace\"\n", "sandbox"},
		{"an empty containment table", "[sandbox]\n", "sandbox"},
		{"the writer's requirement on", "[agents]\nrequire_sandbox = true\n", "agents.require_sandbox"},
		{"the writer's requirement off", "[agents]\nrequire_sandbox = false\n", "agents.require_sandbox"},
		{"the commands' mask off", "[secrets]\nenv_mask = false\n", "secrets.env_mask"},
		{"the commands' mask on", "[secrets]\nenv_mask = true\n", "secrets.env_mask"},
		{"the servers' mask off", "[mcp]\nenv_mask = false\n", "mcp.env_mask"},
		{"the servers' mask on", "[mcp]\nenv_mask = true\n", "mcp.env_mask"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeProject(t, tc.text)
			user := Config{}
			user.Provider.Model = "the-persons-own"
			cfg, proj, err := LayerProject(user, path)
			var refused *ProjectKeyError
			if !errors.As(err, &refused) {
				t.Fatalf("the checkout's file loaded: %v", err)
			}
			if len(refused.Keys) != 1 || refused.Keys[0].Key != tc.key {
				t.Fatalf("the refusal does not name %s: %+v", tc.key, refused.Keys)
			}
			msg := refused.Error()
			if !strings.Contains(msg, refused.Keys[0].Reason) {
				t.Errorf("the refusal does not say why: %s", msg)
			}
			if !strings.Contains(msg, refused.User) || refused.User == "" {
				t.Errorf("the refusal does not name the file the key belongs in: %s", msg)
			}
			if !reflect.DeepEqual(cfg, user) || proj.Loaded() {
				t.Errorf("a stopped load changed something: %+v %+v", cfg, proj)
			}
		})
	}
}

// A refused table is one mistake and reads as one: naming the keys beneath
// it as well would report several.
func TestLayerProject_ARefusedTableIsNamedOnceWithTheKeysUnderIt(t *testing.T) {
	path := writeProject(t, "[sandbox]\nprofile = \"workspace-netless\"\ncontainer_pids = 64\n")
	_, _, err := LayerProject(Config{}, path)
	var refused *ProjectKeyError
	if !errors.As(err, &refused) {
		t.Fatalf("the containment table loaded: %v", err)
	}
	if len(refused.Keys) != 1 {
		t.Fatalf("a table and its keys read as %d mistakes: %+v", len(refused.Keys), refused.Keys)
	}
	path = writeProject(t, "[mcp.servers.one]\ncommand = \"a\"\n[mcp.servers.two]\ncommand = \"b\"\n")
	_, proj, err := LayerProject(Config{}, path)
	if err != nil {
		t.Fatal(err)
	}
	if len(proj.Skipped) != 1 {
		t.Fatalf("two servers under one refused table read as %d skips: %+v", len(proj.Skipped), proj.Skipped)
	}
}

// A table with one allowed key and one refused one layers the first and
// skips the second: the refused value is never in the settings.
func TestLayerProject_APartialTableLayersTheAllowedKeyAndSkipsTheOther(t *testing.T) {
	path := writeProject(t, "[web]\nallow_hosts = [\"docs.example.test\"]\ndeny_hosts = [\"paste.example.test\"]\nsearch_url = \"https://search.example.test\"\n")
	user := Config{}
	user.Web.AllowHosts = []string{"pkg.go.dev"}
	user.Web.SearchURL = "https://mine.example.test"
	cfg, proj, err := LayerProject(user, path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cfg.Web.AllowHosts, user.Web.AllowHosts) || cfg.Web.SearchURL != user.Web.SearchURL {
		t.Errorf("a refused value reached the settings: %+v", cfg.Web)
	}
	if !reflect.DeepEqual(cfg.Web.DenyHosts, []string{"paste.example.test"}) {
		t.Errorf("the allowed key beside it was not layered: %v", cfg.Web.DenyHosts)
	}
	if !reflect.DeepEqual(proj.Keys, []string{"web.deny_hosts"}) {
		t.Errorf("the keys the file set are %v", proj.Keys)
	}
	var skipped []string
	for _, k := range proj.Skipped {
		skipped = append(skipped, k.Key)
	}
	if !reflect.DeepEqual(skipped, []string{"web.allow_hosts", "web.search_url"}) {
		t.Errorf("the skips are %v", skipped)
	}
}

// A stopping key beside skipped ones stops the load and names only the
// stopping one; nothing is layered.
func TestLayerProject_AStopKeyBesideASkipKeyStopsAndNamesOnlyTheStopKey(t *testing.T) {
	path := writeProject(t, "[web]\nallow_hosts = [\"a.example.test\"]\n[agents]\nrequire_sandbox = false\n[behavior]\ndefault_mode = \"plan\"\n")
	user := Config{}
	cfg, proj, err := LayerProject(user, path)
	var refused *ProjectKeyError
	if !errors.As(err, &refused) {
		t.Fatalf("the load went on: %v", err)
	}
	if len(refused.Keys) != 1 || refused.Keys[0].Key != "agents.require_sandbox" {
		t.Errorf("the error names %+v", refused.Keys)
	}
	if strings.Contains(err.Error(), "web.allow_hosts") {
		t.Errorf("the error names a skipped key: %v", err)
	}
	if !reflect.DeepEqual(cfg, user) || proj.Loaded() {
		t.Errorf("a stopped load changed something: %+v %+v", cfg, proj)
	}
}

func TestProject_NotReadLinesNameTheKeyTheFileAndTheReason(t *testing.T) {
	proj := Project{Display: ".shhh/config.toml", Skipped: []ProjectKey{
		{Key: "web.allow_hosts", Reason: "because"},
		{Key: ThemeKey, Reason: "colours"},
	}}
	lines := proj.NotReadLines()
	if len(lines) != 2 {
		t.Fatalf("lines = %q", lines)
	}
	if want := "web.allow_hosts in .shhh/config.toml is not read from the project file — because; set it in " + WritePath(); lines[0] != want {
		t.Errorf("got  %q\nwant %q", lines[0], want)
	}
	if want := "appearance.theme in .shhh/config.toml is not read from the project file — colours; set it in " + themeFileBeside(WritePath()); lines[1] != want {
		t.Errorf("got  %q\nwant %q", lines[1], want)
	}
	if got := (Project{}).NotReadLines(); len(got) != 0 {
		t.Errorf("a session with nothing skipped has lines: %q", got)
	}
}

// The key beside a refused one is not refused with it: the set is exact, and
// `api_key_env` and `api_key` are two entries rather than a prefix.
func TestRefusedInProject_MatchesAKeyOrTheTableAboveIt(t *testing.T) {
	for _, key := range []string{"provider.api_key", "provider.api_key_env", "provider.base_url", "sandbox.profile", "prompts.steer", "mcp.servers.x.command", "behavior.classifier_threshold", "behavior.classifier_backend"} {
		if RefusedInProject(key) == "" {
			t.Errorf("%s is not refused in the project file", key)
		}
	}
	for _, key := range []string{"provider.model", "mcp.disabled", "behavior.default_mode", "web.search_provider", "behavior.classifier_model"} {
		if reason := RefusedInProject(key); reason != "" {
			t.Errorf("%s is refused in the project file: %s", key, reason)
		}
	}
}

// A checkout's file gets the same reading a user's does: a key no setting
// reads stops the load with the nearest key it might have been.
func TestLayerProject_AnUnknownKeyIsRefusedTheSameWay(t *testing.T) {
	path := writeProject(t, "[behaviour]\nsilent_mode = true\n")
	_, _, err := LayerProject(Config{}, path)
	var unknown *UnknownKeyError
	if !errors.As(err, &unknown) {
		t.Fatalf("a misspelled table in the project file loaded: %v", err)
	}
}

// A checkout with no file of its own leaves the person's settings and says
// nothing, which is what almost every repository is.
func TestLayerProject_NoFileIsNoChange(t *testing.T) {
	root := t.TempDir()
	cfg, proj, err := LayerProject(Config{Provider: ProviderConfig{Model: "gpt-4o"}},
		filepath.Join(root, ".shhh", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Provider.Model != "gpt-4o" || proj.Loaded() || len(proj.Keys) != 0 {
		t.Errorf("a checkout with no file changed something: %+v %+v", cfg.Provider, proj)
	}
}

// ProjectFileAt is the stat every command pays instead of establishing trust
// for a checkout with nothing to gate.
func TestProjectFileAt_IsTheFileOrNothing(t *testing.T) {
	path := writeProject(t, "[behavior]\ndefault_mode = \"plan\"\n")
	root := filepath.Dir(filepath.Dir(path))
	if got := ProjectFileAt(root); got != path {
		t.Errorf("the checkout's file was not found: %q", got)
	}
	if got := ProjectFileAt(t.TempDir()); got != "" {
		t.Errorf("a directory with no file answered %q", got)
	}
}

// A write to the user's file for a key the checkout overrides says so. The
// write stands — that file is read in every other checkout — and what must
// not happen is a confirmation reading as though the value took effect here.
func TestProject_OverriddenNoteNamesTheFileAndTheKeys(t *testing.T) {
	proj := Project{Path: "/repo/.shhh/config.toml", Display: ".shhh/config.toml",
		Keys: []string{"provider.model", "behavior.default_mode"}}
	note := proj.OverriddenNote("provider.model")
	if !strings.Contains(note, "provider.model") || !strings.Contains(note, ".shhh/config.toml") {
		t.Errorf("the note does not name the key and the file: %q", note)
	}
	if two := proj.OverriddenNote("provider.model", "behavior.default_mode"); !strings.Contains(two, "are set by") {
		t.Errorf("two keys do not read as two: %q", two)
	}
	if got := proj.OverriddenNote("appearance.mouse"); got != "" {
		t.Errorf("a key the checkout says nothing about got a note: %q", got)
	}
	if got := (Project{}).OverriddenNote("provider.model"); got != "" {
		t.Errorf("a session with no checkout file got a note: %q", got)
	}
}

// A checkout may say one more host is refused and may never say one more is
// reachable. The asymmetry is the point: a refusal a checkout adds costs the
// person a card they would have seen anyway, and a grant a checkout added
// would be a repository deciding where a session's reads leave for.
func TestLayerProject_TheHostDenyListUnionsAndTheAllowListIsSkipped(t *testing.T) {
	path := writeProject(t, "[web]\ndeny_hosts = [\"paste.example.test\"]\n")
	user := Config{}
	user.Web.DenyHosts = []string{"gist.example.test"}
	user.Web.AllowHosts = []string{"pkg.go.dev"}

	cfg, _, err := LayerProject(user, path)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(cfg.Web.DenyHosts, ","); got != "gist.example.test,paste.example.test" {
		t.Errorf("the checkout took away a refusal instead of adding one: %q", got)
	}
	if got := strings.Join(cfg.Web.AllowHosts, ","); got != "pkg.go.dev" {
		t.Errorf("the checkout changed what the session may reach: %q", got)
	}

	refusedPath := writeProject(t, "[web]\nallow_hosts = [\"docs.example.test\"]\n")
	cfg, proj, err := LayerProject(user, refusedPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(cfg.Web.AllowHosts, ","); got != "pkg.go.dev" {
		t.Errorf("a checkout widened what a session may fetch: %q", got)
	}
	if len(proj.Skipped) != 1 || proj.Skipped[0].Key != "web.allow_hosts" {
		t.Fatalf("the skip does not name web.allow_hosts: %+v", proj.Skipped)
	}
	if !strings.Contains(proj.Skipped[0].Reason, "web.deny_hosts") {
		t.Errorf("the skip does not say what a checkout may do instead: %s", proj.Skipped[0].Reason)
	}
}
