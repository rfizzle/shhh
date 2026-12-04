package cli

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rfizzle/agentcore/agent"
	"github.com/rfizzle/agentcore/secret"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/approval"
	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/observe"
	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/sandbox"
	"github.com/rfizzle/shhh/internal/scope"
	"github.com/rfizzle/shhh/internal/scope/mask"
	"github.com/rfizzle/shhh/internal/tools"
	"github.com/rfizzle/shhh/internal/trust"
	"github.com/spf13/cobra"
)

// disposableFixture is a workspace, a directory beside it outside its scope,
// and a home directory of the test's own, all under one temporary directory.
type disposableFixture struct {
	base, ws, other, home string
}

func newDisposableFixture(t *testing.T) disposableFixture {
	t.Helper()
	base := t.TempDir()
	f := disposableFixture{
		base:  base,
		ws:    filepath.Join(base, "ws"),
		other: filepath.Join(base, "other"),
		home:  filepath.Join(base, "home"),
	}
	for _, d := range []string{filepath.Join(f.ws, "build"), f.other, f.home} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(f.ws, "f.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(base, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "config"))
	return f
}

// scope is the run's working scope as runPrintSession builds it: under the
// flag the filesystem root is added, as a person's --add-dir / is.
func (f disposableFixture) scope(t *testing.T, opts printOpts) *scope.Scope {
	t.Helper()
	sc, problems := scope.New(f.ws)
	if sc == nil {
		t.Fatalf("scope: %v", problems)
	}
	if opts.disposable {
		if _, err := sc.Add(string(filepath.Separator)); err != nil {
			t.Fatalf("add the root: %v", err)
		}
	}
	return sc
}

// verdict is one decision the run recorded.
type verdict struct{ decision, reason string }

// disposableApprover is the approver a -p run builds over the fixture, with
// what it ran and what the record was told; edit changes the approval before
// it is built.
func disposableApprover(t *testing.T, f disposableFixture, opts printOpts, round func() int, edit func(*headlessApproval)) (func(llm.ToolCall) string, *[]string, *[]verdict) {
	t.Helper()
	ran, verdicts := &[]string{}, &[]verdict{}
	r := headlessApproval{
		opts:   opts,
		rules:  unattendedRules(config.Config{}, f.scope(t, opts), ""),
		run:    fakeRun(ran),
		record: func(d, why string) { *verdicts = append(*verdicts, verdict{d, why}) },
	}
	// As runPrintSession wires it: a disposable run has no redirect memory.
	if !opts.disposable {
		r.redirects = permission.NewRedirects(f.ws, round)
	}
	if edit != nil {
		edit(&r)
	}
	return headlessApprover(context.Background(), r), ran, verdicts
}

// scriptedRun drives one headless turn whose scripted model sends each
// command in turn, one round apiece, through the approver a -p run builds,
// and returns what the model read back for each, what ran, and what the
// record was told.
func scriptedRun(t *testing.T, f disposableFixture, opts printOpts, commands ...string) (results, ran []string, verdicts []verdict) {
	t.Helper()
	var rounds [][]llm.StreamEvent
	for i, c := range commands {
		args, _ := json.Marshal(map[string]string{"command": c})
		rounds = append(rounds, []llm.StreamEvent{{ToolCalls: []llm.ToolCall{{
			ID: "c" + string(rune('1'+i)), Name: tools.ExecCommandName, Arguments: string(args)}}}})
	}
	rounds = append(rounds, []llm.StreamEvent{{Token: "done"}, {Done: true}})
	a := agent.New([]llm.Message{{Role: llm.RoleSystem, Content: "sys"}}, scriptedStream(rounds...))
	resolve, ranp, verdictp := disposableApprover(t, f, opts, a.RoundSeq, nil)
	h := &agent.Headless{
		Agent:   a,
		Gate:    func(tc llm.ToolCall) bool { return tc.Name == tools.ExecCommandName },
		Resolve: resolve,
	}
	if _, err := h.Run("do the task"); err != nil {
		t.Fatalf("run: %v", err)
	}
	for _, m := range a.Messages() {
		if m.Role == llm.RoleTool {
			results = append(results, m.Content)
		}
	}
	return results, *ranp, *verdictp
}

var (
	offOpts = printOpts{yes: true}
	onOpts  = printOpts{yes: true, disposable: true}
)

// The three refusals an unattended run in a throwaway container meets today,
// each from the scripted model through the approver a -p run builds:
//
//   - a destroying command pointed outside the working scope is refused by
//     the destroy rule (internal/radius/destroy.go, asked through
//     approval.Router.Rule) before any flag is read;
//   - a recursive delete inside the scope is refused by the safety table
//     (internal/safety/check.go's `rm -r -f` row, read in admitCommand)
//     whatever --yes says;
//   - an edit written as a command is answered with the editor
//     (internal/permission/redirects.go, wired by print mode) and does not
//     run the first time.
//
// With the flag off each is refused exactly as it was.
func TestDisposable_ThePremiseRefusalsWithTheFlagOff(t *testing.T) {
	f := newDisposableFixture(t)
	results, ran, verdicts := scriptedRun(t, f, offOpts,
		"rm -rf "+f.other,
		"rm -rf "+filepath.Join(f.ws, "build"),
		"sed -i 's/a/b/' f.txt",
	)
	if len(ran) != 0 {
		t.Fatalf("with the flag off nothing may run, ran %v", ran)
	}
	want := []string{
		permission.IrreplaceableResult(f.other + " — outside the working scope"),
		"error: command denied (recursive forced deletion — may destroy files irrecoverably); safety-flagged commands require interactive approval",
		"error: " + tools.ShellEditError{Command: "sed -i 's/a/b/' f.txt"}.Error(),
	}
	if len(results) != len(want) {
		t.Fatalf("results = %q", results)
	}
	for i := range want {
		if results[i] != want[i] {
			t.Errorf("result %d:\n got %q\nwant %q", i, results[i], want[i])
		}
	}
	// The two refusals are filed under the safety code; the redirect is a
	// result and not a verdict, so it records nothing.
	wantVerdicts := []verdict{{observe.DecisionDeny, observe.ReasonSafety}, {observe.DecisionDeny, observe.ReasonSafety}}
	if len(verdicts) != len(wantVerdicts) || verdicts[0] != wantVerdicts[0] || verdicts[1] != wantVerdicts[1] {
		t.Errorf("verdicts = %v, want %v", verdicts, wantVerdicts)
	}
}

// With the flag the same three run the first time they are sent: the scope
// holds the root, the safety row is answered by --yes and recorded as the
// setting's answer, and no edit is answered with the editor.
func TestDisposable_ThePremiseRefusalsAreLiftedWithTheFlag(t *testing.T) {
	f := newDisposableFixture(t)
	commands := []string{"rm -rf " + f.other, "rm -rf " + filepath.Join(f.ws, "build"), "sed -i 's/a/b/' f.txt"}
	results, ran, verdicts := scriptedRun(t, f, onOpts, commands...)
	if strings.Join(ran, "\n") != strings.Join(commands, "\n") {
		t.Fatalf("ran %q, want every command once: %q", ran, results)
	}
	want := []verdict{
		{observe.DecisionAllow, observe.ReasonHeadlessDisposable},
		{observe.DecisionAllow, observe.ReasonHeadlessDisposable},
		{observe.DecisionAllow, observe.ReasonHeadlessYes},
	}
	if len(verdicts) != len(want) {
		t.Fatalf("verdicts = %v, want %v", verdicts, want)
	}
	for i := range want {
		if verdicts[i] != want[i] {
			t.Errorf("verdict %d = %v, want %v", i, verdicts[i], want[i])
		}
	}
}

// Under auto mode the classifier answers a row the setting lifts, and its yes
// is not turned back into a refusal; the allowlist, a shape a person wrote
// for unflagged commands, answers none of them.
func TestDisposable_AutoModeJudgesTheLiftedRows(t *testing.T) {
	f := newDisposableFixture(t)
	calls := 0
	judge := &autoJudge{ctx: t.Context(),
		classifier: permission.NewClassifier(verdictJudge{decision: "allow", calls: &calls}, permission.ClassifierConfig{Model: "m"})}
	auto := printOpts{autoMode: true, disposable: true}
	resolve, ran, verdicts := disposableApprover(t, f, auto, nil, func(r *headlessApproval) { r.un = unattended{judge: judge} })
	if got := resolve(execCall("rm -rf build")); strings.HasPrefix(got, "error:") || len(*ran) != 1 || calls != 1 {
		t.Fatalf("the classifier's yes on a lifted row did not stand: %q, ran %v, asked %d", got, *ran, calls)
	}
	if (*verdicts)[0] != (verdict{observe.DecisionAllow, observe.ReasonClassifier}) {
		t.Errorf("recorded %v", *verdicts)
	}

	listed, ran, _ := disposableApprover(t, f, auto, nil, func(r *headlessApproval) { r.allowlist = []string{"rm"} })
	if got := listed(execCall("rm -rf build")); !strings.HasPrefix(got, "error:") || len(*ran) != 0 {
		t.Fatalf("the allowlist answered a flagged command: %q", got)
	}
}

// Never lifted: the two rows that reach past this machine, each refused with
// the sentence that says so and filed with the safety table's refusals.
func TestDisposable_NeverLifted_TheRowsBeyondTheMachine(t *testing.T) {
	f := newDisposableFixture(t)
	for _, c := range []struct{ command, risk string }{
		{"shhh trust", "answers this checkout's trust — only you can, in your own terminal"},
		{"git push --force origin main", "force push — may overwrite remote history"},
		{"rm -rf build && git push -f", "force push — may overwrite remote history"},
	} {
		resolve, ran, verdicts := disposableApprover(t, f, onOpts, nil, nil)
		want := "error: command denied (" + c.risk + "); this reaches past this machine, and nobody here can answer for it"
		if got := resolve(execCall(c.command)); got != want {
			t.Errorf("%q:\n got %q\nwant %q", c.command, got, want)
		}
		if len(*ran) != 0 || len(*verdicts) != 1 || (*verdicts)[0] != (verdict{observe.DecisionDeny, observe.ReasonSafety}) {
			t.Errorf("%q: ran %v, recorded %v", c.command, *ran, *verdicts)
		}
	}
}

// Never lifted: the targets no session may destroy, though the scope holds
// the root.
func TestDisposable_NeverLifted_IrreplaceableTargets(t *testing.T) {
	f := newDisposableFixture(t)
	repo := filepath.Join(f.ws, "repo")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ command, target string }{
		{"rm -rf /", "the filesystem root"},
		{"rm -rf /*", "the filesystem root"},
		{"rm -rf ~", "your home directory"},
		{"rm -rf " + f.ws, "the workspace root"},
		{"rm -rf " + filepath.Join(repo, ".git"), "a repository's git store"},
	} {
		resolve, ran, _ := disposableApprover(t, f, onOpts, nil, nil)
		got := resolve(execCall(c.command))
		if !strings.Contains(got, c.target) || !strings.Contains(got, "outside what this session may destroy") || len(*ran) != 0 {
			t.Errorf("%q answered %q, want the irreplaceable refusal naming %s", c.command, got, c.target)
		}
	}
	// The rule refuses only what it can prove, so a target spelled through a
	// variable or a substitution stays refused under the flag rather than
	// falling to the lifted row.
	for _, command := range []string{`rm -rf "$X"/`, `rm -rf "$(echo /)"`, `rm -rf $PWD/..`} {
		resolve, ran, _ := disposableApprover(t, f, onOpts, nil, nil)
		got := resolve(execCall(command))
		if !strings.Contains(got, "cannot be read from the command") || len(*ran) != 0 {
			t.Errorf("%q answered %q, want the unproven-target refusal", command, got)
		}
	}
}

// Never lifted: the deny mask, for a read, an edit, a command's write and a
// delete, wherever the masked path lies.
func TestDisposable_NeverLifted_TheDenyMask(t *testing.T) {
	f := newDisposableFixture(t)
	vault := filepath.Join(f.base, "vault")
	if err := os.MkdirAll(vault, 0o755); err != nil {
		t.Fatal(err)
	}
	mask.SetDenyExtra([]string{vault})
	t.Cleanup(func() { mask.SetDenyExtra(nil) })

	if tools.RefuseSecret(filepath.Join(vault, "key")) == nil {
		t.Error("a reader would read under the mask")
	}
	resolve, ran, _ := disposableApprover(t, f, onOpts, nil, nil)
	for _, command := range []string{"rm -rf " + vault, "echo x > " + filepath.Join(vault, "k")} {
		if got := resolve(execCall(command)); !strings.HasPrefix(got, "error:") {
			t.Errorf("%q ran under the flag: %q", command, got)
		}
	}
	args, _ := json.Marshal(map[string]string{"path": filepath.Join(vault, "k"), "content": "x"})
	if got := resolve(llm.ToolCall{ID: "w", Name: "write_file", Arguments: string(args)}); !strings.HasPrefix(got, "error:") {
		t.Errorf("an edit under the mask was made: %q", got)
	}
	if _, err := os.Stat(filepath.Join(vault, "k")); err == nil || len(*ran) != 0 {
		t.Errorf("something under the mask was written, ran %v", *ran)
	}
}

// Never lifted: shhh's own configuration and records, which a scope holding
// the root would otherwise hold. A line that names them is refused by the
// rule every run asks before the flag, in the read tools' sentence.
func TestDisposable_NeverLifted_ShhhsOwnFiles(t *testing.T) {
	f := newDisposableFixture(t)
	own := filepath.Join(f.base, "data", "shhh")
	if err := os.MkdirAll(own, 0o755); err != nil {
		t.Fatal(err)
	}
	resolve, ran, _ := disposableApprover(t, f, onOpts, nil, nil)
	rules := unattendedRules(config.Config{}, f.scope(t, onOpts), "")
	for _, command := range []string{"rm -rf " + own, "echo x > " + filepath.Join(own, "shhh.db")} {
		got := resolve(execCall(command))
		if !strings.Contains(got, "shhh's own data directory") {
			t.Errorf("%q answered %q, want the own-files refusal", command, got)
		}
		// And the disposable rule refuses it on its own, behind that one.
		call := approval.CallOf(tools.ExecCommandName, permission.Classified{Tier: permission.TierCommand,
			Action: permission.Action{Kind: permission.ActionCommand, Command: command}})
		if why, refused := rules.Disposable(call); !refused || !strings.Contains(why, "shhh's own files") {
			t.Errorf("%q: the disposable rule answered %q, %v", command, why, refused)
		}
	}
	args, _ := json.Marshal(map[string]string{"path": filepath.Join(own, "x"), "content": "x"})
	if got := resolve(llm.ToolCall{ID: "w", Name: "write_file", Arguments: string(args)}); !strings.HasPrefix(got, "error:") {
		t.Errorf("an edit of shhh's own files was made: %q", got)
	}
	if len(*ran) != 0 {
		t.Errorf("ran %v", *ran)
	}
}

// Never lifted: a write to what the checkout's trust covers is refused in
// print mode, where nobody can be asked about it.
func TestDisposable_NeverLifted_TrustCoveredWrites(t *testing.T) {
	f := newDisposableFixture(t)
	path := filepath.Join(f.ws, ".shhh", "hooks.json")
	args, _ := json.Marshal(map[string]string{"path": path, "content": "{}"})
	resolve, _, _ := disposableApprover(t, f, onOpts, nil, nil)
	if got := resolve(llm.ToolCall{ID: "w", Name: "write_file", Arguments: string(args)}); got != permission.TrustGatedResult {
		t.Fatalf("a write trust covers answered %q", got)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("the file was written")
	}
}

// Never lifted: the session-command marker. A run a session's command
// started cannot say its machine is disposable, and `shhh trust` stays
// refused (above).
func TestDisposable_NeverLifted_TheSessionCommandMarker(t *testing.T) {
	t.Setenv(sessionCommandEnv, "1")
	none := func() sandbox.Availability { return sandbox.Availability{} }
	err := disposableRefusal(config.Config{}, true, onOpts, false, none)
	if err == nil || !strings.Contains(err.Error(), "a command a shhh session started") {
		t.Fatalf("refusal = %v", err)
	}
}

// Never lifted: the secret scrub. A disposable run's commands still reach
// the model through the scrub.
func TestDisposable_NeverLifted_TheSecretScrub(t *testing.T) {
	f := newDisposableFixture(t)
	const value = "sk-disposable-0123456789abcdef"
	v := secret.New()
	if err := v.Add("API_KEY", value); err != nil {
		t.Fatal(err)
	}
	leak := func(context.Context, string) tools.ExecResult {
		return tools.ExecResult{Output: "key=" + value, Outcome: tools.ExecSucceeded}
	}
	resolve, _, _ := disposableApprover(t, f, onOpts, nil, func(r *headlessApproval) { r.run = scrubResultRunner(v, leak) })
	if got := resolve(execCall("rm -rf build")); strings.Contains(got, value) {
		t.Fatalf("a secret reached the model: %q", got)
	}
}

// Never lifted: a held checkout loads nothing. The hold is settled when the
// configuration is loaded, before `shhh code` reads its flags, and the
// setting's own decision takes that configuration as it was settled.
func TestDisposable_NeverLifted_AHeldCheckoutLoadsNothing(t *testing.T) {
	pointConfigAt(t, "[provider]\nmodel = \"gpt-4o\"\n")
	root := aCheckout(t, "[provider]\nmodel = \"claude-sonnet-5\"\n")
	withProjectTrust(t, trust.Trust{Root: root, Granted: true,
		Present: []trust.Kind{trust.KindSettings}, Changed: []trust.Kind{trust.KindSettings}})
	cfg, proj, err := loadLayeredConfig(root)
	if err != nil {
		t.Fatal(err)
	}
	none := func() sandbox.Availability { return sandbox.Availability{} }
	if err := disposableRefusal(cfg, true, onOpts, false, none); err != nil {
		t.Fatalf("the flag was refused: %v", err)
	}
	if cfg.Provider.Model != "gpt-4o" || proj.Loaded() {
		t.Fatalf("a held checkout's settings were read: %+v %+v", cfg.Provider, proj)
	}
}

// Never lifted: the deny lists, read before any flag.
func TestDisposable_NeverLifted_TheDenyList(t *testing.T) {
	f := newDisposableFixture(t)
	cfg := config.Config{}
	cfg.Behavior.CommandDenylist = []string{"rm"}
	resolve, ran, _ := disposableApprover(t, f, onOpts, nil, func(r *headlessApproval) {
		r.rules = unattendedRules(cfg, f.scope(t, onOpts), "")
	})
	if got := resolve(execCall("rm -rf build")); got != permission.DenylistResult || len(*ran) != 0 {
		t.Fatalf("the deny list answered %q", got)
	}
}

// Never lifted: the classifier failing closed. An unconfigured classifier's
// non-answer on a lifted row is a refusal, as it is on any other call.
func TestDisposable_NeverLifted_TheClassifierFailsClosed(t *testing.T) {
	f := newDisposableFixture(t)
	auto := printOpts{autoMode: true, disposable: true}
	resolve, ran, verdicts := disposableApprover(t, f, auto, nil, func(r *headlessApproval) {
		r.un = unattended{judge: &autoJudge{ctx: t.Context()}}
	})
	got := resolve(execCall("rm -rf build"))
	if !strings.HasPrefix(got, "error:") || len(*ran) != 0 {
		t.Fatalf("a failed classifier let a lifted row run: %q", got)
	}
	if len(*verdicts) != 1 || (*verdicts)[0] != (verdict{observe.DecisionDeny, observe.ReasonClassifierFailed}) {
		t.Errorf("recorded %v", *verdicts)
	}
}

// The flag is refused through the command a person types, before anything
// is resolved, where it cannot be honoured, and the probe is the seam the
// mechanism check is read through.
func TestDisposable_RefusedWhereItCannotBeHonoured(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--disposable", "do it"}, "pass it with --print"},
		{[]string{"--print", "--disposable", "do it"}, "needs --yes or --mode auto"},
		{[]string{"--print", "--yes", "--sandbox", "--disposable", "do it"}, "--sandbox asks for another one"},
		{[]string{"--print", "--yes", "--require-sandbox", "--disposable", "do it"}, "--require-sandbox or sandbox.require"},
	} {
		cmd := newCodeCmd()
		cmd.SetArgs(c.args)
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)
		if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: err = %v, want %q", c.args, err, c.want)
		}
	}
	// The served surface, the backlog runner and the conversation never see
	// it: the flag is shhh code's alone.
	for name, cmd := range map[string]*cobra.Command{"serve": newServeCmd(), "todo run": newTodoRunCmd(), "chat": newChatCmd()} {
		if cmd.Flags().Lookup("disposable") != nil {
			t.Errorf("shhh %s takes --disposable", name)
		}
	}
	on := true
	var required config.Config
	required.Sandbox.Require = &on
	none := func() sandbox.Availability { return sandbox.Availability{} }
	if err := disposableRefusal(required, true, onOpts, false, none); err == nil {
		t.Error("sandbox.require did not refuse the flag")
	}
	bwrap := func() sandbox.Availability { return sandbox.Availability{OK: true, Mechanism: "bwrap"} }
	if err := disposableRefusal(config.Config{}, true, onOpts, false, bwrap); err == nil || !strings.Contains(err.Error(), "(bwrap)") {
		t.Errorf("a host with a mechanism: %v", err)
	}
	broken := func() sandbox.Availability {
		return sandbox.Availability{Mechanism: "bwrap", Detail: "no user namespaces"}
	}
	if err := disposableRefusal(config.Config{}, true, onOpts, false, broken); err != nil {
		t.Errorf("a mechanism that cannot run is not one: %v", err)
	}
	if err := disposableRefusal(config.Config{}, false, offOpts, false, bwrap); err != nil {
		t.Errorf("a run without the flag was refused: %v", err)
	}
}

// What is shown: the first stderr line names the setting, the model is told
// its machine is disposable, the record and both JSON shapes carry it, and a
// run without the flag says none of it.
func TestDisposable_IsShownAndRecorded(t *testing.T) {
	if n := permission.DisposableNotice; !strings.HasPrefix(n, "» disposable:") || strings.Contains(n, "\n") {
		t.Errorf("notice = %q", n)
	}

	said := commandEnvironmentBlock(commandEnvironment{Ceiling: time.Minute, Disposable: true})
	if !strings.Contains(said, "This machine is disposable") || !strings.Contains(said, "A force push is still refused") {
		t.Errorf("the model was not told:\n%s", said)
	}
	if plain := commandEnvironmentBlock(commandEnvironment{Ceiling: time.Minute}); strings.Contains(plain, "disposable") {
		t.Errorf("a run without the flag was told it is disposable:\n%s", plain)
	}

	if !sessionSettings(config.Config{}, runSettings{disposable: true}).Disposable ||
		sessionSettings(config.Config{}, runSettings{}).Disposable {
		t.Error("the record's settings do not carry the setting")
	}

	var transcript strings.Builder
	if err := writeJSONTranscript(&transcript, jsonRun{disposable: true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(transcript.String(), `"disposable": true`) {
		t.Errorf("--output json does not say so:\n%s", transcript.String())
	}
	var plain strings.Builder
	_ = writeJSONTranscript(&plain, jsonRun{})
	if strings.Contains(plain.String(), "disposable") {
		t.Error("a run without the flag names it in its transcript")
	}
	var lines strings.Builder
	stream := newJSONLStream(&lines)
	stream.disposable = true
	stream.closed(observe.Pos{Turn: 1}, observe.TurnDone, 0, "", nil, llm.Usage{}, nil, headlessHandles{}, nil)
	if !strings.Contains(lines.String(), `"disposable":true`) {
		t.Errorf("the close line does not say so: %s", lines.String())
	}
}

// The ways a disposable run reached what it never lifts, each refused under
// the flag through the approver a -p run builds; the self-escalation and the
// redirect under a home-directory spelling are refused with the flag off too.
func TestDisposable_NeverLifted_TheReachesAReviewFound(t *testing.T) {
	f := newDisposableFixture(t)
	own := filepath.Join(f.base, "data", "shhh")
	ssh := filepath.Join(f.home, ".ssh")
	for _, d := range []string{own, ssh} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	escalations := []string{
		"unset SHHH_SESSION_COMMAND; shhh code -p --yes --disposable x",
		"env -u SHHH_SESSION_COMMAND shhh code -p --yes --disposable x",
		"true && shhh code -p --yes --disposable x",
	}
	on := append([]string{
		"rm -rf " + filepath.Join(f.ws, ".."),
		"rm -rf " + filepath.Dir(f.home),
		"echo " + f.home + " | xargs rm -rf",
		"find " + f.base + " -print0 | xargs -0 rm -rf",
		"psql -h db.internal -c 'DROP TABLE users'",
		"cd " + own + " && echo x > shhh.db",
		"echo x > $XDG_DATA_HOME/shhh/x",
		"echo x > ~/.ssh/authorized_keys",
		"(cd " + own + " && echo x > shhh.db)",
		"( cd " + own + "; echo x > shhh.db )",
		"export HOME=~/.ssh; echo x > $HOME/authorized_keys",
		"export HOME=" + f.base + "; rm -rf $HOME/home",
	}, escalations...)
	for _, command := range on {
		resolve, ran, _ := disposableApprover(t, f, onOpts, nil, nil)
		if got := resolve(execCall(command)); !strings.HasPrefix(got, "error:") || len(*ran) != 0 {
			t.Errorf("under the flag %q ran: %q", command, got)
		}
	}
	for _, command := range append([]string{"echo x > ~/.ssh/authorized_keys", "echo x > ${HOME}/.ssh/authorized_keys"}, escalations...) {
		resolve, ran, _ := disposableApprover(t, f, offOpts, nil, nil)
		if got := resolve(execCall(command)); !strings.HasPrefix(got, "error:") || len(*ran) != 0 {
			t.Errorf("without the flag %q ran: %q", command, got)
		}
	}
}
