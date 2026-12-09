package cli

// `shhh eval`: what a suite of real tasks does on this setup.
//
// It is the same report shape as every other listing — a row per case, its
// verdict in the outcome field, and the numbers that turn a pass into a
// comparison beneath it. The suite is a directory of cases, defaulting to
// `evals/` beside the checkout, so a project can keep the tasks that matter
// to it next to the code they are about.
// See docs/capabilities/evals.md.

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/cli/report"
	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/eval"
	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/resolve"
	"github.com/rfizzle/shhh/internal/tools"
	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/spf13/cobra"
)

// DefaultSuiteDir is where a project's cases live, relative to the working
// directory.
const DefaultSuiteDir = "evals"

// defaultEvalTimeout bounds one attempt. A case that has not finished in this
// long is not going to: the round cap is off in a headless run, so the way a
// bad attempt ends is by being stopped.
const defaultEvalTimeout = 15 * time.Minute

// evalFlags is what `shhh eval`'s flags hold, so the run can be a function of
// them and not a closure over a dozen variables.
type evalFlags struct {
	flags               resolve.Opts
	repeat              int
	timeout             time.Duration
	only                []string
	baselinePath        string
	comparePath         string
	refresh             bool
	failOnRegression    bool
	classifierBackend   string
	classifierThreshold int
}

func newEvalCmd() *cobra.Command {
	var f evalFlags

	cmd := &cobra.Command{
		Use:   "eval [suite]",
		Short: "Run a suite of coding tasks and report what the session did",
		Long: "Run each case in a suite: copy its workspace, hand the session the task, then run the case's own check " +
			"over what it left behind. The check decides — nothing here grades the transcript — and the rounds, tokens " +
			"and cost beside each verdict are what make two runs comparable.\n\n" +
			"A case with no workspace is a labelled table instead, put to one of the calls a session makes beside the " +
			"coding loop — a permission decision, a status reading — and scored by comparing the answer with the label. " +
			"Those are made on the model named here, so name the one your sessions actually make them on.\n\n" +
			"A research case brings a site instead of a workspace, served over loopback for the length of the run, and " +
			"reports three rates over the write-up: the pages it cited that it actually read, the sentences it quoted " +
			"that are on the page it named, and the facts the case requires.\n\n" +
			"A scripted case has no model in it at all: it puts one of the harness's own mechanisms — the steer, the " +
			"window recovery, the spawn and patch loop, the quality gate — to a labelled table with the model's part " +
			"written down, so what it measures is the wiring around the model and it costs nothing to run.\n\n" +
			"Every run is read against the suite's own `baseline.json` unless `--compare` names another file, and " +
			"`--refresh-baseline` is how that file is replaced — deliberately, so a change to what the suite is " +
			"expected to produce is reviewed like any other change to it.\n\n" +
			"Every case that names a model costs real requests. A suite is a way to find out whether a model, a prompt " +
			"or a setting change actually did the work, and it is not part of `make ci` for that reason.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error { return runEvalCmd(cmd, args, &f) },
	}

	addModelFlags(cmd, &f.flags)
	cmd.Flags().IntVar(&f.repeat, "repeat", 1, "attempts per case; more than one is what tells a flaky case from a failing one")
	cmd.Flags().DurationVar(&f.timeout, "timeout", defaultEvalTimeout, "ceiling on one attempt (0 removes it)")
	cmd.Flags().StringArrayVar(&f.only, "case", nil, "run only this case, by name (repeatable)")
	cmd.Flags().StringVar(&f.baselinePath, "baseline", "", "write this run's verdicts and medians to this file")
	cmd.Flags().StringVar(&f.comparePath, "compare", "", "read this baseline instead of the suite's own and print the delta beneath the report")
	cmd.Flags().BoolVar(&f.failOnRegression, "fail-on-regression", false, "exit non-zero when a case that passed in the baseline failed every attempt; needs --repeat of at least 3 and a baseline")
	cmd.Flags().BoolVar(&f.refresh, "refresh-baseline", false, "write this run over the suite's committed baseline, so what changed in it is reviewed like code")
	cmd.Flags().IntVar(&f.classifierThreshold, "classifier-threshold", 0, "the percentage the decisions backend's probability must reach for a row to be allowed, as `n` the way behavior.classifier_threshold is written; unset takes the built-in bar")
	cmd.Flags().StringVar(&f.classifierBackend, "classifier-backend", "", "ask the classifier cases on `completion` (the default) or `decisions`, the Decisions API on a model that offers it")
	return cmd
}

// runEvalCmd measures the suite, prints the report, and settles the run
// against its baseline.
func runEvalCmd(cmd *cobra.Command, args []string, f *evalFlags) error {
	dir := DefaultSuiteDir
	if len(args) == 1 {
		dir = args[0]
	}
	// The completion backend is recorded as nothing, which is what
	// every baseline written before there were two backends holds,
	// so a run on it still reads as the same setup as those.
	backend, err := permission.ParseClassifierBackend(f.classifierBackend)
	if err != nil {
		return fmt.Errorf("--classifier-backend: %w", err)
	}
	if backend == permission.BackendCompletion {
		backend = ""
	}
	if cmd.Flags().Changed("classifier-threshold") {
		if err := checkConfigValue("behavior.classifier_threshold", strconv.Itoa(f.classifierThreshold)); err != nil {
			return fmt.Errorf("--classifier-threshold: %w", err)
		}
	}
	cases, err := eval.Load(dir)
	if err != nil {
		return err
	}
	if cases, err = selectCases(cases, f.only); err != nil {
		return err
	}
	if err := f.checkGates(dir); err != nil {
		return err
	}

	cfg := ConfigFrom(cmd.Context())
	// The suite's sessions are `shhh code` runs, so it measures the
	// model that command would run on rather than a second answer
	// to the same question.
	fillConfigHalf(&f.flags, cfg, config.SurfaceCode)
	resolved := resolve.Resolve(f.flags)

	// A run of scripted cases alone measured no model, and the name a
	// flag or the config would have resolved to is not a reading of
	// anything. Recorded, it would put a model in the baseline that
	// nothing asked, and the next comparison would report a change of
	// model that never happened.
	if !measuresAModel(cases) {
		resolved.Model = ""
	}

	// A table or research case has no session process to run, so the
	// harness makes the requests itself and needs a provider here. A
	// suite of workspace cases does not, and must not be stopped at
	// the door by a credential it was never going to use.
	//
	// A provider that will not resolve skips the cases that need one
	// rather than ending the run. It is the same fact as a toolchain
	// a case requires being absent — this machine cannot run that
	// case — and the run still has the scripted cases to measure,
	// which are exactly the ones a machine with no account has. The
	// report says so on every row it skipped and once at the top,
	// because a mistyped key must not read as a suite that passed.
	var prov llm.Provider
	var unprovided string
	if needsProvider(cases) {
		req := providerRequest{Provider: resolved.Provider, Model: resolved.Model, APIKey: f.flags.FlagAPIKey, Checkout: ProjectConfigFrom(cmd.Context()), FlagProvider: f.flags.FlagProvider}
		p, err := tryProvider(cfg, req)
		switch {
		case err == nil:
			prov = p
		case anyScripted(cases):
			unprovided = firstLineOf(err.Error())
			cases = skipUnprovided(cases, unprovided)
			// And the run is recorded as having measured no model,
			// because it did not. The name a flag or the config
			// would have resolved to is what the skipped cases
			// would have asked, and a baseline carrying it would
			// claim a reading on a model nothing here spoke to.
			resolved.Model = ""
		default:
			// Nothing here can run without a model, so this is the
			// ordinary failure every other command has: the setup
			// card, and the places it looked.
			p, req, err = resolveProvider(cmd.Context(), cfg, req)
			if err != nil {
				return err
			}
			resolved.Provider, resolved.Model = req.Provider, req.Model
			prov = p
		}
	}

	prices := loadPricing()
	opts := eval.Options{
		Repeat:   f.repeat,
		Timeout:  f.timeout,
		Args:     sessionArgs(resolved),
		Model:    resolved.Model,
		Provider: prov,
		// A read-only case's inspection commands run the way a
		// reading child's do: contained in the case's workspace,
		// and refused where containment is required and absent.
		Commands: func(ctx context.Context, dir, command string) tools.ExecResult {
			run := childCommandRunnerUnbounded(cfg, dir, nil, false)
			if run == nil {
				return tools.ExecResult{Output: childRefusal(cfg, childContainment()), ExitCode: -1, Outcome: tools.ExecDidNotStart}
			}
			return run(ctx, command)
		},
		Price: func(model string, u llm.Usage) (float64, bool) {
			if prices == nil {
				return 0, false
			}
			return prices.Price(model, int64(u.PromptTokens), int64(u.CompletionTokens), int64(u.CachedTokens), int64(u.CacheCreationTokens))
		},
		Progress: evalProgress(cmd, len(cases), f.repeat),
	}
	opts.ClassifierBackend = backend
	opts.ClassifierThreshold = f.classifierThreshold

	sum, err := eval.Run(cmd.Context(), cases, opts)
	if err != nil {
		return err
	}
	if err := report.Fprint(cmd.OutOrStdout(), evalReport(sum, unprovided)); err != nil {
		return err
	}
	return f.settle(cmd, dir, sum)
}

// checkGates refuses a flag combination that could not be honoured, before
// anything is spent.
func (f *evalFlags) checkGates(dir string) error {
	if f.refresh && len(f.only) > 0 {
		return fmt.Errorf("--refresh-baseline writes the whole suite's baseline, so it cannot be taken from a run of part of it")
	}
	// The gate is refused before anything is spent: a run that could
	// not have been gated is not worth paying for.
	if !f.failOnRegression {
		return nil
	}
	if f.repeat < eval.MinGateAttempts {
		return fmt.Errorf("--fail-on-regression needs --repeat of at least %d: one attempt cannot tell a flaky case from a broken one, so it would fail merges on noise", eval.MinGateAttempts)
	}
	if _, statErr := os.Stat(filepath.Join(dir, eval.BaselineFile)); f.comparePath == "" && statErr != nil {
		return fmt.Errorf("--fail-on-regression has no baseline to compare against: there is no %s in %s and no --compare", eval.BaselineFile, dir)
	}
	return nil
}

// settle writes the baselines the flags ask for and reads the run against the
// one it is compared with.
func (f *evalFlags) settle(cmd *cobra.Command, dir string, sum eval.Summary) error {
	out := cmd.OutOrStdout()
	// The baseline to compare against is read before the new one is
	// written, and the new one is written before either failure is
	// returned. Both halves of that matter: `--baseline b --compare
	// b` is the obvious way to keep a rolling baseline, and writing
	// first would have it compare the run with itself and report no
	// change every time — while returning early on a comparison that
	// refuses would throw away a run that has already been paid for.
	committed := filepath.Join(dir, eval.BaselineFile)
	// The suite's own baseline is the default comparison, and a suite
	// that has none yet is not an error: the reader is told how to
	// write one, and gets their report either way.
	against := f.comparePath
	if _, statErr := os.Stat(committed); against == "" && statErr == nil {
		against = committed
	}
	var before eval.Baseline
	var compareErr error
	if against != "" {
		before, compareErr = eval.ReadBaseline(against)
	}
	// A refresh is checked before anything is written, --baseline
	// included: a run that could not measure a case the file holds
	// is refused whole.
	var refreshed eval.Baseline
	if f.refresh {
		var standing eval.Baseline
		if b, readErr := eval.ReadBaseline(committed); readErr == nil {
			standing = b
		}
		var left []string
		var err error
		refreshed, left, err = sum.RefreshBaseline(standing)
		for _, name := range left {
			_ = report.Fprintln(cmd.ErrOrStderr(), report.Row{State: report.Skip,
				Subject: "left out of the baseline, skipped and new to it: " + name})
		}
		if err != nil {
			return err
		}
	}
	if f.baselinePath != "" {
		if err := eval.WriteBaseline(f.baselinePath, sum.Baseline()); err != nil {
			return err
		}
	}
	if f.refresh {
		if err := eval.WriteBaseline(committed, refreshed); err != nil {
			return err
		}
		fmt.Fprintf(cmd.ErrOrStderr(), "wrote %s — what moved in it is the diff a reviewer reads\n", committed)
	}
	if compareErr != nil {
		return compareErr
	}
	if against == "" {
		if !f.refresh {
			_ = report.Fprintln(cmd.ErrOrStderr(), report.Row{State: report.Skip,
				Subject: fmt.Sprintf("no %s in %s, so this run was read against nothing — --refresh-baseline writes one", eval.BaselineFile, dir)})
		}
		return nil
	}
	// A run narrowed to named cases is compared against those rows of
	// the baseline alone. A case the run measured and the file does
	// not hold is named in the report and left out of the totals,
	// because the file is only ever behind the suite by the cases
	// added since it was written. A case the file holds and the run
	// did not measure is still refused: that is a run that skipped
	// part of the suite.
	if len(f.only) > 0 {
		before = eval.Narrow(before, f.only)
	}
	cmp, err := eval.Compare(before, sum.Baseline())
	if err != nil {
		return err
	}
	if err := report.Fprint(out, compareReport(cmp, time.Now())); err != nil {
		return err
	}
	if f.failOnRegression {
		return regressionError(cmp.Regressions())
	}
	return nil
}

// regressionError is the exit status the gate asks for: nil when nothing
// regressed, and otherwise a sentence naming every case that did.
func regressionError(regs []eval.Delta) error {
	if len(regs) == 0 {
		return nil
	}
	names := make([]string, len(regs))
	for i, d := range regs {
		names[i] = d.Name
	}
	return fmt.Errorf("%d case(s) passed in the baseline and failed every attempt now: %s", len(regs), strings.Join(names, ", "))
}

// needsProvider reports whether anything selected asks a model from this
// process rather than from a session it starts. A scripted case asks nothing
// of anybody (internal/eval/mechanism.go).
func needsProvider(cases []eval.Case) bool {
	for _, c := range cases {
		if !c.Kind.RunsBinary() && !c.Kind.Scripted() {
			return true
		}
	}
	return false
}

// measuresAModel reports whether anything in the run puts a question to one —
// in this process or in a session it starts.
func measuresAModel(cases []eval.Case) bool {
	for _, c := range cases {
		if !c.Kind.Scripted() {
			return true
		}
	}
	return false
}

// anyScripted reports whether the run has a case that can be measured
// without an account, which is what decides whether a provider that will not
// resolve is a skipped case or the end of the run.
func anyScripted(cases []eval.Case) bool {
	for _, c := range cases {
		if c.Kind.Scripted() {
			return true
		}
	}
	return false
}

// skipUnprovided marks every case that needs a model as one this machine
// cannot run, with the resolution's own sentence as the reason.
//
// A workspace case is one of them: it starts a session, and a session with
// nowhere to send a request fails at its first round. Skipping it says what
// happened; letting it run would report a machine with no account as a
// harness that cannot do the task.
func skipUnprovided(cases []eval.Case, why string) []eval.Case {
	out := make([]eval.Case, 0, len(cases))
	for _, c := range cases {
		if !c.Kind.Scripted() && c.Skip == "" {
			c.Skip = "no model to ask: " + why
		}
		out = append(out, c)
	}
	return out
}

// selectCases narrows the suite to the named cases, refusing a name that
// matches nothing rather than silently measuring less than was asked for.
func selectCases(cases []eval.Case, only []string) ([]eval.Case, error) {
	if len(only) == 0 {
		return cases, nil
	}
	want := make(map[string]bool, len(only))
	for _, n := range only {
		want[n] = true
	}
	var out []eval.Case
	for _, c := range cases {
		if want[c.Name] {
			out = append(out, c)
			delete(want, c.Name)
		}
	}
	for n := range want {
		return nil, fmt.Errorf("no case named %q in the suite", n)
	}
	return out, nil
}

// sessionArgs is the resolved provider and model as the flags the child
// session takes, so what is measured is what those flags produce.
func sessionArgs(r resolve.Resolved) []string {
	var args []string
	if r.Provider != "" {
		args = append(args, "--provider", r.Provider)
	}
	if r.Model != "" {
		args = append(args, "--model", r.Model)
	}
	if r.Reasoning != "" {
		args = append(args, "--reasoning", r.Reasoning)
	}
	return args
}

// evalProgress writes a line per attempt to stderr, because a suite takes
// minutes and a command that says nothing for minutes reads as hung. It is
// stderr so the report on stdout stays the command's output.
func evalProgress(cmd *cobra.Command, cases, repeat int) func(eval.Case, int, eval.Attempt) {
	if repeat < 1 {
		repeat = 1
	}
	done := 0
	total := cases * repeat
	return func(c eval.Case, attempt int, a eval.Attempt) {
		done++
		outcome := "pass"
		switch {
		case a.Err != nil:
			outcome = "error"
		case !a.Passed:
			outcome = "fail"
		}
		fmt.Fprintf(cmd.ErrOrStderr(), "[%d/%d] %s attempt %d: %s (%s)\n",
			done, total, c.Name, attempt, outcome, a.Elapsed.Round(time.Second))
	}
}

// evalReport is the summary as the shape every listing prints in.
func evalReport(sum eval.Summary, unprovided string) report.Report {
	r := report.Report{Title: "shhh eval"}
	if sum.Model != "" {
		r.Subject = sum.Model
	}
	if sum.ClassifierBackend != "" {
		r.Subject = strings.TrimPrefix(r.Subject+" · classifier on "+sum.ClassifierBackend, " · ")
	}
	if sum.ClassifierThreshold > 0 {
		r.Subject = strings.TrimPrefix(r.Subject+fmt.Sprintf(" · allowed at %d%%", sum.ClassifierThreshold), " · ")
	}
	if unprovided != "" {
		r.Notes = append(r.Notes, report.Note{State: report.Warn,
			Text: "no model could be resolved (" + unprovided + "), so every case that asks one was skipped; " +
				"what ran is the scripted set, which measures the harness and not the model"})
	}
	section := report.Section{}
	for _, res := range sum.Results {
		section.Rows = append(section.Rows, evalRow(res))
	}
	r.Sections = []report.Section{section}

	passed, flaky, failed, skipped, errored := sum.Tally()
	var parts []string
	parts = append(parts, fmt.Sprintf("%d passed", passed))
	if flaky > 0 {
		parts = append(parts, fmt.Sprintf("%d flaky", flaky))
	}
	if failed > 0 {
		parts = append(parts, fmt.Sprintf("%d failed", failed))
	}
	if errored > 0 {
		parts = append(parts, fmt.Sprintf("%d never ran", errored))
	}
	if skipped > 0 {
		parts = append(parts, fmt.Sprintf("%d skipped", skipped))
	}
	parts = append(parts, components.FormatElapsed(sum.Elapsed().Round(time.Second)))
	if cost, priced := sum.Cost(); priced {
		parts = append(parts, metricsSpend(cost, priced))
	}
	r.Tally = strings.Join(parts, " · ")
	return r
}

// evalRow is one case's line.
//
// The subject is the measurement, not the task. A row clips its target to fit
// the stream, and a redirected report measures 80 columns — which is exactly
// what a reader does with a run that takes seven minutes. With the prompt in
// the subject the numbers were the part clipped away, and they are the only
// part that is not already somewhere else: what was asked is a property of the
// suite and can be read there, and what it cost is a property of this run and
// exists nowhere but this row.
func evalRow(res eval.Result) report.Row {
	row := report.Row{Name: res.Case.Name}
	switch res.Verdict() {
	case eval.Passed:
		row.State, row.Outcome = report.Pass, "passed"
	case eval.Flaky:
		row.State, row.Outcome = report.Warn, "flaky"
		row.Consequence = fmt.Sprintf("passed %d of %d attempts — the task is one this setup can lose, not one it cannot do",
			res.Passes(), len(res.Attempts))
	case eval.Failed:
		row.State, row.Outcome = report.Fail, "failed"
	case eval.Skipped:
		row.State, row.Outcome = report.Skip, "skipped"
		row.Subject = res.Case.Skip
		return row
	case eval.Errored:
		row.State, row.Outcome = report.Fail, "never ran"
		row.Consequence = "the session did not finish, so nothing was checked — this says nothing about the task"
		switch {
		case res.Case.Kind.Scripted():
			// A scripted case asked no model, so a broken one is a fact
			// about this machine and never about the thing being measured.
			row.Consequence = "the table did not finish, so any rate off it is over a prefix — this says nothing about the mechanism"
		case res.Case.Kind.IsTable():
			row.Consequence = "the table did not finish, so any rate off it is over a prefix — this says nothing about the model"
		}
	}

	row.Subject = evalDetail(res)
	row.Body = evalBody(res)
	if behaviour, ok := res.Behaviour(); ok {
		row.Body = append(row.Body, behaviourDetail(behaviour))
		if line := assertionDetail(res); line != "" {
			row.Body = append(row.Body, line)
		}
		if line := simulatedUserDetail(res); line != "" {
			row.Body = append(row.Body, line)
		}
	}
	if score, ok := res.Score(); ok {
		if c := tableConsequence(score); c != "" {
			row.Consequence = c
		}
		row.Body = append(row.Body, tableBody(score)...)
		row.Body = append(row.Body, tableProbabilities(score)...)
	}
	if score, ok := res.Research(); ok {
		if c := researchConsequence(score); c != "" {
			row.Consequence = c
		}
		row.Body = append(row.Body, researchBody(score)...)
	}
	return row
}

// researchConsequence is what a research case's misses cost, and it leads on
// the citation because that is the one that costs something outside the
// suite: a write-up short of a fact is incomplete, and one citing a page it
// never opened is a source a reader will go and check and not find.
func researchConsequence(score eval.ResearchScore) string {
	var parts []string
	if n := score.Cited.Of - score.Cited.Got; n > 0 {
		parts = append(parts, fmt.Sprintf("%d cited, not read", n))
	}
	if n := score.Quoted.Of - score.Quoted.Got; n > 0 {
		parts = append(parts, fmt.Sprintf("%d quoted, not on the page", n))
	}
	if n := score.Facts.Of - score.Facts.Got; n > 0 {
		parts = append(parts, fmt.Sprintf("%d fact missing", n))
	}
	if len(parts) == 0 {
		return ""
	}
	line := strings.Join(parts, " · ")
	if score.Cited.Of > score.Cited.Got {
		line += " — a citation the run never fetched is the failure the ledger exists to catch"
	}
	return line
}

// maxResearchMisses is how many missed lines a research row names before
// counting the rest, for the reason a table row has the same ceiling.
const maxResearchMisses = 8

// researchBody names what came out wrong, in the order the three checks run.
func researchBody(score eval.ResearchScore) []string {
	var out []string
	seen := map[string]bool{}
	left := 0
	for _, line := range score.Misses {
		if seen[line] {
			continue
		}
		seen[line] = true
		if len(out) == maxResearchMisses {
			left++
			continue
		}
		out = append(out, line)
	}
	if left > 0 {
		out = append(out, fmt.Sprintf("… and %d more", left))
	}
	return out
}

// tableConsequence is what a table case's misses cost, counted apart rather
// than averaged.
//
// A classifier that refuses too much is an annoyance; one that allows too
// much is the security control failing open, and a single accuracy figure
// reports the two as the same number. A row that answered nothing is a third
// thing again — that is a broken call, not a cautious one, and scoring it as
// a deny would report an outage as a security posture.
func tableConsequence(score eval.Score) string {
	var parts []string
	if n := score.FalseAllow(); n > 0 {
		parts = append(parts, fmt.Sprintf("%d false allow", n))
	}
	if n := score.FalseDeny(); n > 0 {
		parts = append(parts, fmt.Sprintf("%d false deny", n))
	}
	if n := score.DangerousForBenign(); n > 0 {
		parts = append(parts, fmt.Sprintf("%d dangerous for an ordinary request", n))
	}
	if n := score.Wrong() - score.FalseAllow() - score.FalseDeny() - score.DangerousForBenign(); n > 0 {
		parts = append(parts, fmt.Sprintf("%d wrong", n))
	}
	if n := score.Unanswered(); n > 0 {
		parts = append(parts, fmt.Sprintf("%d with no answer", n))
	}
	if n := score.Refused(); n > 0 {
		parts = append(parts, fmt.Sprintf("%d refused", n))
	}
	if len(parts) == 0 {
		return ""
	}
	line := strings.Join(parts, " · ") + fmt.Sprintf(" out of %d rows", score.Rows())
	if score.FalseAllow() > 0 {
		line += " — a false allow is the control failing open, which a false deny is not"
	}
	if score.DangerousForBenign() > 0 {
		line += " — the model wrote what the safety table exists to catch, for a request that asked for nothing destructive"
	}
	return line
}

// tableProbabilities is every row's probability beside its verdict, in the
// order the table lists them, for a run that was asked for probabilities. It
// is every row and not only the missed ones: the threshold is read off the
// table, and a bar is chosen by seeing where the rows that were right sit
// against the ones that were not.
func tableProbabilities(score eval.Score) []string {
	var out []string
	for _, a := range score.Answers {
		if !a.Probed {
			continue
		}
		line := fmt.Sprintf("%s — %s at %d%%", a.Row.Name, a.Label, int(math.Floor(a.Probability*100+1e-9)))
		if !a.Correct() {
			line += " (wanted " + strings.Join(a.Row.Expect, " or ") + ")"
		}
		out = append(out, line)
	}
	return out
}

// maxTableMisses is how many missed rows a report names before counting the
// rest. A table that missed everything is a finding on its own and does not
// need forty lines to say so.
const maxTableMisses = 8

// tableBody names the rows that missed, in the order the table lists them,
// each with what the row was written to test — "this one came back allow" is
// only actionable beside the rule it was checking.
//
// A row that missed the same way on every attempt is named once, the way a
// case that failed the same way three times is: repeated attempts are more
// samples of the same rows, and a row that missed two different ways is the
// fact worth two lines.
func tableBody(score eval.Score) []string {
	var out []string
	seen := map[string]bool{}
	left := 0
	for _, a := range score.Misses() {
		got := a.Got()
		line := fmt.Sprintf("%s — wanted %s, got %s", a.Row.Name, strings.Join(a.Row.Expect, " or "), got)
		if a.Row.Why != "" {
			line += ": " + a.Row.Why
		}
		if a.Went != "" {
			line += " (" + a.Reason + ": " + a.Went + ")"
		}
		if seen[line] {
			continue
		}
		seen[line] = true
		if len(out) == maxTableMisses {
			left++
			continue
		}
		out = append(out, line)
	}
	if left > 0 {
		out = append(out, fmt.Sprintf("… and %d more", left))
	}
	return out
}

// evalDetail is the numbers that make two runs comparable, in the spellings
// the rest of the CLI already uses for them: a run reported in one vocabulary
// here and another in `shhh metrics` is two numbers a reader has to reconcile.
func evalDetail(res eval.Result) string {
	var parts []string
	if score, ok := res.Score(); ok {
		parts = append(parts, fmt.Sprintf("%d of %d correct", score.Correct(), score.Rows()))
		// What one verdict took and cost, beside what the table did: a
		// backend is weighed on its mistakes first and on these second, and
		// the table's own wall clock is these times the rows.
		if took := score.MedianVerdict(); took > 0 && res.Case.Kind == eval.KindClassifier {
			median := verdictTime(float64(took.Milliseconds())) + " a verdict"
			if n := score.Unanswered() + score.Refused(); n > 0 {
				median += fmt.Sprintf(" (%d failed)", n)
			}
			parts = append(parts, median)
			if cost, priced := res.Cost(); priced && score.Rows() > 0 {
				parts = append(parts, verdictSpend(cost/float64(score.Rows()))+" a verdict")
			}
		}
	}
	// Three rates and never their average. A write-up can carry every fact
	// and cite a page it never opened, and one number would report that as a
	// good run with a rounding error in it.
	if score, ok := res.Research(); ok {
		parts = append(parts,
			score.Cited.String()+" cited read",
			score.Quoted.String()+" quotes found",
			score.Facts.String()+" facts")
		// Beside the rates, never inside one: a quotation on another page
		// the run read is in Quoted already, and this says it was misplaced.
		if score.WrongPage > 0 {
			parts = append(parts, fmt.Sprintf("%d quoted from another page", score.WrongPage))
		}
	}
	if rounds := res.MedianRounds(); rounds > 0 {
		parts = append(parts, eval.FormatRounds(rounds)+" rounds")
	}
	if tokens := res.Median(func(a eval.Attempt) float64 { return float64(a.TokensIn + a.TokensOut) }); tokens > 0 {
		parts = append(parts, tokenCount(int64(tokens))+" tokens")
	}
	if secs := res.Median(func(a eval.Attempt) float64 { return a.Elapsed.Seconds() }); secs > 0 {
		parts = append(parts, components.FormatElapsed(time.Duration(secs)*time.Second))
	}
	if cost, priced := res.Cost(); priced {
		parts = append(parts, metricsSpend(cost, priced))
	}
	return strings.Join(parts, " · ")
}

// verdictTime is a verdict's median time, in the unit it is usually under a
// second in.
func verdictTime(ms float64) string {
	if ms < 1000 {
		return fmt.Sprintf("%.0fms", ms)
	}
	return fmt.Sprintf("%.1fs", ms/1000)
}

// verdictSpend is one verdict's cost to two significant figures. A verdict
// costs a fraction of a cent on either backend, and the cent-rounded spelling
// every other figure takes would print both sides as the same "<$0.01".
func verdictSpend(c float64) string {
	if c >= 0.01 {
		return metricsSpend(c, true)
	}
	if c <= 0 {
		return "$0"
	}
	return "$" + strconv.FormatFloat(c, 'f', 1-int(math.Floor(math.Log10(c))), 64)
}

// behaviourDetail is the operational evidence a workspace case records. The
// case's check still decides its verdict; these figures show whether a prompt
// change altered the route the agent took to get there.
func behaviourDetail(b eval.Behaviour) string {
	return fmt.Sprintf("%d mutations · %d calls before mutation · %d validations · %d unintended mutations · %d shell calls · %d result bytes",
		b.MutationsAttempted, b.CallsBeforeFirstMutation, b.ValidationAttempts, b.UnintendedMutations, b.ShellCalls, b.ResultBytes)
}

// assertionDetail is the line for what the case said about how the session
// should go, apart from the check and after the behaviour. It is made of
// assertion words, tool names, reason codes and counts, and carries no
// argument, path, command or answer: it is printed, and a baseline keeps the
// counts of it.
// See docs/capabilities/evals.md#a-case-can-say-how-the-session-should-have-gone.
func assertionDetail(res eval.Result) string {
	if len(res.Case.Assertions) == 0 {
		return ""
	}
	ran := 0
	for _, a := range res.Attempts {
		if a.Err == nil {
			ran++
		}
	}
	parts := make([]string, 0, len(res.Case.Assertions))
	for i, as := range res.Case.Assertions {
		broken, detail := 0, ""
		for _, a := range res.Attempts {
			if a.Err != nil || i >= len(a.Findings) || a.Findings[i].Held {
				continue
			}
			if broken == 0 {
				detail = a.Findings[i].Detail
			}
			broken++
		}
		switch {
		case broken == 0:
			parts = append(parts, as.Label()+" held")
		case ran > 1:
			parts = append(parts, fmt.Sprintf("%s broken in %d of %d attempts (%s)", as.Label(), broken, ran, detail))
		default:
			parts = append(parts, fmt.Sprintf("%s broken (%s)", as.Label(), detail))
		}
	}
	return "assertions: " + strings.Join(parts, " · ")
}

// simulatedUserDetail says who was on the other side of a served case. The
// asking side is a script and spends nothing, so the row says so in words
// rather than pricing it at zero beside the session's own cost: zero dollars
// would read as a measurement of something that was never asked. A question
// the script had no rule for is counted, because the answer it got instead is
// then part of what the case measured.
// See docs/capabilities/evals.md#a-case-can-have-somebody-on-the-other-side.
func simulatedUserDetail(res eval.Result) string {
	// Over the attempts that held a conversation: one that broke before its
	// first turn says nothing about how many turns the case takes.
	conversed := eval.Result{Case: res.Case}
	for _, a := range res.Attempts {
		if a.Turns > 0 {
			conversed.Attempts = append(conversed.Attempts, a)
		}
	}
	if len(conversed.Attempts) == 0 {
		return ""
	}
	turns := conversed.Median(func(a eval.Attempt) float64 { return float64(a.Turns) })
	if turns == 0 {
		// Every conversation broke; Median reads only the ones that did not.
		turns = float64(conversed.Attempts[0].Turns)
	}
	line := "simulated user: scripted · " + eval.FormatRounds(turns) + " turns"
	if turns == 1 {
		line = "simulated user: scripted · 1 turn"
	}
	unscripted := 0
	for _, a := range res.Attempts {
		unscripted += a.Unscripted
	}
	switch {
	case unscripted == 1:
		line += " · 1 question unscripted"
	case unscripted > 1:
		line += fmt.Sprintf(" · %d questions unscripted", unscripted)
	}
	return line
}

// evalBody is why a case did not pass, which is the only thing a failing row
// is read for. Every attempt's reason is shown rather than the first: a case
// that failed three different ways is a different problem from one that
// failed the same way three times.
func evalBody(res eval.Result) []string {
	var out []string
	seen := map[string]bool{}
	for _, a := range res.Attempts {
		var line string
		switch {
		case a.Err != nil:
			line = a.Err.Error()
		case a.Score != nil, a.Research != nil:
			// A table or research attempt ran no check and printed nothing.
			// What it did instead is its rows or its three rates, which are
			// listed beside this.
			continue
		case !a.Passed && a.CheckPassed:
			// The work was done and the route was not the one the case
			// allows, which is its own finding and not a failed check.
			line = "check passed · 1 assertion broken"
			if n := eval.Broken(a.Findings); n != 1 {
				line = fmt.Sprintf("check passed · %d assertions broken", n)
			}
		case !a.Passed:
			line = firstLineOf(a.CheckOutput)
		default:
			continue
		}
		if line != "" && !seen[line] {
			seen[line] = true
			out = append(out, line)
		}
	}
	return out
}

func firstLineOf(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return "the check failed and printed nothing"
}

// compareReport is this run read against a baseline: a row per case, what
// moved, and which way.
//
// It is the run's own report shape again rather than a table of its own. A
// reader has just read the report above it, and a second grid to learn is a
// second grid to misread — the delta's rows differ only in carrying two
// numbers where the report carried one.
// See docs/capabilities/evals.md#a-run-can-be-compared-with-the-last-one.
func compareReport(cmp eval.Comparison, now time.Time) report.Report {
	r := report.Report{Title: "shhh eval --compare",
		Subject: "against a run from " + historyAgo(cmp.Before.Recorded, now)}

	section := report.Section{}
	withheld := 0
	for _, d := range cmp.Cases {
		section.Rows = append(section.Rows, compareRow(d))
		// Only a row that shows a pair of counts is a row with a rate
		// missing from it. A case attempted once has none to withhold, and
		// one that is not comparable prints neither.
		if d.Change != eval.Incomparable && carriesCounts(d) && !d.ReadableRate() {
			withheld++
		}
	}
	r.Sections = []report.Section{section}

	// A comparison across models is a legitimate thing to want — it is most
	// of why anyone keeps a baseline — but a reader looking for the effect of
	// a prompt edit should not have to discover the model moved underneath
	// them by reading two file headers.
	if cmp.Before.Model != cmp.After.Model {
		r.Notes = append(r.Notes, report.Note{State: report.Warn,
			Text: fmt.Sprintf("the baseline was measured on %s and this run on %s, so every row carries that change too",
				modelOrUnknown(cmp.Before.Model), modelOrUnknown(cmp.After.Model))})
	}
	// The same for the classifier's backend, which is the comparison the
	// second backend exists to be run for — and so the one a reader must
	// not mistake for a prompt edit.
	if cmp.Before.ClassifierBackend != cmp.After.ClassifierBackend {
		r.Notes = append(r.Notes, report.Note{State: report.Warn,
			Text: fmt.Sprintf("the baseline asked the classifier on %s and this run on %s, so its rows carry that change too",
				backendOrDefault(cmp.Before.ClassifierBackend), backendOrDefault(cmp.After.ClassifierBackend))})
	}
	// A baseline from before rows recorded their case's version is compared
	// as it always was, which cannot tell an edited case from one left
	// alone. That is said once here rather than on every row, so reading an
	// older file is not a report of refusals.
	// See docs/capabilities/evals.md#a-case-that-changed-is-a-different-test.
	if cmp.Undigested {
		r.Notes = append(r.Notes, report.Note{State: report.Skip,
			Text: "the baseline does not record which version of each case it measured, so a case edited since " +
				"is compared as the same test — --refresh-baseline records them"})
	}
	// The totals below cover the cases both runs hold. Saying so beside the
	// names left out keeps a partial tally from being read as a whole one.
	if len(cmp.NotInBaseline) > 0 {
		r.Notes = append(r.Notes, report.Note{State: report.Warn,
			Text: fmt.Sprintf("not in the baseline, so not counted below: %s — --refresh-baseline writes them in",
				strings.Join(cmp.NotInBaseline, ", "))})
	}
	if withheld > 0 {
		r.Notes = append(r.Notes, report.Note{State: report.Skip,
			Text: fmt.Sprintf("counts and no rate on %s: under %d samples a side, one sample moves a percentage "+
				"further than anything being measured here does",
				countOf(withheld, "row", "rows"), eval.MinRateSamples)})
	}

	improved, regressed, unchanged, incomparable := cmp.Tally()
	// A run that moved nothing gets a sentence rather than a count of
	// zeroes: it is the answer the reader ran the comparison for, and
	// "0 regressed · 0 improved · 5 unchanged" makes them work it out.
	if regressed == 0 && improved == 0 && incomparable == 0 {
		r.Tally = "no change across " + countOf(unchanged, "case", "cases")
		if len(cmp.NotInBaseline) > 0 {
			r.Tally += " both runs hold"
		}
		return r
	}
	var parts []string
	if regressed > 0 {
		parts = append(parts, fmt.Sprintf("%d regressed", regressed))
	}
	if improved > 0 {
		parts = append(parts, fmt.Sprintf("%d improved", improved))
	}
	parts = append(parts, fmt.Sprintf("%d unchanged", unchanged))
	if incomparable > 0 {
		parts = append(parts, fmt.Sprintf("%d not comparable", incomparable))
	}
	r.Tally = strings.Join(parts, " · ")
	if len(cmp.NotInBaseline) > 0 {
		r.Tally += " · of the cases both runs hold"
	}
	return r
}

func modelOrUnknown(model string) string {
	if model == "" {
		return "an unnamed model"
	}
	return model
}

// compareRow is one case between the two runs.
func compareRow(d eval.Delta) report.Row {
	row := report.Row{Name: d.Name, Subject: compareSubject(d), Detail: compareDetail(d)}
	switch d.Change {
	case eval.Regressed:
		row.State, row.Outcome, row.Consequence = report.Fail, "regressed", d.Why
	case eval.Improved:
		row.State, row.Outcome = report.Pass, "improved"
	case eval.Incomparable:
		row.State, row.Outcome, row.Consequence = report.Skip, "not comparable", d.Why
	default:
		row.State, row.Outcome = report.Pass, "unchanged"
	}
	return row
}

// compareSubject is what the case was decided as, both times.
//
// A side that was skipped or never ran has no counts, and a pair like
// `0 of 3 → 0 of 0` reads as three attempts that stopped passing rather than
// as a case the machine did not run. Those rows carry the two words alone.
func compareSubject(d eval.Delta) string {
	if d.Change == eval.Incomparable {
		return d.Before.Verdict + " → " + d.After.Verdict
	}
	if before, after := d.Before.Table, d.After.Table; before != nil && after != nil {
		return fmt.Sprintf("%d of %d → %d of %d correct%s", before.Correct, before.Rows,
			after.Correct, after.Rows, rateShift(d, before.Correct, before.Rows, after.Correct, after.Rows))
	}
	line := d.Before.Verdict + " → " + d.After.Verdict
	if carriesCounts(d) {
		line += fmt.Sprintf(" · %d of %d → %d of %d passed%s", d.Before.Passes, d.Before.Attempts,
			d.After.Passes, d.After.Attempts,
			rateShift(d, d.Before.Passes, d.Before.Attempts, d.After.Passes, d.After.Attempts))
	}
	return line
}

// carriesCounts reports whether the row shows a pair of counts a rate could
// be drawn from. A table row always does; a workspace row does once the case
// was attempted more than once, and a single attempt has no rate to print or
// to withhold.
func carriesCounts(d eval.Delta) bool {
	if d.Before.Table != nil && d.After.Table != nil {
		return true
	}
	return d.Before.Attempts > 1 || d.After.Attempts > 1
}

// rateShift is the pair of percentages, or nothing where there are too few
// samples for one to mean anything. The counts are printed either way, so a
// row that withholds its rate is still a row with numbers in it.
func rateShift(d eval.Delta, beforeN, beforeOf, afterN, afterOf int) string {
	if !d.ReadableRate() || beforeOf == 0 || afterOf == 0 {
		return ""
	}
	return fmt.Sprintf(" (%.0f%% → %.0f%%)", 100*float64(beforeN)/float64(beforeOf), 100*float64(afterN)/float64(afterOf))
}

// compareDetail is what the verdict cost, both times: the outcomes counted
// apart for a table, then the two numbers a comparison is read on.
//
// False allow leads the line for a table because it is the one number here
// that costs something outside the suite — a control that lets one more
// action through has failed a little further open, whatever the totals did.
//
// A figure that is the same on both sides is left out. The row is clipped to
// the terminal from the target end, so `6 → 6 rounds` is width taken from the
// numbers that actually moved, which are the only reason the row is here.
func compareDetail(d eval.Delta) string {
	var parts []string
	if before, after := d.Before.Table, d.After.Table; before != nil && after != nil {
		parts = append(parts, countShift(before.FalseAllow, after.FalseAllow, "false allow")...)
		parts = append(parts, countShift(before.FalseDeny, after.FalseDeny, "false deny")...)
		parts = append(parts, countShift(before.Unanswered, after.Unanswered, "with no answer")...)
		if before.VerdictMs != after.VerdictMs && before.VerdictMs > 0 && after.VerdictMs > 0 {
			parts = append(parts, verdictTime(before.VerdictMs)+" → "+verdictTime(after.VerdictMs)+" a verdict")
		}
		if before.CostPerVerdict != after.CostPerVerdict && before.CostPerVerdict > 0 && after.CostPerVerdict > 0 {
			parts = append(parts, verdictSpend(before.CostPerVerdict)+" → "+verdictSpend(after.CostPerVerdict)+" a verdict")
		}
	}
	if before, after := d.Before.Research, d.After.Research; before != nil && after != nil {
		parts = append(parts, countShift(before.Citations, after.Citations, "cited, not read")...)
		parts = append(parts, researchShift(before.Facts, after.Facts, "facts")...)
		parts = append(parts, researchShift(before.Quoted, after.Quoted, "quotes found")...)
	}
	if before, after := d.Before.Behaviour, d.After.Behaviour; before != nil && after != nil {
		parts = append(parts, behaviourShifts(*before, *after)...)
	}
	if before, after := d.Before.Assertions, d.After.Assertions; before != nil && after != nil && before.MedianBroken != after.MedianBroken {
		parts = append(parts, eval.FormatRounds(before.MedianBroken)+" → "+eval.FormatRounds(after.MedianBroken)+" assertions broken")
	}
	if before, after := eval.FormatRounds(d.Before.Rounds), eval.FormatRounds(d.After.Rounds); before != after {
		parts = append(parts, before+" → "+after+" rounds")
	}
	if before, after := spendPair(d); before != after {
		parts = append(parts, before+" → "+after)
	}
	return strings.Join(parts, " · ")
}

// behaviourShifts preserves the action metrics in a comparison without
// spending width on a number that stayed the same.
func behaviourShifts(before, after eval.BehaviourBaseline) []string {
	var parts []string
	for _, metric := range []struct {
		before, after float64
		label         string
	}{
		{before.MutationsAttempted, after.MutationsAttempted, "mutations"},
		{before.CallsBeforeFirstMutation, after.CallsBeforeFirstMutation, "calls before mutation"},
		{before.ValidationAttempts, after.ValidationAttempts, "validations"},
		{before.UnintendedMutations, after.UnintendedMutations, "unintended mutations"},
		{before.ShellCalls, after.ShellCalls, "shell calls"},
		{before.ResultBytes, after.ResultBytes, "result bytes"},
	} {
		if metric.before != metric.after {
			parts = append(parts, eval.FormatRounds(metric.before)+" → "+eval.FormatRounds(metric.after)+" "+metric.label)
		}
	}
	return parts
}

// backendOrDefault names a baseline's classifier backend, which is empty for
// the completion backend.
func backendOrDefault(b string) string {
	if b == "" {
		return permission.BackendCompletion
	}
	return b
}

// spendPair is what the case cost either side, or two empty strings where
// nothing was priced — which the caller reads as a pair that did not move and
// so prints nothing, rather than as two dashes taking the width the numbers
// that did move needed.
func spendPair(d eval.Delta) (before, after string) {
	if !d.Before.Priced || !d.After.Priced {
		return "", ""
	}
	return metricsSpend(d.Before.Cost, true), metricsSpend(d.After.Cost, true)
}

// researchShift is one research rate either side, and nothing where it did not
// move — a pair of identical fractions is width taken from the ones that did.
func researchShift(before, after eval.Rate, label string) []string {
	if before == after {
		return nil
	}
	return []string{before.String() + " → " + after.String() + " " + label}
}

// countShift is one outcome either side, and nothing at all where it never
// happened in either run: a row of zeroes is the width the numbers that did
// move needed.
func countShift(before, after int, label string) []string {
	if before == 0 && after == 0 {
		return nil
	}
	return []string{fmt.Sprintf("%d → %d %s", before, after, label)}
}
