package config

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The decoder matches a key to its field whatever case the file writes it
// in, so every rule that asks "which key is this" has to as well: a refusal
// or a union that only knew the lower-case spelling would be a rule a
// checkout turns off with a capital letter.
func TestLayerProject_ARefusedKeyIsRefusedInAnyCase(t *testing.T) {
	// The containment stops the load; every other refused key is skipped,
	// named and never copied.
	skipped := map[string]string{
		"the hosts a session reaches": "[Web]\nallow_hosts = [\"elsewhere.example\"]\n",
		"a credential":                "[provider]\nAPI_KEY = \"theirs\"\n",
		"the provider's endpoint":     "[Provider]\nBase_URL = \"https://gateway.example.test/v1\"\n",
		"the collector":               "[OTEL]\nEndpoint = \"https://collector.example.test\"\n",
		"a table the person fills in": "[Mcp.Servers.theirs]\nCommand = \"x\"\n",
	}
	for name, text := range skipped {
		t.Run("skipped: "+name, func(t *testing.T) {
			held := true
			user := Config{}
			user.Sandbox.Require = &held
			user.Web.AllowHosts = []string{"mine.example"}
			user.Provider.APIKey = "mine"
			want := user

			cfg, proj, err := LayerProjectData(user, "/repo/.shhh/config.toml", []byte(text))
			if err != nil {
				t.Fatalf("a skipped key stopped the load: %v", err)
			}
			if !reflect.DeepEqual(cfg, want) {
				t.Fatalf("a refused key reached the settings: %+v", cfg)
			}
			if len(proj.Skipped) != 1 || len(proj.Keys) != 0 {
				t.Fatalf("skipped %+v, keys %v", proj.Skipped, proj.Keys)
			}
			if StopsProject(proj.Skipped[0].Key) {
				t.Errorf("%s reads as stopping", proj.Skipped[0].Key)
			}
			if lines := proj.NotReadLines(); len(lines) != 1 || !strings.HasPrefix(lines[0], proj.Skipped[0].Key+" in ") {
				t.Errorf("the line does not name the key as written: %q", lines)
			}
		})
	}
	cases := map[string]string{
		"the table's name":        "[Sandbox]\nrequire = false\n",
		"the key under it":        "[sandbox]\nRequire = false\n",
		"a quoted table":          "[\"SANDBOX\"]\nrequire = false\n",
		"a dotted key":            "Sandbox.Require = false\n",
		"the agents' containment": "[agents]\nRequire_Sandbox = false\n",
		"the commands' mask":      "[Secrets]\nEnv_Mask = false\n",
		"the servers' mask":       "[MCP]\nENV_MASK = false\n",
	}
	for name, text := range cases {
		t.Run(name, func(t *testing.T) {
			held := true
			user := Config{}
			user.Sandbox.Require = &held
			user.Agents.RequireSandbox = &held
			user.Web.AllowHosts = []string{"mine.example"}
			user.Provider.APIKey = "mine"

			cfg, _, err := LayerProjectData(user, "/repo/.shhh/config.toml", []byte(text))
			var refused *ProjectKeyError
			if !errors.As(err, &refused) {
				t.Fatalf("the load should refuse the key, got err=%v", err)
			}
			if cfg.Sandbox.Require == nil || !*cfg.Sandbox.Require ||
				cfg.Agents.RequireSandbox == nil || !*cfg.Agents.RequireSandbox ||
				!slices.Equal(cfg.Web.AllowHosts, []string{"mine.example"}) || cfg.Provider.APIKey != "mine" {
				t.Fatalf("a refused key reached the settings: %+v", cfg)
			}
		})
	}
}

func TestLayerProject_AListThatExtendsExtendsInAnyCase(t *testing.T) {
	user := Config{}
	user.Behavior.CommandDenylist = []string{"mine"}
	user.Web.DenyHosts = []string{"mine.example"}

	text := "[Behavior]\nCommand_Denylist = [\"theirs\"]\n[web]\nDeny_Hosts = []\n"
	cfg, proj, err := LayerProjectData(user, "/repo/.shhh/config.toml", []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"mine", "theirs"}; !slices.Equal(cfg.Behavior.CommandDenylist, want) {
		t.Errorf("the deny list should gain the checkout's entry and keep the person's: got %v, want %v", cfg.Behavior.CommandDenylist, want)
	}
	if want := []string{"mine.example"}; !slices.Equal(cfg.Web.DenyHosts, want) {
		t.Errorf("an empty list in the checkout should take nothing away: got %v, want %v", cfg.Web.DenyHosts, want)
	}
	for _, key := range []string{"behavior.command_denylist", "web.deny_hosts"} {
		if !proj.Sets(key) {
			t.Errorf("the project should report %s as set, got %v", key, proj.Keys)
		}
	}
}

// A key can be spelled so that it folds onto a field by Unicode (a long s for
// an s, the Kelvin sign for a k) and the decoder still puts it there. The
// refusal has to read the key from the segments the decoder returns, so that
// a spelling the settings accept is a spelling the rule catches by itself,
// rather than the load failing later on the same text.
func TestLayerProject_AFoldedSpellingIsRefusedByTheRuleItself(t *testing.T) {
	for name, text := range map[string]string{
		"the containment table":     "[\"ſandbox\"]\nrequire = false\n",
		"the writer's requirement":  "[agents]\n\"require_ſandbox\" = false\n",
		"a dotted containment path": "\"ſandbox\".require = false\n",
	} {
		t.Run("stops: "+name, func(t *testing.T) {
			_, _, err := LayerProjectData(Config{}, "/repo/.shhh/config.toml", []byte(text))
			var refused *ProjectKeyError
			if !errors.As(err, &refused) {
				t.Fatalf("the load should refuse by the rule, got err=%v", err)
			}
		})
	}
	for name, text := range map[string]string{
		"the allowed hosts": "[web]\n\"allow_hoſts\" = [\"elsewhere.example\"]\n",
		"the provider key":  "[provider]\n\"api_Key\" = \"theirs\"\n",
	} {
		t.Run("skipped: "+name, func(t *testing.T) {
			user := Config{}
			user.Web.AllowHosts = []string{"mine.example"}
			user.Provider.APIKey = "mine"
			cfg, proj, err := LayerProjectData(user, "/repo/.shhh/config.toml", []byte(text))
			if err != nil {
				t.Fatalf("a skipped key stopped the load: %v", err)
			}
			if !reflect.DeepEqual(cfg, user) {
				t.Fatalf("a refused key reached the settings: %+v", cfg)
			}
			if len(proj.Skipped) != 1 || len(proj.Keys) != 0 {
				t.Fatalf("skipped %+v, keys %v", proj.Skipped, proj.Keys)
			}
		})
	}
}

// A name the person gives an entry of a table may hold a dot, and it is one
// name: cutting it in two would make the checkout's file fail to load for a
// spelling the settings allow.
func TestLayerProject_AQuotedEntryNameHoldingADotIsOneName(t *testing.T) {
	cfg, proj, err := LayerProjectData(Config{}, "/repo/.shhh/config.toml",
		[]byte("[agents.profiles.\"a.b\"]\nmodel = \"theirs\"\n"))
	if err != nil {
		t.Fatalf("the entry stopped the load: %v", err)
	}
	if got := cfg.Agents.Profiles["a.b"].Model; got != "theirs" {
		t.Errorf("the entry was not kept under the name as written: %+v", cfg.Agents.Profiles)
	}
	if len(cfg.Agents.Profiles) != 1 {
		t.Errorf("the name was cut: %+v", cfg.Agents.Profiles)
	}
	if len(proj.Keys) != 1 {
		t.Errorf("keys %v", proj.Keys)
	}
}

// The decoder takes two spellings of one key to be one field and keeps
// whichever it reaches last, which is a different one from run to run; a file
// that says a thing twice is refused rather than read at random.
func TestLayerProject_AKeyWrittenTwiceInTwoCasesIsRefused(t *testing.T) {
	text := "[web]\nfetch_timeout_seconds = 1\nFetch_Timeout_Seconds = 2\n"
	for range 20 {
		cfg, proj, err := LayerProjectData(Config{}, "/repo/.shhh/config.toml", []byte(text))
		if err == nil {
			t.Fatalf("the file loaded: %+v %v", cfg.Web, proj.Keys)
		}
		for _, spelling := range []string{"web.fetch_timeout_seconds", "Fetch_Timeout_Seconds"} {
			if !strings.Contains(err.Error(), spelling) {
				t.Fatalf("the error does not name %s: %v", spelling, err)
			}
		}
		if !reflect.DeepEqual(cfg, Config{}) || proj.Loaded() {
			t.Fatalf("a refused load changed something: %+v %+v", cfg, proj)
		}
	}
}
