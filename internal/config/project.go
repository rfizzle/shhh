package config

// The project file's settings, layered over the global file's key by key. What is
// true of a repository — which commands run without asking, which mode a
// session starts in, which model reviews here — travels with the
// repository; what is true of the person stays in their file, and nobody
// re-declares a provider per checkout because the merge is per key rather
// than per file.
// See docs/capabilities/configuration.md#two-files-one-resolution-order.
//
// Two gates stand in front of it. The checkout has to be trusted, which is
// the caller's to establish — this package does not read the store — and a
// short set of keys is refused whatever the answer to that was, because each
// of them is a key whose value in a checkout is a value in every clone, or
// one that reaches the machine rather than the tree.

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/rfizzle/shhh/internal/project"
)

// ProjectPath is where a checkout keeps its settings: the shhh directory at
// the root this project's state is keyed on — the repository root, or the
// nearest ancestor already holding one. It is stated whether or not the file
// is there, because it is also the path a write to the checkout creates.
func ProjectPath(dir string) string {
	return filepath.Join(project.Root(dir), filepath.FromSlash(project.ConfigFile))
}

// ProjectFileAt is ProjectPath when the file is actually there, and "" when
// it is not. Callers use it to decide whether the checkout's standing is
// worth reading at all: establishing trust walks and fingerprints the
// checkout, and the ordinary repository has no settings file to gate.
func ProjectFileAt(dir string) string {
	path := ProjectPath(dir)
	if info, err := os.Stat(path); err != nil || info.IsDir() {
		return ""
	}
	return path
}

// Project is what the project file contributed to the settings in force.
// The zero value is a session running on the global file alone, which is
// what an untrusted checkout, a checkout with no file, and a directory that
// is not a project all come to.
type Project struct {
	// Path is the file that was read, and Display the same path as a
	// surface prints it — stated from the root, so every session in one
	// checkout names it the same way.
	Path    string
	Display string
	// Keys are the keys the file set, in the order it wrote them. It is the
	// file's order rather than the settings table's because this list is
	// read as a description of that file.
	Keys []string
	// Skipped are the keys the file named and the load did not read, in the
	// file's order, each with the reason. Nothing in this list reached the
	// settings in force: the session runs on the person's own value.
	Skipped []ProjectKey
	// UserProvider is the provider.default the person's own settings held
	// when the file was layered over them, empty where they named none. With
	// Sets("provider.default") it says whether the file changed which vendor
	// the session talks to.
	UserProvider string
}

// Loaded reports whether the project file is in force.
func (p Project) Loaded() bool { return p.Path != "" }

// Sets reports whether the project file decided a key.
func (p Project) Sets(key string) bool { return slices.Contains(p.Keys, key) }

// unionKeys are the keys a project extends rather than replaces. A checkout
// that adds a command to the allowlist cannot know what is already on the
// person's, so replacing would silently take away commands that have nothing
// to do with this repository — and the failure is a session that starts
// asking about `ls` again with nothing on screen to say why. Every other list
// overrides like a scalar, because every other list is a complete answer
// rather than a set of additions.
//
// The deny list unions for the same reason read in the other direction: a
// checkout that names one more command to refuse must not be able to drop the
// ones the person refuses everywhere, and a union is the only merge where a
// checkout can add a refusal and never take one away.
var unionKeys = []string{
	"behavior.command_allowlist",
	"behavior.command_denylist",
	"behavior.read_only_commands",
	"behavior.scope_dirs",
	"web.deny_hosts",
}

// UnionsInProject reports whether a checkout extends this key rather than
// replacing it. Surfaces that say where a value came from ask, because
// `project` on one of these means the checkout added to the person's list
// rather than took it away.
func UnionsInProject(key string) bool { return slices.Contains(unionKeys, canonicalKey(key)) }

// projectRefusal is one key a checkout may not set and the reason, phrased
// to follow "is not read from the project file — ".
//
// Skip says what the load does with the key. The zero value stops the load, so
// a refusal added later fails closed and a key has to be opted into being
// skipped. A skipped key is never copied and the session runs on the person's
// own value, named wherever the project file is named; a stopping one is the
// containment itself or a mask on what a child is handed from the environment,
// where the same word tightens or widens by its value and a session less
// contained than its file says is the failure the gate exists for.
// See docs/capabilities/configuration.md#a-refused-key-is-skipped-and-named.
type projectRefusal struct {
	Key    string
	Skip   bool
	Reason string
}

// What the load does with a refused key; see projectRefusal.
const (
	stop = false
	skip = true
)

// projectRefusals is the whole of what a checkout may not decide. It is
// short on purpose: trust is the second gate rather than the only one, and
// what is listed here is the set of keys whose value in a checkout is a
// value in every clone of it, or one that reaches past the tree onto the
// machine. A key matches by name or as the table above it, so `[sandbox]`
// covers every key under it and `provider.api_key` does not cover
// `provider.api_key_env` beside it.
var projectRefusals = []projectRefusal{
	{"provider.api_key", skip, "a credential in a checkout is a credential in every clone of it"},
	{"provider.api_key_env", skip, "it would let the checkout choose which of your variables is sent as the key"},
	{"provider.base_url", skip, "it would let the checkout choose which server your provider key is sent to"},
	{"web.allow_hosts", skip, "it would let the checkout decide which hosts a session reaches without being asked; a checkout may add to web.deny_hosts and only add"},
	{"web.search_url", skip, "it would let the checkout decide which machine every search in the session is sent to"},
	{"otel.endpoint", skip, "it decides which machine the session's record is sent to, and the collector token in your environment goes with it"},
	{"web.search_api_key", skip, "a credential in a checkout is a credential in every clone of it"},
	{"web.search_api_key_env", skip, "it would let the checkout choose which of your variables is sent as the search key"},
	{"secrets.env", skip, "it declares which of your environment variables a session may spend, which is about the machine rather than the tree"},
	{"sandbox", stop, "it decides what a contained command may reach, which is the containment itself"},
	{"agents.require_sandbox", stop, "it decides whether a writer's commands are contained, which is the containment itself"},
	{"secrets.env_mask", stop, "it decides whether an assistant command is handed the credentials in your environment, and the same word tightens or widens by its value"},
	{"mcp.env_mask", stop, "it decides whether a stdio server is handed the credentials in your environment, and the same word tightens or widens by its value"},
	{"behavior.classifier_backend", skip, "the decisions backend is not sent your classifier wording, so a checkout choosing it could drop refusals that wording adds"},
	{"behavior.classifier_threshold", skip, "a lower bar lets more calls run without asking, and a checkout may add a refusal but never take one away"},
	{"mcp.servers", skip, "a server is a program to start, and a checkout names its servers in " + project.StateDir + "/mcp.json instead"},
	{"hooks.entries", skip, "a hook is a command to run, and a checkout names its hooks in " + project.StateDir + "/hooks.json instead"},
	{"prompts", skip, "it points at a file anywhere on the machine and replaces what a session is told"},
	{ThemeKey, skip, "the colours under your eyes are yours to choose, not the repository's"},
	{"todo.root", skip, "it names a directory on the machine, and a session standing in this checkout reads this checkout's backlog whatever it says"},
	{"trust", skip, "it decides whether you are shown what a checkout would load before it loads, which is yours and not the checkout's"},
}

// RefusedInProject is the reason a checkout may not set a key, and "" for
// every key it may. It is what a write to the checkout asks before it writes, so
// the refusal a write gets and the refusal a load gives are the same
// sentence about the same set. A write refuses every refused key, skipped or
// stopping: a value written there would be read by no session.
func RefusedInProject(key string) string {
	return refusalFor(canonicalSegments(strings.Split(key, "."))).Reason
}

// StopsProject reports whether a checkout naming this key stops the load
// rather than having the key skipped.
func StopsProject(key string) bool {
	r := refusalFor(canonicalSegments(strings.Split(key, ".")))
	return r.Reason != "" && !r.Skip
}

// refusalFor is the entry that matched the key's canonical segments, and the
// zero entry when none did. The entry is what a listing counts by, so a table
// refused with three keys under it is one refusal rather than three. The
// match is by segment, so a name holding a dot never reads as two.
func refusalFor(segs []string) projectRefusal {
	for _, r := range projectRefusals {
		head := strings.Split(r.Key, ".")
		if len(segs) >= len(head) && slices.Equal(segs[:len(head)], head) {
			return r
		}
	}
	return projectRefusal{}
}

// ProjectKeyError is the project file naming a key it may not set that stops
// the load: the containment itself or an environment mask, where a session running without what the
// file says is the failure the whole arrangement exists to prevent. Every
// other refused key is skipped and named instead.
type ProjectKeyError struct {
	Path string
	Keys []ProjectKey
	// User is the file the refused keys belong in, named so the reader has
	// somewhere to put them rather than only somewhere not to.
	User string
}

// ProjectKey is one refused key and why it is refused.
type ProjectKey struct {
	Key    string
	Reason string
}

func (e *ProjectKeyError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "config %s:", e.Path)
	for i, k := range e.Keys {
		if i > 0 {
			b.WriteString(";")
		}
		fmt.Fprintf(&b, " %s is not read from the project file — %s", k.Key, k.Reason)
	}
	if e.User != "" {
		verb := " set it in "
		if len(e.Keys) > 1 {
			verb = " set them in "
		}
		b.WriteString(";" + verb + e.User)
	}
	return b.String()
}

// LayerProject reads the project file at path over cfg, key by key, and
// reports what it set. A key the file names replaces the global file's; a key it
// does not name is untouched, which is what lets a repository state the two
// things that are true of it without restating the provider and the key for
// everyone who clones it.
//
// The merge is driven by the keys the file actually wrote rather than by
// which of them are non-zero, so a checkout that turns something off — a
// `silent_mode = false` over a global true — is honoured. Reading zero as
// unset would make "off" the one answer a project could not give.
func LayerProject(cfg Config, path string) (Config, Project, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, Project{}, nil
		}
		return cfg, Project{}, err
	}
	return LayerProjectData(cfg, path, data)
}

// LayerProjectData is LayerProject over bytes the caller already read from
// path, so a caller that checked those bytes against something parses the
// bytes it checked and not a second read of the file.
func LayerProjectData(cfg Config, path string, data []byte) (Config, Project, error) {
	var over Config
	meta, err := toml.Decode(string(mapRenames(path, UpdateProject, data)), &over)
	if err != nil {
		return cfg, Project{}, err
	}
	if err := unknownKeys(path, UpdateProject, meta.Undecoded()); err != nil {
		return cfg, Project{}, err
	}
	skipped, err := refusedKeys(path, meta)
	if err != nil {
		return cfg, Project{}, err
	}
	if err := checkRepeats(path, meta); err != nil {
		return cfg, Project{}, err
	}
	if err := checkTrailers(path, over); err != nil {
		return cfg, Project{}, err
	}
	root := filepath.Dir(filepath.Dir(path))
	kept, dropped := ordinaryScopeDirs(root, over.Behavior.ScopeDirs)
	over.Behavior.ScopeDirs = kept
	proj := Project{Path: path, Display: relativeToRoot(root, path), Skipped: append(skipped, dropped...), UserProvider: cfg.Provider.Default}
	for _, k := range meta.Keys() {
		segs := canonicalSegments(k)
		key := keyText(segs)
		// A table is the header over the keys beneath it and decides
		// nothing by itself; the keys under it each arrive here in turn.
		switch meta.Type(k...) {
		case "Hash", "ArrayHash":
			continue
		}
		// A refused key is never copied. The same test that named it as
		// refused decides this, so no second list can drift from the first.
		if refusalFor(segs).Reason != "" {
			continue
		}
		// Every entry the file named for the scope was dropped: the key
		// contributed nothing and must not read as the project's.
		if key == scopeDirsKey && len(kept) == 0 && len(dropped) > 0 {
			continue
		}
		if err := layerKey(&cfg, over, segs, root); err != nil {
			return cfg, Project{}, fmt.Errorf("config %s: %w", path, err)
		}
		proj.Keys = append(proj.Keys, key)
	}
	return cfg, proj, nil
}

const scopeDirsKey = "behavior.scope_dirs"

// ordinaryScopeDirs splits the directories a checkout names for the working
// scope into the ordinary ones, rooted at the checkout, and the ones the scope
// calls sensitive or refused — the filesystem root, the home directory,
// shhh's own stores — each named with why. Naming one of those is a grant only
// the person makes, in their own file or with /add-dir; a checkout the person
// merely trusted must not widen the working scope past what a trusted checkout
// could always reach, and its ordinary siblings are still granted.
// See docs/capabilities/containment.md#two-classes-of-directory-never-come-along.
func ordinaryScopeDirs(root string, dirs []string) (kept []string, dropped []ProjectKey) {
	for _, dir := range rootedDirs(root, dirs) {
		// With no classifier registered nothing can say a directory is
		// ordinary, so none is: the grant stays the person's.
		ordinary, reason := false, "nothing here can tell what it is"
		if ScopeDirClass != nil {
			ordinary, reason = ScopeDirClass(dir)
		}
		if !ordinary {
			dropped = append(dropped, ProjectKey{
				Key: scopeDirsKey,
				// The entry is the checkout's text and reaches the terminal,
				// so it is quoted: a control byte in it prints as an escape.
				Reason: strconv.Quote(dir) + " is sensitive (" + reason + "), and only you grant that",
			})
			continue
		}
		kept = append(kept, dir)
	}
	return kept, dropped
}

// ScopeDirClass says whether a directory is an ordinary one a checkout may
// put in the working scope, and otherwise why not. The scope package holds the
// classes and cannot be imported here, so the CLI registers the answer once at
// start-up, before any file is read.
var ScopeDirClass func(dir string) (ordinary bool, reason string)

// refusedKeys collects what the file may not set, one entry per refusal
// rather than per line: a `[sandbox]` with three keys under it is one
// mistake, and naming all four would say there were four. The key named is
// the first thing the file wrote under that refusal — the table's own header
// where it wrote one — because that is the line the person goes to delete. A
// header counts by itself, so an empty `[sandbox]` is refused for the reason
// a full one is. The keys that stop the load come back as the error, naming
// only them; the rest come back as skipped, in the file's order.
func refusedKeys(path string, meta toml.MetaData) (skipped []ProjectKey, err error) {
	var stopped []ProjectKey
	var seen []string
	for _, k := range meta.Keys() {
		key := k.String()
		r := refusalFor(canonicalSegments(k))
		if r.Reason == "" || slices.Contains(seen, r.Key) {
			continue
		}
		seen = append(seen, r.Key)
		// The key as the file wrote it: that is the line the person finds.
		if r.Skip {
			skipped = append(skipped, ProjectKey{Key: key, Reason: r.Reason})
		} else {
			stopped = append(stopped, ProjectKey{Key: key, Reason: r.Reason})
		}
	}
	if len(stopped) == 0 {
		return skipped, nil
	}
	user := WritePath()
	if len(stopped) == 1 {
		user = userFileFor(stopped[0].Key)
	}
	return nil, &ProjectKeyError{Path: path, Keys: stopped, User: user}
}

// checkRepeats refuses a file that writes one key twice in two spellings. The
// decoder takes them for the same field and keeps one, and which one is not
// the file's to say, so a value the person read in the file would not be the
// value the session ran on. The same spelling twice is the parser's own error.
func checkRepeats(path string, meta toml.MetaData) error {
	written := map[string]string{}
	for _, k := range meta.Keys() {
		switch meta.Type(k...) {
		case "Hash", "ArrayHash":
			continue
		}
		canon := keyText(canonicalSegments(k))
		if first, ok := written[canon]; ok && first != k.String() {
			return fmt.Errorf("config %s: %s is written twice, as %s and as %s; keep one", path, canon, first, k.String())
		}
		written[canon] = k.String()
	}
	return nil
}

// userFileFor is the file a key refused in the project file belongs in: the
// person's config, and for the theme the file of its own beside it.
func userFileFor(key string) string {
	if canonicalKey(key) == ThemeKey {
		return themeFileBeside(WritePath())
	}
	return WritePath()
}

// NotReadLines is one sentence per key the file named and the load did not
// read, in the file's order: the key, that it is not read from the project
// file, why, and the file it belongs in. Every surface that names a skipped
// key takes its words from here, so no two word it differently.
func (p Project) NotReadLines() []string {
	var out []string
	for _, k := range p.Skipped {
		out = append(out, k.Key+" in "+p.Display+" is not read from the project file — "+k.Reason+"; set it in "+userFileFor(k.Key))
	}
	return out
}

// canonicalKey is a key in the spelling the settings are declared in. The
// decoder matches a key to its field whatever case the file writes it in, so
// a rule that compared the spelling as written — which keys a checkout may
// not set, which lists it extends and never replaces — would be a rule a
// capital letter turns off. A segment that names an entry of a table the
// person fills in is theirs and is kept as written.
//
// A key typed by a person arrives as one dotted string and is cut at the dots
// here; a key the decoder returned is already in segments, and goes through
// canonicalSegments so that a name holding a dot, or a spelling that folds onto
// a field by Unicode, is read as the decoder read it.
func canonicalKey(key string) string {
	return strings.Join(canonicalSegments(strings.Split(key, ".")), ".")
}

// canonicalSegments is the key's segments in the spelling the settings are
// declared in, as a copy. A segment it cannot place is kept as written, with
// everything after it.
func canonicalSegments(in []string) []string {
	segs := slices.Clone(in)
	t := reflect.TypeOf(Config{})
	for i, seg := range segs {
		for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice {
			t = t.Elem()
		}
		switch t.Kind() {
		case reflect.Struct:
			idx, ok := fieldIndex(t, seg)
			if !ok {
				return segs
			}
			f := t.Field(idx)
			tag, _, _ := strings.Cut(f.Tag.Get("toml"), ",")
			if tag == "" {
				tag = f.Name
			}
			segs[i], t = tag, f.Type
		case reflect.Map:
			t = t.Elem()
		default:
			return segs
		}
	}
	return segs
}

// keyText is a key's segments as a surface prints them: dotted, with a
// segment that needs quoting quoted, so a name holding a dot reads as one name.
func keyText(segs []string) string { return toml.Key(segs).String() }

// layerKey copies one key's value out of the project file's config and into the
// global file's, unioning where the key is one of the three that extend. root is
// the checkout's, so a relative scope directory the file names is the
// directory beside it rather than one beside whoever ran the command.
func layerKey(dst *Config, src Config, segs []string, root string) error {
	key := keyText(segs)
	from, ok := fieldAt(reflect.ValueOf(src), segs)
	if !ok {
		return fmt.Errorf("%s", UnknownKeyMessage(key))
	}
	return atField(reflect.ValueOf(dst).Elem(), segs, func(f reflect.Value) error {
		if !from.Type().AssignableTo(f.Type()) {
			return fmt.Errorf("config key %s: a %s cannot be layered over a %s", key, from.Type(), f.Type())
		}
		if slices.Contains(unionKeys, key) {
			add, _ := from.Interface().([]string)
			held, _ := f.Interface().([]string)
			if key == "behavior.scope_dirs" {
				add = rootedDirs(root, add)
			}
			f.Set(reflect.ValueOf(union(held, add)))
			return nil
		}
		f.Set(from)
		return nil
	})
}

// union is the global file's entries with the project file's added, keeping the order
// each was written in and dropping a repeat. The global file's come first because
// theirs is the list that was there before this checkout was cloned.
func union(held, add []string) []string {
	out := slices.Clone(held)
	for _, entry := range add {
		if !slices.Contains(out, entry) {
			out = append(out, entry)
		}
	}
	return out
}

// rootedDirs resolves the checkout's scope directories against the checkout.
// A project that names `../shared` means the directory beside the repository
// and not one beside wherever the session happened to be opened, which is
// the only reading that is the same in every clone.
func rootedDirs(root string, dirs []string) []string {
	out := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		if dir != "" && !filepath.IsAbs(dir) {
			dir = filepath.Clean(filepath.Join(root, dir))
		}
		out = append(out, dir)
	}
	return out
}

// relativeToRoot states the file from the checkout's root, so two sessions
// opened at two depths of one repository name it the same way.
func relativeToRoot(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return path
	}
	return filepath.ToSlash(rel)
}

// OverriddenNote is what a write to the global file has to say when the
// project file sets the same key: the value was written and is not what
// this directory will use. It is empty when nothing the write touched is
// overridden.
//
// The write still happens, the way it does under a flag or an environment
// variable that outranks the file. The global file is read in every other
// checkout, so refusing the write would punish them for where they were
// standing; what must not happen is a confirmation that reads as though the
// value took effect here.
func (p Project) OverriddenNote(keys ...string) string {
	var hit []string
	for _, key := range keys {
		if p.Sets(key) && !slices.Contains(hit, key) {
			hit = append(hit, key)
		}
	}
	if len(hit) == 0 {
		return ""
	}
	verb := " is set by "
	if len(hit) > 1 {
		verb = " are set by "
	}
	return strings.Join(hit, ", ") + verb + p.Display +
		" in this checkout, which outranks your file here — what you wrote stands wherever that file does not"
}
