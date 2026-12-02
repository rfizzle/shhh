// Package profile turns a TOML file into a working provider: base URL, auth,
// headers, a declared model catalog, and — the reason it exists — ordered
// rewrite rules that reshape the JSON on the wire.
//
// Private gateways are OpenAI-compatible in the sense that they accept the
// shape and return the shape, but each one has its own quirks: a parameter
// the upstream rejects, an id that must not be echoed back, a field that
// arrives missing. Those are per-deployment facts with no place in provider
// code, and they change without warning. A profile keeps them in the user's
// config, where fixing one is an edit rather than a release.
//
// One gateway is often several addresses. The Claude models answer on a
// dialect and a path of their own, the rest on the OpenAI-shaped root, and
// both are the same deployment behind the same key — so a profile is a
// provider with endpoints inside it. An [[endpoint]] overrides only
// what differs; everything it leaves unset it inherits, and a request routes
// to it by the model it names.
//
// Profiles live in <config-dir>/providers.toml — one file, a [[provider]]
// block each — or in <config-dir>/providers/<name>.toml, one profile per
// file. Both forms load, and the single file is read first.
//
//	[[provider]]
//	name        = "gateway"
//	api         = "openai-chat"
//	base_url    = "https://llm-gateway.internal/v1"
//	api_key_env = "GATEWAY_API_KEY"
//
//	  [provider.headers]
//	  X-Title = "shhh"
//
//	  [[provider.models]]
//	  id             = "gemini-3.1-pro"
//	  context_window = 1048576
//	  cost           = { input = 2.0, output = 12.0 }
//
//	  [[provider.endpoint]]
//	  match    = ["claude-*"]
//	  api      = "anthropic-messages"
//	  base_url = "https://llm-gateway.internal/anthropic"
package profile

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/llm/capability"
	"github.com/rfizzle/llm/effort"
	llmflow "github.com/rfizzle/llm/flow"
)

// API names the wire dialect a profile speaks. Both are backed by providers
// shhh already has; the profile supplies the endpoint and the quirks.
const (
	aPIOpenAIChat       = "openai-chat"
	aPIOpenAIResponses  = "openai-responses"
	aPIAnthropicMessage = "anthropic-messages"
)

// Profile is one gateway: where it is, how to authenticate, what it hosts,
// and how its requests and responses differ from the vanilla format. Its own
// fields describe the default endpoint — the one a model routes to when no
// [[endpoint]] claims it — and are the values every endpoint inherits.
type Profile struct {
	// Name is the provider name to register — what `--provider` and
	// `provider.default` accept, and what the session displays.
	Name string `toml:"name"`
	// API is the wire dialect: "openai-chat" (default), "openai-responses",
	// or "anthropic-messages".
	API string `toml:"api"`
	// BaseURL is the endpoint root, including any version or dialect path
	// segment the gateway expects ("…/v1", "…/anthropic"). It is required
	// even when every model is routed, because it is the answer to where a
	// model no endpoint claims should go.
	BaseURL string `toml:"base_url"`
	// APIKey is a literal key; APIKeyEnv names an environment variable to
	// read it from instead, which is how a profile stays shareable.
	APIKey    string `toml:"api_key"`
	APIKeyEnv string `toml:"api_key_env"`
	// Headers are added to every request.
	Headers map[string]string `toml:"headers"`
	// ModelsPath overrides the model-discovery endpoint for gateways that
	// publish their catalog somewhere other than {base_url}/models. An
	// absolute path ("/v1/models/simple") is resolved against the host.
	ModelsPath string `toml:"models_path"`
	// DiscoveryDisabled turns off the catalog query — the GET
	// {base_url}/models the /model picker makes — so the picker offers the
	// declared models and nothing else. A pointer because it is inherited:
	// nil means "not said here", which is not the same as false.
	DiscoveryDisabled *bool `toml:"discovery_disabled"`
	// Models declares what the gateway hosts, and the metadata its catalog
	// endpoint typically omits. Ids listed here seed the /model picker even
	// before discovery runs; metadata missing here falls back to the public
	// pricing table.
	Models []Model `toml:"models"`
	// StrictModels makes Models the exact catalog this profile may send to.
	// It is useful for a gateway whose public catalog is broader than this
	// client is meant to use: a typo or an unreviewed alias is refused here
	// instead of becoming an expensive request at the gateway.
	StrictModels bool `toml:"strict_models"`
	// Rewrite holds the quirk rules, applied in file order. They apply to
	// every endpoint, ahead of that endpoint's own rules.
	Rewrite []Rule `toml:"rewrite"`
	// Endpoints are the addresses inside this provider that differ from the
	// default one — another dialect, another path, another set of quirks.
	// A request routes to the endpoint that declares its model, or whose
	// `match` glob claims it; anything unclaimed goes to the default.
	Endpoints []Endpoint `toml:"endpoint"`

	// Path is the file this profile was read from (for diagnostics).
	Path string `toml:"-"`
}

// Endpoint is one address within a profile. Every field it leaves unset it
// inherits from the profile, so an endpoint that only moves the Claude models
// onto the Messages dialect says exactly that and nothing more.
type Endpoint struct {
	// Label names the endpoint in `shhh providers` and in errors. It
	// defaults to the base URL, which is usually the more useful of the two.
	Label string `toml:"label"`
	// Match are globs against the requested model ("claude-*"), tried in
	// file order after every endpoint's declared model ids. An endpoint that
	// declares its models needs no glob.
	Match []string `toml:"match"`

	// The rest mirror the profile's own fields, and override them.
	API               string            `toml:"api"`
	BaseURL           string            `toml:"base_url"`
	APIKey            string            `toml:"api_key"`
	APIKeyEnv         string            `toml:"api_key_env"`
	Headers           map[string]string `toml:"headers"`
	ModelsPath        string            `toml:"models_path"`
	DiscoveryDisabled *bool             `toml:"discovery_disabled"`
	Models            []Model           `toml:"models"`
	Rewrite           []Rule            `toml:"rewrite"`
}

// DiscoveryOff reports whether this endpoint's catalog query is turned off,
// leaving the declared models as the whole answer.
func (e Endpoint) DiscoveryOff() bool {
	return e.DiscoveryDisabled != nil && *e.DiscoveryDisabled
}

// Model is a declared model and the metadata a catalog endpoint that returns
// bare ids can't give us.
type Model struct {
	ID string `toml:"id"`
	// ContextWindow is the model's input ceiling, feeding the context meter.
	ContextWindow int64 `toml:"context_window"`
	// MaxTokens is the model's output ceiling. It is metadata only — shhh
	// does not add it to requests; a gateway that needs it set can get it
	// from a `set-default` rewrite rule.
	MaxTokens int64 `toml:"max_tokens"`
	// Cost is in dollars per million tokens, the unit model cards publish.
	Cost Cost `toml:"cost"`
	// Reasoning is how the model takes a thinking level, for a gateway
	// whose ids the public table has never heard of. Left out, the table
	// and then the family floor answer.
	Reasoning Reasoning `toml:"reasoning"`
	// Decisions declares that the gateway serves this model's Decisions
	// API at {base_url}/decisions on the endpoint the model routes to. It
	// is declared and never inferred: a gateway that serves a model's
	// completions need not serve its decisions, and a request to an
	// endpoint that has none is a classifier that fails on every call.
	// See docs/capabilities/providers.md#a-bounded-call-asks-for-the-shape-of-its-answer.
	Decisions bool `toml:"decisions"`
	// StructuredOutputs may be written as false, and only as false: it
	// declares the model takes no response schema, so a bounded call asks
	// for its answer through the tool it already offers. Left out, the
	// by-family floor answers. There is no true, because a schema sent to
	// a model that cannot take one is a refused request while a tool sent
	// to one that could have taken a schema is free.
	// See docs/capabilities/providers.md#a-bounded-call-asks-for-the-shape-of-its-answer.
	StructuredOutputs *bool `toml:"structured_outputs"`
	// PromptCache may be written as false, and only as false: it declares
	// the endpoint keeps no prompt cache for the model, so the session's
	// cache reading says "off" rather than "not seen". The marks are still
	// sent and any figures that arrive are still billed. There is no true,
	// because whether the cache works is read off the responses.
	// See docs/capabilities/providers.md#the-session-says-whether-the-cache-worked.
	PromptCache *bool `toml:"prompt_cache"`
	// Flows scopes a declaration to one bounded call: a flow word, then the
	// settings declared for that flow alone, as in
	// `flows = { classifier = { structured_outputs = false } }`. Every word
	// and setting is judged against the provider's registry at load, which
	// refuses a flow with nothing for the setting to narrow.
	// See docs/capabilities/providers.md#a-bounded-call-asks-for-the-shape-of-its-answer.
	Flows map[string]map[string]any `toml:"flows"`
}

// validateDeclarations judges what the model declares against the
// provider's registry: the model-wide key by its entry's rule, and each flow
// scope by the closed set of flows, the registry's keys, the flows each key
// may scope and the same rule. Words and keys are read in order, so the
// first refusal is the same on every load.
func (m Model) validateDeclarations() error {
	if err := m.Cost.validate(m.ID); err != nil {
		return err
	}
	for _, wide := range []struct {
		key   string
		value *bool
	}{{keyStructuredOutputs, m.StructuredOutputs}, {capability.KeyPromptCache, m.PromptCache}} {
		if wide.value == nil {
			continue
		}
		if d, ok := capability.DeclarationFor(wide.key); ok {
			if err := d.Check(*wide.value); err != nil {
				return err
			}
		}
	}
	for _, word := range sortedKeys(m.Flows) {
		flow, ok := llmflow.Parse(word)
		if !ok {
			return fmt.Errorf("flows: unknown flow %q (valid: %s)", word, llmflow.Words())
		}
		settings := m.Flows[word]
		for _, key := range sortedKeys(settings) {
			d, ok := capability.DeclarationFor(key)
			if !ok {
				return fmt.Errorf("flows.%s: unknown setting %q (valid: %s)", word, key, capability.DeclarationKeys())
			}
			if !d.Scopes(flow) {
				return fmt.Errorf("flows.%s.%s: `%s` %s", word, key, word, d.Unscoped)
			}
			if err := d.Check(settings[key]); err != nil {
				return fmt.Errorf("flows.%s: %w", word, err)
			}
		}
	}
	return nil
}

// keyStructuredOutputs is the registry key the model-wide field declares.
const keyStructuredOutputs = "structured_outputs"

// declared is what the model's line declares, in the registry's terms, and
// whether it declares anything.
func (m Model) declared() (capability.Declared, bool) {
	var d capability.Declared
	if m.StructuredOutputs != nil {
		d.Model = map[string]any{keyStructuredOutputs: *m.StructuredOutputs}
	}
	if m.PromptCache != nil {
		if d.Model == nil {
			d.Model = map[string]any{}
		}
		d.Model[capability.KeyPromptCache] = *m.PromptCache
	}
	for word, settings := range m.Flows {
		if len(settings) == 0 {
			continue
		}
		if d.Flows == nil {
			d.Flows = map[llmflow.Flow]map[string]any{}
		}
		d.Flows[llmflow.Flow(word)] = settings
	}
	return d, d.Model != nil || d.Flows != nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Reasoning declares a model's thinking knob: its shape, the rungs above
// high it has, and whether it thinks regardless.
type Reasoning struct {
	// Kind is "none" (no knob — never sent a level), "effort" (a named
	// level, the chat-completions and Responses shape), "budget" (a token
	// budget, the older Anthropic and the Gemini shape) or "adaptive" (a
	// named level under adaptive thinking, the current Anthropic shape).
	Kind string `toml:"kind"`
	// Levels lists the rungs beyond low/medium/high the model accepts:
	// "xhigh" and "max". Naming the lower three is allowed and changes
	// nothing.
	Levels []string `toml:"levels"`
	// AlwaysOn is a model that thinks whether or not it is asked to.
	AlwaysOn bool `toml:"always_on"`
}

// Declared reports whether the profile said anything about reasoning.
func (r Reasoning) Declared() bool { return r.Kind != "" }

// reasoningKinds is the closed set Kind may take.
var reasoningKinds = map[string]bool{"none": true, "effort": true, "budget": true, "adaptive": true}

func (r Reasoning) validate() error {
	if !r.Declared() {
		if len(r.Levels) > 0 || r.AlwaysOn {
			return fmt.Errorf("reasoning: kind is required (none, effort, budget, adaptive)")
		}
		return nil
	}
	if !reasoningKinds[strings.ToLower(r.Kind)] {
		return fmt.Errorf("reasoning: unknown kind %q (valid: none, effort, budget, adaptive)", r.Kind)
	}
	for _, l := range r.Levels {
		if _, err := effort.Parse(l); err != nil || strings.TrimSpace(l) == "" {
			return fmt.Errorf("reasoning: levels: unknown level %q (valid: low, medium, high, xhigh, max)", l)
		}
	}
	return nil
}

// hasLevel reports whether Levels names the rung.
func (r Reasoning) hasLevel(e effort.Level) bool {
	for _, l := range r.Levels {
		if got, err := effort.Parse(l); err == nil && got == e {
			return true
		}
	}
	return false
}

// Cost is per-million-token pricing. All four rates reach the spend meter:
// a request reports what it read fresh, what the provider served out of its
// prompt cache and what it wrote into that cache, and each is billed at the
// rate declared for it (pricing.go).
type Cost struct {
	Input      float64 `toml:"input"`
	Output     float64 `toml:"output"`
	CacheRead  float64 `toml:"cache_read"`
	CacheWrite float64 `toml:"cache_write"`
	// Long is the rate card for a request whose prompt reaches Long.From. A
	// cost without it is one flat price, and a flat price clears any tier the
	// built-in table has for the model.
	Long *LongCost `toml:"long"`
}

// HasPricing reports whether the entry carries the two prices a listing has
// a column for. The cache rates are not part of that answer; anyRate, which
// is what the pricing table is built from, is the wider question.
func (c Cost) HasPricing() bool { return c.Input != 0 || c.Output != 0 }

// Key returns the resolved API key: the literal one, or the named
// environment variable's value.
func (p Profile) Key() string { return resolveKey(p.APIKey, p.APIKeyEnv) }

// Key returns the endpoint's resolved API key. An endpoint that named
// neither has already inherited the profile's, so this is the whole answer.
func (e Endpoint) Key() string { return resolveKey(e.APIKey, e.APIKeyEnv) }

func resolveKey(literal, env string) string {
	if literal != "" {
		return literal
	}
	if env != "" {
		return os.Getenv(env)
	}
	return ""
}

// Routes returns the profile's endpoints with inheritance applied, the
// default one first. Every request goes to one of these, and Route decides
// which.
func (p Profile) Routes() []Endpoint {
	routes := make([]Endpoint, 0, len(p.Endpoints)+1)
	routes = append(routes, p.defaultRoute())
	for _, e := range p.Endpoints {
		routes = append(routes, p.inherit(e))
	}
	return routes
}

// defaultRoute is the endpoint the profile's own fields describe: where a
// model that no [[endpoint]] claims is sent.
func (p Profile) defaultRoute() Endpoint {
	api := p.API
	if api == "" {
		api = aPIOpenAIChat
	}
	return Endpoint{
		Label:             "default",
		API:               api,
		BaseURL:           p.BaseURL,
		APIKey:            p.APIKey,
		APIKeyEnv:         p.APIKeyEnv,
		Headers:           p.Headers,
		ModelsPath:        p.ModelsPath,
		DiscoveryDisabled: p.DiscoveryDisabled,
		Models:            p.Models,
		Rewrite:           p.Rewrite,
	}
}

// inherit fills an endpoint's unset fields from the profile. Headers merge —
// the endpoint's own win on a collision — and the profile's rewrite rules run
// ahead of the endpoint's, so a rule that is true of the whole gateway is
// written once.
func (p Profile) inherit(e Endpoint) Endpoint {
	out := e
	if out.API == "" {
		out.API = p.API
	}
	if out.API == "" {
		out.API = aPIOpenAIChat
	}
	if out.BaseURL == "" {
		out.BaseURL = p.BaseURL
	}
	if out.APIKey == "" && out.APIKeyEnv == "" {
		out.APIKey, out.APIKeyEnv = p.APIKey, p.APIKeyEnv
	}
	if out.ModelsPath == "" {
		out.ModelsPath = p.ModelsPath
	}
	if out.DiscoveryDisabled == nil {
		out.DiscoveryDisabled = p.DiscoveryDisabled
	}
	out.Headers = mergeHeaders(p.Headers, e.Headers)
	if len(p.Rewrite) > 0 {
		out.Rewrite = append(append([]Rule(nil), p.Rewrite...), e.Rewrite...)
	}
	if out.Label == "" {
		out.Label = out.BaseURL
	}
	return out
}

func mergeHeaders(base, over map[string]string) map[string]string {
	if len(base) == 0 && len(over) == 0 {
		return nil
	}
	out := make(map[string]string, len(base)+len(over))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range over {
		out[k] = v
	}
	return out
}

// Route picks the endpoint a model belongs to. A declared id is the strongest
// claim — it is the user naming this model and this address in one breath —
// and a `match` glob is the fallback for the models nobody enumerated.
// Anything unclaimed goes to the default route, which is what makes a profile
// with no endpoints behave exactly as it did before endpoints existed.
func (p Profile) Route(model string) Endpoint {
	routes := p.Routes()
	if model != "" {
		for _, r := range routes {
			for _, m := range r.Models {
				if m.ID == model {
					return r
				}
			}
		}
		for _, r := range routes[1:] {
			for _, glob := range r.Match {
				if ok, err := path.Match(glob, model); err == nil && ok {
					return r
				}
			}
		}
	}
	return routes[0]
}

// DeclaresDecisions reports whether this profile declares model as one its
// gateway serves the Decisions API for: a declared model with `decisions =
// true`, on the endpoint the model routes to, where that endpoint speaks an
// OpenAI dialect. The Messages dialect has no such endpoint, so a model
// routed there offers nothing whatever its line says.
func (p Profile) DeclaresDecisions(model string) bool {
	if model == "" {
		return false
	}
	route := p.Route(model)
	if route.API == aPIAnthropicMessage {
		return false
	}
	for _, m := range route.Models {
		if m.ID == model {
			return m.Decisions
		}
	}
	return false
}

// ModelIDs are every declared model id, the default endpoint's first and each
// endpoint's after it, in file order.
func (p Profile) ModelIDs() []string {
	var ids []string
	seen := map[string]bool{}
	for _, r := range p.Routes() {
		for _, m := range r.Models {
			if seen[m.ID] {
				continue
			}
			seen[m.ID] = true
			ids = append(ids, m.ID)
		}
	}
	return ids
}

// Dirs are the profile directories, in config search order: a "providers"
// directory beside each config file location.
func Dirs(configPaths []string) []string {
	seen := map[string]bool{}
	var dirs []string
	for _, p := range configPaths {
		dir := filepath.Join(filepath.Dir(p), "providers")
		if !seen[dir] {
			seen[dir] = true
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

// Files are the single-file profile locations, one beside each profile
// directory: <config-dir>/providers.toml. It is the file that holds every
// provider, and it is read before the directory beside it.
func Files(dirs []string) []string {
	files := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		files = append(files, dir+".toml")
	}
	return files
}

// Load reads every profile in the given directories, and the providers.toml
// beside each. A file that fails to parse or validate is reported and
// skipped — one bad profile must not take the session down with it. The
// first source holding a given profile name wins, matching the config search
// order, with providers.toml ahead of the directory beside it.
func Load(dirs []string) ([]Profile, []error) {
	var profiles []Profile
	seen := map[string]bool{}

	keep := func(found []Profile) {
		for _, p := range found {
			if seen[p.Name] {
				continue
			}
			seen[p.Name] = true
			profiles = append(profiles, p)
		}
	}

	paths, errs := sources(dirs)
	for _, path := range paths {
		found, err := LoadFile(path)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		keep(found)
	}
	return profiles, errs
}

// sources lists every profile file that exists, in load order: for each
// config directory, the providers.toml first and then providers/*.toml by
// name. It is what Load reads and what `shhh providers migrate` folds
// together, so both agree on what is out there.
func sources(dirs []string) ([]string, []error) {
	var paths []string
	var errs []error
	for _, dir := range dirs {
		if file := dir + ".toml"; exists(file) {
			paths = append(paths, file)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			// A missing profile directory is the normal case.
			if !os.IsNotExist(err) {
				errs = append(errs, fmt.Errorf("%s: %w", dir, err))
			}
			continue
		}
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".toml") {
				names = append(names, e.Name())
			}
		}
		sort.Strings(names)
		for _, name := range names {
			paths = append(paths, filepath.Join(dir, name))
		}
	}
	return paths, errs
}

func exists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// LoadFile reads and validates one profile file, in either form: a file of
// [[provider]] blocks, or a single profile written at the top level.
func LoadFile(path string) ([]Profile, error) {
	var single Profile
	singleMeta, err := toml.DecodeFile(path, &single)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var multi struct {
		Providers []Profile `toml:"provider"`
	}
	multiMeta, err := toml.DecodeFile(path, &multi)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	if len(multi.Providers) == 0 {
		if err := refuseUnknown(path, singleMeta); err != nil {
			return nil, err
		}
		single.Path = path
		if single.Name == "" {
			// A nameless profile takes the file's name, so gateway.toml is
			// enough. A file of [[provider]] blocks has no such fallback:
			// one filename cannot name several providers.
			single.Name = strings.TrimSuffix(filepath.Base(path), ".toml")
		}
		if err := single.Validate(); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		return []Profile{single}, nil
	}
	if single.declaresProvider() {
		return nil, fmt.Errorf("%s: set [[provider]] blocks or one top-level provider, not both", path)
	}
	if err := refuseUnknown(path, multiMeta); err != nil {
		return nil, err
	}

	out := make([]Profile, 0, len(multi.Providers))
	named := map[string]bool{}
	for i := range multi.Providers {
		p := multi.Providers[i]
		p.Path = path
		if p.Name == "" {
			return nil, fmt.Errorf("%s: provider[%d]: name is required — a file of several providers cannot borrow the filename", path, i)
		}
		if named[p.Name] {
			return nil, fmt.Errorf("%s: provider %q is declared twice", path, p.Name)
		}
		named[p.Name] = true
		if err := p.Validate(); err != nil {
			return nil, fmt.Errorf("%s: provider %q: %w", path, p.Name, err)
		}
		out = append(out, p)
	}
	return out, nil
}

// refuseUnknown refuses the first key the decoder read and no field took.
// The decoder ignores such a key, so `structured_output = false` would be a
// setting that is written, looks in effect and does nothing. The sentence
// names the key and its line, the way a profile of agents refuses one.
func refuseUnknown(path string, meta toml.MetaData) error {
	left := meta.Undecoded()
	if len(left) == 0 {
		return nil
	}
	data, _ := os.ReadFile(path)
	key := left[0]
	if n := keyLine(string(data), key[len(key)-1]); n > 0 {
		return fmt.Errorf("%s:%d: unknown key %q", path, n, key.String())
	}
	return fmt.Errorf("%s: unknown key %q", path, key.String())
}

// keyLine is the 1-based line a key is first written on, as a key or a table
// header, passing over comments; 0 when no line is found.
func keyLine(text, name string) int {
	for i, line := range strings.Split(text, "\n") {
		rest, ok := strings.CutPrefix(strings.TrimLeft(line, " \t[\""), name)
		if !ok {
			continue
		}
		if rest = strings.TrimLeft(rest, "\" \t"); strings.HasPrefix(rest, "=") || strings.HasPrefix(rest, "]") {
			return i + 1
		}
	}
	return 0
}

// declaresProvider reports whether anything was written at the top level of
// the file — the single-profile form. It exists to catch the half-migrated
// file, where a [[provider]] block was added above settings that are now
// silently ignored.
func (p Profile) declaresProvider() bool {
	return p.Name != "" || p.API != "" || p.BaseURL != "" || p.APIKey != "" ||
		p.APIKeyEnv != "" || p.ModelsPath != "" || p.DiscoveryDisabled != nil ||
		len(p.Headers) > 0 || len(p.Models) > 0 || p.StrictModels || len(p.Rewrite) > 0 ||
		len(p.Endpoints) > 0
}

// Validate checks the profile is usable, naming the field at fault. It is
// deliberately strict: a typo in a rewrite rule that silently did nothing
// would be worse than a refusal at load.
func (p *Profile) Validate() error {
	if p.Name == "" {
		return fmt.Errorf("name is required")
	}
	if llm.IsBuiltin(p.Name) {
		return fmt.Errorf("%q is the name of a built-in provider, so this profile would shadow it; rename the profile", p.Name)
	}
	if p.BaseURL == "" {
		return fmt.Errorf("base_url is required — it is where a model no [[endpoint]] claims is sent")
	}
	if err := validateAPI(&p.API); err != nil {
		return err
	}
	if p.API == "" {
		// The profile's dialect is the one every endpoint inherits, so it is
		// settled here. An endpoint's own stays empty until inheritance runs:
		// defaulting it would override the profile it meant to follow.
		p.API = aPIOpenAIChat
	}
	if p.APIKey != "" && p.APIKeyEnv != "" {
		return fmt.Errorf("set api_key or api_key_env, not both")
	}
	if p.StrictModels && len(p.ModelIDs()) == 0 {
		return fmt.Errorf("strict_models needs at least one declared model")
	}
	for i, m := range p.Models {
		if m.ID == "" {
			return fmt.Errorf("models[%d]: id is required", i)
		}
		if err := m.Reasoning.validate(); err != nil {
			return fmt.Errorf("models[%d]: %w", i, err)
		}
		if err := m.validateDeclarations(); err != nil {
			return fmt.Errorf("models[%d]: %w", i, err)
		}
	}
	for i := range p.Rewrite {
		if err := p.Rewrite[i].validate(); err != nil {
			return fmt.Errorf("rewrite[%d]: %w", i, err)
		}
	}
	for i := range p.Endpoints {
		if err := p.Endpoints[i].validate(); err != nil {
			return fmt.Errorf("endpoint[%d]: %w", i, err)
		}
	}
	return p.validateRouting()
}

// validateRouting refuses a model claimed by two endpoints. Either could be
// the one meant, and picking silently would send a session's traffic to an
// address the user did not choose.
func (p Profile) validateRouting() error {
	owner := map[string]string{}
	for _, r := range p.Routes() {
		for _, m := range r.Models {
			if prev, ok := owner[m.ID]; ok {
				return fmt.Errorf("model %q is declared by both %s and %s — declare it once", m.ID, prev, r.Label)
			}
			owner[m.ID] = r.Label
		}
	}
	return nil
}

func (e *Endpoint) validate() error {
	if err := validateAPI(&e.API); err != nil {
		return err
	}
	if e.APIKey != "" && e.APIKeyEnv != "" {
		return fmt.Errorf("set api_key or api_key_env, not both")
	}
	for i, glob := range e.Match {
		if glob == "" {
			return fmt.Errorf("match[%d] is empty", i)
		}
		if _, err := path.Match(glob, ""); err != nil {
			return fmt.Errorf("match[%d] %q is not a valid pattern: %w", i, glob, err)
		}
	}
	if len(e.Match) == 0 && len(e.Models) == 0 {
		return fmt.Errorf("declare `match` globs or `models` — an endpoint no model reaches is never used")
	}
	for i, m := range e.Models {
		if m.ID == "" {
			return fmt.Errorf("models[%d]: id is required", i)
		}
		if err := m.Reasoning.validate(); err != nil {
			return fmt.Errorf("models[%d]: %w", i, err)
		}
		if err := m.validateDeclarations(); err != nil {
			return fmt.Errorf("models[%d]: %w", i, err)
		}
	}
	for i := range e.Rewrite {
		if err := e.Rewrite[i].validate(); err != nil {
			return fmt.Errorf("rewrite[%d]: %w", i, err)
		}
	}
	return nil
}

// validateAPI checks a dialect name, defaulting an empty one. An endpoint's
// empty API is filled from the profile later; defaulting it here to the chat
// dialect would override the profile it was meant to inherit, so an endpoint
// leaves it empty and validateAPI is called on the inherited value too.
func validateAPI(api *string) error {
	switch *api {
	case "", aPIOpenAIChat, aPIOpenAIResponses, aPIAnthropicMessage:
		return nil
	default:
		return fmt.Errorf("api %q is not supported (want %q, %q, or %q)",
			*api, aPIOpenAIChat, aPIOpenAIResponses, aPIAnthropicMessage)
	}
}
