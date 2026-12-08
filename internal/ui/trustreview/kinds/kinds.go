// Package kinds reads what each kind of file trust covers declares, from
// bytes the caller already read: the trust review's per-kind readers.
//
// Where the loader's own parser takes bytes (the suites, the toolchain, an
// agent profile) it is the one used, so a file the review says will not parse
// is one the session would refuse. Where the loader reads the file itself
// (the hooks and server lists, a skill's frontmatter, a backlog profile) the
// shape is decoded here from the caller's bytes rather than the file read a
// second time. Nothing here starts a process, opens a connection or reads a
// file.
//
// The text an entry carries is the checkout's, raw: the caller sanitises it
// before it reaches a terminal
// (docs/interface/surfaces.md#the-trust-review).
package kinds

import (
	"encoding/json"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/hook"
	"github.com/rfizzle/shhh/internal/mcp"
	"github.com/rfizzle/shhh/internal/project"
	"github.com/rfizzle/shhh/internal/quality"
	"github.com/rfizzle/shhh/internal/trust"
)

// Entry is one thing a file declares.
type Entry struct {
	Text string
	// Runs marks an entry that starts a program, Remote one that reaches a
	// server.
	Runs, Remote bool
	// Detail is the entry's further lines, for a file opened.
	Detail []string
	// Note is a warning the entry carries wherever it is drawn: that what
	// it runs is a file trust does not cover.
	Note string
	// Commands is how many command lines the entry runs: one for a hook, an
	// install line or a step, a suite's checks for a suite. The review's
	// summary says what a kind runs from it.
	Commands int
	// Key marks a settings key, which the summary counts.
	Key bool
	// Warns says the entry's own text is a warning: a settings key the
	// checkout may not set, or a settings file that loads nothing.
	Warns bool
}

// Read is what the file at rel, of kind, declares, read from data; was is
// the kept copy of what was accepted, and nil where none was kept. Withhold
// says the file can hold values (a server's env, a secret setting) a
// reviewer is shown by name only, so its raw bytes are not to be shown. A
// file of a kind with nothing to summarise (a script beside a skill) has no
// entries and no error.
func Read(kind trust.Kind, rel string, data, was []byte, refused ...trust.Kind) (entries []Entry, withhold bool, err error) {
	switch kind {
	case trust.KindHooks:
		entries, err = hookEntries(data)
	case trust.KindServers:
		withhold = true
		entries, err = serverEntries(data)
	case trust.KindGate:
		entries, err = suiteEntries(data)
	case trust.KindToolchain:
		entries, err = toolchainEntries(data)
	case trust.KindSettings:
		withhold = true
		entries, err = settingEntries(data, was)
	case trust.KindAgents:
		if strings.HasSuffix(rel, ".toml") {
			entries, err = profileEntries(rel, data, refused)
		}
	case trust.KindSkills:
		if path.Base(rel) == "SKILL.md" {
			entries, err = skillEntries(data)
		}
	case trust.KindPrompts:
		entries = []Entry{{Text: "wording " + strings.TrimSuffix(path.Base(rel), path.Ext(rel))}}
	case trust.KindProfile:
		if path.Base(rel) == "profile.toml" {
			entries, err = backlogEntries(data)
		}
	}
	if err != nil {
		return nil, withhold, err
	}
	return entries, withhold, nil
}

// hookEntries are a hooks file's hooks: each runs its command on its event.
func hookEntries(data []byte) ([]Entry, error) {
	var file struct {
		Hooks map[string]hook.Entry `json:"hooks"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, err
	}
	var out []Entry
	for _, name := range sortedKeys(file.Hooks) {
		h := file.Hooks[name]
		on := h.Event
		if h.Matcher != "" {
			on += " [" + h.Matcher + "]"
		}
		e := Entry{Text: name + " · " + on + " → " + command(h.Command), Runs: true, Note: noteFor(h.Command), Commands: 1}
		if h.Timeout > 0 {
			e.Detail = []string{"timeout " + strconv.Itoa(h.Timeout) + "s"}
		}
		out = append(out, e)
	}
	return out, nil
}

// serverEntries are a server list's servers, the ones that start a program
// first. The values of env and headers are never read into an entry: they
// are where a token is written, and the names say what the server is given.
func serverEntries(data []byte) ([]Entry, error) {
	var file struct {
		Servers map[string]struct {
			Type, Transport, Command, URL string
			Args                          []string
			Env, Headers                  map[string]json.RawMessage
			Tools                         []string
			ReadOnly                      bool `json:"readOnly"`
			ReadOnly2                     bool `json:"read_only"`
			Disabled                      bool
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, err
	}
	var out []Entry
	for _, name := range sortedKeys(file.Servers) {
		s := file.Servers[name]
		kind := s.Type
		if kind == "" {
			kind = s.Transport
		}
		e := Entry{}
		if mcp.TransportFor(kind, s.Command, s.URL) == mcp.TransportStdio {
			e.Runs = true
			e.Text, e.Note = name+" · stdio "+argv(s.Command, s.Args), noteFor(s.Command)
		} else {
			e.Remote = true
			e.Text = name + " · http " + maskURL(s.URL)
		}
		if len(s.Env) > 0 {
			e.Text += " · env: " + strings.Join(sortedKeys(s.Env), ", ")
		}
		if len(s.Headers) > 0 {
			e.Detail = append(e.Detail, "headers: "+strings.Join(sortedKeys(s.Headers), ", "))
		}
		if len(s.Tools) > 0 {
			e.Detail = append(e.Detail, "tools: "+strings.Join(s.Tools, ", "))
		}
		if s.ReadOnly || s.ReadOnly2 {
			e.Detail = append(e.Detail, "read-only: ignored in a checkout's file")
		}
		if s.Disabled {
			e.Detail = append(e.Detail, "disabled")
		}
		out = append(out, e)
	}
	slices.SortStableFunc(out, func(a, b Entry) int { return boolOrder(a.Runs, b.Runs) })
	return out, nil
}

// suiteEntries are the quality suites, a suite per entry with its checks in
// the detail, and the generators, which run as well.
func suiteEntries(data []byte) ([]Entry, error) {
	cfg, err := quality.Parse(data)
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, name := range cfg.SuiteNames() {
		s := cfg.Suites[name]
		text := name + " · " + plural(len(s.Checks), "check")
		if len(s.Checks) > 0 {
			text += " · " + s.Checks[0].Exe
		}
		e := Entry{Text: text, Runs: len(s.Checks) > 0, Commands: len(s.Checks)}
		for _, c := range s.Checks {
			if e.Note == "" {
				e.Note = noteFor(c.Exe)
			}
			e.Detail = append(e.Detail, c.Name+": "+argv(c.Exe, c.Args))
		}
		var flags []string
		if s.TimeoutSeconds > 0 {
			flags = append(flags, "timeout "+strconv.Itoa(s.TimeoutSeconds)+"s")
		}
		if s.AllowWrite {
			flags = append(flags, "allow_write")
		}
		if s.RequireContainment {
			flags = append(flags, "require_containment")
		}
		if len(flags) > 0 {
			e.Detail = append(e.Detail, strings.Join(flags, " · "))
		}
		out = append(out, e)
	}
	for _, g := range cfg.Generated {
		out = append(out, Entry{Runs: true, Text: "generated " + strings.Join(g.Paths, ", ") + " ← " + argv(g.Exe, g.Args), Note: noteFor(g.Exe), Commands: 1})
	}
	return out, nil
}

// toolchainEntries are the install lines, each a command run to prepare the
// place a session's commands run in, then what they may reach.
func toolchainEntries(data []byte) ([]Entry, error) {
	tc, err := project.ParseToolchain(data)
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, line := range tc.Install {
		out = append(out, Entry{Text: "install " + command(line), Runs: true, Note: noteFor(line), Commands: 1})
	}
	for _, l := range []struct {
		label string
		items []string
	}{{"hosts", tc.Hosts}, {"packages", tc.Packages}, {"check", tc.Check}} {
		if len(l.items) > 0 {
			out = append(out, Entry{Text: l.label + ": " + strings.Join(l.items, ", ")})
		}
	}
	return out, nil
}

// promptFileCovered says whether a profile's prompt_file lies inside a
// covered path, judged on the words alone: promptFile is the path the loader
// resolved against the profile's directory, so a relative one is stated from
// the checkout, and an absolute one is never taken for covered. The session's
// loader does the real judging, through every link, so a file this calls
// covered can still be refused there, and one it calls outside never loads.
// A path in a kind the reading refuses is outside: what is there was not all
// digested.
// See docs/capabilities/subagents.md#a-profile-is-a-file.
func promptFileCovered(promptFile string, refused []trust.Kind) string {
	if !path.IsAbs(promptFile) {
		p := path.Clean(filepath.ToSlash(promptFile))
		var t trust.Trust
		for _, k := range refused {
			t.Refusals = append(t.Refusals, trust.Refusal{Kind: k})
		}
		for _, c := range trust.ResourceNames() {
			if (p == c || strings.HasPrefix(p, c+"/")) && !t.RefusesPath(c) {
				return "inside " + c + ", covered"
			}
		}
	}
	return "resolves outside what trust covers: the profile will not load"
}

// profileEntries is one agent profile, through the loader's own parser. A
// prompt_file is not read: it is another file whose text becomes the agent's
// instructions, so it is named and said whether trust covers it.
func profileEntries(rel string, data []byte, refused []trust.Kind) ([]Entry, error) {
	var promptFile string
	def, err := config.ReadAgentFile(rel, data, func(p string) ([]byte, error) {
		promptFile = p
		return []byte("read from " + p + " when the profile loads"), nil
	})
	if err != nil {
		return nil, err
	}
	model := def.Model
	if model == "" {
		model = "inherit"
	}
	e := Entry{Text: def.Name + " · " + model + " · " + joinOr(def.Permissions, "read") + " · " + joinOr(def.Tools, "every tool")}
	for _, d := range [][2]string{
		{"description", def.Description}, {"reasoning", def.Reasoning}, {"mode", def.Mode},
		{"deny", strings.Join(def.Deny, ", ")}, {"intent", def.Intent},
	} {
		if d[1] != "" {
			e.Detail = append(e.Detail, d[0]+": "+d[1])
		}
	}
	if promptFile != "" {
		e.Detail = append(e.Detail, "prompt_file: "+promptFile+" · "+promptFileCovered(promptFile, refused))
	}
	return []Entry{e}, nil
}

// backlogEntries is a backlog profile's table: its name and noun, its
// fields, and the steps a run takes, a step that runs a command first.
func backlogEntries(data []byte) ([]Entry, error) {
	var p struct {
		Name, Noun string
		Field      []map[string]any
		Step       []struct{ Name, Kind, Command string }
	}
	if _, err := toml.Decode(string(data), &p); err != nil {
		return nil, err
	}
	out := []Entry{{Text: p.Name + " · " + p.Noun + " · " + plural(len(p.Field), "field")}}
	for _, s := range p.Step {
		e := Entry{Text: "step " + s.Name + " · " + s.Kind}
		if s.Command != "" {
			e.Text, e.Runs, e.Note, e.Commands = "step "+s.Name+" → "+command(s.Command), true, noteFor(s.Command), 1
		}
		out = append(out, e)
	}
	slices.SortStableFunc(out[1:], func(a, b Entry) int { return boolOrder(a.Runs, b.Runs) })
	return out, nil
}

// skillEntries is a SKILL.md's name and description, read off its
// frontmatter under the loader's grammar.
func skillEntries(data []byte) ([]Entry, error) {
	fm, err := readFrontmatter(string(data))
	if err != nil {
		return nil, err
	}
	desc := strings.TrimSpace(fm.scalars["description"])
	if desc == "" {
		return nil, fmt.Errorf("frontmatter has no description")
	}
	e := Entry{Text: strings.TrimSpace(fm.scalars["name"]) + " — " + desc}
	if tools := strings.TrimSpace(fm.scalars["allowed-tools"]); tools != "" {
		e.Detail = []string{"allowed-tools: " + tools}
	}
	return []Entry{e}, nil
}

// checkoutFile is the note on an entry whose command is a file in the
// checkout: trust covers the line that runs it, not what the file says.
const checkoutFile = "runs a file in this checkout whose content trust does not cover"

// noteFor is checkoutFile where the command line's first word is a program
// named by a path relative to the checkout (a separator in it, neither
// absolute nor from home), and nothing otherwise.
func noteFor(line string) string {
	f := strings.Fields(line)
	if len(f) == 0 {
		return ""
	}
	p := f[0]
	if strings.Contains(p, "/") && !strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "~") {
		return checkoutFile
	}
	return ""
}

// command is a shell command line as a row shows it, its secrets masked.
func command(line string) string { return maskCommand(line) }

// argv is a program and its arguments as a row shows them, masked the same
// way.
func argv(program string, args []string) string {
	return strings.Join(append([]string{maskCommand(program)}, maskArgs(args)...), " ")
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// boolOrder puts true first.
func boolOrder(a, b bool) int {
	switch {
	case a && !b:
		return -1
	case b && !a:
		return 1
	}
	return 0
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}

func joinOr(items []string, none string) string {
	if len(items) == 0 {
		return none
	}
	return strings.Join(items, ", ")
}
