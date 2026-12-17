package config

import (
	"os"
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
	if got, changed := mapRenames("p", UpdateUser, data); changed || &got[0] != &data[0] {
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

// A table written under two letter cases is read as it always was, whether or
// not an old spelling is elsewhere in the file: the mapping never changes
// which of the two the decoder lets win.
func TestLoad_ATableInTwoCasesIsReadTheSameWithOrWithoutAnOldSpelling(t *testing.T) {
	const twice = "[behavior]\ncommand_denylist = [\"a\"]\n[Behavior]\ncommand_denylist = [\"b\"]\n"
	plain, err := LoadFrom(writeTemp(t, twice))
	if err != nil {
		t.Fatal(err)
	}
	mixed, err := LoadFrom(writeTemp(t, twice+"[agents]\nresearcher_model = \"x\"\n"))
	if err != nil {
		// Refused as before, which is also the same answer: nothing loaded.
		if !strings.Contains(err.Error(), "agents.researcher_model") {
			t.Fatal(err)
		}
		return
	}
	if got, want := strings.Join(mixed.Behavior.CommandDenylist, ","), strings.Join(plain.Behavior.CommandDenylist, ","); got != want {
		t.Errorf("the deny list is %q beside an old spelling and %q without one", got, want)
	}
}

// A table under two cases beside an old spelling gives one answer every time,
// not one that depends on map order.
func TestLoad_AnOldSpellingBesideATableInTwoCasesIsDeterministic(t *testing.T) {
	text := "[Agents]\nresearcher_model = \"a\"\n[agents]\nwriter_model = \"b\"\n"
	var first string
	for i := range 60 {
		_, err := LoadFrom(writeTemp(t, text))
		got := "loaded"
		if err != nil {
			got = err.Error()
			if j := strings.Index(got, "config "); j >= 0 {
				got = got[j:]
				got = got[strings.Index(got, ": ")+2:]
			}
		}
		if i == 0 {
			first = got
		} else if got != first {
			t.Fatalf("load %d answered %q, load 0 answered %q", i, got, first)
		}
	}
}

// A later decode error never cites a line of text the person did not write.
func TestLoad_ADecodeErrorBesideAnOldSpellingCitesNoWrongLine(t *testing.T) {
	text := "# one\n# two\n# three\n[agents]\nresearcher_model = \"x\"\n# four\n# five\n[behavior]\nclassifier_threshold = \"high\"\n"
	_, err := LoadFrom(writeTemp(t, text))
	if err == nil {
		t.Fatal("a string for a number loaded")
	}
	if strings.Contains(err.Error(), "line 7") {
		t.Errorf("the error cites the rewritten text: %v", err)
	}
	if !strings.Contains(err.Error(), "classifier_threshold") {
		t.Errorf("the error does not name the key: %v", err)
	}
}

// The trust review reads a checkout's file under a relative name; that read
// is not a load and registers no notice, so the real one is the only one.
func TestLayerProjectData_AReviewReadRegistersNoNotice(t *testing.T) {
	data := []byte("[agents]\nwriter_model = \"tiny\"\n")
	if _, _, err := LayerProjectData(Config{}, ".shhh/config.toml", data); err != nil {
		t.Fatal(err)
	}
	if n := noticesFor(".shhh/config.toml"); len(n) != 0 {
		t.Errorf("a review read registered %+v", n)
	}
	path := writeProject(t, string(data))
	if _, _, err := LayerProject(Config{}, path); err != nil {
		t.Fatal(err)
	}
	if n := noticesFor(path); len(n) != 1 {
		t.Errorf("a real load registered %d notices", len(n))
	}
}

// A later load of the same file that differs updates what the notice says.
func TestLoad_TheBothFlagFollowsTheFile(t *testing.T) {
	path := writeTemp(t, "[agents]\nwriter_model = \"a\"\n")
	if _, err := LoadFrom(path); err != nil {
		t.Fatal(err)
	}
	if n := noticesFor(path); len(n) != 1 || n[0].Both {
		t.Fatalf("first = %+v", n)
	}
	writeTempAt(t, path, "[agents]\nwriter_model = \"a\"\n[agents.profiles.writer]\nmodel = \"b\"\n")
	if _, err := LoadFrom(path); err != nil {
		t.Fatal(err)
	}
	if n := noticesFor(path); len(n) != 1 || !n[0].Both {
		t.Errorf("second = %+v", n)
	}
}

func writeTempAt(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}
