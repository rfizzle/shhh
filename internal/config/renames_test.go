package config

import (
	"slices"
	"strings"
	"testing"
)

// noticesFor is what the load recorded for one file.
func noticesFor(path string) []Respelled {
	var out []Respelled
	for _, r := range RespelledKeys() {
		if r.Path == path {
			out = append(out, r)
		}
	}
	return out
}

// withRename adds an entry to the table for one test, which is how the
// merge's rules are tried against a key the table does not yet hold: every
// entry it holds today is a model name, none of them a safety setting.
func withRename(t *testing.T, r Rename) {
	t.Helper()
	was := renames
	renames = append(slices.Clone(renames), r)
	t.Cleanup(func() { renames = was })
}

// A file setting both spellings reads the new one, and the notice says the
// old line is ignored.
func TestLoad_TheNewSpellingWinsOverTheOldOne(t *testing.T) {
	path := writeTemp(t, "[agents]\nresearcher_model = \"old\"\n\n[agents.profiles.researcher]\nmodel = \"new\"\n")
	cfg, err := LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Agents.Profiles["researcher"].Model; got != "new" {
		t.Errorf("the value = %q, want the new spelling's", got)
	}
	n := noticesFor(path)
	if len(n) != 1 || !n[0].Both || !strings.Contains(n[0].Notice(), "the new one is used") {
		t.Fatalf("notices = %+v", n)
	}
}

// The decoder matches keys without regard to case, so the mapping does too.
func TestLoad_ARenamedKeyIsFoundInAnyCase(t *testing.T) {
	path := writeTemp(t, "[Agents]\nReviewer_Model = \"tiny\"\n")
	cfg, err := LoadFrom(path)
	if err != nil || cfg.Agents.Profiles["reviewer"].Model != "tiny" {
		t.Fatalf("err=%v profiles=%+v", err, cfg.Agents.Profiles)
	}
}

// A file with no old spelling is read as the bytes it is, and a typo beside a
// renamed key is still refused.
func TestLoad_ANewFileIsUntouchedAndATypoIsStillRefused(t *testing.T) {
	data := []byte("[provider]\nmodel = \"x\" # kept\n")
	if got := mapRenames("p", UpdateUser, data); &got[0] != &data[0] {
		t.Error("a file holding no old spelling was rewritten")
	}
	path := writeTemp(t, "[agents]\nwriter_model = \"tiny\"\nwritr_model = \"x\"\n")
	if _, err := LoadFrom(path); err == nil || !strings.Contains(err.Error(), "writr_model") {
		t.Fatalf("err = %v", err)
	}
}

// A checkout may add a refusal and never remove one, through an old spelling
// as through the new one: the mapping runs before the merge, so the union of
// the deny list reads the new key and the person's own entries stay.
func TestLayerProject_AnOldSpellingCannotRemoveARefusal(t *testing.T) {
	withRename(t, Rename{From: "behavior.old_denylist", To: "behavior.command_denylist", Moved: "v9"})
	user := Config{}
	user.Behavior.CommandDenylist = []string{"git push"}

	for name, c := range map[string]struct{ file, want string }{
		"adds":  {"[behavior]\nold_denylist = [\"terraform apply\"]\n", "git push,terraform apply"},
		"empty": {"[behavior]\nold_denylist = []\n", "git push"},
	} {
		cfg, proj, err := LayerProject(user, writeProject(t, c.file))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := strings.Join(cfg.Behavior.CommandDenylist, ","); got != c.want {
			t.Errorf("%s: the deny list = %q, want %q", name, got, c.want)
		}
		if !proj.Sets("behavior.command_denylist") || proj.Sets("behavior.old_denylist") {
			t.Errorf("%s: the checkout's keys read %v", name, proj.Keys)
		}
	}
}

// A key a checkout may not decide is refused under its old spelling too: the
// rule reads the name the table has now.
func TestLayerProject_AnOldSpellingOfARefusedKeyIsStillRefused(t *testing.T) {
	withRename(t, Rename{From: "behavior.old_threshold", To: "behavior.classifier_threshold", Moved: "v9"})
	user := Config{}
	user.Behavior.ClassifierThreshold = 90
	cfg, proj, err := LayerProject(user, writeProject(t, "[behavior]\nold_threshold = 10\n"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Behavior.ClassifierThreshold != 90 {
		t.Errorf("the checkout lowered the bar through the old name: %v", cfg.Behavior.ClassifierThreshold)
	}
	if len(proj.Skipped) != 1 || proj.Skipped[0].Key != "behavior.classifier_threshold" {
		t.Errorf("skipped = %+v", proj.Skipped)
	}
}
