package components

// Golden-file render tests for the component catalog. The tests
// beside this one assert substrings, which is why a column that drifted by
// one cell has always been invisible to them; these capture the whole render
// at each of the width breakpoints, in colour and in mono, so drift is a
// failing test instead of something spotted three commits later.
//
// Regenerate after an intended change:
//
//	go test ./internal/ui/components ./internal/ui/chat -update-golden

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/rfizzle/shhh/internal/diff"
	"github.com/rfizzle/shhh/internal/ui/golden"
	"github.com/rfizzle/shhh/internal/ui/keys"
	"github.com/rfizzle/shhh/internal/ui/raster"
)

func TestMain(m *testing.M) {
	verdict := AuditEscGlosses()
	code := golden.Run(m)
	if bad := verdict(); len(bad) > 0 && code == 0 {
		fmt.Fprintf(os.Stderr, "esc glosses off the closed list (docs/interface/principles.md#esc-is-always-the-safe-answer): %q\n", bad)
		code = 1
	}
	os.Exit(code)
}

// reviewTurnOffer is what a selected changed-files row leads with: enter
// opens the turn's review, and it is spelled the same from either door.
func reviewTurnOffer() TurnKey {
	k := keys.Bracket(keys.Reading.Expand)
	return TurnKey{Key: k, Chord: k, Label: "review turn"}
}

// commitTurnOffer is the handover drawn on a selected changed-files row,
// which opens the commit card there.
func commitTurnOffer() TurnKey {
	k := keys.Bracket(keys.Draft.Answer)
	return TurnKey{Key: k, Chord: k, Label: "commit"}
}

// rowOffer is a transcript row's offer built the way the session builds one:
// the letter reading mode answers with its cursor on the row, which the
// handover makes live from the prompt. A capture that spelled it by hand
// would go on drawing a letter the register had moved.
func rowOffer(b keys.Binding, label string) TurnKey {
	return TurnKey{Key: keys.Bracket(b), Label: label}
}

// goldenWidths are the width breakpoints the four-width set docs/interface/README.md
// names as the design record: minimal, folded, one-pane-with-vitals,
// and the two-pane split. Every surface is captured at all four so the drop
// order and the folding are covered rather than assumed.
var goldenWidths = []int{60, 80, 110, 130}

// captureGolden renders one surface at every width, in both palettes, and
// compares each against its checked-in file. panels is called per width
// because most of these surfaces lay themselves out differently as the
// terminal narrows — that is the whole point of capturing them.
func captureGolden(t *testing.T, name, surface string, widths []int, panels func(width int) []golden.Panel) {
	t.Helper()
	withColorProfile(t, colorprofile.ANSI256)
	for _, mono := range []bool{false, true} {
		label := "color"
		if mono {
			label = "mono"
		}
		t.Run(label, func(t *testing.T) {
			was := Mono()
			SetMono(mono)
			t.Cleanup(func() { SetMono(was) })
			for _, width := range widths {
				golden.Assert(t, widthName(name, width), golden.Case{
					Surface: surface,
					Width:   width,
					Mono:    mono,
					Panels:  panels(width),
				})
			}
		})
	}
}

// captureBoundedGolden is captureGolden for a surface that promises to fit
// its pane: every rendered line is measured against the width before it is
// captured, so a row that ran past the right edge fails the test rather than
// being written into the file it is checked against.
func captureBoundedGolden(t *testing.T, name, surface string, widths []int, panels func(width int) []golden.Panel) {
	t.Helper()
	captureGolden(t, name, surface, widths, func(width int) []golden.Panel {
		ps := panels(width)
		golden.Within(t, surface, width, ps)
		return ps
	})
}

// widthName suffixes a golden with the width it was taken at, so the four
// captures of a surface sort together in the directory listing.
func widthName(name string, width int) string {
	return name + ".w" + strconv.Itoa(width)
}

// goldenHunks is the fixture edit every diff surface renders: one hunk with a
// deletion, two additions and surrounding context, long enough that the
// full-screen mode has something to scroll and short enough to read in a
// diff.
func goldenHunks() []diff.Hunk {
	return []diff.Hunk{{
		OldStart: 138, OldCount: 6, NewStart: 138, NewCount: 7,
		Lines: []diff.Line{
			{Kind: diff.Context, Text: "\tfor round := 0; ; round++ {", OldNo: 138, NewNo: 138},
			{Kind: diff.Context, Text: "\t\tif round >= a.maxRounds {", OldNo: 139, NewNo: 139},
			{Kind: diff.Del, Text: "\t\t\treturn results, nil", OldNo: 140},
			{Kind: diff.Add, Text: "\t\t\treturn results, ErrRoundLimit", NewNo: 140},
			{Kind: diff.Add, Text: "\t\t}", NewNo: 141},
			{Kind: diff.Context, Text: "\t\t}", OldNo: 141, NewNo: 142},
			{Kind: diff.Context, Text: "\t}", OldNo: 142, NewNo: 143},
		},
	}}
}

// TestGolden_ActivityRows captures every activity row kind and state on one
// sheet. Everything but the state is held constant, so the file
// reads as a table of what each state contributes.
func TestGolden_ActivityRows(t *testing.T) {
	captureBoundedGolden(t, "activity-rows", "activity row grammar", goldenWidths, func(width int) []golden.Panel {
		row := func(mut func(*ActivityRow)) string {
			r := ActivityRow{Kind: ActivityTool, Verb: "read", Target: "internal/agent/loop.go"}
			mut(&r)
			return r.View(width)
		}
		return []golden.Panel{
			{Label: "kind · tool (read-only, no rail)", View: row(func(r *ActivityRow) {
				r.Counts, r.Duration = "218 lines", "0.6s"
			})},
			{Label: "kind · search, its place behind its pattern", View: row(func(r *ActivityRow) {
				r.Verb, r.Target, r.Scope = "search", "ErrRoundLimit ./internal", "./internal"
				r.Counts, r.Duration = "6 matches · 4 files", "0.3s"
			})},
			{Label: "kind · command", View: row(func(r *ActivityRow) {
				r.Kind, r.Verb, r.Target = ActivityCommand, "run", "go test ./internal/agent/..."
				r.Outcome, r.Duration = OutcomeExit(0), "12.4s"
			})},
			// Four rows whose call has no path to be about. The target is
			// still the subject and never the tool's own name: the suite the
			// gate ran and how much of one it is, the command a history read
			// stands for, and — where the arguments named nothing at all —
			// the fact that they named nothing.
			{Label: "target · the gate's suite, and how many checks it is", View: row(func(r *ActivityRow) {
				r.Kind, r.Verb, r.Target = ActivityCommand, "run", "quality gate · default · 5 checks"
				r.Counts, r.Duration = "43 lines", "112s"
			})},
			// The duration is a field and not a suffix, so the column in
			// front of it is reserved: one that fills its six columns still
			// reads apart from the count beside it.
			{Label: "duration · one that fills the field keeps its gap", View: row(func(r *ActivityRow) {
				r.Kind, r.Verb, r.Target = ActivityCommand, "run", "quality gate · default · 5 checks"
				r.Counts, r.Duration = "43 lines", "1m 52s"
			})},
			{Label: "target · a history read is the command it stands for", View: row(func(r *ActivityRow) {
				r.Verb, r.Target = "read", "git status"
				r.Counts, r.Duration = "14 lines", "0.2s"
			})},
			{Label: "target · and the side it was pointed at", View: row(func(r *ActivityRow) {
				r.Verb, r.Target = "read", "git diff HEAD"
				r.Counts, r.Duration = "212 lines", "0.4s"
			})},
			{Label: "target · a refusal that came before the call had a subject", View: row(func(r *ActivityRow) {
				r.Kind, r.Verb, r.Target = ActivityEdit, "edit", "(no path)"
				r.State, r.Outcome, r.Duration = ActivityDenied, OutcomeSkipped, NoDuration
				r.Allowed, r.Expanded = "invalid arguments", true
				// Already wrapped to the detail width by the caller: the
				// sentence the model was given is prose, and the row clips.
				r.Detail = []string{
					"error: invalid arguments: path is required",
				}
			})},
			{Label: "kind · edit", View: row(func(r *ActivityRow) {
				r.Kind, r.Verb = ActivityEdit, "edit"
				r.Counts, r.Allowed, r.Duration = "+12 −4 · 2 hunks", ApprovedBy("you"), "1.1s"
			})},
			{Label: "kind · sub-agent", View: row(func(r *ActivityRow) {
				r.Kind, r.Verb, r.Target = ActivitySubagent, "agent", "writer-1 · docs/loop.md"
				r.Outcome, r.Duration = OutcomeOK, "48.0s"
			})},
			{Label: "kind · report page", View: row(func(r *ActivityRow) {
				r.Kind, r.Verb, r.Target = ActivityReport, "report", "suite timing breakdown"
				r.Outcome, r.Duration = "→ http://127.0.0.1:52104/r/rp-8f3a11c04b2d9e61", "0.8s"
			})},
			{Label: "kind · think, folded", View: row(func(r *ActivityRow) {
				r.Kind, r.Verb, r.Target = activityThink, "think", ""
				r.Counts = "42 lines"
			})},
			{Label: "kind · think, opened to its tail", View: row(func(r *ActivityRow) {
				r.Kind, r.Verb, r.Target = activityThink, "think", ""
				r.Counts, r.Expanded = "42 lines", true
				// Already wrapped to the detail width by the caller: this
				// body is prose, and the row would clip it.
				r.Detail = []string{
					"So the second one is cheaper: it reuses",
					"the row the transcript already draws.",
				}
			})},
			{Label: "state · queued", View: row(func(r *ActivityRow) {
				r.State, r.Outcome, r.Duration = ActivityQueued, OutcomeQueued, NoDuration
			})},
			{Label: "state · running with live tail", View: row(func(r *ActivityRow) {
				r.Kind, r.Verb, r.Target = ActivityCommand, "run", "go build ./cmd/shhh"
				r.State, r.Outcome = ActivityRunning, OutcomeRunning
				r.Tail = "internal/ui/chat/model.go:1660:1: too many arguments"
			})},
			{Label: "state · classifier checking", View: row(func(r *ActivityRow) {
				r.State, r.Outcome = ActivityChecking, outcomeChecking
			})},
			{Label: "state · failed, expanded", View: row(func(r *ActivityRow) {
				r.Kind, r.Verb, r.Target = ActivityCommand, "run", "go test ./internal/agent/..."
				r.State, r.Outcome, r.Duration = ActivityFailed, OutcomeExit(1), "21.4s"
				r.Expanded = true
				r.Detail = []string{"--- FAIL: TestRoundLimit (0.00s)", "    loop_test.go:88: want ErrRoundLimit, got nil"}
			})},
			{Label: "output · a program's own colours, re-painted", View: row(func(r *ActivityRow) {
				r.Kind, r.Verb, r.Target = ActivityCommand, "run", "go test ./internal/agent/..."
				r.State, r.Outcome, r.Duration = ActivityFailed, OutcomeExit(1), "21.4s"
				r.Expanded = true
				// A detail body as a program actually writes one: a colour
				// the terminal's theme owns, an erase and a cursor move, and
				// a progress line that rewrote itself. Read the layout block
				// for what survives and the ansi block for what it is
				// painted in.
				r.Detail = []string{
					"--- \x1b[31mFAIL\x1b[0m: \x1b[1mTestRoundLimit\x1b[0m (0.00s)",
					"\x1b[2K\x1b[1Gbuilding 40%\rbuilding 100%",
				}
			})},
			{Label: "output · a colour outside the palette, folded onto it", View: row(func(r *ActivityRow) {
				r.Kind, r.Verb, r.Target = ActivityCommand, "run", "npm run lint"
				r.State, r.Outcome, r.Duration = ActivityFailed, OutcomeExit(1), "3.9s"
				r.Expanded = true
				// The other half of what a program can name: an indexed
				// colour off the cube, a truecolor triple, a grey off the
				// ramp and a run of reverse video — none of them a colour
				// the palette issued. The layout block says the text came
				// through; the ansi block is where this row reads, because
				// what it claims is that every run came back a token.
				r.Detail = []string{
					"\x1b[38;5;208mwarn\x1b[0m  \x1b[38;2;122;19;219mno-unused-vars\x1b[0m  src/app.ts",
					"\x1b[7m 3 problems \x1b[0m \x1b[38;5;250m1 error, 2 warnings\x1b[0m",
				}
			})},
			{Label: "output · bounded, the cap counts what it swallowed", View: row(func(r *ActivityRow) {
				r.Kind, r.Verb, r.Target = ActivityCommand, "run", "go vet ./..."
				r.State, r.Outcome, r.Duration = ActivityFailed, OutcomeExit(1), "8.0s"
				r.Expanded, r.MaxDetail = true, 4
				r.Detail = []string{
					"internal/agent/loop.go:88: unreachable code",
					"internal/agent/loop.go:104: result of append not used",
					"internal/agent/title.go:31: self-assignment",
					"internal/ui/chat/model.go:19: unused import",
					"internal/ui/chat/turn.go:52: shadowed err",
					"internal/ui/chat/spin.go:12: unreachable code",
				}
			})},
			// Three endings a command can have that are not an exit status,
			// and three words, because no program returns -1. The reader's
			// own cancel is as quiet as their refusal; the other two are
			// breaks, and the number that qualifies each is the account.
			{Label: "state · stopped by you", View: row(func(r *ActivityRow) {
				r.Kind, r.Verb, r.Target = ActivityCommand, "run", "for i in 1 2 3 4; do echo round $i; sleep 1; done"
				r.State, r.Outcome, r.Duration = ActivityDenied, OutcomeCancelled, "3.7s"
			})},
			{Label: "state · killed from outside", View: row(func(r *ActivityRow) {
				r.Kind, r.Verb, r.Target = ActivityCommand, "run", "go build ./..."
				r.State, r.Outcome = ActivityFailed, OutcomeKilled
				r.Allowed, r.Duration = SignalAccount(9), "41s"
			})},
			{Label: "state · timed out at the ceiling", View: row(func(r *ActivityRow) {
				r.Kind, r.Verb, r.Target = ActivityCommand, "run", "npm run watch"
				r.State, r.Outcome = ActivityFailed, OutcomeTimedOut
				r.Allowed, r.Duration = "30s", "30s"
			})},
			{Label: "state · denied by you", View: row(func(r *ActivityRow) {
				r.Kind, r.Verb, r.Target = ActivityCommand, "run", "rm -rf ./build"
				r.State, r.Outcome, r.Duration = ActivityDenied, OutcomeBy(OutcomeDenied, "you"), NoDuration
			})},
			// Two denials, two words: yours above, a rule's here. The rule
			// that said it — and what its judgement cost, where a classifier
			// made it — is the account beside the word.
			{Label: "state · blocked by a rule", View: row(func(r *ActivityRow) {
				r.Kind, r.Verb, r.Target = ActivityCommand, "run", "rm -rf ./build"
				r.State, r.ByRule = ActivityDenied, true
				r.Outcome, r.Allowed, r.Duration = OutcomeBlocked, "plan mode", NoDuration
				r.Keys = "/mode why"
			})},
			{Label: "state · blocked by the classifier", View: row(func(r *ActivityRow) {
				r.Kind, r.Verb, r.Target = ActivityCommand, "run", "rm -rf ./build"
				r.State, r.ByRule = ActivityDenied, true
				r.Outcome, r.Allowed, r.Duration = OutcomeBlocked, "classifier 2.1s", NoDuration
				r.Keys = "/mode why"
			})},
			// What allowed the call is the account, not the outcome: it is
			// dim beside what the call found, and it is the one part of the
			// field a narrow row gives up.
			{Label: "state · auto-allowed", View: row(func(r *ActivityRow) {
				r.Allowed, r.Counts, r.Duration = OutcomeBy(OutcomeAutoAllowed, "read-only"), "218 lines", "0.6s"
			})},
			// The other half of that split, on the row that carries all
			// three parts of the field at once: what the call did, what it
			// counted, and who answered the card. The counts stand between
			// the act and the decision about it, which is the order every
			// row states them in.
			{Label: "state · approved at the card, by you", View: row(func(r *ActivityRow) {
				r.Kind, r.Verb, r.Target = ActivityCommand, "run", "go test ./internal/agent/..."
				r.Outcome, r.Counts = OutcomeOK, "1 line"
				r.Allowed, r.Duration = ApprovedBy("you"), "12.4s"
			})},
			{Label: "focus · selected", View: row(func(r *ActivityRow) {
				r.selected, r.Counts, r.Duration = true, "218 lines", "0.6s"
			})},
			{Label: "overflow · target clips, outcome does not", View: row(func(r *ActivityRow) {
				r.Kind, r.Verb = ActivityEdit, "edit"
				r.Target = "internal/ui/components/a/very/deeply/nested/path/activityrow.go"
				r.Counts, r.Duration = "+128 −64 · 9 hunks", "3.2s"
			})},
		}
	})
}

// TestGolden_ApprovalCard captures the decision surface's variants: the
// command card plain and flagged, the edit card carrying its diff, and the
// generic card.
// TestGolden_TurnClose captures the rows a turn ends with: the
// three-row close, the one-row close of a turn that only read, the close of
// a turn whose command wrote nothing, and the two ways a turn can stop early.
func TestGolden_TurnClose(t *testing.T) {
	captureGolden(t, "turn-close", "turn close rows", goldenWidths, func(width int) []golden.Panel {
		closed := func(mut func(*TurnClose)) string {
			c := TurnClose{
				Steps: 4, Tools: 18, Elapsed: "1m 04s", Spend: "$0.14", Note: "round 7 of 25",
				Changes: &TurnChanges{
					Files: 3, Added: 30, Removed: 4,
					// Review or keep, as the selected row draws them; taking
					// it back is a command the note names where it fits.
					Keys: []TurnKey{reviewTurnOffer(), commitTurnOffer()},
					Note: "all tracked in git",
					Back: "/undo 3 takes it back",
				},
				Checks: &TurnChecks{Label: "go test ./internal/agent/...", Counts: "41 packages · 12.8s"},
			}
			mut(&c)
			return c.View(width)
		}
		return []golden.Panel{
			{Label: "done · changed · checked", View: closed(func(c *TurnClose) {})},
			{Label: "done · checks failing", View: closed(func(c *TurnClose) { c.Checks.Failed = true })},
			{Label: "done · reads only", View: closed(func(c *TurnClose) {
				c.Changes, c.Checks = nil, nil
			})},
			// A command is assumed to write, so a turn that ran one and
			// changed no file answers that where the files would be, with
			// nothing to offer.
			{Label: "done · a command that wrote nothing", View: closed(func(c *TurnClose) {
				c.Changes, c.Checks, c.WroteNothing = nil, nil, true
			})},
			{Label: "done · files only", View: closed(func(c *TurnClose) {
				c.Checks = nil
			})},
			{Label: "cancelled · reports what it changed before stopping", View: closed(func(c *TurnClose) {
				c.State, c.Checks = TurnCancelled, nil
				c.Steps, c.Tools, c.Elapsed = 2, 5, "8.1s"
			})},
			{Label: "failed · the stream broke", View: closed(func(c *TurnClose) {
				c.State, c.Changes, c.Checks = TurnFailed, nil, nil
				c.Steps, c.Tools, c.Elapsed, c.Spend = 1, 2, "3.4s", "~1.2k tok"
			})},
			{Label: "unpriced · tokens, never a made-up zero", View: closed(func(c *TurnClose) {
				c.Spend, c.Changes, c.Checks = "~48.1k tok", nil, nil
			})},
			// The changeset row beside a live draft, under the pointer. Both
			// of its offers are chords — enter and the handover — so neither
			// is a letter of the sentence being typed, and both stay live.
			{Label: "keys waiting · beside a live draft, the row's offers are chords", View: closed(func(c *TurnClose) {
				c.KeysWaiting, c.Handover = true, "ctrl+o"
			})},
			// A turn that committed: the receipt is a row of its own, the
			// undo sentence rides beside it, and the changed-files row loses
			// the commit, which has been spent, and the /undo in its note,
			// because the honest way to take a commit back is `git revert`.
			{Label: "committed · the receipt, and what undo does not reach", View: closed(func(c *TurnClose) {
				c.Commit = &TurnCommit{Receipt: "committed 3 files as a41f2c9 on master"}
				c.Changes.Keys = []TurnKey{reviewTurnOffer()}
				c.Changes.Back = ""
			})},
			// What the turn's delegates left in the shared notebook, and
			// what is still waiting unread on the screen that holds it. No
			// rail and no glyph: nothing here changed the machine.
			{Label: "notes · what the fan-out wrote, and what is unread", View: closed(func(c *TurnClose) {
				c.Notes = "2 notes from writer-1, researcher-2 · 3 unread"
			})},
			// The checks row's note names the command that runs the suite
			// again, present only where there is a suite to run again.
			{Label: "checks · the suite can be run again", View: closed(func(c *TurnClose) {
				c.Checks = &TurnChecks{
					Label: "quality gate default", Counts: "4/4 checks · 12.8s",
					Again: "/gate run default",
				}
			})},
			// The two states a turn's verification can close in. A pass over
			// the tree it ran against answers the attempts before it, and the
			// row says how many rather than swallowing them; a failure
			// nothing answered is the turn's verdict and reads as one.
			{Label: "resolved · the suite answered the failure before it", View: closed(func(c *TurnClose) {
				c.Checks = &TurnChecks{
					Label: "quality gate default", Counts: "5/5 checks · 12.8s",
					Superseded: 1,
					Again:      "/gate run default",
				}
			})},
			{Label: "unresolved · nothing has answered the failure", View: closed(func(c *TurnClose) {
				c.Checks = &TurnChecks{
					Failed: true, Label: "go test ./internal/agent/...", Counts: "exit 1 · 4.2s",
				}
			})},
		}
	})
}

// TestGolden_CommitCard captures the card the changed-files row opens and the
// message editor behind its edit key: the proposal, what will be staged, what
// is deliberately left behind, and the two rows a reader checks before
// pressing enter — the branch this lands on and the push that never happens.
func TestGolden_CommitCard(t *testing.T) {
	captureBoundedGolden(t, "commit-card", "commit card", goldenWidths, func(width int) []golden.Panel {
		card := func(mut func(*CommitCard)) string {
			c := CommitCard{
				Message: "agent: cap rounds at the limit instead of erroring",
				Files:   3, Added: 30, Removed: 4,
				StagesNote: "exactly what this turn changed",
				Fields: []CardField{
					{Label: "leaves", Value: "your 1 uncommitted edit", Tone: ToneOpen,
						Detail: "README.md changed by you, never staged"},
					{Label: "branch", Value: "loop-refactor",
						Detail: "will be 2 ahead of origin/main"},
					{Label: "hooks", Value: "pre-commit runs",
						Detail: "a hook failure cancels the commit and changes nothing"},
					{Label: "push", Value: "no", Tone: ToneSafe,
						Detail: "shhh never pushes; the remote is yours"},
				},
			}
			mut(&c)
			return c.View(width)
		}
		return []golden.Panel{
			{Label: "the offer · five fields and four keys", View: card(func(*CommitCard) {})},
			// The project's trailer is shhh's to add, so the card draws it
			// under the subject: the message row names the whole message.
			{Label: "a trailer · added for the message, drawn under it", View: card(func(c *CommitCard) {
				c.Trailers = []string{"Co-Authored-By: Claude Fable 5.1 <noreply@anthropic.com>"}
			})},
			// Nothing of the reader's is in the way, which is the answer the
			// leaves row exists to be able to give.
			{Label: "a clean tree · nothing is being left behind", View: card(func(c *CommitCard) {
				c.Fields[0] = CardField{Label: "leaves", Value: "nothing", Tone: ToneSafe,
					Detail: "your tree holds no other uncommitted work"}
			})},
			// A checkout nobody trusts does not get to run programs as you,
			// and the card says so before the commit rather than after it.
			{Label: "two hooks skipped · the checkout is not trusted", View: card(func(c *CommitCard) {
				c.Fields[2] = CardField{Label: "hooks", Value: "pre-commit and commit-msg skipped", Tone: ToneChrome,
					Detail: "not trusted, other hooks run — /trust runs these"}
			})},
			// A pre-commit hook that exits non-zero cancels the whole thing,
			// which is what the hooks row promised it would do.
			{Label: "a hook refused · the changeset is where it was", View: card(func(c *CommitCard) {
				c.Failure = "git commit: pre-commit hook failed: gofmt -l found 2 files"
			})},
			// A file the turn wrote and the reader has edited since is
			// neither theirs nor the turn's any more, so it gets a row of
			// its own rather than being folded into either: `git add` stages
			// what is on disk, and this is the file it would be wrong about.
			{Label: "drifted · a file the turn wrote and you changed", View: card(func(c *CommitCard) {
				c.Files, c.Added, c.Removed = 2, 21, 4
				c.Fields = append(c.Fields[:1], append([]CardField{{
					Label: "drifted", Value: "1 file left out", Tone: ToneOpen,
					Detail: "internal/agent/round.go changed since the turn wrote it",
				}}, c.Fields[1:]...)...)
			})},
			// A credential shape in a line the turn adds is named after
			// the hooks, by kind, file and line and never by value, and
			// the one press past it is offered only while it stands.
			{Label: "a secret in the diff · named, and the override offered", View: card(func(c *CommitCard) {
				c.Fields = append(c.Fields[:3:3], secretsField(ToneWarn, "nothing is committed while it stands"), c.Fields[3])
				c.Override = true
			})},
			{Label: "the override taken · committing on your say", View: card(func(c *CommitCard) {
				c.Fields = append(c.Fields[:3:3], secretsField(ToneWarn, "committing on your say — it stays in history"), c.Fields[3])
				c.Running = true
			})},
			// A fixture the checkout's ignore list names is still named,
			// dim, and stops nothing.
			{Label: "an ignored fixture · drawn dim and committed", View: card(func(c *CommitCard) {
				c.Fields = append(c.Fields[:3:3], secretsField(ToneQuiet, "a fixture commit.secret_ignore names, so it is committed"), c.Fields[3])
			})},
			// Asked for and not back. The keys stay on the card and none of
			// them is live, with the state in words beside them — the same
			// grammar every other dead key row in the catalog uses.
			{Label: "asked · the keys are drawn and none is live", View: card(func(c *CommitCard) {
				c.Running = true
			})},
			{Label: "the message as a draft · the budget is the title", View: CommitMessage{
				Subject: "agent: cap rounds at the limit instead of erroring",
				Rows:    []string{"agent: cap rounds at the limit instead of erroring"},
			}.View(width)},
			{Label: "a subject past the budget · it counts on", View: CommitMessage{
				Subject: "agent: cap the number of tool rounds at the configured limit instead of returning an error",
				Rows:    []string{"agent: cap the number of tool rounds at the configured limit instead of returning an error"},
			}.View(width)},
		}
	})
}

// secretsField is the commit card's row for one GitHub token on line 12.
func secretsField(tone FieldTone, detail string) CardField {
	return CardField{Label: "secrets", Value: "1 github token · config/dev.env:12", Tone: tone, Detail: detail}
}

// TestGolden_TurnStatus captures the running turn's status line: the five
// phases, the elapsed ticking, the collapse ladder, and the three ways it
// resolves. The line states no account and names no call, so what is left of
// it fits the narrowest terminal the frame draws on and the capture widths
// shed nothing from it. What still narrows it is the slot — what is left of
// the top rail after the identity — so the one rung the live line has left is
// captured at a slot width instead, the same at every terminal width.
func TestGolden_TurnStatus(t *testing.T) {
	captureGolden(t, "turn-status", "running turn status", goldenWidths, func(width int) []golden.Panel {
		live := func(mut func(*TurnStatus)) string {
			s := TurnStatus{Phase: PhaseActing, Elapsed: "12.4s"}
			mut(&s)
			return s.View(width)
		}
		done := func(mut func(*TurnStatus)) string {
			s := TurnStatus{Done: true}
			mut(&s)
			return s.View(width)
		}
		slot := func(cols int) string {
			return TurnStatus{Phase: PhaseActing, Elapsed: "12.4s"}.View(cols)
		}
		return []golden.Panel{
			{Label: "phase · thinking", View: live(func(s *TurnStatus) {
				s.Phase, s.Elapsed = PhaseThinking, "4.2s"
			})},
			{Label: "phase · deciding", View: live(func(s *TurnStatus) {
				s.Phase, s.Elapsed = PhaseDeciding, "0.8s"
			})},
			// The acting phase names no call: the command is the feed's
			// live row, and this slot is a fraction of that width
			// (docs/interface/surfaces.md#the-input-frame).
			{Label: "phase · acting, and it names no call", View: live(func(s *TurnStatus) {})},
			{Label: "phase · streaming", View: live(func(s *TurnStatus) {
				s.Phase = PhaseStreaming
			})},
			{Label: "slot · elapsed goes, leaving the phase", View: slot(12)},
			// A wait on the model: its own clock, labelled, and what has
			// arrived (docs/interface/surfaces.md#the-input-frame).
			{Label: "waiting · nothing arrived", View: live(func(s *TurnStatus) {
				s.Phase, s.Elapsed, s.Wait = PhaseWaiting, "1m 02s",
					ModelWait{Since: "14s", Stretch: "silent", Heard: "nothing arrived"}
			})},
			{Label: "waiting · keepalives only", View: live(func(s *TurnStatus) {
				s.Phase, s.Elapsed, s.Wait = PhaseWaiting, "1m 36s",
					ModelWait{Since: "48s", Stretch: "quiet", Heard: "keepalives only, last 3s ago"}
			})},
			{Label: "thinking · reasoning arriving", View: live(func(s *TurnStatus) {
				s.Phase, s.Elapsed, s.Wait = PhaseThinking, "1m 36s",
					ModelWait{Since: "48s", Stretch: "38 reasoning events", Heard: "last 0.4s ago"}
			})},
			{Label: "waiting · a retry coming", View: live(func(s *TurnStatus) {
				s.Phase, s.Elapsed, s.Wait = PhaseWaiting, "2m 36s",
					ModelWait{Since: "1m 48s", Stretch: "silent", RetryIn: "12s"}
			})},
			// The ladder: the turn's clock goes first, then what arrived;
			// the word, the model's clock and the stretch word are the floor.
			{Label: "slot · a wait sheds the turn, then what arrived", View: strings.Join([]string{
				TurnStatus{Phase: PhaseWaiting, Elapsed: "1m 36s",
					Wait: ModelWait{Since: "48s", Stretch: "quiet", Heard: "keepalives only, last 3s ago"}}.View(64),
				TurnStatus{Phase: PhaseWaiting, Elapsed: "1m 36s",
					Wait: ModelWait{Since: "48s", Stretch: "quiet", Heard: "keepalives only, last 3s ago"}}.View(40),
			}, "\n")},
			// The resolved line is the outcome alone: the span, the tools and
			// the bill are the row the turn left in the transcript
			// (docs/interface/surfaces.md#the-input-frame).
			{Label: "resolved · done, and the account is the close row's", View: done(func(s *TurnStatus) {})},
			{Label: "resolved · cancelled", View: done(func(s *TurnStatus) {
				s.Outcome = TurnCancelled
			})},
			{Label: "resolved · failed", View: done(func(s *TurnStatus) {
				s.Outcome = TurnFailed
			})},
		}
	})
}

// TestGolden_Anim captures the working label's motion: the
// entrance frame by frame, and one whole pass of the sweep with its rest
// either side. It is captured at one width because the label does not reflow
// — a cell that has not arrived is a mark of the same width, and the sweep
// changes only colour — so a second width would be the same render again; the
// widths that matter to this line are the drop ladder's, and those are
// turn-status's.
func TestGolden_Anim(t *testing.T) {
	captureGolden(t, "anim", "the working label in motion", []int{80}, func(width int) []golden.Panel {
		status := func(frame, arriving int) TurnStatus {
			return TurnStatus{Frame: frame, Arriving: arriving,
				Phase: PhaseActing, Elapsed: "0.4s"}
		}
		// Each panel is one frame per row, oldest first, so the whole
		// animation is legible as a block instead of one still at a time.
		stack := func(rows ...string) string { return strings.Join(rows, "\n") }
		var entrance []string
		for arriving := animBirthSteps; arriving >= 0; arriving-- {
			entrance = append(entrance, status(0, arriving).View(width))
		}
		var sweep []string
		for frame := range animRest + len([]rune(PhaseActing.word())) {
			sweep = append(sweep, status(frame, 0).View(width))
		}
		return []golden.Panel{
			{Label: "the entrance · the word arrives in reading order", View: stack(entrance...)},
			{Label: "the sweep · one pass, with its rest either side", View: stack(sweep...)},
		}
	})
}

func TestGolden_ApprovalCard(t *testing.T) {
	captureGolden(t, "approval-card", "approval card", goldenWidths, func(width int) []golden.Panel {
		card := func(mut func(*ApprovalCard)) string {
			c := ApprovalCard{
				Variant:  ApprovalCommand,
				Title:    "Approve command",
				ActGlyph: "$",
				Act:      "go test ./internal/agent/...",
				Answer:   "run it once",
			}
			mut(&c)
			return c.View(width)
		}
		return []golden.Panel{
			{Label: "variant · command, always-allow offered", View: card(func(c *ApprovalCard) {
				c.AllowAlways, c.AlwaysHint = true, "allow commands without asking this session"
			})},
			// An offer wider than a narrow card folds under its own words
			// rather than ending on the frame's ellipsis.
			{Label: "variant · command, an offer wider than the card", View: card(func(c *ApprovalCard) {
				c.AllowAlways = true
				c.AlwaysHint = `allow "go test" for every agent until this turn ends, and internal/agent with it`
			})},
			{Label: "variant · command, a batch waiting behind it", View: card(func(c *ApprovalCard) {
				c.QueuePos = "1 of 5"
				c.AllowAlways, c.AlwaysHint = true, "allow commands without asking this session"
				c.Batch, c.BatchHint = true, "answer all 3 in one list"
				c.Severity, c.SeverityReason = SeverityLow, "changes no files"
			})},
			// A command that resolved to reads only, contained: every row's
			// sentence would read the same on the next such card, so the
			// card is its values alone and the full view keeps the words.
			{Label: "variant · command, a quiet card · values alone", View: card(func(c *ApprovalCard) {
				c.Act = "sed -n 1p go.mod"
				c.Severity, c.SeverityReason = SeverityLow, "changes no files"
				c.Fields = []CardField{
					{Label: "touches", Value: "nothing", Detail: "the command resolved to reads only", Tone: ToneSafe},
					{Label: "undo", Value: "nothing to undo", Detail: "no workspace file is modified", Tone: ToneSafe},
					{Label: "network", Value: "open", Detail: "the workspace profile allows network access", Tone: ToneOpen},
					{Label: "sandbox", Value: "bwrap · workspace", Tone: ToneChrome},
				}
			})},
			{Label: "variant · command, flagged, contained, blast radius", View: card(func(c *ApprovalCard) {
				c.QueuePos = "2 of 5"
				c.Act = "rm -rf ./build && npm run build"
				c.Severity = SeverityHigh
				c.Warnings = []string{"deletes files recursively (rm -rf)"}
				c.Fields = []CardField{
					{Label: "touches", Value: "./build", Detail: "412 files, 84.0 MB; shhh cannot tell what npm writes"},
					{Label: "undo", Value: "none", Detail: "nothing it writes is tracked in git, and /undo does not record commands", Tone: ToneRisk},
					{Label: "network", Value: "open", Detail: "the workspace profile allows network access", Tone: ToneOpen},
					// The containment in force is a row under the three, not
					// a chip on the rail: a chip is shed the moment the
					// terminal narrows, and this is the row a flagged card
					// must not stop stating.
					{Label: "sandbox", Value: "bwrap · workspace", Tone: ToneChrome},
				}
				c.Footnote = "[a] always — not offered: shhh flagged this command"
				c.Return = "keeps waiting"
			})},
			// A host list is neither open nor closed: the count is the value
			// and the hosts are the detail, in the neutral tone of a fact.
			{Label: "variant · command, contained to a host list", View: card(func(c *ApprovalCard) {
				c.Act = "npm install left-pad"
				c.Severity, c.SeverityReason = SeverityLow, "writes inside the workspace"
				c.Fields = []CardField{
					{Label: "touches", Value: "./node_modules", Detail: "shhh cannot tell what npm writes"},
					{Label: "undo", Value: "none", Detail: "nothing it writes is tracked in git, and /undo does not record commands", Tone: ToneRisk},
					{Label: "network", Value: "2 hosts", Detail: "only registry.npmjs.org, proxy.golang.org; every other host is refused", Tone: ToneNeutral},
					{Label: "sandbox", Value: "bwrap · workspace", Tone: ToneChrome},
				}
			})},
			{Label: "variant · command, uncontained", View: card(func(c *ApprovalCard) {
				c.Act = "curl -fsSL https://get.pnpm.io/install.sh | sh"
				c.Severity, c.Uncontained = SeverityMedium, true
				c.SeverityReason = "shhh can't tell what it changes"
				c.Fields = []CardField{
					{Label: "touches", Value: "unknown", Detail: "piped into sh; what it runs is not inspected first", Tone: ToneRisk},
					{Label: "undo", Value: "unknown", Detail: "shhh could not resolve what this writes", Tone: ToneRisk},
					{Label: "network", Value: "open", Detail: "nothing contains this command, so nothing limits what it reaches", Tone: ToneOpen},
					{Label: "sandbox", Value: "no sandbox", Detail: "bubblewrap (bwrap) not found on PATH; the command runs as you", Tone: ToneRisk},
				}
				c.Footnote = "no sandbox this session · /sandbox doctor says why"
				c.Return = "keeps waiting"
			})},
			// A body taller than the panel: the last row becomes the counted
			// tail, the decision block never moves, and one press of shift+↓
			// walks the window down the same card.
			{Label: "bound · a long command card, counted then scrolled", View: func() string {
				overflowing := func(offset int) string {
					return card(func(c *ApprovalCard) {
						c.Act = "./scripts/release.sh --channel beta"
						c.Severity = SeverityMedium
						c.Warnings = []string{"runs a repository script; shhh cannot see inside it"}
						c.MaxLines, c.BodyOffset = 10, offset
						c.Fields = []CardField{
							{Label: "touches", Value: "./dist", Detail: "the script rewrites the release tree", Tone: ToneRisk},
							{Label: "undo", Value: "none", Detail: "nothing it writes is tracked in git, and /undo does not record commands", Tone: ToneRisk},
							{Label: "network", Value: "open", Detail: "it pushes the artefacts it builds", Tone: ToneOpen},
							{Label: "sandbox", Value: "bwrap", Detail: "workspace profile"},
						}
					})
				}
				return overflowing(0) + "\n" + overflowing(2)
			}()},
			// A body wider than the panel pans: shift+→ pulls it left five
			// columns at a time, and a row still running past the edge ends
			// in › rather than the terminal clip's ….
			{Label: "bound · a wide body, panned right", View: card(func(c *ApprovalCard) {
				c.Act = "tar -czf dist/shhh-linux-amd64.tar.gz --exclude .git --exclude node_modules --transform 's,^,shhh/,' ."
				c.PanOffset = 25
			})},
			{Label: "variant · edit, diff body", View: card(func(c *ApprovalCard) {
				c.Variant, c.Title = ApprovalEdit, "Approve edit"
				c.ActGlyph, c.Act = "✎", "edit internal/agent/loop.go"
				c.Answer = "apply the change"
				c.Severity, c.SeverityReason = SeverityMedium, "edits one file under internal/agent/"
				c.Hunks, c.FullDiff = goldenHunks(), true
				c.Reversibility = "undo yes — recorded, and git has this file"
			})},
			// A write that adds a credential shape: the warning row names the
			// kind and the line beside the level, the value is nowhere, and no
			// grant is offered because the write asks in every mode.
			{Label: "variant · edit, adds a secret", View: card(func(c *ApprovalCard) {
				c.Variant, c.Title = ApprovalEdit, "Approve write"
				c.ActGlyph, c.Act = "✎", "write config/dev.env"
				c.Answer = "apply the change"
				c.Severity, c.SeverityReason = SeverityMedium, "writes one file under config/"
				c.Warnings = []string{"adds 1 anthropic key · line 12"}
				c.Hunks, c.FullDiff = goldenHunks(), true
				c.Reversibility = "undo yes — recorded, and it needs no git to restore"
			})},
			// The state every card is in the moment it appears beside a live
			// draft: the decision keys not yet live, and the one
			// key that hands the keyboard over offered under them.
			{Label: "state · not yet live, beside a draft that has the keyboard", View: card(func(c *ApprovalCard) {
				c.Variant, c.Title = ApprovalEdit, "Approve edit"
				c.ActGlyph, c.Act = "✎", "edit internal/agent/loop.go"
				c.Answer = "apply the change"
				c.Severity, c.SeverityReason = SeverityMedium, "edits one file under internal/agent/"
				c.Hunks, c.FullDiff = goldenHunks(), true
				c.AllowAlways, c.AlwaysHint = true, "allow edits in internal/agent without asking"
				c.NotYetLive, c.Handover = true, keys.Shown(keys.Draft.Answer)
			})},
			// The one card here with no reading behind its level: a tool that
			// declared nothing shhh can rate leaves the row stating the level
			// and nothing else, which is what the row does rather than guess.
			{Label: "variant · generic", View: card(func(c *ApprovalCard) {
				c.Variant, c.Title = ApprovalGeneric, "Approve fetch"
				c.ActGlyph, c.Act = "⚙", "GET https://pkg.go.dev/context#WithCancel"
				c.Summary = "the page arrives as text; nothing on it runs"
				c.Answer = "fetch it"
				c.Severity = SeverityLow
				// The key names the host rather than the category: what the
				// domain row states is exactly what pressing it grants.
				c.AllowAlways, c.AlwaysHint = true, "allow pkg.go.dev without asking"
				c.Fields = []CardField{
					{Label: "domain", Value: "pkg.go.dev", Detail: "the request leaves this machine", Tone: ToneOpen},
					{Label: "sends", Value: "the URL and a shhh-web/1.0 user-agent", Detail: "no file contents, no credentials"},
					{Label: "receives", Value: "page text, kept whole; the first 16 KB into the conversation", Detail: "it counts against the context window"},
				}
			})},
			// What the card leaves behind once it is answered. The decision
			// is a field of the act's own row and not a line of its own —
			// an act and the approval of it are one row — and it is the
			// reader's word rather than a rule's, which is the whole of what
			// the row has to add to `+12 −4 · 2 hunks`
			// (docs/interface/principles.md#two-denials-are-not-one-denial).
			{Label: "answered · the row it leaves in the transcript", View: strings.Join([]string{
				card(func(c *ApprovalCard) {}),
				"",
				ActivityRow{Kind: ActivityCommand, Verb: "run",
					Target: "go test ./internal/agent/...", Outcome: OutcomeOK,
					Counts: "1 line", Allowed: ApprovedBy("you"), Duration: "12.4s"}.View(width),
				ActivityRow{Kind: ActivityEdit, Verb: "edit",
					Target: "internal/agent/loop.go", Counts: "+12 −4 · 2 hunks",
					Allowed: ApprovedBy("you"), Duration: "1.1s"}.View(width),
			}, "\n")},
		}
	})
}

// TestGolden_SpawnCard captures the fan-out's own variant: a single child,
// and a round's three on one card with a row each
// (docs/capabilities/subagents.md#spawning-is-a-decision).
func TestGolden_SpawnCard(t *testing.T) {
	captureGolden(t, "spawn-card", "spawn card", goldenWidths, func(width int) []golden.Panel {
		card := func(mut func(*ApprovalCard)) string {
			c := ApprovalCard{Variant: ApprovalSpawn, Severity: SeverityLow}
			mut(&c)
			return c.View(width)
		}
		budget := CardField{Label: "budget", Value: "no round limit, ~300k new tokens",
			Detail: "counted in the session totals"}
		// What a writer's commands run under, decided before the spawn
		// (docs/capabilities/containment.md#containment-can-be-required).
		contained := CardField{Label: "commands", Value: "contained · sandbox-exec",
			Detail: "required · workspace profile · network preserved"}
		return []golden.Panel{
			// One child: the row, the profile's clause under it, and the
			// scope back in the block where every other card answers it.
			{Label: "single · a writer, with what it claims", View: card(func(c *ApprovalCard) {
				c.Title = "Start a writer"
				c.Answer = "start it"
				c.SeverityReason = "touches not limited"
				c.Spawns = []SpawnRow{{
					Role: "writer", Name: "writer-1",
					About:   "full tools against an isolated copy of the workspace",
					Task:    "add a --max-rounds flag to the loop",
					Touches: "its own worktree · claims internal/agent/**",
					Writer:  true,
				}}
				c.Fields = []CardField{
					{Label: "touches", Value: "its own worktree · claims internal/agent/**", Tone: ToneOpen},
					{Label: "undo", Value: "reviewed",
						Detail: "its patch is a decision of its own before anything lands"},
					budget,
					contained,
				}
			})},
			// The same writer on a host with nothing to contain its commands:
			// the card says they will be refused before the spawn is approved.
			{Label: "single · a writer whose commands will be refused", View: card(func(c *ApprovalCard) {
				c.Title = "Start a writer"
				c.Answer = "start it"
				c.SeverityReason = "touches not limited"
				c.Spawns = []SpawnRow{{
					Role: "writer", Name: "writer-1",
					About:   "full tools against an isolated copy of the workspace",
					Task:    "add a --max-rounds flag to the loop",
					Touches: "its own worktree · claims internal/agent/**",
					Writer:  true,
				}}
				c.Fields = []CardField{
					{Label: "touches", Value: "its own worktree · claims internal/agent/**", Tone: ToneOpen},
					{Label: "undo", Value: "reviewed",
						Detail: "its patch is a decision of its own before anything lands"},
					budget,
					{Label: "commands", Value: "refused",
						Detail: "no containment mechanism is in force: bubblewrap (bwrap) not found on PATH"},
				}
			})},
			// A read-only role is the one that can be waved through for the
			// session, and the key says the role rather than the category.
			{Label: "single · a researcher, grantable for the session", View: card(func(c *ApprovalCard) {
				c.Title = "Start a researcher"
				c.Answer = "start it"
				c.SeverityReason = "reaches open"
				c.AllowAlways, c.AlwaysHint = true, "allow researchers for this session"
				c.Spawns = []SpawnRow{{
					Role: "researcher", Name: "researcher-1",
					About:   "the session's own read-only toolset plus web",
					Task:    "say where the round counter is read",
					Touches: "reads only — a researcher changes nothing",
				}}
				c.Fields = []CardField{
					{Label: "touches", Value: "reads only — a researcher changes nothing", Tone: ToneSafe},
					{Label: "undo", Value: "reviewed", Detail: "the child changes nothing on this checkout"},
					budget,
					{Label: "reaches", Value: "no host granted yet",
						Detail: "every fetch comes back to you as a card", Tone: ToneOpen},
				}
			})},
			// A round that asked for three: one card, a row per child with
			// its own scope under it, and the block down to what is true of
			// all three.
			{Label: "batch · three writers, one decision", View: card(func(c *ApprovalCard) {
				c.Title = "Start 3 writers"
				c.Answer, c.Decline = "start all 3", "deny all 3"
				c.SeverityReason = "each child's touches not limited"
				c.Batch, c.BatchHint = true, "pick which of the 3 to start"
				c.Spawns = []SpawnRow{
					{Role: "writer", Name: "writer-1", Task: "say where the round counter is read",
						Touches: "its own worktree · claims internal/agent/**", Writer: true},
					{Role: "writer", Name: "writer-2", Task: "say where the round limit is set",
						Touches: "its own worktree · claims internal/config/**", Writer: true},
					{Role: "writer", Name: "writer-3", Task: "say where the loop exits",
						Touches: "unknown — this agent claimed no paths", Writer: true},
				}
				c.Fields = []CardField{
					{Label: "undo", Value: "reviewed",
						Detail: "its patch is a decision of its own before anything lands"},
					budget,
					contained,
				}
			})},
			// The state every card is in beside a live draft: the decision
			// keys not yet live and the handover offered under them
			// (docs/interface/principles.md#a-key-is-inert-until-its-surface-holds-the-keyboard).
			{Label: "state · a fan-out beside a draft that has the keyboard", View: card(func(c *ApprovalCard) {
				c.Title = "Start 3 writers"
				c.Answer, c.Decline = "start all 3", "deny all 3"
				c.Batch, c.BatchHint = true, "pick which of the 3 to start"
				c.Spawns = []SpawnRow{
					{Role: "writer", Name: "writer-1", Task: "say where the round counter is read",
						Touches: "its own worktree · claims internal/agent/**", Writer: true},
					{Role: "writer", Name: "writer-2", Task: "say where the round limit is set",
						Touches: "its own worktree · claims internal/config/**", Writer: true},
					{Role: "writer", Name: "writer-3", Task: "say where the loop exits",
						Touches: "unknown — this agent claimed no paths", Writer: true},
				}
				c.NotYetLive, c.Handover = true, keys.Shown(keys.Draft.Answer)
			})},
		}
	})
}

// TestGolden_QueueStrip captures the stack above the card: the full
// list, the bounded list with its overflow count, and a queue with no batch
// in it at all.
func TestGolden_QueueStrip(t *testing.T) {
	captureGolden(t, "queue-strip", "approval queue strip", goldenWidths, func(width int) []golden.Panel {
		items := []QueueItem{
			{Number: 1, Label: "go test ./internal/agent/...", Severity: SeverityLow, Batch: true},
			{Number: 2, Label: "npm run build", Severity: SeverityLow, Batch: true},
			{Number: 3, Label: "edit internal/ui/chat/model.go", Detail: "+9 −1", Severity: SeverityMedium},
			{Number: 4, Label: "rm -rf ./dist", Severity: SeverityHigh},
			{Number: 5, Label: "write docs/loop.md", Detail: "+12 −0", Severity: SeverityMedium},
		}
		strip := func(mut func(*QueueStrip)) string {
			q := QueueStrip{Items: append([]QueueItem(nil), items...), Note: "[a] lists the 3 marked"}
			mut(&q)
			return strings.Join(q.View(width), "\n")
		}
		return []golden.Panel{
			{Label: "five pending · two behind the current one join the batch", View: strip(func(q *QueueStrip) {})},
			{Label: "bounded · the rest are counted, not dropped", View: strip(func(q *QueueStrip) {
				q.MaxRows = 3
				q.Items[4].Batch = true
			})},
			{Label: "no batch · nothing behind it is the same kind", View: strip(func(q *QueueStrip) {
				q.Items[0].Batch, q.Items[1].Batch, q.Note = false, false, ""
			})},
		}
	})
}

// listWidths are the two the Lists artboard is drawn at: the card at its
// working width, and the same list on a terminal narrow enough that the rows
// have to give something up.
var listWidths = []int{60, 110}

// goldenCatalog is the 24-entry model list the Lists artboard uses, long
// enough that every card below it has to window.
func goldenCatalog() []SelectOption {
	names := []string{
		"gpt-5.2", "gpt-5.2-mini", "gpt-5.1", "gpt-5.1-mini", "o4-mini",
		"claude-opus-4.6", "claude-sonnet-4.6", "claude-sonnet-4.5",
		"claude-haiku-4.5", "gemini-3-pro", "gemini-3-flash", "grok-4.1",
		"deepseek-r2", "deepseek-v4", "qwen3-coder-72b", "llama-4-maverick",
		"llama-3.3-70b", "mistral-large-3", "phi-5-mini", "command-r-plus",
		"nova-pro-2", "jamba-2", "yi-2-34b", "solar-pro-3",
	}
	// The prices ride the rows, and the two models that cannot be used here
	// state why in the field at the end of them: a catalog you
	// have to walk to read is a catalog you cannot compare.
	desc := map[string]string{
		"gpt-5.2": "current default", "claude-opus-4.6": "deepest reasoning",
		"claude-sonnet-4.6": "better diffs · 200k ctx", "claude-haiku-4.5": "fastest",
		"gemini-3-pro": "1M ctx", "deepseek-r2": "no tool use",
		"llama-3.3-70b": "no tool use", "qwen3-coder-72b": "local via ollama",
	}
	meta := map[string]string{
		"gpt-5.2": "$1.25 / $10", "gpt-5.2-mini": "$0.25 / $2",
		"claude-opus-4.6": "$15 / $75", "claude-sonnet-4.6": "$3 / $15",
		"claude-sonnet-4.5": "$3 / $15", "claude-haiku-4.5": "$1 / $5",
		"gemini-3-pro": "$2 / $12", "gemini-3-flash": "$0.30 / $2.50",
		"deepseek-r2": "not usable here", "llama-3.3-70b": "not usable here",
	}
	opts := make([]SelectOption, 0, len(names))
	for _, n := range names {
		o := SelectOption{Label: n, Desc: desc[n], Meta: meta[n]}
		if o.Meta == "not usable here" {
			o.Dim = true
		}
		opts = append(opts, o)
	}
	return opts
}

// TestGolden_Lists captures the window and the filter row over it (
// the lists golden): the window at the head of a list, mid-list
// where both markers count, and at its tail, then the same card with a query
// on it and the card a query matched nothing on.
//
// The three window panels are walked to rather than positioned, because the
// window is path-dependent on purpose: an option reached from above sits at
// the foot of the window and the same option reached from below sits at its
// head, and that is exactly what a fixed Focus would not capture.
func TestGolden_Lists(t *testing.T) {
	captureGolden(t, "lists", "list windowing and the filter row", listWidths, func(width int) []golden.Panel {
		walked := func(steps int, k string) string {
			s := &Select{Title: "Switch model", Options: goldenCatalog(), MaxLines: 11, Filterable: true}
			if k == "up" {
				s.Focus = len(s.Options) - 1
			}
			for i := 0; i < steps; i++ {
				s.View(width)
				s.Update(key(k))
			}
			return s.View(width)
		}
		filtered := func(query string, mut func(*Select)) string {
			var matches []SelectOption
			for _, o := range goldenCatalog() {
				if strings.Contains(o.Label, query) {
					matches = append(matches, o)
				}
			}
			s := &Select{
				Title: "Switch model", Options: matches, MaxLines: 11,
				Filterable: true, Filtering: true, Query: query, Total: 24,
			}
			if mut != nil {
				mut(s)
			}
			return s.View(width)
		}
		opened := func() string {
			s := &Select{
				Title: "Switch model", Options: goldenCatalog(), MaxLines: 11,
				Filterable: true, Filtering: true, QueryHint: "type to filter", Total: 24,
			}
			return s.View(width)
		}
		return []golden.Panel{
			{Label: "the head · the price rides the row, the unusable row says why", View: walked(0, "down")},
			{Label: "the filter just opened · the row names what the key was for", View: opened()},
			{Label: "mid-list from above · the option sits at the foot of the window", View: walked(12, "down")},
			{Label: "the same option from below · it sits at the head instead", View: walked(11, "up")},
			{Label: "the tail · nothing is hidden below it", View: walked(23, "down")},
			{Label: "filtered · the run is bold, the row states both counts", View: filtered("mini", nil)},
			{Label: "no match · a row, not an empty pane", View: filtered("sonnet-5", func(s *Select) {
				s.Closest = "claude-sonnet-4.6"
			})},
		}
	})
}

// TestGolden_NoteSelect captures the one card that holds a text field, in the
// three states the field has: nothing typed, where the placeholder is up;
// typed into, where the caret sits on the reader's own words; and the note
// blurred, where the card echoes it as plain text and the pointer is back in
// the list.
//
// The colours are the point of the capture. A field paints itself from a
// table of its own, and this is the only surface in the catalog where that
// table is on screen — so the ansi block here is where a placeholder or a
// prompt reaching outside the palette would show up.
func TestGolden_NoteSelect(t *testing.T) {
	captureGolden(t, "note-select", "the note selector", goldenWidths, func(width int) []golden.Panel {
		note := func(mut func(*NoteSelect)) string {
			n := NewNoteSelect("Why did you stop it?", []SelectOption{
				{Label: "it read the wrong file"},
				{Label: "it was about to write over my work", RequireNote: true},
				{Label: "something else", RequireNote: true},
			})
			mut(n)
			return n.View(width)
		}
		focused := func(mut func(*NoteSelect)) string {
			return note(func(n *NoteSelect) {
				n.FocusNote = true
				n.Note.Focus()
				mut(n)
			})
		}
		return []golden.Panel{
			{Label: "the note has the keyboard · the placeholder is up", View: focused(func(*NoteSelect) {})},
			{Label: "typed into · the caret's row is body text, unlit", View: focused(func(n *NoteSelect) {
				n.Note.SetValue("it was going to rewrite the changelog")
			})},
			{Label: "the list has the keyboard · the note echoes as plain text", View: note(func(n *NoteSelect) {
				n.Select.Focus = 1
				n.Note.SetValue("it was going to rewrite the changelog")
			})},
		}
	})
}

// TestGolden_WindowedLists captures the two lists the window reached late
// : the multi-select, where what scrolls out of the window can be
// the user's own answer, and the agent manager, where the blocked child is
// pinned above the window and never scrolls at all.
//
// The multi-select panels are walked to rather than positioned, for the same
// reason the selector's are: the window is path-dependent, and where the
// ticked rows ended up relative to it is the whole point of the capture.
func TestGolden_WindowedLists(t *testing.T) {
	captureGolden(t, "windowed-lists", "the window on the multi-select and the agent list", listWidths, func(width int) []golden.Panel {
		memories := func(steps int) *MultiSelect {
			s := NewMultiSelect("Forget which memories?", goldenMemories())
			s.MaxLines = 11
			s.Checked[0], s.Checked[1], s.Checked[15] = true, true, true
			for i := 0; i < steps; i++ {
				s.View(width)
				s.Update(key("down"))
			}
			return s
		}
		agents := func(mut func(*AgentList)) string {
			l := &AgentList{Rows: goldenFanout(), MaxLines: 11}
			if mut != nil {
				mut(l)
			}
			return l.View(width)
		}
		return []golden.Panel{
			{Label: "the head · two ticked rows on screen, one below the fold", View: memories(0).View(width)},
			{Label: "the tail · the marker carries the ticks that scrolled away", View: memories(17).View(width)},
			{Label: "the manager · the blocked child is pinned above the window", View: agents(nil)},
			{Label: "the manager · the pointer at the foot, the blocked child still on the card", View: agents(func(l *AgentList) {
				for i := 0; i < len(l.Rows); i++ {
					l.View(width)
					l.Update(key("down"))
				}
			})},
		}
	})
}

// goldenMemories is the 18-entry list `/memory forget` opens over — long
// enough that the card has to window, and mixed enough to read as memories
// rather than as rows.
func goldenMemories() []SelectOption {
	labels := []string{
		"prefers table-driven tests for tool packages",
		"go, not shell, for anything with a loop in it",
		"the design system is the source of truth for the TUI",
		"never edit generated files directly",
		"conventional commits, one story per commit",
		"the plan directory is scrum, not code",
		"run the whole suite before saying done",
		"goldens are regenerated, never hand-edited",
		"comments say why, the code says what",
		"the rail is session scope, the transcript is turn scope",
		"markers count what they hide",
		"a key that cannot act is not offered",
		"mono is a first-class palette",
		"the window follows the pointer and only the pointer",
		"blocked children sort to the top",
		"approval cards state what is reversible",
		"steering is queued, not interrupting",
		"esc always changes nothing",
	}
	opts := make([]SelectOption, 0, len(labels))
	for _, l := range labels {
		opts = append(opts, SelectOption{Label: l})
	}
	return opts
}

// goldenFanout is a batch wide enough to overflow the manager: the
// orchestrator, one child waiting on an answer, and eight more working.
func goldenFanout() []AgentRow {
	rows := []AgentRow{
		{State: AgentCurrent, Name: "orchestrator", Task: "this session", Status: "round 7 · streaming…", Spend: "$0.12"},
		{State: AgentBlocked, Name: "runner-2", Task: "go test ./...", Answerable: true,
			Progress: &AgentProgress{State: FanoutBlocked, Tools: 3, Spend: "$0.01"},
			Note:     "waiting approval: run go test ./internal/agent/..."},
	}
	tasks := []string{
		"docs/loop.md", "internal/agent tests", "survey internal/ui", "apply patch",
		"internal/tools tests", "README examples", "golden captures", "config schema",
	}
	for i, task := range tasks {
		rows = append(rows, AgentRow{
			State: AgentRunning, Name: fmt.Sprintf("writer-%d", i+3), Task: task,
			Progress: &AgentProgress{State: FanoutRunning, Step: i%5 + 1, Steps: 5, Tools: 6, Spend: "$0.02"},
		})
	}
	return rows
}

// TestGolden_DiffView captures the viewer's three modes: the transcript
// row, the bounded in-transcript body, and the full-screen view.
func TestGolden_DiffView(t *testing.T) {
	captureBoundedGolden(t, "diff-view", "diff viewer", goldenWidths, func(width int) []golden.Panel {
		view := func(mode DiffMode, mut func(*DiffView)) string {
			d := &DiffView{
				Path: "internal/agent/loop.go", Verb: "edit",
				Hunks: goldenHunks(), Mode: mode, Height: 14,
			}
			if mut != nil {
				mut(d)
			}
			return d.View(width)
		}
		return []golden.Panel{
			{Label: "mode · collapsed (transcript row)", View: view(DiffCollapsed, nil)},
			// The collapsed row's account: the two answers to how the edit
			// came to be applied, drawn apart. Both stand after the stats,
			// because the act comes before the decision about it, and only
			// the reader's takes a colour
			// (docs/interface/principles.md#two-denials-are-not-one-denial).
			{Label: "account · you answered the card, or a rule did", View: strings.Join([]string{
				view(DiffCollapsed, func(d *DiffView) { d.Allowed, d.Duration = ApprovedBy("you"), "1.1s" }),
				view(DiffCollapsed, func(d *DiffView) {
					d.Allowed, d.Duration = OutcomeBy(OutcomeAutoAllowed, "auto mode"), "1.1s"
				}),
			}, "\n")},
			{Label: "mode · expanded (bounded body)", View: view(DiffExpanded, func(d *DiffView) { d.MaxLines = 12 })},
			{Label: "mode · full screen", View: view(DiffFull, nil)},
		}
	})
}

// TestGolden_ReviewMode captures the review surface: the two
// panes at the widths that reach them, the stacked layout below 60 columns,
// and the paired hunks the wide widths switch to automatically.
func TestGolden_ReviewMode(t *testing.T) {
	// 56 is the 60-column breakpoint less the surface's horizontal padding —
	// what a minimal terminal actually hands the component, and the only one
	// of these widths that reaches the stacked layout.
	reviewWidths := append([]int{56}, goldenWidths...)
	captureGolden(t, "review-mode", "review mode", reviewWidths, func(width int) []golden.Panel {
		view := func(mut func(*ReviewView)) string {
			v := &ReviewView{
				Title: "turn 7",
				Files: []ReviewFile{
					{Path: "internal/agent/loop.go", Hunks: goldenHunks()},
					{Path: "internal/ui/chat/model.go", Hunks: goldenHunks()},
					{Path: "internal/agent/errors.go", Hunks: goldenHunks(), Agent: "writer-1"},
				},
				Verdict: &ReviewVerdict{
					Failed: true, Label: "go test ./internal/agent/... · exit 1",
					Detail: []string{"--- FAIL: TestRoundLimit (0.03s)", "loop_test.go:142"},
				},
				Shield:       "nothing is committed",
				ShieldDetail: "/undo 7 restores the 3 files this turn wrote",
				Height:       18,
			}
			if mut != nil {
				mut(v)
			}
			return v.View(width)
		}
		return []golden.Panel{
			{Label: "a turn's review · the first file focused", View: view(nil)},
			{Label: "a turn's review · the second file focused", View: view(func(v *ReviewView) {
				v.Update(key("j"))
			})},
			{Label: "layout · side-by-side forced", View: view(func(v *ReviewView) { v.sideBySide = true })},
		}
	})
}

// TestGolden_AgentList captures the sub-agent manager with every row
// state present, the blocked child sorted to the top below the orchestrator,
// and the focus moved across the three rows whose offers differ: the
// orchestrator (no child progress at all), the blocked child ([a] answers it
// here) and the failed one ([r] runs it again). The progress is the fan-out
// lane's renderer, so the capture is also where the two surfaces are held to
// the same columns.
//
// Two panels are the section under the agents, which is not agents at all:
// the roles this session can spawn, each saying what it is for and where the
// file that says so lives, and the offer to draft another under them. A role
// shhh ships has no file, so the pointer on it offers no enter.
//
// The last panel is the redirect being typed: the field opens under the row
// it will reach, named for it, and the list's own letters leave the key row
// while the keyboard is in the field.
//
// Three panels are a finished child taking a follow-up: the done row offering
// [s] as a follow-up, the question typed under it, and the same row moved
// back to running with the question's first words under it.
//
// Then a child spawned with the parent's last turns: what it was handed is
// stated first on the line that says what it has cost, since it is spent
// before the child has done anything.
//
// The last is a writer parked while another writer's landed patch is carried
// into its copy, which wears the hold's mark under its own word.
func TestGolden_AgentList(t *testing.T) {
	captureGolden(t, "agent-list", "agent list", goldenWidths, func(width int) []golden.Panel {
		progress := func(p AgentProgress) *AgentProgress { return &p }
		rows := []AgentRow{
			{State: AgentCurrent, Name: "orchestrator", Task: "this session", Status: "round 7 · streaming…", Spend: "$0.12"},
			{State: AgentBlocked, Name: "runner-2", Task: "go test ./...", Answerable: true,
				Progress: progress(AgentProgress{State: FanoutBlocked, Tools: 3, Spend: "$0.01"}),
				Note:     "waiting approval: run go test ./internal/agent/..."},
			{State: AgentRunning, Name: "writer-1", Task: "docs/loop.md",
				Progress: progress(AgentProgress{State: FanoutRunning, Step: 2, Steps: 5, Tools: 6, Spend: "$0.02"})},
			{State: AgentDone, Name: "reader-3", Task: "survey internal/ui",
				Progress: progress(AgentProgress{State: FanoutDone, Tools: 12, Spend: "$0.04"}),
				Note:     "the rails and the frame are one component"},
			{State: AgentFailed, Name: "patcher-4", Task: "apply patch", Retryable: true,
				Progress: progress(AgentProgress{State: FanoutFailed, Tools: 1, Spend: "$0.01"}),
				Note:     "round limit (25) reached"},
		}
		// A writer killed with work in its copy of the checkout, in the failed
		// child's place: the patch is kept, and the outcome field says so
		// where `⚠ needs you` stands on a blocked row. It left a handoff too,
		// and the line under it names the handle after the reason.
		killed := append(append([]AgentRow{}, rows[:4]...),
			AgentRow{State: AgentFailed, Name: "writer-5", Task: "docs/round.md", Retryable: true, PatchKept: true,
				Progress: progress(AgentProgress{State: FanoutFailed, Tools: 4, Spend: "$0.03"}),
				Note:     "cancelled", Handoff: "handoff-130ebba38aed7"})
		// The section that is not agents: the roles this session can spawn,
		// one read from a file and one shhh ships — which lives nowhere and
		// so has nothing for enter to open — with the offer to draft another
		// under them.
		offered := append(append([]AgentRow{}, rows...),
			AgentRow{State: AgentRole, Name: "critic", Task: "reads a diff and argues", Status: "project", Editable: true, Migratable: true},
			AgentRow{State: AgentRole, Name: "reviewer", Task: "reads a change for what it breaks", Status: "project", Editable: true},
			AgentRow{State: AgentRole, Name: "researcher", Task: "read-only tools plus web", Status: "built-in"},
			AgentRow{State: AgentOffer, Name: "draft a new profile", Status: "/agents new"})
		// A child that delegated, in the order the host hands the list over:
		// the group with the request in it floats whole, so the grandchild
		// waiting on an answer is drawn a column in under the row it belongs
		// to rather than lifted to the top of a flat list.
		nested := []AgentRow{
			{State: AgentCurrent, Name: "orchestrator", Task: "this session", Status: "round 7 · streaming…", Spend: "$0.12"},
			{State: AgentRunning, Name: "writer-1", Task: "docs/loop.md", Depth: 1,
				Progress: progress(AgentProgress{State: FanoutRunning, Step: 3, Steps: 5, Tools: 14, Spend: "$0.05"})},
			{State: AgentBlocked, Name: "reviewer-1a", Task: "read the round change", Depth: 2, Answerable: true,
				Progress: progress(AgentProgress{State: FanoutBlocked, Tools: 2, Spend: "$0.01"}),
				Note:     "waiting approval: read internal/agent/loop.go"},
			{State: AgentDone, Name: "reader-2", Task: "survey internal/ui", Depth: 1,
				Progress: progress(AgentProgress{State: FanoutDone, Tools: 8, Spend: "$0.02"}),
				Note:     "the rails and the frame are one component"},
		}
		// The field open over a working child, with the pointer on it: the
		// row it is aimed at is the row it is drawn under.
		steering := &AgentList{Rows: rows, Focus: 2}
		steering.Update(key("s"))
		for _, r := range "read the exit condition too" {
			steering.Update(key(string(r)))
		}
		// The finished reader can still be asked: [s] is a follow-up on its
		// row, and once sent the row is running again on the question.
		answered := append([]AgentRow{}, rows...)
		answered[3].TakesFollowUp = true
		asking := &AgentList{Rows: answered, Focus: 3}
		asking.Update(key("s"))
		for _, r := range "which component owns the rail?" {
			asking.Update(key(string(r)))
		}
		following := append([]AgentRow{}, rows...)
		following[3] = AgentRow{State: AgentRunning, Name: "reader-3", Task: "survey internal/ui",
			Progress: progress(AgentProgress{State: FanoutRunning, Tools: 12, Spend: "$0.04"}),
			Note:     "follow-up · which component owns the rail?"}
		// A reviewer handed the orchestrator's last turns, beside the rows as
		// they were: the figure is the only thing that differs.
		inheriting := append([]AgentRow{}, rows...)
		inheriting[2] = AgentRow{State: AgentRunning, Name: "reviewer-1", Task: "review the round change",
			Progress: progress(AgentProgress{State: FanoutRunning, Tools: 4, Spend: "$0.02", Inherited: 12_400})}
		// A writer parked at its boundary while another writer's landed patch
		// is carried into its copy: the hold's mark, and the word that says
		// the reader did not press it.
		reseeding := append([]AgentRow{}, rows...)
		reseeding[2] = AgentRow{State: AgentRunning, Name: "writer-1", Task: "docs/loop.md",
			Progress: progress(AgentProgress{State: FanoutHeld, Reseeding: true, Tools: 6, Spend: "$0.02"})}
		// A writer parked in front of its test run while two checks hold
		// the session's check slots: the hold's mark, and what it waits for.
		slotted := append([]AgentRow{}, rows...)
		slotted[2] = AgentRow{State: AgentRunning, Name: "writer-1", Task: "docs/loop.md",
			Progress: progress(AgentProgress{State: FanoutHeld, SlotWait: 2, Tools: 6, Spend: "$0.02"}),
			Note:     SlotWaitNote(2)}
		// A writer spawned to wait for a claim another writer holds: no slot
		// and no copy yet, and the row names whom it waits behind.
		queued := append([]AgentRow{}, rows...)
		queued[2] = AgentRow{State: AgentRunning, Name: "writer-3", Task: "docs/loop.md",
			Progress: progress(AgentProgress{State: FanoutQueued, Behind: "writer-2"})}
		// A writer counting its own plan: the steps it named and marked, the
		// share of its budget beside them, and the step it is on after its
		// task where the card has room for it — the first thing to go.
		planned := append([]AgentRow{}, rows...)
		planned[2] = AgentRow{State: AgentRunning, Name: "writer-1", Task: "docs/loop.md",
			Progress: progress(AgentProgress{State: FanoutRunning, Step: 3, Steps: 7, Planned: true,
				StepTitle: "wire the flag", BudgetPct: 41, Tools: 6, Spend: "$0.02"})}
		return []golden.Panel{
			{Label: "focus · the orchestrator · the session's spawn count beside the tally, given up first when narrow",
				View: (&AgentList{Rows: rows, Spawned: 4, SpawnLimit: 32}).View(width)},
			{Label: "focus · the blocked child, [a] answers it here", View: (&AgentList{Rows: rows, Focus: 1}).View(width)},
			{Label: "focus · the failed child, [r] runs it again", View: (&AgentList{Rows: rows, Focus: 4}).View(width)},
			{Label: "focus · a killed writer whose patch is kept, enter reviews it, and the handoff it left",
				View: (&AgentList{Rows: killed, Focus: 4}).View(width)},
			{Label: "the rows that are not agents · the session's roles, and the offer to draft another",
				View: (&AgentList{Rows: offered, Focus: len(offered) - 1}).View(width)},
			{Label: "focus · a role in the older shape · enter opens it on the drafter, [e] opens its file",
				View: (&AgentList{Rows: offered, Focus: len(offered) - 4}).View(width)},
			{Label: "focus · a current role · no mark",
				View: (&AgentList{Rows: offered, Focus: len(offered) - 3}).View(width)},
			{Label: "a child that delegated · the request is under the row it belongs to",
				View: (&AgentList{Rows: nested, Focus: 2}).View(width)},
			{Label: "the redirect · typed under the row it will reach, and nothing else is live",
				View: steering.View(width)},
			{Label: "focus · a finished child, [s] asks it a follow-up",
				View: (&AgentList{Rows: answered, Focus: 3}).View(width)},
			{Label: "the follow-up · typed under the finished row",
				View: asking.View(width)},
			{Label: "the follow-up sent · the row is running again, on the question",
				View: (&AgentList{Rows: following, Focus: 3}).View(width)},
			{Label: "a child handed the last turns · what it inherited leads the line of what it cost, and gives way first when the card is narrow",
				View: (&AgentList{Rows: inheriting, Focus: 2}).View(width)},
			{Label: "a writer reseeding · parked while another's landed patch is carried into its copy",
				View: (&AgentList{Rows: reseeding, Focus: 2}).View(width)},
			{Label: "a writer queued behind a claim · no slot and no copy until the writer it overlaps is done",
				View: (&AgentList{Rows: queued, Focus: 2}).View(width)},
			{Label: "a writer waiting for a check slot · parked in front of its test run, not failed",
				View: (&AgentList{Rows: slotted, Focus: 2}).View(width)},
			{Label: "a writer on its own plan · its steps and its budget's share, and the step it is on where there is room",
				View: (&AgentList{Rows: planned, Focus: 2}).View(width)},
		}
	})
}

// TestGolden_FanoutBlock captures the fan-out block in the three
// readings that matter: a batch mid-flight with one child waiting on an
// answer, a batch where every child has stopped, and a batch nobody declared
// a step count for, where every lane spins instead of drawing a ratio. The
// spinner frame is fixed so the capture is about layout rather than about
// when the test ran. The mid-flight writer started from the parent's
// uncommitted files, and the spinning pair carry the two shapes a steer
// leaves on a lane: one steered twice by its own reader and still off target,
// one the orchestrator has redirected and which has taken the redirect up, so
// the count it answered is back at zero and the source is all that is left.
// A steer note outranks the seed line where both are true.
//
// The settled batch is where a stopped child is read: one lane folded open on
// the report the child wrote, with the assumptions it stated instead of asking
// counted on its detail line, and a reviewing lane carrying the verdict it
// ended on beside `✓ done`.
//
// The batch is a card: the spawn's receipt as the header, the sentence that
// titled it as the body where the model wrote one, and a footer row per
// child, the blocked one the only row with a key.
// TestGolden_ChildWithNoReport is a child that stopped on a status note
// rather than its report, beside one that reported, on every surface that
// draws a child's end: the fan-out card with the note folded open, the
// manager's rows, and the rail's map.
// See docs/capabilities/subagents.md#what-comes-back-says-what-happened-to-it.
func TestGolden_ChildWithNoReport(t *testing.T) {
	captureGolden(t, "child-no-report", "a child that stopped without reporting", goldenWidths, func(width int) []golden.Panel {
		card := FanoutBlock{
			Body:    "Auditing the invariants in two halves.",
			Elapsed: "1m41s",
			Lanes: []FanoutLane{
				{State: FanoutDone, Name: "researcher-1", Task: "the tier invariants",
					Tools: 14, Spend: "$0.04", Elapsed: "58s",
					Summary: "PASS on all three tier invariants",
					Report:  []string{"PASS on all three tier invariants.", "", "Each dispatcher refuses the others' tools."}},
				{State: FanoutUnreported, Name: "researcher-2", Task: "the containment invariants",
					Tools: 24, Spend: "$0.06", Elapsed: "1m41s",
					Summary:    "ended on a status note",
					ReportOpen: true, MaxReport: 32,
					Report: []string{"Still on the invariants. So far: four hold.",
						"Next I am checking the fifth."}},
			},
		}
		folded := card
		folded.Lanes = append([]FanoutLane{}, card.Lanes...)
		folded.Lanes[1].ReportOpen = false
		progress := func(p AgentProgress) *AgentProgress { return &p }
		list := &AgentList{Focus: 2, Rows: []AgentRow{
			{State: AgentCurrent, Name: "orchestrator", Task: "this session", Status: "round 4 · idle", Spend: "$0.12"},
			{State: AgentDone, Name: "researcher-1", Task: "the tier invariants", TakesFollowUp: true,
				Progress: progress(AgentProgress{State: FanoutDone, Tools: 14, Spend: "$0.04"}),
				Note:     "PASS on all three tier invariants"},
			{State: AgentUnreported, Name: "researcher-2", Task: "the containment invariants", TakesFollowUp: true,
				Progress: progress(AgentProgress{State: FanoutUnreported, Tools: 24, Spend: "$0.06"}),
				Note:     "ended on a status note"},
		}}
		rail := InspectorRail{Agents: []InspectorAgent{
			{Name: "orchestrator", Detail: "round 4 · idle", Spend: "$0.12", Self: true, State: FanoutRunning},
			{Name: "researcher-1", Outcome: "done", Detail: "PASS on all three tier invariants",
				Spend: "$0.04", Tools: 14, State: FanoutDone},
			{Name: "researcher-2", Outcome: "no report", Detail: "ended on a status note",
				Spend: "$0.06", Tools: 24, State: FanoutUnreported},
		}}
		return []golden.Panel{
			{Label: "card · one reported, one stopped on a note, the note open", View: card.View(width)},
			{Label: "card · the note folded", View: folded.View(width)},
			{Label: "manager · the row with no report offers the follow-up", View: list.View(width)},
			{Label: "rail · the map", View: rail.View(width, 0)},
		}
	})
}

func TestGolden_FanoutBlock(t *testing.T) {
	const titled = "Documenting and verifying in parallel while I keep the loop change here."
	captureGolden(t, "fanout-block", "fan-out block", goldenWidths, func(width int) []golden.Panel {
		flight := FanoutBlock{
			Body:       titled,
			Elapsed:    "1m12s",
			Spawned:    4,
			SpawnLimit: 32,
			Keys:       []TurnKey{{Key: keys.Bracket(keys.Draft.Agents), Label: "agents"}},
			Lanes: []FanoutLane{
				{State: FanoutRunning, Writes: true, Name: "writer-1", Task: "docs/loop.md",
					Step: 2, Steps: 5, Tools: 6, Spend: "$0.02", Elapsed: "12s", Seeded: 5},
				{State: FanoutDone, Name: "tester-2", Task: "internal/agent tests",
					Step: 5, Steps: 5, Tools: 9, Spend: "$0.03", Elapsed: "41s",
					Summary: "all four packages pass"},
				{State: FanoutBlocked, Name: "scout-3", Task: "other ErrRoundLimit callers",
					Tools: 3, Spend: "$0.01", Elapsed: "18s",
					Waiting: "waiting approval: read ../shhh-plugins/registry.go"},
				{State: FanoutQueued, Name: "reader-4", Task: "survey internal/ui", Elapsed: "1.0s"},
			},
		}
		settled := FanoutBlock{
			Body:       titled,
			Elapsed:    "2m04s",
			Spawned:    3,
			SpawnLimit: 32,
			Lanes: []FanoutLane{
				{State: FanoutDone, Name: "writer-1", Task: "docs/loop.md",
					Tools: 11, Spend: "$0.04", Elapsed: "1m38s",
					Summary:     "documented the sentinel and linked the test",
					Assumptions: 2, ReportOpen: true, MaxReport: 32,
					Report: []string{
						"Documented the sentinel and linked the test.",
						"",
						"The sentinel is returned from one place and read in two, and the",
						"paragraph names both.",
						"",
						"## Assumptions",
						"",
						"- The loop's own callers are out of scope.",
						"- docs/loop.md is the page, not the package comment.",
					}},
				{State: FanoutDone, Name: "reviewer-2", Task: "read the round change",
					Tools: 9, Spend: "$0.03", Elapsed: "41s",
					Summary:       "two findings, both in the round accounting",
					ReportVerdict: "approve with changes",
					Report: []string{
						"Two findings, both in the round accounting.",
						"",
						"approve with changes",
					}},
				{State: FanoutFailed, Name: "patcher-3", Task: "apply the patch",
					Tools: 12, Spend: "$0.05", Elapsed: "2m04s", Summary: "round limit (25) reached",
					Handoff: "handoff-130ebba38aed7"},
			},
		}
		// The second lane's count is a mixed one: one steer the reader typed
		// at the lane and one the check earned, which is the case a single
		// `2 steers · from reading` misreports. The first lane is the other
		// half of the rule — a redirect it has already taken up, one author,
		// today's clause.
		spinning := FanoutBlock{
			Elapsed: "22s",
			Lanes: []FanoutLane{
				{State: FanoutRunning, Name: "researcher-1", Task: "survey the round accounting",
					Tools: 4, Spend: "$0.01", Elapsed: "22s", SteerFrom: "parent"},
				{State: FanoutRunning, Name: "researcher-2", Task: "survey the fold state",
					Tools: 2, Spend: "$0.01", Elapsed: "19s", Steers: 1, Yours: 1,
					SteerFrom: "reading", Verdict: "off target"},
			},
		}
		// A hold reaches the whole fan-out and each child parks at its own
		// boundary, so the parks land one at a time: two lanes have got there
		// and the third is still finishing its round. A parked lane keeps ◇
		// the way every lane state does and says what it is in the field on
		// the right, where a declared step count would otherwise have drawn
		// its meter; the header counts how far through the hold is.
		held := FanoutBlock{
			Elapsed: "48s",
			Lanes: []FanoutLane{
				{State: FanoutHeld, Name: "writer-1", Task: "docs/loop.md",
					Step: 3, Steps: 5, Tools: 7, Spend: "$0.03", Elapsed: "48s"},
				{State: FanoutHeld, Name: "writer-2", Task: "internal/agent/round.go",
					Tools: 4, Spend: "$0.02", Elapsed: "44s"},
				{State: FanoutRunning, Name: "reader-3", Task: "survey internal/ui",
					Tools: 2, Spend: "$0.01", Elapsed: "39s"},
			},
		}
		// A batch one of whose children delegated: the grandchildren are drawn
		// a column in behind the corner, the parent says how many are under
		// it, and the group floats whole on the request inside it — the
		// finished lane spawned first ends up below a running one.
		nested := FanoutBlock{
			Elapsed: "1m40s",
			Keys:    []TurnKey{{Key: keys.Bracket(keys.Draft.Agents), Label: "agents"}},
			Lanes: []FanoutLane{
				{State: FanoutDone, Name: "reader-2", Task: "survey internal/ui", Depth: 1,
					Tools: 8, Spend: "$0.02", Elapsed: "55s",
					Summary: "the rails and the frame are one component"},
				{State: FanoutRunning, Writes: true, Name: "writer-1", Task: "docs/loop.md", Depth: 1, Under: 2,
					Step: 3, Steps: 5, Tools: 14, Spend: "$0.05", Elapsed: "1m40s"},
				{State: FanoutBlocked, Name: "reviewer-1a", Task: "read the round change", Depth: 2,
					Tools: 2, Spend: "$0.01", Elapsed: "22s",
					Waiting: "waiting approval: read internal/agent/loop.go"},
				{State: FanoutRunning, Name: "tester-1b", Task: "run the package tests", Depth: 2,
					Tools: 1, Spend: "$0.01", Elapsed: "9s"},
			},
		}
		// Writers counting their own plans: one mid-way with the step it is on
		// after its task, one finished having marked five of its seven, and a
		// child with no plan whose budget's share stands alone beside the
		// spinner.
		planned := FanoutBlock{
			Elapsed: "2m05s",
			Lanes: []FanoutLane{
				{State: FanoutRunning, Writes: true, Name: "writer-1", Task: "docs/loop.md",
					Step: 3, Steps: 7, Planned: true, StepTitle: "wire the flag", BudgetPct: 41,
					Tools: 11, Spend: "$0.04", Elapsed: "2m05s"},
				{State: FanoutDone, Name: "writer-2", Task: "internal/agent/round.go",
					Step: 5, Steps: 7, Planned: true, BudgetPct: 63,
					Tools: 19, Spend: "$0.06", Elapsed: "1m52s", Summary: "the round cap is a pause"},
				{State: FanoutRunning, Name: "reader-3", Task: "survey internal/ui",
					BudgetPct: 12, Tools: 4, Spend: "$0.01", Elapsed: "58s"},
			},
		}
		// Three writers handed over at once over one file: the first runs and
		// the other two wait in spawn order, each naming the writer it follows.
		claimed := FanoutBlock{
			Elapsed: "31s",
			Lanes: []FanoutLane{
				{State: FanoutRunning, Writes: true, Name: "writer-1", Task: "docs/loop.md",
					Tools: 5, Spend: "$0.02", Elapsed: "31s"},
				{State: FanoutQueued, Name: "writer-2", Task: "docs/loop.md", Elapsed: "31s", Behind: "writer-1"},
				{State: FanoutQueued, Name: "writer-3", Task: "docs/loop.md", Elapsed: "31s", Behind: "writer-2"},
			},
		}
		// Four writers' test runs under two check slots: two run, and the
		// other two hold in front of theirs until a slot comes back.
		slotted := FanoutBlock{
			Elapsed: "1m12s",
			Lanes: []FanoutLane{
				{State: FanoutRunning, Writes: true, Name: "writer-1", Task: "internal/agent/loop.go",
					Tools: 9, Spend: "$0.03", Elapsed: "1m12s"},
				{State: FanoutRunning, Writes: true, Name: "writer-2", Task: "internal/agent/round.go",
					Tools: 7, Spend: "$0.02", Elapsed: "1m10s"},
				{State: FanoutHeld, Name: "writer-3", Task: "docs/loop.md", SlotWait: 2,
					Tools: 5, Spend: "$0.02", Elapsed: "1m08s"},
				{State: FanoutHeld, Name: "writer-4", Task: "internal/ui/rail.go", SlotWait: 2,
					Tools: 4, Spend: "$0.01", Elapsed: "1m05s"},
			},
		}
		return []golden.Panel{
			{Label: "mid-flight · one child is waiting on you, the session's spawn count on the header", View: flight.View(width)},
			{Label: "settled · one lane open on its report, one carrying a verdict, one failed naming its handoff, and no spawn count once nothing is live", View: settled.View(width)},
			{Label: "no declared step count · every lane spins", View: spinning.View(width)},
			{Label: "held · two children parked where you stopped them", View: held.View(width)},
			{Label: "a child that delegated · its lane says how many are under it", View: nested.View(width)},
			{Label: "writers on their own plans · steps in words and the budget's share, never one bar", View: planned.View(width)},
			{Label: "writers queued behind a claim · each waits for the writer it overlaps, in spawn order", View: claimed.View(width)},
			{Label: "writers taking turns at the check slots · two run their tests, two hold for a slot", View: slotted.View(width)},
			{Label: "at low · the header alone on one inset band row, saying who needs you", View: func() string {
				low := flight
				low.Low = true
				return low.View(width)
			}()},
			{Label: "at low · one done, one running, one blocked, each counted in its one state", View: FanoutBlock{
				Elapsed: "37s", Low: true,
				Lanes: []FanoutLane{
					{State: FanoutDone, Name: "reader-1", Task: "survey internal/ui", Elapsed: "21s"},
					{State: FanoutRunning, Writes: true, Name: "writer-2", Task: "docs/loop.md", Elapsed: "37s"},
					{State: FanoutBlocked, Name: "scout-3", Task: "other callers", Elapsed: "18s",
						Waiting: "waiting approval: read ../plugins/registry.go"},
				},
			}.View(width)},
		}
	})
}

// TestGolden_PlannedCard captures an approved plan as the card the
// transcript draws where it was approved, and the flat line each step the run
// finishes leaves under its own card. The plan of seven is past the card's
// ceiling, so the rows stand around the step in flight and the rest are
// counted with whether any of them write; the plan of four draws every step.
func TestGolden_PlannedCard(t *testing.T) {
	seven := PlannedCard{
		Files: 5, Reversible: "reversible", ReversibleTone: ToneSafe,
		Body: "Here is the order I will take. The three edits stop for you; everything else is read-only.",
		Steps: []PlannedStep{
			{Number: 1, Title: "Locate the round accounting", State: PlanStepDone, Does: "read only"},
			{Number: 2, Title: "Add a RoundsExhausted sentinel", State: PlanStepDone, Writes: true, File: "errors.go"},
			{Number: 3, Title: "Return it from runRound and handle it in Run", State: PlanStepRunning, Writes: true, File: "loop.go"},
			{Number: 4, Title: "Thread the sentinel through the loop", Writes: true, File: "loop.go"},
			{Number: 5, Title: "Survey the callers", Does: "read only"},
			{Number: 6, Title: "Run the agent tests", Does: "$ runs"},
			{Number: 7, Title: "Read the result back", Does: "read only"},
		},
	}
	four := PlannedCard{
		Files: 3, Reversible: "partly reversible", ReversibleTone: ToneNeutral,
		Body: "make the round limit recoverable",
		Steps: []PlannedStep{
			{Number: 1, Title: "Locate the round accounting", State: PlanStepDone, Does: "read only"},
			{Number: 2, Title: "Add a RoundsExhausted sentinel", State: PlanStepFailed, Writes: true, File: "errors.go"},
			{Number: 3, Title: "Return it from runRound", Writes: true, File: "loop.go", More: 1},
			{Number: 4, Title: "Drop the old round shim", Writes: true, Delete: true, File: "shim.go"},
		},
	}
	captureGolden(t, "planned-card", "planned card", goldenWidths, func(width int) []golden.Panel {
		open, low := seven, seven
		open.Open, low.Low = true, true
		return []golden.Panel{
			{Label: "a plan of seven mid-run · the rows around the step in flight, the rest counted", View: seven.View(width)},
			{Label: "a plan of four · every step, one failed, a delete says delete, in del", View: four.View(width)},
			{Label: "opened · every step of the seven", View: open.View(width)},
			{Label: "at low · the header alone on one inset band row", View: low.View(width)},
			{Label: "a step ticked · the flat line under its card", View: PlanTick{Number: 3, Of: 7,
				Title: "Return it from runRound and handle it in Run", WritesLeft: 2}.View(width)},
			{Label: "a step that broke · the same line, its mark in del", View: PlanTick{Number: 2, Of: 4,
				Title: "Add a RoundsExhausted sentinel", WritesLeft: 1, Failed: true}.View(width)},
		}
	})
}

// TestGolden_InspectorRail captures the rail at both ends of its range: the
// floor it takes at the width ladder's rung and the ceiling a wide terminal
// gives it. The axes worth capturing are which blocks are present, what a
// height too short to hold them all drops, and — across the two widths —
// that every block spends the extra columns on itself rather than leaving
// them as gap. The full rail carries an approved plan's PLAN checklist,
// which is also what gives THIS TURN's meter a denominator. The last two
// panels are the AGENTS block on its own as the session map, because it is
// the one block whose rows are not all the same kind of thing: the
// orchestrator, children in five states, the marked row, and the fold the
// finished ones go behind.
func TestGolden_InspectorRail(t *testing.T) {
	captureGolden(t, "inspector-rail", "inspector rail", []int{InspectorWidth, InspectorMaxWidth}, func(width int) []golden.Panel {
		full := InspectorRail{
			Summary: &InspectorSummary{
				Text:  "Wiring the round-limit pause into the chat model; the sentinel is in and the tests have not been run yet.",
				State: SummaryOnTarget, Round: 24,
			},
			Turn: &InspectorTurn{Step: 3, Steps: 4, Tools: 18, Running: true,
				Files: 3, Added: 30, Removed: 4},
			Plan: &InspectorPlan{
				Steps: []InspectorPlanStep{
					{Number: 1, Title: "Locate the round accounting", State: PlanStepDone, Elapsed: "6.2s"},
					{Number: 2, Title: "Add a RoundsExhausted sentinel", State: PlanStepFailed, Elapsed: "38.1s"},
					{Number: 3, Title: "Return it from runRound", State: PlanStepRunning},
					{Number: 4, Title: "Offer more rounds in the chat model", State: PlanStepQueued},
				},
				Done: 2, Drift: "1 off plan",
			},
			Todo: &InspectorTodo{
				Open: 5, Blocked: 1,
				Sprint: "rail-and-runner", SprintDone: 2, SprintTotal: 6,
				SprintItem: "rail-todo-block", SprintStage: "review",
				Rows: []InspectorTodoRow{
					{Slug: "rail-todo-block", Priority: "H", Grade: "M", State: TodoRunning, Note: "review 1/2"},
					{Slug: "add-todo-runner", Priority: "H", Grade: "L", State: TodoWaiting, Note: "needs rail-todo-block"},
					{Slug: "todo-add-extraction", Priority: "M", Grade: "M", State: TodoReady},
					{Slug: "headless-todo-run", Priority: "L", Grade: "M", State: TodoBlocked, Note: "blocked"},
				},
				More: 2,
			},
			Changes: &InspectorChanges{
				Files: []InspectorFile{
					{Path: "internal/agent/loop.go", Added: 18, Removed: 3, Turns: 3, ThisTurn: true},
					{Path: "internal/ui/chat/model.go", Added: 9, Removed: 1, ThisTurn: true},
				},
				Added: 27, Removed: 4,
			},
			Alerts: InspectorAlerts{
				{Label: "go test", Note: OutcomeExit(1), Runs: 2, Turn: 7},
			},
			Agents: []InspectorAgent{
				{Name: "orchestrator", Detail: "round 3 · streaming…", Spend: "$0.12",
					Self: true, Focused: true, State: FanoutRunning},
				{Name: "writer-1", Detail: "docs/loop.md", Spend: "$0.02", Tools: 4, State: FanoutRunning},
				{Name: "runner-2", Detail: "go test ./...", Spend: "$0.01", Step: 2, Steps: 3,
					State: FanoutBlocked},
				// Killed holding both a patch and a handoff: at the rail's
				// narrowest the line gives up the tool count and then the
				// keys, and keeps both kept things whole.
				{Name: "writer-3", Detail: "cancelled", Outcome: "killed", Spend: "$0.03", Tools: 3,
					State: FanoutFailed, PatchKept: true, Handoff: true},
			},
			Context: &InspectorContext{
				Pct: 62, Tokens: 124000, Window: 200000,
				Tokens1: "↑41.2k", Tokens2: "↓9.8k",
				Burn: []float64{1, 2, 3, 3, 4, 5, 5, 6},
			},
			Tools: &InspectorTools{Up: 2, Sources: []InspectorToolSource{
				{Name: "built-in", State: ToolSourceUp, Note: "18 tools"},
				{Name: "docs", State: ToolSourceUp, Note: "9 tools"},
				{Name: "linear", State: ToolSourceFailed, Note: "timeout"},
			}},
			// The session's bill on two models: its own turns and a child on
			// the session's, the classifier and the summary on the small one.
			// The rows add up to the total under them.
			Spend: &InspectorSpend{Turn: "$0.14", Session: "$1.86"},
		}
		quiet := InspectorRail{
			Turn:    &InspectorTurn{Tools: 2, Running: true},
			Context: &InspectorContext{Pct: 41, Tokens: 82000, Window: 200000, Estimated: true},
		}
		// Four turns deep, with the rail shorter than the list it has to show
		//: repeat edits collapse to one row carrying their turn
		// count, the rows this turn wrote survive the fold, the fold carries
		// the counts it took, and a suite that has failed in every turn since
		// turn 7 is one row saying since when and how many runs it has taken.
		session := InspectorRail{
			Turn: &InspectorTurn{Step: 1, Steps: 3, Running: true},
			Changes: &InspectorChanges{
				Files: []InspectorFile{
					{Path: "internal/agent/loop.go", Added: 21, Removed: 4, Turns: 3, ThisTurn: true},
					{Path: "internal/agent/loop_test.go", Added: 18, Turns: 2},
					{Path: "internal/ui/chat/model.go", Added: 9, Removed: 1, ThisTurn: true},
					{Path: "internal/agent/round.go", Added: 6, Removed: 2},
					{Path: "internal/tool/exec.go", Added: 4, Removed: 4},
					{Path: "internal/agent/errors.go", Added: 3, ThisTurn: true},
					{Path: "docs/loop.md", Added: 34},
					{Path: "go.mod", Added: 1},
				},
				Added: 96, Removed: 11,
			},
			Alerts: InspectorAlerts{
				{Label: "gofmt", Note: OutcomeExit(2), Runs: 3, Turn: 6, Turns: 1, Superseded: true},
				{Label: "go vet", Note: OutcomeExit(1), Turn: 6, Turns: 1, Superseded: true},
				{Label: "go test", Note: OutcomeExit(1), Runs: 5, Turn: 7, Turns: 3},
				{Label: "go build", Note: OutcomeExit(2), Turn: 9, Turns: 1},
			},
		}
		// Past the preset: a session that has written twelve files draws
		// eight of them however tall the rail is — the two this turn edited
		// again and the six edited most recently, in the order they were
		// first written — and the marker counts the rest with their lines.
		// The eight-file fixture above is exactly the preset and draws no
		// marker until the rail is shorter than it.
		sprawl := InspectorRail{
			Changes: &InspectorChanges{
				Files: []InspectorFile{
					{Path: "internal/agent/loop.go", Added: 21, Removed: 4, Turns: 3, ThisTurn: true, Last: 5},
					{Path: "internal/agent/loop_test.go", Added: 18, Turns: 2, Last: 3},
					{Path: "internal/agent/round.go", Added: 6, Removed: 2, Last: 1},
					{Path: "internal/tool/exec.go", Added: 4, Removed: 4, Last: 1},
					{Path: "internal/agent/errors.go", Added: 3, Last: 2},
					{Path: "docs/loop.md", Added: 34, Last: 2},
					{Path: "go.mod", Added: 1, Last: 3},
					{Path: "internal/ui/chat/model.go", Added: 9, Removed: 1, ThisTurn: true, Last: 5},
					{Path: "internal/ui/chat/view.go", Added: 12, Removed: 7, Last: 4},
					{Path: "internal/ui/chat/rail.go", Added: 5, Last: 4},
					{Path: "internal/ui/components/row.go", Added: 8, Removed: 3, Last: 4},
					{Path: "internal/ui/components/row_test.go", Added: 22, Last: 4},
				},
				Added: 143, Removed: 21,
			},
		}
		// A writer's patch made two scripts executable and moved not a byte.
		// There are no lines to count for that, so each row states the two
		// modes where it would state its counts and the heading has no total
		// to give — the block is what the session did to the workspace, and
		// a pair of zeros would say it did nothing.
		permissions := InspectorRail{
			Changes: &InspectorChanges{
				Files: []InspectorFile{
					{Path: "scripts/build.sh", Mode: "mode 0644 → 0755", ThisTurn: true},
					{Path: "scripts/release.sh", Mode: "mode 0600 → 0700", Turns: 2},
				},
			},
		}
		// After a commit: the block says what was banked and what is still
		// floating beside it, which are the two halves of "is any of this
		// safe yet". The reader's own file is named rather than counted,
		// because the promise a commit card made about it was a promise
		// about that file.
		banked := InspectorRail{
			Changes: &InspectorChanges{
				Files: []InspectorFile{
					{Path: "internal/agent/loop.go", Added: 21, Removed: 4, ThisTurn: true},
					{Path: "internal/agent/round.go", Added: 9, Removed: 0, ThisTurn: true},
				},
				Added:     30,
				Removed:   4,
				Committed: &InspectorCommit{SHA: "a41f2c9", Files: 3, Ahead: "2 ahead of origin/main"},
				Foreign:   []string{"README.md"},
			},
		}
		// A resume that still owns some of its files and has lost others:
		// the owned rows carry the mutation rail, the drifted path is
		// named separately rather than offered for undo or commit.
		resumed := InspectorRail{
			Changes: &InspectorChanges{
				Files: []InspectorFile{
					{Path: "internal/agent/loop.go", Added: 18, Removed: 3, Turns: 2},
				},
				Added:   18,
				Removed: 3,
				Foreign: []string{"internal/agent/round.go"},
			},
		}
		// A reading that has gone off the instruction, and one the session has
		// outrun. The drifting one is what auto-steering will
		// act on; here it is a row and nothing more.
		drifting := InspectorRail{
			Summary: &InspectorSummary{
				Text:   "Rewriting the README's install section.",
				State:  SummaryOffTarget,
				Reason: "docs were not part of the round-limit request",
				Round:  31,
			},
			Turn: &InspectorTurn{Tools: 9, Running: true},
		}
		stale := InspectorRail{
			Summary: &InspectorSummary{
				Text:  "Running the agent package's tests.",
				State: SummaryUnclear, Round: 12, Stale: true,
			},
			Turn: &InspectorTurn{Tools: 40, Running: true},
		}
		// Every state a source can be in, and one more than the block draws:
		// what is up, what is waiting on a person, what was left out on
		// purpose, what was tried and did not answer, and the fold.
		sources := InspectorRail{
			Tools: &InspectorTools{
				Sources: []InspectorToolSource{
					{Name: "built-in", State: ToolSourceUp, Note: "18 tools"},
					{Name: "docs", State: ToolSourceUp, Note: "9 tools"},
					{Name: "tracker", State: ToolSourceBlocked, Note: "untrusted"},
					{Name: "linear", State: ToolSourceFailed, Note: "401 Unauthorized"},
				},
				Up:   3,
				More: 1,
			},
		}
		// A server that broke with a reason longer than the rail: the note
		// is cut from its end and the server's name stays whole.
		broke := InspectorRail{
			Tools: &InspectorTools{
				Sources: []InspectorToolSource{
					{Name: "built-in", State: ToolSourceUp, Note: "18 tools"},
					{Name: "tracker", State: ToolSourceFailed,
						Note: `server tracker: exec: "tracker-mcp-not-installed": executable file not found in $PATH`},
				},
				Up: 1,
			},
		}
		// The session has just opened and every server is still connecting:
		// each row's note is the seconds since its connect began, and the
		// heading counts only what is up.
		starting := InspectorRail{
			Tools: &InspectorTools{
				Sources: []InspectorToolSource{
					{Name: "built-in", State: ToolSourceUp, Note: "18 tools"},
					{Name: "docs", State: ToolSourceStarting, Note: "3.1s"},
					{Name: "linear", State: ToolSourceStarting, Note: "3.1s"},
					{Name: "tracker", State: ToolSourceStarting, Note: "3.1s"},
				},
				Up: 1,
			},
		}
		// One answered and one ran out its bound: each row turned when its
		// connect ended, beside one still starting.
		turned := InspectorRail{
			Tools: &InspectorTools{
				Sources: []InspectorToolSource{
					{Name: "built-in", State: ToolSourceUp, Note: "18 tools"},
					{Name: "docs", State: ToolSourceUp, Note: "9 tools"},
					{Name: "linear", State: ToolSourceStarting, Note: "14s"},
					{Name: "tracker", State: ToolSourceFailed, Note: "timeout"},
				},
				Up: 2,
			},
		}
		// Past four rows the healthy ones fold first: a starting row keeps
		// its place beside the failure.
		foldStarting := InspectorRail{
			Tools: &InspectorTools{
				Sources: []InspectorToolSource{
					{Name: "built-in", State: ToolSourceUp, Note: "18 tools"},
					{Name: "linear", State: ToolSourceStarting, Note: "41s"},
					{Name: "tracker", State: ToolSourceFailed, Note: "timeout"},
					{Name: "slack", State: ToolSourceStarting, Note: "41s"},
				},
				Up:   3,
				More: 2,
			},
		}
		// The recall budget left memories out of the prompt, and this is the
		// only place that says so. The session has no external source, so the
		// block is here for that row alone.
		omitted := InspectorRail{
			Tools: &InspectorTools{
				Sources: []InspectorToolSource{
					{Name: "built-in", State: ToolSourceUp, Note: "18 tools"},
				},
				Up:            1,
				MemoryOmitted: 3,
			},
		}
		// The whole run as a map: the orchestrator, two children still
		// working, one waiting on an answer, and four that have stopped —
		// two kept for their outcomes and two folded behind the count. The
		// keyboard is in the second writer, so its row carries the mark, and
		// the mark is the only thing on the rail saying which session the
		// other blocks are about.
		mapped := InspectorRail{
			Agents: []InspectorAgent{
				{Name: "orchestrator", Detail: "round 3 · waiting on you", Spend: "$0.12",
					Self: true, State: FanoutBlocked},
				{Name: "writer-1", Detail: "wrote the loop's two files", Spend: "$0.06",
					Outcome: "done", State: FanoutDone},
				{Name: "writer-2", Detail: "internal/ui/chat/model.go", Spend: "$0.04",
					Tools: 11, Focused: true, State: FanoutRunning},
				{Name: "writer-3", Detail: "its worktree was dirty", Spend: "$0.01",
					Outcome: "failed", State: FanoutFailed},
				{Name: "runner-4", Detail: "go build ./...", Spend: "$0.02",
					Step: 2, Steps: 3, State: FanoutRunning},
				{Name: "reviewer-5", Detail: "waiting approval: apply patch", Spend: "$0.03",
					State: FanoutBlocked},
				{Name: "reader-6", Detail: "read 9 files", Spend: "$0.01",
					Outcome: "done", State: FanoutDone},
				{Name: "reader-7", Detail: "nothing under that path", Spend: "$0.01",
					Outcome: "done", State: FanoutDone},
			},
		}
		// The map with everything a child can be about to want from you: one
		// waiting on an answer, which is why it is drawn directly under the
		// orchestrator rather than fourth; one past half the tokens it was
		// given, whose lane is the budget rather than a spinner; one told
		// twice this turn that it has left its task; one that failed leaving
		// a record a replacement could resume from; and one a child started
		// rather than the session, drawn a column in behind the corner. The
		// trailer under them all names the keys that reach them.
		reach := InspectorRail{
			Agents: []InspectorAgent{
				{Name: "orchestrator", Detail: "round 6 · streaming…", Spend: "$0.21",
					Self: true, Focused: true, State: FanoutRunning},
				{Name: "writer-1", Detail: "docs/loop.md", Spend: "$0.09", Tools: 4,
					Fresh: 210_000, Budget: 300_000, Depth: 1, State: FanoutRunning},
				{Name: "runner-2", Detail: "go test ./internal/agent/...", Spend: "$0.04",
					Tools: 12, Steers: 2, Depth: 1, State: FanoutRunning},
				{Name: "reviewer-3", Detail: "waiting approval: apply patch", Spend: "$0.02",
					Depth: 1, State: FanoutBlocked},
				{Name: "writer-4", Detail: "token budget exceeded", Spend: "$0.07",
					Outcome: "failed", Handoff: true, Depth: 1, State: FanoutFailed},
				{Name: "reader-5", Detail: "internal/agent/round.go", Spend: "$0.01",
					Tools: 3, Depth: 2, State: FanoutRunning},
			},
		}
		// A writer killed with work in its copy of the checkout: the patch is
		// kept rather than discarded with the copy, and the line under the
		// row says so with the manager's key, ahead of the handoff it also
		// left (docs/capabilities/subagents.md#a-failed-child-leaves-a-handoff).
		killed := InspectorRail{
			Agents: []InspectorAgent{
				{Name: "orchestrator", Detail: "round 6 · streaming…", Spend: "$0.21",
					Self: true, Focused: true, State: FanoutRunning},
				{Name: "writer-1", Detail: "cancelled", Spend: "$0.03", Tools: 4,
					Outcome: "failed", Handoff: true, PatchKept: true, Depth: 1, State: FanoutFailed},
				{Name: "writer-2", Detail: "internal/agent/round.go", Spend: "$0.02",
					Tools: 3, Depth: 1, State: FanoutRunning},
			},
		}
		// The same map with a queued child added and the rail three rows
		// short of it: the trailer goes first, then the child that never
		// started, then the line under the child that stopped — its name row
		// stays, because the working child it started hangs off it — and
		// every working row is still there. The queued child is a level down,
		// beside reader-5, because the level above already has its preset of
		// live children and would fold it whatever the height; this panel is
		// about what the height takes.
		reachShort := reach
		reachShort.Agents = append(append([]InspectorAgent{}, reach.Agents...),
			InspectorAgent{Name: "reader-6", Detail: "waiting for a slot", Depth: 2,
				State: FanoutQueued})
		// The map while a hold lands. The hold is the session's and reaches
		// every child, but each one parks at its own boundary, so two rows
		// have got there and one has not — and the heading counts the parks
		// the way the fan-out header does. A parked child says so in the field
		// a finished child puts the word it ended on in: it has stopped
		// without having ended, and a row drawing motion beside it would be
		// drawing the one thing the hold was pressed to stop. The detail is
		// the sentence the supervisor really hands a parked child, so the
		// capture shows the row saying the word once rather than twice.
		parked := InspectorRail{
			Agents: []InspectorAgent{
				{Name: "orchestrator", Detail: "round 4 · holding after this round",
					Spend: "$0.14", Self: true, Focused: true, State: FanoutRunning},
				{Name: "writer-1", Detail: "held · waiting for release", Spend: "$0.05", Tools: 6,
					Outcome: "held", Depth: 1, State: FanoutHeld},
				{Name: "writer-2", Detail: "held · waiting for release", Spend: "$0.03",
					Tools: 4, Outcome: "held", Depth: 1, State: FanoutHeld},
				{Name: "reader-3", Detail: "survey internal/ui", Spend: "$0.01", Tools: 2,
					Depth: 1, State: FanoutRunning},
			},
		}
		// Two writers' test runs holding the session's two check slots and a
		// third parked in front of its own: the row says it is waiting, and
		// the line under it says for what.
		slotted := InspectorRail{
			Agents: []InspectorAgent{
				{Name: "orchestrator", Detail: "round 3 · streaming…", Spend: "$0.12",
					Self: true, Focused: true, State: FanoutRunning},
				{Name: "writer-1", Detail: "go test ./internal/agent", Spend: "$0.04", Tools: 9,
					Depth: 1, State: FanoutRunning},
				{Name: "writer-2", Detail: "go test ./internal/ui", Spend: "$0.03", Tools: 7,
					Depth: 1, State: FanoutRunning},
				{Name: "writer-3", Detail: "waiting for a check slot (2 running)", Spend: "$0.02", Tools: 5,
					Outcome: "waiting", SlotWait: 2, Depth: 1, State: FanoutHeld},
			},
		}
		// A failed sibling beside a nested pair whose grandchild is waiting on
		// an answer. The request floats the pair to the top as one subtree,
		// so the grandchild's corner still hangs off its own parent and the
		// failure stays in its place below them rather than between them.
		subtree := InspectorRail{
			Agents: []InspectorAgent{
				{Name: "orchestrator", Detail: "round 5 · streaming…", Spend: "$0.18",
					Self: true, Focused: true, State: FanoutRunning},
				{Name: "writer-1", Detail: "its worktree was dirty", Spend: "$0.02",
					Outcome: "failed", Depth: 1, State: FanoutFailed},
				{Name: "writer-2", Detail: "internal/agent/loop.go", Spend: "$0.04",
					Tools: 5, Depth: 1, State: FanoutRunning},
				{Name: "writer-3", Detail: "docs/loop.md", Spend: "$0.03",
					Tools: 3, Depth: 1, State: FanoutRunning},
				{Name: "reader-3a", Detail: "waiting approval: read ../plugins", Spend: "$0.01",
					Depth: 2, State: FanoutBlocked},
			},
		}
		// A writer counting its own plan: the steps in words, where a declared
		// count draws its bar, and the share of its budget beside them.
		planned := InspectorRail{
			Agents: []InspectorAgent{
				{Name: "orchestrator", Detail: "round 6 · streaming…", Spend: "$0.11",
					Self: true, Focused: true, State: FanoutRunning},
				{Name: "writer-1", Detail: "docs/loop.md", Spend: "$0.04", Tools: 11,
					Step: 3, Steps: 7, Planned: true, Fresh: 123_000, Budget: 300_000,
					Depth: 1, State: FanoutRunning},
				{Name: "writer-2", Detail: "internal/agent/round.go", Spend: "$0.02", Tools: 5,
					Step: 1, Steps: 4, Depth: 1, State: FanoutRunning},
			},
		}
		// A reader that had answered, handed a follow-up: its row is running
		// again, and the line under it is the question rather than the task.
		following := InspectorRail{
			Agents: []InspectorAgent{
				{Name: "orchestrator", Detail: "round 4 · streaming…", Spend: "$0.09",
					Self: true, Focused: true, State: FanoutRunning},
				{Name: "reader-1", Detail: "follow-up · which component owns the rail?",
					Spend: "$0.04", Tools: 12, Depth: 1, State: FanoutRunning},
				{Name: "writer-2", Detail: "wrote the loop's two files", Spend: "$0.06",
					Outcome: "done", Depth: 1, State: FanoutDone},
			},
		}
		// A fan-out of nine writers: the map draws the three newest, which is
		// the preset, and the marker counts the six older ones and says they
		// are still running — the rail counts a wide fan-out and the manager
		// lists it.
		wide := InspectorRail{
			Agents: append([]InspectorAgent{
				{Name: "orchestrator", Detail: "round 4 · streaming…", Spend: "$0.16",
					Self: true, Focused: true, State: FanoutRunning},
			}, func() []InspectorAgent {
				var writers []InspectorAgent
				for i := 1; i <= 9; i++ {
					writers = append(writers, InspectorAgent{Name: fmt.Sprintf("writer-%d", i),
						Detail: fmt.Sprintf("internal/lane%d/lane.go", i), Spend: "$0.02",
						Tools: 10 - i, Depth: 1, State: FanoutRunning})
				}
				return writers
			}()...),
		}
		// Three writers working and two reviewers waiting on an answer. The
		// waiting rows never fold and take their places in the preset first,
		// so the newest writer is the one working row left beside them and
		// the two older writers are what the marker counts.
		waitingWide := InspectorRail{
			Agents: []InspectorAgent{
				{Name: "orchestrator", Detail: "round 4 · streaming…", Spend: "$0.16",
					Self: true, Focused: true, State: FanoutRunning},
				{Name: "writer-1", Detail: "internal/agent/loop.go", Spend: "$0.04",
					Tools: 6, Depth: 1, State: FanoutRunning},
				{Name: "writer-2", Detail: "internal/agent/round.go", Spend: "$0.03",
					Tools: 4, Depth: 1, State: FanoutRunning},
				{Name: "reviewer-3", Detail: "waiting approval: apply patch", Spend: "$0.02",
					Depth: 1, State: FanoutBlocked},
				{Name: "writer-4", Detail: "docs/loop.md", Spend: "$0.01",
					Tools: 2, Depth: 1, State: FanoutRunning},
				{Name: "reviewer-5", Detail: "waiting approval: delete a file", Spend: "$0.01",
					Depth: 1, State: FanoutBlocked},
			},
		}
		// The block on its own, at the three shapes it has: one thing broken
		// and nothing behind it; the cap, with an older live alert and eight
		// answered ones behind the marker; and a session whose failures have
		// all been answered, where the block is not drawn at all and the
		// changeset has the rows back.
		alerting := InspectorRail{
			Turn:   &InspectorTurn{Tools: 6, Running: true},
			Alerts: InspectorAlerts{{Label: "go build", Note: OutcomeExit(2), Turn: 4}},
		}
		crowded := InspectorRail{
			Turn: &InspectorTurn{Tools: 31, Running: true},
			Alerts: append(func() InspectorAlerts {
				var answered InspectorAlerts
				for i := range 8 {
					answered = append(answered, InspectorAlert{
						Label: "go test", Note: OutcomeExit(1), Turn: int64(i + 1), Superseded: true})
				}
				return answered
			}(), InspectorAlerts{
				{Label: "golangci-lint run", Note: OutcomeExit(1), Turn: 9},
				{Label: "gofmt", Note: OutcomeExit(2), Runs: 3, Turn: 10},
				{Label: "go build", Note: OutcomeExit(2), Turn: 11},
			}...),
			Changes: &InspectorChanges{
				Files: []InspectorFile{
					{Path: "internal/agent/loop.go", Added: 21, Removed: 4, ThisTurn: true},
					{Path: "internal/agent/round.go", Added: 6, Removed: 2},
				},
				Added: 27, Removed: 6,
			},
		}
		answered := InspectorRail{
			Turn: &InspectorTurn{Tools: 31, Files: 2, Added: 27, Removed: 6},
			Alerts: InspectorAlerts{
				{Label: "go test", Note: OutcomeExit(1), Runs: 4, Turn: 10, Superseded: true},
				{Label: "gofmt", Note: OutcomeExit(2), Runs: 3, Turn: 10, Superseded: true},
			},
			Changes: crowded.Changes,
		}
		// SPEND alone: the heading and the session total, and nothing between
		// them; the shares by model are /stats's.
		oneModel := InspectorRail{
			Spend: &InspectorSpend{Turn: "$0.41", Session: "$12.36"},
		}
		// A turn that has just closed: THIS TURN at rest on what the turn
		// did, and SPEND's heading still carrying what the turn cost — the
		// figure its close row states — until the next turn opens.
		closed := InspectorRail{
			Turn:    &InspectorTurn{Step: 2, Tools: 9, Files: 2, Added: 18, Removed: 6},
			Context: &InspectorContext{Pct: 38, Tokens: 76000, Window: 200000},
			Spend:   &InspectorSpend{Turn: "$0.0870", Session: "$0.4120"},
		}
		return []golden.Panel{
			{Label: "every block, unbounded height", View: full.View(width, 0)},
			{Label: "spend · the heading and the session total", View: oneModel.View(width, 0)},
			{Label: "a turn just closed · the heading keeps the turn's figure until the next opens",
				View: closed.View(width, 0)},
			{Label: "every block, height 16 (truncating)", View: full.View(width, 16)},
			{Label: "blocks with nothing to say are omitted", View: quiet.View(width, 0)},
			{Label: "eight files, four turns deep", View: session.View(width, 0)},
			{Label: "the rail is shorter than the list (height 14)", View: session.View(width, 14)},
			{Label: "twelve files · the preset draws eight and counts the rest", View: sprawl.View(width, 0)},
			{Label: "a change of permissions has no lines to count", View: permissions.View(width, 0)},
			{Label: "banked · what was committed, and what is still yours", View: banked.View(width, 0)},
			{Label: "resumed · owned files, and a drifted file named separately", View: resumed.View(width, 0)},
			{Label: "a reading that has left the instruction", View: drifting.View(width, 0)},
			{Label: "a reading the session has outrun", View: stale.View(width, 0)},
			{Label: "where the tools came from, and which answered", View: sources.View(width, 0)},
			{Label: "a server that broke keeps its name and cuts its note", View: broke.View(width, 0)},
			{Label: "every server still starting, each with its seconds", View: starting.View(width, 0)},
			{Label: "a starting server beside one that answered and one that timed out", View: turned.View(width, 0)},
			{Label: "the fold keeps every starting row before any that is up", View: foldStarting.View(width, 0)},
			{Label: "memories the recall budget could not carry", View: omitted.View(width, 0)},
			{Label: "the session map · the keyboard is in writer-2", View: mapped.View(width, 0)},
			{Label: "the map with the rail shorter than it (height 12)", View: mapped.View(width, 12)},
			{Label: "a fan-out of five · blocked, near its budget, off task, failed, nested",
				View: reach.View(width, 0)},
			{Label: "the map while a hold lands · two children parked, one not yet",
				View: parked.View(width, 0)},
			{Label: "a writer waiting for a check slot · two checks run, and its row says what it waits for",
				View: slotted.View(width, 0)},
			{Label: "a writer on its own plan · three of seven steps and its budget's share",
				View: planned.View(width, 0)},
			{Label: "a finished child taking a follow-up · running again, on the question",
				View: following.View(width, 0)},
			{Label: "a failed sibling beside a nested pair · the subtree moves whole",
				View: subtree.View(width, 0)},
			{Label: "a killed writer · its patch is kept, and enter reviews it",
				View: killed.View(width, 0)},
			{Label: "nine writers · the preset draws three, and the marker says the rest are running",
				View: wide.View(width, 0)},
			{Label: "three writers and two waiting · the waiting rows stay, the older writers fold",
				View: waitingWide.View(width, 0)},
			{Label: "the same map three rows short · what it gives up, in order",
				View: reachShort.View(width, len(reachShort.Lines(width, 0))-3)},
			{Label: "one command broken · the block above the changeset", View: alerting.View(width, 0)},
			{Label: "three standing and eight answered · two draw, the rest count",
				View: crowded.View(width, 0)},
			{Label: "the same session with the rail shorter than it (height 10)",
				View: crowded.View(width, 10)},
			{Label: "every alert answered · the block goes and the files stay",
				View: answered.View(width, 0)},
		}
	})
}

// TestGolden_InspectorSteps captures the STEPS block where it sits — under
// THIS TURN and above CHANGES, in the place PLAN takes when an approved plan
// is being executed — at the rail width each terminal width is given. A
// session with no list draws no block at all, never zero of zero; a list
// reads as the count and the step it is on; a revision keeps the finished
// steps in the count; and a list whose every step is marked states the count
// and nothing that says the task is finished
// (docs/interface/surfaces.md#the-inspector-rail).
func TestGolden_InspectorSteps(t *testing.T) {
	captureBoundedGolden(t, "inspector-steps", "inspector rail · steps", goldenWidths, func(width int) []golden.Panel {
		rail := func(steps *InspectorSteps) InspectorRail {
			return InspectorRail{
				Turn:  &InspectorTurn{Tools: 7, Running: true, Files: 1, Added: 12, Removed: 2},
				Steps: steps,
				Changes: &InspectorChanges{
					Files: []InspectorFile{{Path: "internal/agent/loop.go", Added: 12, Removed: 2, ThisTurn: true}},
					Added: 12, Removed: 2,
				},
			}
		}
		w := InspectorWidthFor(width)
		const h = 14
		return []golden.Panel{
			{Label: "no list · a short task declares none, and the rail draws nothing for it", View: rail(nil).View(w, h)},
			{Label: "a list with two done · the count and the step it is on", View: rail(&InspectorSteps{Done: 2, Total: 4, Current: "Return it from runRound"}).View(w, h)},
			{Label: "a revised list · the finished steps stay counted, the new ones follow", View: rail(&InspectorSteps{Done: 2, Total: 5, Current: "Add the flag to the loop options"}).View(w, h)},
			{Label: "every step marked · the count, and nothing saying the task is done", View: rail(&InspectorSteps{Done: 3, Total: 3}).View(w, h)},
		}
	})
}

// TestGolden_PlanCard captures the plan card: the priced step list with
// its computed summary, a plan whose radius is the one worth reading twice,
// the height bound that counts the steps it drops, and the prose fallback for
// a plan that never adopted the shape.
func TestGolden_PlanCard(t *testing.T) {
	captureGolden(t, "plan-card", "plan card", goldenWidths, func(width int) []golden.Panel {
		card := func(mut func(*PlanCard)) string {
			c := PlanCard{
				Title: "Plan · make the round limit recoverable",
				Chip:  "4 steps",
				Steps: []PlanStep{
					{Number: 1, Title: "Locate the round accounting",
						Detail: "internal/agent/loop.go · internal/agent/round.go",
						Kind:   "read only", KindTone: ToneSafe},
					{Number: 2, Title: "Add a RoundsExhausted sentinel",
						Detail: "internal/agent/errors.go · new type, no signature changes",
						Kind:   "✎ creates 1 file"},
					{Number: 3, Title: "Return it from runRound and handle it in Run",
						Detail: "internal/agent/loop.go · 2 hunks", Kind: "✎ edits 1 file"},
					{Number: 4, Title: "Offer more rounds in the chat model",
						Detail: "internal/ui/chat/model.go · one case in the update switch",
						Kind:   "✎ edits 1 file"},
				},
				Summary: []PlanFact{
					{Text: "3 files touched"},
					{Text: "no deletes", Tone: ToneSafe},
					{Text: "no network", Tone: ToneSafe},
					{Text: "reversible", Tone: ToneSafe},
				},
				SummaryDetail: "every file is tracked in git",
				Options: []SelectOption{
					{Label: "Run the whole plan — accept edits mode",
						Desc: "edits apply as they come; commands and other actions still ask"},
					{Label: "Run it unattended — auto mode",
						Desc: "edits and allowlisted commands run; the classifier judges the rest"},
					{Label: "Step through it — manual approvals",
						Desc: "every edit and every command asks you first"},
					{Label: "Keep planning — tell me what to change",
						Desc: "stays in plan mode; the plan keeps its place in the conversation"},
					{Label: "Reject the plan", Desc: "nothing runs and the session stays in plan mode"},
				},
				HintKeys: []KeyOffer{{Key: "[↑↓/jk]", Label: "move"}, {Key: "[enter]", Label: "select"},
					{Key: "[1–5]", Label: "jump"}, keyOfferAs(keys.Plan.Save, "save"),
					keyOfferAs(keys.Wait.NewSession, NewSessionCarryPlan()),
					keyOfferAs(keys.Plan.Implement, "implement in a new session — accept edits mode"),
					keyOfferAs(keys.Select.Cancel, EscWaits)},
			}
			mut(&c)
			return c.View(width)
		}
		return []golden.Panel{
			{Label: "priced steps · the first option focused", View: card(func(c *PlanCard) {})},
			{Label: "focus moved · only the focused option explains itself", View: card(func(c *PlanCard) {
				c.Focus = 2
			})},
			{Label: "a radius worth reading twice", View: card(func(c *PlanCard) {
				c.Steps[3] = PlanStep{Number: 4, Title: "Drop the old round shim",
					Detail: "internal/agent/shim.go", Kind: "✎ deletes 1 file", KindTone: ToneRisk}
				c.Summary = []PlanFact{
					{Text: "4 files touched"},
					{Text: "deletes 1 file", Tone: ToneRisk},
					{Text: "network needed", Tone: ToneOpen},
					{Text: "partly reversible", Tone: ToneNeutral},
				}
				c.SummaryDetail = "3 of 4 files tracked in git"
			})},
			{Label: "bounded · the steps it cannot fit are counted", View: card(func(c *PlanCard) {
				c.MaxLines = 18
			})},
			{Label: "too short for a single step · says so rather than counting more than none", View: card(func(c *PlanCard) {
				c.MaxLines = 14
			})},
			{Label: "no structure · prose with the same options below it", View: card(func(c *PlanCard) {
				c.Title, c.Chip = "Plan ready", ""
				c.Steps, c.Summary, c.SummaryDetail = nil, nil, ""
				c.Prose = []string{
					"I'd add a sentinel error to the agent package and return it from",
					"the round loop, then handle it in the chat model so the user is",
					"offered more rounds instead of the turn simply stopping.",
				}
			})},
		}
	})
}

// TestGolden_StartScreen captures the first-contact screen: the facts
// a session already knows, the two notes under them, the three offers with
// the pointer on one, and the screen the reader is left with once typing has
// dismissed the list.
func TestGolden_StartScreen(t *testing.T) {
	captureGolden(t, "start-screen", "first-contact screen", goldenWidths, func(width int) []golden.Panel {
		screen := func(mut func(*StartScreen)) string {
			s := StartScreen{
				Facts: []StartFact{
					{Text: "go 1.24"},
					{Text: "3 files changed", Tone: ToneOpen},
					{Text: "41 packages"},
				},
				Notes: []StartNote{
					{Label: "context", Value: "AGENTS.md", Detail: "in the system prompt"},
					{Label: "gate", Value: "default", Detail: "vet, test · runs without asking"},
				},
				Lead: "Some things worth doing first:",
				Suggestions: []StartSuggestion{
					{Title: "pick up (last session)", Detail: "7 turns · $0.42 · 4m ago"},
					{Glyph: "⚙", Title: "explain what changed in the working tree",
						Detail: "reads only, no writes"},
					{Glyph: "⚙", Title: "run the default quality gate and triage what fails",
						Detail: "one approval, then it reports back"},
				},
				Hint: []KeyOffer{
					{Key: "[↑↓]", Label: "choose"},
					{Key: "[enter]", Label: "start"},
					{Key: "[ctrl+/]", Label: "find"},
				},
				Typing: "or just type what you want",
			}
			mut(&s)
			return s.View(width)
		}
		return []golden.Panel{
			{Label: "first contact · the pointer on the resume offer", View: screen(func(s *StartScreen) {})},
			{Label: "pointer moved to the offer that costs an approval", View: screen(func(s *StartScreen) {
				s.Focus = 2
			})},
			{Label: "nothing to pick up · a clean tree in a project with no gate", View: screen(func(s *StartScreen) {
				s.Facts[1] = StartFact{Text: "clean tree", Tone: ToneSafe}
				s.Notes = []StartNote{
					{Label: "context", Value: "nothing read", Detail: "no .shhh/project.md or AGENTS.md up the tree"},
					{Label: "gate", Value: "not configured", Detail: ".shhh/quality.json"},
				}
				s.Suggestions = []StartSuggestion{
					{Glyph: "⚙", Title: "walk me through what this project does", Detail: "reads only, no writes"},
					{Glyph: "⚙", Title: "summarise the last ten commits", Detail: "reads only, no writes"},
					{Glyph: "⚙", Title: "run go test ./... and triage the failures",
						Detail: "one approval, then it reports back"},
				}
			})},
			{Label: "somebody else is in this checkout too", View: screen(func(s *StartScreen) {
				// First, and the line drops from the right, so this panel is
				// also what shows the package count going before it does.
				s.Facts = append([]StartFact{
					{Text: "another session open here since 10:32", Tone: ToneOpen}}, s.Facts...)
			})},
			{Label: "the first session · three keys above the key row, once", View: screen(func(s *StartScreen) {
				s.FirstRun = startFirstRunFixture
			})},
			{Label: "typing dismissed the list · the facts stay", View: screen(func(s *StartScreen) {
				s.Suggestions, s.Lead, s.Hint, s.Typing = nil, "", nil, ""
			})},
			{Label: "typing on the first session · the three keys stay", View: screen(func(s *StartScreen) {
				s.FirstRun = startFirstRunFixture
				s.Suggestions, s.Lead, s.Hint, s.Typing = nil, "", nil, ""
			})},
		}
	})
}

// TestGolden_StartFace captures the face the first-contact screen wears at
// each width and on either side of the height at which it can afford three
// rows: the wordmark with the working label's own birth mark trailing off it,
// and the one-row name in the texture the short pane gets instead.
//
// The mono pair is the point of capturing it at all. The face carries no fact
// the screen does not state under it, so a palette with two greys to spend
// declines the whole of it — and the mono sheets are where that is visible
// rather than asserted.
func TestGolden_StartFace(t *testing.T) {
	captureGolden(t, "start-face", "the start screen's face", goldenWidths, func(width int) []golden.Panel {
		screen := func(height int) string {
			return StartScreen{
				Height: height,
				Facts: []StartFact{
					{Text: "go 1.24"},
					{Text: "3 files changed", Tone: ToneOpen},
					{Text: "41 packages"},
				},
				Notes: []StartNote{
					{Label: "context", Value: "AGENTS.md", Detail: "in the system prompt"},
					{Label: "gate", Value: "default", Detail: "vet, test · runs without asking"},
				},
				Lead: "Some things worth doing first:",
				Suggestions: []StartSuggestion{
					{Title: "pick up (last session)", Detail: "7 turns · $0.42 · 4m ago"},
					{Glyph: "⚙", Title: "explain what changed in the working tree",
						Detail: "reads only, no writes"},
				},
				Hint: []KeyOffer{
					{Key: "[↑↓]", Label: "choose"},
					{Key: "[enter]", Label: "start"},
				},
				Typing: "or just type what you want",
			}.View(width)
		}
		return []golden.Panel{
			{Label: "a pane with rows to spare for a face", View: screen(startFaceHeight)},
			{Label: "a pane one row short of that", View: screen(startFaceHeight - 1)},
		}
	})
}

// TestGolden_ExitBanner captures the bookend of the first-contact screen
// : the lines the terminal keeps once the alt screen has taken
// the session away. The four states are the ones the host can hand it — a
// priced sitting, an unpriced one, a name long enough to work the row's
// ladder, and a conversation nothing could be written for.
func TestGolden_ExitBanner(t *testing.T) {
	captureGolden(t, "exit-banner", "exit banner", goldenWidths, func(width int) []golden.Panel {
		banner := func(mut func(*ExitBanner)) string {
			b := ExitBanner{Session: "(last session)", Turns: 12, Spend: "$0.42",
				Resume: "shhh code --continue"}
			mut(&b)
			return b.View(width)
		}
		return []golden.Panel{
			{Label: "the ordinary exit · the slot, the sitting, the way back",
				View: banner(func(b *ExitBanner) {})},
			{Label: "unpriced · tokens, never a made-up zero",
				View: banner(func(b *ExitBanner) { b.Spend = "~48.1k tok" })},
			{Label: "nothing spent · the row goes rather than reading $0.00",
				View: banner(func(b *ExitBanner) { b.Turns, b.Spend = 1, "" })},
			{Label: "a long name · the count drops before the name clips",
				View: banner(func(b *ExitBanner) { b.Session = "refactor-the-round-accounting-and-its-checkpoints" })},
			{Label: "nothing could be saved · no slot named, no command offered",
				View: banner(func(b *ExitBanner) { b.Unsaved = true })},
		}
	})
}

// TestGolden_AttachmentChips captures the staged strip at every
// width: one chip per kind so the three marks are on the sheet together, and
// the two rungs the row descends as it runs out of room — chips given up
// whole from the end and counted where they stood, then the last chip's name
// clipping like any other field.
//
// The sheet is what the mono pair is read against: the strip is drawn in body
// text and dim, so the mark is the whole of what tells an image from a PDF,
// and the two files must read as differently in the mono capture as in the
// coloured one (invariant 1).
func TestGolden_AttachmentChips(t *testing.T) {
	captureGolden(t, "attachment-chips", "staged attachment chips", goldenWidths, func(width int) []golden.Panel {
		strip := func(chips ...AttachmentChip) string { return AttachmentChips(chips, width) }
		shot := AttachmentChip{Kind: ChipImage, Handle: "Image#1", Name: "shot.png", Size: "412 KB"}
		notes := AttachmentChip{Kind: ChipText, Handle: "File#1", Name: "notes.md", Size: "2 KB", Lines: 84}
		spec := AttachmentChip{Kind: ChipDocument, Handle: "File#2", Name: "spec.pdf", Size: "1.1 MB"}
		paste := AttachmentChip{Kind: ChipText, Handle: "Paste#1", Name: "paste-1.txt", Size: "4 KB", Lines: 178}
		clip := func(n int, size string) AttachmentChip {
			return AttachmentChip{Kind: ChipImage, Handle: "Image#" + strconv.Itoa(n), Name: "clipboard.png", Size: size}
		}
		return []golden.Panel{
			{Label: "one image · the mark, the handle, the name, the size", View: strip(shot)},
			{Label: "a staged paste · the height is the half a name cannot carry",
				View: strip(paste)},
			{Label: "three pictures and a file · the names go first, the handles last",
				View: strip(clip(1, "412 KB"), clip(2, "380 KB"), clip(3, "96 KB"), notes)},
			{Label: "one of each kind · only the text counts lines", View: strip(shot, notes, spec)},
			{Label: "more than the row can hold · names, then whole chips, then a count",
				View: strip(shot, notes, spec, clip(2, "380 KB"), clip(3, "96 KB"), paste, clip(4, "1.2 MB"))},
			{Label: "a long name · clipped at the head, and the handle is never clipped",
				View: strip(AttachmentChip{Kind: ChipImage, Handle: "Image#1",
					Name: "screenshot-2026-08-29-at-14-02-11.png", Size: "412 KB"}, notes)},
		}
	})
}

// TestGolden_AttachmentView captures the staged attachment preview at every
// width, in both palettes — which is the whole argument for the surface in
// one file. The colour sheet is half-blocks, two samples to a cell; the mono
// sheet is the same picture as density, and the fact that it is still a
// picture there is what invariant 1 asks of the one surface whose content is
// colour.
//
// The text panels are the other body: a paste laid out from the top, and the
// same paste too tall for the pane, where the last row is the count of what
// the card could not show rather than a line that trails off.
func TestGolden_AttachmentView(t *testing.T) {
	trace := []string{
		"goroutine 1 [running]:",
		"github.com/rfizzle/shhh/internal/agent.(*Agent).runRound(0xc000180000)",
		"\t/src/shhh/internal/agent/loop.go:214 +0x3f4",
		"github.com/rfizzle/shhh/internal/agent.(*Agent).Step(0xc000180000, {0x1a4b2e0, 0xc0001a2000})",
		"\t/src/shhh/internal/agent/loop.go:96 +0x118",
		"main.main()",
		"\t/src/shhh/cmd/shhh/main.go:41 +0x2c",
		"exit status 2",
	}
	captureGolden(t, "attachment-view", "the staged attachment preview", goldenWidths, func(width int) []golden.Panel {
		card := func(mut func(*AttachmentView)) string {
			p := AttachmentView{Name: "shot.png", Size: "412 KB", Pixels: "640×400",
				Image: testPicture(64, 40), Height: 9}
			mut(&p)
			return p.View(width)
		}
		text := func(lines []string) string {
			p := AttachmentView{Name: "paste-1.txt", Size: "4 KB", Height: 9, Text: lines}
			return p.View(width)
		}
		return []golden.Panel{
			{Label: "a staged screenshot · the name and size on the border, the picture inside",
				View: card(func(*AttachmentView) {})},
			{Label: "a picture wider than it is tall keeps its proportion",
				View: card(func(p *AttachmentView) { p.Image = testPicture(160, 20); p.Pixels = "1600×200" })},
			{Label: "the terminal reported its cells · 9×19 px, so the grid is taller",
				View: card(func(p *AttachmentView) { p.Cell = raster.Aspect{Width: 9, Height: 19} })},
			{Label: "nothing to draw · the reason where the picture would be",
				View: card(func(p *AttachmentView) {
					p.Name, p.Pixels, p.Image = "shot.webp", "", nil
					p.Note = "shhh draws PNG, JPEG and GIF previews, and this is none of them"
				})},
			{Label: "a staged paste · from the top and from the left, lines counted on the border",
				View: text(trace[:5])},
			{Label: "taller than the pane · what did not fit is counted, not trailed off",
				View: text(append(append([]string{}, trace...), trace...))},
		}
	})
}

// TestGolden_RecoveryRows captures every provider failure class on one sheet
// . The verb, subject and duration are held constant, so the file reads
// as a table of what each class contributes: its glyph, the words in its
// outcome, the keys it offers and what it says survived.
func TestGolden_RecoveryRows(t *testing.T) {
	captureGolden(t, "recovery-rows", "provider failure rows", goldenWidths, func(width int) []golden.Panel {
		row := func(mut func(*RecoveryRow)) string {
			r := RecoveryRow{Verb: VerbModel, Subject: "gpt-4o", Duration: "0.3s",
				Note: "nothing in the turn was lost"}
			mut(&r)
			return r.View(width)
		}
		return []golden.Panel{
			{Label: "auth · the key it sent, named by its last four", View: row(func(r *RecoveryRow) {
				r.Qualifier, r.Outcome = "401 unauthorized", "key ···4f9c rejected"
				r.Detail = []string{"Incorrect API key provided"}
				r.Keys = []KeyOffer{rowOffer(keys.Row.Key, "enter a new key"), rowOffer(keys.Row.Provider, "switch provider")}
			})},
			{Label: "rate limit · a stall, with the wait the provider asked for", View: row(func(r *RecoveryRow) {
				r.State, r.Qualifier, r.Outcome = RecoveryStalled, "429 rate limited", "retry in 38s"
				r.Detail = []string{"Rate limit reached for gpt-4o. Please try again in 38s."}
				r.Keys = []KeyOffer{rowOffer(keys.Row.Retry, "try again"), rowOffer(keys.Row.Provider, "switch provider")}
			})},
			{Label: "quota · not a stall, because waiting does not clear it", View: row(func(r *RecoveryRow) {
				r.Qualifier, r.Outcome = "429 quota exhausted", "the account, not the rate"
				r.Detail = []string{"You exceeded your current quota, please check your plan and billing details"}
				r.Keys = []KeyOffer{rowOffer(keys.Row.Provider, "switch provider")}
				r.Note = "waiting will not clear this one"
			})},
			{Label: "overloaded · the provider's own side", View: row(func(r *RecoveryRow) {
				r.State, r.Qualifier, r.Outcome = RecoveryStalled, "529 overloaded", "the provider's side"
				r.Detail = []string{"Overloaded"}
				r.Keys = []KeyOffer{rowOffer(keys.Row.Retry, "try again"), rowOffer(keys.Row.Provider, "switch provider")}
			})},
			{Label: "context length · the one class with a remedy of its own", View: row(func(r *RecoveryRow) {
				r.Qualifier, r.Outcome = "400 context too long", "over the window"
				r.Detail = []string{"This model's maximum context length is 128000 tokens"}
				r.Keys = []KeyOffer{rowOffer(keys.Row.Continue, "compact now"), rowOffer(keys.Row.Retry, "then try again")}
				r.Note = "compacting keeps the plan and the recent turns"
			})},
			{Label: "network · it never reached the provider", View: row(func(r *RecoveryRow) {
				r.State, r.Qualifier, r.Outcome = RecoveryStalled, "network", "never reached it"
				r.Detail = []string{`Post "https://api.openai.com/v1/chat/completions": dial tcp: connection refused`}
				r.Keys = []KeyOffer{rowOffer(keys.Row.Retry, "try again")}
			})},
			{Label: "cancelled · you did it on purpose, so no key is offered", View: row(func(r *RecoveryRow) {
				r.State, r.Qualifier, r.Outcome = RecoveryStopped, "cancelled", "stopped"
				r.Duration = NoDuration
			})},
			{Label: "unclassified · the message is the whole point of the row", View: row(func(r *RecoveryRow) {
				r.Qualifier, r.Outcome = "400 unclassified", "message below"
				r.Detail = []string{"Unknown parameter: 'reasoning.effort'"}
				r.Keys = []KeyOffer{rowOffer(keys.Row.Retry, "try again"), rowOffer(keys.Row.Provider, "switch provider")}
			})},
			// The same row in the state invariant 5 puts it in. It is a
			// transcript row, so the draft below usually has the keyboard and
			// `r` is a letter — what the row draws there is its letters grey,
			// beside the key that hands it the keyboard.
			{Label: "keys waiting · beside a live draft, the letters wait on the handover", View: row(func(r *RecoveryRow) {
				r.State, r.Qualifier, r.Outcome = RecoveryStalled, "429 rate limited", "retry in 38s"
				r.Detail = []string{"Rate limit reached for gpt-4o. Please try again in 38s."}
				r.Keys = []KeyOffer{rowOffer(keys.Row.Retry, "try again"), rowOffer(keys.Row.Provider, "switch provider")}
				r.KeysWaiting, r.Handover = true, "ctrl+o"
			})},
		}
	})
}

// TestGolden_ProviderCard captures the missing-provider card — the one
// card a failure earns, because it is the one failure the session cannot
// continue past.
func TestGolden_ProviderCard(t *testing.T) {
	captureGolden(t, "provider-card", "no provider configured", goldenWidths, func(width int) []golden.Panel {
		card := func(mut func(*ProviderCard)) string {
			c := ProviderCard{
				Places: []ProviderPlace{
					{Label: "env", Detail: "SHHH_API_KEY, OPENAI_API_KEY — unset"},
					{Label: "config", Detail: "~/.config/shhh/config.toml — no provider api_key"},
					{Label: "profiles", Detail: "no .toml in ~/.config/shhh/providers"},
					{Label: "local", Emphasis: "localhost:11434", Detail: "llama3.3, qwen2.5-coder", Found: true},
				},
				Likely: "the local runtime is already answering — that is the quickest way in",
				Keys: []KeyOffer{
					{Key: "[enter]", Label: "setup wizard"},
					{Key: "[p]", Label: "paste a key"},
					{Key: "[o]", Label: "use llama3.3 locally"},
				},
			}
			mut(&c)
			return c.View(width)
		}
		return []golden.Panel{
			{Label: "a local runtime is answering · the likely fix is named", View: card(func(c *ProviderCard) {})},
			{Label: "Continue with ChatGPT stands beside the paste · a plan has no key to paste", View: card(func(c *ProviderCard) {
				c.Keys = append(c.Keys[:2:2], KeyOffer{Key: "[t]", Label: "continue with ChatGPT"})
			})},
			{Label: "nothing anywhere · no fix to point at, and no local offer", View: card(func(c *ProviderCard) {
				c.Places[3] = ProviderPlace{Label: "local", Detail: "localhost:11434 — nothing listening"}
				c.Likely = ""
				c.Keys = c.Keys[:2]
			})},
			{Label: "a gateway profile is ready but its variable is not exported", View: card(func(c *ProviderCard) {
				c.Places[2] = ProviderPlace{Label: "profiles", Detail: "litellm (LITELLM_KEY unset)"}
				c.Places[3] = ProviderPlace{Label: "local", Detail: "localhost:11434 — nothing listening"}
				c.Likely = "a gateway profile loaded but its key is not exported — export LITELLM_KEY"
				c.Keys = c.Keys[:2]
			})},
		}
	})
}

// TestGolden_ContextScreen captures the context surface: the window drawn as
// a wrapped meter with the categories beside it, folded and with one fold
// opened. The pair is what the surface is for — the folded capture is the
// answer it gives without being asked, and the open one is the answer it
// gives when it is.
func TestGolden_ContextScreen(t *testing.T) {
	captureGolden(t, "context-screen", "the window, by category and by tool", goldenWidths, func(width int) []golden.Panel {
		screen := func(mut func(*ContextScreen)) string {
			c := goldenContextScreen()
			mut(&c)
			return c.View(width)
		}
		return []golden.Panel{
			{Label: "31% · both groups folded", View: screen(func(c *ContextScreen) {})},
			{Label: "the tool definitions opened", View: screen(func(c *ContextScreen) {
				c.Groups[0].Open = true
			})},
			{Label: "the cache row · works, lease confirmed", View: screen(func(c *ContextScreen) {
				c.Cache = ContextCache{Verdict: "works on gateway", Model: "claude-sonnet-5-5", Lease: "1h", Confirmed: "1h", Share: "95%"}
			})},
			{Label: "the cache row · an hour written as five minutes", View: screen(func(c *ContextScreen) {
				c.Cache = ContextCache{Verdict: "works on gateway", Model: "claude-sonnet-5-5", Lease: "1h", Confirmed: "5m", Share: "0%"}
			})},
			{Label: "the lifetime row", View: screen(func(c *ContextScreen) {
				c.Cache = ContextCache{Verdict: "works on gateway", Model: "claude-sonnet-5-5", Lease: "1h", Confirmed: "1h", Share: "95%",
					Lifetime: "survived 48m (6), no expiry seen", Idle: "12m"}
			})},
			{Label: "the lifetime row · idle against the moment compacting fires", View: screen(func(c *ContextScreen) {
				c.Cache = ContextCache{Verdict: "works on gateway", Model: "claude-sonnet-5-5", Lease: "1h", Confirmed: "1h", Share: "95%",
					Lifetime: "survived 48m (6), no expiry seen", Idle: "12m of 55m"}
			})},
			{Label: "the lifetime row · an expiry inside the lease", View: screen(func(c *ContextScreen) {
				c.Cache = ContextCache{Verdict: "works on gateway", Model: "claude-sonnet-5-5", Lease: "1h", Confirmed: "1h", Share: "95%",
					Lifetime: "survived 8m (3)", Expired: "expired by 12m, lease 1h", Idle: "2m"}
			})},
			{Label: "the cache row · not seen", View: screen(func(c *ContextScreen) {
				c.Cache = ContextCache{Verdict: "not seen on vllm-local in 14 requests"}
			})},
			{Label: "94% · an estimated total, nothing sent yet", View: screen(func(c *ContextScreen) {
				c.Pct, c.Tokens, c.Source = 94, "~940.0k", "estimated"
				c.CacheRead, c.CacheInput, c.CachePct = "", "", 0
				c.Categories = []ContextCategory{
					{Label: "system prompt", Tokens: "3.8k", Pct: "0.4%", Share: 0.38, Tone: ContextPrompt},
					{Label: "tool definitions", Tokens: "22.3k", Pct: "2.2%", Share: 2.23, Tone: ContextTools},
					{Label: "messages", Tokens: "612.0k", Pct: "61.2%", Share: 61.2, Tone: ContextMessages},
					{Label: "tool results", Tokens: "301.9k", Pct: "30.2%", Share: 30.19, Tone: ContextOutput},
					{Label: "free space", Tokens: "60.0k", Pct: "6.0%", Share: 6.0, Tone: ContextFree},
				}
				c.Groups = nil
			})},
		}
	})
}

// TestGolden_PressureCard captures the context-pressure card — the
// second of the two cards, and the only place in the product that itemises
// token spend, because it is the only place where you can act on it.
func TestGolden_PressureCard(t *testing.T) {
	captureGolden(t, "pressure-card", "context is nearly full", goldenWidths, func(width int) []golden.Panel {
		card := func(mut func(*PressureCard)) string {
			c := PressureCard{
				Pct: 94, Tokens: 188_000, Window: 200_000,
				Warn: 60, Alert: 80,
				Rows: []PressureRow{
					{Tokens: 88_000, Label: "tool output", Detail: "6 results"},
					{Tokens: 54_000, Label: "the conversation", Detail: "14 messages"},
					{Tokens: 31_000, Label: "system prompt"},
					{Tokens: 15_000, Label: "project context"},
				},
				Keeps:       "the plan, 3 changed files and the last 2 turns",
				Drops:       "the older tool output",
				Recovers:    96_000,
				RecoversPct: 48,
				Continuing:  "keeping going asks nothing further — the oldest tool output is elided before each request from here, and what falls out does not come back",
				Keys:        PressureOffers(),
			}
			mut(&c)
			return c.View(width)
		}
		return []golden.Panel{
			{Label: "94% · a plan and a changeset to keep", View: card(func(c *PressureCard) {})},
			{Label: "an estimated total · nothing to keep but the turns", View: card(func(c *PressureCard) {
				c.Estimated = true
				c.Keeps = "the last turn"
				c.Recovers, c.RecoversPct = 41_000, 20
			})},
		}
	})
}

// TestGolden_SecretPrompt captures the masked key entry an auth failure's [k]
// opens. What is typed is never rendered; the mask is.
func TestGolden_SecretPrompt(t *testing.T) {
	captureGolden(t, "secret-prompt", "masked key entry", goldenWidths, func(width int) []golden.Panel {
		typed := func(n int, mut func(*SecretPrompt)) string {
			s := SecretPrompt{Prompt: "Paste a key for openai", Hint: "SHHH_API_KEY or OPENAI_API_KEY"}
			mut(&s)
			for i := 0; i < n; i++ {
				s.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
			}
			return s.View(width)
		}
		return []golden.Panel{
			{Label: "nothing typed yet", View: typed(0, func(s *SecretPrompt) {})},
			{Label: "a key pasted · masked, never echoed", View: typed(51, func(s *SecretPrompt) {})},
			{Label: "replacing a key the provider rejected", View: typed(12, func(s *SecretPrompt) {
				s.Replace = "4f9c"
			})},
		}
	})
}

// goldenConfigRows is the settings sheet the Tools artboard draws:
// three rails, values that are toned because their glyphs already say what
// the colour says, a secret already masked, a setting the host cannot honour,
// and enough rows that the window has work to do at both widths.
// goldenFlowRows is the flows section as a session draws it: one row
// answered by each link of the chain, and one the session holds a model for.
func goldenFlowRows() []ConfigRow {
	models := []SelectOption{
		{Label: "gpt-5.2"}, {Label: "gpt-5.2-mini"}, {Label: "claude-haiku-4.5"},
		{Label: "claude-sonnet-4.6"}, {Label: "gemini-3-flash"},
	}
	return []ConfigRow{
		{Group: "FLOWS", Key: "behavior.classifier_model", Label: "classifier",
			Value: "gemini-3-flash", Detail: "this session only, written to no file",
			Source: "session", SourceTone: ToneOpen, Options: models},
		{Group: "FLOWS", Key: "behavior.explainer_model", Label: "explanation",
			Value: "claude-sonnet-4.6", Detail: "behavior.explainer_model", Source: "flow key",
			Options: models},
		{Group: "FLOWS", Key: "summary.model", Label: "reading",
			Value: "gpt-5.2-mini", Detail: "provider.cheap_model", Source: "cheap key",
			Options: models},
		{Group: "FLOWS", Key: "todo.model", Label: "backlog",
			Value: "claude-haiku-4.5", Source: "provider small model", Options: models},
		{Group: "FLOWS", Key: "summary.model", Label: "compaction",
			Value: "gpt-5.2", Source: "session model", Options: models},
	}
}

func goldenConfigRows() []ConfigRow {
	models := []SelectOption{
		{Label: "gpt-5.2", Desc: "current default", Meta: "$1.25 / $10"},
		{Label: "gpt-5.2-mini", Desc: "⅕ the price", Meta: "$0.25 / $2"},
		{Label: "claude-opus-4.6", Desc: "deepest reasoning", Meta: "$15 / $75"},
		{Label: "claude-sonnet-4.6", Desc: "better diffs · 200k ctx", Meta: "$3 / $15"},
		{Label: "gemini-3-flash", Desc: "1M ctx", Meta: "$0.30 / $2.50"},
		{Label: "deepseek-r2", Desc: "local via ollama", Meta: "not usable here", Dim: true},
	}
	return []ConfigRow{
		{Group: "SESSION", Key: "behavior.default_mode", Label: "permission mode",
			Value: "⏵⏵ auto", ValueTone: ToneSafe,
			Detail: "edits apply; allowlisted commands run", Source: "global",
			Options: []SelectOption{
				{Label: "manual", Desc: "every consequential tool call asks"},
				{Label: "accept-edits", Desc: "file edits apply without prompts"},
				{Label: "auto", Desc: "edits apply; allowlisted commands run"},
				{Label: "plan", Desc: "read-only research"},
			}},
		{Group: "SESSION", Key: "behavior.max_tool_rounds", Label: "round limit",
			Value: "25", Source: "default"},
		{Group: "SESSION", Key: "behavior.context_max_tokens", Label: "context budget",
			Value: "8000 tokens", Source: "default"},
		{Group: "SESSION", Key: "behavior.safety_warnings", Label: "safety warnings",
			Value: "on", ValueTone: ToneSafe, Source: "default",
			Options: []SelectOption{{Label: "true"}, {Label: "false"}}},
		{Group: "MODEL", Key: "provider.default", Label: "provider",
			Value: "openai", Source: "global"},
		{Group: "MODEL", Key: "provider.model", Label: "model",
			Value: "gpt-5.2", Source: "user · 6 available", Options: models},
		{Group: "MODEL", Key: "provider.api_key", Label: "api key",
			Value: "···4f9c", Source: "global", Secret: true},
		{Group: "MODEL", Key: "provider.base_url", Label: "base url",
			Value: "(the provider's own)", Source: "default"},
		{Group: "MODEL", Key: "agents.model", Label: "sub-agent model",
			Value: "inherit", Source: "default", Options: models},
		{Group: "WORKSPACE", Key: "sandbox.profile", Label: "sandbox",
			Value: "⛨ workspace-write", Source: "unavailable on this host", SourceTone: ToneRisk,
			Options: []SelectOption{{Label: "workspace"}, {Label: "workspace-netless"}}},
		{Group: "WORKSPACE", Key: "web.allow_private", Label: "network",
			Value: "private hosts reachable", ValueTone: ToneOpen,
			Detail: "intranet and localhost fetches are allowed", Source: "global",
			Options: []SelectOption{{Label: "true"}, {Label: "false"}}},
		{Group: "WORKSPACE", Key: "behavior.memory_disabled", Label: "memory",
			Value: "on", Source: "default", Detail: "4 entries · .shhh/memory.md"},
		{Group: "WORKSPACE", Key: "behavior.shell", Label: "shell",
			Value: "(your login shell)", Source: "default"},
		{Group: "WORKSPACE", Key: "history.retention_days", Label: "history retention",
			Value: "90 days", Source: "default"},
	}
}

// TestGolden_ConfigScreen captures `shhh config` on the cockpit's language
// : the settings list, the picker that opens under the row being
// changed rather than over the screen, the field and the masked entry that
// open in the same place, and the write-back the header has been counting
// towards.
func TestGolden_ConfigScreen(t *testing.T) {
	captureGolden(t, "config-screen", "the config screen", goldenWidths, func(width int) []golden.Panel {
		screen := func(mut func(*ConfigScreen)) *ConfigScreen {
			c := &ConfigScreen{
				Path: "~/.config/shhh/config.toml", Rows: goldenConfigRows(), maxLines: 22,
			}
			if mut != nil {
				mut(c)
			}
			return c
		}
		typed := func(c *ConfigScreen, text string) {
			for _, r := range text {
				c.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
			}
		}
		return []golden.Panel{
			{Label: "the list · every row states where its value came from", View: screen(nil).View(width)},
			{Label: "changing one · the picker opens under the row, not over the screen", View: func() string {
				c := screen(func(c *ConfigScreen) { c.Focus = 5 })
				c.Update(key("enter"))
				return c.View(width)
			}()},
			{Label: "the picker filtered · the query row carries both counts", View: func() string {
				c := screen(func(c *ConfigScreen) { c.Focus = 5 })
				c.Update(key("enter"))
				c.Update(key("/"))
				typed(c, "claude")
				return c.View(width)
			}()},
			{Label: "a setting with no answers to choose · a field under the row", View: func() string {
				c := screen(func(c *ConfigScreen) { c.Focus = 1 })
				c.Update(key("enter"))
				typed(c, "40")
				return c.View(width)
			}()},
			{Label: "a secret · the mask, never the key", View: func() string {
				c := screen(func(c *ConfigScreen) { c.Focus = 6 })
				c.Update(key("enter"))
				typed(c, "sk-live-9f2b")
				return c.View(width)
			}()},
			{Label: "staged · the header counts it and [ctrl+s] is offered", View: screen(func(c *ConfigScreen) {
				c.Focus, c.Changed = 5, 2
				c.Rows[5].Value = "claude-sonnet-4.6"
				c.Rows[5].Source, c.Rows[5].SourceTone = "unwritten", ToneOpen
				c.Rows[1].Value = "40"
				c.Rows[1].Source, c.Rows[1].SourceTone = "unwritten", ToneOpen
			}).View(width)},
			{Label: "staged in a session · a key read at the open says the next session takes it", View: flowsScreen(func(c *ConfigScreen) {
				rounds, url := len(goldenFlowRows())+1, len(goldenFlowRows())+7
				c.Focus, c.Changed, c.Held = url, 2, 1
				c.Rows[rounds].Value = "40"
				c.Rows[rounds].Source, c.Rows[rounds].SourceTone = "unwritten", ToneOpen
				c.Rows[url].Value = "https://gateway.internal/v1"
				c.Rows[url].Source, c.Rows[url].SourceTone = "unwritten · next session", ToneOpen
			}).View(width)},
			{Label: "after a write · the receipt on the foot row, nothing left staged", View: screen(func(c *ConfigScreen) {
				c.Notice = WriteReceipt(Changes(2), ".shhh/config.toml", "provider.model", "behavior.command_timeout_seconds")
			}).View(width)},
			{Label: "after a failed write · why, and the changes still staged", View: screen(func(c *ConfigScreen) {
				c.Focus, c.Changed = 5, 2
				c.Rows[5].Value = "claude-sonnet-4.6"
				c.Rows[5].Source, c.Rows[5].SourceTone = "unwritten", ToneOpen
				c.Rows[1].Value = "40"
				c.Rows[1].Source, c.Rows[1].SourceTone = "unwritten", ToneOpen
				c.Notice = "could not write .shhh/config.toml: permission denied"
			}).View(width)},
			{Label: "the way out · the same question over the same count", View: func() string {
				c := screen(func(c *ConfigScreen) { c.Changed = 2 })
				c.Update(key("esc"))
				return c.View(width)
			}()},
			{Label: "reopened in the session · a value it holds reads `session`, and the header counts it unwritten", View: flowsScreen(func(c *ConfigScreen) {
				rounds := len(goldenFlowRows()) + 1
				c.Focus, c.Changed, c.Held = rounds, 1, 1
				c.Rows[rounds].Value = "40"
				c.Rows[rounds].Source, c.Rows[rounds].SourceTone = "session", ToneOpen
			}).View(width)},
			{Label: "the way out in a session · the changes stay on it, and the question is where else they go", View: func() string {
				c := flowsScreen(func(c *ConfigScreen) { c.Changed, c.Held = 2, 2 })
				c.Update(key("esc"))
				return c.View(width)
			}()},
			{Label: "the way out in a session · a change it cannot take is dropped, and the count says so", View: func() string {
				c := flowsScreen(func(c *ConfigScreen) { c.Changed, c.Held = 3, 2 })
				c.Update(key("esc"))
				return c.View(width)
			}()},
			{Label: "the settings filtered · the list is the same window", View: func() string {
				c := screen(nil)
				c.Update(key("/"))
				typed(c, "mo")
				return c.View(width)
			}()},
			{Label: "[?] · every key the screen has, including the picker's", View: func() string {
				c := screen(nil)
				c.Update(key("?"))
				return c.View(width)
			}()},
			{Label: "the theme row · its value is the theme file's, and a write goes there", View: (&ConfigScreen{
				Path: "~/.config/shhh/config.toml", maxLines: 12,
				Rows: []ConfigRow{
					{Group: "APPEARANCE", Key: "appearance.theme", Label: "theme", Value: "charm",
						Source: "theme.toml", Options: []SelectOption{{Label: "auto"}, {Label: "dark"}, {Label: "light"}, {Label: "charm"}}},
					{Group: "APPEARANCE", Key: "appearance.verbosity", Label: "verbosity", Value: "normal", Source: "default",
						Options: []SelectOption{{Label: "low"}, {Label: "normal"}, {Label: "high"}}},
				},
			}).View(width)},
			{Label: "the flows section · each row says which link of the chain answered, or that the session holds it",
				View: flowsScreen(nil).View(width)},
			{Label: "a flow's picker · the choice has three destinations on the key row", View: func() string {
				c := flowsScreen(func(c *ConfigScreen) { c.Focus = 1 })
				c.Update(key("enter"))
				return c.View(width)
			}()},
		}
	})
}

// flowsScreen is `/config` in a checkout with the flows section at its head,
// the way a session opens it.
func flowsScreen(mut func(*ConfigScreen)) *ConfigScreen {
	c := &ConfigScreen{
		Path: ".shhh/config.toml", Rows: append(goldenFlowRows(), goldenConfigRows()...),
		maxLines: 22, InSession: true, Scoped: true,
	}
	if mut != nil {
		mut(c)
	}
	return c
}

// TestGolden_ConfigScreenScope captures the config screen standing in a
// checkout, where a write has two files to reach: the header says whose file
// the path is, the key row offers the switch worded as where it would send
// the write, and a key the checkout may not decide is refused with that key
// named rather than a flag the screen cannot pass.
func TestGolden_ConfigScreenScope(t *testing.T) {
	captureGolden(t, "config-screen-scope", "the config screen in a checkout", goldenWidths, func(width int) []golden.Panel {
		screen := func(yours bool) *ConfigScreen {
			c := &ConfigScreen{
				Path: ".shhh/config.toml", Rows: goldenConfigRows(), maxLines: 12,
				Scoped: true, Yours: yours,
			}
			if yours {
				c.Path = "~/.config/shhh/config.toml"
			}
			return c
		}
		return []golden.Panel{
			{Label: "project file · [shift+tab] offers global", View: screen(false).View(width)},
			{Label: "global file · [shift+tab] offers project", View: screen(true).View(width)},
			{Label: "global file older than the table · one word beside the path, outliving it", View: func() string {
				c := screen(true)
				c.Behind = true
				return c.View(width)
			}()},
			{Label: "a key the checkout may not decide · refused naming [shift+tab]", View: func() string {
				c := screen(false)
				c.Notice = "config key provider.api_key is not read from the project file — " +
					"a credential is yours, not the repository's; [shift+tab] moves the write to ~/.config/shhh/config.toml"
				return c.View(width)
			}()},
			{Label: "a disabled row under the cursor · dimmed, `global only`, the reason in the panel under it", View: func() string {
				c := screen(false)
				c.maxLines = 16
				c.Focus = 6
				c.Rows[6].Source, c.Rows[6].SourceTone = "global only", ToneNeutral
				c.Rows[6].Disabled = "The key sent to the provider. The project file does not decide this — " +
					"a credential in a checkout is a credential in every clone of it."
				c.Rows[9].Source, c.Rows[9].SourceTone = "global only", ToneNeutral
				c.Rows[9].Disabled = "What a contained command may reach. The project file does not decide this — " +
					"it decides what a contained command may reach, which is the containment itself."
				return c.View(width)
			}()},
			{Label: "[?] · the switch is in the register", View: func() string {
				c := screen(false)
				c.Update(key("?"))
				return c.View(width)
			}()},
		}
	})
}

// historyWidths are the three the history browser is drawn at: the stacked
// layout, and the two-pane split at the working width and at the width the
// `Tools` artboard draws it at.
var historyWidths = []int{60, 110, 130}

// goldenHistoryRows is the fixture the browser renders: one command that ran
// clean, one that was only copied, one that broke, one that was dismissed,
// and one long enough that the preview has to continue it.
func goldenHistoryRows() []HistoryRow {
	return []HistoryRow{
		{ID: "1", Prompt: "delete every log file older than a week",
			Command: "find . -name '*.log' -mtime +7 -delete", When: "4m ago",
			Model: "openai/gpt-5.2", Action: "run", Outcome: OutcomeExit(0),
			State: ActivityDone, Duration: "1.4s", Counts: "↑ 412 · ↓ 38 tokens"},
		{ID: "2", Prompt: "show the ten biggest files in this directory",
			Command: "du -ah . | sort -rh | head -10", When: "yesterday",
			Model: "openai/gpt-5.2", Action: "copy", Outcome: "copied",
			State: ActivityDone, Duration: "0.9s", Counts: "↑ 388 · ↓ 24 tokens"},
		{ID: "3", Prompt: "rebase onto main and force push",
			Command: "git rebase main && git push --force-with-lease", When: "tue",
			Model: "anthropic/claude-sonnet-4.6", Action: "run", Outcome: OutcomeExit(128),
			State: ActivityFailed, Duration: "2.1s", Counts: "↑ 502 · ↓ 41 tokens"},
		{ID: "4", Prompt: "find every reference to ErrRoundLimit under internal",
			Command: "rg --hidden --glob '!.git' --line-number 'ErrRoundLimit' internal/agent internal/ui | sort -u",
			When:    "mon", Model: "openai/gpt-5.2", Action: "save", Outcome: "saved",
			State: ActivityDone, Duration: "1.1s", Counts: "↑ 470 · ↓ 66 tokens"},
		{ID: "5", Prompt: "wipe the whole build directory",
			Command: "rm -rf build/", When: "mon",
			Model: "openai/gpt-5.2", Action: "cancel", Outcome: "dismissed",
			State: ActivityDenied, Counts: "↑ 210 · ↓ 12 tokens"},
		{ID: "6", Prompt: "count the log lines by level",
			Command: "awk '{print $3}' app.log | sort | uniq -c", When: "Aug 14",
			Model: "openai/gpt-5.2", Action: "", Outcome: "not run",
			State: ActivityQueued, Counts: "↑ 195 · ↓ 30 tokens"},
	}
}

// TestGolden_HistoryScreen captures `shhh history` on the cockpit's language
// : the search on the left and the entry it selects on the
// right, the shared filter row with both its counts and what it hid, the
// command continued rather than clipped, and the confirm in front of the one
// key that destroys something.
func TestGolden_HistoryScreen(t *testing.T) {
	captureGolden(t, "history-screen", "the history browser", historyWidths, func(width int) []golden.Panel {
		screen := func(mut func(*HistoryScreen)) *HistoryScreen {
			h := &HistoryScreen{
				Rows: goldenHistoryRows(), Subject: "6 entries · 2 run", maxLines: 20,
			}
			if mut != nil {
				mut(h)
			}
			return h
		}
		typed := func(h *HistoryScreen, text string) {
			for _, r := range text {
				h.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
			}
		}
		return []golden.Panel{
			{Label: "the list · every row says what became of the command", View: screen(nil).View(width)},
			{Label: "the pointer moved · the preview follows, and has no cursor of its own", View: func() string {
				h := screen(nil)
				h.Update(key("down"))
				h.Update(key("down"))
				return h.View(width)
			}()},
			{Label: "a long command · continued under the row, never clipped away", View: screen(func(h *HistoryScreen) { h.Focus = 3 }).View(width)},
			{Label: "filtered · both counts on the query row, and what it hid under the list", View: func() string {
				h := screen(nil)
				h.Update(key("/"))
				typed(h, "log")
				return h.View(width)
			}()},
			{Label: "a filter that matched nothing · a row, not an empty pane", View: func() string {
				h := screen(nil)
				h.Update(key("/"))
				typed(h, "kubectl")
				return h.View(width)
			}()},
			{Label: "[d] · the inline confirm, naming what it would take, defaulting to no", View: func() string {
				h := screen(nil)
				h.Update(key("d"))
				return h.View(width)
			}()},
			{Label: "a command carried out · the notice the host left behind", View: screen(func(h *HistoryScreen) {
				h.Focus = 1
				h.Notice = "copied the command to the clipboard"
			}).View(width)},
			{Label: "[?] · every key the screen has, including the ones the row sheds", View: func() string {
				h := screen(nil)
				h.Update(key("?"))
				return h.View(width)
			}()},
		}
	})
}

// goldenBacklogRows is the fixture backlog: an item being worked, one
// waiting on two others, one ready, one blocked, one ungraded, and a file
// that will not parse — so the six row shapes are on one sheet.
func goldenBacklogRows() []BacklogRow {
	return []BacklogRow{
		{Slug: "rail-todo-block", Title: "The backlog block on the inspector rail",
			Priority: "high", Status: "in progress", Values: map[string]string{"kind": "story", "size": "M"},
			State: BacklogRunning, Blocks: []string{"screen-over-items"}, InSprint: true,
			Fields: []string{"story", "high", "size M", "in progress", "written 2026-08-28"},
			Body:   "**As a** reader, **I want** the queue beside the turn.\n\n## Acceptance criteria\n\n- [x] four rows and a count\n- [ ] the running item first\n"},
		{Slug: "screen-over-items", Title: "A screen over the whole backlog, with the body beside the list",
			Priority: "high", Status: "open", Values: map[string]string{"kind": "story", "size": "L"},
			State: BacklogWaiting, Waits: []string{"rail-todo-block", "prose-renderer"},
			Fields: []string{"story", "high", "size L", "open", "written 2026-08-30"},
			Body:   "## Acceptance criteria\n\n- [ ] the list on the left\n- [ ] the body on the right\n"},
		{Slug: "prose-renderer", Title: "One renderer for every piece of prose",
			Priority: "medium", Status: "open", Values: map[string]string{"kind": "chore", "size": "S"},
			State:  BacklogReady,
			Fields: []string{"chore", "medium", "size S", "open", "written 2026-08-31"},
			Body:   "The transcript and the item body draw the same headings.\n"},
		{Slug: "sprint-file", Title: "The sprint is a file that names its items",
			Priority: "medium", Status: "blocked", Values: map[string]string{"kind": "story", "size": "M"},
			State: BacklogBlocked, InSprint: true,
			Fields: []string{"story", "medium", "size M", "blocked", "written 2026-09-01"},
			Body:   "## Blocked\n\nWaiting on a decision about where the file lives.\n"},
		{Slug: "drop-loses-the-file", Title: "Dropping an item says what it loses",
			Priority: "low", Status: "open", Values: map[string]string{"kind": "bug", "size": ""},
			State:  BacklogReady,
			Fields: []string{"bug", "low", "ungraded", "open"},
			Body:   "The verb deletes the file and the sentence should say so.\n"},
		{Slug: "half-written", Path: ".shhh/todo/half-written.md",
			State: BacklogUnreadable, Reason: "no title in the header"},
	}
}

// goldenBacklogDone is the archive: one item with a report and one archived
// by hand, which has none.
func goldenBacklogDone() []BacklogRow {
	return []BacklogRow{
		{Slug: "keys-are-declared-once", Title: "Every key is declared once",
			Priority: "high", Status: "done", Values: map[string]string{"kind": "chore", "size": "M"},
			State:  BacklogArchived,
			Fields: []string{"chore", "high", "size M", "done", "written 2026-08-20"},
			Body:   "Sixty-eight literals came out of twenty files; the register is the one place a key is written down.\n"},
		{Slug: "windowed-list", Title: "One windowed list under five cards",
			Priority: "medium", Status: "done", Values: map[string]string{"kind": "chore", "size": "S"},
			State:  BacklogArchived,
			Fields: []string{"chore", "medium", "size S", "done", "written 2026-08-24", "no report"}},
	}
}

// goldenBacklogFields is the vocabulary the fixture's items are written in
// — a checkout of code — as the screen is handed it: the field that orders
// the list, and the fields it letters and filters after it.
func goldenBacklogFields() (BacklogField, []BacklogField) {
	return BacklogField{Name: "priority", Values: []BacklogValue{
			{Word: "high", Glyph: "H"}, {Word: "medium", Glyph: "M"}, {Word: "low", Glyph: "L"}}},
		[]BacklogField{
			{Name: "kind", Values: []BacklogValue{{Word: "story"}, {Word: "bug"}, {Word: "chore"}}},
			{Name: "size", Values: []BacklogValue{
				{Word: "S", Glyph: "S"}, {Word: "M", Glyph: "M"}, {Word: "L", Glyph: "L"}}},
		}
}

// goldenBacklogScreen is the screen over that fixture. It supplies no prose
// renderer, so the pane draws the file's own lines: the renderer the session
// wires lives above this package.
func goldenBacklogScreen() *BacklogScreen {
	b := &BacklogScreen{
		Rows: goldenBacklogRows(), Done: goldenBacklogDone(),
		Sprint: "the cockpit sprint", maxLines: 22,
	}
	b.Priority, b.Fields = goldenBacklogFields()
	return b
}

// goldenSprintRows is the sprint's set as the tab draws it: one item
// finished, the one in flight with its stage in the state field, one
// waiting on a dependency, one ready, and a slug the backlog no longer
// holds — the five readings a set can produce, on one sheet.
func goldenSprintRows() []BacklogRow {
	rows := goldenBacklogRows()
	return []BacklogRow{
		{Slug: "keys-are-declared-once", Title: "Every key is declared once",
			Priority: "high", Status: "done", Values: map[string]string{"kind": "chore", "size": "M"},
			State: BacklogArchived, Note: "done", InSprint: true,
			Fields: []string{"chore", "high", "size M", "done", "written 2026-08-20"},
			Body:   "Sixty-eight literals came out of twenty files.\n"},
		withNote(rows[0], "implement"),
		withNote(rows[1], "waits on rail-todo-block +1"),
		withNote(rows[2], "ready"),
		{Slug: "cache-warm", State: BacklogBlocked, Note: "dropped from the backlog",
			Body: "The backlog no longer holds this item, and the sprint still names it.\n"},
	}
}

// withNote is one backlog row with the sprint's own reading of it in the
// state field.
func withNote(row BacklogRow, note string) BacklogRow {
	row.Note, row.InSprint = note, true
	return row
}

// goldenSprintScreen is the backlog screen standing on its sprint tab.
func goldenSprintScreen(board *SprintBoard) *BacklogScreen {
	b := &BacklogScreen{
		Rows: goldenBacklogRows(), Done: goldenBacklogDone(),
		Sprint: "the cockpit sprint", Board: board, maxLines: 24,
	}
	b.Priority, b.Fields = goldenBacklogFields()
	b.Update(key("tab"))
	return b
}

// goldenSprintBoard is the set being worked: a goal, four of its items to
// go, the spend so far, and the item the sprint takes next.
func goldenSprintBoard() *SprintBoard {
	return &SprintBoard{
		Name: "the cockpit sprint",
		Goal: "Put the backlog, the run and the sprint on screen, so watching a night's work is a glance rather than a scroll.",
		Done: 1, Total: 4, Spend: "9 turns · $1.42", Next: "prose-renderer",
		Rows: goldenSprintRows(),
	}
}

// TestGolden_SprintBoard captures the sprint as a tab of the backlog
// screen: the goal and the progress meter over the set's own items, the
// block that stopped it, the page a closed one leaves, and the proposal
// that is drawn here before there is a file at all.
func TestGolden_SprintBoard(t *testing.T) {
	captureGolden(t, "sprint-board", "the sprint board", goldenWidths, func(width int) []golden.Panel {
		blocked := goldenSprintBoard()
		blocked.Stopped = "sprint-file blocked — waiting on a decision about where the file lives"
		blocked.Next = ""
		blocked.Rows[2].Note = "blocked"
		blocked.Rows[2].State = BacklogBlocked
		capped := goldenSprintBoard()
		capped.Spend = "9 turns · spend $4.10 of $20"
		lanes := goldenSprintBoard()
		for i, stage := range []string{"implement", "verify", "research"} {
			lanes.Rows[i+1].Note = stage
			lanes.Lanes = append(lanes.Lanes, SprintLane{Slug: lanes.Rows[i+1].Slug, Stage: stage})
		}
		lanes.Next = ""
		oneLane := goldenSprintBoard()
		oneLane.Rows[1].Note = "implement"
		oneLane.Lanes = []SprintLane{{Slug: oneLane.Rows[1].Slug, Stage: "implement"}}
		checked := goldenSprintBoard()
		checked.Checkpoint = "checkpoint · tui · 94/94"
		ready := &SprintBoard{Spend: "6 turns · $1.20", Next: goldenSprintRows()[0].Slug}
		for i, stage := range []string{"implement", "verify", "research"} {
			row := goldenSprintRows()[i+1]
			row.Note = stage
			ready.Rows = append(ready.Rows, row)
			ready.Lanes = append(ready.Lanes, SprintLane{Slug: row.Slug, Stage: stage})
		}
		readyScreen := goldenSprintScreen(ready)
		readyScreen.Sprint = ""
		closed := &SprintBoard{
			Name: "the cockpit sprint", Goal: goldenSprintBoard().Goal, Closed: true,
			Report: "http://127.0.0.1:8731/r/rp-4c1d90ab77e25f30",
		}
		plan := &BacklogScreen{
			Rows: goldenBacklogRows(), Done: goldenBacklogDone(), maxLines: 24,
			Plan: goldenSprintPlan(),
		}
		plan.Priority, plan.Fields = goldenBacklogFields()
		droppedRow := *plan
		dropped := &BacklogScreen{Rows: droppedRow.Rows, Done: droppedRow.Done, maxLines: 24,
			Plan: goldenSprintPlan()}
		dropped.Priority, dropped.Fields = goldenBacklogFields()
		dropped.Update(key("j"))
		dropped.Update(key(" "))
		left := &BacklogScreen{Rows: droppedRow.Rows, Done: droppedRow.Done, maxLines: 24,
			Plan: goldenSprintPlan()}
		left.Priority, left.Fields = goldenBacklogFields()
		left.Update(key("o"))
		return []golden.Panel{
			{Label: "the set being worked · the goal, the meter, and the stage of the one in flight",
				View: goldenSprintScreen(goldenSprintBoard()).View(width)},
			{Label: "under a spend ceiling · the spend said against it, under the meter where the row is too narrow",
				View: goldenSprintScreen(capped).View(width)},
			{Label: "one lane · the head counts it and the row names it, with the step it is at",
				View: goldenSprintScreen(oneLane).View(width)},
			{Label: "three lanes at once · the head counts them and each row names its step",
				View: goldenSprintScreen(lanes).View(width)},
			{Label: "a checkpoint passed · the suite's name and its count, under the meter",
				View: goldenSprintScreen(checked).View(width)},
			{Label: "lanes over the ready list · no file, so no name, goal or meter; the lanes and their items",
				View: readyScreen.View(width)},
			{Label: "stopped on a block · the block on the board with the item that wrote it",
				View: goldenSprintScreen(blocked).View(width)},
			{Label: "closed · the record, with the page it wrote as the last row",
				View: goldenSprintScreen(closed).View(width)},
			{Label: "planning · the proposal with the budget in the header",
				View: plan.View(width)},
			{Label: "a row dropped · it keeps its place and loses its tick",
				View: dropped.View(width)},
			{Label: "what was left out · folded under the set until the key opens it",
				View: left.View(width)},
		}
	})
}

// goldenSprintPlan is the proposal as a reading answers it: a set in the
// order it would be worked with a line behind each item, and the candidates
// it left out with the word for each. It is built fresh per panel because
// the screen holds it by pointer and a key pressed for one panel would
// otherwise be pressed for the ones already captured.
func goldenSprintPlan() *SprintPlan {
	return &SprintPlan{
		Budget:  "S=2 M=1",
		Goal:    "Make every piece of prose on screen come out of one renderer.",
		Release: "Reads as a minor release.",
		Rows: []SprintPlanRow{
			{Slug: "prose-renderer", Title: "One renderer for every piece of prose", Note: "the other two both draw prose, and neither can until this one exists"},
			{Slug: "drop-loses-the-file", Title: "Dropping an item says what it loses", Note: "same package, and its notice is prose nothing renders today"},
			{Slug: "screen-over-items", Title: "A screen over the whole backlog", Note: "the surface the first two are for; it lands last"},
		},
		Left: []SprintPlanOut{
			{Slug: "sprint-file", Title: "A sprint is a file that names its items", Why: "waits"},
			{Slug: "rewrite-the-store", Title: "One store for every surface", Why: "too big"},
			{Slug: "mcp-forwarders", Title: "Forwarders carry the credential", Why: "unrelated"},
		},
	}
}

// TestGolden_BacklogScreen captures the backlog as a surface: the list on
// the left and the item's own prose on the right, the fold under the pane
// width, the filter's words stated in the header, the two pickers, the
// confirm in front of the key that deletes a file, and the state keys grey
// while a turn is running.
func TestGolden_BacklogScreen(t *testing.T) {
	captureGolden(t, "backlog-screen", "the backlog screen", goldenWidths, func(width int) []golden.Panel {
		screen := func(mut func(*BacklogScreen)) *BacklogScreen {
			b := goldenBacklogScreen()
			if mut != nil {
				mut(b)
			}
			return b
		}
		typed := func(b *BacklogScreen, text string) {
			for _, r := range text {
				b.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
			}
		}
		return []golden.Panel{
			{Label: "the list · slug, grade, state and title, with the item beside it", View: screen(nil).View(width)},
			{Label: "a waiting item · both ends of the edge on its header row", View: func() string {
				b := screen(nil)
				b.Update(key("down"))
				return b.View(width)
			}()},
			{Label: "a file that will not parse · a row in warning tone, the reason as its body", View: func() string {
				b := screen(nil)
				for range 5 {
					b.Update(key("down"))
				}
				return b.View(width)
			}()},
			{Label: "[/] · the query row, with the header saying what it left", View: func() string {
				b := screen(nil)
				b.Update(key("/"))
				typed(b, "sprint")
				return b.View(width)
			}()},
			{Label: "[/] ready p:low [enter] · the words held over the list, and what they hid under it", View: func() string {
				b := screen(nil)
				b.Update(key("/"))
				typed(b, "ready p:low")
				b.Update(key("enter"))
				return b.View(width)
			}()},
			{Label: "[s] · the status picker beside the list, where the item stands now marked", View: func() string {
				b := screen(nil)
				for range 3 {
					b.Update(key("down"))
				}
				typed(b, "s")
				return b.View(width)
			}()},
			{Label: "[r] · the run picker: run it, or groom it", View: func() string {
				b := screen(nil)
				typed(b, "r")
				return b.View(width)
			}()},
			{Label: "[enter] · the body with the surface to itself", View: func() string {
				b := screen(nil)
				b.Update(key("enter"))
				return b.View(width)
			}()},
			{Label: "[tab] · the archive, each item's report as its body", View: func() string {
				b := screen(nil)
				b.Update(key("tab"))
				return b.View(width)
			}()},
			{Label: "[d] · the one confirm that names what it loses", View: func() string {
				b := screen(nil)
				typed(b, "d")
				return b.View(width)
			}()},
			{Label: "a turn is running · the keys that change a file are grey, and the row says why", View: screen(func(b *BacklogScreen) {
				b.ReadOnly = true
				b.Why = "the turn is running; these change the files it may be working from"
			}).View(width)},
			{Label: "[?] · every key the screen has", View: func() string {
				b := screen(nil)
				typed(b, "?")
				return b.View(width)
			}()},
		}
	})
}

// metricsWidths are the three the metrics surface is drawn at: the narrowest
// terminal it still lines its columns up in, the working width, and the width
// the `Tools` artboard draws it at.
var metricsWidths = []int{60, 110, 130}

// goldenMetricsModels is the fixture table: a model priced and timed, one
// with a slower tail, and one from a gateway whose catalog returns bare ids —
// so the row that has no price and no p95 to state is captured beside the
// rows that do.
func goldenMetricsModels() []MetricsModel {
	return []MetricsModel{
		{Name: "gpt-5.2", Requests: "184", TokensIn: "2.9M", TokensOut: "318k",
			Spend: "$12.80", TTFT: "640ms", P95: "1.4s",
			Trend: []float64{31, 44, 42, 55, 63, 51, 88}},
		{Name: "claude-sonnet-4.6", Requests: "46", TokensIn: "1.1M", TokensOut: "96k",
			Spend: "$4.71", TTFT: "910ms", P95: "2.1s",
			Trend: []float64{8, 16, 41, 24, 15, 48, 30}},
		{Name: "gemini-3-flash", Requests: "12", TokensIn: "88k", TokensOut: "7k",
			Spend: "<$0.01", TTFT: "310ms", P95: "0.5s",
			Trend: []float64{0, 0, 6, 0, 0, 0, 14}},
		{Name: "house-model", Requests: "9", TokensIn: "42k", TokensOut: "3k",
			Spend: NoDuration, TTFT: "1.2s", P95: NoDuration,
			Trend: []float64{0, 0, 0, 0, 3, 0, 0}},
	}
}

// goldenMetricsBlocks is the fixture's meter blocks: the spend split with its
// unasked cost, and the two ratios the store had an answer for.
func goldenMetricsBlocks() []MetricsBlock {
	return []MetricsBlock{
		{Title: "where the money went", Field: "last 30 days", Bars: []MetricsBar{
			{Label: "$ run", Pct: 54, Text: "$9.94 · 54%", Note: "203 requests", Tone: MeterCategory},
			{Label: "copied", Pct: 28, Text: "$5.11 · 28%", Note: "31 requests", Tone: MeterCategory},
			{Label: "⊘ dismissed", Pct: 13, Text: "$2.41 · 13%", Note: "19 requests", Tone: MeterCategory},
			{Label: "✗ no answer", Pct: 5, Text: "$0.96 · 5%", Note: "9 requests",
				NoteTone: ToneRisk, Tone: MeterUnasked},
		}},
		{Title: "how the answers came back", Field: "251 requests", Bars: []MetricsBar{
			{Label: "gpt-5.2", Pct: 94, Text: "94% answered", Note: "173 of 184", Tone: MeterCategory},
			{Label: "claude-sonnet-4.6", Pct: 100, Text: "100% answered", Note: "46 of 46", Tone: MeterCategory},
			{Label: "gemini-3-flash", Pct: 75, Text: "75% answered", Note: "9 of 12", Tone: MeterCategory},
			{Label: "house-model", Pct: 100, Text: "100% answered", Note: "9 of 9", Tone: MeterCategory},
		}},
		{Title: "how the commands ran", Field: "203 runs", Bars: []MetricsBar{
			{Label: "gpt-5.2", Pct: 81, Text: "81% exited 0", Note: "164 of 203", Tone: MeterCategory},
		}},
	}
}

// TestGolden_MetricsScreen captures `shhh metrics` on the cockpit's language
// : the fixed-width right-aligned columns, the one sparkline per
// row that is never coloured, and the block meter every ratio is drawn as
// with its number stated beside it.
func TestGolden_MetricsScreen(t *testing.T) {
	captureGolden(t, "metrics-screen", "the metrics surface", metricsWidths, func(width int) []golden.Panel {
		screen := func(mut func(*MetricsScreen)) *MetricsScreen {
			m := &MetricsScreen{
				Subject: "last 30 days · 251 requests · 4 models",
				Spend:   "$18.42",
				Models:  goldenMetricsModels(),
				Blocks:  goldenMetricsBlocks(),
			}
			if mut != nil {
				mut(m)
			}
			return m
		}
		return []golden.Panel{
			{Label: "the surface · the table, the spend split, and the ratios under it",
				View: screen(nil).View(width)},
			{Label: "nothing priced · the split is over tokens and says so", View: screen(func(m *MetricsScreen) {
				m.Spend = ""
				for i := range m.Models {
					m.Models[i].Spend = NoDuration
				}
				m.Blocks[0].Title = "where the tokens went"
				for i, text := range []string{"2.1M · 54%", "1.1M · 28%", "504k · 13%", "194k · 5%"} {
					m.Blocks[0].Bars[i].Text = text
				}
			}).View(width)},
			{Label: "a short terminal · what fits is drawn, what went is named", View: screen(func(m *MetricsScreen) {
				m.maxLines = 16
			}).View(width)},
			{Label: "a shorter one · the table windows last and says what it holds back",
				View: screen(func(m *MetricsScreen) { m.maxLines = 7 }).View(width)},
			{Label: "nothing recorded · a heading over nothing says so", View: (&MetricsScreen{
				Subject: "all time · 0 requests · 0 models",
			}).View(width)},
			{Label: "[?] · the screen's keys and the glyph legend in the foot", View: screen(func(m *MetricsScreen) {
				m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
			}).View(width)},
		}
	})
}

// doctorWidths are the three the doctor surface is drawn at: the narrowest
// terminal a check row still reads in, the width the `Tools` artboard draws
// it at, and the two-pane split — where this screen, being a takeover
// surface, simply gets wider.
var doctorWidths = []int{60, 110, 130}

// goldenDoctorChecks is the fixture run: a pass, a warning with a fix, the
// failure the doctor screen leads with, a check with nothing to look at, and
// a pass that carries a duration — so a row of each shape is captured beside
// the others.
func goldenDoctorChecks() []DoctorCheck {
	return []DoctorCheck{
		{Name: "binary", Subject: "shhh 0.9.4", Detail: "darwin/arm64 · ~/.local/bin/shhh", Outcome: "ok"},
		{Name: "config", Subject: "~/.config/shhh/config.toml", Detail: "6 settings set", Outcome: "ok"},
		{Name: "model", Subject: "anthropic", Detail: "claude-opus-5 · no key in any of the four places",
			Outcome: "no key", State: DoctorFailed,
			Consequence: "no session will start until a key is found — every one exits on \"no provider\"",
			FixLabel:    "show the four places shhh looks",
			Fix: []string{
				"env       SHHH_API_KEY, ANTHROPIC_API_KEY — unset",
				"config    ~/.config/shhh/config.toml — no provider api_key",
				"profiles  no .toml in ~/.config/shhh/providers",
				"local     localhost:11434 — nothing listening",
			}},
		{Name: "store", Subject: "~/.local/share/shhh/shhh.db",
			Detail: "opened · migrations current · 56 kB", Outcome: "ok"},
		{Name: "sandbox", Subject: "no containment mechanism", Detail: "sandbox-exec not found",
			Outcome: "uncontained", Duration: "0.1s", State: DoctorFailed,
			Consequence: "every approval will show ⚠ UNCONTAINED, and an approved command runs as you",
			FixLabel:    "show the fix for this host",
			Fix: []string{
				"sandbox-exec ships with macOS; a PATH that hides /usr/bin is the usual cause",
				"shhh doctor                        to check it took",
			}},
		{Name: "engine", Subject: "podman", Detail: "no sandbox image configured",
			Outcome: "no image", State: DoctorWarned,
			Consequence: "the engine is there, so only the image stands between this host and a sandbox",
			Fix:         []string{"shhh config set sandbox.container_image <name>@sha256:<digest>"}},
		{Name: "git", Subject: "~/src/shhh", Detail: "3 files changed, all tracked",
			Outcome: "ok", Duration: "0.2s"},
		{Name: "tools", Subject: "fd, ast-grep", Detail: "no sd/tokei · gopls", Outcome: "ok"},
		{Name: "memory", Subject: "nothing remembered yet", Detail: "~/src/shhh",
			Outcome: "empty", State: DoctorSkipped},
		{Name: "update", Subject: "shhh 0.9.5 is out", Detail: "this machine is on 0.9.4",
			Outcome: "out of date", State: DoctorWarned, FixLabel: "show how to upgrade",
			Fix: []string{"brew upgrade shhh", "go install github.com/rfizzle/shhh/cmd/shhh@latest"}},
	}
}

// TestGolden_DoctorScreen captures `shhh doctor` on the cockpit's language
// : the grid row per check, the consequence stated in the words
// of the surface the reader will meet it on, and the fix offered on the row
// that failed rather than in a footer.
func TestGolden_DoctorScreen(t *testing.T) {
	captureGolden(t, "doctor-screen", "the doctor surface", doctorWidths, func(width int) []golden.Panel {
		screen := func(mut func(*DoctorScreen)) *DoctorScreen {
			d := &DoctorScreen{Checks: goldenDoctorChecks(), Elapsed: "1.4s"}
			if mut != nil {
				mut(d)
			}
			return d
		}
		return []golden.Panel{
			{Label: "the run · a row per check, the fix offered on the ones that need it",
				View: screen(nil).View(width)},
			{Label: "the fix open · under the row it belongs to, one indent past the consequence",
				View: func() string {
					d := screen(nil)
					d.Update(key("enter"))
					return d.View(width)
				}()},
			{Label: "the pointer moved · the next check that needs something takes the live key",
				View: func() string {
					d := screen(nil)
					d.Update(key("down"))
					return d.View(width)
				}()},
			{Label: "still going · what has answered, one running, the rest queued",
				View: screen(func(d *DoctorScreen) {
					d.Running = true
					d.Elapsed = "0.3s"
					d.Checks[3] = DoctorCheck{Name: "store", Subject: "the local store",
						Outcome: OutcomeRunning, State: DoctorRunning}
					for i := 4; i < len(d.Checks); i++ {
						d.Checks[i] = DoctorCheck{Name: d.Checks[i].Name,
							Subject: "not started", Outcome: OutcomeQueued,
							Duration: NoDuration, State: DoctorQueued}
					}
				}).View(width)},
			{Label: "a short terminal · the passes go first, and the marker names them",
				View: screen(func(d *DoctorScreen) { d.MaxLines = 18 }).View(width)},
			{Label: "the keys · [?] over a screen that has five of them",
				View: func() string {
					d := screen(nil)
					d.Update(key("?"))
					return d.View(width)
				}()},
			{Label: "the theme file · refused whole with the reason, then read",
				View: (&DoctorScreen{Elapsed: "0.2s", Checks: []DoctorCheck{
					{Name: "theme", Subject: "~/.config/shhh/theme.toml", Detail: "auto → dark",
						Outcome: "refused", State: DoctorWarned,
						Consequence: "the default theme runs instead of this file",
						FixLabel:    "fix the file",
						Fix: []string{
							`name "solarized" is not a theme (auto, dark, light, charm)`,
							"it takes one key, name, one of auto, dark, light, charm",
						}},
					{Name: "theme", Subject: "~/.config/shhh/theme.toml", Detail: "charm", Outcome: "ok"},
				}}).View(width)},
			{Label: "a clean run · no pointer, no fix key, and nothing to act on",
				View: (&DoctorScreen{Elapsed: "0.9s", Checks: []DoctorCheck{
					{Name: "binary", Subject: "shhh 0.9.4", Detail: "darwin/arm64", Outcome: "ok"},
					{Name: "sandbox", Subject: "sandbox-exec",
						Detail: "Seatbelt · workspace profile", Outcome: "contained"},
					{Name: "git", Subject: "~/src/shhh", Detail: "clean", Outcome: "ok", Duration: "0.2s"},
				}}).View(width)},
		}
	})
}

// goldenRateRows is the fixture: a command that ran and worked, one that was
// copied and never ran at all, one that ran and failed, a long one — so the
// outcome vocabulary and the wrap are both captured — and a session, which is
// the other kind of thing the one card asks about.
func goldenRateRows() []RateRow {
	command := func(r RateRow) RateRow {
		r.Kind, r.Verb = ActivityCommand, "run"
		return r
	}
	return []RateRow{
		command(RateRow{ID: "c1", Prompt: "delete every log file older than a week",
			Target: "find . -name '*.log' -mtime +7 -delete",
			When:   "4m ago", Outcome: "exit 0", State: ActivityDone}),
		command(RateRow{ID: "c2", Prompt: "show the ten biggest files here",
			Target: "du -ah . | sort -rh | head -10",
			When:   "yesterday", Outcome: "copied", State: ActivityDone}),
		command(RateRow{ID: "c3", Prompt: "rebase onto main and force push",
			Target: "git rebase main && git push --force-with-lease",
			When:   "tue", Outcome: "exit 128", State: ActivityFailed}),
		command(RateRow{ID: "c4", Prompt: "find every reference to ErrRoundLimit under internal and sort them",
			Target: "rg --hidden --glob '!.git' --line-number 'ErrRoundLimit' internal/agent internal/ui | sort -u",
			When:   "mon", Outcome: "exit 0", State: ActivityDone}),
		{ID: "s5", Prompt: "get the observe dashboard to show the gate pass rate",
			Kind: ActivitySubagent, Verb: "agent",
			Target: "2026-09-01T18-02 · chat · claude-opus-5 · 14 turns",
			When:   "mon", Outcome: "completed", State: ActivityDone},
	}
}

// TestGolden_RateScreen captures `shhh rate`: one card holding both halves of
// the question, the three answers on the key row, and the row once there is
// nothing left to answer.
func TestGolden_RateScreen(t *testing.T) {
	captureGolden(t, "rate-screen", "the rating screen", goldenWidths, func(width int) []golden.Panel {
		screen := func(mut func(*RateScreen)) *RateScreen {
			r := &RateScreen{Rows: goldenRateRows(), maxLines: 20}
			if mut != nil {
				mut(r)
			}
			return r
		}
		return []golden.Panel{
			{Label: "the question · what was asked, what came back, and what it exited",
				View: screen(nil).View(width)},
			{Label: "answered · the next card already, and this one never ran at all",
				View: func() string {
					r := screen(nil)
					r.Update(key("y"))
					return r.View(width)
				}()},
			{Label: "a long command · continued under its own row, never clipped away",
				View: screen(func(r *RateScreen) { r.focus = 3 }).View(width)},
			{Label: "a session · the same card over an agent run, and no rail on a good one",
				View: screen(func(r *RateScreen) { r.focus = 4 }).View(width)},
			{Label: "a session that was given up on · the rail and the glyph every broken row takes",
				View: screen(func(r *RateScreen) {
					r.focus = 4
					r.Rows[4].Outcome, r.Rows[4].State = "abandoned", ActivityDenied
				}).View(width)},
			{Label: "a short terminal · the card folds behind a counted tail",
				View: screen(func(r *RateScreen) { r.focus = 3; r.maxLines = 10 }).View(width)},
			{Label: "a write that failed · the notice, and the entry left unrated",
				View: screen(func(r *RateScreen) {
					r.focus = 2
					r.Notice = "rate: database is locked"
				}).View(width)},
			{Label: "nothing left to answer · the three answers are gone from the row",
				View: screen(func(r *RateScreen) { r.focus = len(r.Rows) }).View(width)},
			{Label: "[?] · every key the screen has",
				View: func() string {
					r := screen(nil)
					r.Update(key("?"))
					return r.View(width)
				}()},
		}
	})
}

// TestGolden_ProfileScreen captures the drafting flow at each of its steps:
// the brief with the pointer in the field and then on a starting point, the
// wait, one question with the last answer still above it, and the draft in
// its sections over its card — the sections with the pointer on one, on
// another further down, with a note open under one and with its redraft
// waited on, the card holding the keyboard on a short surface, where the
// card's refusal to give ground is visible, and a save asked again.
func TestGolden_ProfileScreen(t *testing.T) {
	captureGolden(t, "profile-screen", "the profile drafter", goldenWidths, func(width int) []golden.Panel {
		starts := []string{
			"a test writer who adds table-driven tests for a package and runs them",
			"a reviewer who reads a diff for security problems and reports by severity",
			"a docs keeper who updates the documentation a change made stale, and nothing else",
		}
		brief := func(mut func(*ProfileScreen)) *ProfileScreen {
			p := NewProfileScreen("/agents new")
			p.Subject = "a coding agent · reviewer tester"
			p.MaxLines = 24
			p.AskBrief("What should this agent do? Say the job however you like — what it changes, what it checks, what it must leave alone.",
				"or start from one of these", starts)
			if mut != nil {
				mut(p)
			}
			return p
		}
		drafted := func(height int, mut func(*ProfileScreen)) *ProfileScreen {
			p := NewProfileScreen("/agents new")
			p.Subject = "a coding agent · reviewer tester"
			p.MaxLines = height
			p.brief.of = 2
			p.Show(sectionedDraft(), []SelectOption{
				{Label: "Save to this project", Desc: ".shhh/agents"},
				{Label: "Save globally", Desc: "~/.config/shhh/agents"},
			})
			if mut != nil {
				mut(p)
			}
			return p
		}
		return []golden.Panel{
			{Label: "the brief · the field has the keyboard, the starting points are under it",
				View: brief(nil).View(width)},
			{Label: "the pointer moved onto a starting point · enter takes that one instead",
				View: brief(func(p *ProfileScreen) {
					p.Update(key("down"))
					p.Update(key("down"))
				}).View(width)},
			{Label: "the wait · the step it was started from, and the key that stops it",
				View: brief(func(p *ProfileScreen) {
					p.Work("drafting")
					p.Frame = 3
					p.Elapsed = "4.2s"
				}).View(width)},
			{Label: "one question · the answers already given stay above it",
				View: func() string {
					p := brief(nil)
					p.Answered("Which package should it start from?", "internal/agent")
					p.AskQuestion("Should it run the tests as well as write them?", 2, 2)
					return p.View(width)
				}()},
			{Label: "the draft in sections · Purpose selected, the card under them the only write",
				View: drafted(46, nil).View(width)},
			{Label: "one selected further down · a section the person edited, and its keys",
				View: drafted(46, func(p *ProfileScreen) {
					p.Update(key("down"))
					p.Update(key("down"))
				}).View(width)},
			{Label: "a section refining · the note under it, the rest sent as fixed context",
				View: drafted(46, func(p *ProfileScreen) {
					for range 3 {
						p.Update(key("down"))
					}
					p.Update(key("enter"))
					for _, r := range "run go vet as well" {
						p.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
					}
				}).View(width)},
			{Label: "the wait, on that section · the other sections stand",
				View: drafted(46, func(p *ProfileScreen) {
					for range 3 {
						p.Update(key("down"))
					}
					p.Work("redrafting Method")
					p.Frame = 3
					p.Elapsed = "2.1s"
				}).View(width)},
			{Label: "a short surface · the card holds the keyboard and never gives ground, the pane folds",
				View: drafted(26, func(p *ProfileScreen) { p.Update(key("tab")) }).View(width)},
			{Label: "the file already exists · the draft asks again, saying so",
				View: drafted(46, func(p *ProfileScreen) {
					p.Update(key("tab"))
					p.Warn("a profile named test-writer is already in .shhh/agents.")
				}).View(width)},
		}
	})
}

// sectionedDraft is the artboard's draft: five prose sections — one refined,
// one the person's own, one the drafter left empty — then the three field
// blocks.
func sectionedDraft() ProfileDraftView {
	return ProfileDraftView{
		Name:        "test-writer",
		Description: "adds table-driven tests for a package and runs them",
		Sections: []ProfileSection{
			{Name: "Purpose", Prose: true, Revised: true, Mark: "· refined once",
				Body: "Adds table-driven tests for one package at a time. Done when every exported function in the package has a case in its table and the package's tests pass."},
			{Name: "Scope", Prose: true,
				Body: "The package it was pointed at and its _test.go files. Leaves the package's exported API, every other package and the goldens alone."},
			{Name: "Restrictions", Prose: true, Revised: true, Mark: "· edited by you", MarkTone: ProfileMarkMine,
				Body: "Never changes an expected value to make a case pass. Never deletes a test. Never edits a file outside the package."},
			{Name: "Method", Prose: true,
				Body: "Reads the package, then the tests it already has, then writes the cases the table is missing. Runs the package's tests after each file and reads the failures before the next."},
			{Name: "Report", Prose: true, Mark: "⚠ empty · the drafter left it; a report is required", MarkTone: ProfileMarkEmpty},
			{Name: "Tools", Value: "read + write + execute", Tone: ToneRisk, Detail: "it can change things, in its own copy of the tree", Pick: "open the selector"},
			{Name: "Commands", Value: "none stated", Tone: ToneQuiet, Detail: "the session's own command lists apply"},
			{Name: "Model", Value: "inherited from this session", Detail: "reasoning medium · 8.0k tokens"},
		},
	}
}

// screenFamilyWidths are the two the family is captured at: the narrowest
// terminal the chrome has to keep a stated way out on, and the widest, where
// every field of every header is showing at once.
var screenFamilyWidths = []int{60, 130}

// TestGolden_ScreenFamily captures the ten take-over screens' chrome side
// by side. Each of them has its own golden already; this one exists because
// the thing that drifted was never visible in any single screen's capture —
// it was the screens disagreeing about which half of the header gives ground,
// and that is only readable with all of them in one file at the same two
// widths. It is also what a screen joining the family is held to: the last
// two arrived from a chrome of their own, and this file is where they are
// read beside the seven that were already here.
func TestGolden_ScreenFamily(t *testing.T) {
	captureGolden(t, "screen-family", "the take-over screens through one chrome", screenFamilyWidths,
		func(width int) []golden.Panel {
			context := goldenContextScreen()
			profile := NewProfileScreen("/agents new")
			profile.Subject = "a coding agent · reviewer tester"
			profile.MaxLines = 12
			profile.AskBrief("What should this agent do?", "or start from one of these", nil)
			return []golden.Panel{
				{Label: "doctor · the count on the left, the clock and the keys on the right",
					View: (&DoctorScreen{
						Checks: goldenDoctorChecks(), Elapsed: "1.4s", MaxLines: 12,
					}).View(width)},
				{Label: "metrics · the spend rides with the one key the screen has",
					View: (&MetricsScreen{
						Subject: "last 30 days · 251 requests · 4 models", Spend: "$18.42",
						Models: goldenMetricsModels(), maxLines: 12,
					}).View(width)},
				{Label: "config · the file, and what is standing against it, over the flows section",
					View: (&ConfigScreen{
						Path: "~/.config/shhh/config.toml", Rows: append(goldenFlowRows(), goldenConfigRows()...),
						Changed: 2, maxLines: 12, InSession: true,
					}).View(width)},
				{Label: "history · the subject, and a foot key row that states the way out",
					View: (&HistoryScreen{
						Rows: goldenHistoryRows(), Subject: "6 entries · 2 run", maxLines: 12,
					}).View(width)},
				{Label: "rate · the same header over one card",
					View: (&RateScreen{Rows: goldenRateRows(), maxLines: 12}).View(width)},
				{Label: "context · the occupancy is the tally beside the keys",
					View: func() string { context.maxLines = 12; return context.View(width) }()},
				{Label: "the profile drafter · the way out is the whole right-hand run",
					View: profile.View(width)},
				{Label: "snippets · the list, the command it would run, and the promise that it will not",
					View: (&SnippetScreen{
						Rows: snippetRows(), Subject: "3 snippets", maxLines: 12,
					}).View(width)},
				{Label: "the saved-chat browser · a row another session holds says so in a word",
					View: (&ChatScreen{
						listScreen: listScreen[ChatRow]{Focus: 1},
						Rows:       chatRows(), Subject: "3 conversations", MaxLines: 12,
					}).View(width)},
				{Label: "sources · the list is grouped under the hosts it read",
					View: (&SourcesScreen{
						listScreen: listScreen[SourcesRow]{Focus: 1},
						Rows:       sourceRows(), Subject: "2 pages · 1 host · 1 search", maxLines: 12,
					}).View(width)},
				{Label: "safety · the reading, its subject beside the title and the way back on the right",
					View: (&SafetyScreen{
						Sections: safetySections(), Subject: "manual · sandbox-exec", maxLines: 12,
					}).View(width)},
				{Label: "steps · the session's own list, the run the transcript titled for the step beside it",
					View: func() string { s := stepsScreen(1); s.maxLines = 12; return s.View(width) }()},
				{Label: "readings · every reading the session took, the one under the pointer whole beside it",
					View: func() string { s := readingsScreen(0); s.maxLines = 12; return s.View(width) }()},
				{Label: "turns · every turn the session ran, the close of the one under the pointer beside it",
					View: func() string { s := turnsScreen(2); s.maxLines = 12; return s.View(width) }()},
				{Label: "alerts · every command the session broke, standing first, the one under the pointer's account beside it",
					View: func() string { s := alertsScreen(0, false); s.maxLines = 12; return s.View(width) }()},
				{Label: "spend · the session's bill by model, by child and by turn, the row under the pointer's account beside it",
					View: func() string { s := spendScreen(1); s.MaxLines = 12; return s.View(width) }()},
				{Label: "tools · where the session's tools came from, the source under the pointer's account beside it",
					View: func() string { s := toolsScreen(3); s.maxLines = 12; return s.View(width) }()},
			}
		})
}

// withTheme draws the rest of the test through one of the shipped tables and
// puts the session's own back afterwards. Mono is turned off first because it
// outranks a theme, which is the right order everywhere except in a capture
// that is about the table.
func withTheme(t *testing.T, name string) {
	t.Helper()
	wasMono, wasTheme := Mono(), ThemeName()
	SetMono(false)
	if err := SetTheme(name); err != nil {
		t.Fatalf("theme %q: %v", name, err)
	}
	t.Cleanup(func() {
		_ = SetTheme(wasTheme)
		SetMono(wasMono)
	})
}

// TestGolden_LightTable captures the light ground's column on the surfaces
// that spend the tokens whose job changes with the ground: the two chrome
// greys on a row's counts and tail, the intraline tints and the diff's two
// verdicts, and the card's border, keys and crest.
//
// It is a chosen few and not the whole catalog on purpose. What the captures
// above hold is the layout, which the table cannot move; what this one holds
// is the colour assignment, which is the ansi block and is the same in every
// file that draws the same token. Capturing the catalog twice would double
// the review surface to restate one column.
func TestGolden_LightTable(t *testing.T) {
	captureTable(t, ThemeLight, "light-table", []int{60, 110},
		"the light ground's column, on the surfaces that spend it")
}

// TestGolden_HighContrastTable is the same three surfaces through the
// high-contrast table, at every width the set holds: the ramp on the rows, the
// tints and verdicts on the diff, the border and keys on the card.
func TestGolden_HighContrastTable(t *testing.T) {
	captureTable(t, ThemeHighContrast, "high-contrast-table", goldenWidths,
		"the high-contrast column, on the surfaces that spend it")
}

// TestGolden_CatppuccinMochaTable is the same three surfaces through the
// Catppuccin Mocha table, at every width the set holds.
func TestGolden_CatppuccinMochaTable(t *testing.T) {
	captureTable(t, ThemeCatppuccinMocha, "catppuccin-mocha-table", goldenWidths,
		"the Catppuccin Mocha column, on the surfaces that spend it")
}

// TestGolden_DraculaTable is the same three surfaces through the Dracula
// table, at every width the set holds.
func TestGolden_DraculaTable(t *testing.T) {
	captureTable(t, ThemeDracula, "dracula-table", goldenWidths,
		"the Dracula column, on the surfaces that spend it")
}

// TestGolden_TokyoNightTable is the same three surfaces through the Tokyo
// Night table, at every width the set holds.
func TestGolden_TokyoNightTable(t *testing.T) {
	captureTable(t, ThemeTokyoNight, "tokyo-night-table", goldenWidths,
		"the Tokyo Night column, on the surfaces that spend it")
}

// TestGolden_GruvboxDarkTable is the same three surfaces through the Gruvbox
// Dark table, at every width the set holds.
func TestGolden_GruvboxDarkTable(t *testing.T) {
	captureTable(t, ThemeGruvboxDark, "gruvbox-dark-table", goldenWidths,
		"the Gruvbox Dark column, on the surfaces that spend it")
}

// TestGolden_NordTable is the same three surfaces through the Nord table, at
// every width the set holds.
func TestGolden_NordTable(t *testing.T) {
	captureTable(t, ThemeNord, "nord-table", goldenWidths,
		"the Nord column, on the surfaces that spend it")
}

// TestGolden_OneDarkTable is the same three surfaces through the One Dark
// table, at every width the set holds.
func TestGolden_OneDarkTable(t *testing.T) {
	captureTable(t, ThemeOneDark, "one-dark-table", goldenWidths,
		"the One Dark column, on the surfaces that spend it")
}

// TestGolden_GruvboxLightTable is the same three surfaces through the Gruvbox
// Light table, at every width the set holds.
func TestGolden_GruvboxLightTable(t *testing.T) {
	captureTable(t, ThemeGruvboxLight, "gruvbox-light-table", goldenWidths,
		"the Gruvbox Light column, on the surfaces that spend it")
}

// TestGolden_SoftTable is the same three surfaces through the soft table, at
// every width the set holds.
func TestGolden_SoftTable(t *testing.T) {
	captureTable(t, ThemeSoft, "soft-table", goldenWidths,
		"the soft column, on the surfaces that spend it")
}

// TestGolden_EverforestDarkTable is the same three surfaces through the
// Everforest Dark table, at every width the set holds.
func TestGolden_EverforestDarkTable(t *testing.T) {
	captureTable(t, ThemeEverforest, "everforest-table", goldenWidths,
		"the Everforest column, on the surfaces that spend it")
}

// TestGolden_ColorblindTable is the colour-blind table on the three surfaces
// that spend its signal inks: the diff, where blue and orange tell the added
// line from the removed one; the approval card; and the step card in the
// states that tone its glyph, outcome and strip. The .ansi block is the
// record to read: the added and removed lines carry different colours that
// stay apart under the three simulated deficiencies.
func TestGolden_ColorblindTable(t *testing.T) {
	withColorProfile(t, colorprofile.ANSI256)
	withTheme(t, ThemeColorblind)
	for _, width := range goldenWidths {
		running := StepCard{Kind: ActivityCommand, State: ActivityRunning, Rail: true, Verb: "ran",
			Subject: "go test ./internal/ui/...", Duration: "42s", Tail: "--- FAIL: TestReplyGolden (0.42s)",
			Body: "Running the suite once to see which golden moved."}
		write := StepCard{Kind: ActivityEdit, Rail: true, Verb: "wrote", Subject: ".plan/BACKLOG.md",
			Outcome: "+41", Duration: "1m04s", Body: "Writing the epic and two stories now, appended after the last one.",
			Evidence: "+ ## A Code Block Is Copied by Itself", EvidenceRight: "≡ on target · 2 stories"}
		golden.Assert(t, widthName("colorblind-table", width), golden.Case{
			Surface: "the colour-blind column, on the surfaces that spend the signal inks",
			Width:   width,
			Panels: []golden.Panel{
				{Label: "diff · the two verdicts and the hunk heading", View: (&DiffView{
					Path: "internal/agent/loop.go", Verb: "edit",
					Hunks: goldenHunks(), Mode: DiffExpanded, Height: 14, MaxLines: 12,
				}).View(width)},
				{Label: "card · the border, the question and the keys", View: (&ApprovalCard{
					Variant:     ApprovalCommand,
					Title:       "Approve command",
					ActGlyph:    "$",
					Act:         "go test ./internal/agent/...",
					Answer:      "run it once",
					AllowAlways: true,
					AlwaysHint:  "allow commands without asking this session",
				}).View(width)},
				{Label: "step card · a failed step with its strip", View: largeStep().View(width)},
				{Label: "step card · a command running, its tail", View: running.View(width)},
				{Label: "step card · a write", View: write.View(width)},
			},
		})
	}
}

func captureTable(t *testing.T, theme, name string, widths []int, surface string) {
	t.Helper()
	withColorProfile(t, colorprofile.ANSI256)
	withTheme(t, theme)
	for _, width := range widths {
		golden.Assert(t, widthName(name, width), golden.Case{
			Surface: surface,
			Width:   width,
			Panels: []golden.Panel{
				{Label: "rows · the chrome greys, a failure, a denial and the reading cursor", View: strings.Join([]string{
					ActivityRow{
						Kind: ActivityTool, Verb: "read", Target: "internal/agent/loop.go",
						Counts: "218 lines", Duration: "0.6s",
					}.View(width),
					ActivityRow{
						Kind: ActivityCommand, Verb: "run", Target: "go test ./internal/agent/...",
						State: ActivityFailed, Outcome: OutcomeExit(1), Duration: "21.4s",
						Expanded: true,
						Detail:   []string{"--- FAIL: TestRoundLimit (0.00s)"},
					}.View(width),
					ActivityRow{
						Kind: ActivityCommand, Verb: "run", Target: "rm -rf ./build",
						State: ActivityDenied, ByRule: true,
						Outcome: OutcomeBy(OutcomeDenied, "auto · plan mode"), Duration: NoDuration,
					}.View(width),
					ActivityRow{
						Kind: ActivityCommand, Verb: "run", Target: "go build ./cmd/shhh",
						State: ActivityRunning, Outcome: OutcomeRunning,
					}.View(width),
					ActivityRow{
						Kind: ActivityTool, Verb: "read", Target: "internal/agent/loop.go",
						selected: true, Counts: "218 lines", Duration: "0.6s",
					}.View(width),
				}, "\n")},
				{Label: "diff · the two verdicts and the hunk heading", View: (&DiffView{
					Path: "internal/agent/loop.go", Verb: "edit",
					Hunks: goldenHunks(), Mode: DiffExpanded, Height: 14, MaxLines: 12,
				}).View(width)},
				{Label: "card · the border, the question and the keys", View: (&ApprovalCard{
					Variant:     ApprovalCommand,
					Title:       "Approve command",
					ActGlyph:    "$",
					Act:         "go test ./internal/agent/...",
					Answer:      "run it once",
					AllowAlways: true,
					AlwaysHint:  "allow commands without asking this session",
				}).View(width)},
			},
		})
	}
}
