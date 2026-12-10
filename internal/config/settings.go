package config

// One declaration per setting, and every surface reads from it. A key used to
// exist in three places that had to be edited together — the struct field, a
// case in a switch that parsed it, and a row somewhere that showed it — and
// the third was skipped often enough that most of the file was reachable only
// by opening the file. Here a key is a row in the table below, its parser
// comes from the type of the field it names, and the screen, the listing and
// the reference section in the documentation are all renderings of the same
// rows (docs/capabilities/configuration.md#every-setting).
//
// What is deliberately not here: the vocabularies. A permission mode, a
// reasoning level and a containment profile are words the packages that own
// them define, and this package imports none of them. The words are carried
// as strings so a reader and a picker can see them; the judge that turns one
// into a mode stays with its owner, and the surface that writes a value asks
// it before calling Set.

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"strconv"
	"strings"
)

// Kind is the shape a setting's value takes, for the surfaces that have to
// decide how to show it and what to offer instead of a field to type into.
// The parse itself comes from the Go type of the field the key names, which
// cannot disagree with the file; Kind is the reader-facing half of the same
// fact, and a test holds the two together.
type Kind int

const (
	// KindString is free text — a model name, a shell, a colour.
	KindString Kind = iota
	// KindInt is a whole number. See Setting.Signed for what a negative
	// means.
	KindInt
	// KindBool is on or off.
	KindBool
	// KindList is a comma-separated list at the command line and an array in
	// the file.
	KindList
	// KindEnum is one of a closed set of words, which Setting.Values names.
	KindEnum
	// KindPath names a file on disk.
	KindPath
	// KindEnvVar names an environment variable whose value is read at start.
	// It is a string in the file exactly as a path is, and it is a kind of its
	// own for what the surfaces do with it: what they show is the name and
	// whether the environment has it, never the value, and a picker offered
	// for it would be offering to mask a variable name.
	KindEnvVar
)

// String is the shape in the words a reader reads it in, which is what the
// reference section prints and what the listing carries in its JSON.
func (k Kind) String() string {
	switch k {
	case KindInt:
		return "number"
	case KindBool:
		return "true/false"
	case KindList:
		return "list"
	case KindEnum:
		return "word"
	case KindPath:
		return "path"
	case KindEnvVar:
		return "variable"
	}
	return "text"
}

// Setting is one key: where it lives, what it takes, what stands when nothing
// sets it, and the sentence that says why anyone would touch it.
type Setting struct {
	// Key is the key as the file spells it and as `config set` takes it,
	// dotted from the table down. A `*` segment is one the person chooses:
	// `agents.profiles.*.model` takes a role name and `agents.depth.*.model`
	// a level of delegation.
	Key  string
	Kind Kind
	// Wild is what the chosen segment of a wildcard key is called, in the
	// one word a reader replaces it with — `role`, `depth`. Every surface
	// that shows a key nobody has filled in shows `<`this`>` in the
	// wildcard's place, and a key with no wildcard leaves it empty. It is a
	// field rather than a word derived from the key because `profiles` and
	// `depth` are what the tables are called, not what their segments hold.
	Wild string
	// Values are the words a KindEnum takes, and the words a KindList's
	// entries take where those are a closed set too. A key with values is a
	// key some other package owns the vocabulary of, so a surface that
	// writes one must judge it against that owner rather than against this
	// list — the list is what a reader and a picker are shown.
	Values []string
	// Default is the built-in answer in the words a reader reads, not a
	// literal: `90 days`, `on`, `(the provider's own)`. It is what the config
	// screen shows where nothing is set and what the reference section
	// prints, so the two cannot disagree about what this machine does.
	Default string
	// Desc is one sentence saying what the key decides. The struct field's
	// own comment says why the setting is shaped the way it is, which is a
	// different question and belongs beside the field.
	Desc string
	// Literal is the default in the words `config set` takes it in, for the
	// keys whose Default is a sentence rather than a value: `2 MiB` is what
	// a reader needs and `2097152` is what the file needs, and reading the
	// number back out of the sentence would make `2 MiB` mean two bytes the
	// first time anybody wrote a unit down. It is empty where Default is
	// already a value a person could type, and where the default is no
	// value at all — the parenthesised ones, which the scaffold writes as
	// the key's own empty shape.
	Literal string
	// Signed says a negative is an answer this key has a meaning for — no
	// round cap, no command timeout, an interval that never widens. Without
	// it a negative is refused rather than stored, because everywhere else it
	// is a ceiling nothing can satisfy: a setting that looks present and
	// turns its feature off.
	Signed bool
	// Secret marks a value that must never be echoed. The screen masks it and
	// the listing prints whether it is set rather than what it is.
	Secret bool
	// Env is the environment variable that outranks both files for this key,
	// and Flag the command-line flag that outranks all three. A handful of
	// keys have a rank above the files and the rest are a file or the default
	// (docs/capabilities/configuration.md#two-files-one-resolution-order).
	Env  string
	Flag string
	// Taken is when a running session takes a new value for the key: at its
	// next turn, for a key the session reads where a turn begins or a call is
	// made, or from the next session, for a key it wires when it opens. It
	// is what the settings screen reads to take a staged value for the
	// session as it is staged, and to say of a staged value it cannot take
	// that it reaches the next session instead
	// (docs/interface/surfaces.md#the-settings-screen). Every key states it;
	// the zero value is no answer, and a test refuses it.
	Taken Taken
}

// Taken is when a running session takes a key's new value.
type Taken int

// The zero Taken is a key that has not said, which no key may be.
const (
	// AtStart is a key a session wires when it opens — a provider built, a
	// sandbox wrapped, a server started — so a new value reaches the next
	// session and not this one.
	AtStart Taken = iota + 1
	// AtTurn is a key a running session reads at a turn boundary or at the
	// call it decides, so a new value is taken at the next one.
	AtTurn
)

// String is the reference column's words for it.
func (t Taken) String() string {
	switch t {
	case AtTurn:
		return "next turn"
	case AtStart:
		return "next session"
	}
	return "unsaid"
}

// Live reports whether a running session takes the key's new value at its
// next turn.
func (s Setting) Live() bool { return s.Taken == AtTurn }

// Live reports whether a running session takes a new value for key at its
// next turn. A key no setting reads is not.
func Live(key string) bool {
	s, ok := Lookup(key)
	return ok && s.Live()
}

// Group is the file table the key sits in — `provider`, `behavior`,
// `sandbox`. It is the key's first segment rather than a field of its own,
// because a group that could disagree with the key would be a second place to
// be wrong.
func (s Setting) Group() string {
	group, _, _ := strings.Cut(s.Key, ".")
	return group
}

// EnvKey is the key that names the environment variable a credential's value
// is read from, for the credentials the file offers that spelling for. The
// companion is the key's own name with `_env` after it — the convention every
// variable-naming key in the file follows — so a credential that gains one
// gains it by being written down and not by being listed a second time here.
// Empty for a setting with no companion.
func (s Setting) EnvKey() string {
	if !s.Secret {
		return ""
	}
	key := s.Key + "_env"
	if _, ok := Lookup(key); !ok {
		return ""
	}
	return key
}

// EnvVarSet reports whether a named environment variable holds anything. It
// lives here so that "set" means the same thing on the config screen, in the
// listing and in the doctor's row: a variable exported empty is not a key,
// and a surface that called it set would be promising a session that will
// fail to start.
func EnvVarSet(name string) bool {
	return strings.TrimSpace(os.Getenv(strings.TrimSpace(name))) != ""
}

// RoleWildcard is the segment a key leaves to the person: any role name or
// any depth may take it, so the table declares the shape once instead of
// naming the built-in roles and going stale when a fourth one lands. What
// the segment is called is the entry's own Wild.
const RoleWildcard = "*"

// The words a wildcard key's chosen segment goes by, for the surfaces that
// have to decide what could fill one. They are constants rather than
// literals because a screen matching on the spelling and a table declaring
// it are two places one typo would silently uncouple.
const (
	WildRole  = "role"
	WildDepth = "depth"
)

// shown is how a wildcard key is written where nobody has filled the segment
// in: the word the reader replaces, rather than the `*` the table matches
// keys against. A key with no wildcard is itself.
func (s Setting) shown() string {
	if s.Wild == "" {
		return s.Key
	}
	return strings.ReplaceAll(s.Key, RoleWildcard, "<"+s.Wild+">")
}

// settings is every key, in the order the file's own tables run. The order is
// the reference section's order and the config screen's order, so a reader
// who has scrolled one has scrolled the other.
var settings = []Setting{
	{
		Key: "provider.default", Kind: KindString, Taken: AtStart, Default: "openai-responses",
		Env: "SHHH_PROVIDER", Flag: "--provider",
		Desc: "Which provider a request goes to: a built-in one, or a gateway profile from `shhh providers`.",
	}, {
		Key: "provider.model", Kind: KindString, Taken: AtTurn, Default: "(the provider's own default)",
		Env: "SHHH_MODEL", Flag: "--model",
		Desc: "The model every surface runs on where its own key — `cmd_model`, `chat_model` or `code_model` — names none.",
	}, {
		Key: "provider.cmd_model", Kind: KindString, Taken: AtStart, Default: "(provider.model)",
		Env: "SHHH_MODEL", Flag: "--model",
		Desc: "The model `shhh cmd` and the shell hotkey generate a command on, read ahead of `provider.model`.",
	}, {
		Key: "provider.chat_model", Kind: KindString, Taken: AtStart, Default: "(provider.model)",
		Env: "SHHH_MODEL", Flag: "--model",
		Desc: "The model `shhh chat` runs on, a `--print` conversation and the stages of a backlog run that only reads included, read ahead of `provider.model`.",
	}, {
		Key: "provider.code_model", Kind: KindString, Taken: AtStart, Default: "(provider.model)",
		Env: "SHHH_MODEL", Flag: "--model",
		Desc: "The model `shhh code` runs on — a `--print` run, `shhh serve`, `shhh eval` and the stages of a backlog run that writes included — read ahead of `provider.model`.",
	}, {
		Key: "provider.cheap_model", Kind: KindString, Taken: AtStart, Default: "(the provider's small model, or the session's own)",
		Desc: "The model every bounded call — the classifier, the readings, the title, the standing account, the explanation, the description, the backlog's drafts, the profile drafter — falls back to when its own key is unset.",
	}, {
		Key: "provider.api_key", Kind: KindString, Taken: AtStart, Default: "(from the environment)", Secret: true,
		Env: "SHHH_API_KEY", Flag: "--api-key",
		Desc: "The provider key itself, which puts a copy of it in every copy of this file; `api_key_env` is the form to prefer.",
	}, {
		Key: "provider.api_key_env", Kind: KindEnvVar, Taken: AtStart, Default: "(the provider's own variable)",
		Desc: "The environment variable the provider key is read from at start, so the file names the key instead of holding it. It is read ahead of `api_key`.",
	}, {
		Key: "provider.base_url", Kind: KindString, Taken: AtStart, Default: "(the provider's own)",
		Env:  "SHHH_BASE_URL",
		Desc: "Where the provider's API is, for a gateway or a self-hosted endpoint.",
	}, {
		Key: "provider.name", Kind: KindString, Taken: AtStart, Default: "(the provider's own)",
		Desc: "What the provider is called on screen, for a gateway that fronts several.",
	}, {
		Key: "provider.reasoning", Kind: KindEnum, Taken: AtTurn, Default: "medium",
		Values: []string{"off", "low", "medium", "high", "xhigh", "max"},
		Env:    "SHHH_REASONING", Flag: "--reasoning",
		Desc: "How hard the model thinks before it answers; the level is fitted to each model, so a rung it lacks lowers to the one it has.",
	}, {
		Key: "provider.cache_ttl", Kind: KindEnum, Taken: AtStart, Default: "1h",
		Values: []string{"5m", "1h"},
		Desc:   "How long the opening a session repeats every round stays cached between rounds.",
	}, {
		Key: "provider.cost_warning_cents", Kind: KindInt, Taken: AtStart, Default: "0 (off)", Literal: "0",
		Desc: "Priced session spend, in cents, at which the live spend rail warns once.",
	}, {
		Key: "provider.cost_cap_cents", Kind: KindInt, Taken: AtStart, Default: "0 (off)", Literal: "0",
		Desc: "Priced session spend, in cents, after which later model requests are refused.",
	}, {
		Key: "provider.stream_idle_seconds", Kind: KindInt, Taken: AtStart, Signed: true,
		Default: "120 seconds", Literal: "120",
		Desc: "How long a turn's stream may go without an event before the request is abandoned and retried; a negative removes the deadline.",
	},

	{
		Key: "behavior.silent_mode", Kind: KindBool, Taken: AtStart, Default: "off",
		Desc: "Print the generated command and nothing else, for a shell that pipes it somewhere.",
	}, {
		Key: "behavior.shell", Kind: KindString, Taken: AtStart, Default: "(your login shell)",
		Desc: "The shell commands are run through.",
	}, {
		Key: "behavior.context_max_tokens", Kind: KindInt, Taken: AtStart, Default: "8000 tokens", Literal: "8000",
		Desc: "The token budget for the shell context a generated command is written against.",
	}, {
		Key: "behavior.max_tool_rounds", Kind: KindInt, Taken: AtTurn, Signed: true, Default: "150",
		Desc: "How many consecutive tool rounds one turn may take; a negative removes the cap for every run in scope.",
	}, {
		Key: "behavior.tree_check", Kind: KindBool, Taken: AtStart, Default: "on",
		Desc: "Tell a turn when the working tree moved in a way its own edits do not explain.",
	}, {
		Key: "behavior.command_timeout_seconds", Kind: KindInt, Taken: AtStart, Signed: true, Default: "600",
		Desc: "How long one command the assistant runs may take before it is cancelled; a negative removes the ceiling.",
	}, {
		Key: "behavior.safety_warnings", Kind: KindBool, Taken: AtStart, Default: "on",
		Desc: "Say what a destructive command will do before it is approved.",
	}, {
		Key: "behavior.system_prompt_extra", Kind: KindString, Taken: AtStart, Default: "(nothing)",
		Desc: "Text appended to every system prompt.",
	}, {
		Key: "behavior.command_allowlist", Kind: KindList, Taken: AtStart, Default: "(empty — every command asks)",
		Desc: "Command prefixes that auto-approve in a session; a safety-flagged command always asks anyway.",
	}, {
		Key: "behavior.command_denylist", Kind: KindList, Taken: AtStart, Default: "(empty — nothing is refused in advance)",
		Desc: "Command prefixes refused in every mode; read before the allowlist, and no approval can allow one.",
	}, {
		Key: "behavior.read_only_commands", Kind: KindList, Taken: AtStart, Default: "(the built-in inspection list alone)",
		Desc: "Commands added to the built-in inspection list that runs without asking; entries skip the built-in flag guards.",
	}, {
		Key: "behavior.read_only_auto", Kind: KindBool, Taken: AtStart, Default: "on",
		Desc: "Run the built-in inspection list without asking; off makes a read prompt like anything else.",
	}, {
		Key: "behavior.scope_dirs", Kind: KindList, Taken: AtStart, Default: "(the directory the session opened in)",
		Desc: "Directories added to a session's working scope at start, beside the one it was opened in.",
	}, {
		Key: "behavior.default_mode", Kind: KindEnum, Taken: AtTurn, Default: "manual",
		Values: []string{"manual", "accept-edits", "auto", "read-only", "plan"},
		Desc:   "The permission mode a session starts in.",
	}, {
		Key: "behavior.mode_cycle", Kind: KindList, Taken: AtStart, Default: "manual, accept-edits, auto, read-only, plan", Literal: "manual, accept-edits, auto, read-only, plan",
		Values: []string{"manual", "accept-edits", "auto", "read-only", "plan"},
		Desc:   "The order the mode key walks the permission modes in.",
	}, {
		Key: "behavior.classifier_model", Kind: KindString, Taken: AtTurn, Default: "(provider.cheap_model)",
		Desc: "The model auto mode's permission classifier runs on.",
	}, {
		Key: "behavior.classifier_timeout_seconds", Kind: KindInt, Taken: AtStart, Default: "30",
		Desc: "How long one classifier request may take.",
	}, {
		Key: "behavior.classifier_max_tokens", Kind: KindInt, Taken: AtStart, Default: "8192",
		Desc: "The ceiling on a classifier response, the reasoning it does before answering included.",
	}, {
		Key: "behavior.classifier_retries", Kind: KindInt, Taken: AtStart, Default: "1",
		Desc: "How many extra attempts an invalid or failed classifier response gets before it fails closed.",
	}, {
		Key: "behavior.classifier_backend", Kind: KindEnum, Taken: AtStart, Default: "completion",
		Values: []string{"completion", "decisions"},
		Desc:   "How the classifier is asked: for a verdict in words, or, on a model that offers the Decisions API, for the probability that a call may run.",
	}, {
		Key: "behavior.classifier_threshold", Kind: KindInt, Taken: AtStart, Default: "80",
		Desc: "The percentage that probability must reach for the decisions backend to let a call run unasked; below it the classifier says no.",
	}, {
		Key: "behavior.explainer_model", Kind: KindString, Taken: AtTurn, Default: "(the classifier's model)",
		Desc: "The model an approval card's explanation of a command is asked of.",
	}, {
		Key: "behavior.description_model", Kind: KindString, Taken: AtTurn, Default: "(provider.cheap_model)",
		Desc: "The model that writes the one-line description a command saved from `shhh cmd` is listed under.",
	}, {
		Key: "behavior.suggestions", Kind: KindBool, Taken: AtTurn, Default: "on",
		Desc: "Offer a next step, drawn dim in the empty draft after a turn closes, that the right arrow takes into the draft, and let a cheap model write the start screen's read-only offers at session open; off asks for neither, and /suggest asks for one regardless.",
	}, {
		Key: "behavior.suggestion_model", Kind: KindString, Taken: AtTurn, Default: "(provider.cheap_model)",
		Desc: "The model the next step offered in an empty draft is asked of.",
	}, {
		Key: "behavior.start_offers_model", Kind: KindString, Taken: AtTurn, Default: "(provider.cheap_model)",
		Desc: "The model the start screen's read-only offers are written by, read once at session open.",
	}, {
		Key: "behavior.patterns_model", Kind: KindString, Taken: AtTurn, Default: "(provider.cheap_model)",
		Desc: "The model that words a memory or a skill proposed from what repeats across sessions, asked when you open one in /patterns.",
	}, {
		Key: "behavior.memory_disabled", Kind: KindBool, Taken: AtStart, Default: "off",
		Desc: "Turn durable memory off: nothing is injected and the remember tool is not registered.",
	}, {
		Key: "behavior.memory_max_entries", Kind: KindInt, Taken: AtStart, Default: "20",
		Desc: "How many memories are injected into one session's system prompt.",
	}, {
		Key: "behavior.memory_max_tokens", Kind: KindInt, Taken: AtStart, Default: "1200",
		Desc: "The token budget for the injected memory block.",
	}, {
		Key: "behavior.check_in_interval_rounds", Kind: KindInt, Taken: AtTurn, Signed: true, Default: "40 rounds", Literal: "40",
		Desc: "How many tool rounds pass before a turn is asked to take stock.",
	}, {
		Key: "behavior.check_in_max_doublings", Kind: KindInt, Taken: AtTurn, Signed: true, Default: "2 doublings", Literal: "2",
		Desc: "How far that interval widens over one turn; a negative fixes it, so a long turn is asked at the same rate throughout.",
	}, {
		Key: "behavior.progress_interval_calls", Kind: KindInt, Taken: AtTurn, Signed: true, Default: "12 calls", Literal: "12",
		Desc: "How many tool calls without assistant prose earn a public progress checkpoint.",
	}, {
		Key: "behavior.progress_interval_seconds", Kind: KindInt, Taken: AtTurn, Signed: true, Default: "90 seconds", Literal: "90",
		Desc: "How long a tool run may stay silent before it earns a public progress checkpoint.",
	}, {
		Key: "behavior.compact_when_idle", Kind: KindBool, Taken: AtTurn, Default: "off",
		Desc: "Fold the conversation into a summary a few minutes before the prompt cache expires, when the window is worth folding, so the next turn writes the small prompt instead of the large one; the summary replaces the folded turns in the model's view.",
	}, {
		Key: "behavior.compact_when_idle_margin_minutes", Kind: KindInt, Taken: AtTurn, Default: "5 minutes", Literal: "5",
		Desc: "How long before the cache's lifetime ends an idle compaction fires; typing inside that window cancels it for this pause.",
	}, {
		Key: "behavior.compact_when_idle_floor_percent", Kind: KindInt, Taken: AtTurn, Default: "30 percent", Literal: "30",
		Desc: "The window occupancy below which an idle compaction never fires, because folding a small window saves too little to pay for what it loses.",
	}, {
		Key: "behavior.cache_keep_alive_max", Kind: KindInt, Taken: AtTurn, Default: "off", Literal: "0",
		Desc: "How many one-word refreshes the session may send, per pause, to keep a one-hour Anthropic prompt cache warm when an idle compaction is off or the window is under its floor; each reads the whole prefix at a tenth of the price, and it stops at the first refresh that finds the cache gone. Zero sends none.",
	}, {
		Key: "behavior.provider_retries", Kind: KindInt, Taken: AtStart, Default: "3 attempts", Literal: "3",
		Desc: "How many times one stall — a rate limit, an overloaded provider, a connection that died before a token — is asked again before the failure stands; zero is a machine that would rather see the failure than sit out a wait.",
	}, {
		Key: "behavior.flake_alert_count", Kind: KindInt, Taken: AtStart, Default: "3 flakes", Literal: "3",
		Desc: "How many times a quality check must have flaked in this checkout before the rail's ALERTS block stands it as an alert.",
	}, {
		Key: "behavior.flake_alert_days", Kind: KindInt, Taken: AtStart, Default: "7 days", Literal: "7",
		Desc: "How long that alert stands after the check's latest flake; it settles once this many days pass without another.",
	},

	{
		Key: "sandbox.require", Kind: KindBool, Taken: AtStart, Default: "off",
		Flag: "--require-sandbox",
		Desc: "Refuse an assistant command where no containment mechanism is in force, rather than running it unconfined. Unset, plan and ask require it and the other modes do not; `true` requires it in every mode and `false` in none.",
	}, {
		Key: "sandbox.profile", Kind: KindEnum, Taken: AtStart, Default: "workspace",
		Values: []string{"workspace", "workspace-netless"},
		Desc:   "What a contained command may reach: the workspace with the network untouched, or the same with the network closed.",
	}, {
		Key: "sandbox.allow_hosts", Kind: KindList, Taken: AtStart, Default: "(empty — the profile's own answer)",
		Desc: "The only hosts a contained command reaches under the `workspace` profile, through a proxy on loopback; an exact host, never a suffix. The netless profile does not read it.",
	}, {
		Key: "sandbox.deny_extra", Kind: KindList, Taken: AtStart, Default: "(the built-in deny mask alone)",
		Desc: "Paths added to the built-in deny mask; a contained command sees them as empty.",
	}, {
		Key: "sandbox.write_extra", Kind: KindList, Taken: AtStart, Default: "(the workspace, the session's own tmpdir and the toolchain caches)",
		Desc: "Paths writable inside containment, beside the workspace.",
	}, {
		Key: "sandbox.container_engine", Kind: KindEnum, Taken: AtStart, Default: "(auto-detected, a rootless engine first)",
		Values: []string{"podman", "docker"},
		Desc:   "Which engine runs a container sandbox.",
	}, {
		Key: "sandbox.container_image", Kind: KindString, Taken: AtStart, Default: "(the image released with this shhh)",
		Desc: "The digest-pinned image (name@sha256:…) a sandbox container runs, in place of the one released with this shhh.",
	}, {
		Key: "sandbox.image_allowlist", Kind: KindList, Taken: AtStart, Default: "(any digest-pinned image)",
		Desc: "The only sandbox images that may run, as digest-pinned references.",
	}, {
		Key: "sandbox.container_memory", Kind: KindString, Taken: AtStart, Default: "2g",
		Desc: "The memory ceiling on a sandbox container.",
	}, {
		Key: "sandbox.container_cpus", Kind: KindString, Taken: AtStart, Default: "2",
		Desc: "The CPU ceiling on a sandbox container.",
	}, {
		Key: "sandbox.container_pids", Kind: KindInt, Taken: AtStart, Default: "256",
		Desc: "The process ceiling inside a sandbox container.",
	}, {
		Key: "sandbox.container_ttl_hours", Kind: KindInt, Taken: AtStart, Default: "24",
		Desc: "How long a sandbox container may live before startup reconciliation reaps it.",
	}, {
		Key: "sandbox.require_isolation", Kind: KindEnum, Taken: AtStart, Default: "(none required)",
		Values: []string{"process", "container", "vm"},
		Desc:   "Refuse to create a sandbox below this verified level; a requirement that cannot be verified fails rather than downgrading.",
	},

	{
		Key: "web.allow_private", Kind: KindBool, Taken: AtStart, Default: "off",
		Desc: "Let a fetch reach private, loopback, link-local and CGNAT addresses, and lift the 80/443 port list; cloud metadata stays blocked either way.",
	}, {
		Key: "web.fetch_max_bytes", Kind: KindInt, Taken: AtStart, Default: "2 MiB", Literal: "2097152",
		Desc: "The download ceiling on one fetch.",
	}, {
		Key: "web.inline_bytes", Kind: KindInt, Taken: AtStart, Default: "16 KiB with an evidence store, 48 KiB without", Literal: "16384",
		Desc: "How much of a fetched page's text one tool result carries; with a store the rest is kept whole and the result says how to read on from the cut.",
	}, {
		Key: "web.fetch_timeout_seconds", Kind: KindInt, Taken: AtStart, Default: "30",
		Desc: "How long one request may take, redirects and the body read included. A wait a host asked for is not charged to it.",
	}, {
		Key: "web.cache_ttl_minutes", Kind: KindInt, Taken: AtStart, Default: "60",
		Desc: "How long a cached response stays fresh.",
	}, {
		Key: "web.allow_hosts", Kind: KindList, Taken: AtStart, Default: "(empty — every host asks the first time)",
		Desc: "Hosts a fetch reaches without asking, in every session; an exact host, never a suffix, so `docs.python.org` does not cover `python.org`.",
	}, {
		Key: "web.deny_hosts", Kind: KindList, Taken: AtStart, Default: "(empty — nothing is refused in advance)",
		Desc: "Hosts no fetch reaches; read before the allow list, before a session grant and before the classifier, and no approval can allow one.",
	}, {
		Key: "web.reputation_off", Kind: KindList, Taken: AtStart, Default: "(empty — every list is read)",
		Values: []string{"builtin", "tranco", "nrd", "disposable", "urlhaus", "stevenblack"},
		Desc:   "Host lists a fetch is not read against: `builtin` is shhh's own short list, `tranco` the popularity ranking, `nrd` newly registered domains, `disposable` throwaway domains, `urlhaus` and `stevenblack` malware and blocking lists. A reading only advises auto mode, and never outranks `allow_hosts` or `deny_hosts`.",
	}, {
		Key: "web.search_provider", Kind: KindEnum, Taken: AtStart, Default: "brave",
		Values: []string{"brave", "searxng"},
		Desc:   "Which backend the web_search tool asks: `brave`, which takes a key, or `searxng`, a self-hosted instance at `search_url`, which takes none.",
	}, {
		Key: "web.search_url", Kind: KindString, Taken: AtStart, Default: "(unset — the searxng backend is not registered)",
		Desc: "The SearXNG instance the web_search tool asks when `search_provider` is `searxng`; a URL with no path of its own is read as the instance's root and asked at /search. The instance must list `json` under `search.formats` in its own settings.",
	}, {
		Key: "web.search_api_key", Kind: KindString, Taken: AtStart, Default: "(unset — web_search is not registered)", Secret: true,
		Desc: "The search backend's key itself, which puts a copy of it in every copy of this file; `search_api_key_env` is the form to prefer.",
	}, {
		Key: "web.search_api_key_env", Kind: KindEnvVar, Taken: AtStart, Default: "(unset — web_search is not registered)",
		Desc: "The environment variable the search backend's key is read from at start, so the file names the key instead of holding it. It is read ahead of `search_api_key`.",
	},

	{
		Key: "lsp.disabled", Kind: KindBool, Taken: AtStart, Default: "off",
		Desc: "Turn the language-server integration off: no servers, no navigation tools, no diagnostics.",
	}, {
		Key: "lsp.request_timeout_seconds", Kind: KindInt, Taken: AtStart, Default: "15",
		Desc: "How long one language-server request may take, the initialize handshake included.",
	}, {
		Key: "lsp.diagnostics_timeout_seconds", Kind: KindInt, Taken: AtStart, Default: "3",
		Desc: "How long an applied edit waits for the server to re-check the file; a check that lands later rides with the next tool result rather than being dropped.",
	},

	{
		Key: "appearance.theme", Kind: KindEnum, Taken: AtTurn, Default: "auto",
		Values: []string{"auto", "dark", "light", "charm", "high-contrast", "colorblind", "catppuccin-mocha", "dracula", "tokyo-night", "gruvbox-dark", "nord", "one-dark", "gruvbox-light", "everforest", "soft"},
		Desc:   "Which colour table every surface draws with: `auto` asks the terminal what its own background is and takes the table chosen for that ground, or name one. It lives in its own file, theme.toml beside this one, and a write goes there.",
	}, {
		Key: "appearance.verbosity", Kind: KindEnum, Taken: AtTurn, Default: "normal",
		Values: []string{"low", "normal", "high"},
		Desc:   "How much the screen explains, one rung for every surface: `low` draws what you act on and little else, `normal` adds the readings, `high` every gloss, hint and field.",
	}, {
		Key: "appearance.mouse", Kind: KindBool, Taken: AtTurn, Default: "on",
		Desc: "Terminal mouse reporting: the wheel scrolls the transcript and shhh selects text itself. Off leaves the terminal its native click-drag selection.",
	}, {
		Key: "appearance.notify", Kind: KindBool, Taken: AtTurn, Default: "on",
		Desc: "Raise a desktop notification when a turn stops while the window is not the one in front.",
	}, {
		Key: "appearance.window_title", Kind: KindBool, Taken: AtTurn, Default: "on",
		Desc: "Name the terminal's own tab after the session. The same switch turns off the file links on a read, write or edit row and a diff heading, which open the file on a cmd-click in a terminal that takes them.",
	}, {
		Key: "appearance.still", Kind: KindBool, Taken: AtTurn, Default: "off",
		Desc: "Draw nothing that moves unless something happened: a spinner is one still mark beside its word, a label does not arrive or glint, a counter lands at once, and a clock is redrawn when its row is and otherwise every ten seconds. The terminal's own cursor blink is the terminal's.",
	}, {
		Key: "appearance.paste_lines", Kind: KindInt, Taken: AtTurn, Signed: true, Default: "10 lines", Literal: "10",
		Desc: "The height past which a paste is staged as an attachment instead of typed into the draft; a negative turns that half of the test off.",
	}, {
		Key: "appearance.paste_columns", Kind: KindInt, Taken: AtTurn, Signed: true, Default: "1000 columns", Literal: "1000",
		Desc: "The width past which a paste is staged as an attachment; a negative turns that half of the test off.",
	}, {
		Key: "appearance.rail_width", Kind: KindString, Taken: AtTurn, Default: "auto",
		Desc: "How many columns the inspector rail takes: `auto`, which widens the rail with the terminal, or a column count for a pane you chose the size of.",
	}, {
		Key: "appearance.full_rail", Kind: KindBool, Taken: AtTurn, Default: "off",
		Desc: "Draw every block of the inspector rail, always: the summary, the turn, the calls, the tools, the context and the spend beside the map. Off keeps the rail to the map and one line of context and spend, and a block appears only while it has something to say.",
	},

	{
		Key: "history.retention_days", Kind: KindInt, Taken: AtStart, Default: "90 days", Literal: "90",
		Desc: "How long a recorded session is kept before startup prunes it.",
	},

	{
		Key: "chats.retention_days", Kind: KindInt, Taken: AtStart, Signed: true, Default: "180 days", Literal: "180",
		Desc: "How long a saved conversation nobody has written to is kept before startup prunes it, with a chat's branches going when it does; it matches the record's window because a record row names a conversation, and a negative keeps every conversation for good.",
	},

	{
		Key: "sessions.inbound", Kind: KindEnum, Taken: AtStart, Default: "(hold under auto, accept otherwise)",
		Values: []string{"accept", "hold", "refuse"},
		Desc:   "What becomes of a line another session sends with `shhh send`: `accept` hands it to the turn as a steer, `hold` puts it on a card to pass on or drop, `refuse` takes nothing. It is never an approval or a command.",
	},

	{
		Key: "reports.retention_days", Kind: KindInt, Taken: AtStart, Default: "90 days", Literal: "90",
		Desc: "How long a generated report page is kept.",
	},

	{
		Key: "observe.retention_days", Kind: KindInt, Taken: AtStart, Default: "180 days", Literal: "180",
		Desc: "How long a session's record and its events are kept before startup prunes them; longer than history's window because a comparison reads back across a change made a quarter ago.",
	},

	{
		Key: "otel.endpoint", Kind: KindString, Taken: AtStart, Default: "(off — the record stays on this machine)",
		Desc: "Where an OTLP collector listens, as a URL with its scheme; each session is sent to it as one span when the session ends.",
	},

	{
		Key: "logs.level", Kind: KindEnum, Taken: AtStart, Default: "info",
		Values: []string{"debug", "info", "warn", "error"},
		Desc:   "How much reaches the diagnostic log: `info` is every mechanism that failed quietly, every call a policy refused and every context trim; `warn` narrows it to what a person has to act on.",
	},

	{
		Key: "agents.model", Kind: KindString, Taken: AtStart, Default: "inherit",
		Desc: "The model every sub-agent runs, unless its role says otherwise; `inherit` is the session's own.",
	}, {
		Key: "agents.drafter_model", Kind: KindString, Taken: AtTurn, Default: "(provider.cheap_model)",
		Desc: "The model `/agents new` drafts a profile on, and `/toolchain` drafts a toolchain declaration on.",
	}, {
		Key: "agents.profiles." + RoleWildcard + ".model", Kind: KindString, Taken: AtStart, Wild: WildRole,
		Default: "(the sub-agent model)",
		Desc:    "The model one role runs — the role is the key's own segment, so any role a spawn names can have one.",
	}, {
		Key: "agents.depth." + RoleWildcard + ".model", Kind: KindString, Taken: AtStart, Wild: WildDepth,
		Default: "(the sub-agent model)",
		Desc:    "The model one level of delegation runs — `2` is a child of this session, `3` a child of that. A role that names its own model outranks it.",
	}, {
		Key: "agents.max_concurrent", Kind: KindInt, Taken: AtStart, Default: "3",
		Desc: "How many children may run at once at one level of delegation; further spawns queue.",
	}, {
		Key: "agents.max_depth", Kind: KindInt, Taken: AtStart, Default: "3",
		Desc: "How deep delegation may go, counting this session as 1: `3` is this session, its children and theirs.",
	}, {
		Key: "agents.max_children", Kind: KindInt, Taken: AtStart, Default: "32",
		Desc: "How many children this session may start in all, wherever in the tree the spawn happened; a finished child keeps its slot.",
	}, {
		Key: "agents.check_slots", Kind: KindInt, Taken: AtStart, Default: "2",
		Desc: "How many checks may run at once across this session — a child's build or test run, a child's quality gate run, and your own gate each take one; the rest wait their turn.",
	}, {
		Key: "agents.worktree_dir", Kind: KindString, Taken: AtStart, Default: "(the system's temporary directory)",
		Desc: "The directory a writer's copy of the checkout is made under, and a parallel sprint lane's; set it where there is room when the temporary directory is a small tmpfs.",
	}, {
		Key: "agents.delegation", Kind: KindEnum, Taken: AtStart, Default: "explicit",
		Values: []string{"off", "explicit", "proactive"},
		Desc:   "When the model starts sub-agents: `off` offers it no orchestration tools, `explicit` delegates when asked to, `proactive` divides work that splits into independent parts. The spawn card is drawn under all three.",
	}, {
		Key: "agents.require_sandbox", Kind: KindBool, Taken: AtStart, Default: "on",
		Desc: "Run a writer's commands contained, and refuse them where no containment mechanism is in force rather than running them unconfined. Off, a writer follows sandbox.require as the session's own commands do.",
	},

	{
		Key: "summary.model", Kind: KindString, Taken: AtTurn, Default: "(provider.cheap_model)",
		Desc: "The model that takes the periodic reading of the session.",
	}, {
		Key: "summary.interval_rounds", Kind: KindInt, Taken: AtTurn, Default: "10",
		Desc: "How many tool rounds pass between two readings; higher is cheaper and staler.",
	}, {
		Key: "summary.min_gap_seconds", Kind: KindInt, Taken: AtTurn, Default: "20",
		Desc: "The floor on wall-clock time between two readings, so a burst of fast rounds cannot rewrite the block repeatedly.",
	}, {
		Key: "summary.timeout_seconds", Kind: KindInt, Taken: AtStart, Default: "20",
		Desc: "How long one reading may take.",
	}, {
		Key: "summary.max_tokens", Kind: KindInt, Taken: AtStart, Default: "8192",
		Desc: "The ceiling on a reading's response, the reasoning it does before answering included.",
	}, {
		Key: "summary.disabled", Kind: KindBool, Taken: AtStart, Default: "off",
		Desc: "Turn the reading off entirely: no requests are made and the rail draws no summary block.",
	}, {
		Key: "summary.headless", Kind: KindBool, Taken: AtStart, Default: "on",
		Desc: "Take readings in a non-interactive run, which is the surface with nobody in front of it.",
	}, {
		Key: "summary.subagents", Kind: KindBool, Taken: AtStart, Default: "on",
		Desc: "Take readings in each spawned child, which has nobody in front of it; turning it off saves a reading per interval per child and leaves a child that has wandered unnoticed until its report.",
	}, {
		Key: "summary.intervene_cooldown_intervals", Kind: KindInt, Taken: AtStart, Signed: true, Default: "2 readings", Literal: "2",
		Desc: "How many reading intervals pass between two verdict-driven interventions.",
	}, {
		Key: "summary.steer_target_chars", Kind: KindInt, Taken: AtStart, Signed: true, Default: "400 characters", Literal: "400",
		Desc: "How much of the instruction a steer quotes back to a drifting turn; a negative quotes it whole.",
	}, {
		Key: "summary.title", Kind: KindBool, Taken: AtStart, Default: "on",
		Desc: "Ask the summary model to name an unnamed session after its first turn, for the saved-chat listings.",
	}, {
		Key: "summary.resume_interval_turns", Kind: KindInt, Taken: AtStart, Signed: true, Default: "3",
		Desc: "How many turns pass between two revisions of the session's standing account, the two sentences the saved-chat listings show under the title; a negative turns it off.",
	},

	{
		Key: "secrets.env", Kind: KindList, Taken: AtStart, Default: "(nothing declared)",
		Desc: "Environment variables to declare as secrets in every session: the model may use the value and never sees it.",
	}, {
		Key: "secrets.env_mask", Kind: KindBool, Taken: AtStart, Default: "on",
		Desc: "Keep variables whose names end in _KEY, _SECRET or _TOKEN out of the environment of the commands the assistant runs, unless secrets.env declares one.",
	},

	{
		Key: "mcp.disabled", Kind: KindBool, Taken: AtStart, Default: "off",
		Desc: "Start no MCP server and register no MCP tool, whatever the file defines.",
	}, {
		Key: "mcp.startup_timeout_seconds", Kind: KindInt, Taken: AtStart, Default: "20",
		Desc: "How long each MCP server has to connect and list its tools; one that has not answered is reported and left out.",
	}, {
		Key: "mcp.call_timeout_seconds", Kind: KindInt, Taken: AtStart, Default: "120",
		Desc: "How long one MCP tool call or resource read has to answer before the session gives it up; a server may override it with its own call_timeout_seconds.",
	}, {
		Key: "mcp.env_mask", Kind: KindBool, Taken: AtStart, Default: "on",
		Desc: "Keep variables whose names end in _KEY, _SECRET or _TOKEN out of the environment a stdio MCP server is started with, unless its own env declares one.",
	},

	{
		Key: "prompts.steer", Kind: KindPath, Taken: AtStart, Default: "(the built-in wording)",
		Desc: "A file whose contents replace the message a drifting turn is given; it may place `{{target}}`, `{{reason}}` and `{{count}}`, how many times this turn the check has said so.",
	}, {
		Key: "prompts.session_steer", Kind: KindPath, Taken: AtStart, Default: "(the built-in wording)",
		Desc: "A file whose contents replace the words a line another session sent is framed in; it may place `{{source}}`, the sending session, and the line follows it.",
	}, {
		Key: "prompts.check_in", Kind: KindPath, Taken: AtStart, Default: "(the built-in wording)",
		Desc: "A file whose contents replace the message a turn that has reached its interval is given; it may place `{{rounds}}` and `{{finished}}`.",
	}, {
		Key: "prompts.summary", Kind: KindPath, Taken: AtStart, Default: "(the built-in wording)",
		Desc: "A file whose contents replace the reading instruction the summarizing model is sent.",
	}, {
		Key: "prompts.classifier", Kind: KindPath, Taken: AtStart, Default: "(the built-in wording)",
		Desc: "A file whose contents replace the instruction auto mode's permission classifier is sent.",
	}, {
		Key: "prompts.account", Kind: KindPath, Taken: AtStart, Default: "(the built-in wording)",
		Desc: "A file whose contents replace the instruction the session's standing account is asked with.",
	}, {
		Key: "prompts.suggestion", Kind: KindPath, Taken: AtStart, Default: "(the built-in wording)",
		Desc: "A file whose contents replace the instruction the next step offered in an empty draft is asked with.",
	}, {
		Key: "prompts.todo_standards", Kind: KindPath, Taken: AtStart, Default: "(the built-in wording)",
		Desc: "A file whose contents replace the sentence every step of a backlog run that changes the tree carries.",
	}, {
		Key: "prompts.todo_research", Kind: KindPath, Taken: AtStart, Default: "(the built-in wording)",
		Desc: "A file whose contents replace what a backlog run's research step is told; it may place `{{item}}` and `{{answers}}`.",
	}, {
		Key: "prompts.todo_implement", Kind: KindPath, Taken: AtStart, Default: "(the built-in wording)",
		Desc: "A file whose contents replace what a backlog run's implement step is told; it may place `{{item}}`, `{{plan}}` and `{{answers}}`.",
	}, {
		Key: "prompts.todo_review", Kind: KindPath, Taken: AtStart, Default: "(the built-in wording)",
		Desc: "A file whose contents replace what a backlog run's review step is told; it may place `{{item}}`, `{{plan}}` and `{{diff}}`.",
	}, {
		Key: "prompts.todo_review_task", Kind: KindPath, Taken: AtStart, Default: "(the built-in wording)",
		Desc: "A file whose contents replace what the reviewer sub-agent is asked; it may place `{{item}}`, `{{plan}}` and `{{diff}}`.",
	}, {
		Key: "prompts.todo_remediate", Kind: KindPath, Taken: AtStart, Default: "(the built-in wording)",
		Desc: "A file whose contents replace what a backlog run's remediate step is told; it may place `{{item}}` and `{{findings}}`.",
	}, {
		Key: "prompts.todo_commit", Kind: KindPath, Taken: AtStart, Default: "(the built-in wording)",
		Desc: "A file whose contents replace what a backlog run's commit step is told; it may place `{{item}}`.",
	},

	{
		Key: "hooks.disabled", Kind: KindBool, Taken: AtStart, Default: "off",
		Desc: "Fire no hook at any seam, whatever the files define.",
	}, {
		Key: "hooks.timeout_seconds", Kind: KindInt, Taken: AtStart, Default: "30",
		Desc: "The longest any hook may take, and the cap on a hook's own timeout; it can be raised no higher than the command timeout, and there is no way to turn it off.",
	},

	{
		Key: "trust.review_disabled", Kind: KindBool, Taken: AtStart, Default: "off",
		Desc: "Start a session on an untrusted or changed checkout without first showing what it declares; the session starts without it, as if you had carried on without, and `shhh trust` still shows the review.",
	},

	{
		Key: "todo.root", Kind: KindPath, Taken: AtStart, Default: "(the project you are in, else the global backlog)",
		Desc: "Where the backlog lives when the working directory is part of no project; a session inside a project always reads that project's backlog.",
	}, {
		Key: "todo.profile", Kind: KindString, Taken: AtStart, Default: "code",
		Desc: "The profile this project's backlog is written in and worked under: what an item is called, which fields it carries, and which steps a run takes; it is looked for in this checkout, then beside your settings, then among the ones built in.",
	}, {
		Key: "todo.model", Kind: KindString, Taken: AtTurn, Default: "(provider.cheap_model)",
		Desc: "The model `/todo add` reads a session into items with and `/todo new` drafts an item on; grooming and sprint planning are turns of the session and run on its model.",
	}, {
		Key: "todo.commit", Kind: KindBool, Taken: AtStart, Default: "on",
		Desc: "End a backlog run in a commit; off leaves the change in the working tree, which is the answer for a directory that is not a repository.",
	}, {
		Key: "todo.item_timeout_minutes", Kind: KindInt, Taken: AtStart, Default: "0 (no cap)", Literal: "0",
		Desc: "How long one item of a sprint may take before it is blocked and the sprint stops; zero leaves it uncapped.",
	}, {
		Key: "todo.sprint_cost_cap_cents", Kind: KindInt, Taken: AtStart, Default: "0 (off)", Literal: "0",
		Flag: "--cost-cap",
		Desc: "Priced spend, in cents, across a whole sprint after which it starts no further item; provider.cost_cap_cents still bounds each item's own session.",
	}, {
		Key: "todo.groom_stale_commits", Kind: KindInt, Taken: AtStart, Default: "the profile's own", Literal: "0",
		Desc: "How far an item's last reading may fall behind — in whatever the profile measures staleness by — before the backlog says so; unset keeps the profile's own threshold, and a negative number turns the warning off.",
	}, {
		Key: "todo.checkpoint_every", Kind: KindInt, Taken: AtStart, Default: "0 (off)", Literal: "0",
		Desc: "After this many landings a parallel sprint stops taking items, lets the lanes in flight reach their next step, runs todo.checkpoint_suite on the checkout, and goes on when it passes; zero runs no checkpoint.",
	}, {
		Key: "todo.checkpoint_suite", Kind: KindString, Taken: AtStart, Default: "(none)",
		Desc: "The quality suite a sprint's checkpoint runs on the checkout, named as .shhh/quality.json names it; a check that fails twice, the second time alone, ends the sprint blocked.",
	},

	{
		Key: "commit.secret_ignore", Kind: KindList, Taken: AtStart, Default: "(empty — every file is read)",
		Desc: "Path globs of the files whose credential shapes are there on purpose, such as test fixtures; a commit that adds a shape anywhere else is refused, and one in a file named here is drawn dim on the card and committed.",
	},
	{
		Key: "commit.trailers", Kind: KindList, Taken: AtStart, Default: "(empty — a commit ends with its message)",
		Desc: "`Key: value` lines shhh appends once to every commit it makes, after a blank line, such as a Co-Authored-By line; the commit stage's model is told they are added for it and does not write them, and a line that is not a key and a value is refused at load.",
	},
}

// Settings is every key the file holds, in the order the file's tables run.
func Settings() []Setting { return settings }

// Lookup is the setting a key names. A per-role key resolves to the wildcard
// entry with the role filled in, so the caller gets the key it asked about
// rather than the pattern.
func Lookup(key string) (Setting, bool) {
	if strings.Contains(key, RoleWildcard) {
		return Setting{}, false
	}
	for _, s := range settings {
		if s.Key == key {
			return s, true
		}
		if matchWild(s.Key, key) {
			s.Key = key
			return s, true
		}
	}
	return Setting{}, false
}

// matchWild reports whether a concrete key is the pattern with its wildcard
// segment filled in by a name. An empty name is not a name: it would put a
// profile under the empty role, which nothing could ever spawn.
func matchWild(pattern, key string) bool {
	p, k := strings.Split(pattern, "."), strings.Split(key, ".")
	if len(p) != len(k) || !strings.Contains(pattern, RoleWildcard) {
		return false
	}
	for i := range p {
		switch {
		case p[i] == RoleWildcard:
			if k[i] == "" {
				return false
			}
		case p[i] != k[i]:
			return false
		}
	}
	return true
}

// RenamedKey is the key a key that moved is now spelled as, or "" when it did
// not move: a person who types the old spelling is told the new one rather
// than told it is unknown. It answers from the rename table and nothing else.
// A pattern — any `agents.<x>_model` read as a role's profile model — would
// map away a real `agents.*_model` key the day one is added, as
// `agents.drafter_model` already is.
func RenamedKey(key string) string {
	if r, ok := renameOf(key); ok {
		return r.To
	}
	return ""
}

// Nearest is the known key within an edit or two of an unknown one, or "" when
// nothing is close. It is the same offer a misspelled key in the file gets, so
// `config get behaviour.shell` and a file holding it read the same.
func Nearest(key string) string {
	best, bestDist := "", keyDistance(key)+1
	for _, s := range settings {
		name := s.shown()
		if d := editDistance(key, name); d < bestDist || (d == bestDist && name < best) {
			best, bestDist = name, d
		}
	}
	return best
}

// UnknownKeyMessage is the sentence a key no setting reads gets, wherever it
// was typed: the key, and the one it was probably meant to be. A key that was
// renamed says so instead, because "unknown" would be a lie about a setting
// the person still has.
func UnknownKeyMessage(key string) string {
	if to := RenamedKey(key); to != "" {
		return fmt.Sprintf("config key %s: renamed, set %s instead", key, to)
	}
	msg := "unknown config key: " + key
	if near := Nearest(key); near != "" {
		msg += fmt.Sprintf(" (did you mean %q?)", near)
	}
	return msg
}

// Set applies one value, as a person typed it, to the setting a key names.
// The value is parsed for the type the setting has and nothing is written
// when the parse fails: the alternative is a key that reports success and
// holds a number nobody chose, which for a retention key means the next
// startup prunes everything
// (docs/capabilities/configuration.md#a-value-is-refused-before-it-is-written).
//
// The words a value may be — a permission mode, a reasoning level, a
// containment profile — are not judged here. Those vocabularies belong to the
// packages that own them, and this one imports none of them; the surface that
// writes a config value checks them before it calls this.
func Set(cfg *Config, key, value string) error {
	s, ok := Lookup(key)
	if !ok {
		return fmt.Errorf("%s", UnknownKeyMessage(key))
	}
	return atField(reflect.ValueOf(cfg).Elem(), strings.Split(key, "."), func(f reflect.Value) error {
		return s.store(f, key, value)
	})
}

// store parses the value for the type of the field the key names and puts it
// there. The switch is over Go types rather than over keys, which is the
// whole point of the table: a new key of a type already here is one row and
// no new parse, and a key whose type nothing here handles fails loudly at the
// one place that would otherwise have silently ignored it.
//
// The two pointer types keep unset apart from the zero value, which is what
// the keys whose default is not their zero need: a pointer to false is
// `mouse = false`, and a nil is mouse reporting doing whatever it does when
// nobody said.
func (s Setting) store(f reflect.Value, key, value string) error {
	switch p := f.Addr().Interface().(type) {
	case *string:
		*p = value
	case *[]string:
		*p = splitList(value)
	case *bool:
		b, err := boolValue(key, value)
		if err != nil {
			return err
		}
		*p = b
	case **bool:
		b, err := triState(key, value)
		if err != nil {
			return err
		}
		*p = b
	case *int:
		n, err := intValue(key, value, s.Signed)
		if err != nil {
			return err
		}
		*p = n
	case *int64:
		n, err := intValue(key, value, s.Signed)
		if err != nil {
			return err
		}
		*p = int64(n)
	case **int:
		n, err := optionalCount(key, value, s.Signed)
		if err != nil {
			return err
		}
		*p = n
	default:
		return fmt.Errorf("config key %s: no parser for a %s", key, f.Type())
	}
	return nil
}

// ValueError is a value that is not the shape the key it was given to takes.
// It names both, because the two questions a refused write raises are which
// key was refused and what it wanted instead, and an error that answers
// neither leaves the person guessing at a file they cannot see the effect of
// (docs/capabilities/configuration.md#a-value-is-refused-before-it-is-written).
type ValueError struct {
	Key   string
	Value string
	// Want is the shape, phrased to follow "is not": "a whole number",
	// "true or false".
	Want string
}

func (e *ValueError) Error() string {
	return fmt.Sprintf("config key %s: %q is not %s", e.Key, e.Value, e.Want)
}

// intValue parses a number as a person types it; empty is unset. signed says
// the key has a meaning for a negative, and without it one is refused rather
// than stored.
func intValue(key, value string, signed bool) (int, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(value)
	if err != nil {
		return 0, &ValueError{Key: key, Value: value, Want: "a whole number"}
	}
	if n < 0 && !signed {
		return 0, &ValueError{Key: key, Value: value, Want: "a whole number, zero or above"}
	}
	return n, nil
}

// boolValue parses a boolean the way Go reads one — true/false, t/f, 1/0 and
// their capitalisations — and refuses everything else. `yes` and `on` are
// among the everything else on purpose: they are words a person reasonably
// types, and a parser that quietly answered false for them is how a key
// nobody could see turned itself off.
func boolValue(key, value string) (bool, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return false, nil
	}
	b, err := strconv.ParseBool(value)
	if err != nil {
		return false, &ValueError{Key: key, Value: value, Want: "true or false"}
	}
	return b, nil
}

// triState is a tri-state key's value: nil for an empty value, so that a
// reset puts the key back to unset — the default, whatever it is — rather
// than to false, which for a key that is on when unset would be the opposite
// of what a reset means.
func triState(key, value string) (*bool, error) {
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	b, err := boolValue(key, value)
	if err != nil {
		return nil, err
	}
	return &b, nil
}

// optionalCount parses a count whose unset is not its zero: empty is a key
// the file does not hold, and a written zero is the number nought. It is
// triState's integer, for a setting where turning the feature off and
// leaving it alone are two different requests.
//
// It takes signed for the reason the plain integers do rather than assuming
// it: a key that says in the table that a negative means something and then
// had it refused here would be a table that lies about what it accepts.
func optionalCount(key, value string, signed bool) (*int, error) {
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	n, err := intValue(key, value, signed)
	if err != nil {
		return nil, err
	}
	return &n, nil
}

// splitList parses a comma-separated config value into its non-empty,
// trimmed entries; an empty value clears the list.
func splitList(value string) []string {
	var list []string
	for _, part := range strings.Split(value, ",") {
		if p := strings.TrimSpace(part); p != "" {
			list = append(list, p)
		}
	}
	return list
}

// Value is what a config holds for a key, in the words the file would write,
// and whether anything set it. It is what every surface reads a setting with:
// the screen compares it against the loaded file to say where a value came
// from, and the listing prints it.
//
// A list is joined with commas because that is how `config set` takes one
// back, so what the listing prints round-trips.
func Value(cfg Config, key string) (text string, set bool) {
	f, ok := fieldAt(reflect.ValueOf(cfg), strings.Split(key, "."))
	if !ok {
		return "", false
	}
	return readField(f)
}

// readField is one field as text, and whether anything set it. Unset is the
// zero value for the plain types and a nil for the three pointers, which is
// the distinction those pointers exist to keep: `mouse = false` is a person's
// answer and an absent key is not.
func readField(f reflect.Value) (string, bool) {
	switch v := f.Interface().(type) {
	case string:
		return v, v != ""
	case []string:
		return strings.Join(v, ", "), len(v) > 0
	case bool:
		if !v {
			return "", false
		}
		return "true", true
	case *bool:
		if v == nil {
			return "", false
		}
		return strconv.FormatBool(*v), true
	case int:
		if v == 0 {
			return "", false
		}
		return strconv.Itoa(v), true
	case int64:
		if v == 0 {
			return "", false
		}
		return strconv.FormatInt(v, 10), true
	case *int:
		if v == nil {
			return "", false
		}
		return strconv.Itoa(*v), true
	}
	return "", false
}

// errNoField is a table entry whose key names no field of Config, which a
// test forbids and nothing else can produce: Set has already found the key in
// the table by the time it walks for the field. It is an error rather than a
// panic because the alternative to failing here is writing nowhere and
// reporting success.
var errNoField = errors.New("no such field")

// atField hands the field a key names to use, as a value that can be
// assigned. It is the write walk; reading one takes fieldAt, which touches
// nothing.
//
// A map on the way — the per-role agent profiles — is copied out, edited and
// put back, because a value inside a Go map has no address and the
// alternative would be a second way of writing a setting, for one key. The
// map itself is replaced by a copy of itself first, and that is not
// housekeeping: a Config is copied by value and its maps are not, so writing
// straight into one would change every other copy along with this one. The
// config screen holds two — what it loaded and what it has staged — and
// compares them to say whether a row is in the file yet, so a shared map
// would make a staged role model read as already written and then not write
// it.
func atField(v reflect.Value, path []string, use func(reflect.Value) error) error {
	if len(path) == 0 {
		return use(v)
	}
	seg := path[0]
	switch v.Kind() {
	case reflect.Map:
		if !v.CanSet() {
			return errNoField
		}
		next := reflect.MakeMap(v.Type())
		for _, k := range v.MapKeys() {
			next.SetMapIndex(k, v.MapIndex(k))
		}
		held := reflect.New(v.Type().Elem()).Elem()
		if at := next.MapIndex(reflect.ValueOf(seg)); at.IsValid() {
			held.Set(at)
		}
		if err := atField(held, path[1:], use); err != nil {
			return err
		}
		next.SetMapIndex(reflect.ValueOf(seg), held)
		v.Set(next)
		return nil
	case reflect.Struct:
		i, ok := fieldIndex(v.Type(), seg)
		if !ok {
			return errNoField
		}
		return atField(v.Field(i), path[1:], use)
	}
	return errNoField
}
