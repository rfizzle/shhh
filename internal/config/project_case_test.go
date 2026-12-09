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
