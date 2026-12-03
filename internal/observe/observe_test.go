package observe

import (
	"testing"

	"github.com/rfizzle/agentcore/reading"

	"github.com/rfizzle/shhh/internal/observe/record"
	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/quality"
	"github.com/rfizzle/shhh/internal/tools"
)

func TestReasonCode_Mapping(t *testing.T) {
	cases := map[string]string{
		"accept-edits mode": "mode-accept-edits",
		"auto mode":         "mode-auto",
		"session policy":    "session-grant",
		"session grant":     "session-scope",
		"allowlist":         "allowlist",
		"conversation read": "conversation-read",
		// A standing is read back from the reason its reading wrote, and
		// the list it came from does not reach the code.
		"known host (tranco top 10k)":          "host-known",
		"known host (built-in list)":           "host-known",
		"registered in the last 10 days (nrd)": "host-young",
		"disposable domain (disposable list)":  "host-disposable",
		"listed host (urlhaus)":                "host-listed",
		"listed host (stevenblack)":            "host-listed",
		"plan mode":                            "plan-mode",
		"plan mode inspection":                 "plan-inspection",
		// The other read-only mode keeps codes of its own: the two share a
		// policy and a reader does something different about each, so a rate
		// that put them under one word would answer neither question.
		"read-only mode":            "read-only-mode",
		"read-only mode inspection": "read-only-inspection",
		// The refusal carries the directory it was refused for, so it is
		// matched by shape — and the path does not reach the code.
		"outside the working scope: /home/someone/secrets": "out-of-scope",
		"rm -rf / looked really safe!":                     "other",
		"":                                                 "other",
	}
	for raw, want := range cases {
		if got := ReasonCode(raw); got != want {
			t.Errorf("ReasonCode(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestAskReason(t *testing.T) {
	for _, c := range []struct {
		name string
		act  permission.Action
		want string
	}{
		{"safety wins", permission.Action{Kind: permission.ActionCommand, SafetyFlagged: true}, "safety"},
		{"scope-sensitive", permission.Action{Kind: permission.ActionEdit, ScopeSensitive: true}, "scope-sensitive"},
		// The paths are what put the call out of scope and none of them
		// reaches the code.
		{"out of scope", permission.Action{Kind: permission.ActionEdit, OutOfScope: []string{"/etc"}}, "out-of-scope"},
		{"nothing flagged", permission.Action{Kind: permission.ActionEdit}, "policy"},
	} {
		if got := AskReason(c.act); got != c.want {
			t.Errorf("%s: AskReason = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestClassFromResult(t *testing.T) {
	cases := map[string]string{
		"data":              "",
		"No matches found.": ClassEmpty,
		"error: open x: no such file or directory": ClassNotFound,
		"error: the user declined this tool call":  ClassDeclined,
		"error: this session is in plan mode":      ClassPlanMode,
		"error: this session is in read-only mode": ClassReadOnlyMode,
		"error: this path is outside the session":  ClassOutOfScope,
		"error: cancelled by user":                 ClassCancelled,
		"error: open x: permission denied":         ClassDeclined,
		"error: context deadline exceeded":         ClassTimeout,
		"error: unknown tool frobnicate":           ClassUnknown,
		"error: invalid arguments: missing 'path'": ClassBadArgs,
		"error: boom": ClassOther,
	}
	for in, want := range cases {
		if got := ClassFromResult(in); got != want {
			t.Errorf("ClassFromResult(%q) = %q, want %q", in, got, want)
		}
	}
}

// A command that never ran is filed under the prerequisite that failed, and
// under nothing else: the operating system's words for a missing directory or
// a refused spawn are the same words the keyword ladder reads as a stale path
// or a declined call, so a run of harness failures would otherwise be spread
// across three classes that each mean something different.
func TestClassFromResult_HarnessFailures(t *testing.T) {
	cases := []struct {
		prereq tools.ExecPrereq
		detail string
		want   string
	}{
		{tools.PrereqWorkingDir, "/tmp/gone — chdir /tmp/gone: no such file or directory", ClassHarnessWorkingDir},
		{tools.PrereqShell, "fork/exec /bin/zsh: no such file or directory", ClassHarnessShell},
		{tools.PrereqContainment, "fork/exec /usr/bin/bwrap: no such file or directory", ClassHarnessContainment},
		{tools.PrereqPermission, "fork/exec /opt/tool: permission denied", ClassHarnessPermission},
		{tools.PrereqSpawn, "fork/exec /bin/sh: resource temporarily unavailable", ClassHarnessSpawn},
	}
	for _, tc := range cases {
		result := tools.FormatExecResult(tools.ExecResult{
			Output:   tools.ExecPrereqReport(tc.prereq, tc.detail),
			ExitCode: -1,
			Outcome:  tools.ExecDidNotStart,
			Prereq:   tc.prereq,
		})
		if got := ClassFromResult(result); got != tc.want {
			t.Errorf("ClassFromResult(%q) = %q, want %q", result, got, tc.want)
		}
	}
	// A shell that ran and could not find the program is the model's picture
	// of the machine being wrong, not the machine.
	ran := tools.FormatExecResult(tools.ExecResult{
		Output:   "sh: frobnicate: command not found",
		ExitCode: 127,
		Outcome:  tools.ExecExited,
	})
	if got := ClassFromResult(ran); got != ClassNotFound {
		t.Errorf("ClassFromResult(%q) = %q, want %q", ran, got, ClassNotFound)
	}
	// A command whose ending nobody read is neither: it ran, so it is not a
	// harness failure, and the wait's own words ("no such file", "timeout")
	// are not what went wrong with it.
	unread := tools.FormatExecResult(tools.ExecResult{
		Output:   "partial\nwait: read |0: no such file or directory",
		ExitCode: -1,
		Outcome:  tools.ExecDidNotComplete,
	})
	if got := ClassFromResult(unread); got != ClassDidNotComplete {
		t.Errorf("ClassFromResult(%q) = %q, want %q", unread, got, ClassDidNotComplete)
	}
}

// A command refused because it must be contained and nothing can contain it
// is the harness stopping it, whoever required the containment: it is filed
// by the clause every such refusal carries on its first line, ahead of the
// host's reason beside it, whose "not found" the ladder would read as a stale
// path. The clause further down a result is somebody's output, not a refusal.
// See docs/capabilities/containment.md#containment-can-be-required.
func TestClassFromResult_ContainmentRefusal(t *testing.T) {
	for _, in := range []string{
		"error: this session requires " + ContainmentRequired + ": bubblewrap (bwrap) not found on PATH\n  install bubblewrap",
		"error: a writer's commands require " + ContainmentRequired + ": no containment mechanism for windows",
	} {
		if got := ClassFromResult(in); got != ClassHarnessContainment {
			t.Errorf("ClassFromResult(%q) = %q, want %q", in, got, ClassHarnessContainment)
		}
	}
	printed := "error: command exited with status 1\noutput:\nshhh said: " + ContainmentRequired
	if got := ClassFromResult(printed); got != ClassOther {
		t.Errorf("ClassFromResult(%q) = %q, want %q", printed, got, ClassOther)
	}
}

// ToolOutcome is the one call a surface makes to report a result, so it has
// to agree with the two functions it is made of on every shape of result.
func TestToolOutcome(t *testing.T) {
	for _, c := range []struct {
		result  string
		outcome string
		class   string
	}{
		{"data", OutcomeOK, ""},
		{"No matches found.", OutcomeOK, ClassEmpty},
		{"error: open x: no such file or directory", OutcomeError, ClassNotFound},
	} {
		outcome, class := ToolOutcome(c.result)
		if outcome != c.outcome || class != c.class {
			t.Errorf("ToolOutcome(%q) = (%q, %q), want (%q, %q)",
				c.result, outcome, class, c.outcome, c.class)
		}
	}
}

// The dashboard counts signal events by their qualifier, so a trim's
// qualifier has to be something two trims can share. Two sessions on windows
// an order of magnitude apart that trimmed from the same place to the same
// place are one row and one count, not two rows saying "1 time" — which is
// what a raw token figure in here would make of every trim ever recorded.
func TestTrimReason_CountsTrimsOfTheSameShapeTogether(t *testing.T) {
	small := TrimReason(3, 82, 58)
	large := TrimReason(3, 82, 58)
	if small != large {
		t.Errorf("two trims of the same shape report %q and %q", small, large)
	}
	if want := "3 82%→58%"; small != want {
		t.Errorf("TrimReason(3, 82, 58) = %q, want %q", small, want)
	}
	if shallow := TrimReason(1, 81, 79); shallow == small {
		t.Errorf("a shallow trim reports %q, the same as a deep one", shallow)
	}
}

// A compaction is one code with two qualifiers, and the qualifiers are what
// answer the question a rate over them is asked for: whether a window is
// being recovered by the mechanism or by somebody having to do it by hand. A
// trim is a different code, because it costs a cached prefix where a
// compaction costs a request and the conversation.
func TestCompactReasonsAreDistinctFromEachOtherAndFromATrim(t *testing.T) {
	if CompactAsked == CompactPressure {
		t.Fatal("a compaction somebody asked for reads as one nobody did")
	}
	if SignalCompact == SignalTrim {
		t.Fatalf("a compaction and a trim share the code %q", SignalCompact)
	}
	for _, code := range []string{SignalCompact, CompactAsked, CompactPressure} {
		if code == "" {
			t.Fatal("an empty code reads as a row nobody can explain")
		}
	}
}

// Every unattended surface reports a reading with this, so the four states
// have to keep the four spellings a stored rate is grouped by.
func TestSummaryCode(t *testing.T) {
	for _, c := range []struct {
		state reading.SummaryState
		want  string
	}{
		{reading.SummaryOnTarget, "on-target"},
		{reading.SummaryOffTarget, "off-target"},
		{reading.SummarySufficient, "sufficient"},
		{reading.SummaryUncertain, "unclear"},
		// A state nothing declared reads as unclear rather than as a fifth
		// code: the reading is what is uncertain, not the vocabulary.
		{reading.SummaryState(99), "unclear"},
	} {
		if got := SummaryCode(c.state); got != c.want {
			t.Errorf("SummaryCode(%v) = %q, want %q", c.state, got, c.want)
		}
	}
}

func TestGateVerdict(t *testing.T) {
	cases := map[quality.Verdict]string{
		quality.VerdictPass:      GatePass,
		quality.VerdictFail:      GateFail,
		quality.VerdictBlocked:   GateBlocked,
		quality.VerdictCancelled: GateCancelled,
		// A verdict this build has no word for is unknown, never a pass:
		// the record must not learn to read a fifth verdict as success.
		quality.Verdict("flaky"): GateUnknown,
		quality.Verdict(""):      GateUnknown,
	}
	for v, want := range cases {
		if got := GateVerdict(v); got != want {
			t.Errorf("GateVerdict(%q) = %q, want %q", v, got, want)
		}
	}
}

// An observer that takes no gate verdicts hands the runner nothing to call,
// so a surface can wire the hook without asking whether it is recording.
func TestGateHook_NilObserverTakesNoHook(t *testing.T) {
	if GateHook(Observer{}) != nil {
		t.Fatal("an observer with no Gate must produce no hook")
	}
}

func TestGateHook_CarriesSuiteAndVerdict(t *testing.T) {
	var suite, verdict string
	hook := GateHook(Observer{Gate: func(s, v string) { suite, verdict = s, v }})
	if hook == nil {
		t.Fatal("expected a hook")
	}
	hook("lint", quality.VerdictFail)
	if suite != "lint" || verdict != GateFail {
		t.Fatalf("hook recorded %q/%q, want lint/%s", suite, verdict, GateFail)
	}
	// The runner sends no name for a suite that resolved against nothing,
	// and what reaches the record is a code rather than a blank.
	hook("", quality.VerdictBlocked)
	if suite != GateSuiteUnknown || verdict != GateBlocked {
		t.Fatalf("hook recorded %q/%q, want %s/%s", suite, verdict, GateSuiteUnknown, GateBlocked)
	}
}

func TestSearchHook_NilObserverTakesNoHook(t *testing.T) {
	if SearchHook(Observer{}) != nil {
		t.Fatal("an observer with no Signal must produce no hook")
	}
}

// A search reaches the record as the backend that answered it and nothing
// else — never the words, which are the person's question and stay in the
// session's own ledger. A backend this build has no word for is replaced
// rather than stored, so a setting can never choose the string.
func TestSearchHook_CarriesTheBackendAlone(t *testing.T) {
	var at Pos
	var code, reason string
	hook := SearchHook(Observer{Signal: func(p Pos, c, r string) { at, code, reason = p, c, r }})
	if hook == nil {
		t.Fatal("expected a hook")
	}
	hook(SearchSearXNG)
	if code != SignalSearch || reason != SearchSearXNG {
		t.Fatalf("hook recorded %q/%q, want %s/%s", code, reason, SignalSearch, SearchSearXNG)
	}
	if at != (Pos{}) {
		t.Fatalf("a toolset holds no position, got %+v", at)
	}
	hook("kagi")
	if reason != SearchOther {
		t.Fatalf("an unnamed backend recorded as %q, want %s", reason, SearchOther)
	}
	if got := SearchBackend(SearchBrave); got != SearchBrave {
		t.Fatalf("SearchBackend(%q) = %q", SearchBrave, got)
	}
}

// The session's outcome is the last turn's, read into the vocabulary the row
// is kept in.
func TestSessionOutcome(t *testing.T) {
	cases := map[string]string{
		TurnDone:      SessionCompleted,
		TurnCancelled: SessionInterrupted,
		TurnFailed:    SessionError,
		// Both ways a turn breaks close the session the same way. What to do
		// about them differs and neither of them is the work getting done.
		TurnRejected:   SessionError,
		TurnCostCapped: SessionError,
		// A cap is a pause, not a close: a sub-agent's supervisor grants
		// itself more rounds and runs on, so reading one as an abandonment
		// would libel every child that stopped to take stock.
		TurnCapPaused: "",
		// Nothing to read leaves the standing outcome alone rather than
		// overwriting it with a guess.
		"":         "",
		"whatever": "",
	}
	for turn, want := range cases {
		if got := SessionOutcome(turn); got != want {
			t.Errorf("SessionOutcome(%q) = %q, want %q", turn, got, want)
		}
	}
}

// unknown is never written by anything. It is how an absent outcome reads,
// which is a fact about the record rather than about the work, and a mapping
// that produced it would make the two indistinguishable.
func TestSessionOutcome_NeverWritesUnknown(t *testing.T) {
	for _, turn := range []string{TurnDone, TurnCancelled, TurnFailed, TurnRejected, TurnCostCapped, TurnCapPaused, "", "surprise"} {
		if SessionOutcome(turn) == SessionUnknown {
			t.Errorf("SessionOutcome(%q) produced %q", turn, SessionUnknown)
		}
		// Abandonment is a reading of how the session left, which no turn
		// is in a position to take.
		if SessionOutcome(turn) == SessionAbandoned {
			t.Errorf("SessionOutcome(%q) produced %q", turn, SessionAbandoned)
		}
	}
}

// A tool on both lists would be looking and the end of looking at once: the
// call that stops the count would also be counted by it, and which of the
// two won would depend on the order a query happened to test them in.
func TestToolNames_NothingIsBothLookingAndWriting(t *testing.T) {
	writes := map[string]bool{}
	for _, w := range record.WriteToolNames() {
		writes[w] = true
	}
	for _, s := range record.SearchToolNames() {
		if writes[s] {
			t.Errorf("%q is counted as looking and as writing", s)
		}
	}
	// The lists are what a query names in SQL, so an empty one would quietly
	// turn the reading into a count of nothing.
	if len(writes) == 0 || len(record.SearchToolNames()) == 0 {
		t.Fatal("a tool list is empty")
	}
}

// The structured-data and database readers are reads: a session that moved
// from reading a lockfile whole to querying it has not stopped looking.
func TestToolNames_TheDataReadersAreLooking(t *testing.T) {
	looking := map[string]bool{}
	for _, s := range record.SearchToolNames() {
		looking[s] = true
	}
	for _, name := range []string{"query", "sqlite"} {
		if !looking[name] {
			t.Errorf("%q is not counted as looking", name)
		}
	}
}

// The caller gets a copy: the lists are named by a query on every call, and
// one that came back as the package's own slice could be sorted or appended
// to under it.
func TestToolNames_AreNotThePackagesOwnSlice(t *testing.T) {
	got := record.SearchToolNames()
	if len(got) == 0 {
		t.Fatal("no search tools")
	}
	first := got[0]
	got[0] = "clobbered"
	if record.SearchToolNames()[0] != first {
		t.Fatal("a caller can rewrite the record's vocabulary")
	}
}
