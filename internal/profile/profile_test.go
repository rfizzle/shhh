package profile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rfizzle/llm"
	"github.com/rfizzle/llm/catalog"
	"github.com/rfizzle/llm/failure"
	"github.com/rfizzle/llm/pricing"
)

func writeProfile(t *testing.T, dir, name, body string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

const gatewayTOML = `
name        = "gateway"
api         = "openai-chat"
base_url    = "https://llm-gateway.internal/v1"
api_key_env = "GATEWAY_API_KEY"
models_path = "/v1/models/simple"

[headers]
X-Title = "shhh"

[[models]]
id             = "gemini-3.1-pro"
context_window = 1048576
max_tokens     = 65536
cost           = { input = 2.0, output = 12.0, cache_read = 0.2 }

[[models]]
id = "kimi-k2.6"
reasoning = { kind = "effort", levels = ["xhigh"] }

[[rewrite]]
when  = { model = "gemini-*" }
op    = "cut-at"
path  = "messages[].tool_calls[].id"
value = "__thought__"
note  = "LiteLLM fabricates thought signatures Vertex then rejects."

[[rewrite]]
when      = { model = "claude-*" }
direction = "response"
op        = "delete"
path      = "top_p"
`

func TestLoadFile_ReadsAGatewayProfile(t *testing.T) {
	path := writeProfile(t, t.TempDir(), "gateway.toml", gatewayTOML)
	loaded, err := LoadFile(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(loaded) != 1 {
		t.Fatalf("want one profile, got %d", len(loaded))
	}
	p := loaded[0]
	if p.Name != "gateway" || p.API != aPIOpenAIChat {
		t.Fatalf("unexpected identity: %+v", p)
	}
	if p.Headers["X-Title"] != "shhh" || p.ModelsPath != "/v1/models/simple" {
		t.Fatalf("unexpected transport config: %+v", p)
	}
	if len(p.Models) != 2 || p.Models[0].ContextWindow != 1048576 || p.Models[0].Cost.Input != 2.0 {
		t.Fatalf("unexpected models: %+v", p.Models)
	}
	if r := p.Models[1].Reasoning; r.Kind != "effort" || len(r.Levels) != 1 || r.Levels[0] != "xhigh" {
		t.Fatalf("reasoning should parse: %+v", r)
	}
	if p.Models[0].Cost.CacheRead != 0.2 || p.Models[0].MaxTokens != 65536 {
		t.Fatalf("declared metadata should survive the round trip: %+v", p.Models[0])
	}
	if len(p.Rewrite) != 2 {
		t.Fatalf("expected 2 rules, got %d", len(p.Rewrite))
	}
	if p.Rewrite[0].Direction != directionRequest {
		t.Fatalf("an omitted direction should default to request, got %q", p.Rewrite[0].Direction)
	}
	if p.Rewrite[1].Direction != directionResponse {
		t.Fatalf("an explicit direction should survive, got %q", p.Rewrite[1].Direction)
	}
	if p.Rewrite[0].Note == "" {
		t.Fatal("the note should survive — it is why the rule exists")
	}
}

func TestLoadFile_NameDefaultsToTheFilename(t *testing.T) {
	path := writeProfile(t, t.TempDir(), "corp-gateway.toml", `base_url = "https://gw.example/v1"`)
	loaded, err := LoadFile(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(loaded) != 1 {
		t.Fatalf("want one profile, got %d", len(loaded))
	}
	p := loaded[0]
	if p.Name != "corp-gateway" {
		t.Fatalf("expected the filename as the name, got %q", p.Name)
	}
	if p.API != aPIOpenAIChat {
		t.Fatalf("expected the default dialect, got %q", p.API)
	}
}

func TestLoadFile_Rejects(t *testing.T) {
	tests := map[string]struct{ body, want string }{
		"no base url":     {`name = "x"`, "base_url"},
		"unknown api":     {"name = \"x\"\nbase_url = \"u\"\napi = \"grpc\"", "not supported"},
		"both key forms":  {"name = \"x\"\nbase_url = \"u\"\napi_key = \"k\"\napi_key_env = \"E\"", "not both"},
		"model with none": {"name = \"x\"\nbase_url = \"u\"\n[[models]]\ncontext_window = 1", "id is required"},
		"bad rule":        {"name = \"x\"\nbase_url = \"u\"\n[[rewrite]]\nop = \"explode\"\npath = \"a\"", "rewrite[0]"},
		"bad toml":        {"name = ", "expected"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			path := writeProfile(t, t.TempDir(), "bad.toml", tc.body)
			_, err := LoadFile(path)
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error should name the problem (%q), got %v", tc.want, err)
			}
			if !strings.Contains(err.Error(), path) {
				t.Fatalf("error should name the file, got %v", err)
			}
		})
	}
}

func TestLoad_SkipsBadFilesAndKeepsGoing(t *testing.T) {
	dir := t.TempDir()
	writeProfile(t, dir, "gateway.toml", gatewayTOML)
	writeProfile(t, dir, "broken.toml", `name = "broken"`)
	writeProfile(t, dir, "notes.txt", "ignored")

	profiles, errs := Load([]string{dir})
	if len(profiles) != 1 || profiles[0].Name != "gateway" {
		t.Fatalf("the good profile should load, got %+v", profiles)
	}
	if len(errs) != 1 {
		t.Fatalf("the bad profile should be reported, got %v", errs)
	}
}

// A profile named like a built-in provider would replace the provider the
// name stands for, so it is refused and reported while the rest still load.
func TestLoad_RefusesAProfileNamedLikeABuiltIn(t *testing.T) {
	for _, name := range []string{"chatgpt", "anthropic", "openai-responses"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeProfile(t, dir, "gateway.toml", gatewayTOML)
			writeProfile(t, dir, "shadow.toml", "name = \""+name+"\"\nbase_url = \"https://gw.example/v1\"")

			profiles, errs := Load([]string{dir})
			if len(profiles) != 1 || profiles[0].Name != "gateway" {
				t.Fatalf("only the ordinary profile should load, got %+v", profiles)
			}
			if len(errs) != 1 || !strings.Contains(errs[0].Error(), "built-in provider") ||
				!strings.Contains(errs[0].Error(), "rename the profile") {
				t.Fatalf("the refusal should name the collision and the fix, got %v", errs)
			}
		})
	}
}

func TestRegister_NeverShadowsABuiltIn(t *testing.T) {
	t.Cleanup(func() { Register(nil) })
	Register([]Profile{{Name: "chatgpt", BaseURL: "https://gw.example/v1"}})
	if got := llm.Defaults("chatgpt").BaseURL; got == "https://gw.example/v1" {
		t.Fatalf("a profile replaced the built-in's defaults: %q", got)
	}
}

func TestLoad_FirstDirectoryWins(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	writeProfile(t, first, "gateway.toml", "name = \"gateway\"\nbase_url = \"https://first.example/v1\"")
	writeProfile(t, second, "gateway.toml", "name = \"gateway\"\nbase_url = \"https://second.example/v1\"")

	profiles, errs := Load([]string{first, second})
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if len(profiles) != 1 || profiles[0].BaseURL != "https://first.example/v1" {
		t.Fatalf("the higher-priority directory should win, got %+v", profiles)
	}
}

func TestLoad_MissingDirectoryIsNotAnError(t *testing.T) {
	profiles, errs := Load([]string{filepath.Join(t.TempDir(), "nope")})
	if len(profiles) != 0 || len(errs) != 0 {
		t.Fatalf("an absent profile directory is the normal case, got %v / %v", profiles, errs)
	}
}

func TestKey_ReadsTheNamedEnvironmentVariable(t *testing.T) {
	t.Setenv("GATEWAY_API_KEY", "secret")
	p := Profile{APIKeyEnv: "GATEWAY_API_KEY"}
	if p.Key() != "secret" {
		t.Fatalf("expected the env value, got %q", p.Key())
	}
	if (Profile{APIKey: "literal"}).Key() != "literal" {
		t.Fatal("a literal key should be used as-is")
	}
	if (Profile{}).Key() != "" {
		t.Fatal("no key configured means no key")
	}
}

func TestRegister_MakesTheProfileResolvable(t *testing.T) {
	t.Setenv("GATEWAY_API_KEY", "secret")
	path := writeProfile(t, t.TempDir(), "gateway.toml", gatewayTOML)
	loaded, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	p := loaded[0]
	Register([]Profile{p})

	prov, err := llm.Resolve("gateway", llm.ResolveOpts{Model: "kimi-k2.6", HTTPClient: profileTestHTTP.Client()})
	if err != nil {
		t.Fatalf("the profile should resolve as a provider: %v", err)
	}
	if prov.Name() != "gateway" {
		t.Fatalf("expected the profile's name, got %q", prov.Name())
	}
	if models := catalog.Models("gateway"); len(models) != 2 || models[0] != "gemini-3.1-pro" {
		t.Fatalf("the declared models should seed the picker, got %v", models)
	}
	if d := llm.Defaults("gateway"); d.Model != "gemini-3.1-pro" || d.BaseURL != p.BaseURL {
		t.Fatalf("unexpected defaults: %+v", d)
	}
	if got := Loaded(); len(got) != 1 || got[0].Name != "gateway" {
		t.Fatalf("registered profiles should be readable back, got %+v", got)
	}
}

func TestNew_ReportsAMissingKey(t *testing.T) {
	t.Setenv("GATEWAY_API_KEY", "")
	p := Profile{Name: "gateway", API: aPIOpenAIChat, BaseURL: "https://gw.example/v1", APIKeyEnv: "GATEWAY_API_KEY"}
	_, err := New(p, llm.ResolveOpts{HTTPClient: profileTestHTTP.Client()})
	if err == nil || !strings.Contains(err.Error(), "GATEWAY_API_KEY") {
		t.Fatalf("the error should name the variable to export, got %v", err)
	}
}

func TestNew_AnthropicDialect(t *testing.T) {
	p := Profile{Name: "gateway-claude", API: aPIAnthropicMessage, BaseURL: "https://gw.example/anthropic", APIKey: "k"}
	prov, err := New(p, llm.ResolveOpts{Model: "claude-opus-5", HTTPClient: profileTestHTTP.Client()})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if prov.Name() != "gateway-claude" {
		t.Fatalf("expected the profile's name, got %q", prov.Name())
	}
}

func TestListModels_UsesTheProfilesCatalogPath(t *testing.T) {
	var path string
	var auth string
	srv := profileTestHTTP.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		auth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"gemini-3.1-pro"},{"id":"kimi-k2.6"}]}`))
	}))
	defer srv.Close()

	p := Profile{Name: "gw", API: aPIOpenAIChat, BaseURL: srv.URL + "/v1", APIKey: "secret", ModelsPath: "/v1/models/simple"}
	prov, err := New(p, llm.ResolveOpts{Model: "kimi-k2.6", HTTPClient: profileTestHTTP.Client()})
	if err != nil {
		t.Fatal(err)
	}
	lister, ok := prov.(catalog.Lister)
	if !ok {
		t.Fatal("a profile-backed provider should support discovery")
	}
	names, err := lister.ListModels(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(names) != 2 || names[0] != "gemini-3.1-pro" {
		t.Fatalf("unexpected catalog: %v", names)
	}
	if path != "/v1/models/simple" {
		t.Fatalf("the profile's catalog path should be used, got %q", path)
	}
	if auth != "Bearer secret" {
		t.Fatalf("the catalog request should be authenticated, got %q", auth)
	}
}

func TestListModels_FallsBackToTheStandardEndpoint(t *testing.T) {
	var path string
	srv := profileTestHTTP.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"llama3"}]}`))
	}))
	defer srv.Close()

	p := Profile{Name: "gw", API: aPIOpenAIChat, BaseURL: srv.URL + "/v1", APIKey: "k"}
	prov, _ := New(p, llm.ResolveOpts{Model: "llama3", HTTPClient: profileTestHTTP.Client()})
	names, err := prov.(catalog.Lister).ListModels(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(names) != 1 || names[0] != "llama3" || path != "/v1/models" {
		t.Fatalf("expected the standard endpoint, got %v from %q", names, path)
	}
}

func TestParseCatalog_AcceptsTheShapesGatewaysReturn(t *testing.T) {
	tests := map[string]string{
		"wrapped objects": `{"data":[{"id":"a"},{"id":"b"}]}`,
		"bare objects":    `[{"id":"a"},{"id":"b"}]`,
		"bare strings":    `["a","b"]`,
		"named only":      `{"data":[{"name":"a"},{"name":"b"}]}`,
	}
	for name, body := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := parseCatalog([]byte(body))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(got) != 2 || got[0] != "a" || got[1] != "b" {
				t.Fatalf("unexpected ids: %v", got)
			}
		})
	}
	if _, err := parseCatalog([]byte(`{"models":{"a":1}}`)); err == nil {
		t.Fatal("an unrecognized shape should be an error, not a silent empty list")
	}
}

func TestDiscoveryURL(t *testing.T) {
	tests := []struct{ base, path, want string }{
		{"https://gw.example/v1", "/v1/models/simple", "https://gw.example/v1/models/simple"},
		{"https://gw.example/v1", "models", "https://gw.example/v1/models"},
		{"https://gw.example/api/v2", "/models", "https://gw.example/models"},
	}
	for _, tc := range tests {
		got, err := discoveryURL(Endpoint{BaseURL: tc.base, ModelsPath: tc.path})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != tc.want {
			t.Fatalf("base %q + path %q: got %q, want %q", tc.base, tc.path, got, tc.want)
		}
	}
}

func TestPricing_ConvertsToPerTokenCosts(t *testing.T) {
	profiles := []Profile{{
		Name: "gw",
		Models: []Model{
			{ID: "gemini-3.1-pro", ContextWindow: 1048576, Cost: Cost{Input: 2.0, Output: 12.0}},
			{ID: "window-only", ContextWindow: 65536},
			{ID: "bare-id"},
		},
	}}
	got := Pricing(profiles)
	if len(got) != 2 {
		t.Fatalf("a model with no metadata should be left to the public table, got %v", got)
	}
	p := got["gemini-3.1-pro"]
	if p.InputCostPerToken != 2.0/1_000_000 || p.OutputCostPerToken != 12.0/1_000_000 {
		t.Fatalf("per-million prices should become per-token: %+v", p)
	}
	if p.MaxInputTokens != 1048576 {
		t.Fatalf("unexpected context window: %+v", p)
	}
}

// The cache rates are the dominant term in a gateway session's bill: nearly
// every round reads its prompt back out of the provider's cache. A declared
// rate that never reached the table left those tokens charged at the full
// input price.
func TestPricing_ChargesTheDeclaredCacheRates(t *testing.T) {
	table := pricing.NewTable(nil)
	table.Overlay(Pricing([]Profile{{Models: []Model{{
		ID:   "gw-sonnet",
		Cost: Cost{Input: 3.0, Output: 15.0, CacheRead: 0.3, CacheWrite: 3.75},
	}}}}))

	in, out, ok := table.CostTokens("gw-sonnet", pricing.Tokens{
		Input: 1_000_000, Cached: 1_000_000, Created: 1_000_000, Output: 1_000_000,
	})
	if !ok {
		t.Fatalf("the declared model should price")
	}
	if want := 3.0 + 0.3 + 3.75; in != want {
		t.Errorf("input cost = %v, want %v (a cached read charged at the input rate is %v)", in, want, 3.0*3)
	}
	if out != 15.0 {
		t.Errorf("output cost = %v, want 15", out)
	}
}

// A profile that names only what a cached read costs has still said
// something the public table does not know, and the rest of the entry falls
// back to that table rather than to zero.
func TestPricing_CacheRatesAloneReachTheTable(t *testing.T) {
	table := pricing.NewTable(map[string]pricing.ModelPricing{
		"gpt-4o": {InputCostPerToken: 0.0000025, OutputCostPerToken: 0.00001, MaxInputTokens: 128000},
	})
	table.Overlay(Pricing([]Profile{{Models: []Model{{ID: "gpt-4o", Cost: Cost{CacheRead: 0.25}}}}}))

	in, out, ok := table.CostTokens("gpt-4o", pricing.Tokens{Input: 1_000_000, Cached: 1_000_000, Output: 1_000_000})
	if !ok {
		t.Fatalf("the public prices should survive a cache-rate-only override")
	}
	if want := 2.5 + 0.25; in != want {
		t.Errorf("input cost = %v, want %v", in, want)
	}
	if out != 10 {
		t.Errorf("output cost = %v, want 10", out)
	}
	if window, _ := table.ContextWindow("gpt-4o"); window != 128000 {
		t.Errorf("the public window should survive, got %d", window)
	}
}

// A table entry that carries a price and has not yet learned the same
// model's cache rates keeps the ones it has when a profile overrides only
// the prices.
func TestPricing_OverlayKeepsCacheRatesAProfileOmits(t *testing.T) {
	table := pricing.NewTable(map[string]pricing.ModelPricing{
		"gpt-4o": {
			InputCostPerToken:         0.0000025,
			OutputCostPerToken:        0.00001,
			CacheReadCostPerToken:     0.00000025,
			CacheCreationCostPerToken: 0.000003125,
		},
	})
	table.Overlay(Pricing([]Profile{{Models: []Model{{ID: "gpt-4o", Cost: Cost{Input: 5.0, Output: 20.0}}}}}))

	in, _, ok := table.CostTokens("gpt-4o", pricing.Tokens{Cached: 1_000_000, Created: 1_000_000})
	if !ok {
		t.Fatalf("the model should price")
	}
	if want := 0.25 + 3.125; in != want {
		t.Errorf("input cost = %v, want %v", in, want)
	}
}

func TestPricing_OverlayKeepsWhatAProfileOmits(t *testing.T) {
	table := pricing.NewTable(map[string]pricing.ModelPricing{
		"gpt-4o": {InputCostPerToken: 0.0000025, OutputCostPerToken: 0.00001, MaxInputTokens: 128000},
	})
	table.Overlay(Pricing([]Profile{{Models: []Model{{ID: "gpt-4o", ContextWindow: 200000}}}}))

	in, out, ok := table.Cost("gpt-4o", 1_000_000, 1_000_000)
	if !ok || in != 2.5 || out != 10 {
		t.Fatalf("the public prices should survive a metadata-only override: %v %v %v", in, out, ok)
	}
	window, _ := table.ContextWindow("gpt-4o")
	if window != 200000 {
		t.Fatalf("the profile's context window should win, got %d", window)
	}
}

func TestDirs_SitBesideEachConfigFile(t *testing.T) {
	got := Dirs([]string{"/a/shhh/config.toml", "/b/shhh/config.toml", "/a/shhh/config.toml"})
	want := []string{filepath.Join("/a/shhh", "providers"), filepath.Join("/b/shhh", "providers")}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestNew_ResponsesDialect(t *testing.T) {
	var got map[string]any
	srv := profileTestHTTP.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/responses" {
			t.Errorf("expected the responses endpoint, got %q", r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"ok\"}\n\n")
		fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\"}}\n\n")
	}))
	defer srv.Close()

	p := Profile{
		Name:    "gateway",
		API:     aPIOpenAIResponses,
		BaseURL: srv.URL + "/v1",
		APIKey:  "k",
		Headers: map[string]string{"X-Title": "shhh"},
		Rewrite: []Rule{
			// A reasoning model needs an effort setting the vanilla request
			// has no place for, and rejects the temperature it never asked
			// for. Both are profile edits, not provider code.
			{When: Match{Model: "gpt-5*"}, Direction: directionRequest, Op: opSet, Path: "reasoning.effort", Value: "high"},
			{When: Match{Model: "gpt-5*"}, Direction: directionRequest, Op: opDelete, Path: "temperature"},
		},
	}
	prov, err := New(p, llm.ResolveOpts{Model: "gpt-5.6-terra", HTTPClient: profileTestHTTP.Client()})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if prov.Name() != "gateway" {
		t.Fatalf("expected the profile's name, got %q", prov.Name())
	}

	temp := 0.5
	ch, err := prov.StreamCompletion(context.Background(), []llm.Message{
		{Role: llm.RoleUser, Content: "hi"},
	}, llm.CompletionOpts{Temperature: &temp})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var text string
	for ev := range ch {
		if ev.Err != nil {
			t.Fatalf("unexpected stream error: %v", ev.Err)
		}
		text += ev.Token
	}
	if text != "ok" {
		t.Fatalf("expected the streamed token, got %q", text)
	}
	if _, present := got["temperature"]; present {
		t.Fatal("the rule should have removed temperature before it reached the gateway")
	}
	reasoning, ok := got["reasoning"].(map[string]any)
	if !ok || reasoning["effort"] != "high" {
		t.Fatalf("the rule should have added the reasoning block, got %v", got["reasoning"])
	}
}

func TestValidate_AcceptsTheResponsesDialect(t *testing.T) {
	path := writeProfile(t, t.TempDir(), "gw.toml", "base_url = \"https://gw.example/v1\"\napi = \"openai-responses\"")
	loaded, err := LoadFile(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(loaded) != 1 {
		t.Fatalf("want one profile, got %d", len(loaded))
	}
	p := loaded[0]
	if p.API != aPIOpenAIResponses {
		t.Fatalf("unexpected dialect: %q", p.API)
	}
}

// A gateway is where an unclassified failure would hurt most: the endpoint is
// someone else's, its error prose is its own, and the session has no other
// way to find out what went wrong. So each dialect a profile can speak is
// pointed at a server that fails, and the failure has to arrive named — and
// named as the profile rather than as the built-in dialect underneath it.
func TestNew_ClassifiesGatewayFailures(t *testing.T) {
	cases := []struct {
		name    string
		api     string
		path    string
		status  int
		body    string
		want    failure.Class
		wantErr error
	}{
		{
			name: "openai chat", api: aPIOpenAIChat, path: "/v1/chat/completions",
			status: http.StatusTooManyRequests,
			body:   `{"error":{"message":"Rate limit reached for this gateway","type":"rate_limit_error"}}`,
			want:   failure.ClassRateLimit, wantErr: failure.ErrRateLimited,
		},
		{
			name: "openai responses", api: aPIOpenAIResponses, path: "/v1/responses",
			status: http.StatusUnauthorized,
			body:   `{"error":{"message":"Incorrect API key provided","type":"invalid_request_error"}}`,
			want:   failure.ClassAuth, wantErr: failure.ErrAuth,
		},
		{
			name: "anthropic messages", api: aPIAnthropicMessage, path: "/v1/messages",
			status: 529,
			body:   `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`,
			want:   failure.ClassOverloaded, wantErr: failure.ErrOverloaded,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := profileTestHTTP.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			prov, err := New(Profile{
				Name:    "gateway",
				API:     tc.api,
				BaseURL: srv.URL + "/v1",
				APIKey:  "sk-gateway-4f9c",
			}, llm.ResolveOpts{Model: "some-model", HTTPClient: profileTestHTTP.Client()})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			// The chat dialects report the failure when the request is made;
			// the Messages API reports it on the stream. Either way it has to
			// arrive classified.
			ch, err := prov.StreamCompletion(context.Background(), []llm.Message{
				{Role: llm.RoleUser, Content: "hi"},
			}, llm.CompletionOpts{})
			if err == nil {
				if ch == nil {
					t.Fatal("expected either an error or a stream")
				}
				for ev := range ch {
					if ev.Err != nil {
						err = ev.Err
						break
					}
				}
			}
			if err == nil {
				t.Fatal("expected the gateway's failure to reach the caller")
			}

			f, ok := failure.As(err)
			if !ok {
				t.Fatalf("a gateway failure reached the caller unclassified: %v", err)
			}
			if f.Class != tc.want {
				t.Errorf("class = %q, want %q (message %q)", f.Class, tc.want, f.Message)
			}
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("errors.Is did not match the class sentinel: %v", err)
			}
			if f.Provider != "gateway" {
				t.Errorf("provider = %q, want the profile's own name", f.Provider)
			}
		})
	}
}

func TestPricing_CarriesADeclaredReasoningShape(t *testing.T) {
	got := Pricing([]Profile{{Models: []Model{
		{ID: "gw-opus", Reasoning: Reasoning{Kind: "adaptive", Levels: []string{"xhigh", "max"}, AlwaysOn: true}},
		{ID: "gw-plain", Reasoning: Reasoning{Kind: "none"}},
		{ID: "gw-budget", Reasoning: Reasoning{Kind: "budget"}},
	}}})
	if len(got) != 3 {
		t.Fatalf("a reasoning declaration alone earns an entry, got %v", got)
	}
	opus := got["gw-opus"]
	if !opus.ReasoningKnown || !opus.SupportsReasoning || !opus.AdaptiveThinking || !opus.XHighEffort || !opus.MaxEffort || !opus.ThinkingAlwaysOn {
		t.Errorf("adaptive declaration: %+v", opus)
	}
	if plain := got["gw-plain"]; !plain.ReasoningKnown || plain.SupportsReasoning {
		t.Errorf("none is a statement, not an absence: %+v", plain)
	}
	if budget := got["gw-budget"]; !budget.LegacyThinking || budget.AdaptiveThinking || budget.XHighEffort {
		t.Errorf("budget declaration: %+v", budget)
	}

	// "none" overrides what the public table believed; a profile that said
	// nothing keeps it.
	table := pricing.NewTable(map[string]pricing.ModelPricing{
		"gw-plain": {SupportsReasoning: true, AdaptiveThinking: true},
		"gw-quiet": {SupportsReasoning: true, XHighEffort: true},
	})
	table.Overlay(Pricing([]Profile{{Models: []Model{
		{ID: "gw-plain", Reasoning: Reasoning{Kind: "none"}},
		{ID: "gw-quiet", ContextWindow: 1000},
	}}}))
	if e, _ := table.Entry("gw-plain"); e.SupportsReasoning {
		t.Errorf("a declared none should win over the table: %+v", e)
	}
	if e, _ := table.Entry("gw-quiet"); !e.SupportsReasoning || !e.XHighEffort {
		t.Errorf("silence keeps the table's flags: %+v", e)
	}
}

func TestReasoning_Validate(t *testing.T) {
	bad := []Reasoning{
		{Kind: "sometimes"},
		{Kind: "effort", Levels: []string{"ultra"}},
		{Levels: []string{"xhigh"}},
		{AlwaysOn: true},
	}
	for _, r := range bad {
		if err := r.validate(); err == nil {
			t.Errorf("%+v should be refused", r)
		}
	}
	good := []Reasoning{{}, {Kind: "none"}, {Kind: "Adaptive", Levels: []string{"low", "max"}, AlwaysOn: true}}
	for _, r := range good {
		if err := r.validate(); err != nil {
			t.Errorf("%+v: %v", r, err)
		}
	}
}

// A gateway in front of Anthropic models is the case profiles were built for,
// and it reaches that API in the OpenAI shape — where a request that asked
// for nothing to be cached gets nothing cached, and re-reads its whole
// opening at full price on every round. So the breakpoints have to be on a
// chat route's wire too, in the shape that dialect carries them.
func TestNew_ChatRouteCarriesTheCacheBreakpoints(t *testing.T) {
	var body map[string]any
	srv := profileTestHTTP.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "text/event-stream")
		// One chunk and then the end: a stream that carries no chunk at all
		// is a failed reply to the backend, which is not what is under test.
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	p := Profile{Name: "gateway", API: aPIOpenAIChat, BaseURL: srv.URL + "/v1", APIKey: "k"}
	prov, err := New(p, llm.ResolveOpts{Model: "anthropic/claude-sonnet-4-6", HTTPClient: profileTestHTTP.Client()})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := prov.StreamCompletion(context.Background(), []llm.Message{
		{Role: llm.RoleSystem, Content: "be helpful"},
		{Role: llm.RoleUser, Content: "one"},
		{Role: llm.RoleAssistant, Content: "two"},
		{Role: llm.RoleUser, Content: "three"},
	}, llm.CompletionOpts{})
	if err != nil {
		t.Fatal(err)
	}
	for ev := range ch {
		if ev.Err != nil {
			t.Fatalf("unexpected stream error: %v", ev.Err)
		}
	}

	if n := marksIn(t, body); n != 3 {
		t.Fatalf("the request carries %d breakpoints, want the head and the last two turns:\n%v", n, body)
	}
}

// A model the gateway routes elsewhere is sent what it was always sent: the
// marking is a statement about billing on one API, not a field to add to
// everyone's requests.
func TestNew_ChatRouteMarksNothingForAnotherVendor(t *testing.T) {
	var body map[string]any
	srv := profileTestHTTP.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	p := Profile{Name: "gateway", API: aPIOpenAIChat, BaseURL: srv.URL + "/v1", APIKey: "k"}
	prov, err := New(p, llm.ResolveOpts{Model: "openai/gpt-5.2", HTTPClient: profileTestHTTP.Client()})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := prov.StreamCompletion(context.Background(), []llm.Message{
		{Role: llm.RoleSystem, Content: "be helpful"},
		{Role: llm.RoleUser, Content: "one"},
	}, llm.CompletionOpts{})
	if err != nil {
		t.Fatal(err)
	}
	for range ch {
	}

	if n := marksIn(t, body); n != 0 {
		t.Fatalf("a request routed away from the Messages API carries %d breakpoints:\n%v", n, body)
	}
}

// The lifetime the session chose reaches a route speaking the Messages API
// directly. The same session behind two addresses should not have its opening
// expire at different times because of which one it was pointed at.
func TestNew_AnthropicRouteHonoursTheConfiguredCacheLifetime(t *testing.T) {
	var body map[string]any
	srv := profileTestHTTP.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[],\"model\":\"claude-opus-5\",\"usage\":{\"input_tokens\":1,\"output_tokens\":1}}}\n\n")
		fmt.Fprint(w, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	}))
	defer srv.Close()

	p := Profile{Name: "gateway-claude", API: aPIAnthropicMessage, BaseURL: srv.URL, APIKey: "k"}
	prov, err := New(p, llm.ResolveOpts{Model: "claude-opus-5", CacheTTL: "5m", HTTPClient: profileTestHTTP.Client()})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := prov.StreamCompletion(context.Background(), []llm.Message{
		{Role: llm.RoleSystem, Content: "be helpful"},
		{Role: llm.RoleUser, Content: "one"},
	}, llm.CompletionOpts{})
	if err != nil {
		t.Fatal(err)
	}
	for ev := range ch {
		if ev.Err != nil {
			t.Fatalf("unexpected stream error: %v", ev.Err)
		}
	}

	system, _ := body["system"].([]any)
	if len(system) != 1 {
		t.Fatalf("the request has no head to mark: %v", body["system"])
	}
	block, _ := system[0].(map[string]any)
	control, _ := block["cache_control"].(map[string]any)
	if control["ttl"] != "5m" {
		t.Fatalf("the head's marker is %v, want the lifetime the session chose", control["ttl"])
	}
}

// marksIn counts the cache breakpoints a decoded request body carries.
func marksIn(t *testing.T, body map[string]any) int {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(raw), `"cache_control"`)
}

// A profile's headers can carry a credential, and the transport sets them on
// every request the client makes, so a catalog that answers with a redirect
// would take them to whatever host it named. The listing stops there.
func TestListModels_DoesNotFollowARedirect(t *testing.T) {
	var elsewhere int
	other := profileTestHTTP.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		elsewhere++
		_, _ = w.Write([]byte(`["stolen"]`))
	}))
	defer other.Close()
	srv := profileTestHTTP.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/v1/models", http.StatusTemporaryRedirect)
	}))
	defer srv.Close()

	p := Profile{Name: "gw", API: aPIOpenAIChat, BaseURL: srv.URL + "/v1", APIKey: "secret",
		ModelsPath: "/v1/models/simple", Headers: map[string]string{"X-Gateway-Token": "t"}}
	prov, err := New(p, llm.ResolveOpts{Model: "m", HTTPClient: profileTestHTTP.Client()})
	if err != nil {
		t.Fatal(err)
	}
	names, err := prov.(catalog.Lister).ListModels(context.Background())
	if err == nil {
		t.Fatalf("a redirected listing should fail, got %v", names)
	}
	if elsewhere != 0 {
		t.Fatalf("the redirect was followed: the other host saw %d requests", elsewhere)
	}
	for _, want := range []string{"307", other.URL + "/v1/models"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the failure should name %q, got: %v", want, err)
		}
	}
}
