package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rfizzle/shhh/internal/logs"
	"github.com/rfizzle/shhh/internal/mcp/mcpname"
	"github.com/rfizzle/shhh/internal/profile"
)

// clientInfo is what shhh says it is in the initialize handshake.
var clientInfo = &sdk.Implementation{Name: "shhh", Version: "dev"}

// SetVersion stamps the version the handshake reports; the CLI knows it and
// this package does not.
func SetVersion(v string) {
	if v != "" {
		clientInfo = &sdk.Implementation{Name: "shhh", Version: v}
	}
}

// Tool is one tool a connected server offers, as the session sees it.
type Tool struct {
	// Name is the name the model calls: the server's name, two underscores,
	// the tool's own name made provider-safe. Remote is the name the server
	// knows the tool by.
	Name   string
	Remote string
	// Title is the human-readable name, falling back to Remote.
	Title       string
	Description string
	InputSchema json.RawMessage
	// ReadOnlyHint is the server's own claim that the tool changes nothing.
	// It is shown, and it grants nothing
	// (docs/capabilities/mcp.md#a-server-cannot-vouch-for-itself).
	ReadOnlyHint bool
	// Destructive is the server's own claim that the tool may destroy
	// something; the default in the protocol is true, so the flag is only
	// meaningful when a server bothered to say otherwise.
	Destructive bool
}

// PromptArgument is one value a prompt is rendered with. The protocol
// describes an argument by name and prose rather than by a JSON schema, so
// this is the whole of what a server says about one.
type PromptArgument struct {
	Name        string
	Description string
	Required    bool
}

// Prompt is one prompt a connected server offers, as the session sees it: a
// command of its own rather than a tool, because a prompt is text for the
// person to send and not a call for the model to make.
type Prompt struct {
	// Name is the command the session answers to, without its slash: the
	// server's name, the prompt separator, then the prompt's own name made
	// safe. Remote is the name the server knows it by.
	Name   string
	Remote string
	// Server is the definition's name, so a listing can group by where a
	// prompt came from without splitting the name again.
	Server string
	// Title is the human-readable name, falling back to Remote.
	Title       string
	Description string
	Arguments   []PromptArgument
}

// Usage is the prompt's argument list as one line, in the form a person
// types it: `name=` for one the server requires, `[name=]` for one it does
// not, and empty for a prompt that takes nothing. It lives here rather than
// on each surface because the menu hint, the listing row and the refusal
// that quotes it back all have to agree — a usage line that says one thing
// in the menu and another in the error is worse than none.
func (p Prompt) Usage() string {
	if len(p.Arguments) == 0 {
		return ""
	}
	parts := make([]string, 0, len(p.Arguments))
	for _, a := range p.Arguments {
		if a.Required {
			parts = append(parts, a.Name+"=")
			continue
		}
		parts = append(parts, "["+a.Name+"=]")
	}
	return strings.Join(parts, " ")
}

// Resource is one resource a connected server publishes. Reading one is a
// read whatever the server is: it returns what the server holds and changes
// nothing (docs/capabilities/mcp.md#a-resource-is-a-read).
type Resource struct {
	URI  string
	Name string
	// Title is the human-readable name, falling back to Name.
	Title       string
	Description string
	MIMEType    string
	// Size is what the server said the raw content weighs, or zero when it
	// did not say.
	Size int64
}

// catalog is everything one server offers, as one value. It is a value
// rather than three fields so a re-listing can be prepared off to the side
// and swapped in whole: a catalog half replaced would offer a prompt whose
// server no longer lists it.
type catalog struct {
	tools     []Tool
	prompts   []Prompt
	resources []Resource
}

// Server is one connected server: the definition it came from, what the
// handshake said, and what it listed.
type Server struct {
	Definition Definition
	// Info and Instructions are what the server said about itself. The
	// instructions are meant for the model and go into the prompt.
	Info         sdk.Implementation
	Instructions string
	Protocol     string
	Tools        []Tool
	Prompts      []Prompt
	Resources    []Resource

	session *sdk.ClientSession
	// stderr holds the tail of a stdio server's standard error, which is
	// where a server that would not start explains why.
	stderr *tailBuffer
	// cmd is the stdio process, kept so Close can wait for it.
	cmd *exec.Cmd
	// unauthorized is set when a remote server answered a request with 401,
	// so the failure that follows can say what to do about it.
	unauthorized atomic.Bool
	mu           sync.Mutex
	// pending is a re-listing a list-changed notification asked for, waiting
	// for a round boundary to be taken. The notification arrives on the
	// transport's own goroutine, in the middle of whatever the session is
	// doing, and a catalog swapped in there would move under the round's
	// own calls (docs/capabilities/mcp.md#a-server-may-change-what-it-offers).
	pending *catalog
	// listing says a re-listing is already in flight, so a server that
	// announces three changes in a second costs one round trip rather than
	// three.
	listing bool
	// dead is why the transport stopped answering, set once and never
	// cleared: a server that died stays dead for the session
	// (docs/capabilities/mcp.md#a-server-that-dies-is-noticed). deadTaken
	// says the death has been handed to a round boundary, so the notice is
	// raised once rather than at every boundary for the rest of the run.
	dead      string
	deadTaken bool
}

// Dial starts or reaches the server the definition names, runs the
// handshake, and lists its tools. The context is the session's, not a
// deadline: the SDK's SSE transport keeps its event stream on the context
// it was dialled with, so a context cancelled after the handshake would
// close the server behind a listing that says it connected. Callers bound
// the handshake by waiting, not by cancelling (see connectOne).
//
// mask is the test an inherited variable's name is put to before a stdio
// server is started with it: true withholds it. nil hands the process
// environment over whole, which is a session that turned the mask off
// (docs/capabilities/mcp.md#a-server-sees-the-masked-environment).
func Dial(ctx context.Context, def Definition, mask func(name string) bool) (*Server, error) {
	s := &Server{Definition: def}
	transport, err := s.transport(ctx, mask)
	if err != nil {
		return nil, err
	}
	// The handshake says what shhh will do with what the server sends. It
	// takes tools, prompts and resources, so it registers a handler for each
	// list-changed notification and the server learns it is worth sending
	// them. It still advertises no capabilities of its own: roots, sampling
	// and elicitation are requests *to* the client, shhh answers none of
	// them, and advertising one invites a request it would drop.
	client := sdk.NewClient(clientInfo, &sdk.ClientOptions{
		Capabilities:               &sdk.ClientCapabilities{},
		ToolListChangedHandler:     func(context.Context, *sdk.ToolListChangedRequest) { s.relist(ctx) },
		PromptListChangedHandler:   func(context.Context, *sdk.PromptListChangedRequest) { s.relist(ctx) },
		ResourceListChangedHandler: func(context.Context, *sdk.ResourceListChangedRequest) { s.relist(ctx) },
	})
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		// A handshake that failed may have left the process running — a
		// server that started and then never answered is the common
		// timeout — and nothing else will ever close it.
		s.kill()
		// A server that will not connect is written down because the
		// session goes on without it: its tools are simply absent, and a
		// model that never had a tool does not report missing one
		// (docs/capabilities/configuration.md#a-failure-is-written-down).
		// The transport's own error is left out — it is built from the
		// command line or the endpoint the definition names, which is the
		// one thing this file should not accumulate; `shhh mcp` shows it
		// whole, to the person who asked.
		//
		// A cancelled dial is not a server that would not connect. The
		// context here is the session's own, and a caller that has given up
		// waiting leaves this goroutine running against it — so quitting
		// with a slow server still dialling would write a line accusing it
		// of a failure that was the session ending.
		if !errors.Is(err, context.Canceled) && ctx.Err() == nil {
			logs.Logger().Warn("mcp server would not connect",
				"server", def.Name, "transport", string(def.Transport))
		}
		return nil, s.wrapErr("connect", err)
	}
	s.session = session
	if init := session.InitializeResult(); init != nil {
		if init.ServerInfo != nil {
			s.Info = *init.ServerInfo
		}
		s.Instructions = strings.TrimSpace(init.Instructions)
		s.Protocol = init.ProtocolVersion
	}
	cat, err := s.listAll(ctx, session)
	if err != nil {
		_ = session.Close()
		s.kill()
		return nil, s.wrapErr("list tools", err)
	}
	s.Tools, s.Prompts, s.Resources = cat.tools, cat.prompts, cat.resources
	return s, nil
}

// transport builds the transport for the definition. Environment references
// have already been expanded by the caller; mask is what a stdio server's
// inherited environment is built through.
func (s *Server) transport(ctx context.Context, mask func(name string) bool) (sdk.Transport, error) {
	def := s.Definition
	switch def.Transport {
	case TransportStdio:
		cmd := exec.CommandContext(context.Background(), def.Command, def.Args...)
		inherited, _ := maskedEnviron(def, mask)
		cmd.Env = mergeEnv(inherited, def.Env)
		s.stderr = &tailBuffer{max: 4096}
		cmd.Stderr = s.stderr
		s.cmd = cmd
		// A server that ignores its stdin closing is given a second to go,
		// then SIGTERM and a second more, then SIGKILL; the SDK's own
		// schedule is five seconds a step. WaitDelay bounds the wait on a
		// grandchild that kept stderr open after the server itself went.
		cmd.WaitDelay = closeStep
		return &sdk.CommandTransport{Command: cmd, TerminateDuration: closeStep}, nil
	case TransportHTTP:
		return &sdk.StreamableClientTransport{
			Endpoint:   def.URL,
			HTTPClient: s.httpClient(def.Headers),
			// The standalone notification stream is what a remote server
			// says its lists changed over. shhh acts on that now, so the
			// stream is what carries a prompt or a resource the server added
			// after the session opened; without it the catalog is whatever
			// the server held at connect, for the life of the session.
		}, nil
	case TransportSSE:
		return &sdk.SSEClientTransport{Endpoint: def.URL, HTTPClient: s.httpClient(def.Headers)}, nil
	}
	return nil, fmt.Errorf("server %s: unknown transport %q", def.Name, def.Transport)
}

// WithheldEnv names the inherited variables a stdio server does not see
// under the mask, sorted. A variable the definition sets itself is not
// among them: `env = { GITHUB_TOKEN = "${GITHUB_TOKEN}" }` is the person
// saying this server needs that one, and it is overlaid after the mask has
// run — the same exemption a declared secret gets from the mask on the
// model's own commands. It is nil for a remote server, which shhh starts no
// process for, and for a session with no mask.
func WithheldEnv(def Definition, mask func(name string) bool) []string {
	_, withheld := maskedEnviron(def, mask)
	return withheld
}

// maskedEnviron is the process environment a stdio server inherits — its
// own, less what the mask drops — and the names dropped. It exists because
// the one place shhh spawns a process for someone else's definition was
// also the one place that process was handed more than the commands the
// model runs get: an npx server installed from a README saw every
// credential on the machine, while `execute_command` saw none of them
// (docs/capabilities/mcp.md#a-server-sees-the-masked-environment).
func maskedEnviron(def Definition, mask func(name string) bool) (env, withheld []string) {
	if mask == nil || def.Transport != TransportStdio {
		return os.Environ(), nil
	}
	// os.Environ allocates a fresh slice on every call, so filtering it in
	// place cannot reach anything but this process's own copy.
	inherited := os.Environ()
	kept := inherited[:0]
	for _, pair := range inherited {
		name, _, ok := strings.Cut(pair, "=")
		if ok && mask(name) {
			if _, declared := def.Env[name]; !declared {
				withheld = append(withheld, name)
			}
			continue
		}
		kept = append(kept, pair)
	}
	sort.Strings(withheld)
	return kept, withheld
}

// mergeEnv overlays extra on base, replacing a variable already set.
func mergeEnv(base []string, extra map[string]string) []string {
	if len(extra) == 0 {
		return base
	}
	out := make([]string, 0, len(base)+len(extra))
	for _, kv := range base {
		name, _, _ := strings.Cut(kv, "=")
		if _, replaced := extra[name]; !replaced {
			out = append(out, kv)
		}
	}
	names := make([]string, 0, len(extra))
	for k := range extra {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		out = append(out, k+"="+extra[k])
	}
	return out
}

// httpClient sends the definition's headers on every request, through the
// same round tripper a gateway profile uses. It is how a token reaches a
// remote server: shhh sends what it was told to send and runs no
// authorisation flow of its own
// (docs/capabilities/mcp.md#shhh-speaks-the-protocol-and-nothing-else).
func (s *Server) httpClient(headers map[string]string) *http.Client {
	base := httpBase
	if base == nil {
		base = http.DefaultTransport
	}
	return &http.Client{Transport: &watchAuth{
		base: profile.NewTransport(profile.Endpoint{Headers: headers}, base),
		seen: &s.unauthorized,
	}}
}

// httpBase is the round tripper remote servers are reached through; nil is
// the process's default. It is the seam a test replaces so no socket opens.
var httpBase http.RoundTripper

// watchAuth notes a 401 and passes the response on untouched, so a failure
// the SDK words as a bare "Unauthorized" can be given the way out. It reads
// the status only, never a header or a body.
type watchAuth struct {
	base http.RoundTripper
	seen *atomic.Bool
}

func (w *watchAuth) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := w.base.RoundTrip(r)
	if resp != nil && resp.StatusCode == http.StatusUnauthorized {
		w.seen.Store(true)
	}
	return resp, err
}

// listAll fetches the three lists a server can hold. Only the tools decide
// whether the dial succeeded: a server that declares prompts or resources
// and then will not list them still has tools worth having, and a listing
// that failed is not a server that did not connect. Each list is asked for
// only when the handshake said the server has it, because a server that
// never declared prompts answers prompts/list with a protocol error.
func (s *Server) listAll(ctx context.Context, session *sdk.ClientSession) (catalog, error) {
	var (
		cat  catalog
		caps *sdk.ServerCapabilities
	)
	if init := session.InitializeResult(); init != nil {
		caps = init.Capabilities
	}
	tools, err := s.listTools(ctx, session)
	if err != nil {
		return catalog{}, err
	}
	cat.tools = tools
	if caps != nil && caps.Prompts != nil {
		cat.prompts, _ = s.listPrompts(ctx, session)
	}
	if caps != nil && caps.Resources != nil {
		cat.resources, _ = s.listResources(ctx, session)
	}
	return cat, nil
}

// listTools fetches every page of the server's tool list and names each
// tool for the session.
func (s *Server) listTools(ctx context.Context, session *sdk.ClientSession) ([]Tool, error) {
	var (
		tools  []Tool
		cursor string
		taken  = map[string]bool{}
	)
	for {
		res, err := session.ListTools(ctx, &sdk.ListToolsParams{Cursor: cursor})
		if err != nil {
			return nil, err
		}
		for _, t := range res.Tools {
			if t == nil || t.Name == "" {
				continue
			}
			tools = append(tools, s.toolFrom(t, taken))
		}
		if res.NextCursor == "" {
			break
		}
		cursor = res.NextCursor
	}
	sort.Slice(tools, func(i, j int) bool { return tools[i].Remote < tools[j].Remote })
	return tools, nil
}

// listPrompts fetches every page of the server's prompt list. Each prompt
// becomes a command the session answers to.
func (s *Server) listPrompts(ctx context.Context, session *sdk.ClientSession) ([]Prompt, error) {
	var (
		prompts []Prompt
		cursor  string
		taken   = map[string]bool{}
	)
	for {
		res, err := session.ListPrompts(ctx, &sdk.ListPromptsParams{Cursor: cursor})
		if err != nil {
			return nil, err
		}
		for _, p := range res.Prompts {
			if p == nil || p.Name == "" {
				continue
			}
			prompts = append(prompts, s.promptFrom(p, taken))
		}
		if res.NextCursor == "" {
			break
		}
		cursor = res.NextCursor
	}
	sort.Slice(prompts, func(i, j int) bool { return prompts[i].Remote < prompts[j].Remote })
	return prompts, nil
}

// listResources fetches every page of the server's resource list. Templates
// are deliberately not read: a template is a URI shape with a hole in it,
// and shhh has nothing to fill the hole with — what it offers is the
// resources the server named, plus whatever URI the model asks for under a
// scheme one of them established.
func (s *Server) listResources(ctx context.Context, session *sdk.ClientSession) ([]Resource, error) {
	var (
		resources []Resource
		cursor    string
	)
	for {
		res, err := session.ListResources(ctx, &sdk.ListResourcesParams{Cursor: cursor})
		if err != nil {
			return nil, err
		}
		for _, r := range res.Resources {
			if r == nil || r.URI == "" {
				continue
			}
			title := r.Title
			if title == "" {
				title = r.Name
			}
			resources = append(resources, Resource{
				URI: r.URI, Name: r.Name, Title: title,
				Description: strings.TrimSpace(r.Description),
				MIMEType:    r.MIMEType, Size: r.Size,
			})
		}
		if res.NextCursor == "" {
			break
		}
		cursor = res.NextCursor
	}
	sort.Slice(resources, func(i, j int) bool { return resources[i].URI < resources[j].URI })
	return resources, nil
}

func (s *Server) promptFrom(p *sdk.Prompt, taken map[string]bool) Prompt {
	out := Prompt{
		Name:        PromptName(s.Definition.Name, p.Name, taken),
		Remote:      p.Name,
		Server:      s.Definition.Name,
		Title:       p.Title,
		Description: strings.TrimSpace(p.Description),
	}
	if out.Title == "" {
		out.Title = p.Name
	}
	for _, a := range p.Arguments {
		if a == nil || a.Name == "" {
			continue
		}
		out.Arguments = append(out.Arguments, PromptArgument{
			Name: a.Name, Description: strings.TrimSpace(a.Description), Required: a.Required,
		})
	}
	return out
}

// relist starts a re-listing after a server said one of its lists changed,
// and leaves the result for the next round boundary. It runs off the
// notification's own goroutine because the notification arrives on the
// transport's read loop, which the request it would make also needs.
func (s *Server) relist(ctx context.Context) {
	s.mu.Lock()
	session := s.session
	if session == nil || s.listing {
		s.mu.Unlock()
		return
	}
	s.listing = true
	s.mu.Unlock()
	go func() {
		// Bounded by the same deadline the connect-time listing runs under.
		// Without one, a server that announces a change and then hangs on
		// the listing leaves this goroutine parked on the session's own
		// context for the rest of the session — and, because the guard
		// above lets one re-listing run at a time, silently swallows every
		// later notification it sends.
		ctx, cancel := context.WithTimeout(ctx, s.Definition.StartupTimeout())
		defer cancel()
		cat, err := s.listAll(ctx, session)
		s.mu.Lock()
		s.listing = false
		if err == nil {
			s.pending = &cat
		}
		s.mu.Unlock()
	}()
}

// takePending swaps in a re-listing that has arrived and reports whether
// there was one. The caller decides when: this is the round boundary, and
// nothing else in this file is allowed to move the catalog.
func (s *Server) takePending() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending == nil {
		return false
	}
	s.Tools, s.Prompts, s.Resources = s.pending.tools, s.pending.prompts, s.pending.resources
	s.pending = nil
	return true
}

// RegisteredTools are the tools of this server the session actually has:
// the ones the definition named, or every one it listed when the definition
// named none. It is one function rather than a filter at each reader
// because the toolset's tables, the prompt block's count and the listing's
// row all have to agree about what this session can call — a count that
// says twelve beside a table holding ninety is a model told it has tools
// nobody registered (docs/capabilities/mcp.md#a-large-server-is-taken-in-part).
func (s *Server) RegisteredTools() []Tool {
	if len(s.Definition.Tools) == 0 {
		return s.Tools
	}
	out := make([]Tool, 0, len(s.Definition.Tools))
	for _, t := range s.Tools {
		if s.Definition.Registers(t.Remote) {
			out = append(out, t)
		}
	}
	return out
}

// liveSession is the session under the lock Close nils it under: a request
// that starts after the session ended is an error, not a nil dereference.
func (s *Server) liveSession() *sdk.ClientSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.session
}

// Death is one server that stopped answering while the session was using
// it, and why. It is a value rather than a sentence because the sentence
// belongs to the surface that prints it, beside the ones it prints for a
// server that never started.
type Death struct {
	Name   string
	Reason string
}

// transportFailure reports whether an error from a request means the
// connection is gone rather than that the server answered badly. The
// distinction is the SDK's own and not a reading of any message: a live
// server refuses a bad request with a JSON-RPC error, and a tool that fails
// is a result with IsError set, neither of which is one of these. What is
// left is a transport that will not carry another request — the SDK's
// ErrConnectionClosed, and the read error a connection retires the calls
// still out with when its reader stops, which for an `npx` server whose
// process exited is io.EOF. A request written after the process has exited
// and before that reader has noticed is refused by the pipe itself, as
// EPIPE, which is the same fact reached from the other side: nothing is
// reading at the far end.
//
// The session's own deadline and its cancel are neither: they arrive as
// context errors, and a call this session gave up on says nothing about
// whether the server is still there.
func transportFailure(err error) bool {
	return err != nil && (errors.Is(err, sdk.ErrConnectionClosed) ||
		errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.EPIPE))
}

// markDead records that the transport is gone and ends the session, so
// every later request gets the cheap answer here instead of a round trip
// into a pipe with nothing at the far end. Reconnecting is deliberately not
// attempted: a server that died mid-session took its state with it, and a
// session that silently started a second process would be answering with a
// different server than the one the person configured
// (docs/capabilities/mcp.md#a-server-that-dies-is-noticed).
func (s *Server) markDead(reason string) {
	s.mu.Lock()
	if s.dead == "" {
		s.dead = reason
	}
	session := s.session
	s.session = nil
	s.mu.Unlock()
	if session != nil {
		_ = session.Close()
	}
	// The orderly close above reaches a process that is still there — a
	// server whose pipe broke but whose process did not — and nothing else
	// ever will, because the toolset's own Close skips a server with no
	// session.
	s.kill()
}

// Dead is why this server stopped answering, or "" while it is alive.
func (s *Server) Dead() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dead
}

// takeDeath hands the death to a round boundary, once. It is the same
// shape as takePending and for the same reason: the notice belongs to the
// boundary after it happened, not to every boundary after that.
func (s *Server) takeDeath() (Death, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dead == "" || s.deadTaken {
		return Death{}, false
	}
	s.deadTaken = true
	return Death{Name: s.Definition.Name, Reason: s.dead}, true
}

// closedErr is what a request on a server with no session gets. A server
// that died says so and says what to do about it: the model is about to
// call the same tool again, and each attempt is a round and, for a server
// nobody marked read-only, an approval card in front of a person. A
// session that is simply closing is the ordinary end of a run and needs no
// instructions.
func (s *Server) closedErr() error {
	s.mu.Lock()
	dead := s.dead
	s.mu.Unlock()
	if dead == "" {
		return fmt.Errorf("server %s: closed", s.Definition.Name)
	}
	return fmt.Errorf("server %s is no longer running; its tools are unavailable for the rest of this session. "+
		"Do not call them again: do what you can without them, and say in your answer what could not be done.\n%s",
		s.Definition.Name, dead)
}

func (s *Server) toolFrom(t *sdk.Tool, taken map[string]bool) Tool {
	schema, err := json.Marshal(t.InputSchema)
	if err != nil || len(schema) == 0 || string(schema) == "null" {
		schema = json.RawMessage(`{"type":"object","properties":{}}`)
	}
	out := Tool{
		Name:        ToolName(s.Definition.Name, t.Name, taken),
		Remote:      t.Name,
		Title:       t.Title,
		Description: strings.TrimSpace(t.Description),
		InputSchema: schema,
		Destructive: true,
	}
	if t.Annotations != nil {
		out.ReadOnlyHint = t.Annotations.ReadOnlyHint
		if t.Annotations.DestructiveHint != nil {
			out.Destructive = *t.Annotations.DestructiveHint
		}
		if out.Title == "" {
			out.Title = t.Annotations.Title
		}
	}
	if out.Title == "" {
		out.Title = t.Name
	}
	return out
}

// MaxToolNameLength is the shortest provider limit on a tool name.
const MaxToolNameLength = 64

// Separator joins a server name to a tool name (see mcpname.Separator).
const Separator = mcpname.Separator

// PromptSeparator joins a server name to a prompt name. It is a colon and
// not the tool separator because the two are different vocabularies reached
// different ways: a tool name is written by a model into a request, a prompt
// name is typed by a person after a slash, and the colon is what every other
// harness spells a namespaced command with.
const PromptSeparator = ":"

// ToolName is the name the model calls a server's tool by: server, the
// separator, then the remote name with every character a provider would
// reject replaced, cut to the provider limit and made unique against taken.
// The server name goes first so that a transcript row and a tool list both
// group by where a tool came from.
func ToolName(server, remote string, taken map[string]bool) string {
	return joinName(server, Separator, remote, "tool", taken)
}

// PromptName is the command one of a server's prompts answers to, without
// its slash. It obeys the same length rule as a tool name: the cap is the
// provider's, but a command that does not fit a menu row is no more usable
// than a tool name a provider refuses, and one vocabulary is easier to be
// right about than two.
func PromptName(server, remote string, taken map[string]bool) string {
	return joinName(server, PromptSeparator, remote, "prompt", taken)
}

// joinName builds `<server><sep><local>`: the remote name with every
// character a provider would reject replaced, the whole cut to
// MaxToolNameLength, and made unique against taken.
func joinName(server, sep, remote, fallback string, taken map[string]bool) string {
	var b strings.Builder
	for _, r := range remote {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	local := b.String()
	if local == "" {
		local = fallback
	}
	prefix := server + sep
	if room := MaxToolNameLength - len(prefix); len(local) > room {
		local = local[:room]
	}
	name := prefix + local
	for i := 2; taken[name]; i++ {
		suffix := fmt.Sprintf("_%d", i)
		name = prefix + local[:min(len(local), MaxToolNameLength-len(prefix)-len(suffix))] + suffix
	}
	taken[name] = true
	return name
}

// SplitName returns the server part of a session tool name, and whether
// the name is a server's at all.
func SplitName(name string) (server string, ok bool) { return mcpname.SplitName(name) }

// Call invokes a tool by its session name and flattens the result to the
// text the model reads. A tool error is returned as an error so the agent
// reports it the way it reports every other failed tool: a model that
// cannot see that a call failed cannot correct it.
func (s *Server) Call(ctx context.Context, tool Tool, args json.RawMessage) (string, error) {
	text, _, err := s.call(ctx, tool, args)
	return text, err
}

// call is Call with the pages the result says it read beside the text, for
// the toolset that files them in the session's sources ledger.
func (s *Server) call(ctx context.Context, tool Tool, args json.RawMessage) (string, []pageRead, error) {
	var arguments map[string]any
	if len(bytes.TrimSpace(args)) > 0 {
		if err := json.Unmarshal(args, &arguments); err != nil {
			return "", nil, fmt.Errorf("invalid arguments: %w", err)
		}
	}
	if arguments == nil {
		arguments = map[string]any{}
	}
	session := s.liveSession()
	if session == nil {
		return "", nil, s.closedErr()
	}
	res, err := session.CallTool(ctx, &sdk.CallToolParams{Name: tool.Remote, Arguments: arguments})
	if err != nil {
		return "", nil, s.noticeIfDead("call "+tool.Remote, err)
	}
	text := Flatten(res)
	if res.IsError {
		if text == "" {
			text = "the tool reported an error"
		}
		return "", nil, fmt.Errorf("%s: %s", tool.Remote, text)
	}
	return text, pagesRead(res), nil
}

// pageRead is one web page a tool result carried: the address it came from
// and how much of it arrived.
type pageRead struct {
	URI   string
	Bytes int
}

// pagesRead is how a server's tool is told to be a page read: by the shape
// of what it returned, not by a list of tool names. A result that embeds a
// resource whose uri is an http or https address is the server handing back
// the contents of that address, which is what reading a page is; the
// protocol has no other way to say "this text is that page". A resource
// link is not one — it points at an address without carrying anything from
// it, which is what a search result does — and neither is text that merely
// mentions a URL. Reading the shape rather than asking the person to declare
// which tools fetch means a server the session has never seen files its
// reads the first time it makes one
// (docs/capabilities/chat.md#what-was-read).
func pagesRead(res *sdk.CallToolResult) []pageRead {
	if res == nil {
		return nil
	}
	var out []pageRead
	for _, c := range res.Content {
		v, ok := c.(*sdk.EmbeddedResource)
		if !ok || v.Resource == nil || !webAddress(v.Resource.URI) {
			continue
		}
		n := len(v.Resource.Text)
		if n == 0 {
			n = len(v.Resource.Blob)
		}
		out = append(out, pageRead{URI: v.Resource.URI, Bytes: n})
	}
	return out
}

// webAddress reports whether a uri names a page on the web rather than
// something in the server's own addressing space.
func webAddress(uri string) bool {
	scheme, _, ok := strings.Cut(strings.TrimSpace(uri), "://")
	if !ok {
		return false
	}
	scheme = strings.ToLower(scheme)
	return scheme == "http" || scheme == "https"
}

// Render asks the server for one prompt's messages, filled in with args,
// and returns them as the text the person is about to send. A prompt is a
// person's turn and not a model's call, which is why nothing here is gated:
// they typed the command, and what comes back becomes the message that
// command stands for (docs/capabilities/mcp.md#a-prompt-is-a-command).
func (s *Server) Render(ctx context.Context, p Prompt, args map[string]string) (string, error) {
	session := s.liveSession()
	if session == nil {
		return "", s.closedErr()
	}
	res, err := session.GetPrompt(ctx, &sdk.GetPromptParams{Name: p.Remote, Arguments: args})
	if err != nil {
		return "", s.noticeIfDead("get prompt "+p.Remote, err)
	}
	return FlattenPrompt(res), nil
}

// Read fetches one resource and flattens it to the text the model reads.
// The result is not the server's word about anything: a resource read
// returns what the server holds and changes nothing, whatever the server
// says about itself (docs/capabilities/mcp.md#a-resource-is-a-read).
func (s *Server) Read(ctx context.Context, uri string) (string, error) {
	text, _, err := s.read(ctx, uri)
	return text, err
}

// read is Read with the page the read was beside the text, for the toolset
// that files it in the session's sources ledger: a uri at an http or https
// address is a page, whatever the server's own resources are otherwise.
func (s *Server) read(ctx context.Context, uri string) (string, []pageRead, error) {
	session := s.liveSession()
	if session == nil {
		return "", nil, s.closedErr()
	}
	res, err := session.ReadResource(ctx, &sdk.ReadResourceParams{URI: uri})
	if err != nil {
		return "", nil, s.noticeIfDead("read "+uri, err)
	}
	return FlattenResource(res), resourcePage(uri, res), nil
}

// resourcePage is the page a resource read was, if its uri is a web address:
// one row for the address asked for, sized by everything that came back.
func resourcePage(uri string, res *sdk.ReadResourceResult) []pageRead {
	if res == nil || !webAddress(uri) {
		return nil
	}
	n := 0
	for _, c := range res.Contents {
		if c == nil {
			continue
		}
		if c.Text != "" {
			n += len(c.Text)
		} else {
			n += len(c.Blob)
		}
	}
	return []pageRead{{URI: uri, Bytes: n}}
}

// FlattenPrompt renders a prompt's messages as the one turn they become.
// A message the server marked as the assistant's is labelled, because a
// prompt that scripts both sides of an exchange reads as nonsense when the
// two halves are run together unmarked; a prompt that is all the person's
// words — which is nearly all of them — is left as prose.
func FlattenPrompt(res *sdk.GetPromptResult) string {
	if res == nil {
		return ""
	}
	labelled := false
	for _, m := range res.Messages {
		if m != nil && m.Role != "" && m.Role != "user" {
			labelled = true
		}
	}
	var parts []string
	for _, m := range res.Messages {
		if m == nil {
			continue
		}
		text := flattenContent([]sdk.Content{m.Content})
		if text == "" {
			continue
		}
		if labelled {
			text = string(m.Role) + ": " + text
		}
		parts = append(parts, text)
	}
	return strings.TrimRight(strings.Join(parts, "\n\n"), "\n")
}

// FlattenResource renders a resource read as text: every text part as it
// is, and every blob as the one-line notice a binary gets everywhere else
// here — the model cannot read bytes through a text tool, and a base64 blob
// in its context is a page of noise that costs more than the notice.
func FlattenResource(res *sdk.ReadResourceResult) string {
	if res == nil {
		return ""
	}
	var parts []string
	for _, c := range res.Contents {
		if c == nil {
			continue
		}
		switch {
		case c.Text != "":
			parts = append(parts, c.Text)
		case len(c.Blob) > 0:
			parts = append(parts, binaryNotice(c.URI, c.MIMEType, len(c.Blob)))
		}
	}
	return strings.TrimRight(strings.Join(parts, "\n"), "\n")
}

// binaryNotice is what stands in for bytes the model cannot read, wherever
// they arrive from: a tool result's embedded resource and a resource read
// get the same line, because they are the same thing to the reader of the
// transcript.
func binaryNotice(uri, mediaType string, n int) string {
	return fmt.Sprintf("[resource omitted: %s, %s, %s]", uri, mediaType, byteCount(n))
}

// Flatten renders a result as text: text blocks as they are, embedded text
// resources as their text, and every binary block as a one-line notice
// saying what was left out and how big it was — the model cannot read an
// image through a text tool, and a base64 blob in its context is a page of
// noise that costs more than the notice. Structured content is the
// fallback when a result carried no text at all.
func Flatten(res *sdk.CallToolResult) string {
	if res == nil {
		return ""
	}
	text := flattenContent(res.Content)
	if text == "" && res.StructuredContent != nil {
		if b, err := json.MarshalIndent(res.StructuredContent, "", "  "); err == nil {
			text = string(b)
		}
	}
	return text
}

// flattenContent is the one reading of a content list, shared by a tool
// result and a prompt message so the two never describe the same block two
// different ways.
func flattenContent(content []sdk.Content) string {
	var parts []string
	for _, c := range content {
		switch v := c.(type) {
		case *sdk.TextContent:
			parts = append(parts, v.Text)
		case *sdk.ImageContent:
			parts = append(parts, fmt.Sprintf("[image omitted: %s, %s]", v.MIMEType, byteCount(len(v.Data))))
		case *sdk.AudioContent:
			parts = append(parts, fmt.Sprintf("[audio omitted: %s, %s]", v.MIMEType, byteCount(len(v.Data))))
		case *sdk.ResourceLink:
			line := "[resource: " + v.URI
			if v.Title != "" {
				line += " — " + v.Title
			} else if v.Name != "" {
				line += " — " + v.Name
			}
			parts = append(parts, line+"]")
		case *sdk.EmbeddedResource:
			if v.Resource == nil {
				continue
			}
			switch {
			case v.Resource.Text != "":
				parts = append(parts, v.Resource.Text)
			case len(v.Resource.Blob) > 0:
				parts = append(parts, binaryNotice(v.Resource.URI, v.Resource.MIMEType, len(v.Resource.Blob)))
			}
		}
	}
	return strings.TrimRight(strings.Join(parts, "\n"), "\n")
}

func byteCount(n int) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f kB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

// noticeIfDead is what every request that failed goes through: a transport
// that has gone marks the server dead here, once, whichever request found
// out — the tool call, the resource read or the prompt render — and every
// one of them then answers with the same sentence. Anything else is the
// server's own refusal and is reported as the step that failed.
func (s *Server) noticeIfDead(step string, err error) error {
	if !transportFailure(err) {
		return s.wrapErr(step, err)
	}
	s.markDead(s.stepErr(step, err).Error())
	return s.closedErr()
}

// wrapErr names the server and the step, and appends what a stdio server
// wrote to stderr — for a server that would not start, that is usually the
// whole answer.
func (s *Server) wrapErr(step string, err error) error {
	return fmt.Errorf("server %s: %w", s.Definition.Name, s.stepErr(step, err))
}

// stepErr is the same failure without the server's name in front of it: the
// step, the cause, and the stderr tail. It is what a death is remembered as,
// because every surface that prints one names the server itself — the rail's
// row, the listing's row, the session's note and the sentence the model
// reads all lead with it, and a reason that led with it too would say
// "server gh: server gh: call …".
//
// The cause is wrapped rather than printed. What the caller matches on is
// what it decided itself — its own deadline, its own cancel — and a wrap
// that flattened the chain would leave it reading the sentence back out of a
// string to tell a timeout from a person pressing the interrupt.
func (s *Server) stepErr(step string, err error) error {
	tail := ""
	if s.stderr != nil {
		if t := s.stderr.String(); t != "" {
			tail = "\n" + t
		}
	}
	if s.unauthorized.Load() {
		// The server's name is on the line already; the url and the headers
		// are not repeated, since either may carry a credential.
		tail = "\nshhh has no sign-in flow: send a token with `shhh mcp add --header`, or put a local proxy that holds the session in front of the server" + tail
	}
	return fmt.Errorf("%s: %w%s", step, err, tail)
}

// kill ends a stdio server's process if it was started. Close is the
// orderly way; this is for the paths where there is no session to close.
func (s *Server) kill() {
	if s.cmd != nil && s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
	}
}

// Stderr is the tail of what a stdio server wrote to standard error, or "".
func (s *Server) Stderr() string {
	if s == nil || s.stderr == nil {
		return ""
	}
	return s.stderr.String()
}

// closeStep is how long a stdio server is given at each step of its end:
// stdin closed, then SIGTERM, then SIGKILL.
const closeStep = time.Second

// Close ends the session; a stdio server gets stdin closed, then a SIGTERM
// a second later, then a SIGKILL a second after that. It returns what the
// session's close reported.
func (s *Server) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.session == nil {
		return nil
	}
	err := s.session.Close()
	s.session = nil
	if err != nil {
		return s.wrapErr("close", err)
	}
	return nil
}

// tailBuffer keeps the last max bytes written to it. A server's stderr is
// bounded so a chatty one cannot grow the session's memory, and the tail
// rather than the head because the reason for a failure is at the end.
type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
	max int
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.max {
		t.buf = append([]byte(nil), t.buf[len(t.buf)-t.max:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.buf))
}

func secondsToDuration(n int) time.Duration { return time.Duration(n) * time.Second }
