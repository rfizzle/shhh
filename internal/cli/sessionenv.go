package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/rfizzle/agentcore/agent"
	"github.com/rfizzle/agentcore/meter"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/llm/capability"
	llmeffort "github.com/rfizzle/llm/effort"
	"github.com/rfizzle/llm/pricing"
	"github.com/rfizzle/shhh/internal/ask"
	"github.com/rfizzle/shhh/internal/cli/report"
	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/observe"
	"github.com/rfizzle/shhh/internal/project"
	"github.com/rfizzle/shhh/internal/prompt"
	"github.com/rfizzle/shhh/internal/resolve"
	"github.com/rfizzle/shhh/internal/shell"
	"github.com/rfizzle/shhh/internal/spendlimit"
	"github.com/rfizzle/shhh/internal/ui/chat"
	"github.com/spf13/cobra"
)

type sessionEnv struct {
	cfg       config.Config
	prov      llm.Provider
	provName  string
	modelName string
	sysPrompt string
	// prompts are the wordings a [prompts] file replaced, read once here so
	// the session, its children and the stamp all see the same set
	// (prompts.go). Empty fields are the built-in wordings.
	prompts sessionPrompts
	// projectTokens is the estimated context cost of the project instruction
	// files injected into the system prompt, which /stats and the inspector
	// rail name as its own occupancy category.
	projectTokens int64
	// survey is the checkout as it stood when the session opened. It is
	// carried rather than taken again because it costs a tree walk and two
	// git invocations, and the model's prompt block and the start screen are
	// two readings of one answer.
	survey project.Info
	// workspace is the workspace prompt block over the checkout as it stands
	// when it is called: the survey the session opened on with its git half
	// asked again, and whoever else is in the checkout asked again with it.
	// It is here rather than at either of its readers because a conversation
	// rebuilt by a compaction and a child spawned an hour in are describing
	// the same tree, and two readings taken separately would be two answers.
	workspace func() string
	messages  []llm.Message
	stream    agent.StreamFunc
	// keepAlive sends the refresh that keeps the prompt cache warm: the
	// session's own request with the output capped at one token, billed to
	// the agent, its answer discarded.
	keepAlive   func(ctx context.Context, msgs []llm.Message) (llm.Usage, error)
	switchModel func(string)
	// model reads the session's model as it is now, which /model and a
	// provider switch move; modelName is the one it opened on.
	model func() string
	// providerNow reads the provider the session is on as it is now, which
	// a provider switch moves; provName is the one it opened on.
	providerNow func() string
	// endpointModels is the opening provider's own model list, nil where it
	// cannot list one: the picker and the spawn's model check share it.
	endpointModels *endpointModels
	// effort is the reasoning level the session resolved to, and
	// switchReasoning is what /reasoning and the palette change it with.
	// Like the model it is read by the stream closure from another
	// goroutine, so it lives under the same mutex.
	effort          llmeffort.Level
	switchReasoning func(llmeffort.Level)
	// reasoning reads the level that is live now, for the streams built once
	// at session start and used for the rest of it — a sub-agent's. Without
	// it a level set with /reasoning would be true of the session and false of
	// every child it spawns.
	reasoning func() llmeffort.Level
	// replaceTools edits the toolset the next request carries: a profile
	// drafted mid-session changes what spawn_agent may name.
	replaceTools func(func([]llm.Tool) []llm.Tool)
	// replaceKey and switchProvider are what a provider failure's [k] and
	// [p] do: both rebuild the provider in place, and both leave the
	// session untouched when the rebuild fails.
	replaceKey     func(string) error
	switchProvider func(string) error
	// activeProvider is the provider the stream is on now, which a switch
	// replaces; the picker's display names are read from it.
	activeProvider func() llm.Provider
	// flows holds the models the config screen took for this session alone
	// (summarizer.go). Its zero value holds none, which is every surface but
	// the interactive session.
	flows flowOverrides
	// live holds the values the config screen had the session take at a turn
	// boundary and that no file holds, so the screen opened again says what
	// the session is on (configModel.resume). It is the memory of what was
	// handed over, not what moves the session.
	live flowOverrides
	// flowsMoved is told when one of them changes, so the record can say
	// what the rest of the session is asked on. Nil tells nobody.
	flowsMoved func()
	// resolveWith is the model and the reasoning level this session would
	// have opened on over cfg, read in the order it was opened with — its
	// flags, the environment, its command's own model key, then the file —
	// so a value the settings screen takes for it outranks nothing the
	// session's opening did not let the file outrank. Nil reads the file's
	// keys alone.
	resolveWith func(cfg config.Config) resolve.Resolved
}

// userInstructionsPath is the user's own instructions file: instructions.md
// beside the config file, taken from the first config directory that has
// one. It is beside the config rather than inside a checkout because it is
// the user's own writing — what they want of every session, everywhere —
// so it is read wherever shhh runs and asks nothing of the project.
//
// Empty when there is none, which is the ordinary case: this file exists
// only if someone wrote it.
func userInstructionsPath() string {
	for _, p := range config.Paths() {
		candidate := filepath.Join(filepath.Dir(p), "instructions.md")
		if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
			return candidate
		}
	}
	return ""
}

// systemPrompt builds the session's system prompt from the checkout as it
// stands, and answers with the cost of the instruction files inside it and
// the survey it was built from — the same reading the start screen draws, so
// the tree is walked once rather than twice. configExtra is the standing
// addition from the config file; everything else the session has to say has
// already been folded into its own extra by the time this is called.
//
// It is called at launch and again at a session boundary, which is why it is
// a function rather than the top of buildSessionEnv: a new conversation opens
// on the checkout it is in now — a branch switched, an instruction file
// edited, a tree that has moved — and a second copy of this assembly is how
// the two would come to disagree about what a session starts from.
func (s chatSession) systemPrompt(configExtra string) (text string, projectTokens int64, survey project.Info) {
	// DetectExec, not Detect: this session's model is told the shell its own
	// commands will run through, which is the execution shell rather than the
	// user's (internal/shell).
	info := shell.DetectExec()
	// The instruction files the session's own directory would read: the
	// user's own, then the project's from its root down to here. Read here
	// because the system prompt is built here — a session that re-read them
	// per turn would be paying for a file nobody edited.
	instructions := project.Instructions(info.Cwd, userInstructionsPath())
	// One survey per prompt, read by both the model and the start screen.
	// It shells out to git and walks the tree, so the two readers share the
	// answer rather than each asking.
	survey = project.Survey("")
	// The one thing the survey cannot see for itself. It rides on the survey
	// so the workspace block and the start screen, which are both written
	// from it, cannot state two different answers.
	survey.Sibling = s.sibling.since()
	block, dropped := project.InstructionBlockCut(instructions, prompt.InstructionBudget)
	// What the cut dropped and what the files name that is gone ride on the
	// survey too, for the screen: the count is this block's, so the screen
	// cannot state a cut the prompt did not make.
	survey.Instruction = project.CheckInstructions(instructions, survey.Root, dropped)
	survey.Instruction.Block = block
	extra := prompt.CombineExtra(configExtra, block, project.PromptBlock(survey), trustPromptBlock(projectTrust(), s.conversation), s.promptExtra)
	return s.buildPrompt(info, extra), agent.EstimateTokens(block), survey
}

// workspaceBlock is the checkout read again, or nothing where the session was
// assembled without a survey to read it from — a host with no reading of the
// tree says nothing about it rather than stopping the child that asked.
func (e *sessionEnv) workspaceBlock() string {
	if e == nil || e.workspace == nil {
		return ""
	}
	return e.workspace()
}

// currentModel is the session's model as it is now, or the one it opened on
// where the session was assembled without the live reading.
func (e *sessionEnv) currentModel() string {
	if e.model == nil {
		return e.modelName
	}
	return e.model()
}

// childModel is the session layer a child's model resolves to. Children are
// bound to the provider the session opened on, so it is the current model
// only while the session is still on that provider; after a provider switch
// it is the opening model, which that provider can run.
func (e *sessionEnv) childModel() string {
	if e.providerNow != nil && e.providerNow() != e.provName {
		return e.modelName
	}
	return e.currentModel()
}

// addBuiltPrompt joins a block to a system prompt that has already been
// built, and to the message carrying it. Most of what the model is told is
// folded in before the prompt is built, but a few facts are not known that
// early — what contains this session's commands is resolved after the
// provider is, and a session-start hook has not run yet — and a block that
// waited for the next prompt to be built would be a block the session it was
// resolved for never sees.
func (e *sessionEnv) addBuiltPrompt(block string) {
	if e == nil || block == "" {
		return
	}
	e.sysPrompt = prompt.CombineExtra(e.sysPrompt, block)
	if len(e.messages) > 0 && e.messages[0].Role == llm.RoleSystem {
		e.messages[0].Content = e.sysPrompt
	}
}

func buildSessionEnv(cmd *cobra.Command, session chatSession, ledger *meter.Ledger, prices *pricing.Table) (*sessionEnv, error) {
	// --require-sandbox is folded in here rather than where containment is
	// built, because it is not only containment that reads it: a sub-agent's
	// command path asks the config too, and a flag that reached one builder
	// would be a flag the other silently ignored (sandbox.go).
	cfg := withRequiredContainment(ConfigFrom(cmd.Context()), session.requireSandbox)
	ledger.SetBudget(spendBudget(cfg))
	ledger.SetCacheLease(cfg.ProviderCacheTTL())

	// What the checkout was not allowed to put into this session, or what
	// changed in a checkout trusted before, said once before it starts. Both
	// the interactive and the headless session come through here, and the
	// headless one has no screen to read it off later. The re-stamp is what
	// makes it once: the next session reads the checkout as this one found it
	// (trust.go).
	if note := trustStartupNote(); note != "" {
		_ = report.Fprintln(os.Stderr, report.Row{State: report.Warn, Subject: note})
	}
	restampProjectTrust()
	// And the keys its settings file named that the load did not read, beside
	// the trust note and for the same reason: the session starts on the
	// person's own value for each, and a headless run has no screen that says
	// which (docs/capabilities/configuration.md#a-refused-key-is-skipped-and-named).
	for _, line := range ProjectConfigFrom(cmd.Context()).NotReadLines() {
		_ = report.Fprintln(os.Stderr, report.Row{State: report.Warn, Subject: "settings: " + line})
	}
	// And the tools the checkout declared that its commands will not find,
	// for the same reason and to both kinds of session: the headless one is
	// the one that cannot be offered the install, and says so.
	if note := session.toolchainNote(); note != "" {
		_ = report.Fprintln(os.Stderr, report.Row{State: report.Warn, Subject: note})
	}

	flags := session.flags
	// A session reads the model key of the command it is — `chat` or
	// `code` — ahead of provider.model, and so does its `--print` run and a
	// served one. A backlog run's stages are these commands, so each stage
	// takes the key of the command it was started as.
	fillConfigHalf(flags, cfg, session.kind)

	resolved := resolve.Resolve(*flags)
	opened, kind := *flags, session.kind
	resolveWith := func(c config.Config) resolve.Resolved {
		o := opened
		fillConfigHalf(&o, c, kind)
		return resolve.Resolve(o)
	}

	p, req, err := resolveProvider(cmd.Context(), cfg, providerRequest{
		Provider: resolved.Provider,
		Model:    resolved.Model,
		APIKey:   flags.FlagAPIKey,
		Checkout: ProjectConfigFrom(cmd.Context()),

		FlagProvider: flags.FlagProvider,
	})
	if err != nil {
		return nil, err
	}
	resolved.Provider, resolved.Model = req.Provider, req.Model

	sysPrompt, projectTokens, survey := session.systemPrompt(cfg.Behavior.SystemPromptExtra)
	// The checkout is read once, by the survey, and every reader of the tree
	// the session opens with starts from that reading; what it cost is a
	// phase of the start like any other.
	notePhase(startupFrom(cmd.Context()), observe.PhaseCheckout, survey.Checkout.Took)

	// Before anything is built on them: a named wording that cannot be read
	// stops the session here rather than letting it run on the built-in one.
	prompts, err := loadPrompts(cfg.Prompts, projectPrompts())
	if err != nil {
		return nil, err
	}

	messages := []llm.Message{
		{Role: llm.RoleSystem, Content: sysPrompt},
	}

	effort, err := llmeffort.Parse(resolved.Reasoning)
	if err != nil {
		return nil, err
	}

	compOpts := llm.CompletionOpts{
		Model:  resolved.Model,
		Tools:  session.toolDefs,
		Effort: effort,
	}

	// /model switches the model mid-session, and a provider failure's [k] and
	// [p] switch the key and the provider under it. All three are
	// read by the stream closure from a background goroutine, so one mutex
	// guards the model, the provider and the key it was built with.
	var sessionMu sync.Mutex
	currentModel := resolved.Model
	currentTools := session.toolDefs
	currentEffort := effort
	currentProvider := resolved.Provider
	currentKey := req.APIKey
	currentBaseURL := req.BaseURL

	// rebuild resolves the provider again with whatever the session has
	// changed. It replaces nothing until the new provider is built: a key
	// that cannot be resolved leaves the session exactly as it was.
	//
	// What it swaps is the stream — the turn's own requests. The permission
	// classifier, the observability recorder, the /model lister and the
	// endpoint's context windows were wired to the provider this session
	// opened on and keep it; a classifier that fails on a dead key falls
	// back to asking, which is the right answer anyway, and a window read
	// off an endpoint nobody is talking to any more is a model name the new
	// provider does not use.
	rebuild := func(name, key string) error {
		sessionMu.Lock()
		baseURL, model := currentBaseURL, currentModel
		sessionMu.Unlock()
		if name != resolved.Provider {
			// A base URL belongs to the endpoint it was chosen for; carrying
			// one across a provider switch points the new dialect at the old
			// gateway.
			baseURL = ""
		}
		proj, flag := ProjectConfigFrom(cmd.Context()), flags.FlagProvider
		apiKey, configKey, kErr := providerKeys(cfg, proj, flag, name, key)
		if kErr != nil {
			return kErr
		}
		baseURL, configBase := providerBase(cfg, proj, flag, name, baseURL)
		next, rErr := llm.Resolve(name, llm.ResolveOpts{
			APIKey:                apiKey,
			Model:                 model,
			BaseURL:               baseURL,
			TokenSource:           providerTokens(name),
			ConfigAPIKey:          configKey,
			ConfigBaseURL:         configBase,
			ConfigName:            cfg.ProviderDisplayName(),
			CacheTTL:              cfg.ProviderCacheTTL(),
			StreamIdleSeconds:     cfg.ProviderStreamIdle(),
			DropThoughtSignatures: dropThoughtSignatures(),
		})
		if rErr != nil {
			return rErr
		}
		sessionMu.Lock()
		p, currentProvider, currentKey, currentBaseURL = next, name, key, baseURL
		if name != resolved.Provider {
			if model := llm.Defaults(name).Model; model != "" {
				currentModel = model
			}
		}
		sessionMu.Unlock()
		return nil
	}

	stream := func(msgs []llm.Message, choice string) (<-chan llm.StreamEvent, context.CancelFunc, error) {
		ctx, cancel := context.WithCancel(cmd.Context())
		opts := compOpts
		// The caller's, not the session's: a turn wants the tools open and a
		// compaction wants prose, and only the caller knows which it is.
		opts.ToolChoice = choice
		sessionMu.Lock()
		opts.Model = currentModel
		opts.Tools = currentTools
		opts.Effort = currentEffort
		active := p
		sessionMu.Unlock()
		// The servers' tools are read from the toolset on each request rather
		// than captured when the session opened: a server that answered after
		// the start joins at a turn boundary, and the request after that
		// carries it (docs/capabilities/mcp.md#a-server-may-change-what-it-offers).
		opts.Tools = session.requestTools(opts.Tools)
		// The last door before the provider: the agent scrubs the
		// conversation it keeps, and this scrubs the request it sends, so
		// a message that reached the stream some other way is caught here.
		msgs = session.vault.ScrubMessages(msgs)
		// The gate is re-applied per request rather than once at startup,
		// because [k] and [p] can swap the provider underneath the session
		// and a gate wrapped around the old one would stop billing.
		// And a request whose own prompt would carry the spend past the cap
		// is not sent, where the gate below only refuses the one after it
		// (docs/capabilities/headless.md#what-the-cap-does-not-bound).
		if sErr := spendlimit.Check(ledger, prices, int64(cfg.Provider.CostCapCents), active.Name(), opts.Model, msgs); sErr != nil {
			cancel()
			return nil, nil, sErr
		}
		ev, sErr := ledger.For(active, meter.SourceAgent).StreamCompletion(ctx, msgs, opts)
		if sErr != nil {
			cancel()
			return nil, nil, sErr
		}
		return ev, cancel, nil
	}

	keepAlive := func(ctx context.Context, msgs []llm.Message) (llm.Usage, error) {
		opts := compOpts
		sessionMu.Lock()
		opts.Model = currentModel
		opts.Tools = currentTools
		opts.Effort = currentEffort
		active := p
		sessionMu.Unlock()
		opts.Tools = session.requestTools(opts.Tools)
		return refreshCache(ctx, ledger.For(active, meter.SourceAgent), opts, session.vault.ScrubMessages(msgs))
	}

	// The launch survey with its git half asked again, and whoever else is in
	// the checkout asked again with it. Everything else it holds is the tree
	// walk, which is the expensive question and the one that does not go
	// stale while somebody is working in the directory.
	workspace := func() string {
		info := project.RereadGit(survey)
		info.Sibling = session.sibling.since()
		return project.PromptBlock(info)
	}

	return &sessionEnv{
		cfg:           cfg,
		prov:          p,
		provName:      resolved.Provider,
		modelName:     resolved.Model,
		sysPrompt:     sysPrompt,
		prompts:       prompts,
		survey:        survey,
		workspace:     workspace,
		projectTokens: projectTokens,
		messages:      messages,
		stream:        stream,
		keepAlive:     keepAlive,
		switchModel: func(name string) {
			sessionMu.Lock()
			currentModel = name
			sessionMu.Unlock()
		},
		model: func() string {
			sessionMu.Lock()
			defer sessionMu.Unlock()
			return currentModel
		},
		providerNow: func() string {
			sessionMu.Lock()
			defer sessionMu.Unlock()
			return currentProvider
		},
		endpointModels: newEndpointModels(modelListerFor(p)),
		resolveWith:    resolveWith,
		effort:         effort,
		switchReasoning: func(e llmeffort.Level) {
			sessionMu.Lock()
			currentEffort = e
			sessionMu.Unlock()
		},
		reasoning: func() llmeffort.Level {
			sessionMu.Lock()
			defer sessionMu.Unlock()
			return currentEffort
		},
		replaceTools: func(edit func([]llm.Tool) []llm.Tool) {
			sessionMu.Lock()
			currentTools = edit(currentTools)
			sessionMu.Unlock()
		},
		replaceKey: func(key string) error {
			sessionMu.Lock()
			name := currentProvider
			sessionMu.Unlock()
			return rebuild(name, key)
		},
		activeProvider: func() llm.Provider {
			sessionMu.Lock()
			defer sessionMu.Unlock()
			return p
		},
		switchProvider: func(name string) error {
			sessionMu.Lock()
			key, cur := currentKey, currentProvider
			sessionMu.Unlock()
			// A key resolved for one provider is not a key for another, so
			// the switch resolves the new provider's own credentials rather
			// than carrying the old one's across.
			if name != cur {
				key = ""
			}
			return rebuild(name, key)
		},
	}, nil
}

func spendBudget(cfg config.Config) meter.Budget {
	budget := meter.Budget{
		WarningCents: int64(cfg.Provider.CostWarningCents),
		CapCents:     int64(cfg.Provider.CostCapCents),
	}
	if budget.WarningCents < 0 {
		budget.WarningCents = 0
	}
	if budget.CapCents < 0 {
		budget.CapCents = 0
	}
	return budget
}

// askToolDefs is the toolset with the question tool on it where there is
// somebody to answer one, and unchanged where there is not. It is a function
// of its own because "where" is the whole decision: a run with no reader
// never sees the tool, is never offered it and is never refused it, which is
// a registration decision rather than a gate decision — a tool the run can
// only be refused is worse than one it never saw
// (docs/capabilities/coding-agent.md#nobody-to-ask).
func askToolDefs(session chatSession) []llm.Tool {
	if !session.ask {
		return session.toolDefs
	}
	return append(append([]llm.Tool{}, session.toolDefs...), ask.ToolDefinition())
}

// toolDefTokens roughly estimates what each registered tool definition costs
// the context window, for the occupancy breakdown and the context surface's
// itemisation of it.
//
// Each definition is measured on its own rather than the whole set at once,
// which loses the punctuation between them — a few tokens across the toolset,
// against a per-tool answer the sum alone cannot give.
func toolDefTokens(defs []llm.Tool) []chat.ToolTokens {
	out := make([]chat.ToolTokens, 0, len(defs))
	for _, def := range defs {
		b, err := json.Marshal(def)
		if err != nil {
			continue
		}
		out = append(out, chat.ToolTokens{Name: def.Name, Tokens: agent.EstimateTokens(string(b))})
	}
	return out
}

// refreshCache sends one keep-alive: the conversation again under a one-token
// cap with no tool to call, so the provider's cache of it is read and kept
// warm. active is the session's provider behind the ledger's gate; opts and
// msgs are the session's, its tools and the scrub already applied.
func refreshCache(ctx context.Context, active llm.Provider, opts llm.CompletionOpts, msgs []llm.Message) (llm.Usage, error) {
	// The plan route drops the one-token cap and the tool choice the
	// refresh is built on, so a refresh there would be a whole turn over
	// the whole history, spent from the person's allowance, for a cache
	// the route is not known to keep.
	// See docs/capabilities/chatgpt-plan.md#what-a-plan-session-cannot-do.
	if active.Name() == "chatgpt" {
		return llm.Usage{}, errors.New("the ChatGPT plan takes no one-token refresh")
	}
	// A thinking budget the one-token cap leaves no room for is dropped
	// from the request, and a request that thinks differently reads none
	// of the conversation's cache: the refresh would write it again at
	// the dear rate. Adaptive thinking is sent as it was.
	if caps := capability.For(opts.Model); opts.Effort.Fit(caps).On() && !caps.Adaptive && caps.Known {
		return llm.Usage{}, errors.New("this model's thinking budget cannot be kept at one token")
	}
	opts.ToolChoice = llm.ToolChoiceNone
	opts.MaxTokens = 1
	events, err := active.StreamCompletion(ctx, msgs, opts)
	if err != nil {
		return llm.Usage{}, err
	}
	var usage llm.Usage
	var failed error
	for ev := range events {
		if ev.Usage != nil {
			usage = *ev.Usage
		}
		if ev.Err != nil {
			failed = ev.Err
		}
	}
	return usage, failed
}
