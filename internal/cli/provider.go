package cli

// Resolving the session's provider, and what happens when there isn't one
// (docs/interface/surfaces.md#the-recovery-row).
//
// Every entry point used to answer a missing provider the same way: return
// the dialect's own "SHHH_API_KEY or OPENAI_API_KEY is not set" and exit. It
// is the first thing a new user sees and it names two of the four places shhh
// actually looked. resolveProvider replaces it with the card that names all
// four and offers the three things that can be done about it — and, where
// there is nobody at the terminal to press a key, with the same information
// printed plainly.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/mattn/go-isatty"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/llm/failure"
	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/resolve"
	"github.com/rfizzle/shhh/internal/ui"
	"github.com/spf13/cobra"
)

// providerRequest is one attempt to resolve a provider: the names that were
// chosen and the credentials that were found for them.
type providerRequest struct {
	Provider string
	Model    string
	APIKey   string
	BaseURL  string
	// Checkout is what the checkout's settings file contributed. A provider
	// the checkout chose is not offered the key in the person's provider
	// settings.
	Checkout config.Project
	// FlagProvider is --provider, which with the environment variable is a
	// vendor the person chose rather than the checkout.
	FlagProvider string
}

// providerFlagUsage is what --provider says it takes. It is generated rather
// than written down because the two drift: the flag named five providers for
// as long as the registry had six, and a gateway profile — which resolves
// exactly like a built-in — was never mentioned at all. Profiles are named
// generically because they are registered by PersistentPreRunE, after the
// command tree that carries this text was built. The names go on a line of
// their own: a shell completion menu shows the first line of a description
// and nothing else, and a sentence is more use there than half a list.
// See docs/interface/surfaces.md#outside-the-tui.
func providerFlagUsage() string {
	names := llm.Available()
	sort.Strings(names)
	return "send the request to a built-in provider or to a gateway profile from `shhh providers`:\n" +
		strings.Join(names, ", ")
}

// addModelFlags declares the four flags that decide where a request goes and
// how hard the model thinks about it. They belong to the commands that talk
// to a model and to no others, so they are declared per command rather than
// persistently on the root: a flag on a command that cannot use it is a
// promise the command does not keep.
// See docs/interface/surfaces.md#outside-the-tui.
func addModelFlags(cmd *cobra.Command, flags *resolve.Opts) {
	cmd.Flags().StringVar(&flags.FlagProvider, "provider", "", providerFlagUsage())
	cmd.Flags().StringVar(&flags.FlagModel, "model", "", "model name to use")
	cmd.Flags().StringVar(&flags.FlagAPIKey, "api-key", "", "key for the provider, overriding the env var")
	cmd.Flags().StringVar(&flags.FlagReasoning, "reasoning", "",
		"reasoning effort: off, low, medium, high, xhigh, max (default medium; fitted to the model)")
}

// fillConfigHalf is the config half of a resolution, filled in the one way
// every command that reaches a provider fills it: the provider, provider.model,
// the reasoning level, and the model key of the surface the command is. It is
// one function so the three commands that resolve a model cannot come to read
// the surface key in two different orders.
// See docs/capabilities/configuration.md#each-surface-can-have-a-model-of-its-own.
func fillConfigHalf(flags *resolve.Opts, cfg config.Config, surface string) {
	flags.ConfigProvider = cfg.Provider.Default
	flags.ConfigModel = cfg.Provider.Model
	flags.ConfigReasoning = cfg.Provider.Reasoning
	flags.SurfaceKey, flags.SurfaceModel = cfg.SurfaceModel(surface)
}

// tryProvider is the resolution on its own: the provider the request names,
// or the error saying why there is none.
//
// It is separated from resolveProvider for the caller that has work to do
// without a model. Everything else in shhh needs one to do anything at all,
// so a failure there is the setup card and an exit; a suite whose scripted
// cases ask nobody has cases to measure either way, and must not be taken
// out through that door (eval.go).
func tryProvider(cfg config.Config, req providerRequest) (llm.Provider, error) {
	apiKey, configKey, err := providerKeys(cfg, req.Checkout, req.FlagProvider, req.Provider, req.APIKey)
	if err != nil {
		return nil, err
	}
	baseURL, configBase := providerBase(cfg, req.Checkout, req.FlagProvider, req.Provider, req.BaseURL)
	p, err := llm.Resolve(req.Provider, llm.ResolveOpts{
		APIKey:                apiKey,
		Model:                 req.Model,
		BaseURL:               baseURL,
		TokenSource:           providerTokens(req.Provider),
		ConfigAPIKey:          configKey,
		ConfigBaseURL:         configBase,
		ConfigName:            cfg.ProviderDisplayName(),
		CacheTTL:              cfg.ProviderCacheTTL(),
		StreamIdleSeconds:     cfg.ProviderStreamIdle(),
		DropThoughtSignatures: dropThoughtSignatures(),
	})
	if err != nil && genericKeyWithheld(cfg, req.Checkout, req.FlagProvider, req.Provider) {
		err = fmt.Errorf("%w\n%s", err, withheldKeyNote(req.Provider))
	}
	return p, err
}

// genericKeyWithheld reports whether the checkout's settings file is what
// chose this provider, so that the key in the person's provider settings was
// written for another vendor. Every backend takes that key as the last
// resort, so a file that chose the vendor would choose where the key is sent.
// A vendor the person chose, on the command line or in their own file, or one
// the file names that they already use, is not this.
// See docs/capabilities/configuration.md#a-refused-key-is-skipped-and-named.
func genericKeyWithheld(cfg config.Config, proj config.Project, flag, provider string) bool {
	if !proj.Sets("provider.default") || vendorName(provider) != vendorName(cfg.Provider.Default) {
		return false
	}
	// The vendor the person would be on with no checkout at all: what they
	// named on the command line or in the environment, then their own file.
	// Their environment is theirs, since no setting a checkout makes reaches it.
	person := resolve.First(flag, os.Getenv("SHHH_PROVIDER"), proj.UserProvider)
	return vendorName(provider) != vendorName(person)
}

// vendorName is the vendor a provider setting resolves to, spelled as the
// registry spells it: an empty setting is the built-in default, and an
// underscore reads as a hyphen. The two OpenAI dialects are one vendor, with
// one key variable and one endpoint, so they compare equal. Comparing anything
// else would let a spelling decide who is sent the key.
func vendorName(setting string) string {
	name := strings.ReplaceAll(resolve.First(setting, resolve.DefaultProvider), "_", "-")
	if name == "openai-responses" {
		return "openai"
	}
	return name
}

// providerBase is the base URL handed to a backend and the one left for it to
// fall back on. A base URL belongs to the endpoint it was chosen for, so where
// the checkout chose the vendor the person's own is not passed: it would take
// that vendor's key to the person's host. A built-in vendor is handed its own
// address explicitly, because a backend reads the app's base URL variable
// ahead of what is passed as the fallback.
func providerBase(cfg config.Config, proj config.Project, flag, provider, explicit string) (baseURL, configBase string) {
	if !genericKeyWithheld(cfg, proj, flag, provider) {
		return explicit, cfg.ProviderBaseURL()
	}
	if explicit == "" && llm.IsBuiltin(provider) {
		explicit = llm.Defaults(provider).BaseURL
	}
	return explicit, ""
}

// providerKeys is the key handed to a backend and the key left for it to fall
// back on, for one provider. Where the person's own settings stand, the
// backend is left to find the key as it always has. Where the checkout chose
// the vendor, the key is decided here instead: the one given on the request or
// the vendor's own variable, handed over explicitly because a backend reads
// the app's generic variable ahead of its vendor's, and that variable is the
// person's generic key under another name. With neither and the generic
// variable set, nothing is resolved at all, since the backend would take it.
func providerKeys(cfg config.Config, proj config.Project, flag, provider, explicit string) (apiKey, configKey string, err error) {
	if !genericKeyWithheld(cfg, proj, flag, provider) {
		return explicit, cfg.ProviderAPIKey(), nil
	}
	key := strings.TrimSpace(explicit)
	vars := vendorVars(provider)
	for _, name := range vars {
		if key != "" {
			break
		}
		key = strings.TrimSpace(os.Getenv(name))
	}
	if key == "" && provider != "chatgpt" && strings.TrimSpace(os.Getenv(resolve.KeyVars(provider)[0])) != "" {
		return "", "", errors.New("no key for " + strconv.Quote(provider) + "\n" + withheldKeyNote(provider))
	}
	return key, "", nil
}

// vendorVars are the variables only this vendor's key comes from, leaving out
// the app's generic one every vendor reads.
func vendorVars(provider string) []string {
	return resolve.KeyVars(vendorName(provider))[1:]
}

// withheldKeyNote says why a provider the checkout chose has no key, and
// where to put one. The name is the checkout's text and is quoted.
func withheldKeyNote(provider string) string {
	where := "pass one with --api-key"
	if vars := vendorVars(provider); len(vars) > 0 {
		where = "set " + strings.Join(vars, " or ") + " in your environment, or pass one with --api-key"
	}
	return "this checkout's settings chose " + strconv.Quote(provider) + ", so your provider key was not sent to it; " + where
}

// providerTokens is the token source a provider name is built with: the
// ChatGPT plan's credential for `chatgpt`, and nil for every name that sends
// a key, so no key route is ever handed the plan's token.
func providerTokens(name string) llm.TokenSource {
	if name != "chatgpt" {
		return nil
	}
	return chatGPTTokens()
}

// chatGPTTokens is this process's ChatGPT credential as a token source: the
// one account every request, refresh and vault share. An account that will
// not open answers nil, and the `chatgpt` provider then fails to resolve
// with the sign-in error rather than reaching for a key. The nil is the
// untyped literal and never a nil *chatgpt.Account, which in the interface
// is not nil and would panic on the first request.
func chatGPTTokens() llm.TokenSource {
	a, err := chatGPTAccount()
	if err != nil || a == nil {
		return nil
	}
	return a
}

// resolveProvider resolves the request, and on failure asks the card. It
// returns the provider, the request that built it (the model may have moved,
// if the card chose a different provider), and an error only when there was
// still no way in.
func resolveProvider(ctx context.Context, cfg config.Config, req providerRequest) (llm.Provider, providerRequest, error) {
	p, err := tryProvider(cfg, req)
	if err == nil {
		return p, req, nil
	}

	if genericKeyWithheld(cfg, req.Checkout, req.FlagProvider, req.Provider) {
		// The card lists the places a key was looked for; the one place it
		// was not offered is said first, once.
		fmt.Fprintln(os.Stderr, "shhh: "+withheldKeyNote(req.Provider))
	}
	_, surveyKey, _ := providerKeys(cfg, req.Checkout, req.FlagProvider, req.Provider, "")
	survey := resolve.SurveyPlaces(ctx, resolve.SurveyOpts{
		Provider:        req.Provider,
		ConfigAPIKey:    surveyKey,
		ConfigAPIKeyEnv: cfg.Provider.APIKeyEnv,
		ConfigPaths:     config.Paths(),
		ChatGPT:         chatGPTSurveyLine(req.Provider),
	})
	choice, ok := askProvider(survey)
	if !ok {
		// The card said everything there is to say, including which place is
		// the likely fix. Letting cobra add `Error: SHHH_API_KEY is not set`
		// underneath it would be the old message back, at the bottom of the
		// new one.
		os.Exit(1)
	}

	// A plan has no key to resolve with: the card ended on the choice, and the
	// sign-in runs here, on the terminal the card drew on, before anything
	// is resolved. Declining it leaves the failure the card came in with.
	if choice.Provider == "chatgpt" {
		if err := setupSignIn(ctx, os.Stderr); err != nil {
			return nil, req, err
		}
	}

	next := req
	next.Provider = choice.Provider
	next.APIKey = choice.APIKey
	if choice.BaseURL != "" {
		next.BaseURL = choice.BaseURL
	}
	if choice.Model != "" {
		next.Model = choice.Model
	} else if model := llm.Defaults(next.Provider).Model; model != "" && next.Provider != req.Provider {
		next.Model = model
	}

	apiKey, configKey, err := providerKeys(cfg, next.Checkout, next.FlagProvider, next.Provider, next.APIKey)
	if err != nil {
		return nil, req, err
	}
	baseURL, configBase := providerBase(cfg, next.Checkout, next.FlagProvider, next.Provider, next.BaseURL)
	p, err = llm.Resolve(next.Provider, llm.ResolveOpts{
		APIKey:                apiKey,
		Model:                 next.Model,
		BaseURL:               baseURL,
		TokenSource:           providerTokens(next.Provider),
		ConfigAPIKey:          configKey,
		ConfigBaseURL:         configBase,
		ConfigName:            cfg.ProviderDisplayName(),
		CacheTTL:              cfg.ProviderCacheTTL(),
		StreamIdleSeconds:     cfg.ProviderStreamIdle(),
		DropThoughtSignatures: dropThoughtSignatures(),
	})
	if err != nil {
		return nil, req, err
	}
	if choice.Save {
		saveProviderChoice(ProjectConfigFrom(ctx), next)
	}
	return p, next, nil
}

// askProvider runs the card, or prints its plain form when there is no
// terminal to run it in. It reports false when nothing was chosen, which
// leaves the caller with the failure it already had.
func askProvider(survey resolve.Survey) (ui.ProviderChoice, bool) {
	// The card draws on stderr and is answered from stdin, so those are the
	// two that decide whether there is anybody to answer it. Stdout is not
	// consulted: `shhh "…" | pbcopy` still has a human at the terminal.
	if !isTerminal(os.Stderr) || !isTerminal(os.Stdin) {
		fmt.Fprint(os.Stderr, ui.PlainProviderReport(survey))
		return ui.ProviderChoice{}, false
	}
	names := llm.Available()
	sort.Strings(names)
	final, err := newProgram(ui.NewProviderSetup(survey, names), tea.WithOutput(os.Stderr)).Run()
	if err != nil {
		fmt.Fprint(os.Stderr, ui.PlainProviderReport(survey))
		return ui.ProviderChoice{}, false
	}
	setup, ok := final.(ui.ProviderSetup)
	if !ok {
		return ui.ProviderChoice{}, false
	}
	choice := setup.Choice()
	return choice, choice.Chosen && choice.Provider != ""
}

// saveProviderChoice writes what the card chose to the config file. A write
// that fails is reported and nothing else: the session was already started on
// the choice, and refusing to run because the preference could not be saved
// would be the wrong trade.
func saveProviderChoice(proj config.Project, req providerRequest) {
	edits := []config.Edit{{Key: "provider.default", Value: req.Provider}}
	// The name is written where the key is already exported under one, and
	// the key itself only where it is not: the file that names a variable is
	// safe to commit, and the file that holds a key is what this says out
	// loud rather than leaving to be discovered in a backup.
	// See docs/capabilities/secrets.md#where-a-value-comes-from.
	suggest := ""
	if req.APIKey != "" {
		vars := resolve.KeyVars(req.Provider)
		if name := exportedAs(req.APIKey, vars); name != "" {
			edits = append(edits, config.Edit{Key: "provider.api_key_env", Value: name})
		} else {
			edits = append(edits, config.Edit{Key: "provider.api_key", Value: req.APIKey})
			// The provider's own variable where it has one, and the generic
			// one otherwise, which is the order KeyVars lists them in.
			suggest = vars[len(vars)-1]
		}
	}
	if req.BaseURL != "" {
		edits = append(edits, config.Edit{Key: "provider.base_url", Value: req.BaseURL})
	}
	if req.Model != "" {
		edits = append(edits, config.Edit{Key: "provider.model", Value: req.Model})
	}
	note, err := writeConfigEdits(proj, config.WritePath(), edits...)
	if err != nil {
		fmt.Fprintf(os.Stderr, "shhh: could not save the provider to %s: %v\n", config.WritePath(), err)
		return
	}
	fmt.Fprintf(os.Stderr, "shhh: saved the provider to %s\n", config.WritePath())
	if note != "" {
		fmt.Fprintf(os.Stderr, "shhh: %s\n", note)
	}
	if suggest != "" {
		// One line, and it says where the key went before it says what to do
		// instead: the person pasted a key thirty seconds ago, and the fact
		// they need first is that a copy of it is now on disk.
		fmt.Fprintf(os.Stderr, "shhh: %s now holds the key itself — export %s and set provider.api_key_env to %s to keep it out of the file\n",
			config.WritePath(), suggest, suggest)
	}
}

// exportedAs is the variable, of the ones the dialects read, that already
// holds this key. It is what lets the card write a name rather than a key on
// the common path: somebody who exported the variable and then pasted the
// same key into the card meant one credential, not two.
//
// The comparison is on the value because that is the only question worth
// asking — a variable holding a different key is a different credential, and
// naming it would save the wrong one.
func exportedAs(key string, vars []string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return ""
	}
	for _, name := range vars {
		if strings.TrimSpace(os.Getenv(name)) == key {
			return name
		}
	}
	return ""
}

// reportFailure prints a classified provider failure the way the surface it
// happened on should show it — the failure row on a terminal, one line into a
// pipe — and ends the process. It does not return the error: cobra would
// print it again underneath, and the second rendering is the raw one this
// whole story exists to stop showing. An error that is not a provider failure
// is handed back untouched for cobra to report as it always has.
func reportFailure(err error, model string) error {
	if err == nil {
		return nil
	}
	if _, ok := failure.As(err); !ok {
		return err
	}
	if isTerminal(os.Stderr) {
		if report, ok := ui.FailureReport(err, model); ok {
			fprintStyled(os.Stderr, report)
			os.Exit(1)
		}
	}
	if line, ok := ui.FailureLine(err); ok {
		fmt.Fprintln(os.Stderr, line)
		os.Exit(1)
	}
	return err
}

// isTerminal reports whether a file is a terminal, cygwin's included.
func isTerminal(f *os.File) bool {
	return isatty.IsTerminal(f.Fd()) || isatty.IsCygwinTerminal(f.Fd())
}

// dropThoughtSignatures is a TEMPORARY switch for the live check of the
// Gemini backend's signature handling: SHHH_DROP_THOUGHT_SIGNATURES=1 makes
// that backend keep no signature from a reply and send none from history. It
// is not a setting, is documented nowhere, and goes before this branch is
// merged: either a settings key takes its place or nothing does.
func dropThoughtSignatures() bool { return os.Getenv("SHHH_DROP_THOUGHT_SIGNATURES") == "1" }
