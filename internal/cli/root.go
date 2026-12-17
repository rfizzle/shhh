package cli

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"io"
	"os"
	"runtime"
	"strings"
	"time"

	"charm.land/fang/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/mattn/go-isatty"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/llm/pricing"
	"github.com/rfizzle/shhh/internal/cli/report"
	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/logs"
	"github.com/rfizzle/shhh/internal/observe"
	"github.com/rfizzle/shhh/internal/profile"
	"github.com/rfizzle/shhh/internal/storage/datadir"
	"github.com/rfizzle/shhh/internal/todo"
	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/rfizzle/shhh/internal/update"
	"github.com/spf13/cobra"
)

var version = "dev"

// sandboxImage is the digest-pinned image the release built beside this
// binary, linked in the way version is. It is empty in a build that did not
// come from a release, which leaves container sandboxes unavailable until
// sandbox.container_image names one.
var sandboxImage = ""

// Execute runs the command tree under fang, which is what dresses every
// surface the binary has that is not a Bubble Tea program: `--help`,
// the error a failed command prints on its way out, and the `man` page it can
// now generate. It replaces cobra's own bare `Error: …` plus usage dump; the
// TUIs draw themselves and are untouched.
//
// Signal handling is deliberately not fang's (fang.WithNotifySignal): the
// interactive surfaces read ctrl+c as a keystroke in raw mode, and turning
// SIGINT into a context cancellation for the whole tree would leave the
// second ctrl+c with nothing to do on any path that does not honour the
// context promptly. runner.Run already forwards signals to the command it
// spawned, which is the one place the process is not the thing being asked
// to stop.
func Execute(ctx context.Context) error {
	// The collector is told the process is going. Nothing is queued — a
	// session's span is sent on the goroutine that ended it — so this closes
	// the connection rather than flushing anything, and it is done because
	// an exporter that is never shut down leaves the far end holding a
	// stream it can only time out (observe.go).
	//
	// It is a defer on the return and not a rule about every exit: a handful
	// of commands leave through os.Exit to carry a child process's status
	// out, and they pass this by. What that costs is the polite close and
	// nothing else — every span those runs produced had already arrived or
	// failed — so the alternative, a shutdown call at each of those exits,
	// would be a thing to keep in step for no record anybody loses.
	defer closeObserveExport()
	return execute(ctx, NewRootCmd())
}

// ExitCode is the status the process leaves behind for whatever ran it. A run
// with nobody in front of it states what happened in it, from a closed set
// (docs/capabilities/headless.md#the-exit-code-is-the-contract); everything
// else exits 1, because a command that could not run is one fact however it
// failed and a script that branched on the difference would be branching on
// an accident.
//
// It is a function here rather than a switch in main because the codes are
// the command tree's to define: main knows only that a failure has a number.
func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	var coded exitError
	if errors.As(err, &coded) {
		return coded.code
	}
	return 1
}

// execute is the dressing applied to a tree, split from building the real one
// so a test can render a page exactly as the binary prints it rather than
// against cobra's undressed template.
func execute(ctx context.Context, cmd *cobra.Command) error {
	return fang.Execute(ctx, cmd, fang.WithVersion(version), fang.WithColorSchemeFunc(helpColorsOnTerminal), fang.WithErrorHandler(errorLine))
}

// errorLine is how a failed command's error is printed. On a terminal it is
// fang's boxed header; anywhere else it is the one `shhh: …` line the rest of
// the binary prints, because a script reading stderr is reading a line and
// not a card. A stream that is not a file (a test's buffer) gets the card.
func errorLine(w io.Writer, styles fang.Styles, err error) {
	// fang hands the handler its own colour-downsampling writer over the
	// stream, so the file is under that.
	if cw, ok := w.(*colorprofile.Writer); ok {
		w = cw.Forward
	}
	if f, ok := w.(*os.File); ok && !isTerminal(f) {
		fmt.Fprintln(f, "shhh: "+err.Error())
		return
	}
	fang.DefaultErrorHandler(w, styles, err)
}

// helpColorsOnTerminal is helpColors for the stream fang writes to. fang hands
// the light rung to anything that is not a terminal, because nothing was
// asked; the rest of the product treats an unanswered ground as dark
// (components.SetGround), so a page that no terminal answered for does too.
func helpColorsOnTerminal(ld lipgloss.LightDarkFunc) fang.ColorScheme {
	if !isTerminal(os.Stdout) {
		ld = lipgloss.LightDark(true)
	}
	return helpColors(ld)
}

// helpColors is the dressing in the product's own palette rather than fang's.
// `--help` and a failed command's exit are the first things somebody reads of
// shhh, and a page in somebody else's colours is a page that does not read as
// the product that printed it (docs/interface/surfaces.md#outside-the-tui).
// The roles follow the listings': headings in info, what you type in info,
// prose in body, everything that is chrome in dim, and a failure in del. No
// code block is filled: the palette has no fill for one, and a slab of a
// colour it never issued is the one thing on the page it would disown. Each
// role takes the light or dark rung of the palette the way the TUI's table
// does, so the page is drawn for the terminal's own ground.
func helpColors(ld lipgloss.LightDarkFunc) fang.ColorScheme {
	l, d := helpScheme(components.PaletteForGround(false)), helpScheme(components.PaletteForGround(true))
	return fang.ColorScheme{
		Base:           ld(l.Base, d.Base),
		Title:          ld(l.Title, d.Title),
		Description:    ld(l.Description, d.Description),
		Codeblock:      lipgloss.NoColor{},
		Program:        ld(l.Program, d.Program),
		DimmedArgument: ld(l.DimmedArgument, d.DimmedArgument),
		Comment:        ld(l.Comment, d.Comment),
		Flag:           ld(l.Flag, d.Flag),
		FlagDefault:    ld(l.FlagDefault, d.FlagDefault),
		Command:        ld(l.Command, d.Command),
		QuotedString:   ld(l.QuotedString, d.QuotedString),
		Argument:       ld(l.Argument, d.Argument),
		Help:           ld(l.Help, d.Help),
		Dash:           ld(l.Dash, d.Dash),
		ErrorHeader:    [2]color.Color{ld(l.ErrorHeader[0], d.ErrorHeader[0]), lipgloss.NoColor{}},
		ErrorDetails:   ld(l.ErrorDetails, d.ErrorDetails),
	}
}

// helpScheme is one rung: each role's token out of one table.
func helpScheme(p components.ColorTokens) fang.ColorScheme {
	return fang.ColorScheme{
		Base:           p.Body.Color(),
		Title:          p.Info.Color(),
		Description:    p.Body.Color(),
		Program:        p.Bright.Color(),
		DimmedArgument: p.Dim.Color(),
		Comment:        p.Dim.Color(),
		Flag:           p.Info.Color(),
		FlagDefault:    p.Dim.Color(),
		Command:        p.Info.Color(),
		QuotedString:   p.Accent.Color(),
		Argument:       p.Body.Color(),
		Help:           p.Dim.Color(),
		Dash:           p.Dim.Color(),
		ErrorHeader:    [2]color.Color{p.Del.Color(), lipgloss.NoColor{}},
		ErrorDetails:   p.Body.Color(),
	}
}

func NewRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "shhh",
		Short: "Natural language to shell commands",
		// The product's own first sentence, because help is where most
		// readers meet it, and the sizes it names are what the command groups
		// below sort the tree into.
		// See docs/product.md#the-four-sizes.
		Long:    "shhh turns what you meant into something your machine can run, and it does that at four different sizes.",
		Version: version,
		// The root generates nothing itself: a prompt goes to `shhh cmd`,
		// which is the size it belongs to. What is left here is a word that
		// is not a command, so the refusal names the one that would have run
		// it rather than printing the whole tree at someone who was one word
		// away.
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return nil
			}
			return fmt.Errorf("unknown command %q for %q\nto generate a command from that prompt: shhh cmd %q",
				args[0], cmd.CommandPath(), strings.Join(args, " "))
		},
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			// First, so that nothing after it can fail before there is
			// somewhere to write that down, and so that a library reaching
			// for the standard logger finds the file rather than the screen
			// a session is about to borrow. It opens nothing: a command that
			// logs nothing leaves no file behind.
			openLog()
			llm.SetApp(shhhApp)
			handSessionSteerWording()
			pricing.SetCacheDir(datadir.CacheDir)
			configStarted := time.Now()

			cfg, err := settleConfig(cmd)
			if err != nil {
				return err
			}

			// Gateway profiles register as providers before anything
			// resolves one, so `--provider <name>` and provider.default work
			// the same as a built-in. A malformed profile is reported and
			// skipped rather than taking the session down; `shhh providers`
			// shows the details.
			profiles, profileErrs := profile.Load(profile.Dirs(config.Paths()))
			profile.Register(profiles)
			// The command that reports these failures itself is told about
			// them once, in its own report, rather than here and then again
			// as a row — the same file named twice on one screen reads as two
			// faults. Registration still runs for it: what loaded is what a
			// session would resolve either way.
			if cmd.Annotations[ownsProfileErrors] == "" {
				for _, perr := range profileErrs {
					fmt.Fprintf(os.Stderr, "shhh: provider profile: %v\n", perr)
				}
			}

			// The colour table every surface draws with, settled once here
			// rather than by each of them: the palette is a package-wide
			// swap because the components contract is View(width) string,
			// which leaves nowhere to thread a theme through, and the chat
			// TUI, the take-over screens, the saved-chat browser and the
			// one-shot generate surface all read the same one. A name no
			// table answers to is refused on the same terms a key no setting
			// reads is, and for the same reason.
			sayThemeRefusal()
			if err := components.SetTheme(cfg.Appearance.Theme); err != nil && cmd.Annotations[ownsConfigError] == "" {
				return err
			}
			applyThemeOverrides()

			// Whether anything on a screen may move, settled here for the
			// reason the colour table is: every surface, the one-shot, the
			// chat, the doctor and the take-over screens, asks the one
			// answer (components.MotionAllowed).
			components.SetStill(cfg.Appearance.Still)

			// How much of what a session writes down is kept, refused on the
			// same terms and for the same reason: a level nobody honoured
			// would be a person tailing a file for lines that were dropped
			// on their way to it, with nothing on any surface to say so.
			// It is set after the file is open rather than before, so the
			// failures of getting this far were written at the level the
			// product declares and not at one a file could hide them under.
			if err := logs.SetLevel(cfg.Logs.Level); err != nil && cmd.Annotations[ownsConfigError] == "" {
				return err
			}

			update.BackgroundCheck(version)

			// Both windows ride the first store a command opens (store.go)
			// rather than a connection of their own from here.
			setHistoryRetention(cfg.EffectiveRetentionDays())
			setChatsRetention(cfg.EffectiveChatsRetentionDays())
			setObserveRetention(cfg.EffectiveObserveRetentionDays())
			// And the collector, for the same reason and in the same place:
			// a recorder is opened by four surfaces that resolve their own
			// model and provider, and this is where the config is read
			// (observe.go).
			setObserveExport(cfg.Otel.Endpoint)

			// The command's startup rows start here, with the phase that
			// read what the person wrote down: the keymap before the
			// command tree, and everything above. They wait on the context
			// until a session's record is open to take them (startup.go).
			startup := &observe.Startup{}
			notePhase(startup, observe.PhaseConfig, time.Duration(keymapTook.Load())+time.Since(configStarted))
			cmd.SetContext(withStartup(cmd.Context(), startup))

			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			// A pipe reaching the root is a script written against the
			// bare-prompt form, and printing help into it would put the page
			// where a command was expected — `echo … | shhh | sh` would run
			// the help. It is a failure, and it says where the prompt goes.
			if !isatty.IsTerminal(os.Stdin.Fd()) && !isatty.IsCygwinTerminal(os.Stdin.Fd()) {
				return fmt.Errorf("a prompt on stdin is read by `shhh cmd`: echo \"…\" | shhh cmd")
			}
			return cmd.Help()
		},
	}

	// Three groups, because a reader arrives knowing which of the three they
	// want: to work, to look something up, or to set the machine up. The
	// dressing draws a group's title in the same style as USAGE and FLAGS, so
	// the grouping reads as part of the same page rather than as a list with
	// captions in it.
	// See docs/interface/surfaces.md#outside-the-tui.
	cmd.AddGroup(
		&cobra.Group{ID: groupSessions, Title: "Sessions"},
		&cobra.Group{ID: groupRecords, Title: "Records"},
		&cobra.Group{ID: groupSetup, Title: "Setup"},
	)
	addGrouped(cmd, groupSessions, newChatCmd(), newCmdCmd(), newCodeCmd(), newServeCmd(), newSessionsCmd(), newSendCmd())
	addGrouped(cmd, groupRecords, newChatsCmd(), newHistoryCmd(), newLogsCmd(),
		newReportsCmd(), newSnippetsCmd(), newMemoryCmd(), newMetricsCmd(),
		newObserveCmd(), newRateCmd(), newTodoCmd())
	addGrouped(cmd, groupSetup, newInitCmd(), newConfigCmd(), newDoctorCmd(), newTrustCmd(),
		newProvidersCmd(), newKeysCmd(), newSkillsCmd(), newAgentsCmd(), newMCPCmd(), newEvalCmd(), newUpdateCmd(),
		newCompletionCmd(cmd))

	// `help` is how cobra spells `--help`, and listing it beside the commands
	// that do something puts the way out among the destinations. Building it
	// here rather than leaving it to execution is what lets it be hidden:
	// cobra makes its own only when the tree has none.
	cmd.InitDefaultHelpCmd()
	for _, sub := range cmd.Commands() {
		if sub.Name() == "help" {
			sub.Hidden = true
		}
	}

	cmd.SetVersionTemplate(versionTemplate())

	return cmd
}

// settleConfig is the part of the start that depends on the checkout's trust
// answer: the layered settings, the backlog's profile and root, and the
// context carrying them. It runs once before every command and again after
// the review at a session's door is accepted, so the session assembles under
// the answer given there; each run replaces what the last one held.
func settleConfig(cmd *cobra.Command) (config.Config, error) {
	// A file that will not load stops every command here, the way
	// an unreadable prompt file stops a session: a setting the
	// person wrote and believes is in force is not something the
	// record can recover afterwards. The doctor is the one exception,
	// because it is where the refusal is read.
	//
	// Both files are read here, in the one place every command comes
	// through: the checkout's settings layer over the user's key by
	// key, and a session that resolved them somewhere of its own
	// would answer differently from the screen that says where a
	// value came from (config.go).
	cfg, proj, err := loadLayeredConfig(workingDir())
	if err != nil && cmd.Annotations[ownsConfigError] == "" && !movesRenamedKeys(cmd, err) {
		return cfg, err
	}
	sayRespelled(cmd, os.Stderr, stderrIsTerminal())

	// The backlog's profile is resolved here for the same reason and
	// on the same terms: a name that answers to no directory is a
	// project whose items would be read under words nobody chose,
	// and every surface after this asks for the profile rather than
	// resolving one of its own (todoprofile.go).
	if perr := backlogProfileFor(cfg).err; perr != nil && cmd.Annotations[ownsConfigError] == "" {
		return cfg, perr
	}

	// And where the backlog goes when the working directory is part
	// of no project, for the same reason: a conversation opened in a
	// home directory has a reading list rather than nothing, and
	// every surface that opens a backlog asks todo.Root for it
	// (todoroot.go).
	todo.Hold(backlogElsewhere(cfg))
	cmd.SetContext(withProjectConfig(withConfig(cmd.Context(), cfg), proj))
	return cfg, nil
}

// The three kinds of command shhh has: the sessions that are the product, the
// records a session leaves behind, and the setup that makes one work.
const (
	groupSessions = "sessions"
	groupRecords  = "records"
	groupSetup    = "setup"
)

// addGrouped files each command under a group as it is added, so the whole
// grouping is one list to read rather than a field set once in every
// constructor.
func addGrouped(parent *cobra.Command, group string, cmds ...*cobra.Command) {
	for _, c := range cmds {
		c.GroupID = group
		parent.AddCommand(c)
	}
}

// versionTemplate is built while the command tree is, which is before
// Execute and therefore on the startup path of *every* invocation — `shhh
// "…"` included, not just `--version`. It reads the update cache and never
// the network: the blocking fetch that used to live here cost a round trip
// to api.github.com before the first frame, and cost the full five-second
// timeout on every run once that host was unreachable, because a failed
// fetch wrote no cache to stop the next one. update.BackgroundCheck, which
// PersistentPreRunE already starts, is what keeps the cache warm.
func versionTemplate() string {
	// The build is the title line rather than a row: it is what the command
	// was asked for, not a finding about it, and only the release check below
	// it has a state worth a glyph.
	r := report.Report{Title: "shhh {{.Version}} · " + runtime.GOOS + "/" + runtime.GOARCH}
	switch cached := update.CheckCached(version); {
	case version == "dev" || version == "":
		// The doctor's own wording for the same finding, because it is the
		// same finding: there is nothing to compare a dev build against.
		r.Sections = []report.Section{{Rows: []report.Row{{State: report.Skip,
			Subject: "update check", Detail: "a dev build has no released version"}}}}
	case cached != nil:
		r.Sections = []report.Section{{Rows: []report.Row{{State: report.Run,
			Subject: cached.Latest + " available", Detail: update.ReleasesPage}}}}
	}
	return r.String() + "\n"
}

// ledgerTokens adapts a ledger total to the nullable column the request
// record uses: nothing spent is an absent measurement, not a measured zero.
func ledgerTokens(n int64) *int64 {
	if n == 0 {
		return nil
	}
	return &n
}
