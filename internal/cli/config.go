package cli

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/llm/cache"
	"github.com/rfizzle/llm/catalog"
	"github.com/rfizzle/llm/effort"
	"github.com/rfizzle/shhh/internal/cli/report"
	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/project"
	"github.com/rfizzle/shhh/internal/resolve"
	"github.com/rfizzle/shhh/internal/sandbox"
	"github.com/rfizzle/shhh/internal/subagent"
	"github.com/rfizzle/shhh/internal/trust"
	"github.com/rfizzle/shhh/internal/ui/chat"
	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/rfizzle/shhh/internal/ui/keys"
	"github.com/rfizzle/shhh/internal/web"
	"github.com/spf13/cobra"
)

func newConfigCmd() *cobra.Command {
	var global bool
	cmd := &cobra.Command{
		Use:   "config",
		Short: "View and edit configuration",
		Long: "Interactive configuration screen. `config list` prints every setting with the value in force " +
			"and where it came from, `config get <key>` prints one, and `config set <key> <value>` changes one " +
			"without opening the screen. In a checkout the screen and `config set` write the project file, " +
			project.ConfigFile + "; `--global` writes the global file.",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := ConfigFrom(cmd.Context())
			m := newConfigModel(cfg, ProjectConfigFrom(cmd.Context()))
			m.standIn(global, workingDir())
			host := newScreenModel(&m.screen, defaultConfigWidth, m.answer)
			if _, err := newProgram(host).Run(); err != nil {
				return err
			}
			if m.err != nil {
				return m.err
			}
			if m.saved {
				wrote := report.Done("wrote", m.path)
				if m.note != "" {
					wrote.Body = []string{m.note}
				}
				_ = report.Fprintln(cmd.OutOrStderr(), wrote)
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&global, "global", false,
		"write the global settings file rather than the project file")
	cmd.AddCommand(newConfigSetCmd(), newConfigListCmd(), newConfigGetCmd(), newConfigInitCmd())
	return cmd
}

func newConfigSetCmd() *cobra.Command {
	var global bool
	cmd := &cobra.Command{
		Use:   "set <key> <value>",
		Short: "Set a config value",
		Long: "Set a configuration key. Example: shhh config set provider.default openai\n" +
			"Run in a checkout, it writes the project file, " + project.ConfigFile + ", for what is true of " +
			"the repository rather than of you; run anywhere else, or in your home directory, it writes the global file. " +
			"`--global` writes the global file wherever it is run.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			edit := config.Edit{Key: args[0], Value: args[1]}
			// Whether you are shown a checkout before it loads is part of the
			// answer, and the answer is yours: a session's command does not
			// turn the review off.
			if fromSession() && (edit.Key == "trust" || strings.HasPrefix(edit.Key, "trust.")) {
				return errTrustFromSession
			}
			if dir := workingDir(); writesCheckout(global, dir) {
				path, err := projectWritePath(edit.Key, dir)
				if err != nil {
					return err
				}
				if err := ownSettingsWrite(dir, func() error {
					_, err := writeConfigEdits(config.Project{}, path, edit)
					return err
				}); err != nil {
					return err
				}
				// Named from the checkout rather than absolutely: the file is
				// always this path inside whatever repository the reader is
				// standing in, and the absolute form is the half that clips.
				wrote := report.Done("set", edit.Key+" = "+edit.Value+" in "+project.ConfigFile)
				wrote.Body = []string{projectTrustNote()}
				return report.Fprintln(cmd.OutOrStdout(), wrote)
			}
			note, err := writeConfigEdits(ProjectConfigFrom(cmd.Context()), config.WritePath(), edit)
			if err != nil {
				return err
			}
			done := report.Done("set", edit.Key+" = "+edit.Value)
			if note != "" {
				done.Body = []string{note}
			}
			return report.Fprintln(cmd.OutOrStdout(), done)
		},
	}
	cmd.Flags().BoolVar(&global, "global", false,
		"write the global settings file rather than the project file")
	return cmd
}

// projectTrustNote is what a write to the project file has to add about
// whether that file is being read at all. A trusted checkout keeps its answer
// through the write, so what is left to say is when the value takes hold; an
// untrusted one does not read the file at all, and a confirmation that did not
// say so would leave the person reading a value that is written down and not
// in force.
func projectTrustNote() string {
	t := projectTrust()
	switch {
	case t.Allows():
		return "in force from the next session in this checkout"
	case t.Held():
		return heldNotice(t) + " — `shhh trust` accepts it"
	}
	return "this checkout is not trusted, so its settings do not load here — `shhh trust` loads them"
}

// projectWritePath is the settings file of the checkout dir stands in,
// refusing a key a checkout may not decide before anything is created: the
// refusal a write gets is the refusal a load would have given, so nobody
// writes a file that then stops every command in the repository.
func projectWritePath(key, dir string) (string, error) {
	if reason := config.RefusedInProject(key); reason != "" {
		return "", fmt.Errorf("config key %s is not read from the project file — %s; `--global` sets it in %s",
			key, reason, shortPath(config.WritePath()))
	}
	if dir == "" {
		return "", errors.New("there is no working directory here, so there is no checkout to write")
	}
	return config.ProjectPath(dir), nil
}

// writesCheckout is which of the two settings files a write lands in when
// the command is not told: the checkout's, where dir stands in one, and the
// the global file where it does not, where global asks for it, or where dir
// or the checkout it found is the home directory itself — a home that is a
// repository of dotfiles is still where the global settings are
// written from. `config init`, `config set` and the config screen all ask
// it, so the command and the screen's source column agree on the file
// (docs/capabilities/configuration.md#two-files-one-resolution-order).
func writesCheckout(global bool, dir string) bool {
	if global || dir == "" {
		return false
	}
	root, found := project.RootFound(dir)
	if !found {
		return false
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return true
	}
	return !samePlace(dir, home) && !samePlace(root, home)
}

// samePlace says two paths name one directory, by what they are rather than
// how they are spelled: a working directory reached through a symlink is
// still the home directory it points at.
func samePlace(a, b string) bool {
	ai, err := os.Stat(a)
	if err != nil {
		return false
	}
	bi, err := os.Stat(b)
	if err != nil {
		return false
	}
	return os.SameFile(ai, bi)
}

// workingDir is the directory a checkout is looked for from, and "" where
// the process cannot say — which finds no checkout rather than answering
// about somewhere else. It is a variable so a test can stand a command
// somewhere without changing the process's directory.
var workingDir = func() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	return dir
}

// writeConfigEdits is the one door onto a config file from this command and
// every surface it wires: each value is judged before any of it is written,
// so a file is never left holding half an edit that the next key turned out
// to fail on
// (docs/capabilities/configuration.md#a-value-is-refused-before-it-is-written).
//
// The note it answers with is what the project file has to say about the
// keys just written to the global file: a value that was saved and is not what
// this directory will use is the one outcome a confirmation must not report
// as plain success.
func writeConfigEdits(proj config.Project, path string, edits ...config.Edit) (string, error) {
	keys := make([]string, 0, len(edits))
	for _, e := range edits {
		if err := checkConfigValue(e.Key, e.Value); err != nil {
			return "", err
		}
		keys = append(keys, e.Key)
	}
	if err := config.Write(path, edits...); err != nil {
		return "", err
	}
	return proj.OverriddenNote(keys...), nil
}

// loadLayeredConfig is how every command reads the settings in force: the
// global file, then the project file of the checkout dir stands in over it, where
// there is one and the person has trusted the checkout to be read at all.
func loadLayeredConfig(dir string) (config.Config, config.Project, error) {
	cfg, err := config.Load()
	if err != nil {
		return cfg, config.Project{}, err
	}
	// The theme is chosen in a file of its own, read before a checkout's
	// layer is put over the rest so the checkout cannot reach it.
	return layerProjectConfig(withThemeFile(cfg), dir)
}

// layerProjectConfig is the second half of that load, which the doctor makes
// separately: it reads the files itself, because it is the one command that
// runs when the first half failed.
//
// The stat comes before the trust read so the ordinary repository pays
// nothing for this. Establishing trust walks and fingerprints everything the
// checkout declares, and a checkout with no settings file has none to gate.
func layerProjectConfig(cfg config.Config, dir string) (config.Config, config.Project, error) {
	if dir == "" {
		return cfg, config.Project{}, nil
	}
	path := config.ProjectFileAt(dir)
	if path == "" || !projectTrust().Loads(trust.KindSettings) {
		return cfg, config.Project{}, nil
	}
	return config.LayerProject(cfg, path)
}

// layerAcceptedProjectConfig is the retake's read of the checkout's settings
// file: the same layering, but only over content the trust answer accepts. The
// bytes checked are the bytes parsed. A file changed since it was accepted
// contributes nothing new: last holds the content this session last took, and
// that stays in force until the person accepts a change.
// See docs/capabilities/approvals-and-safety.md#a-change-waits-for-you-to-accept-it.
func layerAcceptedProjectConfig(cfg config.Config, dir string, last *[]byte) (config.Config, error) {
	if dir == "" {
		return cfg, nil
	}
	path := config.ProjectPath(dir)
	// A refused kind is never opened, so a pipe there cannot stop the turn.
	if t := projectTrust(); t.Loads(trust.KindSettings) {
		if data, err := os.ReadFile(path); err == nil && coveredAccepts(t, project.ConfigFile, path, data) {
			*last = data
		}
	}
	if *last == nil {
		return cfg, nil
	}
	over, _, err := config.LayerProjectData(cfg, path, *last)
	return over, err
}

// checkConfigValue refuses a key no setting reads and a value that is not
// one of the words its key takes. The shapes — a number, a boolean, a list —
// are the config package's to parse; a word is checked here because what a
// key may say is a permission mode, a reasoning level, a cache lifetime, a
// rail width or a containment setting, and those vocabularies belong to the
// packages that own them, which config must not import. Asking the same
// parsers the session itself asks is what makes `config set`, the screen and
// the slash commands refuse the same values, rather than three lists drifting
// apart.
//
// Which keys need judging is the table's answer rather than a list kept here:
// a key that names a vocabulary is judged, and a word key whose vocabulary no
// other package owns is judged against the table's own list.
//
// An empty value is a reset, not an answer, and is left to the write to
// interpret as the key going out of the file.
func checkConfigValue(key, value string) error {
	s, ok := config.Lookup(key)
	if !ok {
		return fmt.Errorf("%s", config.UnknownKeyMessage(key))
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	judge, ok := configJudges[key]
	if !ok {
		if s.Kind != config.KindEnum {
			return nil
		}
		judge = wordFromTheTable(s)
	}
	if err := judge(value); err != nil {
		return fmt.Errorf("config key %s: %w", key, err)
	}
	return nil
}

// configJudges are the keys whose vocabulary another package owns. Each asks
// that package's own parser, so a word the session would not accept cannot be
// saved for it to read later — and an alias the parser takes (`med` for
// medium, `accept_edits`) is taken here too, which a membership test against
// the table's list would refuse.
var configJudges = map[string]func(string) error{
	"behavior.default_mode": func(v string) error { _, err := permission.ParseMode(v); return err },
	"behavior.classifier_backend": func(v string) error {
		_, err := permission.ParseClassifierBackend(v)
		return err
	},
	// A percentage, so 1 to 100. Zero or less would quietly mean the
	// default and anything over 100 would refuse every call, and neither is
	// what somebody typing the number meant.
	"behavior.classifier_threshold": func(v string) error {
		if n, err := strconv.Atoi(v); err != nil || n < 1 || n > 100 {
			return fmt.Errorf("%q is not a percentage from 1 to 100", v)
		}
		return nil
	},
	"behavior.mode_cycle": func(v string) error {
		for name := range strings.SplitSeq(v, ",") {
			if name = strings.TrimSpace(name); name == "" {
				continue
			}
			if _, err := permission.ParseMode(name); err != nil {
				return err
			}
		}
		return nil
	},
	"provider.reasoning":        func(v string) error { _, err := effort.Parse(v); return err },
	"provider.cache_ttl":        func(v string) error { _, err := cache.ParseTTL(v); return err },
	"appearance.rail_width":     func(v string) error { _, err := components.ParseRailWidth(v); return err },
	"sandbox.profile":           func(v string) error { _, err := sandbox.ParseProfile(v); return err },
	"sandbox.allow_hosts":       func(v string) error { _, err := sandbox.ParseHosts(strings.Split(v, ",")); return err },
	"sandbox.container_engine":  func(v string) error { _, err := sandbox.ParseEngine(v); return err },
	"sandbox.require_isolation": func(v string) error { _, err := sandbox.ParseIsolation(v); return err },
	"web.reputation_off": func(v string) error {
		names := web.HostListNames()
		for name := range strings.SplitSeq(v, ",") {
			if name = strings.TrimSpace(name); name != "" && !slices.Contains(names, strings.ToLower(name)) {
				return fmt.Errorf("unknown host list %q (valid: %s)", name, strings.Join(names, ", "))
			}
		}
		return nil
	},
}

// wordFromTheTable judges a word key whose vocabulary no other package owns:
// the table's own list is the whole of it, and a key that grows a word grows
// it in one place.
func wordFromTheTable(s config.Setting) func(string) error {
	return func(value string) error {
		if slices.ContainsFunc(s.Values, func(w string) bool { return strings.EqualFold(w, value) }) {
			return nil
		}
		return fmt.Errorf("unknown value %q (valid: %s)", value, strings.Join(s.Values, ", "))
	}
}

// configModel hosts the config screen (
// docs/interface/surfaces.md#the-supporting-screens). It owns everything the
// screen deliberately does not: what a setting means, what its default is,
// which answers it offers, and when any of it reaches the file.
//
// Two copies of the config are held. base is what was loaded and is what a
// row is compared against to say where its value came from; cfg is what the
// staged edits have made of it. Nothing is written until [ctrl+s] — which is the
// rule the old wizard broke by saving on every keystroke — and what [ctrl+s]
// writes is the staged keys alone, each as the value it was staged with, so
// the file keeps every line the screen did not touch.
type configModel struct {
	base config.Config
	cfg  config.Config
	// proj is what the project file set, which decides a row's source
	// field and what a write to the global file has to say for itself.
	proj config.Project
	// path is the file [ctrl+s] writes, and toProject says it is the checkout's
	// rather than the person's — standIn's answer, which is writesCheckout's.
	// dir is the directory the checkout was found from, which a key the
	// checkout may not decide is refused against before it is staged.
	path      string
	toProject bool
	dir       string
	saved     bool
	// note is what the project file had to say about the keys just
	// written, kept until the screen has closed: the screen quits on the
	// write, so there is no row left to put it on.
	note string
	err  error
	// staged is the value each edited key was given, as typed or picked,
	// which is what the write needs: a row's read is the screen's rendering
	// of the value and is not what goes in the file.
	staged map[string]string
	// written is the keys the last write put in the file, which is what the
	// receipt reads to say whether a running session already has them.
	written []string
	// flows is what the flows section is resolved against, and — inside a
	// session — the session a flow's model can be taken for.
	flows configFlows
	// moved is what the last answer had the session take that the session
	// itself has to be handed (take): each key read at a turn boundary that
	// was staged, or put back to the file by a discard, with the value the
	// session is now to run on. A key read at the call is held by the
	// session's own readers instead (holdFlow), and needs no handing.
	moved map[string]string
	// opened is each key the session already held when the screen opened, with
	// the value it held: a row still reading it says `session`, and a row the
	// reader has changed since reads `unwritten`.
	opened map[string]string

	screen components.ConfigScreen
}

// configFlows is what the flows section needs from where the screen was
// opened: the provider and the model the chain falls back on, the models its
// picker offers, and the session a model can be held by. env is nil for
// `shhh config`, which has no session to hold one.
type configFlows struct {
	provName string
	model    string
	models   []string
	env      *sessionEnv
}

// defaultConfigWidth is what the screen is drawn at before the terminal has
// said how wide it is — the working width the artboard is drawn at.
const defaultConfigWidth = 110

func newConfigModel(cfg config.Config, proj config.Project) *configModel {
	m := &configModel{base: cfg, cfg: cfg, proj: proj, staged: map[string]string{}, moved: map[string]string{},
		opened: map[string]string{}, path: config.WritePath()}
	// Outside a session the chain falls back on what a session started now
	// would run, which is the doctor's flows row's reading too.
	resolved := resolve.Resolve(resolve.Opts{ConfigProvider: cfg.Provider.Default, ConfigModel: cfg.Provider.Model})
	m.flows = configFlows{provName: resolved.Provider, model: resolved.Model}
	m.screen.Path = shortPath(m.path)
	m.screen.Behind = pairBehind(true, "")
	m.refresh()
	return m
}

// standIn points the screen's write at the file a write from dir lands in,
// the same resolution `config set` makes, so what the header names and what
// the source column says of a staged row are both about that file. Standing
// in a checkout, the screen has two files to write and a key that moves the
// write between them — `--global` only chooses which one it opens on, since a
// key the checkout may not decide is otherwise one the screen cannot write
// from inside a session.
func (m *configModel) standIn(global bool, dir string) {
	if !writesCheckout(false, dir) {
		return
	}
	m.dir = dir
	m.screen.Scoped = true
	m.writeTo(!global)
}

// writeTo moves the write to the project file or to the global file, and
// says so in the header and in every row's source.
func (m *configModel) writeTo(checkout bool) {
	m.toProject = checkout
	m.screen.Yours = !checkout
	if checkout {
		// Named from the checkout, as `config set` names it: the absolute
		// form is the half of the header that clips.
		m.path, m.screen.Path = config.ProjectPath(m.dir), project.ConfigFile
	} else {
		m.path = config.WritePath()
		m.screen.Path = shortPath(m.path)
	}
	m.screen.Behind = pairBehind(!checkout, m.dir)
	m.refresh()
}

// pairBehind is whether the pair a write from dir reaches is behind the
// table, read the way the doctor's config row reads it. Anything that stops
// the reading is no answer rather than a warning: the screen is not where a
// file that will not parse is reported. The checkout's file is read only where
// the trust answer lets a session read it, as every other read of it is, so
// before that the header says nothing about it.
// See docs/capabilities/approvals-and-safety.md#a-change-waits-for-you-to-accept-it.
func pairBehind(global bool, dir string) bool {
	if !global && !projectTrust().Loads(trust.KindSettings) {
		return false
	}
	plan, err := configInit(global, dir)
	if err != nil {
		return false
	}
	b, err := behindOf(plan)
	return err == nil && b.due()
}

// switchScope is the screen's scope key. Moving the write to the checkout's
// file is refused while an edit is staged that the checkout may not decide,
// for the reason apply refuses one: the screen never holds an edit its write
// would stop on.
func (m *configModel) switchScope() {
	if m.dir == "" {
		return
	}
	if !m.toProject {
		for _, e := range m.edits() {
			if config.RefusedInProject(e.Key) != "" {
				m.screen.Notice = fmt.Sprintf("%s is staged, and the project file may not decide it — "+
					"write it to %s first", e.Key, m.screen.Path)
				return
			}
		}
	}
	m.writeTo(!m.toProject)
}

// answer stages the edit a key made and puts the staged keys in the file on
// the write; the screen closes only when a key closed it.
func (m *configModel) answer(done bool, result components.ConfigResult) tea.Cmd {
	m.handle(result)
	if !done {
		return nil
	}
	return tea.Quit
}

// handle is one key's result carried out: the edit it staged, the file it
// switched to, the write it asked for, the staged work it threw away. It
// returns the receipt of a write and the checkout's word about it, both empty
// when nothing was written.
func (m *configModel) handle(result components.ConfigResult) (receipt, note string) {
	if result.Change != nil && !m.apply(*result.Change) {
		// A value the screen refused is not staged, and a write chord that
		// carried it has nothing it asked to write: the refusal is the answer.
		return "", ""
	}
	if result.Scope {
		m.switchScope()
	}
	if result.Write {
		return m.write()
	}
	return "", ""
}

// write puts the staged keys in the file and answers on the screen's foot
// row with what it wrote, or with why it could not. The screen stays up
// either way: a write that landed leaves nothing standing against the file,
// and one that failed leaves every edit staged to be tried again.
func (m *configModel) write() (receipt, note string) {
	edits := m.edits()
	if len(edits) == 0 {
		m.screen.Notice = "nothing staged to write"
		return "", ""
	}
	var err error
	if m.toProject {
		// The project file overrides nothing of itself, so what is
		// left to say is whether it is read at all.
		if err = ownSettingsWrite(m.dir, func() error {
			_, err := writeConfigEdits(config.Project{}, m.path, edits...)
			return err
		}); err == nil {
			note = projectTrustNote()
		}
	} else {
		note, err = writeConfigEdits(m.proj, m.path, edits...)
	}
	if err != nil {
		m.err = err
		m.screen.Notice = "could not write " + m.screen.Path + ": " + err.Error()
		return "", ""
	}
	m.err, m.saved, m.note = nil, true, note
	changed := make([]string, len(edits))
	for i, e := range edits {
		changed[i] = e.Key
	}
	m.landed(edits)
	m.written = changed
	receipt = components.WriteReceipt(components.Changes(len(edits)), m.screen.Path, changed...)
	m.screen.Notice = receipt
	return receipt, note
}

// landed is what the file now holds becoming what the screen compares
// against: the written keys are no longer edits standing against it, and a
// row's source says the file it was just written to.
func (m *configModel) landed(edits []config.Edit) {
	for _, e := range edits {
		if m.toProject {
			_ = config.Set(&m.base, e.Key, e.Value)
			if !m.proj.Sets(e.Key) {
				m.proj.Keys = append(slices.Clone(m.proj.Keys), e.Key)
			}
		} else if !m.proj.Sets(e.Key) {
			_ = config.Set(&m.base, e.Key, e.Value)
		}
		delete(m.staged, e.Key)
		delete(m.opened, e.Key)
		if env := m.flows.env; env != nil {
			// The session holds what the file now holds, unless a checkout's
			// file still outranks the write.
			if v, ok := env.live.value(e.Key); ok && v == configLoaded(m.base, e.Key) {
				env.live.drop(e.Key)
			}
		}
		loaded, _ := config.Value(m.base, e.Key)
		_ = config.Set(&m.cfg, e.Key, loaded)
	}
	m.refresh()
}

// configSessionOpener is `/config` inside a session
// (internal/ui/chat/config.go): the same host this file gives `shhh config`,
// handed to the chat as a screen and an answer.
//
// The file is read again on every opening rather than taken from the config
// the session started with. The screen's whole right-hand column is where a
// value came from, and a copy loaded an hour ago would be saying it about a
// file that `shhh config set` in another terminal has edited since.
//
// env is the session the screen was opened from, which is what the flows
// section resolves against and what a model taken for this session alone is
// held by; nil opens the screen with no session to hold one. models is what
// the session's own model picker offers, so the flows' picker is that list.
func configSessionOpener(env *sessionEnv) chat.ConfigOpener {
	return func(models []string) (chat.ConfigSession, error) {
		cfg, proj, err := loadLayeredConfig(workingDir())
		if err != nil {
			return chat.ConfigSession{}, err
		}
		m := newConfigModel(cfg, proj)
		if env != nil {
			m.flows = configFlows{provName: env.provName, model: env.modelName, models: models, env: env}
		}
		m.standIn(false, workingDir())
		m.screen.InSession = true
		m.resume()
		m.refresh()
		return chat.ConfigSession{Screen: &m.screen, Answer: m.answered, Take: m.take}, nil
	}
}

// answered is answer for the host that is still there after the screen
// closes: the same staging and the same write, reported as the row a session
// puts in its transcript. A write leaves one, the receipt the screen's foot
// row carries with what the checkout had to say about it and what a running
// session does not do; a write that could not land says why the same way; a
// key that wrote nothing leaves the empty string.
func (m *configModel) answered(done bool, result components.ConfigResult) string {
	receipt, note := m.handle(result)
	switch {
	case !result.Write:
		return ""
	case receipt == "":
		return m.screen.Notice
	}
	if note != "" {
		receipt += "\n" + note
	}
	if m.sessionHasWritten() {
		return receipt
	}
	return receipt + "\nThis session keeps the settings it started on; the next one starts on these."
}

// sessionHasWritten is whether every key the last write put in the file is one
// the running session took as it was staged, so the sentence that the session
// keeps the settings it started on would be untrue of it: the table says which
// keys a session reads at a turn boundary (config.Live), and the session took
// each of those as it was staged. A screen with no session behind it took
// nothing.
func (m *configModel) sessionHasWritten() bool {
	if m.flows.env == nil || len(m.written) == 0 {
		return false
	}
	for _, key := range m.written {
		if !config.Live(key) {
			return false
		}
	}
	return true
}

// apply stages one edit and rebuilds the rows, so the screen redraws from the
// config rather than from what it thinks it changed.
func (m *configModel) apply(change components.ConfigChange) bool {
	value := change.Value
	if change.Reset {
		value = ""
	}
	if change.Reset && m.release(change.Key) {
		return true
	}
	if m.toProject {
		// Refused as it is staged rather than at [ctrl+s], so the screen never
		// holds an edit its write would then stop on — and the way to the
		// global file is the screen's key, not the command's flag. It
		// is asked before the value is judged: a disabled row's [enter] hands
		// no value, and the refusal is the answer to it.
		if reason := config.RefusedInProject(change.Key); reason != "" {
			m.screen.Notice = fmt.Sprintf("config key %s is not read from the project file — %s; "+
				"%s moves the write to %s", change.Key, reason, keys.Bracket(keys.Screen.Scope),
				shortPath(config.WritePath()))
			return false
		}
	}
	if err := checkConfigValue(change.Key, value); err != nil {
		m.screen.Notice = err.Error()
		return false
	}
	if err := config.Set(&m.cfg, change.Key, value); err != nil {
		m.screen.Notice = err.Error()
		return false
	}
	m.staged[change.Key] = value
	m.hold(change.Key, value)
	if change.Reset {
		m.screen.Notice = change.Key + " is back to its default"
	}
	m.refresh()
	return true
}

// release is the reset of a row the session holds and the reader has not
// changed since the screen opened: the session goes back to what the file
// holds, which is the one way a taken value is given back
// (docs/interface/surfaces.md#the-settings-screen). It reports whether the
// key was such a row; any other reset goes to the key's default.
func (m *configModel) release(key string) bool {
	env := m.flows.env
	if env == nil {
		return false
	}
	file := configLoaded(m.base, key)
	if heldKey(key) {
		if !env.flows.holds(key) || (configLoaded(m.cfg, key) != file && !m.resumed(key)) {
			return false
		}
		_ = config.Set(&m.cfg, key, file)
		delete(m.staged, key)
		delete(m.opened, key)
		env.flows.drop(key)
		if env.flowsMoved != nil {
			env.flowsMoved()
		}
	} else {
		held, ok := m.opened[key]
		if !ok || m.staged[key] != held {
			return false
		}
		_ = config.Set(&m.cfg, key, file)
		delete(m.staged, key)
		delete(m.opened, key)
		m.hold(key, file)
	}
	m.screen.Notice = key + " is back to what the file holds"
	m.refresh()
	return true
}

// resume puts the values the session already holds back on the screen as
// staged edits: they stand against the file and a write carries them, but
// they are not new, so their rows say `session`.
func (m *configModel) resume() {
	env := m.flows.env
	if env == nil {
		return
	}
	// A flow's model held for the session is kept by the readers that ask
	// for it (flows), and by the picker that chose it as much as by the
	// screen, so it comes back the same way.
	for _, key := range slices.Concat(env.live.names(), env.flows.names()) {
		value, ok := env.live.value(key)
		if !ok {
			value, _ = env.flows.value(key)
		}
		if value == configLoaded(m.base, key) || config.Set(&m.cfg, key, value) != nil {
			// The file has caught up with the session, or the key is gone.
			env.live.drop(key)
			continue
		}
		m.staged[key], m.opened[key] = value, value
	}
}

// resumed reports that the session held key when the screen opened and the
// reader has not changed it since.
func (m *configModel) resumed(key string) bool {
	held, ok := m.opened[key]
	return ok && m.staged[key] == held
}

// hold has the running session take a key it reads at a turn boundary as
// the key is staged, so a row's "unwritten" means "this session only"
// (docs/interface/surfaces.md#the-settings-screen). A key read at the call
// is held where its readers ask (holdFlow); every other live key is handed
// to the session with the next answer (take). A key the session wires when
// it opens, and a screen with no session, hold nothing.
func (m *configModel) hold(key, value string) {
	if m.flows.env == nil || !config.Live(key) {
		return
	}
	if heldKey(key) {
		m.holdFlow(key, value)
		return
	}
	m.moved[key] = value
	if env := m.flows.env; value == configLoaded(m.base, key) {
		env.live.drop(key)
	} else {
		env.live.put(key, value)
	}
}

// holdFlow has the running session take a value its readers ask for at the
// call — a flow's model, the readings' cadence — as it is staged
// (docs/capabilities/configuration.md#a-session-can-hold-a-value-no-file-does),
// and tells the record, which states what the rest of the session is asked
// on.
func (m *configModel) holdFlow(key, value string) {
	env := m.flows.env
	env.flows.set(key, value)
	if env.flowsMoved != nil {
		env.flowsMoved()
	}
}

// take is the session's half of hold: it moves onto w every value the last
// answer had the session take, read the way the session read it when it
// opened (liveTakers), and reports whether there was any. The session takes
// what moved at its next turn boundary (chat.ConfigSession).
func (m *configModel) take(w *chat.Wiring) bool {
	if len(m.moved) == 0 {
		return false
	}
	for key, value := range m.moved {
		c := m.base
		if err := config.Set(&c, key, value); err != nil {
			continue
		}
		if t := liveTakers[key]; t != nil {
			t(c, m.flows.env, w)
		}
	}
	clear(m.moved)
	return true
}

// flowRows are the flows section: every bounded call outside the main agent,
// the model it will run on, and which link of the chain answered — flow key,
// cheap key, the provider's small model, the session's model — read from the
// chain the calls themselves are sent with, so the screen and the doctor's
// flows row cannot disagree
// (docs/capabilities/providers.md#a-bounded-call-runs-on-the-small-model).
//
// A flow's model stages like every other row's. Inside a session the session
// takes it as it is staged, so the row reads `<link> · unwritten` and means
// this session only until [ctrl+s] writes it; a row answered by a model the
// session holds that no staged edit explains says `session`. `shhh config`
// has no session, so its rows only stage.
func (m *configModel) flowRows() []components.ConfigRow {
	f, env := m.flows, m.flows.env
	in := m.cfg
	if env != nil {
		in = env.flows.over(m.cfg)
	}
	answers := resolveFlows(in, f.provName, f.model)
	files := resolveFlows(m.cfg, f.provName, f.model)
	opts := modelOptions(m.cfg)
	if len(f.models) > 0 {
		opts = make([]components.SelectOption, 0, len(f.models))
		for _, name := range f.models {
			opts = append(opts, components.SelectOption{Label: name})
		}
	}
	rows := make([]components.ConfigRow, 0, len(answers))
	for i, a := range answers {
		held := env != nil && !a.flow.sessionless && a.key != "" && env.flows.holds(a.key) &&
			(a.model != files[i].model || m.resumed(a.key))
		if a.flow.sessionless {
			// No session sends it, so what a session holds is not its answer.
			a = files[i]
		}
		row := components.ConfigRow{
			Group: "FLOWS", Key: a.flow.keys[0], Label: a.flow.name,
			Value: a.model, Detail: a.key, Source: a.step.String(), Options: opts,
		}
		if row.Value == "" {
			row.Value = "the session's own"
		}
		switch staged, _ := config.Value(m.cfg, a.key); {
		case held:
			row.Source, row.SourceTone = "session", components.ToneOpen
			row.Detail = "this session only, written to no file"
		case a.key != "" && staged != configLoaded(m.base, a.key):
			row.Source, row.SourceTone = row.Source+" · unwritten", components.ToneOpen
		}
		rows = append(rows, row)
	}
	return rows
}

// configLoaded is the value the loaded files gave key.
func configLoaded(base config.Config, key string) string {
	v, _ := config.Value(base, key)
	return v
}

// edits is what [ctrl+s] writes: every key whose staged value differs from the
// loaded one, in the screen's order. A key edited and then put back is not
// among them, so its line in the file is not rewritten either.
func (m configModel) edits() []config.Edit {
	var edits []config.Edit
	for _, s := range configSettings(m.cfg, m.base) {
		staged, _ := config.Value(m.cfg, s.Key)
		loaded, _ := config.Value(m.base, s.Key)
		if staged == loaded {
			continue
		}
		value, ok := m.staged[s.Key]
		if !ok {
			continue
		}
		edits = append(edits, config.Edit{Key: s.Key, Value: value})
	}
	return edits
}

// refresh rebuilds every row from the staged config and recounts what is
// standing against the file.
func (m *configModel) refresh() {
	rows := configRowsTo(m.cfg, m.base, m.proj, m.toProject)
	if m.flows.env != nil {
		nextSession(rows)
	}
	for i, row := range rows {
		if held, ok := m.opened[row.Key]; ok && m.staged[row.Key] == held && strings.HasPrefix(row.Source, "unwritten") {
			rows[i].Source, rows[i].SourceTone = "session", components.ToneOpen
		}
	}
	if m.toProject {
		m.disableRefused(rows)
	}
	m.screen.Rows = append(m.flowRows(), rows...)
	changed, held := 0, 0
	for _, s := range configSettings(m.cfg, m.base) {
		staged, _ := config.Value(m.cfg, s.Key)
		if loaded, _ := config.Value(m.base, s.Key); staged != loaded {
			changed++
			if m.flows.env != nil && config.Live(s.Key) {
				held++
			}
		}
	}
	m.screen.Changed, m.screen.Held = changed, held
}

// disableRefused switches off the rows the project file may not decide, while
// the write targets it: the source reads `global only`, and the row's panel is
// the key's own description followed by the reason apply would refuse it with.
// A row the session already holds keeps its `session` source and stays live,
// since the session took it before the screen opened.
func (m *configModel) disableRefused(rows []components.ConfigRow) {
	desc := map[string]string{}
	for _, s := range configSettings(m.cfg, m.base) {
		desc[s.Key] = s.Desc
	}
	for i, row := range rows {
		reason := config.RefusedInProject(row.Key)
		if reason == "" || row.Source == "session" {
			continue
		}
		why := "The project file does not decide this — " + reason + "."
		if d := desc[row.Key]; d != "" {
			why = strings.TrimRight(d, ".") + ". " + why
		}
		rows[i].Source, rows[i].SourceTone, rows[i].Disabled = "global only", components.ToneNeutral, why
	}
}

// nextSession marks every staged row a running session cannot take: a key
// it wires when it opens says so beside `unwritten`, because a session that
// stays as it is after the change is otherwise a screen that seems not to
// have worked (docs/interface/surfaces.md#the-settings-screen).
func nextSession(rows []components.ConfigRow) {
	for i, row := range rows {
		if strings.HasPrefix(row.Source, "unwritten") && !config.Live(row.Key) {
			rows[i].Source += " · next session"
		}
	}
}

// configSetting is one row of the settings table with the screen's own
// additions: what to call it, how to read its value back in words, and what —
// if anything — [enter] offers instead of a field to type into. Everything
// else about the key, the value included, comes from the table
// (docs/capabilities/configuration.md#every-setting).
//
// A key that needs none of this gets a row anyway, which is the point: the
// screen used to be a hand-kept list, and the keys nobody added to it were
// reachable only by opening the file — over half of them, at the end.
type configSetting struct {
	config.Setting
	label string
	// show renders the row: the value as it reads, how it should be toned,
	// and the dim note that qualifies it. Nil takes the raw value.
	show func(string) (value string, tone components.FieldTone, detail string)
	// options are the answers, or nil to take whatever the kind offers.
	options func(config.Config) []components.SelectOption
	// fallback overrides what the row shows when nothing is set, for the
	// handful of rows that say the default differently from the reference —
	// a glyph in front of it, or the feature named rather than the key.
	fallback string
}

// configRows renders every setting against the staged config, sourcing each
// one from the loaded file: every row states where its value came from,
// because "why is this on" is the only question a config screen is ever
// asked.
func configRows(cfg, base config.Config, proj config.Project) []components.ConfigRow {
	return configRowsTo(cfg, base, proj, false)
}

// configRowsTo is configRows for a screen whose write lands in the file
// toProject names, which is what decides whether a staged edit to a key the
// checkout set is about to collide with it.
func configRowsTo(cfg, base config.Config, proj config.Project, toProject bool) []components.ConfigRow {
	settings := configSettings(cfg, base)
	rows := make([]components.ConfigRow, 0, len(settings))
	for _, s := range settings {
		raw, _ := config.Value(cfg, s.Key)
		row := components.ConfigRow{
			Group: strings.ToUpper(s.Group()), Key: s.Key, Label: s.label,
			Secret: s.Secret, Options: s.answers(cfg),
		}
		switch {
		case s.Secret:
			row.Value, row.ValueTone, row.Detail = s.credential(raw)
		case s.Kind == config.KindEnvVar && raw != "":
			row.Value, row.Detail = raw, envVarState(raw)
		case raw == "":
			row.Value, row.ValueTone = s.unset(), components.ToneNeutral
		case s.show != nil:
			row.Value, row.ValueTone, row.Detail = s.show(raw)
		default:
			row.Value = raw
		}
		loaded, _ := config.Value(base, s.Key)
		row.Source, row.SourceTone = configSource(raw, loaded, proj.Sets(s.Key), toProject)
		if s.Key == config.ThemeKey && row.Source == "global" {
			// Its value is the theme file's, and a write goes there.
			row.Source = "theme.toml"
		}
		if s.Key == "provider.model" {
			if n := len(row.Options); n > 0 {
				row.Source += fmt.Sprintf(" · %d available", n)
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// credential reads a credential row: the masked value, and the note saying
// what holding it costs. It is drawn as a door left open rather than as a
// plain fact, because a key in the file is a key in every copy of the file,
// and the row beside it — the variable this credential could name instead —
// is the one that is not.
//
// The mask stays rather than becoming the variable's name, because this row
// is about a key the file is holding and there is no variable to name for it:
// a row that borrowed the name from the key beside it would say the value
// came from somewhere it did not, while the source field went on reading
// `global`. The name and its state belong to the row that has them.
// See docs/capabilities/secrets.md#where-a-value-comes-from.
func (s configSetting) credential(raw string) (string, components.FieldTone, string) {
	if raw == "" {
		return s.unset(), components.ToneNeutral, ""
	}
	return components.MaskSecret(raw), components.ToneOpen, "the file holds the key itself"
}

// envVarState is the half of a variable-naming row that the file cannot say:
// whether the environment has the variable. Without it the row reads the same
// on the machine whose shell exports it and the machine whose shell does not,
// which is the one failure the spelling introduces.
func envVarState(name string) string { return envVarStateOf(config.EnvVarSet(name)) }

// envVarStateOf is the same sentence from an answer already taken, which is
// what the listing has: it read the environment once, into its JSON, and the
// row it prints must not say something different from the field beside it.
func envVarStateOf(set bool) string {
	if set {
		return "set in the environment"
	}
	return "not set in the environment"
}

// unset is what the row shows when nothing has set the key.
func (s configSetting) unset() string {
	if s.fallback != "" {
		return s.fallback
	}
	return s.Default
}

// answers is what [enter] offers: whatever the row was given, and otherwise
// whatever its kind implies — the words a word key takes, the pair a flag
// takes, and a field to type into for everything else. Wiring the picker to
// the kind is what lets a key gain a row without gaining a case.
func (s configSetting) answers(cfg config.Config) []components.SelectOption {
	if s.options != nil {
		return s.options(cfg)
	}
	switch s.Kind {
	case config.KindEnum:
		opts := make([]components.SelectOption, 0, len(s.Values))
		for _, v := range s.Values {
			opts = append(opts, components.SelectOption{Label: v})
		}
		return opts
	case config.KindBool:
		return []components.SelectOption{{Label: "true"}, {Label: "false"}}
	}
	return nil
}

// configSource is the right-hand field: where this answer came from.
// Nothing is set and the built-in default stands; the project file
// decided it; the global file decided it; or this session has staged
// something no file holds yet.
//
// The checkout is read ahead of the default because a key it sets to a value
// that looks unset — a list emptied, a flag turned off — was still that
// checkout's decision, and a row reading `default` there would send the
// reader hunting through their own file for it.
func configSource(staged, loaded string, fromProject, toProject bool) (string, components.FieldTone) {
	switch {
	case staged != loaded && fromProject && !toProject:
		// Both facts, because they are about to collide: the write goes to
		// the person's file and the checkout's is what this directory will
		// keep reading. Saying only "unwritten" would let them press [w] on
		// a value that saves cleanly and does nothing here.
		return "unwritten · project", components.ToneOpen
	case staged != loaded:
		return "unwritten", components.ToneOpen
	case fromProject:
		return "project", components.ToneNeutral
	case staged == "":
		return "default", components.ToneNeutral
	}
	return "global", components.ToneNeutral
}

// boolOptions is the answer pair a flag offers. They are words rather than
// true/false on the row because a row that reads `on` is read faster than one
// that reads `true`, and the value written is still the value the file wants.
func boolOptions(on, off string) []components.SelectOption {
	return []components.SelectOption{
		{Label: "true", Desc: on},
		{Label: "false", Desc: off},
	}
}

// modeShow renders a permission mode under the mark ladder the frame's own
// mode segment uses: `⏵⏵` and add for the two that let work through, `⏸` and
// accent for the three that do not. The glyph carries the distinction, so the
// colour is never carrying it alone.
//
// The word is the mode's own name and not the frame's old class word, because
// this row is a setting: what it states is the value in the file, which is
// the value the row's own picker writes back. It is spelled through
// permission.Mode.Word, the frame's own speller, so the row and the rail cannot
// come to write one mode two ways.
func modeShow(raw string) (string, components.FieldTone, string) {
	mode, err := permission.ParseMode(raw)
	if err != nil {
		return raw, components.ToneRisk, "not a mode — manual stands until this is fixed"
	}
	name := mode.Word()
	if mode == permission.ModeAuto || mode == permission.ModeAcceptEdits {
		return "⏵⏵ " + name, components.ToneSafe, mode.Describe()
	}
	return "⏸ " + name, components.ToneOpen, mode.Describe()
}

// countShow reads a number back in the words the row wants: the unit after
// the figure, and for the keys where a negative is not a bound, the sentence
// it stands for. A row that showed `-1` would be showing the reader the one
// thing they cannot act on.
func countShow(unit, negative string) func(string) (string, components.FieldTone, string) {
	return func(raw string) (string, components.FieldTone, string) {
		if n, err := strconv.Atoi(raw); err == nil && n < 0 {
			return negative, components.ToneNeutral, ""
		}
		return raw + unit, components.ToneNeutral, ""
	}
}

// offShow is the reading of a `*_disabled` key: the row is named for the
// feature, so a key that is set reads as the feature being off.
func offShow(consequence string) func(string) (string, components.FieldTone, string) {
	return func(string) (string, components.FieldTone, string) {
		return "off", components.ToneNeutral, consequence
	}
}

// flagShow is the reading of a tri-state whose default is on: only `false` is
// a fact worth drawing differently, and it says what it costs.
func flagShow(off string, offTone components.FieldTone) func(string) (string, components.FieldTone, string) {
	return func(raw string) (string, components.FieldTone, string) {
		if raw == "false" {
			return "off", offTone, off
		}
		return "on", components.ToneSafe, ""
	}
}

// roleModelOptions are the answers a role's model row offers: inherit, which
// for a role means the sub-agent default rather than the session model
// directly, then whatever models the configured provider is known to have.
func roleModelOptions(c config.Config) []components.SelectOption {
	opts := []components.SelectOption{
		{Label: config.InheritModel, Desc: "this role runs whatever the sub-agent model resolves to"},
	}
	for _, name := range catalog.Models(c.Provider.Default) {
		opts = append(opts, components.SelectOption{Label: name})
	}
	return opts
}

// modelOptions is the provider's own catalog, for the rows that name a model.
func modelOptions(c config.Config) []components.SelectOption {
	models := catalog.Models(c.Provider.Default)
	opts := make([]components.SelectOption, 0, len(models))
	for _, name := range models {
		opts = append(opts, components.SelectOption{Label: name})
	}
	return opts
}

// builtinRoles are the roles a spawn can ask for without the file naming one.
// They are listed so all three have a row even where the file names none: a
// screen that offers a model for one role and not its siblings reads as the
// others not being settable. A role the file names beside them gets a row
// too, because the key exists the moment somebody writes it.
func builtinRoles() []string {
	return []string{
		string(subagent.RoleResearcher),
		string(subagent.RoleWriter),
		string(subagent.RoleReviewer),
	}
}

// configEntries is the settings table with the wildcard keys resolved. Every
// other key is one entry; a key with a chosen segment is one entry per
// segment there could be a row for, because the table declares the shape and
// what fills it is the person's.
func configEntries(cfgs ...config.Config) []config.Setting {
	out := make([]config.Setting, 0, len(config.Settings()))
	for _, s := range config.Settings() {
		if !strings.Contains(s.Key, config.RoleWildcard) {
			out = append(out, s)
			continue
		}
		for _, seg := range configSegments(s, cfgs...) {
			entry := s
			entry.Key = strings.Replace(s.Key, config.RoleWildcard, seg, 1)
			out = append(out, entry)
		}
	}
	return out
}

// configSegments is what a wildcard key's chosen segment can be on this
// screen. What the segment is called is the entry's own, so the two keys
// that have one are answered from two different places: a role from the
// three built-in ones plus whatever the files name, and a level of
// delegation from the ones the depth limit allows to exist. Both list the
// rows a person could set even where nothing sets them, for the reason the
// roles always did — a screen that offers one and not its siblings reads as
// the others not being settable.
func configSegments(s config.Setting, cfgs ...config.Config) []string {
	switch s.Wild {
	case config.WildDepth:
		// The levels an agent can sit at: everything below the session, up
		// to whatever the limit allows, plus any the file already names —
		// a depth somebody set a model for keeps its row even after they
		// lower the limit past it, or the value would be invisible.
		depths := depthsTo(nil, config.DefaultMaxDepth)
		for _, c := range cfgs {
			depths = depthsTo(depths, c.AgentMaxDepth())
			for depth := range c.Agents.Depths {
				if !slices.Contains(depths, depth) {
					depths = append(depths, depth)
				}
			}
		}
		// By the number and not by the text: sorted as strings, `10` would
		// come between the session and its children.
		sort.Slice(depths, func(i, j int) bool {
			a, aErr := strconv.Atoi(depths[i])
			b, bErr := strconv.Atoi(depths[j])
			if aErr != nil || bErr != nil {
				return depths[i] < depths[j]
			}
			return a < b
		})
		return depths
	default:
		roles := builtinRoles()
		var extra []string
		for _, c := range cfgs {
			for role := range c.Agents.Profiles {
				if !slices.Contains(roles, role) && !slices.Contains(extra, role) {
					extra = append(extra, role)
				}
			}
		}
		sort.Strings(extra)
		return append(roles, extra...)
	}
}

// depthsTo adds every level between the session and max to depths, as the
// file spells them. The session's own level is not one of them: `[agents]`
// configures agents, and the session is not one.
func depthsTo(depths []string, max int) []string {
	for at := subagent.SessionDepth + 1; at <= max; at++ {
		if d := strconv.Itoa(at); !slices.Contains(depths, d) {
			depths = append(depths, d)
		}
	}
	return depths
}

// configLabel is what a row is called. The curated names below say what the
// setting is for rather than what the key is spelled; anything else reads its
// own key with the underscores taken out, which is what makes a key that
// lands in the table land on the screen without a second edit.
func configLabel(key string) string {
	if label, ok := configLabels[key]; ok {
		return label
	}
	if role, ok := strings.CutPrefix(key, "agents.profiles."); ok {
		if role, ok := strings.CutSuffix(role, ".model"); ok {
			return role + " model"
		}
	}
	_, tail, _ := strings.Cut(key, ".")
	return strings.ReplaceAll(tail, "_", " ")
}

// configLabels are the rows whose name is not their key. A `*_disabled` key
// is named for the feature it turns off, because a row reading `session
// summary · off` is read faster than one reading `summary disabled · true`.
var configLabels = map[string]string{
	"behavior.default_mode":                "permission mode",
	"behavior.max_tool_rounds":             "round limit",
	"behavior.context_max_tokens":          "context budget",
	"behavior.memory_disabled":             "memory",
	"behavior.provider_retries":            "retries per stall",
	"provider.default":                     "provider",
	"provider.api_key":                     "api key",
	"provider.api_key_env":                 "api key variable",
	"web.search_api_key_env":               "search api key variable",
	"provider.base_url":                    "base url",
	"provider.name":                        "display name",
	"agents.model":                         "sub-agent model",
	"summary.model":                        "summary model",
	"summary.disabled":                     "session summary",
	"summary.title":                        "session titles",
	"summary.intervene_cooldown_intervals": "steer cooldown",
	"summary.steer_target_chars":           "steer quotes at most",
	"lsp.disabled":                         "language servers",
	"mcp.disabled":                         "mcp servers",
	"web.allow_private":                    "network",
	"sandbox.profile":                      "sandbox",
	"appearance.mouse":                     "mouse reporting",
	"appearance.notify":                    "desktop notifications",
	"appearance.still":                     "motion stilled",
	"appearance.paste_lines":               "paste staged taller than",
	"appearance.paste_columns":             "paste staged wider than",
	"appearance.rail_width":                "inspector rail width",
	"appearance.full_rail":                 "every rail block",
	"history.retention_days":               "history retention",
	"chats.retention_days":                 "saved chat retention",
	"reports.retention_days":               "report retention",
	"observe.retention_days":               "record retention",
	"prompts.steer":                        "steer wording",
	"prompts.check_in":                     "check-in wording",
	"prompts.summary":                      "reading wording",
	"prompts.classifier":                   "classifier wording",
	"todo.commit":                          "backlog run commits",
}

// configShows are the rows whose value is read back in words rather than as
// the file holds it — a mode with its glyph, a negative that is not a bound,
// a `*_disabled` key named for its feature.
var configShows = map[string]func(string) (string, components.FieldTone, string){
	"behavior.default_mode": modeShow,
	// A negative here is the one number that is not a ceiling: it is how a
	// config file says what `--max-rounds 0` says on the command line.
	"behavior.max_tool_rounds": countShow("", "no bound — turns run until they are done"),
	"behavior.check_in_max_doublings": countShow(" doublings",
		"never — one interval from first round to last"),
	"summary.steer_target_chars": countShow(" characters",
		"the whole instruction, however long it was"),
	"appearance.paste_lines": countShow(" lines",
		"never on line count — a paste of any height types"),
	"appearance.paste_columns": countShow(" columns",
		"never on width — a line of any length types"),
	// Unset and zero are different answers on the retry bound, and zero is
	// the one worth reading back in words: a run that ends on the first rate
	// limit rather than waiting one out is a choice somebody made.
	"behavior.provider_retries": func(raw string) (string, components.FieldTone, string) {
		if raw == "0" {
			return "none — a request that failed is not asked again", components.ToneNeutral, ""
		}
		return raw + " attempts", components.ToneNeutral, ""
	},
	"behavior.safety_warnings": flagShow("a destructive command is approved like any other", components.ToneRisk),
	"appearance.mouse":         flagShow("the terminal keeps its native click-drag selection", components.ToneNeutral),
	"appearance.notify":        flagShow("a turn that stops while you are elsewhere waits silently", components.ToneNeutral),
	"appearance.window_title":  flagShow("the tab keeps whatever your terminal puts there", components.ToneNeutral),
	"appearance.still": func(raw string) (string, components.FieldTone, string) {
		if raw == "true" {
			return "on", components.ToneNeutral, "nothing moves unless something happened"
		}
		return "off", components.ToneNeutral, ""
	},
	"appearance.full_rail": func(raw string) (string, components.FieldTone, string) {
		if raw == "true" {
			return "on", components.ToneNeutral, "every block, always"
		}
		return "off", components.ToneNeutral, ""
	},
	"behavior.silent_mode":     offShow("generated commands print and nothing else"),
	"behavior.memory_disabled": offShow("nothing is remembered between sessions"),
	"summary.disabled":         offShow("no reading is taken and the rail draws no SUMMARY block"),
	"lsp.disabled":             offShow("no servers are started and the navigation tools are not registered"),
	"mcp.disabled":             offShow("no server is started and no MCP tool is registered"),
	"summary.title": func(raw string) (string, components.FieldTone, string) {
		if raw == "false" {
			return "off", components.ToneNeutral, "no session is asked for a title"
		}
		return "on", components.ToneNeutral, "an unnamed session is titled by the summary model after its first turn"
	},
	"web.allow_private": func(string) (string, components.FieldTone, string) {
		return "private hosts reachable", components.ToneOpen, "intranet and localhost fetches are allowed"
	},
	"sandbox.profile": func(raw string) (string, components.FieldTone, string) {
		if raw == "workspace-netless" {
			return "⛨ " + raw, components.ToneSafe, "no network inside containment"
		}
		return "⛨ " + raw, components.ToneNeutral, ""
	},
}

// configFallbacks are the rows that say their default differently from the
// reference: a glyph in front of it, or the feature named rather than the
// key, so `session summary · on` is what an unset `summary.disabled` reads as.
var configFallbacks = map[string]string{
	"behavior.default_mode":    "⏸ manual",
	"behavior.silent_mode":     "off",
	"behavior.memory_disabled": "on",
	"appearance.still":         "off",
	"appearance.full_rail":     "off",
	"summary.disabled":         "on",
	"lsp.disabled":             "on",
	"mcp.disabled":             "on",
	"sandbox.profile":          "⛨ workspace",
	"web.allow_private":        "public hosts only",
}

// configOptions are the rows whose answers are a catalog or a sentence rather
// than the bare words the kind implies: a model list the provider knows, a
// pair of booleans each saying what it costs.
var configOptions = map[string]func(config.Config) []components.SelectOption{
	"provider.default": func(config.Config) []components.SelectOption {
		names := llm.Available()
		sort.Strings(names)
		opts := make([]components.SelectOption, 0, len(names))
		for _, name := range names {
			opt := components.SelectOption{Label: name}
			if d := llm.Defaults(name); d.Model != "" {
				opt.Desc = "default model " + d.Model
			}
			opts = append(opts, opt)
		}
		return opts
	},
	"provider.model":            modelOptions,
	"provider.cheap_model":      modelOptions,
	"summary.model":             modelOptions,
	"behavior.classifier_model": modelOptions,
	"provider.reasoning": func(config.Config) []components.SelectOption {
		opts := make([]components.SelectOption, 0, len(effort.Cycle()))
		for _, e := range effort.Cycle() {
			opts = append(opts, components.SelectOption{Label: e.String(), Desc: e.Describe()})
		}
		return opts
	},
	"provider.cache_ttl": func(config.Config) []components.SelectOption {
		opts := make([]components.SelectOption, 0, len(cache.TTLCycle()))
		for _, ttl := range cache.TTLCycle() {
			opts = append(opts, components.SelectOption{Label: string(ttl), Desc: ttl.Describe()})
		}
		return opts
	},
	"behavior.default_mode": func(config.Config) []components.SelectOption {
		opts := make([]components.SelectOption, 0, 4)
		for _, mode := range permission.DefaultCycle() {
			opts = append(opts, components.SelectOption{Label: mode.String(), Desc: mode.Describe()})
		}
		return opts
	},
	"agents.model": func(c config.Config) []components.SelectOption {
		opts := []components.SelectOption{
			{Label: config.InheritModel, Desc: "children run the session's own model"},
		}
		return append(opts, modelOptions(c)...)
	},
	"behavior.safety_warnings": func(config.Config) []components.SelectOption {
		return boolOptions("a destructive command says so before it is approved",
			"a destructive command is approved like any other")
	},
	"behavior.silent_mode": func(config.Config) []components.SelectOption {
		return boolOptions("generated commands print and nothing else", "the full UI")
	},
	"summary.disabled": func(config.Config) []components.SelectOption {
		return boolOptions("no reading is taken and no requests are made",
			"a reading every few tool rounds, drawn in the inspector rail")
	},
	"summary.title": func(config.Config) []components.SelectOption {
		return boolOptions("an unnamed session is titled after its first turn (on the summary model, or the session's own)",
			"no session is asked for a title")
	},
	"behavior.tree_check": func(config.Config) []components.SelectOption {
		return boolOptions("a turn is told when the tree moved in a way its own edits do not explain",
			"the tree is surveyed once, at session start, and never again")
	},
	"todo.commit": func(config.Config) []components.SelectOption {
		return boolOptions("a run that verifies and reviews ends in a commit, and a directory with no repository refuses the run",
			"a run ends after the review and leaves the change in the working tree")
	},
	"web.allow_private": func(config.Config) []components.SelectOption {
		return boolOptions("intranet and localhost fetches are allowed",
			"private, loopback and metadata addresses are refused")
	},
	"behavior.memory_disabled": func(config.Config) []components.SelectOption {
		return boolOptions("nothing is remembered between sessions",
			"memories are injected into the system prompt")
	},
	"appearance.mouse": func(config.Config) []components.SelectOption {
		return boolOptions("the wheel scrolls the transcript and shhh selects text itself",
			"the terminal keeps native click-drag selection; navigation is keyboard only")
	},
	"appearance.notify": func(config.Config) []components.SelectOption {
		return boolOptions("a turn that stops while the window is not in front raises one notification",
			"a turn that stops while you are elsewhere waits silently")
	},
	"appearance.still": func(config.Config) []components.SelectOption {
		return boolOptions("nothing moves unless something happened: a spinner is one mark beside its word, a clock is redrawn every ten seconds",
			"spinners turn, labels arrive and counters climb")
	},
	"appearance.full_rail": func(config.Config) []components.SelectOption {
		return boolOptions("every block, always: the summary, the turn, the calls, the tools, the context and the spend",
			"the map and one line of context and spend; a block appears while it has something to say")
	},
	"appearance.window_title": func(config.Config) []components.SelectOption {
		return boolOptions("the terminal's tab says the command, the directory and a waiting decision",
			"the tab keeps whatever your terminal puts there")
	},
	"sandbox.profile": func(config.Config) []components.SelectOption {
		return []components.SelectOption{
			{Label: "workspace", Desc: "the workspace is writable, the network is not touched"},
			{Label: "workspace-netless", Desc: "the same, with the network closed"},
		}
	},
	// The offered numbers are the two ends of the range: a rail is set to fit
	// a pane somebody chose the size of, and the ends are what they are
	// choosing between.
	"appearance.rail_width": func(config.Config) []components.SelectOption {
		return []components.SelectOption{
			{Label: components.RailWidthAuto, Desc: "the rail widens with the terminal"},
			{Label: strconv.Itoa(components.InspectorWidth), Desc: "the narrowest rail — the most transcript"},
			{Label: strconv.Itoa(components.InspectorMaxWidth), Desc: "the widest rail a terminal has room for"},
		}
	},
}

// configSettings is every row the screen draws, in the order and the groups
// the file itself uses. It is the settings table with the screen's own
// wording attached, which is why a key that lands in the table lands here.
func configSettings(cfgs ...config.Config) []configSetting {
	entries := configEntries(cfgs...)
	out := make([]configSetting, 0, len(entries))
	for _, s := range entries {
		row := configSetting{Setting: s, label: configLabel(s.Key), fallback: configFallbacks[s.Key]}
		row.show = configShows[s.Key]
		row.options = configOptions[s.Key]
		if row.options == nil && strings.HasPrefix(s.Key, "agents.profiles.") {
			row.options = roleModelOptions
		}
		out = append(out, row)
	}
	return out
}

// shortPath writes a path under the home directory as ~/… , which is how
// every other surface in the product states one.
func shortPath(path string) string { return report.ShortPath(path) }

// configWriter persists one config key from an interactive session (/model
// default, /model agents, /reasoning, the /ui toggles). It edits the file's
// text for that key alone, so an edit made elsewhere since the session
// started is not clobbered by this session's stale copy.
func configWriter(proj config.Project) func(key, value string) error {
	return func(key, value string) error {
		_, err := writeConfigEdits(proj, config.WritePath(), config.Edit{Key: key, Value: value})
		return err
	}
}

// writeFileName is the global settings file as a receipt names it.
func writeFileName() string { return shortPath(config.WritePath()) }
