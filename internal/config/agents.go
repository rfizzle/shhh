package config

// Agent profiles: one TOML file per agent under the config directory's
// agents/ folder. A profile is a named sub-agent the orchestrator can spawn
// by that name, carrying its own model, reasoning level, permission set,
// tool allowlist, permission mode, prompt and budgets. The two built-in
// roles are the profiles everyone has; a file with the same name overrides
// one. See docs/capabilities/subagents.md#a-profile-is-a-file.

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

// AgentDefinition is one agent profile as written in its TOML file.
type AgentDefinition struct {
	// Name is what spawn_agent's role argument names. It defaults to the
	// file's stem, and a value that disagrees with the stem is an error
	// rather than a second name — the file is the profile, so the file's
	// name is the profile's name.
	Name string `toml:"name"`
	// Description is the one-line account of what this agent is for. It is
	// shown to the orchestrating model in the spawn tool's description, so
	// write it for the model that has to choose between profiles.
	Description string `toml:"description"`
	// Model is the model this agent runs on. Empty or "inherit" defers to
	// the [agents] section of config.toml and then to the session model; a
	// spawn call naming a model outranks all of them.
	Model string `toml:"model"`
	// Reasoning is the thinking level: "off", "low", "medium", "high",
	// "xhigh", "max", or "inherit" (the default) for the session's live
	// level.
	Reasoning string `toml:"reasoning"`
	// Permissions is the set of tool tiers the agent gets: "read" (files,
	// search and the project's own quality gate — always on, listed or not),
	// "write" (write_file, edit_file), "execute" (execute_command) and "web"
	// (web_fetch, web_search when the session has them). An agent with write
	// or execute works in an isolated worktree and its changes come back as
	// a patch.
	Permissions []string `toml:"permissions"`
	// Tools narrows the toolset to these names within the granted
	// permissions. Empty means every tool the permissions allow.
	Tools []string `toml:"tools"`
	// Mode is the permission mode the agent starts in ("manual",
	// "accept-edits", "auto", "read-only", "plan"); empty inherits the parent's. It is
	// clamped to the parent's mode either way — a profile can make a child
	// stricter than its parent, never looser.
	Mode string `toml:"mode"`
	// Prompt is the agent's instructions. By default it is appended to the
	// base prompt built from the permissions (environment, tools, working
	// style, final report); prompt_mode = "replace" sends it alone.
	Prompt string `toml:"prompt"`
	// PromptFile is a path (absolute, or relative to the profile's
	// directory) whose contents are used as Prompt. Setting both is an error.
	PromptFile string `toml:"prompt_file"`
	// PromptMode is "append" (the default) or "replace".
	PromptMode string `toml:"prompt_mode"`
	// Reviews marks a profile whose declared paths are the change it is
	// judging rather than files it may change. Such an agent is handed those
	// paths and their diff ahead of its task and is stopped at its round cap
	// with a report, so it examines the declared evidence instead of
	// surveying the repository to find it. Only a profile that changes
	// nothing may set it: a claim and a reading of the same paths are
	// opposite meanings for one field.
	Reviews bool `toml:"reviews"`
	// MaxTokens is the default token budget for a spawn that names none;
	// zero means the built-in default.
	MaxTokens int64 `toml:"max_tokens"`
	// MaxRounds is the default check-in interval in tool rounds; zero means
	// none, which is the built-in default.
	MaxRounds int `toml:"max_rounds"`
	// Inherit is how many of the parent's last turns a spawn of this profile
	// is handed ahead of its task when the call does not say; zero, the
	// default, hands it the task alone. A spawn may lower it.
	Inherit int `toml:"inherit"`
	// Deny is command prefixes this agent must never run, matched the way
	// the person's own behavior.command_denylist is and added to it: a
	// profile can only take commands away from its agent, never give back
	// one the person's list refused.
	// See docs/capabilities/subagents.md#a-profile-is-a-file.
	Deny []string `toml:"deny"`
	// Intent is a short statement of what this agent's commands are for. In
	// auto mode it is put to the classifier after the user's request, as
	// evidence that may only narrow what the request allows.
	// See docs/capabilities/approvals-and-safety.md#a-profile-can-narrow-the-classifier-never-widen-it.
	Intent string `toml:"intent"`
	// Allow is decoded only so that it is refused by name rather than as an
	// unknown key: a profile carries no allowlist (CheckCommands).
	Allow []string `toml:"allow"`

	// Path is the file this definition was read from; empty for one built
	// in code.
	Path string `toml:"-"`
}

// Permission tiers a profile may grant.
const (
	PermissionRead    = "read"
	PermissionWrite   = "write"
	PermissionExecute = "execute"
	PermissionWeb     = "web"
)

// Prompt modes.
const (
	PromptAppend  = "append"
	PromptReplace = "replace"
)

// QualityGateTool runs the project's own declared checks. It is named here
// rather than left a literal in the table below because the rule around it is
// not a tier: a profile granting write or execute may not have it, and that
// is checked by name.
const QualityGateTool = "quality_gate"

// SpawnAgentTool and ReportAgentTool are the two names a profile writes to
// say whether the agent may delegate. They are one grant and not two: the
// four orchestration tools travel together, because an agent that could
// start a child but not collect it would spend a slot on a report it can
// never read. They are named here for the reason the gate is — the rule
// around them is not a tier — and the rest of the set is not listable,
// because a profile that named the redirect and not the spawn would be
// asking to steer agents it cannot start.
// See docs/capabilities/subagents.md#a-child-may-delegate-to-a-configured-depth.
const (
	SpawnAgentTool  = "spawn_agent"
	ReportAgentTool = "agent_report"
)

// knownAgentTools is every tool name a profile may list under tools. A
// profile is validated against this at load time, so a typo is reported by
// path and field rather than turning into a child with fewer tools than its
// author meant.
var knownAgentTools = map[string]string{
	"read_file":       PermissionRead,
	"list_directory":  PermissionRead,
	"search":          PermissionRead,
	"glob":            PermissionRead,
	"query":           PermissionRead,
	"sqlite":          PermissionRead,
	"document_symbol": PermissionRead,
	"write_file":      PermissionWrite,
	"edit_file":       PermissionWrite,
	"execute_command": PermissionExecute,
	"web_fetch":       PermissionWeb,
	"web_search":      PermissionWeb,
	// Running the project's own suite is a reading of the project's health
	// rather than an act on it — the tool names a suite out of the
	// checkout's trusted config and can supply no command text — so it sits
	// under read and a profile granting nothing else may have it. It is
	// listable, unlike the tools every child gets whatever its profile
	// says, because taking it away costs an agent nothing it reads the
	// workspace with, while a suite is minutes of this machine's time a
	// narrowly drawn role has no business spending.
	// See docs/capabilities/subagents.md#a-profile-that-changes-nothing-can-still-run-the-checks.
	QualityGateTool: PermissionRead,
	// Delegating is a read for the same kind of reason: starting an agent
	// changes nothing itself, and what the agent it starts may do is decided
	// by that agent's own profile and clamped to this one — a read-only
	// profile may delegate a read-only child and nothing more. So a profile
	// granting nothing but read may still hand part of its task down, and
	// what stops it going further is the depth limit rather than a tier.
	// See docs/capabilities/subagents.md#a-child-may-delegate-to-a-configured-depth.
	SpawnAgentTool:  PermissionRead,
	ReportAgentTool: PermissionRead,
}

// KnownAgentTools lists the tool names a profile may name, sorted.
func KnownAgentTools() []string {
	out := make([]string, 0, len(knownAgentTools))
	for name := range knownAgentTools {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// ToolTier is the permission tier a listed tool needs, and whether the
// name is one a profile may list at all.
func ToolTier(name string) (string, bool) {
	tier, ok := knownAgentTools[strings.TrimSpace(name)]
	return tier, ok
}

var validAgentName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,23}$`)

// Has reports whether the profile grants a permission tier. Read is always
// granted: an agent that cannot look at the workspace has nothing to report.
func (d AgentDefinition) Has(permission string) bool {
	if permission == PermissionRead {
		return true
	}
	for _, p := range d.Permissions {
		if strings.EqualFold(strings.TrimSpace(p), permission) {
			return true
		}
	}
	return false
}

// Writes reports whether the agent can change anything — write or execute —
// which is what decides that it works in an isolated copy of the workspace
// and hands back a patch.
func (d AgentDefinition) Writes() bool {
	return d.Has(PermissionWrite) || d.Has(PermissionExecute)
}

// Allows reports whether a tool name survives the profile's allowlist. An
// empty allowlist admits every tool the permissions grant.
func (d AgentDefinition) Allows(tool string) bool {
	return len(d.Tools) == 0 || d.lists(tool)
}

// lists reports whether the profile named a tool outright, which Allows
// cannot answer: an empty allowlist allows every tool and names none.
func (d AgentDefinition) lists(tool string) bool {
	for _, t := range d.Tools {
		if strings.TrimSpace(t) == tool {
			return true
		}
	}
	return false
}

// InheritsReasoning reports whether the profile leaves the reasoning level
// to the session.
func (d AgentDefinition) InheritsReasoning() bool {
	r := strings.ToLower(strings.TrimSpace(d.Reasoning))
	return r == "" || r == InheritModel
}

// ProfileModel is the model the profile itself asks for, or "" when it
// defers to the session and config.
func (d AgentDefinition) ProfileModel() string {
	m := strings.TrimSpace(d.Model)
	if strings.EqualFold(m, InheritModel) {
		return ""
	}
	return m
}

// Validate checks what can be checked without the runtime: names, tiers,
// tool names against the tiers that grant them, and the prompt fields.
func (d AgentDefinition) Validate() error {
	if !validAgentName.MatchString(d.Name) {
		return fmt.Errorf("name %q: lowercase letters, digits and dashes, max 24 characters", d.Name)
	}
	if err := CheckGrant(d.Permissions, d.Tools); err != nil {
		return err
	}
	switch strings.ToLower(strings.TrimSpace(d.PromptMode)) {
	case "", PromptAppend, PromptReplace:
	default:
		return fmt.Errorf("prompt_mode: %q (valid: append, replace)", d.PromptMode)
	}
	if d.Prompt != "" && d.PromptFile != "" {
		return fmt.Errorf("prompt and prompt_file are both set; use one")
	}
	if strings.EqualFold(strings.TrimSpace(d.PromptMode), PromptReplace) && strings.TrimSpace(d.Prompt) == "" {
		return fmt.Errorf("prompt_mode = \"replace\" needs a prompt to replace the base with")
	}
	if d.Reviews && d.Writes() {
		return fmt.Errorf("reviews: a profile that may write or execute claims its paths; it cannot also be handed them as evidence")
	}
	if d.MaxTokens < 0 {
		return fmt.Errorf("max_tokens: must not be negative")
	}
	if d.MaxTokens > 0 && d.MaxTokens < 300_000 {
		return fmt.Errorf("max_tokens: must be at least 300000")
	}
	if d.MaxRounds < 0 {
		return fmt.Errorf("max_rounds: must not be negative")
	}
	if d.Inherit < 0 {
		return fmt.Errorf("inherit: must not be negative")
	}
	return CheckCommands(d.Deny, d.Intent, d.Allow != nil)
}

// MaxIntentChars bounds a profile's intent. It is a sentence or two saying
// what the agent's commands are for, and it rides every command call the
// classifier is asked about; anything longer is a second prompt, which the
// prompt's own sections are for.
const MaxIntentChars = 400

// CheckCommands is the loader's rules on a profile's Commands section: every
// deny entry names something, the intent is short, and there is no
// allowlist at all. The drafter asks it too, so an edit the loader would
// refuse is refused while it is still a card.
//
// A profile carries no allowlist because an allowlist is a grant: a file
// naming commands that run without asking would be a file deciding what a
// spawned agent may do unasked, and a profile is a file that can arrive with
// a checkout. Only the person's own settings and a card's answer let a
// command through without one.
// See docs/capabilities/subagents.md#a-profile-is-a-file.
func CheckCommands(deny []string, intent string, allow bool) error {
	if allow {
		return fmt.Errorf("allow: a profile carries no allowlist — a file that lets commands run without asking would be a file granting them, and only your own settings or a card may; a profile can only add to what is refused, with deny")
	}
	for _, prefix := range deny {
		if strings.TrimSpace(prefix) == "" {
			return fmt.Errorf("deny: an empty entry refuses nothing; remove it")
		}
	}
	if n := len([]rune(strings.TrimSpace(intent))); n > MaxIntentChars {
		return fmt.Errorf("intent: %d characters, at most %d — say what the agent's commands are for in a sentence or two", n, MaxIntentChars)
	}
	return nil
}

// CheckGrant is the loader's rules on what a profile may be granted: every
// tier is one of the four, every listed tool is one a profile may name and
// sits in a tier the profile grants, and the quality gate is never listed
// beside a tier that writes. Validate asks it, and so does the drafter's
// selector, on every tick, so a pick the loader would refuse is refused
// while it is still a card rather than when the file is next read
// (docs/capabilities/subagents.md#a-profile-is-drafted-in-conversation).
func CheckGrant(permissions, tools []string) error {
	d := AgentDefinition{Permissions: permissions, Tools: tools}
	for _, p := range permissions {
		switch strings.ToLower(strings.TrimSpace(p)) {
		case PermissionRead, PermissionWrite, PermissionExecute, PermissionWeb:
		default:
			return fmt.Errorf("permissions: unknown tier %q (valid: read, write, execute, web)", p)
		}
	}
	for _, t := range tools {
		name := strings.TrimSpace(t)
		tier, ok := knownAgentTools[name]
		if !ok {
			return fmt.Errorf("tools: unknown tool %q (valid: %s)", t, strings.Join(KnownAgentTools(), ", "))
		}
		if !d.Has(tier) {
			return fmt.Errorf("tools: %q needs the %q permission, which this profile does not grant", name, tier)
		}
	}
	// The gate runs over the checkout the session is standing in, and a
	// profile that writes works in a copy of that checkout — so the verdict
	// coming back would be about a tree with none of the child's changes in
	// it, which reads as a pass it did not earn. Refused at load rather than
	// dropped at the spawn, for the reason the allowlist is validated at all:
	// a tool the author asked for and will not get should be a line in a
	// file, not something discovered by reading a child's toolbox.
	if d.Writes() && d.lists(QualityGateTool) {
		return fmt.Errorf("tools: %q is for a profile that changes nothing; one granting write or execute works in a copy of the checkout, where the gate would report on a tree without its changes", QualityGateTool)
	}
	return nil
}

// AgentDirs returns the profile directories in search order, one per config
// path: the first directory holding a given name wins, so an XDG directory
// shadows ~/.config the way config.toml does.
func AgentDirs() []string {
	var out []string
	for _, p := range Paths() {
		out = append(out, filepath.Join(filepath.Dir(p), "agents"))
	}
	return out
}

// ProjectAgentDir is the project's own profile directory: .shhh/agents
// under the repository root — the nearest ancestor of dir holding .git, or
// dir itself outside a repository. It is searched before the config
// directories, so a project can carry the personas its work needs and
// shadow a global one of the same name. Nothing assumes the directory is
// committed, and the caller reads it only in a checkout the person has
// trusted: a profile carries a permission set and a tool allowlist, so a
// clone that could add one would be a clone deciding what a spawned agent
// may do. See docs/capabilities/subagents.md#a-profile-is-a-file.
func ProjectAgentDir(dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	root := abs
	for probe := abs; ; {
		if _, err := os.Stat(filepath.Join(probe, ".git")); err == nil {
			root = probe
			break
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			break
		}
		probe = parent
	}
	return filepath.Join(root, ".shhh", "agents")
}

// LoadAgents reads every profile under the config agent directories.
func LoadAgents() (map[string]AgentDefinition, error) {
	return LoadAgentsFrom(AgentDirs()...)
}

// LoadAgentsFor reads the project's profiles and then the config
// directories', the project shadowing.
func LoadAgentsFor(dir string) (map[string]AgentDefinition, error) {
	return LoadAgentsFrom(append([]string{ProjectAgentDir(dir)}, AgentDirs()...)...)
}

// LoadAgentsFrom reads every *.toml under dirs, earlier directories
// shadowing later ones. A directory that does not exist is fine; a file
// that does not parse or validate is an error naming the file, because a
// profile that silently failed to load is a spawn that quietly gets the
// wrong tools.
func LoadAgentsFrom(dirs ...string) (map[string]AgentDefinition, error) {
	return LoadAgentsFromWith(func(_, prompt string) ([]byte, error) { return os.ReadFile(prompt) }, dirs...)
}

// LoadAgentsFromWith is LoadAgentsFrom with readPrompt reading each
// prompt_file: it is handed the profile's path and the prompt's resolved
// path, so a caller can judge a profile from one directory differently from
// one in another.
func LoadAgentsFromWith(readPrompt func(profile, prompt string) ([]byte, error), dirs ...string) (map[string]AgentDefinition, error) {
	out := map[string]AgentDefinition{}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".toml") {
				continue
			}
			path := filepath.Join(dir, e.Name())
			data, err := os.ReadFile(path)
			if err != nil {
				return nil, fmt.Errorf("agent profile %s: %w", path, err)
			}
			def, err := ReadAgentFile(path, data, func(prompt string) ([]byte, error) { return readPrompt(path, prompt) })
			if err != nil {
				return nil, err
			}
			if _, shadowed := out[def.Name]; shadowed {
				continue
			}
			out[def.Name] = def
		}
	}
	return out, nil
}

// LoadAgentFile reads one profile. The name defaults to the file's stem and
// a prompt_file is resolved relative to the profile's directory.
func LoadAgentFile(path string) (AgentDefinition, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return AgentDefinition{}, fmt.Errorf("agent profile %s: %w", path, err)
	}
	return ReadAgentFile(path, data, os.ReadFile)
}

// ReadAgentFile is LoadAgentFile over a file's bytes rather than the disk,
// with readPrompt reading a prompt_file: it is how a save is put to the
// loader before anything is written, so a profile the loader would refuse
// leaves the file it came from untouched.
// See docs/capabilities/subagents.md#an-older-profile-is-moved-into-sections-not-rewritten.
func ReadAgentFile(path string, data []byte, readPrompt func(string) ([]byte, error)) (AgentDefinition, error) {
	var def AgentDefinition
	meta, err := toml.Decode(string(data), &def)
	if err != nil {
		return AgentDefinition{}, fmt.Errorf("agent profile %s: %w", path, err)
	}
	if undecoded := meta.Undecoded(); len(undecoded) > 0 {
		keys := make([]string, len(undecoded))
		for i, k := range undecoded {
			keys[i] = k.String()
		}
		return AgentDefinition{}, fmt.Errorf("agent profile %s: unknown key %s", path, strings.Join(keys, ", "))
	}
	def.Path = path
	stem := strings.TrimSuffix(filepath.Base(path), ".toml")
	switch {
	case def.Name == "":
		def.Name = stem
	case def.Name != stem:
		return AgentDefinition{}, fmt.Errorf("agent profile %s: name %q does not match the file name; rename one of them", path, def.Name)
	}
	if def.PromptFile != "" {
		if def.Prompt != "" {
			return AgentDefinition{}, fmt.Errorf("agent profile %s: prompt and prompt_file are both set; use one", path)
		}
		p := def.PromptFile
		if !filepath.IsAbs(p) {
			p = filepath.Join(filepath.Dir(path), p)
		}
		body, err := readPrompt(p)
		if err != nil {
			return AgentDefinition{}, fmt.Errorf("agent profile %s: prompt_file: %w", path, err)
		}
		def.Prompt = string(body)
		def.PromptFile = ""
	}
	if err := def.Validate(); err != nil {
		return AgentDefinition{}, fmt.Errorf("agent profile %s: %w", path, err)
	}
	return def, nil
}

// The prose sections a profile's prompt is written in, in the order a draft
// draws them and a file lists them. They are `##` headings inside the prompt
// rather than fields of their own: the child is handed the prompt as its
// author wrote it, headings included, and the headings are what let the
// drafter revise one section and leave the other four as they stand. The
// other three sections of a profile — tools and permissions, commands, model
// and budget — are the file's own fields.
// See docs/capabilities/subagents.md#a-profile-is-drafted-in-conversation.
const (
	SectionPurpose      = "Purpose"
	SectionScope        = "Scope"
	SectionRestrictions = "Restrictions"
	SectionMethod       = "Method"
	SectionReport       = "Report"
)

// PromptSectionNames is the five prose sections in order.
func PromptSectionNames() []string {
	return []string{SectionPurpose, SectionScope, SectionRestrictions, SectionMethod, SectionReport}
}

// PromptSection is one named section of a profile's prompt: its heading's
// name and the text under it, trimmed. An empty Body is a section the
// prompt does not fill.
type PromptSection struct {
	Name string
	Body string
}

// Sections is the profile's prompt read as its five sections. It reads the
// prompt the loader resolved, so a prompt_file and an inline prompt are one
// reading.
func (d AgentDefinition) Sections() []PromptSection {
	return ReadPromptSections(d.Prompt)
}

// Current reports a profile in the shape the drafter writes: its prompt reads
// into the five sections with every one of them filled. Anything else is the
// older shape — a prompt written as one block, one with a section missing,
// and a profile with no prompt at all. It is read from the text and never
// stamped in the file: the loader refuses a key it does not know, so a
// version key would be refused by an older shhh, and the shape is already in
// the prompt. When the sections next change, this is what changes with them.
// See docs/capabilities/subagents.md#an-older-profile-is-moved-into-sections-not-rewritten.
func (d AgentDefinition) Current() bool {
	for _, s := range ReadPromptSections(d.Prompt) {
		if strings.TrimSpace(s.Body) == "" {
			return false
		}
	}
	return true
}

// ReadPromptSections reads a prompt into the five sections, always all five
// and always in order, so a section nothing filled is present and empty
// rather than missing. A line is a section heading only when it is `## `
// and one of the five names (case and trailing space aside) and it stands
// outside a fenced code block — an example inside a fence is the author's
// text, and a `## Examples` of their own belongs to the section it sits in.
// Text above the first heading is read as Purpose: a prompt written before
// the sections existed, with no headings at all, is therefore one Purpose
// section, and it still reaches the child exactly as written, because the
// child is handed the prompt and never this reading of it. A heading written
// twice gathers both bodies under the one section, in the order they appear.
//
// It is the one reading of the stored form; WritePromptSections is its
// inverse.
func ReadPromptSections(prompt string) []PromptSection {
	names := PromptSectionNames()
	bodies := make([][]string, len(names))
	current := 0
	var lines []string
	flush := func() {
		if text := strings.TrimSpace(strings.Join(lines, "\n")); text != "" {
			bodies[current] = append(bodies[current], text)
		}
		lines = lines[:0]
	}
	var fence string
	for _, line := range strings.Split(strings.ReplaceAll(prompt, "\r\n", "\n"), "\n") {
		if marker, rest := fenceMarker(line); marker != "" {
			switch {
			case fence == "":
				fence = marker
			case marker[0] == fence[0] && len(marker) >= len(fence) && strings.TrimSpace(rest) == "":
				fence = ""
			}
		} else if fence == "" {
			if i := sectionHeading(line, names); i >= 0 {
				flush()
				current = i
				continue
			}
		}
		lines = append(lines, line)
	}
	flush()
	out := make([]PromptSection, len(names))
	for i, name := range names {
		out[i] = PromptSection{Name: name, Body: strings.Join(bodies[i], "\n\n")}
	}
	return out
}

// sectionHeading is the index of the section a line heads, or -1.
func sectionHeading(line string, names []string) int {
	rest, ok := strings.CutPrefix(line, "## ")
	if !ok {
		return -1
	}
	rest = strings.TrimSpace(rest)
	for i, name := range names {
		if strings.EqualFold(rest, name) {
			return i
		}
	}
	return -1
}

// fenceMarker is the run of backticks or tildes a line opens or closes a
// fenced code block with — three or more, indented at most three spaces, as
// Markdown reads one — and what follows it on the line; "" for any other
// line.
func fenceMarker(line string) (string, string) {
	trimmed := strings.TrimLeft(line, " ")
	if len(line)-len(trimmed) > 3 || trimmed == "" {
		return "", ""
	}
	c := trimmed[0]
	if c != '`' && c != '~' {
		return "", ""
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == c {
		n++
	}
	if n < 3 {
		return "", ""
	}
	// A backtick fence's info string holds no backtick: "```x``` y" is a line
	// of inline code, and reading it as an opening would swallow every
	// heading after it.
	if c == '`' && strings.Contains(trimmed[n:], "`") {
		return "", ""
	}
	return trimmed[:n], trimmed[n:]
}

// WritePromptSections is the stored form of a set of sections: each filled
// one under its `## ` heading, in the five's order whatever order they were
// handed in. A section with an empty body is left out of the text — a
// heading with nothing under it is an instruction that says nothing — and
// reading the text back gives it again as present and empty. A set whose
// only filled section is Purpose is written as that text alone, which is
// how ReadPromptSections reads a prompt with no headings, so the two are
// each other's inverse on either shape and a profile written before the
// sections existed is not given a heading by being read and written again.
func WritePromptSections(sections []PromptSection) string {
	names := PromptSectionNames()
	bodies := make([]string, len(names))
	filled := 0
	for _, s := range sections {
		body := strings.TrimSpace(s.Body)
		if body == "" {
			continue
		}
		for i, name := range names {
			if !strings.EqualFold(strings.TrimSpace(s.Name), name) {
				continue
			}
			if bodies[i] == "" {
				filled++
				bodies[i] = body
			} else {
				bodies[i] += "\n\n" + body
			}
		}
	}
	if filled == 1 && bodies[0] != "" {
		return bodies[0]
	}
	var parts []string
	for i, name := range names {
		if bodies[i] != "" {
			parts = append(parts, "## "+name+"\n\n"+bodies[i])
		}
	}
	return strings.Join(parts, "\n\n")
}

// SkillDirs returns shhh's own user-scope skill directories in search
// order, one per config path, beside the agents directory: the layout that
// holds config.toml holds everything the user wrote for shhh.
// See docs/capabilities/skills.md#where-skills-live.
func SkillDirs() []string {
	var out []string
	for _, p := range Paths() {
		out = append(out, filepath.Join(filepath.Dir(p), "skills"))
	}
	return out
}
