package cli

import (
	"strconv"
	"strings"
	"testing"

	"github.com/rfizzle/agentcore/reading"
	"github.com/rfizzle/llm/cache"

	tea "charm.land/bubbletea/v2"
	"github.com/rfizzle/agentcore/agent"
	"github.com/rfizzle/agentcore/retry"
	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/trust"
	"github.com/rfizzle/shhh/internal/ui/components"
)

// The host half of the config screen: what a setting means, what its
// default is, and when any of it reaches the file. The screen's own rules are
// tested where the screen is.

func rowFor(rows []components.ConfigRow, key string) components.ConfigRow {
	for _, row := range rows {
		if row.Key == key {
			return row
		}
	}
	return components.ConfigRow{}
}

// Every row states where its value came from, and there are only three
// answers — the built-in default stands, the file set it, or this session
// staged something the file has not got.
func TestConfigRows_SourceStatesWhereTheValueCameFrom(t *testing.T) {
	var base config.Config
	base.Provider.Default = "openai"

	rows := configRows(base, base, config.Project{})
	if got := rowFor(rows, "provider.default").Source; got != "global" {
		t.Fatalf("a value the file set reads as user, got %q", got)
	}
	if got := rowFor(rows, "behavior.shell").Source; got != "default" {
		t.Fatalf("a value nothing set reads as default, got %q", got)
	}

	staged := base
	staged.Behavior.Shell = "/bin/zsh"
	rows = configRows(staged, base, config.Project{})
	if got := rowFor(rows, "behavior.shell").Source; got != "unwritten" {
		t.Fatalf("a staged edit says it is not in the file yet, got %q", got)
	}
}

// A setting nothing has set shows what will happen anyway rather than an
// empty column: the default is the answer to "why is this on".
func TestConfigRows_UnsetRowsShowTheirDefault(t *testing.T) {
	var cfg config.Config
	rows := configRows(cfg, cfg, config.Project{})
	for _, row := range rows {
		if row.Value == "" {
			t.Fatalf("%s renders nothing when it is unset", row.Key)
		}
	}
	if want := strconv.Itoa(agent.DefaultMaxToolRounds); rowFor(rows, "behavior.max_tool_rounds").Value != want {
		t.Fatalf("the round limit states the built-in default %q, got %q", want, rowFor(rows, "behavior.max_tool_rounds").Value)
	}
	if got := rowFor(rows, "behavior.default_mode").Value; got != "⏸ manual" {
		t.Fatalf("the unset mode is manual and says so with its glyph, got %q", got)
	}
}

// The mode glyph carries the distinction the colour also carries: `⏵⏵` for
// the two modes that let work through, `⏸` for the three that do not — and
// the word beside it is the one the frame's own segment draws, because a mode
// written one way here and another there is two names for one setting.
func TestConfigRows_ModeGlyphMatchesTheCockpit(t *testing.T) {
	for _, tc := range []struct {
		mode, glyph, word string
		tone              components.FieldTone
	}{
		{"auto", "⏵⏵", "auto", components.ToneSafe},
		{"accept-edits", "⏵⏵", "accept edits", components.ToneSafe},
		{"manual", "⏸", "manual", components.ToneOpen},
		{"read-only", "⏸", "read-only", components.ToneOpen},
		{"plan", "⏸", "plan", components.ToneOpen},
	} {
		var cfg config.Config
		cfg.Behavior.DefaultMode = tc.mode
		row := rowFor(configRows(cfg, cfg, config.Project{}), "behavior.default_mode")
		if row.Value != tc.glyph+" "+tc.word {
			t.Errorf("%s renders as %q, want %q", tc.mode, row.Value, tc.glyph+" "+tc.word)
		}
		if row.ValueTone != tc.tone {
			t.Errorf("%s is toned %v, want %v", tc.mode, row.ValueTone, tc.tone)
		}
		if row.Detail == "" {
			t.Errorf("%s says what it does", tc.mode)
		}
	}
}

// A mode the file holds that is not a mode says so rather than rendering as
// though it worked (invariant 4).
func TestConfigRows_AnUnreadableModeSaysSo(t *testing.T) {
	var cfg config.Config
	cfg.Behavior.DefaultMode = "yolo"
	row := rowFor(configRows(cfg, cfg, config.Project{}), "behavior.default_mode")
	if row.ValueTone != components.ToneRisk || !strings.Contains(row.Detail, "not a mode") {
		t.Fatalf("an unreadable mode states the problem: %+v", row)
	}
}

// The key is masked on the row and marked so the screen opens the masked
// entry rather than a field showing it.
func TestConfigRows_TheKeyIsMasked(t *testing.T) {
	var cfg config.Config
	cfg.Provider.APIKey = "sk-live-0000-4f9c"
	row := rowFor(configRows(cfg, cfg, config.Project{}), "provider.api_key")
	if !row.Secret {
		t.Fatal("the api key row is a secret")
	}
	if row.Value != "···4f9c" || strings.Contains(row.Value, "sk-") {
		t.Fatalf("the row shows the last four and nothing else, got %q", row.Value)
	}
}

// Nothing reaches the file until [w]. The old wizard saved on every
// keystroke; the screen asks for the opposite, and the header counts what is
// standing against the file in the meantime.
func TestConfigModel_StagesUntilWrite(t *testing.T) {
	var cfg config.Config
	cfg.Provider.Default = "openai"
	m := newConfigModel(cfg, config.Project{})
	if m.screen.Changed != 0 {
		t.Fatalf("a freshly loaded config has nothing standing against it, got %d", m.screen.Changed)
	}

	m.apply(components.ConfigChange{Key: "behavior.max_tool_rounds", Value: "40"})
	if m.cfg.Behavior.MaxToolRounds != 40 {
		t.Fatalf("the edit is staged, got %d", m.cfg.Behavior.MaxToolRounds)
	}
	if m.base.Behavior.MaxToolRounds != 0 {
		t.Fatal("the loaded copy is what a row is compared against and never moves")
	}
	if m.screen.Changed != 1 {
		t.Fatalf("the header counts one change, got %d", m.screen.Changed)
	}
	if m.saved {
		t.Fatal("nothing is written until [w]")
	}
}

// [r] puts one key back to its default, which is the zero value the loader
// would have left there.
func TestConfigModel_ResetClearsOneKey(t *testing.T) {
	var cfg config.Config
	cfg.Behavior.Shell = "/bin/zsh"
	m := newConfigModel(cfg, config.Project{})
	m.apply(components.ConfigChange{Key: "behavior.shell", Reset: true})
	if m.cfg.Behavior.Shell != "" {
		t.Fatalf("reset clears the key, got %q", m.cfg.Behavior.Shell)
	}
	if !strings.Contains(m.screen.Notice, "behavior.shell") {
		t.Fatalf("the reset says which key it was: %q", m.screen.Notice)
	}
}

// A key the config package does not know is reported on the screen rather
// than dropped silently.
func TestConfigModel_AnUnknownKeyIsReported(t *testing.T) {
	m := newConfigModel(config.Config{}, config.Project{})
	m.apply(components.ConfigChange{Key: "behavior.nonsense", Value: "1"})
	if !strings.Contains(m.screen.Notice, "unknown config key") {
		t.Fatalf("the screen says what went wrong: %q", m.screen.Notice)
	}
}

// Leaving without writing quits and saves nothing. With an edit staged the
// screen asks before it drops it, so the host sees the quit only once the
// question has been answered
// (docs/interface/principles.md#esc-is-always-the-safe-answer).
func TestConfigModel_EscWritesNothing(t *testing.T) {
	m := newConfigModel(config.Config{}, config.Project{})
	m.apply(components.ConfigChange{Key: "behavior.shell", Value: "/bin/zsh"})
	if cmd := m.answer(m.screen.Update(tea.KeyPressMsg{Code: tea.KeyEscape})); cmd != nil {
		t.Fatal("esc over a staged edit asks rather than quitting")
	}
	if cmd := m.answer(m.screen.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})); cmd == nil {
		t.Fatal("answering the question yes quits")
	}
	if m.saved {
		t.Fatal("esc discards rather than writing")
	}
}

// The paste thresholds are on the screen, with the default stated where
// nothing is set — the screen is where a reader finds out what this machine
// actually does, and /help can only name the defaults.
func TestConfigRows_PasteThresholdsStateTheirDefault(t *testing.T) {
	rows := configRows(config.Config{}, config.Config{}, config.Project{})
	lines := rowFor(rows, "appearance.paste_lines")
	if lines.Value != "10 lines" || lines.Source != "default" {
		t.Fatalf("unset paste_lines row = %q/%q, want the default", lines.Value, lines.Source)
	}
	columns := rowFor(rows, "appearance.paste_columns")
	if columns.Value != "1000 columns" {
		t.Fatalf("unset paste_columns row = %q", columns.Value)
	}

	// A negative is not a threshold, and the row has to read it as the
	// answer it is rather than as "-1".
	var off config.Config
	off.Appearance.PasteLines = -1
	row := rowFor(configRows(off, config.Config{}, config.Project{}), "appearance.paste_lines")
	if !strings.Contains(row.Value, "never") {
		t.Fatalf("a negative paste_lines reads %q, want it stated in words", row.Value)
	}
}

// The interruption machinery's keys are on the screen, each stating the
// built-in value that stands while nothing is set — the screen is where a
// reader finds out what this machine actually does.
func TestConfigRows_SteeringKeysStateTheirDefaults(t *testing.T) {
	rows := configRows(config.Config{}, config.Config{}, config.Project{})
	for key, want := range map[string]string{
		"behavior.check_in_interval_rounds":    strconv.Itoa(agent.DefaultCheckInInterval) + " rounds",
		"behavior.check_in_max_doublings":      strconv.Itoa(agent.DefaultCheckInDoublings) + " doublings",
		"summary.intervene_cooldown_intervals": strconv.Itoa(reading.DefaultCooldownIntervals) + " readings",
		"summary.steer_target_chars":           strconv.Itoa(agent.DefaultSteerTargetChars) + " characters",
		"prompts.steer":                        "(the built-in wording)",
		"prompts.check_in":                     "(the built-in wording)",
		"prompts.summary":                      "(the built-in wording)",
		"prompts.classifier":                   "(the built-in wording)",
		"prompts.todo_standards":               "(the built-in wording)",
		"prompts.todo_research":                "(the built-in wording)",
		"prompts.todo_implement":               "(the built-in wording)",
		"prompts.todo_review":                  "(the built-in wording)",
		"prompts.todo_review_task":             "(the built-in wording)",
		"prompts.todo_remediate":               "(the built-in wording)",
		"prompts.todo_commit":                  "(the built-in wording)",
	} {
		row := rowFor(rows, key)
		if row.Value != want || row.Source != "default" {
			t.Errorf("%s row = %q/%q, want %q/default", key, row.Value, row.Source, want)
		}
	}

	// The two numbers where a negative is not a bound read it as the answer
	// it is rather than as "-1".
	var off config.Config
	off.Behavior.CheckInMaxDoublings = -1
	off.Summary.SteerTargetChars = -1
	rows = configRows(off, config.Config{}, config.Project{})
	if got := rowFor(rows, "behavior.check_in_max_doublings").Value; !strings.Contains(got, "never") {
		t.Errorf("a negative widening reads %q, want it stated in words", got)
	}
	if got := rowFor(rows, "summary.steer_target_chars").Value; !strings.Contains(got, "whole") {
		t.Errorf("a negative bound reads %q, want it stated in words", got)
	}
}

// The keys whose value is a word rather than a shape are judged by the
// parsers the running session judges them with, so a name the session would
// not accept cannot be saved for it to read later.
func TestCheckConfigValue_RefusesAWordOutsideItsKeysVocabulary(t *testing.T) {
	for _, tc := range []struct{ key, value string }{
		{"behavior.default_mode", "yolo"},
		{"behavior.mode_cycle", "manual, sometimes"},
		{"provider.reasoning", "sometimes"},
		{"provider.cache_ttl", "10m"},
		{"appearance.rail_width", "wide"},
		{"sandbox.profile", "wide-open"},
		{"sandbox.allow_hosts", "registry.npmjs.org, *.pypi.org"},
		{"sandbox.container_engine", "containerd"},
		{"sandbox.require_isolation", "some"},
	} {
		err := checkConfigValue(tc.key, tc.value)
		if err == nil {
			t.Errorf("%s = %q should be refused", tc.key, tc.value)
			continue
		}
		if !strings.Contains(err.Error(), tc.key) {
			t.Errorf("%s = %q: %q does not name the key", tc.key, tc.value, err)
		}
	}
	for _, tc := range []struct{ key, value string }{
		{"behavior.default_mode", "accept-edits"},
		{"behavior.mode_cycle", "manual, auto, plan"},
		{"provider.reasoning", "xhigh"},
		{"provider.cache_ttl", "1h"},
		{"appearance.rail_width", "auto"},
		// A number outside the rail's range is held to it when the layout is
		// resolved rather than refused here, so the write takes it.
		{"appearance.rail_width", "40"},
		{"sandbox.profile", "workspace-netless"},
		{"sandbox.allow_hosts", "registry.npmjs.org, proxy.golang.org"},
		{"sandbox.container_engine", "podman"},
		{"sandbox.require_isolation", "container"},
		// An empty value is a reset, which every one of these keys takes.
		{"behavior.default_mode", ""},
		{"sandbox.require_isolation", ""},
	} {
		if err := checkConfigValue(tc.key, tc.value); err != nil {
			t.Errorf("%s = %q: %v", tc.key, tc.value, err)
		}
	}
}

// The screen refuses the same word `config set` does, on the row rather than
// after the write, so nothing is staged that the file would not take.
func TestConfigModel_AModeOutsideTheFourIsRefused(t *testing.T) {
	m := newConfigModel(config.Config{}, config.Project{})
	m.apply(components.ConfigChange{Key: "behavior.default_mode", Value: "yolo"})
	if !strings.Contains(m.screen.Notice, "yolo") {
		t.Fatalf("the screen says what was wrong: %q", m.screen.Notice)
	}
	if m.cfg.Behavior.DefaultMode != "" || len(m.staged) != 0 {
		t.Fatalf("nothing is staged: %q %v", m.cfg.Behavior.DefaultMode, m.staged)
	}
}

// All three built-in roles have a model row, because a screen that offers
// one for a role and not its siblings reads as the others not being settable
// — and a role the file names beside them gets one too, because the key
// exists the moment somebody writes it.
func TestConfigRows_TheRoleModelsAreListed(t *testing.T) {
	var cfg config.Config
	cfg.Agents.Profiles = map[string]config.AgentProfile{
		"reviewer":      {Model: "claude-haiku-4-5"},
		"archaeologist": {Model: "tiny"},
	}
	rows := configRows(cfg, config.Config{}, config.Project{})
	for _, key := range []string{
		"agents.profiles.researcher.model",
		"agents.profiles.writer.model",
		"agents.profiles.reviewer.model",
		"agents.profiles.archaeologist.model",
	} {
		if rowFor(rows, key).Key != key {
			t.Errorf("%s is not on the screen", key)
		}
	}
	if got := rowFor(rows, "agents.profiles.reviewer.model").Value; got != "claude-haiku-4-5" {
		t.Errorf("the reviewer's model reads back as %q", got)
	}
	if got := rowFor(rows, "agents.profiles.reviewer.model").Label; got != "reviewer model" {
		t.Errorf("a role row is named for its role, got %q", got)
	}
	if got := rowFor(rows, "agents.profiles.writer.model").Source; got != "default" {
		t.Errorf("a role with no profile reads as default, got %q", got)
	}
}

// The lifetime of the repeated opening is on the screen, stating the default
// that stands while nothing is set — the screen is where a reader finds out
// what this machine actually does.
func TestConfigRows_TheCacheLifetimeStatesItsDefault(t *testing.T) {
	row := rowFor(configRows(config.Config{}, config.Config{}, config.Project{}), "provider.cache_ttl")
	if row.Value != string(cache.DefaultTTL) || row.Source != "default" {
		t.Fatalf("unset cache_ttl row = %q/%q, want the default", row.Value, row.Source)
	}

	var set config.Config
	set.Provider.CacheTTL = "5m"
	if got := rowFor(configRows(set, config.Config{}, config.Project{}), "provider.cache_ttl").Value; got != "5m" {
		t.Errorf("a set cache_ttl reads back as %q", got)
	}
}

// The rail's width is on the screen, stating auto while nothing is set —
// the reader who wants a narrower rail has to be able to see that the wider
// one they are looking at was nobody's choice.
func TestConfigRows_TheRailWidthStatesTheLadder(t *testing.T) {
	row := rowFor(configRows(config.Config{}, config.Config{}, config.Project{}), "appearance.rail_width")
	if row.Value != components.RailWidthAuto || row.Source != "default" {
		t.Fatalf("unset rail_width row = %q/%q, want the ladder", row.Value, row.Source)
	}

	var set config.Config
	set.Appearance.RailWidth = "60"
	if got := rowFor(configRows(set, config.Config{}, config.Project{}), "appearance.rail_width").Value; got != "60" {
		t.Errorf("a set rail_width reads back as %q", got)
	}
}

// The backlog run's commit row states its default rather than reading as
// unset, because unset is on and only false is a fact worth showing as set.
func TestConfigRows_TheBacklogCommitStatesItsDefault(t *testing.T) {
	row := rowFor(configRows(config.Config{}, config.Config{}, config.Project{}), "todo.commit")
	if row.Value != "on" || row.Source != "default" {
		t.Fatalf("unset todo.commit row = %q/%q, want the default", row.Value, row.Source)
	}
	var off config.Config
	no := false
	off.Todo.Commit = &no
	if got := rowFor(configRows(off, config.Config{}, config.Project{}), "todo.commit").Value; got != "false" {
		t.Errorf("todo.commit = false reads back as %q", got)
	}
}

// The retry bound states the built-in number while nothing is set, and reads
// a bound of none back in words: zero is an answer on this key, and a row
// that showed it as "0 attempts" would read as an empty field.
func TestConfigRows_TheRetryBoundStatesItsDefault(t *testing.T) {
	row := rowFor(configRows(config.Config{}, config.Config{}, config.Project{}), "behavior.provider_retries")
	if want := strconv.Itoa(retry.MaxRetryAttempts) + " attempts"; row.Value != want || row.Source != "default" {
		t.Fatalf("unset provider_retries row = %q/%q, want %q/default", row.Value, row.Source, want)
	}
	var off config.Config
	none := 0
	off.Behavior.ProviderRetries = &none
	if got := rowFor(configRows(off, config.Config{}, config.Project{}), "behavior.provider_retries").Value; !strings.Contains(got, "none") {
		t.Errorf("a bound of none reads %q, want it stated in words", got)
	}
}

// A staged role model is a change the file has not got, and stays one until
// [w]. The screen holds two configs and compares them to say so, so the two
// must not share the map the role models live in.
func TestConfigModel_AStagedRoleModelIsUnwritten(t *testing.T) {
	var loaded config.Config
	loaded.Agents.Profiles = map[string]config.AgentProfile{"reviewer": {Model: "haiku"}}
	m := newConfigModel(loaded, config.Project{})
	m.apply(components.ConfigChange{Key: "agents.profiles.reviewer.model", Value: "opus"})

	row := rowFor(m.screen.Rows, "agents.profiles.reviewer.model")
	if row.Value != "opus" || row.Source != "unwritten" {
		t.Fatalf("the staged role model reads %q/%q", row.Value, row.Source)
	}
	edits := m.edits()
	if len(edits) != 1 || edits[0].Key != "agents.profiles.reviewer.model" || edits[0].Value != "opus" {
		t.Fatalf("[w] would write %+v", edits)
	}
}

// A key that names a variable shows the name and whether this machine's shell
// has it. The name alone reads identically on the machine where a session
// starts and the machine where it does not, which is the one failure the
// spelling introduces.
func TestConfigRows_AVariableRowShowsTheNameAndItsState(t *testing.T) {
	t.Setenv("SHHH_TEST_ROW_VAR", "sk-exported")
	var cfg config.Config
	cfg.Provider.APIKeyEnv = "SHHH_TEST_ROW_VAR"
	row := rowFor(configRows(cfg, cfg, config.Project{}), "provider.api_key_env")
	if row.Value != "SHHH_TEST_ROW_VAR" {
		t.Fatalf("the row does not show the variable name, got %q", row.Value)
	}
	if row.Detail != "set in the environment" {
		t.Fatalf("the row does not say the variable is there, got %q", row.Detail)
	}
	if row.Secret {
		t.Fatal("a variable name opened the masked entry, which would mask a name")
	}

	cfg.Provider.APIKeyEnv = "SHHH_TEST_ROW_VAR_NOBODY_EXPORTED"
	row = rowFor(configRows(cfg, cfg, config.Project{}), "provider.api_key_env")
	if row.Detail != "not set in the environment" {
		t.Fatalf("a variable nobody exported reads as present, got %q", row.Detail)
	}
}

// The row for a key the file holds still never shows it, and now says what
// holding it costs — the row beside it is the one that does not.
func TestConfigRows_AHeldKeySaysWhatHoldingItCosts(t *testing.T) {
	var cfg config.Config
	cfg.Provider.APIKey = "sk-in-the-file-1234"
	row := rowFor(configRows(cfg, cfg, config.Project{}), "provider.api_key")
	if row.Value != components.MaskSecret("sk-in-the-file-1234") {
		t.Fatalf("the row is not the mask and only the mask, got %q", row.Value)
	}
	if strings.Contains(row.Value, "in-the-file") {
		t.Fatalf("the row showed the key, got %q", row.Value)
	}
	if row.Detail != "the file holds the key itself" {
		t.Fatalf("the row does not say what it costs, got %q", row.Detail)
	}
	if row.ValueTone != components.ToneOpen {
		t.Fatalf("a key in the file is not drawn as a door left open, got %v", row.ValueTone)
	}
}

// The config screen's "behind" header reads the checkout's file only where the
// session may read it: an untrusted or held checkout's file is not opened and
// the header says nothing about it, and a trusted one's is read as before. The
// global file is the person's and is read either way.
func TestPairBehind_ReadsTheCheckoutsFileOnlyWhereTheTrustGateLoadsIt(t *testing.T) {
	// A scaffold missing one row is behind by that key.
	settings := dropKey(t, config.Scaffold(config.Config{}, true), "#deny_hosts = []")
	root := trustedRoot(t, map[string]string{".shhh/config.toml": settings})
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	withProjectTrust(t, readTrustAt(t, root))
	if !pairBehind(false, root) {
		t.Fatal("a trusted checkout's file was not read: the fixture is not behind")
	}

	withProjectTrust(t, trust.ReadTrust(root, nil))
	if pairBehind(false, root) {
		t.Error("an untrusted checkout's file was read for the header")
	}

	writeFile(t, root, ".shhh/config.toml", settings+"# edited\n")
	held := readTrustAt(t, root)
	if !held.Held() {
		t.Fatal("an edited settings file did not hold the checkout")
	}
	withProjectTrust(t, held)
	if pairBehind(false, root) {
		t.Error("a held checkout's file was read for the header")
	}
}
