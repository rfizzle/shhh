package chat

// First contact (docs/interface/surfaces.md#the-start-screen). An
// empty session is the one screen every user sees and the one that used to
// say the least: a single italic sentence in the middle of a blank viewport.
// It now states what shhh already knows about the checkout that the header
// row does not — toolchain, dirty count, package count — names the files it
// read into the system prompt and the quality gate that will run without
// asking, and offers three concrete pieces of work.
//
// Two rules keep it from becoming a wizard. Everything on it was computed
// once, at session start, by the survey the CLI hands in; View does
// arithmetic on strings and nothing else. And typing dismisses the list — the
// suggestions and their keys go, the facts stay — because the input textarea
// owns every ordinary key and an offer nothing accepts is worse than no
// offer.

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/rfizzle/shhh/internal/project"
	"github.com/rfizzle/shhh/internal/sidejobs"
	"github.com/rfizzle/shhh/internal/trust"
	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/rfizzle/shhh/internal/ui/keys"
)

// StartGate is the quality-gate configuration in effect, which the screen
// names because it governs what runs without an approval.
type StartGate struct {
	// Path is where the config was looked for, stated whether or not it was
	// found — a gate that is not configured is only actionable if you know
	// which file to write.
	Path string
	// Suite is the default suite's name and Checks the checks it runs.
	// Suites counts every configured suite.
	Suite  string
	Checks []string
	Suites int
	// Err is a config that exists but does not load. It is reported rather
	// than swallowed: a broken gate is not an absent one.
	Err string
}

// Configured reports a gate that loaded.
func (g StartGate) Configured() bool { return g.Suite != "" }

// StartRecent is the most recent saved session, behind the resume
// suggestion. Priced marks a cost that came from an observability record;
// without one the clause is dropped rather than printed as $0.00.
type StartRecent struct {
	Present bool
	Name    string
	// Title is the session's generated title, shown ahead of the count so
	// a timestamp of a name still says what the conversation was about.
	Title   string
	Turns   int
	Updated time.Time
	Cost    float64
	Priced  bool
	// Held marks that a newer conversation was stepped past to reach this
	// one, because another running session is autosaving into its slot. It
	// is a flag rather than that slot's name: which conversation the other
	// session is having is its own, and this screen states only that one was
	// there.
	// See docs/capabilities/sessions-and-memory.md#a-session-knows-it-is-not-alone.
	Held bool
	// Handoff is the first line of the handoff the person left on it, which
	// is the offer's detail where there is one
	// (docs/capabilities/sessions-and-memory.md#a-session-can-leave-a-handoff).
	Handoff string
}

// StartProfile is the backlog profile in force, named and placed: which one,
// and where it was read from.
type StartProfile struct {
	Name string
	From string
}

// StartReady is the backlog's next item that can be started, named in the
// profile's own words. The zero value is no backlog, or none ready.
type StartReady struct {
	Present bool
	// Slug is the item's name, what a command takes; Title is its heading;
	// Noun is what the profile calls one item ("story", "task").
	Slug, Title, Noun string
}

// StartBranch is the checkout's branch when it is ahead of the default
// branch: the work in hand. The zero value is a checkout that is not on
// such a branch.
type StartBranch struct {
	// Ahead is the commits the branch holds that the default branch does not.
	Ahead int
	// Pushed marks that none of them is missing from the branch's upstream.
	Pushed bool
}

// NotReadKey is one key of the checkout's settings file that was not read, and
// why.
type NotReadKey struct {
	Key    string
	Reason string
}

// notReadKeys is the distinct keys, in the order the file wrote them.
func notReadKeys(not []NotReadKey) []string {
	var keys []string
	for _, n := range not {
		if !slices.Contains(keys, n.Key) {
			keys = append(keys, n.Key)
		}
	}
	return keys
}

// StartInfo is everything the start screen renders, gathered once by the CLI
// at session start.
type StartInfo struct {
	Project project.Info
	Gate    StartGate
	Recent  StartRecent
	// Wordings are the keys this checkout supplied a wording for, in the
	// order the settings state them. They are on the screen for the reason
	// the checkout's settings file is: a session running words the reader
	// never wrote is one they cannot account for from their own files.
	Wordings []string
	// NotRead are the keys the checkout's settings file named and the load
	// did not read, one per key or dropped scope entry, and NotReadLines the
	// sentences that say so. They are on the screen and in /status for the
	// reason the file is: a person who wrote a restriction in the checkout
	// and believes it is in force is the failure the skip must not leave.
	NotRead      []NotReadKey
	NotReadLines []string
	// Profile is the backlog profile this project's items are written in and
	// worked under, and the zero value is the one a checkout of code has
	// always run. It is on the screen beside the root for the reason the
	// root is: what an item is called, which fields it carries and which
	// steps a run takes are all different here, and a reader who does not
	// know which profile is in force cannot account for any of them.
	Profile StartProfile
	// Backlog is the root the backlog was keyed on where that is not this
	// directory's project — a session standing outside every project, which
	// reads the root a settings file named or the global list. Empty is the
	// ordinary session, whose backlog is the project's and needs no line of
	// its own. See docs/capabilities/todo.md#where-the-backlog-lives.
	Backlog string
	// Trust is what this checkout was not allowed to put into the session.
	// It is on the screen because it is the difference between a session
	// that is small and one that is small for a reason, and it backs
	// /status and /trust for the same reading (trust.go).
	Trust Trust
	// Ready and Branch are the two facts the checkout states about what is
	// next, read once at session start. They feed the read-only slot and
	// nothing else (readOnlyOffers).
	Ready  StartReady
	Branch StartBranch
	// Patterns is how many proposals /patterns would list for this
	// checkout, read once at session start; zero offers none. It feeds the
	// read-only slot and nothing else.
	Patterns int
	// Now fixes the clock the "4m ago" clause is measured against; the zero
	// value means time.Now, which is what the product uses and the tests do
	// not.
	Now time.Time
	// FirstRun is the machine's first session of shhh, which the CLI reads
	// off the marker in the data directory. It puts the three keys every
	// session turns on above the key row, once
	// (docs/interface/surfaces.md#the-start-screen).
	FirstRun bool
}

// WithFirstRun marks the session as the machine's first, which the start
// screen answers with its block of three keys. It is a mark on the facts
// already supplied rather than a fact of its own, so a host with no start
// screen gains nothing from it.
func (m Model) WithFirstRun() Model {
	if m.start == nil {
		return m
	}
	// A copy rather than a write through the pointer: the model is a value,
	// and every copy of it shares the one StartInfo.
	info := *m.start
	info.FirstRun = true
	m.start = &info
	return m
}

// startScreenShowing reports whether the empty session renders the screen
// rather than the welcome line. The latch is the interesting half: once a
// session has said something to the model or loaded a conversation, /clear
// empties the transcript but does not make the session new again, so the
// screen does not come back.
func (m Model) startScreenShowing() bool {
	return m.start != nil && !m.startSpent && len(m.transcript) == 0
}

// startChoosing reports whether the suggestion list is live — showing, and
// with the keys still free. A draft in the input dismisses the list: the
// reader has said what they want, and ↑ belongs to the input history again.
func (m Model) startChoosing() bool {
	if !m.startScreenShowing() || m.state != stateInput || m.attachedTo != "" {
		return false
	}
	if m.completionActive() || m.browsingHistory() {
		return false
	}
	return strings.TrimSpace(m.input.Value()) == ""
}

// spendStartScreen retires the screen for the rest of the session.
func (m *Model) spendStartScreen() { m.startSpent = true }

// startKey moves the suggestion list one row while it is live. It reports
// false when the screen is not claiming the movement, leaving the ordinary
// handlers (input history, submit) exactly as they were.
//
// It takes the direction and not the keystroke: the screen has no movement
// binding of its own — it stands under the draft, which is holding the
// keyboard, so what moves it is whichever of the draft's own keys the router
// already matched (keyroute.go).
func (m Model) startKey(delta int) (Model, bool) {
	if !m.startChoosing() {
		return m, false
	}
	screen, actions := m.startScreen()
	if len(actions) == 0 {
		return m, false
	}
	m.startFocus = screen.FocusAfter(delta)
	// The pointer is pane content, not panel height: the rows are re-rendered
	// here, because the resize hook only sets lines when the pane's size has
	// changed, which on a keypress it never has.
	m.refreshTranscript()
	return m, true
}

// startAction is what enter types on behalf of the focused suggestion. It
// returns "" when the screen is not claiming enter. Choosing a suggestion and
// typing it are the same act by construction — the action is a line of input,
// dispatched through the same submit path — so a suggestion can never reach
// somewhere typing could not.
func (m Model) startAction() string {
	if !m.startChoosing() {
		return ""
	}
	_, actions := m.startScreen()
	if m.startFocus < 0 || m.startFocus >= len(actions) {
		return ""
	}
	return actions[m.startFocus]
}

// clickOffer runs the offer a click on the pane's line landed on, exactly as
// enter on it would, and does nothing for a line that is not an offer. The
// pointer goes to the row first, so what ran is the row that is lit. The
// line is resolved by the component that laid the rows out
// (components.StartScreen.OfferAt) rather than by reading the rendered text
// back, which is the rule the rail's targets set (click.go).
func (m Model) clickOffer(line int) (tea.Model, tea.Cmd) {
	i, action, ok := m.startOfferLine(line)
	if !ok {
		return m, nil
	}
	m.startFocus = i
	m.input.SetValue(action)
	return m.submitInput()
}

// startOfferLine is which offer the pane's line draws and the line of input
// behind it, while the list is live; with the list dismissed no line is an
// offer.
func (m Model) startOfferLine(line int) (int, string, bool) {
	if !m.startChoosing() {
		return 0, "", false
	}
	screen, actions := m.startScreen()
	screen.Height = m.viewportHeight()
	i, ok := screen.OfferAt(m.transcriptWidth(), line)
	if !ok || i < 0 || i >= len(actions) {
		return 0, "", false
	}
	return i, actions[i], true
}

// renderStartScreen draws the screen for the transcript pane.
func (m Model) renderStartScreen(width int) string {
	screen, _ := m.startScreen()
	if !m.startChoosing() {
		// Typing dismisses the list, not the facts — and not the
		// navigation line or the first-run block, whose keys are still live.
		screen.Suggestions, screen.Lead = nil, ""
		screen.Hint, screen.Typing = nil, ""
	}
	// The pane's rows, not the terminal's: the screen wears a face only where
	// there are rows to spare after the offers, and the offers are laid out
	// inside this pane rather than inside the window around it.
	screen.Height = m.viewportHeight()
	return screen.View(width)
}

// startScreen builds the component and the action line behind each
// suggestion, in one pass so the two can never drift apart.
func (m Model) startScreen() (components.StartScreen, []string) {
	info := m.start
	if info == nil {
		return components.StartScreen{}, nil
	}
	draft := ""
	if m.toolchainDraftOffered() {
		draft = toolchainDraftTitle(m.toolchain().Exists)
	}
	suggestions, actions := startSuggestions(*info, m.scaffoldOffered(), m.setupOffered(), draft, m.writtenStartOffers())
	notes := startNotes(*info)
	// What the checkout declared and the contained PATH lacks, after
	// everything the checkout told the session about itself: it is the one
	// note a key on this screen puts right (toolchain.go).
	if note, ok := m.toolchainNote(); ok {
		notes = append(notes, note)
	}
	notes = m.withSandboxNote(notes)
	return components.StartScreen{
		Facts:       startFacts(info.Project),
		Notes:       notes,
		Lead:        "Some things worth doing first:",
		Suggestions: suggestions,
		Focus:       min(max(m.startFocus, 0), max(len(suggestions)-1, 0)),
		// One row, led by the way in that is not a key: the plain arrows
		// and enter are what a reader tries first. The pointer chords that
		// also reach an offer (pointer.go) are on the key list, and so is
		// everything the start screen used to repeat from the frame's foot
		// (scroll, select rows, commands, the mouse), which the foot offers
		// once, and the palette's chord is what lists the keys.
		//
		// The row goes over as offers and not as a sentence: the screen
		// paints the key apart from the words, and a run joined here could
		// only arrive in one tone.
		//
		// The palette's chord ends it, the one exception to leaving the
		// frame's keys to the foot: it is the door to every screen, command
		// and key by a few letters, which is what a reader with no pointer
		// and no chords learned yet is looking at this screen to find
		// (docs/interface/surfaces.md#the-palette).
		Hint: []components.KeyOffer{
			{Key: keys.BracketPair(keys.Draft.HistoryPrev, keys.Draft.HistoryNext), Label: "choose"},
			components.OfferAs(keys.Draft.Send, "start"),
			components.OfferAs(keys.Draft.Palette, "find"),
		},
		Typing:   "or just type what you want",
		FirstRun: startFirstRun(*info),
	}, actions
}

// withSandboxNote puts the sandbox row after the gate and before the tools
// line, where the session's other containment facts sit; a session not in a
// sandbox gets the notes back unchanged.
func (m Model) withSandboxNote(notes []components.StartNote) []components.StartNote {
	row, ok := m.sandboxNote()
	if !ok {
		return notes
	}
	at := len(notes)
	for i, n := range notes {
		if n.Label == "gate" {
			at = i + 1
		}
	}
	return slices.Insert(notes, at, row)
}

// startFirstRun is the block a machine's first session opens with: how to
// ask, how to back out, how to stop — the three keys every session turns on,
// learned before the first card rather than on it — and the one chord that
// finds everything else. The keys are the
// register's spellings, so a rebind cannot leave the block naming the old
// ones. Every later session draws nothing here.
func startFirstRun(info StartInfo) []string {
	if !info.FirstRun {
		return nil
	}
	return []string{
		keys.Shown(keys.Draft.Send) + " sends what you type",
		keys.Shown(keys.Draft.Clear) + " backs out of anything and never loses work",
		keys.Shown(keys.Draft.Cancel) + " twice stops a run",
		keys.Shown(keys.Draft.Palette) + " finds any screen, command or key by what it does",
	}
}

// startFacts is the fact line: in what, how dirty, how big. Where the
// session is and on which branch are the header row's, so they are not said
// twice (docs/interface/surfaces.md#the-start-screen). Each clause is
// dropped when it would be a guess rather than a fact.
func startFacts(p project.Info) []components.StartFact {
	var facts []components.StartFact

	// First, because the line drops clauses from the right when it will not
	// fit, and this is the clause that changes how every other one should be
	// read: the dirty count and the tree are partly somebody else's now.
	if !p.Sibling.IsZero() {
		facts = append(facts, components.StartFact{
			Text: "another session open here since " + p.Sibling.Local().Format(project.SiblingClock),
			Tone: components.ToneOpen,
		})
	}

	if p.Language != "" {
		lang := p.Language
		if p.Toolchain != "" {
			lang += " " + p.Toolchain
		}
		facts = append(facts, components.StartFact{Text: lang})
	}
	// The header names the branch, or that HEAD is detached, and says
	// nothing about git outside a repository — so that absence is the one
	// git fact left for this line.
	switch {
	case !p.Repo:
		facts = append(facts, components.StartFact{Text: "not a git repository", Tone: components.ToneOpen})
	case p.Dirty == 0:
		facts = append(facts, components.StartFact{Text: "clean tree", Tone: components.ToneSafe})
	default:
		changed := fmt.Sprintf("%d files changed", p.Dirty)
		if p.Dirty == 1 {
			changed = "1 file changed"
		}
		facts = append(facts, components.StartFact{Text: changed, Tone: components.ToneOpen})
	}
	if p.Packages > 0 {
		count := fmt.Sprintf("%d", p.Packages)
		if p.Partial {
			// The walk hit its bound, so the number is a floor. Saying so is
			// cheaper than a walk that never finishes.
			count += "+"
		}
		unit := p.Unit
		if unit == "" {
			unit = "package"
		}
		if p.Packages != 1 || p.Partial {
			unit += "s"
		}
		facts = append(facts, components.StartFact{Text: count + " " + unit})
	}
	return facts
}

// startNotes are the labelled lines: which directory this session's project
// state belongs to where that is not the one in the header, what the model
// was told about this project, and what will run without asking.
func startNotes(info StartInfo) []components.StartNote {
	var notes []components.StartNote
	// The backlog, the refused offers and the run's checkpoints are keyed
	// on the root, not on the working directory, and outside a repository
	// the root is wherever a shhh directory was found up the tree. Two
	// terminals in one project that key on two roots see two different
	// backlogs, so the root is named wherever it is not the path the header
	// already prints — and where it is, the header has named it.
	if root := info.Project.RootDisplay; root != "" && root != info.Project.Display {
		notes = append(notes, components.StartNote{Label: "root", Value: root,
			Detail: "the backlog and this project's state are kept here"})
	}
	// A directory that is part of no project has no root to name, and its
	// backlog is somewhere else entirely — the one a settings file named, or
	// the global list. That is worth its own line: a list whose location the
	// reader cannot account for is a list they cannot trust they are adding
	// to.
	if root := info.Backlog; root != "" {
		notes = append(notes, components.StartNote{Label: "backlog", Value: root,
			Detail: "this directory is part of no project, so the list is kept here"})
	}
	// And what that backlog is: the profile decides what an item is called,
	// which fields it carries and which steps a run of it takes, so a
	// session working under one the reader did not choose would draw a
	// backlog they cannot account for. The ordinary project runs the one
	// shhh ships and says nothing here.
	if name := info.Profile.Name; name != "" {
		notes = append(notes, components.StartNote{Label: "profile", Value: name,
			Detail: info.Profile.From + " · the words on an item and the steps of a run"})
	}
	// The names are spelled out because a checkout that has told the model
	// nothing looks exactly like one that has, and the reader's next move is
	// to write one of these three files.
	context := components.StartNote{Label: "context", Value: "nothing read",
		Detail: "no " + project.InstructionNames()}
	if files := info.Project.ContextFiles; len(files) > 0 {
		// Outermost first, the order the prompt states them in: the last one
		// named is the one nearest this directory and the one with the last
		// word.
		context.Value = strings.Join(files, " · ")
		context.Detail = "in the system prompt" + instructionLoss(info.Project.Instruction)
	}

	gate := components.StartNote{Label: "gate", Value: "not configured", Detail: info.Gate.Path}
	switch {
	// A withheld gate is not an absent one, and saying "not configured"
	// about a checkout that configured one and was not trusted to run it
	// would send the reader to write a file that is already there.
	case info.Trust.refusal(trust.KindGate) != "":
		gate.Value, gate.Detail = "not loaded", info.Trust.refusal(trust.KindGate)
	case info.Trust.withholds(trust.KindGate) && info.Trust.held():
		gate.Value, gate.Detail = "held", "the checkout changed since you trusted it"
	case info.Trust.withholds(trust.KindGate):
		gate.Value, gate.Detail = "withheld", "this checkout is not trusted to run its own checks"
	case info.Gate.Err != "":
		gate.Value, gate.Detail = "unreadable", info.Gate.Err
	case info.Gate.Configured():
		gate.Value = info.Gate.Suite
		detail := strings.Join(info.Gate.Checks, ", ")
		if info.Gate.Suites > 1 {
			detail += fmt.Sprintf(" (%d suites)", info.Gate.Suites)
		}
		gate.Detail = detail + " · runs without asking"
	}
	notes = append(notes, context, gate)
	// The checkout's own settings, named when they are in force: a session
	// running on settings the reader did not write is one they cannot
	// account for from their own file alone
	// (docs/capabilities/configuration.md#two-files-one-resolution-order).
	if file := info.Project.ConfigFile; file != "" {
		detail := "this checkout's own, over yours"
		// The verdict words lead, then the keys: the detail clips at the
		// pane's edge, and a long key must not push "not read" off the row.
		switch not := notReadKeys(info.NotRead); {
		case len(not) == 1 || len(not) == 2:
			detail = "not read: " + strings.Join(not, ", ") + " · " + detail + " · /status says why"
		case len(not) > 2:
			detail = fmt.Sprintf("not read: %d keys · %s · /status says why", len(not), detail)
		}
		notes = append(notes, components.StartNote{
			Label: "settings", Value: file,
			Detail: detail,
		})
	}
	// And the wordings it handed the machinery, which are the same fact
	// about a different file: the settings say what a session does and these
	// say what it is told, and neither is in the reader's own files.
	if len(info.Wordings) > 0 {
		notes = append(notes, components.StartNote{
			Label: "wordings", Value: project.PromptsDir + "/",
			Detail: "this checkout's own, over yours · " + strings.Join(info.Wordings, ", "),
		})
	}
	// Last, and only when there is something to say. A trusted checkout
	// says nothing here: a row that reads "trusted" on every session is a
	// row nobody reads by the third one.
	if note, ok := trustNote(info.Trust); ok {
		notes = append(notes, note)
		if info.Trust.Review.Value != "" {
			notes = append(notes, info.Trust.Review)
		}
	}
	return notes
}

// trustNote is the start screen's trust row, and false where there is
// nothing to say. Each standing a checkout can be in that withholds something
// is one case, so a notice for another sits beside these rather than inside
// them.
//
// A trusted checkout whose files moved since is held, and says so on every
// session until the person accepts the change: the files are named, because
// "settings changed" is not something a person can check, and the one act
// that accepts them is on the row
// (docs/capabilities/approvals-and-safety.md#a-change-waits-for-you-to-accept-it).
func trustNote(t Trust) (components.StartNote, bool) {
	switch {
	case t.held() && t.Unrecorded:
		return components.StartNote{
			Label: "trust", Value: "held · /trust reviews it",
			Detail: "trust recorded before changes were tracked",
		}, true
	case t.held():
		return components.StartNote{
			Label: "trust", Value: "held · /trust reviews the change",
			Detail: strings.Join(t.Changed, ", ") + " changed since you trusted it",
		}, true
	case len(t.Refusals) > 0:
		// Trusted, and a kind the answer could not cover: the first sentence
		// names the path to fix, and /status lists the rest.
		// See docs/capabilities/approvals-and-safety.md#a-link-loads-only-into-what-trust-covers.
		names, why, more := t.notLoaded()
		detail := why[0]
		if n := len(why) - 1 + more; n > 0 {
			detail += fmt.Sprintf(" · %d more", n)
		}
		return components.StartNote{Label: "trust", Value: strings.Join(names, ", ") + " not loaded", Detail: detail}, true
	case t.withholding():
		// A checkout that declares nothing has nothing to review: /trust
		// records the answer, which is what lets the servers start.
		tail := " · /trust reviews them"
		if len(t.Withheld) == 0 {
			tail = " · /trust turns them on"
		}
		return components.StartNote{
			Label: "trust", Value: "withheld",
			Detail: strings.Join(t.withheldNames(), ", ") + tail,
		}, true
	}
	return components.StartNote{}, false
}

// instructionLoss is what the context line adds where the instruction files
// lost something: the lines the prompt's cut dropped, and the paths they name
// that are gone. A file that fits and names nothing missing adds nothing,
// because a clause that reads the same on every session is one nobody reads
// (docs/interface/surfaces.md#the-start-screen).
func instructionLoss(c project.InstructionCheck) string {
	var s string
	if c.Dropped > 0 {
		s += " · cut to fit · " + plural(c.Dropped, "line") + " dropped"
	}
	if c.Gone > 0 {
		verb := " that are gone"
		if c.Gone == 1 {
			verb = " that is gone"
		}
		s += " · names " + plural(c.Gone, "file") + verb
	}
	return s
}

// instructionReview is how long an instruction file goes unedited before the
// read-only slot offers to assess it with nothing wrong in it: a default
// taken rather than measured, dated from the file's last write so that a
// fresh edit is not asked about.
const instructionReview = 14 * 24 * time.Hour

// assessOffer is the offer to assess the project's instruction file, where
// one is due: where the cut dropped lines or the file names paths that are
// gone, or where nobody has edited it in instructionReview. The line it
// runs is the rubric's own text, so what the model is asked and what the
// documentation lists cannot drift apart
// (docs/capabilities/coding-agent.md#the-agent-reads-what-the-project-already-wrote-down).
func assessOffer(info StartInfo) (readOnlyOffer, bool) {
	c := info.Project.Instruction
	if c.File == "" {
		return readOnlyOffer{}, false
	}
	now := info.Now
	if now.IsZero() {
		now = clock()
	}
	stale := !c.Modified.IsZero() && now.Sub(c.Modified) >= instructionReview
	if c.Dropped == 0 && c.Gone == 0 && !stale {
		return readOnlyOffer{}, false
	}
	title := "assess " + c.File + " against what this session does with it"
	return readOnlyOffer{title, "reads only, then reports",
		title + ", without changing anything, and report: " + strings.Join(project.RubricItems(), "; "), c.File, false}, true
}

// startSuggestions is the three offers, paired with the input line each one
// stands for. The order is what the working tree suggests: something to pick
// up first, then a read-only offer, then the one that costs an approval.
//
// scaffold is what the last of those is when the checkout has no `.shhh` of
// its own: a project that has told the model nothing about itself is worth
// more than a test run, and it is how `shhh init --project` is found without
// reading the manual (docs/interface/surfaces.md#the-start-screen).
//
// setup is what it is instead when the checkout declared tools the contained
// PATH lacks: the offer that costs an approval would otherwise run checks
// that need them, and installing them is the approval worth spending first.
//
// draft, where it is not empty, is the offer to draft or review the
// checkout's toolchain declaration, and it takes the read-only slot the way
// the scaffold takes the last: it reads the checkout and asks before it
// writes anything, so it costs what the read-only offers cost. It takes the
// second read-only row where there is one, and the only one where the resume
// has the first row — a checkout's own checks being runnable in a sandbox is
// worth more than a tour of it
// (docs/capabilities/containment.md#a-declaration-can-be-drafted-for-you).
//
// written is the start screen's reading where one landed, which only the
// read-only slot takes (readOnlyOffers).
func startSuggestions(info StartInfo, scaffold, setup bool, draft string, written []sidejobs.StartOffer) ([]components.StartSuggestion, []string) {
	var out []components.StartSuggestion
	var actions []string
	add := func(glyph, title, detail, action string) {
		out = append(out, components.StartSuggestion{Glyph: glyph, Title: title, Detail: detail})
		actions = append(actions, action)
	}

	if r := info.Recent; r.Present {
		add("", "pick up "+r.Name, recentDetail(r, info.Now), "/load "+r.Name)
	}

	// The read-only slot: one row where a session is to be resumed, two
	// where not. A draft offer takes the last of them, as it always has.
	room := 2 - len(out)
	for _, o := range readOnlyOffers(info, draft, room, written) {
		add("⚙", o.title, o.detail, o.action)
	}

	if setup {
		// The command glyph, because this row runs the declaration's lines
		// where the read-only offers above it keep ⚙.
		add("$", "install the tools this checkout declares", "one approval", setupCommandName)
		return out, actions
	}
	if scaffold {
		// The write glyph, because this row is the one that writes: the
		// read-only offers above it keep ⚙.
		add("✎", "scaffold "+project.StateDir+"/", "one approval", scaffoldCommandName)
		return out, actions
	}
	verify := verifyPrompt(info)
	add("⚙", verify, "one approval, then it reports back", verify)
	return out, actions
}

// readOnlyOffer is one row for the read-only slot. names is what a
// deterministic offer is about — the ready item's id, the branch, the
// instruction file — so a written offer about the same thing can take its
// row; tour marks the fixed fallbacks a written offer takes first.
type readOnlyOffer struct {
	title, detail, action string
	names                 string
	tour                  bool
}

// readOnlyOffers is the read-only slot's rows: room of them, one where a
// session to resume has the first row and two where not. This is the one
// place the slot is ranked, so a new kind of offer is a new rank here and not
// a change to the layout above it.
//
// A fact the checkout states outranks a tour of it
// (docs/interface/surfaces.md#the-start-screen). Among the facts, a changed
// file nobody has accounted for keeps its slot; the rest are the work in hand
// before the work in the queue, ranked by queued: a branch with commits not
// pushed, then the next ready item, then a pushed branch, then the upkeep of
// the instruction file every session reads (assessOffer). The toolchain draft
// (draft is its title, empty where it is not offered) follows them — its
// checks being runnable in a sandbox is worth more than a tour, and less than
// what the checkout says is next — except in the one row a resume leaves a
// dirty tree, which it has always taken. The tours are last.
//
// written is the start screen's reading, where one landed, and it is placed
// last (withWritten): over the rows this ranking chose, never adding one.
func readOnlyOffers(info StartInfo, draft string, room int, written []sidejobs.StartOffer) []readOnlyOffer {
	const reads = "reads only, no writes"
	dirty := info.Project.Repo && info.Project.Dirty > 0
	var changed, queued []readOnlyOffer
	if dirty {
		changed = append(changed, readOnlyOffer{"explain what changed in the working tree", reads,
			"explain what changed in the working tree", "", false})
	}
	branch := func() {
		b := info.Branch
		if b.Ahead <= 0 {
			return
		}
		state := "not pushed"
		if b.Pushed {
			state = "pushed"
		}
		queued = append(queued, readOnlyOffer{"review what this branch changes before it goes up",
			plural(b.Ahead, "commit") + " ahead · " + state,
			"review what this branch changes before it goes up: read its commits and diff against the default branch and say what you would flag",
			info.Project.Branch, false})
	}
	if !info.Branch.Pushed {
		branch()
	}
	if r := info.Ready; r.Present {
		noun := r.Noun
		if noun == "" {
			noun = "item"
		}
		queued = append(queued, readOnlyOffer{"read " + r.Slug + " and say what it would take", r.Title + " · " + reads,
			"read the " + noun + " " + r.Slug + " (" + r.Title + ") in the backlog and say what it would take to do, without changing anything",
			r.Slug, false})
	}
	if info.Branch.Pushed {
		branch()
	}
	if o, ok := assessOffer(info); ok {
		queued = append(queued, o)
	}
	// What the record says this checkout's sessions kept doing is a fact
	// about it like the ones above, and the last of them: it is upkeep of the
	// settings rather than the work in hand. The row only lists; every
	// proposal behind it asks on a card of its own (patterns.go).
	if n := info.Patterns; n > 0 {
		queued = append(queued, readOnlyOffer{"look at what repeats — " + plural(n, "pattern"),
			"reads only, then asks", patternsCommandName, "", false})
	}
	var drafting []readOnlyOffer
	if draft != "" {
		drafting = append(drafting, readOnlyOffer{draft, "reads only, then asks", toolchainCommandName, "", false})
	}
	walk := readOnlyOffer{"walk me through what this project does", reads,
		"walk me through what this project does, starting from its entry point", "", true}
	commits := readOnlyOffer{"summarise the last ten commits", reads,
		"summarise the last ten commits and what they were working towards", "", true}

	var rows []readOnlyOffer
	switch {
	case room == 1 && dirty:
		rows = append(drafting, changed...)
	case room == 1:
		rows = append(append(queued, drafting...), walk)
	case dirty:
		rows = append(append(append(changed, queued...), drafting...), commits)
	default:
		rows = append(append(append(queued, drafting...), walk), commits)
		if len(queued) == 0 && draft != "" {
			// As it has always read: the tour, then the draft.
			rows = []readOnlyOffer{walk, drafting[0], commits}
		}
	}
	return withWritten(rows[:room], written)
}

// withWritten places the reading's offers over the read-only rows
// (docs/capabilities/chat.md#the-start-screen-is-read-for-this-checkout). A
// written offer that names what a deterministic row is about takes that row;
// any other takes a tour's; one with no row left to take is not drawn — the
// screen chooses its three rows, it does not grow. Every deterministic row
// that names nothing a written offer names stays, and the price is the
// slot's, whatever the writer wrote: the line a written row sends says it
// changes nothing, so what the row costs is what the line asks for.
func withWritten(rows []readOnlyOffer, written []sidejobs.StartOffer) []readOnlyOffer {
	if len(written) == 0 {
		return rows
	}
	rows = slices.Clone(rows)
	taken := make([]bool, len(rows))
	for _, w := range written {
		row := readOnlyOffer{title: w.Title, detail: "reads only, no writes",
			action: w.Prompt + " Change nothing; read and report what you find."}
		i := slices.IndexFunc(rows, func(r readOnlyOffer) bool { return writtenNames(w, r.names) })
		if i < 0 || taken[i] {
			i = -1
			for j, r := range rows {
				if r.tour && !taken[j] {
					i = j
					break
				}
			}
		}
		if i < 0 {
			continue
		}
		rows[i], taken[i] = row, true
	}
	return rows
}

// writtenNames reports whether a written offer is about the thing a
// deterministic row names: the name as a whole word of its title or prompt,
// so a branch called main is not named by "maintain".
func writtenNames(w sidejobs.StartOffer, names string) bool {
	if names == "" {
		return false
	}
	words := strings.FieldsFunc(w.Title+" "+w.Prompt, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("._-/", r)
	})
	for _, word := range words {
		if strings.EqualFold(strings.TrimRight(word, "."), names) {
			return true
		}
	}
	return false
}

// verifyPrompt is the offer that costs an approval: the configured gate where
// there is one, otherwise the detected toolchain's own test command. It is
// never invented — an unrecognised project is asked for its tests in words
// rather than handed a command that may not exist.
func verifyPrompt(info StartInfo) string {
	if info.Gate.Configured() {
		return "run the " + info.Gate.Suite + " quality gate and triage what fails"
	}
	switch info.Project.Language {
	case "go":
		return "run go test ./... and triage the failures"
	case "rust":
		return "run cargo test and triage the failures"
	case "node":
		return "run npm test and triage the failures"
	case "python":
		return "run the test suite with pytest and triage the failures"
	}
	return "find this project's tests, run them, and triage the failures"
}

// recentDetail prices the resume offer: how much conversation is in it, what
// it cost, how long ago it was, and — where this is not the last conversation
// — why it is the one being offered. A session with no observability record
// keeps the other clauses and drops the price.
func recentDetail(r StartRecent, now time.Time) string {
	if r.Handoff != "" {
		// The person's own words about where they stopped say more about
		// the offer than its size and price do, so the handoff's first line
		// is the detail. Why this conversation is the one offered stays.
		if r.Held {
			return r.Handoff + " · elsewhere"
		}
		return r.Handoff
	}
	parts := []string{plural(r.Turns, "turn")}
	if r.Title != "" {
		parts = []string{r.Title, parts[0]}
	}
	if r.Priced {
		parts = append(parts, fmt.Sprintf("$%.2f", r.Cost))
	}
	if !r.Updated.IsZero() {
		parts = append(parts, agoLabel(r.Updated, now))
	}
	if r.Held {
		// Why this conversation and not the last one. Without it the row
		// reads as the last conversation having lost the turns that are in
		// fact still being added to it somewhere else, which is the one
		// misreading this offer can produce. One word, last, in the same
		// clause list as the price and the age: the row is an offer, and a
		// screen that stopped to explain itself would be a notice.
		parts = append(parts, "elsewhere")
	}
	return strings.Join(parts, " · ")
}

// agoLabel renders how long ago t was, at the coarsest unit that is still
// true. now is the caller's clock, so a test does not have to race one.
func agoLabel(t, now time.Time) string {
	if now.IsZero() {
		now = clock()
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}
