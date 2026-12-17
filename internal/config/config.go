// Package config loads and writes shhh's settings. Every value resolves
// most-specific-first — flag, environment, the checkout's file, the user's,
// default — and no setting reverses that order, because a user who can
// predict where a value came from can fix it
// (docs/capabilities/configuration.md#two-files-one-resolution-order).
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/rfizzle/shhh/internal/hook"
)

type Config struct {
	Provider   ProviderConfig   `toml:"provider"`
	Behavior   BehaviorConfig   `toml:"behavior"`
	Sandbox    SandboxConfig    `toml:"sandbox"`
	Web        WebConfig        `toml:"web"`
	LSP        LSPConfig        `toml:"lsp"`
	Appearance AppearanceConfig `toml:"appearance"`
	History    HistoryConfig    `toml:"history"`
	Chats      ChatsConfig      `toml:"chats"`
	Sessions   SessionsConfig   `toml:"sessions"`
	Reports    ReportsConfig    `toml:"reports"`
	Observe    ObserveConfig    `toml:"observe"`
	Otel       OtelConfig       `toml:"otel"`
	Logs       LogsConfig       `toml:"logs"`
	Agents     AgentsConfig     `toml:"agents"`
	Summary    SummaryConfig    `toml:"summary"`
	Secrets    SecretsConfig    `toml:"secrets"`
	MCP        MCPConfig        `toml:"mcp"`
	Prompts    PromptsConfig    `toml:"prompts"`
	Todo       TodoConfig       `toml:"todo"`
	Commit     CommitConfig     `toml:"commit"`
	Hooks      HooksConfig      `toml:"hooks"`
	Trust      TrustConfig      `toml:"trust"`
}

// TrustConfig is how a checkout's own declarations are put to the person
// before they load (docs/capabilities/approvals-and-safety.md#the-review-before-the-session).
type TrustConfig struct {
	// ReviewDisabled starts a session on an untrusted or changed checkout
	// without the review: it starts withheld or held, as it would have had
	// the person carried on without, and `shhh trust` still reviews.
	ReviewDisabled bool `toml:"review_disabled"`
}

// HooksConfig is the user's own hooks: their own commands at the seams a
// session already has. The entries are a table each, keyed by a name the
// person picks, so a diagnostic and the doctor row can say which one — and so
// an entry copied into a checkout's own hooks file keeps the name it had
// (docs/capabilities/hooks.md#where-a-hook-is-written).
type HooksConfig struct {
	// Disabled fires nothing, whatever the files define. It is the answer for
	// a session where a hook is misbehaving and the person wants the session
	// rather than the hook.
	Disabled bool `toml:"disabled"`
	// TimeoutSeconds is the longest any hook may take, and the cap on a
	// hook's own timeout. Zero takes the session's command ceiling, which is
	// what a hook is: a command the session runs with nobody watching it.
	TimeoutSeconds int `toml:"timeout_seconds"`
	// Entries are the hooks themselves, keyed by name.
	Entries map[string]hook.Entry `toml:"entries"`
}

// TodoConfig is what a backlog run does when it is not told otherwise.
type TodoConfig struct {
	// Root is the directory a backlog lives under when the working
	// directory is part of no project — no shhh directory above it and no
	// repository around it. It is only ever the last word before the global
	// backlog: a session standing inside a project reads that project's
	// backlog, because a setting that could move the backlog out of a
	// checkout would give two terminals in one checkout two different lists.
	//
	// It is a path rather than a name because it is a place on this machine
	// and not a thing shhh ships, and it is a user setting rather than a
	// checkout's: a checkout that stated it would be stating where a backlog
	// goes for everyone who clones it.
	// See docs/capabilities/todo.md#where-the-backlog-lives.
	Root string `toml:"root"`
	// Profile names the profile this project's backlog is written in and
	// worked under — what an item is called, which fields it carries, and
	// which steps a run of it takes. Unset is the profile a checkout of code
	// has always run, because that is the backlog shhh shipped with and a
	// project that says nothing has one of those.
	//
	// It is a name rather than a path: a profile is a directory of a table
	// and its wordings, and a path in a checkout's settings file is a path
	// in every clone of it. The name is resolved against the checkout's own
	// directory, the person's, and the profiles built into the binary, in
	// that order.
	// See docs/capabilities/todo.md#a-profile-says-what-the-work-is.
	Profile string `toml:"profile"`
	// Model is the model `/todo add` reads a session into items with and
	// `/todo new` drafts one from a sentence on. Empty means the session's
	// own: both are a judgement about the work, not a status line. Grooming
	// and sprint planning are turns of the session and run on its model.
	Model string `toml:"model"`
	// Commit says whether a run ends in a commit. Unset is a commit,
	// because a commit is what the runner treats as done and an item
	// archived beside an uncommitted tree is an item that says it landed
	// and did not. False ends the run after the review and leaves the
	// change in the working tree, which is the answer for a directory that
	// is not a repository and for a project whose commits are made
	// elsewhere. See
	// docs/capabilities/todo.md#a-run-is-turns-with-gates-between-them.
	Commit *bool `toml:"commit"`
	// ItemTimeoutMinutes bounds how long one item of a sprint may take
	// before the sprint gives up on it. Zero is no cap, which is the
	// default: the cap ends a run whose work is already in the tree, and
	// how long is too long for an item is a fact about the project's
	// checks and its provider rather than about shhh. It is read at the
	// boundary between two of the run's stages, so it bounds the item
	// rather than cutting a turn in half and leaving a tree nothing has
	// read.
	// See docs/capabilities/todo.md#a-sprint-is-runs-with-a-session-between-them.
	ItemTimeoutMinutes int `toml:"item_timeout_minutes"`
	// SprintCostCapCents is the most a whole sprint may spend, in cents.
	// Zero is no ceiling, which is the default. It is the set's bound and
	// not a session's: provider.cost_cap_cents stops a request inside one
	// item's session, and this stops the sprint taking another item once
	// what the finished ones cost has reached it.
	// See docs/capabilities/todo.md#a-sprint-is-runs-with-a-session-between-them.
	SprintCostCapCents int `toml:"sprint_cost_cap_cents"`
	// GroomStaleCommits is how far an item's last reading may fall behind
	// before the surfaces say so. Zero — the unset value — leaves the
	// threshold the profile states; a positive number replaces it, and a
	// negative one turns the warning off, for a project that keeps its
	// backlog current by hand. What the number counts is the profile's, so
	// a backlog measured in days reads this key in days; it keeps the word
	// commits in its name because renaming a setting silently drops what
	// every file that already set it says.
	// See docs/capabilities/todo.md#an-item-is-checked-before-it-is-worked.
	GroomStaleCommits int `toml:"groom_stale_commits"`
	// CheckpointEvery is how many landings a parallel sprint makes between
	// runs of the suite CheckpointSuite names. Zero, the default, runs none.
	// A suite is spent on the checkout rather than on a lane's copy, because
	// what it finds is drift between landings that each passed alone.
	// See docs/capabilities/todo.md#a-sprint-can-work-several-items-at-once.
	CheckpointEvery int `toml:"checkpoint_every"`
	// CheckpointSuite is the quality suite a checkpoint runs, by the name
	// the project's quality file gives it. Empty with a count set blocks the
	// sprint at the first checkpoint rather than skipping it.
	CheckpointSuite string `toml:"checkpoint_suite"`
}

// CommitConfig is what a commit shhh makes is told about this checkout.
type CommitConfig struct {
	// SecretIgnore is the path globs of the files whose credential shapes
	// are there on purpose — a scrub's test fixtures, a documented example
	// key. A commit that adds a shape anywhere else is refused; one in a
	// file this names is drawn dim on the card and committed. It is a
	// checkout's key because what is a fixture is a fact about the tree.
	// See docs/capabilities/secrets.md#a-secret-does-not-get-committed.
	SecretIgnore []string `toml:"secret_ignore"`
	// Trailers are the `Key: value` lines shhh appends to every commit it
	// makes, once, after a blank line: the person's rule about what a commit
	// ends with, kept by the program rather than guessed by the model from
	// history. A line that is not a key and a value is refused at load.
	// See docs/capabilities/todo.md#a-run-is-turns-with-gates-between-them.
	Trailers []string `toml:"trailers"`
}

// trailerLine is what a trailer is: a token key, a colon, a space and a
// value, the shape a commit trailer is read in.
var trailerLine = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]*: \S.*$`)

// checkTrailers refuses a commit.trailers line that is not `Key: value`,
// naming it. A malformed line would otherwise be appended to a commit as
// prose, in a place nothing reads it back.
func checkTrailers(path string, c Config) error {
	for _, l := range c.Commit.Trailers {
		if !trailerLine.MatchString(l) {
			return fmt.Errorf("config %s: commit.trailers: %q is not a \"Key: value\" line", path, l)
		}
	}
	return nil
}

// normaliseDenyExtra makes every sandbox.deny_extra entry an absolute, cleaned
// path, once, so the sandbox, the in-process readers and the working scope
// each receive a path they can compare and none needs handling of its own. A
// leading ~ is the home directory; an entry that is not absolute after that,
// or is empty, is refused naming the key and the entry, because a path the
// consumers would read against whatever directory they happen to run in masks
// something other than what the person meant, silently.
func normaliseDenyExtra(path string, c *Config) error {
	if len(c.Sandbox.DenyExtra) == 0 {
		return nil
	}
	home, _ := os.UserHomeDir()
	out := make([]string, 0, len(c.Sandbox.DenyExtra))
	for _, e := range c.Sandbox.DenyExtra {
		p := e
		switch {
		case p == "~":
			p = home
		case strings.HasPrefix(p, "~/") || strings.HasPrefix(p, "~"+string(filepath.Separator)):
			p = filepath.Join(home, p[2:])
		}
		if p == "" || !filepath.IsAbs(p) {
			return fmt.Errorf("config %s: sandbox.deny_extra: %q is not an absolute path or a ~ path", path, e)
		}
		out = append(out, filepath.Clean(p))
	}
	c.Sandbox.DenyExtra = out
	return nil
}

// PromptsConfig names files whose contents replace shhh's own wordings. The
// mechanism stays in the code and the sentences come out of it, so tuning
// how a session is steered costs an edit and a restart rather than a build
// (docs/capabilities/configuration.md#the-mechanism-is-code-its-wording-is-configuration).
//
// A path that cannot be read stops the session with the path and the reason.
// The failure it guards against is a session running the built-in wording
// while its operator believes it is running theirs, and no later reading of
// the record recovers from that.
type PromptsConfig struct {
	// Steer is the message a drifting turn is given. It may name
	// `{{target}}`, the instruction the turn was judged against,
	// `{{reason}}`, the reading's own account of the departure, and
	// `{{count}}`, how many times this turn the check has said so — a
	// wording that leaves that out is told it in a sentence of the
	// mechanism's own from the second steer on.
	Steer string `toml:"steer,omitempty"`
	// CheckIn is the message a turn that has reached its interval is given.
	// It may name `{{rounds}}` and `{{finished}}`, the closing line that
	// differs between a session and a sub-agent.
	CheckIn string `toml:"check_in,omitempty"`
	// Summary is the reading instruction the summarizing model is sent. The
	// digest it judges is appended after it, and takes no placeholders.
	Summary string `toml:"summary,omitempty"`
	// Classifier is the instruction auto mode's permission classifier is
	// sent. The proposed call is appended after it, and takes no
	// placeholders.
	Classifier string `toml:"classifier,omitempty"`
	// SessionSteer is the wording a line another session sent is framed in
	// before it joins the conversation. It may name `{{source}}`, the
	// sending session; the line itself follows it whatever it says.
	SessionSteer string `toml:"session_steer,omitempty"`
	// Account is the instruction the standing account of a session is asked
	// with. The previous account and the exchange it revises are appended
	// after it, and it takes no placeholders.
	Account string `toml:"account,omitempty"`
	// Suggestion is the instruction the next step offered in an empty draft
	// is asked with. The evidence it reads is appended after it, and it
	// takes no placeholders.
	Suggestion string `toml:"suggestion,omitempty"`

	// The backlog runner's stage instructions. Each names a file that
	// replaces what one stage of a run tells the model; the blocks the run
	// hands the model and the answer shape it reads back are the runner's
	// and are placed and appended whatever the file says
	// (docs/capabilities/todo.md#the-stage-prompts-are-yours-to-edit).
	//
	// TodoStandards is a key of its own rather than a line inside each of
	// the others because it is one sentence shared by every stage that
	// changes the tree, and it is the line a project most often has to
	// change: a monorepo's own conventions, a language the sentence does
	// not fit.
	TodoStandards string `toml:"todo_standards,omitempty"`
	// TodoResearch may name `{{item}}` and `{{answers}}`.
	TodoResearch string `toml:"todo_research,omitempty"`
	// TodoImplement may name `{{item}}`, `{{plan}}` and `{{answers}}`.
	TodoImplement string `toml:"todo_implement,omitempty"`
	// TodoReview may name `{{item}}`, `{{plan}}` and `{{diff}}`, which for
	// the stage that reads the change itself is the instruction that finds
	// it.
	TodoReview string `toml:"todo_review,omitempty"`
	// TodoReviewTask is the reviewer child's, and may name the same three;
	// `{{diff}}` there is the change itself, since the child has no
	// commands to go and read it with.
	TodoReviewTask string `toml:"todo_review_task,omitempty"`
	// TodoRemediate may name `{{item}}` and `{{findings}}`.
	TodoRemediate string `toml:"todo_remediate,omitempty"`
	// TodoCommit may name `{{item}}`. The sentence about the repository's
	// own commit style follows it whatever the file says, because whether
	// there is a history to read one out of is a fact about the machine.
	TodoCommit string `toml:"todo_commit,omitempty"`
}

// Todo is the file a key names for one of a run's step wordings, and empty
// for a step no key here has. The keys are the built-in run's step names; a
// run whose steps a project states for itself has more of them than a
// settings file has fields for, and those are found by convention under a
// prompts directory — which is how a wording is found in the ordinary case
// either way (docs/capabilities/todo.md#the-stage-prompts-are-yours-to-edit).
func (p PromptsConfig) Todo(key string) string {
	switch key {
	case "standards":
		return p.TodoStandards
	case "research":
		return p.TodoResearch
	case "implement":
		return p.TodoImplement
	case "review":
		return p.TodoReview
	case "review_task":
		return p.TodoReviewTask
	case "remediate":
		return p.TodoRemediate
	case "commit":
		return p.TodoCommit
	}
	return ""
}

// MCPConfig is the user's MCP servers and how they are started. shhh
// speaks the protocol only: a server is a command or a URL, and whatever
// authorisation a remote one wants is the job of the forwarder the user put
// in front of it (docs/capabilities/mcp.md#shhh-speaks-the-protocol-and-nothing-else).
type MCPConfig struct {
	// Disabled starts no server and registers no tool, whatever is defined.
	Disabled bool `toml:"disabled"`
	// StartupTimeoutSeconds bounds each server's connect and tool listing
	// (default 20). A server that has not answered by then is reported and
	// left out; the session starts without it.
	StartupTimeoutSeconds int `toml:"startup_timeout_seconds"`
	// CallTimeoutSeconds bounds one tool call or resource read on any
	// server that did not name its own (default 120). It is separate from
	// the startup bound because a connect either happens at once or is a
	// server that will not start, while a call is work: a session with a
	// slow tool raises this one and leaves the other alone. A prompt is
	// not one of these — a person is sitting on the command they typed,
	// and it has a much shorter bound of its own.
	CallTimeoutSeconds int `toml:"call_timeout_seconds"`
	// EnvMask keeps the variables that hold a credential by convention out
	// of the environment a stdio server is started with. Unset means on:
	// a server is a program someone else wrote, and the one it names by
	// `${NAME}` is the one it was meant to have.
	EnvMask *bool `toml:"env_mask"`
	// Servers are the user's own definitions, keyed by name.
	Servers map[string]MCPServer `toml:"servers"`
}

// MCPServer is one server definition as written in the config file. A
// command makes a stdio server; a url makes a remote one.
type MCPServer struct {
	// Command and Args are the argv of a stdio server; Env is added to its
	// environment. `${NAME}` anywhere in a value is read from the
	// environment at startup, and an unset name keeps the server from
	// starting rather than sending an empty value.
	Command string            `toml:"command,omitempty"`
	Args    []string          `toml:"args,omitempty"`
	Env     map[string]string `toml:"env,omitempty"`
	// URL reaches a remote server over streamable HTTP, or SSE when Type
	// says so. Headers go on every request — a token belongs here as an
	// environment reference, never as the value
	// (docs/capabilities/mcp.md#a-value-in-the-file-is-a-value-in-a-backup).
	URL     string            `toml:"url,omitempty"`
	Headers map[string]string `toml:"headers,omitempty"`
	// Type is "stdio", "http" (the default for a url) or "sse".
	Type string `toml:"type,omitempty"`
	// Tools names the server's own tools to register, and unset registers
	// every tool it lists. A server with ninety of them otherwise puts
	// ninety schemas in the prefix of every request for the whole session
	// (docs/capabilities/mcp.md#a-large-server-is-taken-in-part).
	Tools []string `toml:"tools,omitempty"`
	// ReadOnly is the user's statement that nothing this server does needs
	// an answer: its tools run the way a file read does, and it is the only
	// kind of server a conversation takes. The server's own read-only hints
	// are shown and grant nothing
	// (docs/capabilities/mcp.md#a-server-cannot-vouch-for-itself).
	ReadOnly bool `toml:"read_only,omitempty"`
	// Disabled keeps the definition and starts nothing.
	Disabled bool `toml:"disabled,omitempty"`
	// TimeoutSeconds overrides the startup timeout for this server.
	TimeoutSeconds int `toml:"timeout_seconds,omitempty"`
	// CallTimeoutSeconds bounds one request to this server, overriding
	// mcp.call_timeout_seconds. A number written here is the person saying
	// this server is the slow one, so it wins over the session's default
	// rather than the other way round.
	CallTimeoutSeconds int `toml:"call_timeout_seconds,omitempty"`
}

// SecretsConfig names the values the model may use but never see. Only
// names live here: the values come from the environment at session start,
// because a config file is read by more things than shhh and a token in it
// is a token in a backup.
// See docs/capabilities/secrets.md#where-a-value-comes-from.
type SecretsConfig struct {
	// Env names environment variables to declare as secrets in every
	// session; one that is unset is skipped with a warning.
	Env []string `toml:"env"`
	// EnvMask keeps the variables that hold a credential by convention out
	// of the environment an assistant command inherits. Unset means on: the
	// machine shhh runs on is a developer's, its environment is full of
	// tokens nobody meant to lend to a model, and Env is the list of the
	// ones that were meant.
	EnvMask *bool `toml:"env_mask"`
}

// SummaryConfig tunes the session summary: the periodic reading a
// cheap model takes of the session, drawn as the inspector rail's SUMMARY
// block. It is its own section rather than more `behavior.summary_*` keys
// because auto-steering's knobs land beside these ones.
type SummaryConfig struct {
	// Model is the summarizing model. Empty means the provider's own small
	// model, and the session model where the provider names none — the same
	// rule behavior.classifier_model follows.
	Model string `toml:"model"`
	// IntervalRounds is how many tool rounds pass between readings (default
	// 10). Higher is cheaper and staler.
	IntervalRounds int `toml:"interval_rounds"`
	// MinGapSeconds floors the wall-clock time between two readings (default
	// 20), so a burst of fast rounds cannot rewrite the block repeatedly.
	MinGapSeconds int `toml:"min_gap_seconds"`
	// TimeoutSeconds bounds one reading (default 20).
	TimeoutSeconds int `toml:"timeout_seconds,omitempty"`
	// MaxTokens caps a reading's response, the reasoning it does before
	// answering included (default 8192).
	MaxTokens int `toml:"max_tokens"`
	// Disabled turns the mechanism off entirely: no requests are made and the
	// block is never drawn.
	Disabled bool `toml:"disabled"`
	// Headless takes readings in a non-interactive run (`shhh code -p`).
	// Unset means on: a headless run costs one reading per interval, the same
	// as a session, and it is the surface with nobody in front of it — the
	// verdict is the only thing that can tell it that it has drifted or that
	// it already has what it needs.
	Headless *bool `toml:"headless"`
	// Subagents takes readings in each spawned sub-agent. Unset means off,
	// and the reason is arithmetic rather than principle: a fan-out of six
	// children is six more readings per interval, so this one is opt-in even
	// though a child is exactly as unwatched as a headless run.
	Subagents *bool `toml:"subagents"`
	// InterveneCooldownIntervals is how many reading intervals must pass
	// between two verdict-driven interventions (default 2, which any
	// non-positive keeps). It is counted in intervals rather than rounds so
	// it scales with whatever the reading interval is set to.
	InterveneCooldownIntervals int `toml:"intervene_cooldown_intervals"`
	// SteerTargetChars bounds the instruction a steer quotes back to a
	// drifting turn (default 400); any negative quotes it whole. It sits
	// here rather than under behavior because what a steer is worth is a
	// question about the reading that produced it.
	SteerTargetChars int `toml:"steer_target_chars"`
	// Title asks the summary model to name an unnamed session after its
	// first turn, for the saved-chat listings. Unset means on: the model
	// that answers always resolves down the bounded-call chain, and a
	// listing of timestamps is the failure the title exists to prevent. A
	// name the user gives a session always wins over it.
	Title *bool `toml:"title"`
	// ResumeIntervalTurns is how many turns pass between two revisions of
	// the session's standing account — the two sentences every saved-chat
	// listing shows under the title (default 3). Any negative turns the
	// account off, and so does Disabled.
	// See docs/capabilities/sessions-and-memory.md#a-title-you-did-not-write.
	ResumeIntervalTurns int `toml:"resume_interval_turns"`
}

// LSPConfig tunes the language-server integration `shhh code` uses for
// diagnostics and the navigation tools. Servers are auto-detected on PATH
// (gopls, rust-analyzer, typescript-language-server, pyright); none found
// means the integration is a clean no-op.
type LSPConfig struct {
	// Disabled turns the LSP integration off entirely: no servers started, no
	// navigation tools registered, no diagnostics.
	Disabled bool `toml:"disabled"`
	// RequestTimeoutSeconds bounds each server request, including the
	// initialize handshake (default 15).
	RequestTimeoutSeconds int `toml:"request_timeout_seconds"`
	// DiagnosticsTimeoutSeconds is how long an applied edit waits for the
	// server to re-check the file before moving on (default 3). Raising it
	// buys nothing that waiting does not: a check that lands after it is held
	// and delivered with the next tool result rather than dropped, which is
	// why the default stays short enough not to be felt.
	// See docs/capabilities/coding-agent.md#diagnostics-that-arrive-late-still-arrive.
	DiagnosticsTimeoutSeconds int `toml:"diagnostics_timeout_seconds"`
}

// WebConfig tunes the guarded web tools `shhh code` registers.
type WebConfig struct {
	// AllowPrivate permits fetching private, loopback, link-local, and CGNAT
	// addresses (for intranet or local-dev targets) and lifts the 80/443 port
	// allowlist. Cloud metadata endpoints stay blocked regardless.
	AllowPrivate bool `toml:"allow_private"`
	// FetchMaxBytes is the download ceiling per fetch (default 2 MiB).
	FetchMaxBytes int64 `toml:"fetch_max_bytes"`
	// InlineBytes is how much of a fetched page's text one tool result
	// carries into the conversation (default 16 KiB where the session keeps
	// an evidence store, 48 KiB where it does not). It bounds what a page
	// costs to look at, not what was read: with a store the rest of the page
	// is one evidence read away, which is why the default is the smaller
	// number there.
	// See docs/capabilities/evidence.md#a-page-is-kept-whole.
	InlineBytes int `toml:"inline_bytes"`
	// FetchTimeoutSeconds bounds one request including redirects and the
	// body read (default 30). A wait a refusing host asked for is served
	// outside it: the ceiling is how long a request may take, not how long
	// the session may be told to come back later.
	// See docs/capabilities/evidence.md#a-site-is-read-at-the-pace-it-answers.
	FetchTimeoutSeconds int `toml:"fetch_timeout_seconds"`
	// CacheTTLMinutes is how long a cached response stays fresh (default 60).
	CacheTTLMinutes int `toml:"cache_ttl_minutes"`
	// AllowHosts are hosts a fetch reaches without asking, in every session:
	// the standing form of the grant [a] records on a fetch card. Entries
	// are exact hosts, never suffixes.
	// See docs/capabilities/approvals-and-safety.md#a-host-is-granted-once.
	AllowHosts []string `toml:"allow_hosts"`
	// DenyHosts are hosts no fetch reaches. It is read before the allow
	// list, before a session grant and before the classifier, and no
	// approval reaches past it.
	DenyHosts []string `toml:"deny_hosts"`
	// ReputationOff names the host lists a fetch is not read against:
	// "builtin" for shhh's own, or any of the downloaded lists. The reading
	// only advises the approval policy, and never outranks AllowHosts or
	// DenyHosts; turning a list off is how a person says they do not want its
	// word in the decision at all.
	// See docs/capabilities/approvals-and-safety.md#a-host-is-read-against-the-world-before-it-is-judged.
	ReputationOff []string `toml:"reputation_off"`
	// SearchProvider names the web_search backend: "brave" (the default),
	// which needs a key, or "searxng", a self-hosted instance at SearchURL,
	// which needs none.
	// See docs/capabilities/evidence.md#search-has-more-than-one-backend.
	SearchProvider string `toml:"search_provider"`
	// SearchURL is the SearXNG instance web_search asks. It is what makes
	// that backend registered at all — the instance is the person's own
	// machine, so there is nowhere to default it to.
	SearchURL string `toml:"search_url"`
	// SearchAPIKey enables the web_search tool; without it the tool is not
	// registered. It holds the key itself, so every copy of this file is a
	// copy of the key — SearchAPIKeyEnv is the form to prefer, and this one
	// is here for the machines that were set up before it existed.
	SearchAPIKey string `toml:"search_api_key"`
	// SearchAPIKeyEnv names the environment variable the search key is read
	// from at start. It is read ahead of SearchAPIKey.
	// See docs/capabilities/secrets.md#where-a-value-comes-from.
	SearchAPIKeyEnv string `toml:"search_api_key_env"`
}

// SandboxConfig tunes process containment for agent-executed commands. The
// built-in deny mask (~/.ssh, ~/.aws, ~/.config/gh, and similar credential
// stores) is deliberately not configurable — it cannot be disabled, only
// extended. Shhh's own directories begin masked but are sensitive scope grants
// so a person can deliberately develop them.
type SandboxConfig struct {
	// Require refuses an assistant command outright on a host where no
	// mechanism is in force, instead of running it unconfined. Unset it is
	// off for the modes that write, because a machine with no bubblewrap is
	// still a machine somebody has to work on, and on for the two read-only
	// modes, where "nothing writes" is the promise; true makes it on
	// everywhere and false off everywhere. A pointer because the file
	// saying false is a different answer from the file saying nothing.
	// See docs/capabilities/containment.md#containment-can-be-required.
	Require *bool `toml:"require"`
	// Profile is "workspace" (network preserved, the default) or
	// "workspace-netless".
	Profile string `toml:"profile"`
	// AllowHosts narrows the workspace profile's network to these exact
	// hosts; empty is the profile's own answer, and the netless profile does
	// not read it.
	// See docs/capabilities/containment.md#a-contained-commands-network-can-be-a-list-of-hosts.
	AllowHosts []string `toml:"allow_hosts"`
	// DenyExtra paths join the built-in deny mask; contained commands see
	// them as empty.
	DenyExtra []string `toml:"deny_extra"`
	// WriteExtra paths are writable inside containment, in addition to the
	// workspace, scratch, and toolchain caches.
	WriteExtra []string `toml:"write_extra"`
	// ContainerEngine forces the container-sandbox engine ("podman" or
	// "docker"); empty auto-detects, preferring a rootless engine.
	ContainerEngine string `toml:"container_engine"`
	// ContainerImage is the digest-pinned image (name@sha256:…) sandbox
	// containers run; container sandboxes are unavailable until it is set.
	ContainerImage string `toml:"container_image"`
	// ImageAllowlist, when set, restricts sandbox images to these
	// digest-pinned references.
	ImageAllowlist []string `toml:"image_allowlist"`
	// ContainerMemory / ContainerCPUs / ContainerPids are the sandbox
	// resource ceilings (defaults: 2g, 2, 256).
	ContainerMemory string `toml:"container_memory"`
	ContainerCPUs   string `toml:"container_cpus"`
	ContainerPids   int    `toml:"container_pids"`
	// ContainerTTLHours is how long a sandbox container may live before
	// startup reconciliation reaps it (default 24).
	ContainerTTLHours int `toml:"container_ttl_hours"`
	// RequireIsolation refuses sandbox creation below this verified level
	// ("process", "container", or "vm"); an unverifiable requirement fails
	// creation instead of downgrading. Empty requires none.
	RequireIsolation string `toml:"require_isolation"`
}

type ProviderConfig struct {
	Default string `toml:"default"`
	Model   string `toml:"model"`
	// CmdModel, ChatModel and CodeModel are each surface's own model, read
	// ahead of Model and behind the flag and the environment: a one-shot, a
	// conversation and a coding agent are different enough work that one
	// model for all three makes the one-shot pay for the coding agent's
	// model or the agent run on the one-shot's. Empty falls through to
	// Model, so a file that names none of them runs as it always did.
	// See docs/capabilities/configuration.md#each-surface-can-have-a-model-of-its-own.
	CmdModel  string `toml:"cmd_model"`
	ChatModel string `toml:"chat_model"`
	CodeModel string `toml:"code_model"`
	// CheapModel is the model every bounded call — the classifier, the
	// readings, the title, the backlog's drafts — falls back to when its own
	// key is unset, ahead of the provider's small model. Empty keeps that
	// small model, else the session's own, which is how a file naming none
	// has always run.
	// See docs/capabilities/providers.md#a-bounded-call-runs-on-the-small-model.
	CheapModel string `toml:"cheap_model"`
	// APIKey holds the key itself, so every copy of this file — a backup, a
	// dotfiles commit, a screen share — is a copy of the key. APIKeyEnv is
	// the form to prefer, and this one is here for the machines that were
	// set up before it existed.
	APIKey string `toml:"api_key"`
	// APIKeyEnv names the environment variable the provider key is read from
	// at start, which is how every other credential shhh takes is written:
	// the file carries the name and the environment carries the value. It is
	// read ahead of APIKey.
	// See docs/capabilities/secrets.md#where-a-value-comes-from.
	APIKeyEnv string `toml:"api_key_env"`
	BaseURL   string `toml:"base_url"`
	Name      string `toml:"name"`
	// Reasoning is the level of thinking sessions start on: "off", "low",
	// "medium", "high", "xhigh" or "max". Empty means medium — a session
	// never starts without thinking unless it was told to
	// (docs/capabilities/providers.md#a-session-never-starts-without-thinking).
	// The level is fitted to each model before it is sent, so a rung the
	// model lacks lowers to the one it has and a model with no reasoning
	// knob is not handed one.
	Reasoning string `toml:"reasoning"`
	// CacheTTL is how long the opening a session repeats every round — the
	// tool schemas, the system prompt, the project context and the skills
	// catalog — stays cached between rounds: "5m" or "1h". Empty means an
	// hour, because an interactive session idles past five minutes
	// constantly. It reaches only the dialects that have to be told what to
	// cache; the ones that cache by themselves ignore it
	// (docs/capabilities/providers.md#the-prompt-prefix-is-paid-for-once).
	CacheTTL string `toml:"cache_ttl"`
	// CostWarningCents is the priced session spend that turns the live spend
	// rail into a warning. CostCapCents stops later model requests at its
	// threshold; zero leaves either rail off.
	CostWarningCents int `toml:"cost_warning_cents"`
	CostCapCents     int `toml:"cost_cap_cents"`
	// StreamIdleSeconds bounds how long a turn's stream may go without an
	// event — a token, a thinking delta, an argument fragment — before the
	// request is abandoned and retried as a network failure. Zero keeps the
	// built-in deadline, and any negative removes it for a machine that
	// would rather wait indefinitely than lose a turn.
	//
	// What it bounds is the gap between two events and never the length of a
	// reply, so it can be generous: an endpoint that accepts a request,
	// sends its headers and stops writing is what it exists for, and in an
	// unattended run there is nobody to press Esc
	// (docs/capabilities/providers.md#a-stream-that-stops-writing-is-a-failure).
	StreamIdleSeconds int `toml:"stream_idle_seconds"`
}

type BehaviorConfig struct {
	SilentMode       bool   `toml:"silent_mode"`
	Shell            string `toml:"shell"`
	ContextMaxTokens int    `toml:"context_max_tokens"`
	// MaxToolRounds caps the consecutive tool-call rounds one turn may take:
	// zero leaves agent.DefaultMaxToolRounds in place, and any negative
	// removes the cap for every run in scope — the config-file form of
	// `--max-rounds 0`, for a machine that only ever runs unattended.
	MaxToolRounds int `toml:"max_tool_rounds"`
	// TreeCheck tells a turn when the working tree moved in a way its own
	// edits do not explain — another session, an editor, a pull. Unset means
	// on; false turns it off for a checkout where `git status` is too slow to
	// pay at every round boundary.
	TreeCheck *bool `toml:"tree_check"`
	// CommandTimeoutSeconds bounds how long one command the assistant runs
	// may take before it is cancelled: zero leaves DefaultCommandTimeout in
	// place, and any negative removes the ceiling. It does not apply to a
	// command the reader typed themselves — they are there, and they chose
	// it.
	CommandTimeoutSeconds int    `toml:"command_timeout_seconds"`
	SafetyWarnings        *bool  `toml:"safety_warnings"`
	SystemPromptExtra     string `toml:"system_prompt_extra"`
	// CommandAllowlist entries auto-approve matching agent commands in chat
	// sessions ("go test" approves "go test ./..."); safety-flagged commands
	// always prompt regardless. Empty (the default) means every command asks.
	CommandAllowlist []string `toml:"command_allowlist"`
	// CommandDenylist entries refuse matching agent commands outright, by the
	// same leading-words rule the allowlist uses and before it. It is the
	// answer given once for every mode: a command on it never reaches a card,
	// a classifier, or a headless run's --yes. Empty (the default) means
	// nothing is refused in advance.
	CommandDenylist []string `toml:"command_denylist"`
	// ReadOnlyCommands extends the built-in inspection allowlist that runs
	// without prompting in every mode (permission.ReadOnlyCommands). Entries are
	// the user's own call: they skip the built-in flag guards.
	ReadOnlyCommands []string `toml:"read_only_commands"`
	// ReadOnlyAuto controls whether the built-in inspection allowlist
	// auto-runs (default true). Setting it false makes reads prompt like
	// anything else; plan mode still inspects.
	ReadOnlyAuto *bool `toml:"read_only_auto"`
	// ScopeDirs are directories added to a session's working scope at start
	// — the config form of /add-dir. The session is always scoped to
	// the directory it was opened in; these are the ones beside it that the
	// work legitimately reaches, so edits there are not treated as leaving
	// the scope and contained commands can write there.
	ScopeDirs []string `toml:"scope_dirs"`
	// DefaultMode is the permission mode agent sessions start in: "manual",
	// "accept-edits", "auto", "read-only" or "plan". Empty means manual (everything
	// prompts).
	DefaultMode string `toml:"default_mode"`
	// ModeCycle overrides the Shift+Tab mode order (same names as
	// DefaultMode). Empty means manual → accept-edits → auto → read-only → plan.
	ModeCycle []string `toml:"mode_cycle"`
	// ClassifierModel is the model auto mode's permission classifier uses.
	// Empty means the provider's own small model, and the session model
	// where the provider names none.
	ClassifierModel string `toml:"classifier_model"`
	// ExplainerModel is the model the approval card's explanation is asked
	// of. Empty means what the classifier runs on, which is what the
	// explanation used before it had a key of its own.
	ExplainerModel string `toml:"explainer_model"`
	// DescriptionModel is the model a saved snippet's one-line description
	// is written by. Empty means the provider's own small model, and the
	// one-shot's where the provider names none.
	DescriptionModel string `toml:"description_model"`
	// Suggestions turns the next step offered in an empty draft at a turn's
	// close on or off, and the start screen's reading with it: one switch
	// for the two offered things. Unset is on (SuggestionsEnabled).
	Suggestions *bool `toml:"suggestions"`
	// SuggestionModel is the model that offer is asked of. Empty means
	// provider.cheap_model, then the provider's own small model, then the
	// session's.
	SuggestionModel string `toml:"suggestion_model"`
	// StartOffersModel is the model the start screen's offers are read
	// with at session open. Empty falls back as SuggestionModel does.
	StartOffersModel string `toml:"start_offers_model"`
	// PatternsModel is the model a proposal made from what repeats across
	// sessions is worded by, asked when the person opens one. Empty falls
	// back as SuggestionModel does.
	PatternsModel string `toml:"patterns_model"`
	// ClassifierTimeoutSeconds bounds each classifier request (default 30).
	ClassifierTimeoutSeconds int `toml:"classifier_timeout_seconds"`
	// ClassifierMaxTokens caps the classifier's response, the reasoning it
	// does before answering included (default 8192).
	ClassifierMaxTokens int `toml:"classifier_max_tokens"`
	// ClassifierRetries is how many extra attempts an invalid or failed
	// classifier response gets before failing closed (default 1).
	ClassifierRetries int `toml:"classifier_retries"`
	// ClassifierBackend is how the classifier is asked: "completion", the
	// default and what empty means, asks the model for a verdict in words;
	// "decisions" asks a model that offers the Decisions API for the
	// probability that the call may run. The word is the agent package's.
	ClassifierBackend string `toml:"classifier_backend"`
	// ClassifierThreshold is the percentage that probability must reach
	// for a call to run unasked; zero keeps the built-in one. A whole
	// percentage rather than a fraction because every other number in this
	// file is whole, and a threshold finer than a point is not one anybody
	// can choose between.
	ClassifierThreshold int `toml:"classifier_threshold"`
	// MemoryDisabled turns off durable memory: no memories are
	// injected into the system prompt and the remember tool is not registered.
	MemoryDisabled bool `toml:"memory_disabled"`
	// MemoryMaxEntries caps how many memories are injected per session
	// (default 20).
	MemoryMaxEntries int `toml:"memory_max_entries"`
	// MemoryMaxTokens is the hard token budget for the injected memory block
	// (default 1200).
	MemoryMaxTokens int `toml:"memory_max_tokens"`
	// CheckInIntervalRounds is how many tool rounds pass before a turn is
	// asked to take stock; zero — or any negative, since an interval of none
	// is not a thing to ask for — keeps the built-in interval. It is the
	// session's and the headless run's — a sub-agent's is shorter and is not
	// this key's to set
	// (docs/capabilities/coding-agent.md#the-interval-is-the-last-thing-watching).
	CheckInIntervalRounds int `toml:"check_in_interval_rounds"`
	// CheckInMaxDoublings bounds how far that interval widens over one turn:
	// zero keeps the built-in bound, and any negative fixes the interval so
	// a long turn is asked at the same rate throughout.
	CheckInMaxDoublings int `toml:"check_in_max_doublings"`
	// ProgressIntervalCalls is how many tool calls without assistant prose earn
	// a public progress checkpoint. Zero or less keeps the built-in interval.
	ProgressIntervalCalls int `toml:"progress_interval_calls"`
	// ProgressIntervalSeconds is the wall-clock counterpart of
	// ProgressIntervalCalls, for one long-running command. Zero or less keeps
	// the built-in interval.
	ProgressIntervalSeconds int `toml:"progress_interval_seconds"`
	// CompactWhenIdle lets a session fold its conversation into a summary a
	// few minutes before the prompt cache would expire, when the window is
	// worth folding (docs/capabilities/coding-agent.md#the-session-can-compact-while-you-are-away).
	// Off by default: the fold is the price of the saving.
	CompactWhenIdle bool `toml:"compact_when_idle"`
	// CompactWhenIdleMarginMinutes is how long before the cache's lifetime
	// ends the fold fires, and CompactWhenIdleFloorPercent the occupancy
	// below which it never does. Zero or less keeps the built-in value
	// (IdleCompactMargin, IdleCompactFloor).
	CompactWhenIdleMarginMinutes int `toml:"compact_when_idle_margin_minutes"`
	CompactWhenIdleFloorPercent  int `toml:"compact_when_idle_floor_percent"`
	// CacheKeepAliveMax bounds the refreshes a session may send in one pause
	// to keep the prompt cache warm: a request nobody asked for, so zero, the
	// default, sends none
	// (docs/capabilities/providers.md#a-bounded-refresh-keeps-the-cache-warm).
	CacheKeepAliveMax int `toml:"cache_keep_alive_max"`
	// ProviderRetries bounds how many times one stall — a rate limit, an
	// overloaded provider, a connection that died before a token — is asked
	// again before the failure stands. Unset keeps the built-in bound; zero
	// is a machine that would rather see the failure than sit out a wait.
	//
	// Those two are different answers, which is why this is a pointer and
	// not one of the counts whose zero means unset: a key whose absence read
	// as zero would take the waiting away from everyone who never wrote it,
	// and the symptom — an unattended run ending on its first rate limit —
	// looks like the provider rather than like a default.
	// See docs/capabilities/providers.md#a-stall-is-waited-out-on-one-schedule.
	ProviderRetries *int `toml:"provider_retries"`
	// FlakeAlertCount is how many times a quality check must have flaked in
	// the checkout before the rail stands it as an alert, and
	// FlakeAlertDays how long that alert stands after its latest flake.
	// Zero or less keeps the built-in value
	// (docs/interface/surfaces.md#the-inspector-rail).
	FlakeAlertCount int `toml:"flake_alert_count"`
	FlakeAlertDays  int `toml:"flake_alert_days"`
}

// AgentsConfig configures sub-agent defaults: which model children
// run and per-role overrides. A model of "inherit" (or empty) means the
// session's own model, so one setting moves parent and children together.
type AgentsConfig struct {
	// Model is the default model for every sub-agent.
	Model string `toml:"model"`
	// DrafterModel is the model `/agents new` drafts a profile on. Empty
	// means the session's own: a profile is a judgement about the work.
	DrafterModel string `toml:"drafter_model"`
	// Profiles override per role ("researcher", "writer"), keyed by role name.
	Profiles map[string]AgentProfile `toml:"profiles"`
	// MaxConcurrent bounds simultaneously running children at one level of
	// delegation (default 3), so a session's running total is this many per
	// depth rather than this many altogether
	// (docs/capabilities/subagents.md#a-wait-only-ever-points-down-the-tree).
	MaxConcurrent int `toml:"max_concurrent"`
	// MaxDepth is the deepest level of delegation that may exist, counting
	// the session itself as 1: 3 is the orchestrator, its children and
	// theirs. Zero is unset and means DefaultMaxDepth.
	// See docs/capabilities/subagents.md#a-child-may-delegate-to-a-configured-depth.
	MaxDepth int `toml:"max_depth"`
	// MaxChildren bounds how many children one session may start in all,
	// wherever in the tree they were spawned; a finished child keeps its
	// place in the count. Zero is unset and means the supervisor's default.
	// See docs/capabilities/subagents.md#limits-are-about-attention-not-resources.
	MaxChildren int `toml:"max_children"`
	// CheckSlots is how many checks may run at once across the session: a
	// child's build or test run, a child's quality gate run and the
	// session's own gate each take one. Zero is unset and means the
	// supervisor's default.
	// See docs/capabilities/subagents.md#what-they-share.
	CheckSlots int `toml:"check_slots"`
	// WorktreeDir is the directory a writer's copy of the checkout is made
	// under, so a host whose temporary directory is a small tmpfs can move
	// them. Empty is the system's temporary directory.
	// See docs/capabilities/subagents.md#a-writer-starts-from-your-tree.
	WorktreeDir string `toml:"worktree_dir"`
	// Delegation is the session's policy on starting children: "off",
	// "explicit" (the default) or "proactive". It is the model's side of the
	// decision — when to ask — and the spawn card stays the person's.
	// See docs/capabilities/subagents.md#spawning-is-a-decision.
	Delegation string `toml:"delegation"`
	// Depths override per level of delegation, keyed by the depth as the
	// file writes it: "2" is a child of the session, "3" a child of that.
	// It is a map keyed by a string rather than a slice indexed by the
	// number because the file writes `[agents.depth.2]` — a named table,
	// the same shape Profiles has and read by the same key walk.
	Depths map[string]AgentDepth `toml:"depth"`
	// RequireSandbox makes a writer's commands run contained or not at all:
	// on a host with no mechanism they are refused rather than run as the
	// person. Unset means on — a writer's commands are the ones nobody
	// watches as they happen. sandbox.require still wins where it is set.
	// See docs/capabilities/containment.md#containment-can-be-required.
	RequireSandbox *bool `toml:"require_sandbox"`
}

// DefaultMaxDepth is the depth that stands when agents.max_depth is unset:
// the session, a child, and a child of that. The third level is where a
// delegated review or research pass lives; the fourth is where a run stops
// being something a person can follow.
// See docs/capabilities/subagents.md#a-child-may-delegate-to-a-configured-depth.
const DefaultMaxDepth = 3

// AgentProfile is one role's overrides.
type AgentProfile struct {
	Model string `toml:"model"`
}

// AgentDepth is one level of delegation's overrides.
type AgentDepth struct {
	Model string `toml:"model"`
}

// InheritModel is the model name that defers to the session model.
const InheritModel = "inherit"

// AgentMaxDepth is the deepest level of delegation this config allows,
// counting the session as 1. Below 1 is a config that would refuse the
// session its own children, which nothing can mean, so it reads as unset.
func (c Config) AgentMaxDepth() int {
	if c.Agents.MaxDepth < 1 {
		return DefaultMaxDepth
	}
	return c.Agents.MaxDepth
}

// The three delegation policies, as the settings table states them.
const (
	DelegationOff       = "off"
	DelegationExplicit  = "explicit"
	DelegationProactive = "proactive"
)

// AgentDelegation is the delegation policy in force. Unset reads as
// explicit, and so does a word the table does not hold: `config set` refuses
// one, and a hand-edited typo should leave the card asking as it always has
// rather than take the tools away or hand the model a licence nobody wrote.
func (c Config) AgentDelegation() string {
	switch w := strings.ToLower(strings.TrimSpace(c.Agents.Delegation)); w {
	case DelegationOff, DelegationProactive:
		return w
	}
	return DelegationExplicit
}

// AgentModel resolves the model for a sub-agent role at a depth: the role
// profile wins, then that depth's own default, then the agents-wide default,
// then the session model. "inherit" at any level falls through to the session
// model.
//
// The role is above the depth because a profile with a model is a role
// somebody chose a model for, and it takes that model wherever it runs; a
// depth default is what stands for everything nobody chose one for. Depth
// zero asks about no particular level and skips that layer, which is what a
// caller with no depth in hand wants.
// See docs/capabilities/subagents.md#the-model-a-depth-runs-on.
func (c Config) AgentModel(role string, depth int, sessionModel string) string {
	atDepth := ""
	if depth > 0 {
		atDepth = c.Agents.Depths[strconv.Itoa(depth)].Model
	}
	for _, candidate := range []string{c.Agents.Profiles[role].Model, atDepth, c.Agents.Model} {
		candidate = strings.TrimSpace(candidate)
		switch {
		case candidate == "":
			continue // unset: fall through to the next level
		case strings.EqualFold(candidate, InheritModel):
			// An explicit "inherit" pins that level to the session model
			// rather than deferring to a broader default.
			return sessionModel
		default:
			return candidate
		}
	}
	return sessionModel
}

type AppearanceConfig struct {
	// Theme is which of the shipped colour tables every surface draws with:
	// `auto`, which asks the terminal what its own background is and takes
	// the table chosen against that ground, or one of them by name. It is a
	// word rather than a set of colours because the tables are the
	// product's — a palette a file could extend would be a file that can
	// reach for a colour no token names
	// (docs/interface/principles.md#a-colour-is-three-values-and-a-ground).
	// Empty is `auto`, the way an unset key is everywhere else.
	Theme string `toml:"theme"`
	// Verbosity is how much the chat surface explains: `low`, `normal` or
	// `high`, one rung for every surface rather than a density per surface
	// (docs/interface/principles.md#density-is-one-ladder). It is a word the
	// chat surface owns, so it is a string here and that surface reads it;
	// empty is `normal`, the way an unset key is everywhere else.
	Verbosity string `toml:"verbosity"`
	// Mouse turns terminal mouse reporting on. It is on by default so the
	// wheel scrolls the transcript, click-drag selects it (scrolling past the
	// edge of the pane and copying on release), and clicks open rows or answer
	// decision cards. When turned off (`/ui mouse off`, or the palette), the
	// terminal keeps its native click-drag selection.
	Mouse *bool `toml:"mouse"`
	// Notify lets a session raise a desktop notification when a turn stops while
	// the terminal has said the window is not the one in front
	// (docs/interface/surfaces.md#when-you-are-not-there). It is on when unset,
	// because unlike Mouse it takes nothing away: it cannot fire while you are
	// looking at the screen, and the thing it exists for — a turn that stopped
	// on an approval four minutes ago — is invisible until it does.
	Notify *bool `toml:"notify"`
	// WindowTitle lets a session name the terminal's own tab after itself
	// (docs/interface/surfaces.md#what-the-tab-says). It is on when unset,
	// for Notify's reason: it takes nothing away, and the reader it is for —
	// the one hunting for which of eight tabs is waiting on them — cannot ask
	// for it from inside a window they cannot find. It is not Title: that one
	// names the saved conversation, this one names the window.
	WindowTitle *bool `toml:"window_title"`
	// Still draws nothing that moves unless something happened
	// (docs/interface/principles.md#motion-can-be-stilled): a spinner is one
	// still mark beside its word, a label does not arrive or glint, a counter
	// lands at once, and a clock is redrawn when its row is and otherwise
	// every ten seconds. It is off when unset, because the moving screen is
	// the product's own; it is a person's preference and a project file may
	// set it as it may set Mouse and Notify.
	Still bool `toml:"still"`
	// PasteLines and PasteColumns are the shape past which a paste is staged
	// as an attachment instead of typed into the draft
	// (docs/interface/surfaces.md#the-input-frame). Zero on either means the
	// default and any negative turns that half of the test off, which is how
	// a person who wants every paste typed says so. They are here rather than
	// under behavior for the reason Mouse and Notify are: what they set is
	// how the input surface treats what the reader does at it, not what the
	// session does with the answer.
	PasteLines   int `toml:"paste_lines"`
	PasteColumns int `toml:"paste_columns"`
	// RailWidth is how many columns the chat surface's inspector rail takes
	// on a terminal wide enough to show one
	// (docs/interface/surfaces.md#the-inspector-rail): "auto", which widens
	// the rail with the terminal, or a column count for a person whose rail
	// has to fit a pane they chose the size of. It is a word or a number, so
	// it is a string here and the surface that owns the rail reads it; an
	// empty value is auto, the way an unset key is everywhere else.
	RailWidth string `toml:"rail_width"`
	// FullRail draws every block of the inspector rail, always, where the
	// rail otherwise keeps to the map and one line of vitals and lets a block
	// appear only while it has something to say
	// (docs/interface/surfaces.md#the-inspector-rail). It is off when unset,
	// because the quiet rail is the product's own; it is for the person who
	// wants the dashboard.
	FullRail bool `toml:"full_rail"`
}

// SessionsConfig is what this session does with what other sessions on the
// machine send it.
type SessionsConfig struct {
	// Inbound is what becomes of a line another session sends: `accept`
	// hands it to the turn as a steer, `hold` puts it on a card for the
	// person to pass on or drop, and `refuse` takes nothing. Empty is `hold`
	// under auto and `accept` otherwise: auto is the one mode in which a
	// redirected turn goes on to run commands nobody is asked about, so a
	// line from elsewhere waits for a person there, while in every other
	// mode each act the line could lead to is still put to one.
	// See docs/capabilities/sessions-and-memory.md#a-session-can-hand-another-a-line.
	Inbound string `toml:"inbound"`
}

type HistoryConfig struct {
	RetentionDays int `toml:"retention_days"`
}

// ChatsConfig governs the saved conversations. Its window is the session
// record's, because a record row and the conversation it names are two halves
// of one thing: the row says what a session cost and the slot says what it
// said, and a store that kept the figures for six months and the words
// forever would be answering half the question at twice the size.
// See docs/capabilities/sessions-and-memory.md#a-conversation-is-kept-for-a-window.
type ChatsConfig struct {
	// RetentionDays is how long a conversation nobody has written to is
	// kept. A negative is the answer for somebody who wants none of this —
	// keep every conversation forever — which is what the product did
	// before the key had a default behind it.
	RetentionDays int `toml:"retention_days"`
}

// ReportsConfig governs the report store. Reports share history's default
// retention because both answer the same question — how long a session's
// residue stays useful — and a page someone reopens next Tuesday is exactly
// the residue worth keeping.
type ReportsConfig struct {
	RetentionDays int `toml:"retention_days"`
}

// ObserveConfig governs the session record. It has a window of its own, and
// a longer one, because the reader is a different reader: history's window is
// about a person remembering a command they ran, and this one is read by a
// comparison of two cohorts, which over a change made last quarter wants the
// quarter before it as well.
// See docs/capabilities/sessions-and-memory.md#the-record-is-kept-for-a-window.
type ObserveConfig struct {
	RetentionDays int `toml:"retention_days"`
}

// OtelConfig sends the session record somewhere other than this machine.
//
// One key, and it is the endpoint, because there is nothing else to decide.
// What is exported is the record, which is fixed; whether to export is
// answered by whether an endpoint is written down; and the record is
// content-free by construction, so there is no subset of it anyone would
// want to choose. A second key here would be a knob over a decision the
// product has already made.
// See docs/capabilities/sessions-and-memory.md#the-record-can-leave-this-machine.
type OtelConfig struct {
	// Endpoint is where an OTLP collector listens, as a URL with its scheme
	// — `http://localhost:4318`, or the full path where a gateway mounts the
	// receiver somewhere other than the root. Empty is off, which is the
	// default: a machine that has not been told where to send the record
	// keeps it.
	Endpoint string `toml:"endpoint"`
}

// LogsConfig is the diagnostic log — the file a session appends what went
// wrong to. It has one key, and it is how much is written down: where the
// file goes is not a setting, because state lives in one place on every
// platform, and what is written is decided by the seam that writes it.
// See docs/capabilities/configuration.md#a-failure-is-written-down.
type LogsConfig struct {
	// Level is the lowest severity kept, by name. Empty is the built-in
	// answer, and the built-in answer keeps the lines this file exists for:
	// a mechanism that failed quietly, and a call something refused. Raising
	// it is the answer for a machine where the log is being shipped
	// somewhere that charges by the line, and it is a raise a person makes
	// knowing that what goes missing is the half nothing else records.
	Level string `toml:"level"`
}

const DefaultRetentionDays = 90

// DefaultObserveRetentionDays is twice history's window, rounded to the two
// quarters a before-and-after reading needs: a comparison split on a change
// made three months ago has to have the sessions from either side of it, and
// ninety days would leave one of the two cohorts empty at exactly the moment
// somebody asks.
const DefaultObserveRetentionDays = 180

// DefaultChatsRetentionDays is the record's window and not history's, and it
// is written as the same constant rather than as a second 180: a saved
// conversation is what an observe row links to, and two windows that were
// meant to match and then drifted would leave a record naming a slot the
// prune had already taken.
const DefaultChatsRetentionDays = DefaultObserveRetentionDays

const DefaultContextMaxTokens = 8000

const (
	DefaultMemoryMaxEntries = 20
	DefaultMemoryMaxTokens  = 1200
)

// A check that has flaked three times inside a week is one that needs fixing
// rather than a machine that was busy, and a week without a flake is what
// settles it (docs/interface/surfaces.md#the-inspector-rail).
const (
	DefaultFlakeAlertCount = 3
	DefaultFlakeAlertDays  = 7
)

// DefaultHookCeiling bounds one hook. It is short because every seam a hook
// sits on has something waiting on the other side of it, and a hook is a
// formatter or a path check rather than a build.
// See docs/capabilities/hooks.md#a-hook-that-runs-too-long-has-failed.
const DefaultHookCeiling = 30 * time.Second

// DefaultCommandTimeout bounds one assistant-run command.
//
// It is a backstop, not a policy, and the number is chosen so it never
// arrives during real work: a full test suite, a cold dependency install and
// a release build all finish well inside it, and anything past it is a
// command that is not going to finish at all — a prompt nobody will answer, a
// watcher started in the foreground, a network read with no timeout of its
// own.
//
// The cost of the two mistakes is not symmetric. Cutting a command short
// costs one round and an obvious error the model can act on. Not cutting one
// short costs the whole run, and costs it in exactly the situation where
// there is nobody to notice — a session left alone, or a headless run in CI
// that holds its executor until something outside kills it.
const DefaultCommandTimeout = 10 * time.Minute

// CommandTimeout is how long an assistant-run command may take. Zero means
// unset and keeps the default; any negative removes the ceiling, for a
// machine whose builds really do run for hours.
func (c Config) CommandTimeout() time.Duration {
	switch n := c.Behavior.CommandTimeoutSeconds; {
	case n < 0:
		return 0
	case n > 0:
		return time.Duration(n) * time.Second
	default:
		return DefaultCommandTimeout
	}
}

// HookCeiling is the longest any hook may take, and the cap on a hook's own
// timeout.
//
// Unset is DefaultHookCeiling and not the command ceiling, because something
// is waiting on the other side of every seam a hook sits on — a turn closing
// waits on the goroutine drawing the screen — and ten minutes there is a
// session that has stopped. What it may be raised to is the command ceiling:
// a hook is a command the session runs, and nothing the session runs may
// outlast that.
//
// There is deliberately no way to turn it off, which is the one place a hook
// is bounded more tightly than a command. A command with no ceiling is a dev
// server somebody started on purpose and can see; a hook with no ceiling is a
// seam that never answers, and every seam has something waiting on it.
func (c Config) HookCeiling() time.Duration {
	ceiling := DefaultHookCeiling
	if n := c.Hooks.TimeoutSeconds; n > 0 {
		ceiling = time.Duration(n) * time.Second
	}
	if command := c.CommandTimeout(); command > 0 && command < ceiling {
		return command
	}
	return ceiling
}

// ReadOnlyAutoEnabled reports whether the built-in inspection allowlist
// auto-runs (the default).
func (c Config) ReadOnlyAutoEnabled() bool {
	if c.Behavior.ReadOnlyAuto == nil {
		return true
	}
	return *c.Behavior.ReadOnlyAuto
}

// MouseEnabled reports whether a session starts with terminal mouse reporting
// enabled (the default).
func (c Config) MouseEnabled() bool {
	if c.Appearance.Mouse == nil {
		return true
	}
	return *c.Appearance.Mouse
}

// TreeCheckEnabled reports whether a turn is told the tree moved under it.
// Unset is on: the reading costs one status call per boundary and is the
// only thing that tells a session it is not alone in the checkout.
func (c *Config) TreeCheckEnabled() bool {
	return c.Behavior.TreeCheck == nil || *c.Behavior.TreeCheck
}

// SecretsEnvMaskEnabled reports whether an assistant command runs without
// the credential-shaped variables it would otherwise inherit: what
// secrets.env_mask says, or — unset — yes, because the variables it takes
// away are the ones nobody chose to lend.
// See docs/capabilities/secrets.md#the-names-that-do-not-travel.
func (c *Config) SecretsEnvMaskEnabled() bool {
	return c.Secrets.EnvMask == nil || *c.Secrets.EnvMask
}

// MCPEnvMaskEnabled reports whether a stdio MCP server is started without
// the credential-shaped variables it would otherwise inherit: what
// mcp.env_mask says, or — unset — yes. It is its own key rather than
// secrets.env_mask read twice, because turning the mask off for the
// commands you watch the model run is not the same decision as turning it
// off for a program that arrived with a README.
// See docs/capabilities/mcp.md#a-server-sees-the-masked-environment.
func (c *Config) MCPEnvMaskEnabled() bool {
	return c.MCP.EnvMask == nil || *c.MCP.EnvMask
}

// SandboxRequired reports whether the assistant's commands are refused on a
// host with no containment mechanism in every mode: sandbox.require = true.
// See docs/capabilities/containment.md#containment-can-be-required.
func (c *Config) SandboxRequired() bool {
	return c.Sandbox.Require != nil && *c.Sandbox.Require
}

// SandboxRequiredIn reports whether a mode's commands are refused on a host
// with no mechanism: everywhere where sandbox.require is true, nowhere where
// the file says false, and — unset — in the read-only modes alone.
// See docs/capabilities/containment.md#containment-can-be-required.
func (c *Config) SandboxRequiredIn(readOnly bool) bool {
	if c.Sandbox.Require == nil {
		return readOnly
	}
	return *c.Sandbox.Require
}

// AgentsRequireSandboxEnabled reports whether a writer's commands must run
// contained: what agents.require_sandbox says, or — unset — yes.
// See docs/capabilities/containment.md#containment-can-be-required.
func (c *Config) AgentsRequireSandboxEnabled() bool {
	return c.Agents.RequireSandbox == nil || *c.Agents.RequireSandbox
}

// HeadlessSummaryEnabled reports whether a non-interactive run takes readings:
// what summary.headless says, or — unset — yes, because a run with nobody
// watching it is the one the verdict exists for.
func (c *Config) HeadlessSummaryEnabled() bool {
	if c.Summary.Disabled {
		return false
	}
	if c.Summary.Headless == nil {
		return true
	}
	return *c.Summary.Headless
}

// SubagentSummaryEnabled reports whether each spawned child takes readings:
// what summary.subagents says, or — unset — yes, because a child is the least
// supervised thing a session runs: no reader in front of it, no round cap, and
// a final report that arrives too late to redirect anything. A fan-out
// multiplies the cost by its width, which is the reason to turn it off, and
// the reading is bounded before it starts — one request per interval on the
// small model, behind a wall-clock floor.
func (c *Config) SubagentSummaryEnabled() bool {
	if c.Summary.Disabled {
		return false
	}
	return c.Summary.Subagents == nil || *c.Summary.Subagents
}

// TitlesEnabled reports whether sessions are titled: what summary.title
// says, or — unset — yes. A model always resolves for the title now (the
// bounded-call chain ends at the session's own), so a gate on whether one
// was named only left every listing a list of timestamps.
func (c Config) TitlesEnabled() bool {
	if c.Summary.Title == nil {
		return true
	}
	return *c.Summary.Title
}

// The built-in margin and floor of an idle compaction when the keys are unset.
const (
	DefaultIdleCompactMarginMinutes = 5
	DefaultIdleCompactFloorPercent  = 30
)

// IdleCompactMargin is how long before the cache's lifetime an idle
// compaction fires.
func (c Config) IdleCompactMargin() time.Duration {
	m := c.Behavior.CompactWhenIdleMarginMinutes
	if m <= 0 {
		m = DefaultIdleCompactMarginMinutes
	}
	return time.Duration(m) * time.Minute
}

// IdleCompactFloor is the window occupancy, in percent, below which an idle
// compaction never fires.
func (c Config) IdleCompactFloor() int {
	if f := c.Behavior.CompactWhenIdleFloorPercent; f > 0 {
		return f
	}
	return DefaultIdleCompactFloorPercent
}

// SuggestionsEnabled reports whether an idle session offers a next step in
// its empty draft: what behavior.suggestions says, or — unset — yes. Off
// means no request is made at all, not an answer that is drawn nowhere
// (docs/capabilities/chat.md#the-next-step-is-offered-not-typed).
func (c Config) SuggestionsEnabled() bool {
	return c.Behavior.Suggestions == nil || *c.Behavior.Suggestions
}

// DefaultResumeIntervalTurns is how many turns pass between two revisions
// of the standing account when summary.resume_interval_turns is unset.
const DefaultResumeIntervalTurns = 3

// AccountInterval is how many closed turns pass between two revisions of the
// session's standing account, or 0 where the account is off: a negative
// summary.resume_interval_turns, or summary.disabled.
func (c Config) AccountInterval() int {
	switch n := c.Summary.ResumeIntervalTurns; {
	case c.Summary.Disabled || n < 0:
		return 0
	case n == 0:
		return DefaultResumeIntervalTurns
	default:
		return n
	}
}

// NotifyEnabled reports whether a session may raise desktop notifications
// (the default).
func (c Config) NotifyEnabled() bool {
	if c.Appearance.Notify == nil {
		return true
	}
	return *c.Appearance.Notify
}

// WindowTitleEnabled reports whether a session names the terminal's tab:
// what appearance.window_title says, or — unset — yes.
func (c Config) WindowTitleEnabled() bool {
	if c.Appearance.WindowTitle == nil {
		return true
	}
	return *c.Appearance.WindowTitle
}

func (c Config) SafetyWarningsEnabled() bool {
	if c.Behavior.SafetyWarnings == nil {
		return true
	}
	return *c.Behavior.SafetyWarnings
}

func (c Config) EffectiveContextMaxTokens() int {
	if c.Behavior.ContextMaxTokens > 0 {
		return c.Behavior.ContextMaxTokens
	}
	return DefaultContextMaxTokens
}

func (c Config) EffectiveMemoryMaxEntries() int {
	if c.Behavior.MemoryMaxEntries > 0 {
		return c.Behavior.MemoryMaxEntries
	}
	return DefaultMemoryMaxEntries
}

func (c Config) EffectiveFlakeAlertCount() int {
	if c.Behavior.FlakeAlertCount > 0 {
		return c.Behavior.FlakeAlertCount
	}
	return DefaultFlakeAlertCount
}

func (c Config) EffectiveFlakeAlertDays() int {
	if c.Behavior.FlakeAlertDays > 0 {
		return c.Behavior.FlakeAlertDays
	}
	return DefaultFlakeAlertDays
}

func (c Config) EffectiveMemoryMaxTokens() int {
	if c.Behavior.MemoryMaxTokens > 0 {
		return c.Behavior.MemoryMaxTokens
	}
	return DefaultMemoryMaxTokens
}

func (c Config) EffectiveRetentionDays() int {
	if c.History.RetentionDays > 0 {
		return c.History.RetentionDays
	}
	return DefaultRetentionDays
}

// EffectiveChatsRetentionDays is the saved-conversation window: the number
// where one is written down, the record's window where nothing is, and no
// window at all where somebody wrote a negative. It is the one window here
// that reads a negative as an answer rather than as nonsense, because it is
// the one holding a person's own work: see ChatsConfig.
func (c Config) EffectiveChatsRetentionDays() int {
	switch {
	case c.Chats.RetentionDays > 0:
		return c.Chats.RetentionDays
	case c.Chats.RetentionDays < 0:
		return 0
	}
	return DefaultChatsRetentionDays
}

func (c Config) EffectiveReportsRetentionDays() int {
	if c.Reports.RetentionDays > 0 {
		return c.Reports.RetentionDays
	}
	return DefaultRetentionDays
}

func (c Config) EffectiveObserveRetentionDays() int {
	if c.Observe.RetentionDays > 0 {
		return c.Observe.RetentionDays
	}
	return DefaultObserveRetentionDays
}

// ProviderAPIKey returns the configured API key: the value of the variable
// api_key_env names, and otherwise the literal api_key.
func (c Config) ProviderAPIKey() string {
	return keyFromEnvOrFile(c.Provider.APIKeyEnv, c.Provider.APIKey)
}

// WebSearchAPIKey returns the search backend's key on the same terms as the
// provider's: the named variable first, the literal second.
func (c Config) WebSearchAPIKey() string {
	return keyFromEnvOrFile(c.Web.SearchAPIKeyEnv, c.Web.SearchAPIKey)
}

// keyFromEnvOrFile resolves a credential the config file may hold either way
// round. The name wins because reading it is an environment read, and the
// environment outranks the file for every other setting; a file carrying both
// is one part-way through the move, and honouring the name is what makes
// writing the name the thing that changes what is in force.
//
// A named variable that is not exported resolves to nothing rather than
// falling through to the literal. Falling through would mean a session that
// silently kept working off the copy the person had just stopped meaning to
// use, which is the state this whole shape exists to make visible.
//
// A gateway profile spells the same pair and refuses a file that sets both,
// which is the stricter rule and the right one there: nobody is mid-move in a
// profile, because profiles have taken a name since they existed. Here both
// together is the ordinary state of a file being moved over, so the two are
// ranked instead of refused, and the doctor's row is what keeps the older
// spelling from becoming permanent.
func keyFromEnvOrFile(name, literal string) string {
	if name = strings.TrimSpace(name); name != "" {
		return os.Getenv(name)
	}
	return literal
}

// ProviderBaseURL returns the configured base URL.
func (c Config) ProviderBaseURL() string {
	return c.Provider.BaseURL
}

// The surfaces that have a model key of their own, spelled the way the
// command is and the way the record's session kind is.
const (
	SurfaceCmd  = "cmd"
	SurfaceChat = "chat"
	SurfaceCode = "code"
)

// SurfaceModel is the model a surface's own key names and the key's name,
// for the resolution that puts it between the environment and
// provider.model. An unknown surface, or a surface whose key is unset,
// answers with an empty model and the key still named, so a caller can pass
// both through without asking which case it is.
// See docs/capabilities/configuration.md#each-surface-can-have-a-model-of-its-own.
func (c Config) SurfaceModel(surface string) (key, model string) {
	switch surface {
	case SurfaceCmd:
		return "provider.cmd_model", c.Provider.CmdModel
	case SurfaceChat:
		return "provider.chat_model", c.Provider.ChatModel
	case SurfaceCode:
		return "provider.code_model", c.Provider.CodeModel
	}
	return "", ""
}

// ProviderDisplayName returns the configured custom display name.
func (c Config) ProviderDisplayName() string {
	return c.Provider.Name
}

// TodoCommitEnabled reports whether a backlog run ends in a commit. Unset is
// a commit, so only a file that says false turns it off.
func (c *Config) TodoCommitEnabled() bool {
	return c.Todo.Commit == nil || *c.Todo.Commit
}

// TodoItemTimeout is the wall-clock cap a sprint holds one item to, and zero
// where the project set none.
func (c *Config) TodoItemTimeout() time.Duration {
	if c.Todo.ItemTimeoutMinutes <= 0 {
		return 0
	}
	return time.Duration(c.Todo.ItemTimeoutMinutes) * time.Minute
}

// TodoSprintCostCap is the ceiling on a sprint's spend in cents, and zero
// where the project set none or set a negative.
func (c *Config) TodoSprintCostCap() int64 {
	return int64(max(c.Todo.SprintCostCapCents, 0))
}

// TodoGroomStale is how far behind a grooming may fall before the backlog
// surfaces say so. Zero is passed on as zero rather than resolved here: the
// number the unset value stands for is the profile's, and a copy of it in
// this package would be a second answer to what "stale" means.
func (c *Config) TodoGroomStale() int { return c.Todo.GroomStaleCommits }

// ProviderCacheTTL returns the configured lifetime of the repeated opening.
func (c Config) ProviderCacheTTL() string {
	return c.Provider.CacheTTL
}

// ProviderStreamIdle returns the configured idle deadline for a turn's
// stream, in whole seconds, as the file spells it.
func (c Config) ProviderStreamIdle() int {
	return c.Provider.StreamIdleSeconds
}

func Load() (Config, error) {
	return LoadFrom(Paths()...)
}

// LoadFrom reads the first of paths that exists. A file naming a key no
// setting reads is refused as an UnknownKeyError rather than loaded past:
// the agent profiles and the quality suite a clone brings already refuse one,
// and the loosest file must not be the one the user wrote by hand.
func LoadFrom(paths ...string) (Config, error) {
	var cfg Config
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return Config{}, err
		}
		meta, err := toml.Decode(string(mapRenames(p, UpdateUser, data)), &cfg)
		if err != nil {
			return Config{}, err
		}
		if err := unknownKeys(p, UpdateUser, meta.Undecoded()); err != nil {
			return Config{}, err
		}
		if err := checkTrailers(p, cfg); err != nil {
			return Config{}, err
		}
		if err := normaliseDenyExtra(p, &cfg); err != nil {
			return Config{}, err
		}
		return cfg, nil
	}
	return Config{}, nil
}

// WritePath is the file a write goes to: the first of Paths that exists, or
// the first of them when none does.
func WritePath() string {
	paths := Paths()
	for _, p := range paths {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if len(paths) > 0 {
		return paths[0]
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "shhh", "config.toml")
}

// Paths returns config file paths in search order (highest priority first).
//
// One layout on every platform: XDG_CONFIG_HOME if it is set, then
// ~/.config/shhh. macOS used to be read from ~/Library/Application Support
// first, which meant the answer to "where are my settings" depended on the
// operating system and on which of the two files happened to exist — and a
// Mac that also had an XDG directory had two config files, only one of which
// was ever read. See docs/capabilities/configuration.md#one-layout-everywhere.
// A machine still holding the old directory is detected by `shhh doctor`,
// which offers to move it (internal/migrate).
func Paths() []string {
	var out []string
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		out = append(out, filepath.Join(xdg, "shhh", "config.toml"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		out = append(out, filepath.Join(home, ".config", "shhh", "config.toml"))
	}
	return out
}

// KeymapPaths returns the keybinding file's paths in the same search order,
// one beside each config file: the layout that holds config.toml holds
// everything the user wrote for shhh, the way the agent profiles and the
// skills directories already sit there.
//
// It is a file of its own rather than a table in config.toml, and it is the
// user's alone — a checkout does not layer one. A repository that could move
// a key would be a repository deciding what the keys under someone's hands
// do, which is a worse trade than the one project settings already make.
// See docs/capabilities/configuration.md#the-keymap-file.
func KeymapPaths() []string {
	var out []string
	for _, p := range Paths() {
		out = append(out, filepath.Join(filepath.Dir(p), "keybindings.toml"))
	}
	return out
}
